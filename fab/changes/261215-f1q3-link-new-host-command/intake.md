# Intake: Link New Host Command & Unified Remote Onboarding

**Change**: 261215-f1q3-link-new-host-command
**Created**: 2026-12-15

## Origin

Initiated from a `/fab-discuss` session inspecting `Settings → Remote` (`app/frontend/src/components/settings-remote-panel.tsx`, `settings-remote-this-host.tsx`, `settings-remote-other-hosts.tsx`) and `app/backend/api/hosts.go`, `app/backend/internal/hosts/bootstrap.go`, and `app/backend/internal/tailnet/`.

> Check the remote / settings section - we need an easy way to "link new host" - a simple command that we can copy from here and runon a new system to link it to this - how would that work?
>
> The two methods of linking other hosts: A) + Add host - assuemes the user has already setup hexokit + tsnet (is there a command line way to setup tsnet - like "xk tsnet on"?) B) Running a command on the remote host. (ssh method seems like a subset of that - it basically ssh's on that machine and runs that command - so it be collapsed into B itself). Now this command that runs on the machine should 1) install hexokit on the machine if not installed 2) setup tsnet on the machine 3) link that canonical URL into this machine (This part can also be done manually by typing `xk whoami` and doing the manual link (A))
>
> 1 your call 2 yes bidirectional 3 If mac doesn't have tailscale on - should we even allow linking new host? 4 keep it just xk tailscale
>
> Strictly gating is better. What do yo uthink ?
>
> First rebase to latest. then proceed.

Key decisions agreed during discussion:
- **Two unified methods** in `Settings → Remote → Other hosts`:
  - **Method A (`+ Add host`)**: Manual URL registration for an already-configured remote host, with an inline hint pointing to `xk tailscale on` / `xk whoami`.
  - **Method B (`Link new host`)**: Single onboarding panel consolidating both **Run on remote machine** (copyable 3-step command) and **Run over SSH** (formerly the separate `Add via SSH` button).
- **Tokenless authentication** over `tsnet`'s existing owner-only `WhoIsMiddleware` (no expiring pairing tokens or clipboard/shell-history secrets; zero ephemeral pairing state on the peer per Constitution II).
- **Bidirectional registration by default** (`xk hosts link <peer-url>` registers this host on `<peer-url>` and adds `<peer-url>` to this host's `hosts.yaml`; `--one-way` opts out of the local add).
- **Strict gating for the copyable auto-link command**: When the target host has no `canonicalUrl`, **Run on remote machine** does not show a degraded setup-only command — it strictly gates behind enabling Built-in Tailscale (offering a 1-click enable button when the local daemon is reachable), while **Run over SSH** remains directly usable (and becomes the default active tab when gated and SSH is available).
- **Keep `xk tailscale` naming**: No `xk tsnet` alias.

## Why

1. **Pain point**: Today `Settings → Remote → Other hosts` exposes `+ Add host` (requires manually setting up HexoKit + `xk tailscale on` + copying `xk whoami` from the remote machine) and `Add via SSH` (only works from a local non-Windows host with direct non-interactive SSH access to the new box). Whenever a user already has a terminal open on a new machine — cloud VM, container, WSL, NATted laptop, or while viewing HexoKit from a browser or phone — there is no single copyable command that installs HexoKit, enables Built-in Tailscale, and links the machine back into this host's `hosts.yaml`.
2. **Hidden networking gap**: `internal/tailnet` currently only listens (`ListenTLS`) and does not expose outbound `tsnet.Server.Dial`. If either host runs HexoKit's embedded `tsnet` without system `tailscaled`, standard OS `net/http` cannot resolve or reach `*.ts.net` peers for linking or `/api/health` probing.
3. **UI clutter & staleness**: Having `Add via SSH` as a separate top-level button fragments onboarding into three concepts when SSH is really just a delivery mechanism for running the same 3-step setup on the remote host. Furthermore, `/ws/state` has no `event: hosts` notification, so a remote machine registering itself via `POST /api/hosts/add` does not appear in `Settings → Remote` until a manual reload.
4. **Why this approach over alternatives**:
   - Tokenless callback over `tsnet` `WhoIs` keeps the copied command short, bookmarkable, secret-free, and aligned with Constitution II (no pairing-token store).
   - Running the outbound link callback inside the local daemon (`POST /api/hosts/link`, loopback-only) reuses the daemon's embedded `tsnet.Server.Dial` without exposing an open proxy or requiring system `tailscaled`.
   - Strictly gating the copyable command on having a `canonicalUrl` guarantees the copied command always completes all 3 steps instead of silently dropping Step 3.

## What Changes

### 1. Outbound `tsnet` Dialing (`app/backend/internal/tailnet/` & `app/backend/api/`)

- Add `Dial(ctx context.Context, network, addr string) (net.Conn, error)` to `tailnet.Backend` (`app/backend/internal/tailnet/manager.go`).
- Implement `Dial` on `tsnetBackend` (`app/backend/internal/tailnet/backend_tsnet.go`) calling `b.srv.Dial(ctx, network, addr)` (returning an error if `b.srv == nil`).
- Add `DialContext(ctx context.Context, network, addr string) (net.Conn, error)` and `CanDial() bool` on `tailnet.Manager`:
  - Acquires `m.mu.RLock()`, captures `m.activeBackend` when `m.status.State == StateReady` and `m.activeBackend != nil`, releases the lock, and dials through `backend.Dial`.
  - Returns an explicit error (`ErrNotReady` / `ErrDisabled`) when `tsnet` is not ready.
- On `api.Server` (`app/backend/api/hosts.go` / `router.go`), add a helper `s.hostsClient() *http.Client`:
  - Returns `s.hostsHTTPClient` directly when non-nil (preserves existing unit-test injection seams).
  - Otherwise builds/reuses a bounded `*http.Client` (no redirects, matching `hosts.Probe`) whose `http.Transport.DialContext` inspects the dial host (stripping port via `net.SplitHostPort`): when the lowercased hostname ends with `.ts.net` (excluding bare `ts.net`) and `s.tailnet != nil && s.tailnet.CanDial()`, dials via `s.tailnet.DialContext`; otherwise dials via `(&net.Dialer{Timeout: 5 * time.Second}).DialContext`.
  - Use `s.hostsClient()` in `handleHostsAdd`, `handleHostsCheck`, `handleHostsUpdateURL`, and the new `handleHostsLink`.

### 2. Local-Only `POST /api/hosts/link` Endpoint (`app/backend/api/hosts.go` & `router.go`)

- Register `POST /api/hosts/link` on the chi router (uniform POST per Constitution IX).
- **Security guard (Constitution I)**: Enforce `isLoopbackRemoteAddr(r.RemoteAddr) && strings.TrimSpace(r.Header.Get("X-Forwarded-For")) == ""` — return `403 Forbidden` otherwise. This prevents any remote caller from using the daemon as an SSRF pivot to send outbound `POST` requests.
- Request body (capped at 16 KiB):
  ```json
  {
    "peerUrl": "https://hk-loom2.tail1234.ts.net",
    "name": "optional-self-name-on-peer",
    "oneWay": false
  }
  ```
- Behavior:
  1. Normalize `peerUrl` via `hosts.NormalizeOrigin` (400 on error). Validate optional `name` via `hosts.ValidateName` (400 on error).
  2. Read local `selfCanonical := s.canonicalURL()`. If empty, return `409 Conflict` (`"this host does not have a canonical HTTPS URL yet; run 'xk tailscale on' first"`).
  3. Check `hosts.IsSelf(peerOrigin, "", selfCanonical, s.selfOrigins())`; if true, return `409 Conflict` (`"refusing to link this host to itself"`).
  4. Send `POST <peerOrigin>/api/hosts/add` with JSON body `{"url": selfCanonical, "name": req.Name}` using `s.hostsClient()` (bounded timeout e.g. 15 s, response body capped at 64 KiB, redirects refused).
     - Decode `hostsAddResponse` on `200 OK`; surface remote error message with `502 Bad Gateway` (for transport/5xx) or pass through `409 Conflict` / `400 Bad Request` semantics on peer rejection (e.g. name collision on peer).
  5. Unless `req.OneWay` is `true`, register `peerOrigin` into local `hosts.yaml` using `s.hostsClient()`:
     - Probe `GET <peerOrigin>/api/health` to derive peer name and `peerCanonical`, refuse `IsSelf`, and atomically upsert via `hosts.Update` (idempotent on URL match, updating `CanonicalURL` when newly learned).
     - If local registration encounters a non-fatal error (e.g. a local name collision while peer registration succeeded), record it in `warning` rather than undoing the remote registration; if local `hosts.yaml` mutated, emit `s.NotifyHostsChanged()`.
  6. Response (`200 OK`):
     ```json
     {
       "selfUrl": "https://hk-newbox.tail1234.ts.net",
       "selfName": "newbox",
       "peerUrl": "https://hk-loom2.tail1234.ts.net",
       "peerName": "loom2",
       "mutual": true,
       "existingOnPeer": false,
       "existingLocally": false,
       "warning": ""
     }
     ```

### 3. `xk hosts link` CLI Subcommand & Bidirectional SSH Bootstrap (`app/backend/cmd/xk/hosts.go`, `app/backend/internal/hosts/bootstrap.go`)

- Add `xk hosts link <peer-url> [--name NAME] [--one-way] [--timeout DURATION] [--json]` under `hostsCmd` in `app/backend/cmd/xk/hosts.go` (using `usageArgs(cobra.ExactArgs(1))`, `outputSink`, and package-level seams for isolated unit tests):
  1. Validate `<peer-url>` via `hosts.NormalizeOrigin` and optional `--name` via `hosts.ValidateName` client-side (exit 2 on usage error).
  2. **Ensure local daemon is running**: probe local `/api/health` at `resolveOrigin(ctx)`. If unreachable, invoke `<self-exe> daemon start` via `exec.CommandContext` with explicit argv slice and bounded timeout (60 s), logging progress to stderr (`sink.Notef`).
  3. **Ensure local canonical HTTPS URL**: query `GET /api/tailscale/status` on local daemon. If `canonicalUrl != ""`, reuse it. Otherwise enable built-in Tailscale (`POST /api/settings` `{"tailscale.enabled": true}`) and wait until `StateReady` (reusing `tailscale.go`'s deduplicated status-polling loop, printing login URLs, approval links, Tailnet Lock signing command, and cert wait notes to stderr).
  4. **Link via local daemon**: call `POST <localOrigin>/api/hosts/link` with `{peerUrl, name, oneWay}`.
  5. **Output contract** (consistent with `xk hosts bootstrap` and `shll standards`):
     - Progress lines to stderr via `sink.Notef` (suppressed under `-q`/`--quiet`).
     - In text mode, stdout emits only the bare local canonical HTTPS URL (`sink.Dataf`) so `url=$(xk hosts link <peer> -q)` works cleanly.
     - In `--json` mode, emits standard `outputSink.Envelope` with the link result struct.
- **Bidirectional symmetry in `xk hosts bootstrap`** (`app/backend/internal/hosts/bootstrap.go`):
  - When `opts.SelfCanonicalURL != ""` and the remote host reached a canonical HTTPS URL and was probed successfully, best-effort `POST <remoteCanonical>/api/hosts/add` with `{"url": opts.SelfCanonicalURL}` using `opts.HTTPClient` so SSH onboarding leaves both sides linked just like `xk hosts link`. Failure of this peer-back call appends a non-fatal note to `Warning` and never fails the bootstrap.
- Update `help_dump` fixtures (`app/backend/cmd/xk/help_dump_test.go` / golden files) and embedded skill docs (`app/backend/cmd/xk/skill/`) documenting `xk hosts link`.

### 4. Live `event: hosts` SSE Notification (`app/backend/api/sse.go`, `api/hosts.go`, `app/frontend/src/contexts/session-context.tsx`, `settings-remote-panel.tsx`)

- Add a lightweight host-global `event: hosts` broadcast on `sseHub` (`app/backend/api/sse.go` + `Server.NotifyHostsChanged()` in `router.go`):
  - Maintains a monotonically increasing `hostsGen uint64` counter under `h.mu` and broadcasts `event: hosts\ndata: {"gen":<N>}\n\n` to connected `/ws/state` clients whenever `hosts.yaml` is mutated via `handleHostsAdd` (when `changed`), `handleHostsRemove`, `handleHostsUpdateURL`, or `handleHostsLink` (when local `hosts.yaml` changed).
- In `app/frontend/src/contexts/session-context.tsx` (and WebSocket/SSE client handler):
  - Listen for `event: hosts`, maintain a `hostsGen` number in context, and export `useHostsGen(): number`.
- In `app/frontend/src/components/settings-remote-panel.tsx`:
  - Subscribe to `useHostsGen()`; whenever `hostsGen` advances past its initial value:
    - If `surface === "browser"` or `isRemoteShellHost`: re-run `loadHostEntries()` (and `runReachabilityCheck()` on browser).
    - If `surface === "shell"` and viewing the local host (`!isRemoteShellHost`): call `refreshShellServers()` (which calls `listShellHosts()` → Electron `hosts:list` → `reconcileHostsYaml()`, refreshing both `Other hosts` and the Desktop Shell's host list/titlebar!).

### 5. Unified `Settings → Remote → Other hosts` UI (`app/frontend/src/components/settings-remote-other-hosts.tsx`, `settings-remote-panel.tsx`)

- Consolidate the header buttons in **Other hosts** (`SettingsRemoteOtherHosts`) from `[Check reachability] [+ Add host] [Add via SSH]` to **`[Check reachability] [+ Add host] [Link new host]`**.
- **Method A (`+ Add host`)**:
  - Keep existing `AddHostForm` (URL input, optional Name, live `/api/health` preview, Save/Cancel).
  - Add a subtle 1-line helper under Host URL:
    `On the other machine, run xk tailscale on or xk whoami to get its URL.`
- **Method B (`Link new host`)**:
  - Opens a single `LinkHostPanel` card (`data-testid="link-host-panel"`) with two mode tabs when `canAddViaSsh` is true:
    1. **`Run on remote machine`** (`data-testid="link-host-tab-command"`)
    2. **`Run over SSH`** (`data-testid="link-host-tab-ssh"`)
    - When `canAddViaSsh` is false, renders the **Run on remote machine** view directly without a redundant tab strip.
    - **Default tab**: `Run on remote machine` when `linkTargetCanonicalUrl !== ""`; `Run over SSH` when `linkTargetCanonicalUrl === ""` and `canAddViaSsh` is true (avoids landing on a gated screen when SSH works immediately).
  - **Target canonical URL derivation** (`SettingsRemotePanel`):
    - Browser (`surface === "browser"`): `status.canonicalUrl` (the viewed host).
    - Desktop Shell (`surface === "shell"`): the **local** host's `canonicalUrl` — `status.canonicalUrl` when viewing the local host (`!isRemoteShellHost`), or the local entry's `canonicalUrl` from `shellServers` when viewing a remote host.
  - **`Run on remote machine` view (strictly gated)**:
    - **When `linkTargetCanonicalUrl !== ""`**:
      - Explains the 3 steps in one line: *"Installs HexoKit if needed, enables Built-in Tailscale, and links the new machine back to this host."*
      - Shows a compact variant switch (`New machine` | `Already installed`, default `New machine`):
        - **New machine**:
          ```sh
          (command -v xk >/dev/null || curl -fsSL https://hexokit.com/install | sh -s -- hexokit) && PATH="$PATH:/opt/homebrew/bin:/usr/local/bin:/home/linuxbrew/.linuxbrew/bin" xk hosts link <linkTargetCanonicalUrl>
          ```
        - **Already installed**:
          ```sh
          xk hosts link <linkTargetCanonicalUrl>
          ```
      - Displays the command in a monospace selectable block with a `CopyValueButton` (`Copy command`) and a `Done` / `Close` button.
      - Subtle live-wait indicator (`"New hosts appear in the list automatically once linked."`).
    - **When `linkTargetCanonicalUrl === ""` (strictly gated — no setup-only command)**:
      - Displays a clear gate notice (`data-testid="link-host-tailscale-gate"`):
        - If on browser or viewing the local host in Desktop Shell:
          - When `tailscale.enabled` is `false`: *"Enable Built-in Tailscale on this host to generate an auto-link command."* with a 1-click **`Enable Built-in Tailscale`** button (`registry.commitSetting("tailscale.enabled", true)`).
          - When `tailscale.enabled` is `true` (e.g. `starting`, `needs_login`, `waiting_cert`, `error`): *"Finish setting up Built-in Tailscale above to generate an auto-link command."*
        - If in Desktop Shell viewing a remote host (or local host has no local daemon): *"Auto-link requires Built-in Tailscale on this computer. Switch to your local host to enable it, use Run over SSH, or add a host URL with + Add host."*
  - **`Run over SSH` view**:
    - Renders the existing `AddSshHostForm` inline inside the `LinkHostPanel` (same `data-testid="add-ssh-host-form"`, `add-ssh-target`, `add-ssh-progress`, streaming login URLs and lock commands).
  - Note: Does not require changes to `app/desktop/src/` or `runkitShell` bridge contracts.

## Affected Memory

- `hexokit/hosts`: (modify) Document `xk hosts link`, `POST /api/hosts/link` (loopback-only), bidirectional peer-back in `xk hosts bootstrap`, and `tsnet`-aware HTTP client usage in `/api/hosts/*`.
- `hexokit/tailscale`: (modify) Document `tailnet.Backend.Dial` and `tailnet.Manager.DialContext` / `CanDial` outbound dialing over embedded `tsnet`.
- `hexokit/api-and-sockets`: (modify) Document `POST /api/hosts/link` and the host-global `event: hosts` SSE signal.
- `hexokit/ui/dialogs-and-state`: (modify) Document `Link new host` unified panel (strictly gated copyable command + collapsed SSH tab), `+ Add host` CLI hint, and live `event: hosts` refresh in `Settings → Remote`.

## Impact

- **Backend Go**:
  - `app/backend/internal/tailnet/manager.go`, `backend_tsnet.go`, `manager_test.go`
  - `app/backend/internal/hosts/bootstrap.go`, `bootstrap_test.go`
  - `app/backend/api/hosts.go`, `hosts_test.go`, `router.go`, `sse.go`, `sse_test.go`
  - `app/backend/cmd/xk/hosts.go`, `hosts_test.go`, `tailscale.go` (shared wait helper), `help_dump_test.go` (and golden help dump), `skill/`
- **Frontend React / TypeScript**:
  - `app/frontend/src/contexts/session-context.tsx` (and SSE event wiring)
  - `app/frontend/src/components/settings-remote-panel.tsx`, `settings-remote-panel.test.tsx`
  - `app/frontend/src/components/settings-remote-other-hosts.tsx`
  - `app/frontend/tests/e2e/settings-remote.spec.ts`
  - `app/frontend/tests/demo/` (PR evidence web recording) & `app/backend/tests/demo/` (CLI transcript)
- **No changes to**: `app/desktop/src/` (existing `hosts:list` → `reconcileHostsYaml()` handles Desktop Shell sync when `SettingsRemotePanel` refreshes on `event: hosts`), `hosts.yaml` schema (`version: 1` unchanged), or `xk tailscale` command name.

## Open Questions

None — all design decisions were settled during the `/fab-discuss` session.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Consolidate `Settings → Remote → Other hosts` into two methods: `+ Add host` (manual URL) and `Link new host` (copyable remote command + collapsed SSH tab) | Discussed — user explicitly asked to collapse SSH into Method B alongside the copyable remote command | S:95 R:90 A:95 D:95 |
| 2 | Certain | Strictly gate the copyable auto-link command behind a ready `canonicalUrl` on the target host (no setup-only fallback command in `Run on remote machine`) | Discussed — user explicitly chose strict gating ("Strictly gating is better") | S:95 R:90 A:95 D:95 |
| 3 | Certain | Bidirectional host registration by default in `xk hosts link <peer-url>` (with `--one-way` opt-out) | Discussed — user confirmed "2 yes bidirectional" | S:95 R:90 A:95 D:95 |
| 4 | Certain | Keep `xk tailscale` without a `xk tsnet` CLI alias | Discussed — user confirmed "4 keep it just xk tailscale" | S:95 R:95 A:95 D:95 |
| 5 | Certain | Tokenless callback auth relying on `tsnet`'s owner-only `WhoIsMiddleware`, with `POST /api/hosts/link` strictly loopback-only | Discussed — user delegated choice ("1 your call"); satisfies Constitution I (no remote SSRF pivot) and Constitution II (zero ephemeral token state) | S:90 R:85 A:90 D:90 |
| 6 | Confident | Route outbound `*.ts.net` calls in `api.Server.hostsClient()` through `tailnet.Manager.DialContext` when `tsnet` is ready | Required so linking and `/api/health` probing succeed on boxes running embedded `tsnet` without system `tailscaled`; matches the R3b design note in `docs/memory/hexokit/hosts.md` | S:85 R:85 A:90 D:85 |
| 7 | Confident | Emit a lightweight `event: hosts` (`{"gen": N}`) SSE broadcast on `/api/hosts/{add,remove,update-url,link}` mutations so newly linked hosts appear live without touching `app/desktop/src/` | Reuses existing `sseHub` global-event pattern and Desktop Shell's existing `hosts:list` → `reconcileHostsYaml()` path | S:80 R:90 A:90 D:85 |
| 8 | Confident | Default `Link new host` active tab to `Run over SSH` when `linkTargetCanonicalUrl` is empty and `canAddViaSsh` is true, and to `Run on remote machine` otherwise | Avoids landing the user on a gated prompt when SSH works immediately, while making the copyable command primary whenever this host has a canonical URL | S:80 R:95 A:90 D:85 |
| 9 | Confident | Best-effort peer-back registration (`POST <remote>/api/hosts/add`) in `xk hosts bootstrap` when `SelfCanonicalURL` is set | Makes SSH onboarding end in the same bidirectional state as `xk hosts link`, with non-fatal warning on failure so existing SSH bootstrap reliability is never degraded | S:75 R:90 A:85 D:80 |

9 assumptions (5 certain, 4 confident, 0 tentative, 0 unresolved).
