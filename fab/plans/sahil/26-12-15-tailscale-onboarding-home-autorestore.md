# Tailscale Onboarding Polish, Fresh-Install `home` Workspace & Boot Autorestore

> Plan doc, written 2026-12-15 from a `/fab-discuss` session (HEAD at `30dfdd1bb`). Captures three
> independent onboarding & lifecycle improvements in `sahil87/hexokit` designed to execute **in
> parallel across 3 workers (`W1`, `W2`, `W3`)**, paired with a tiny static script PR in
> `sahil87/hexokit-site` (`https://hexokit.com/link`).

---

## Parallel Execution Plan: **3 Workers in Parallel (`W1` + `W2` + `W3`)**

All three workers target `sahil87/hexokit` and can be dispatched in a **single parallel wave** with
zero sequential dependencies between them.

| Worker | Proposed Change Slug | Scope | Depends On | Touchpoint Overlap |
|---|---|---|---|---|
| **W1** | `tailscale-whois-403-and-short-link` | Content-negotiated HTML 403 + tagged-caller diagnostics in `WhoIsMiddleware`, clarified `tailscale.allow_tailnet_members` copy in Settings → Hosts, scheme-less `*.ts.net` peer arg in `xk hosts link`, and short `https://hexokit.com/link` command in Link New Host UI | — *(runs immediately; `hexokit-site` PR deploys static `https://hexokit.com/link` independently)* | Disjoint from W2 and W3 |
| **W2** | `fresh-install-home-workspace` | One-time fresh-install seeding of tmux workspace `home` / group `home` / tab `home` at `$HOME` + snappy first-open landing redirect from `/` into `/home/<window>` | — *(runs immediately)* | `app/backend/cmd/xk/serve.go` startup block (1 call site; clean rebase with W3) |
| **W3** | `daemon-autorestore-on-reboot` | `daemon.autorestore` host setting (Linux boot + macOS login, gated on Daemon autostart) + async boot-cohort autorestore with `ResumeAgents: true` on genuine OS reboot | — *(runs immediately)* | `app/backend/cmd/xk/serve.go` startup block (1 call site; clean rebase with W2) |

### Merge-Order & Shared-File Notes for Operator

- **Zero overlap on frontend files**:
  - W1 owns `settings-remote-this-host.tsx`, `settings-remote-other-hosts.tsx`, `settings-remote-panel.test.tsx`, `settings-remote.spec.ts`.
  - W2 owns `host-overview-page.tsx` (+ its tests).
  - W3 owns `settings-autostart-row.tsx` (+ its tests), `settings-address.ts`.
- **Single minor backend merge point**: Both W2 and W3 add a one-line startup call right around `snapStore.ReconcileOnStartup` / `snapshotter.Start` in `app/backend/cmd/xk/serve.go`. Keep each worker's logic in its own dedicated package file (`internal/daemon/seed_home.go` for W2, `internal/snapshot/autorestore.go` for W3) so `serve.go` stays a 3–5 line call per worker and merges cleanly regardless of merge order.
- **Runtime ordering invariant between W2 and W3** (when both are merged):
  1. `snapStore.ReconcileOnStartup(liveServers, bootID)` runs first.
  2. W2 (`SeedHomeWorkspaceIfFresh`) checks `snapStore` — when `.last-shutdown.json` or any snapshot/tombstone exists, W2 is a strict no-op, so it never collides with W3's reboot restore.
  3. `snapshotter.Start(ctx)` starts observing sockets.
  4. W3 (`AutorestoreOnBoot`) runs asynchronously on `.last-shutdown.json` if enabled + autostart active + `bootID` changed; on a brand-new machine `.last-shutdown.json` is nil/empty, so W3 is a strict no-op.

---

## Locked Decisions (Do Not Reopen at Intake)

| Decision | Choice | Why |
|---|---|---|
| `WhoIsMiddleware` default policy | **Keep owner-only fail-closed default** (`!self.Tagged && !allowMembers` requires `caller.UserID == self.UserID`) | On shared/company tailnets with wide-open default ACLs alongside `tagOwners`, blindly admitting `caller.Tagged` would expose a developer's untagged laptop to org tagged servers |
| No automatic Tailscale tag guessing | **Never guess a tag name** (e.g. `tag:dev`); show a clear diagnostic message instead | Tag taxonomies are user- and org-specific; the 403 message and Settings copy should explain *why* tagged callers are rejected and give both concrete fixes (tag this host in Tailscale admin console, or enable Tailnet ACLs) |
| 403 response content negotiation | Return self-contained **HTML** when request `Accept` prefers `text/html` (and path is not `/api/*` or `/mcp`), keeping **JSON** (`{"error": "..."}`) for `/api/*`, `/mcp`, and non-HTML clients | Browsers and Electron Desktop Shell host views currently display raw `{"error":"forbidden: tailscale access restricted to node owner"}` with zero guidance; API/CLI callers still get structured JSON |
| Short Link New Host command | Serve static ~8-line POSIX `sh` script at `https://hexokit.com/link` (in `sahil87/hexokit-site`); accept scheme-less `*.ts.net` peer hosts in `xk hosts link` (defaulting to `https://`).<br>**New machine:** `curl -fsSL https://hexokit.com/link \| sh -s -- <fqdn>`<br>**Already installed:** `xk hosts link <fqdn>` | Cuts the copyable onboarding command from 193 chars to ~77 chars with zero dynamic server code or shell-injection surface, handles brew `PATH` internally, and skips reinstalling when `xk` is already present |
| Keep `hosts.NormalizeOrigin` / `ValidateOrigin` strict | Add a separate `hosts.NormalizePeerOrigin(raw)` for `xk hosts link` CLI/API input rather than loosening `NormalizeOrigin` | Stored `hosts.yaml` entries and strict origin validators keep requiring explicit `http://` or `https://` |
| Initial `home` workspace shape | Workspace (tmux server) `home`, group (tmux session) `home`, initial tab named `home` with CWD `$HOME` | Avoids auto-naming the first tab after awkward OS usernames (e.g. `sahil_weaverapp_ai` on GCP VMs) and gives every freshly installed/linked machine a live shell immediately |
| Fresh-install guard for `home` seeding | Seed **once** only when ALL hold: `RK_SERVER_ALLOWLIST` is unset, zero non-daemon user workspaces are live, snapshot store has zero snapshots/tombstones/cohorts, and `<state>/home-seeded` marker does not exist | Never touches e2e test rigs, never interferes with post-reboot recovery offers, and never resurrects `home` after a user deliberately deletes it |
| First-open landing route | **Snappy redirect**: when landing on `/` on initial page load with no `?settings=` param, no recovery offers, and `home` as the sole non-infra workspace, auto-navigate straight to `/home/<window>`. Subsequent explicit navigation to `/` (Host crumb, palette `Go to Host`) stays on Host Overview | Opening a newly linked machine drops you directly into the live `home` terminal without breaking Host Overview access or existing e2e specs (which use `rk-test-e2e-*` servers) |
| `daemon.autorestore` platform support | **Allowed on both Linux (boot) and macOS (login)** — gated on Daemon autostart being active (`!strings.HasPrefix(summary, "off")`) | Matches user expectations on both always-on Linux boxes (`on (boot)`) and macOS machines with login autostart (`login only (not boot)`) |
| `daemon.autorestore` restore mode | Restore every server in `.last-shutdown.json` asynchronously with **`snapshot.RestoreOptions{ResumeAgents: true}`** only on a **genuine OS reboot** (`currentBootID != cohort.BootID`, deduped per boot via `.autorestore.json`) | Resumes agents idle at their composer (never arbitrary non-agent processes); never fires on normal `xk daemon restart`, upgrades, or same-boot restarts; failed servers stay in `.last-shutdown.json` for manual recovery |
| Existing systemd/launchd units | Check live autostart status via `autostart.For(runtime.GOOS).Status()` at startup rather than adding a CLI flag to unit `ExecStart` | Avoids marking every existing user's systemd unit / LaunchAgent `stale` on upgrade |

---

## Worker 1 (`W1`): `tailscale-whois-403-and-short-link`

### Goal

1. Turn the opaque `403 {"error":"forbidden: tailscale access restricted to node owner"}` into an
   immediately understandable, actionable response for both browsers/Desktop Shell (HTML) and
   CLI/API callers (JSON), especially when a user's own **tagged** Tailscale device hits an untagged
   `hk-*` node.
2. Clarify the `tailscale.allow_tailnet_members` setting in Settings → Hosts so solo users know
   their own tagged devices count as non-owner in Tailscale.
3. Shorten the Link New Host command from 193 chars to ~77 chars using `https://hexokit.com/link`
   and scheme-less `*.ts.net` peer hosts in `xk hosts link`.

### Detailed Design

#### 1. Backend: Actionable `WhoIsMiddleware` 403 (`app/backend/internal/tailnet/whois.go`)

- Keep all admission rules unchanged:
  - Missing lookup / error / zero identity → `403` `"tailnet identity unavailable"`
  - `self.Tagged || membersAllowed` → admit
  - `self.UserID != 0 && caller.UserID == self.UserID` → admit
  - Otherwise → reject `403`.
- Enhance the rejection response:
  - Add a pure helper `wantsHTML(r *http.Request) bool`:
    - Return `false` if `strings.HasPrefix(r.URL.Path, "/api/")` or `r.URL.Path == "/mcp"` or `strings.HasPrefix(r.URL.Path, "/ws/")`.
    - Return `true` when the `Accept` header mentions `text/html` (and does not explicitly prefer `application/json` ahead of `text/html`, or simply standard media-type check for `text/html` in browser navigations).
  - For **JSON callers** (preserving backward compatibility with existing error prefix):
    - Keep `"error": "forbidden: tailscale access restricted to node owner"` as the exact `error` string so existing tests/clients matching it keep working!
    - Add optional additive fields when helpful:
      - `"hint"`:
        - When `caller.Tagged`: `"Caller is a tagged Tailscale device. Tag this HexoKit node in the Tailscale admin console (https://login.tailscale.com/admin/machines) to use Tailscale ACLs, or run 'xk settings set tailscale.allow_tailnet_members true' on this host."`
        - When `!caller.Tagged`: `"Run 'xk settings set tailscale.allow_tailnet_members true' on this host (Settings -> Hosts -> Access control) to allow other tailnet members."`
  - For **HTML callers** (`wantsHTML(r)` is `true`):
    - Serve `Content-Type: text/html; charset=utf-8`, `X-Content-Type-Options: nosniff`, HTTP `403`.
    - Render a minimal, dark/light-aware (`prefers-color-scheme`), monospace, zero-external-asset HTML page using `html/template` (strict HTML escaping on `caller.NodeName`, `caller.ComputedName`, `caller.LoginName`, `self.LoginName` — never raw string concat):
      - Heading: `Tailscale access restricted to node owner`
      - Cause line:
        - If `caller.Tagged`: `Connected from tagged device <callerName> (tagged-devices). Tailscale treats tagged devices as separate from your personal account, and this HexoKit host is restricted to its owner (<ownerAccount>).`
        - Else: `Connected as <callerLogin>, but this HexoKit host is restricted to its owner (<ownerAccount>).`
      - Two clear fix options:
        1. **Use Tailscale ACLs for this host (recommended if you use tags):** Tag this host in the [Tailscale admin console](https://login.tailscale.com/admin/machines) — tagged HexoKit nodes automatically delegate access control to your Tailscale ACLs.
        2. **Allow tailnet members & tagged devices on this host:** Run on the remote machine:
           `xk settings set tailscale.allow_tailnet_members true`
           *(or open Settings → Hosts → Access control → Tailnet ACLs).*
- Check `whois_test.go`:
  - Existing JSON 403 tests pass unchanged (`body["error"] == "forbidden: tailscale access restricted to node owner"`).
  - Add tests for:
    - Tagged caller JSON response includes `"hint"` mentioning tagged device + admin console + `allow_tailnet_members`.
    - Untagged different-user caller JSON response includes `"hint"` mentioning `allow_tailnet_members`.
    - Browser `Accept: text/html` on `/` returns `403`, `text/html`, properly HTML-escaped caller/owner names, and both fix instructions.
    - `/api/health` with `Accept: text/html` still returns JSON (API routes never serve HTML).

#### 2. Backend: Scheme-less `*.ts.net` in `xk hosts link` (`internal/hosts/validate.go`, `cmd/xk/hosts.go`, `api/hosts.go`)

- In `app/backend/internal/hosts/validate.go`, add `NormalizePeerOrigin(raw string) (string, error)`:
  - Trim whitespace. Reject empty or whitespace/control chars.
  - If `trimmed` has no `"://"` scheme:
    - Accept it ONLY if `"https://" + trimmed` normalizes via `NormalizeOrigin` to a valid `IsTsnetOrigin` (strictly `*.ts.net`, no credentials, no path/query/fragment — or wait: `NormalizeOrigin` strips path; reject raw strings containing `/` when scheme-less unless we want bare host only; requiring bare host `hk-mac-mini.bat-ordinal.ts.net` with optional `:port` is cleanest and avoids accidental typos like `foo/bar`!).
    - Specifically: if `!strings.Contains(trimmed, "://")`, check `IsTsnetOrigin("https://" + trimmed)` and `!strings.ContainsAny(trimmed, "/?#")`, then return `NormalizeOrigin("https://" + trimmed)`. Otherwise fall through to `NormalizeOrigin(trimmed)` (which returns the clear `"must use http:// or https://"` error for non-`*.ts.net` bare strings!).
  - Leave `NormalizeOrigin` and `ValidateOrigin` untouched and strict.
- Update `runHostsLink` in `app/backend/cmd/xk/hosts.go` and `handleHostsLink` in `app/backend/api/hosts.go` to call `hosts.NormalizePeerOrigin` instead of `hosts.NormalizeOrigin`.
- Update `hostsLinkCmd.Example` / `Long` help text in `app/backend/cmd/xk/hosts.go` to show that bare `*.ts.net` hostnames (defaulting to `https://`) and full `https://` URLs both work.
- Add unit tests in `internal/hosts/validate_test.go`, `cmd/xk/hosts_test.go`, and `api/hosts_test.go`.

#### 3. Frontend: Clarified Access Control Copy & Short Link Command

- **`app/frontend/src/components/settings-remote-this-host.tsx`** (`TailscaleAccessRow`):
  - Keep `meta="tailscale.allow_tailnet_members"` and `aria-label="Access control"` / `aria-pressed` semantics.
  - Update segmented toggle button labels:
    - `false`: `"Owner only"` (was `"Only my Tailscale account"`)
    - `true`: `"Tailnet ACLs"` (was `"Tailnet members"`)
  - Update explanatory note directly beneath the toggle:
    - When `status.tagged` is `true`: `"This node is tagged — Tailscale ACLs govern access regardless of this setting."`
    - When `status.tagged` is `false` and `!allowMembers`: `"Only untagged devices signed in to your Tailscale account can connect. Your own tagged devices require Tailnet ACLs here or tagging this host in Tailscale."`
    - When `status.tagged` is `false` and `allowMembers`: `"Any member or tagged device permitted by your Tailscale ACLs can connect."`
- **`app/frontend/src/components/settings-remote-other-hosts.tsx`** (`LinkHostPanel`):
  - Add a pure helper `formatLinkPeerTarget(canonicalUrl: string): string`:
    - If `canonicalUrl` parses as an `https:` URL with no non-default port whose hostname ends with `.ts.net`, return just `url.hostname` (e.g. `hk-mac-mini.bat-ordinal.ts.net`).
    - Otherwise (custom `http://`, non-443 port, custom non-`.ts.net` domain), return `canonicalUrl` verbatim.
  - Replace the 193-char `INSTALL_PREFIX` constant:
    - **New machine** (`variant === "new"`):
      `curl -fsSL https://hexokit.com/link | sh -s -- ${peerTarget}`
    - **Already installed** (`variant === "installed"`):
      `xk hosts link ${peerTarget}`
  - Update tests: `app/frontend/src/components/settings-remote-panel.test.tsx`, `app/frontend/tests/e2e/settings-remote.spec.ts`.

### Verification & PR Evidence (`W1`)

- `just lint`, `just test-backend`, `just test-frontend`, `just test-e2e "settings-remote"`, `just build`.
- **CLI demo** (`app/backend/tests/demo/hosts-link-short.demo` or extending existing hosts demo): `just demo <name> --before` showing `xk hosts link` accepting bare `*.ts.net` host (and `xk hosts link --help`).
- **Web demo** (`app/frontend/tests/demo/settings-hosts-link-short.demo.ts`): `just demo <name> --before` capturing Settings → Hosts (Access control copy + short Link New Host command on desktop + mobile).
- Hydrate `docs/memory/hexokit/tailscale.md`, `docs/memory/hexokit/hosts.md`, `docs/memory/hexokit/ui/dialogs-and-state.md`.

---

## Worker 2 (`W2`): `fresh-install-home-workspace`

### Goal

Give every newly installed or newly linked machine an immediate, ready-to-use terminal: on first
start of a truly fresh HexoKit daemon, seed a `home` workspace (`home` group, `home` tab at `$HOME`),
and on first open of `/` land directly inside `/home/<window>`.

### Detailed Design

#### 1. Backend: One-Time State-Home Marker (`app/backend/internal/apphome/apphome.go`)

- Add `HomeSeededPath() (string, error)` returning `stateLeaf("home-seeded")`.
- Do **not** add it to `homemigrate`'s must-move set (migrated installs already have workspaces or snapshots, so they won't trigger fresh seeding anyway).

#### 2. Backend: Fresh-Install Seeder (`app/backend/internal/daemon/seed_home.go` + `seed_home_test.go`)

- Implement `SeedHomeWorkspaceIfFresh(ctx context.Context, opts SeedHomeOptions) (seeded bool, err error)` with injectable seams (`SeedHomeOptions` or unexported struct + thin exported wrapper) so every branch is unit-tested without touching real tmux or `$HOME`:
  ```go
  const (
      DefaultHomeServer  = "home"
      DefaultHomeSession = "home"
      DefaultHomeWindow  = "home"
  )
  ```
- **Guard checklist (all must pass; any miss returns `(false, nil)` silently at Debug log)**:
  1. **Allowlist / test-rig guard**: If `strings.TrimSpace(os.Getenv("RK_SERVER_ALLOWLIST")) != ""` (or `opts.AllowlistActive`), return `(false, nil)` immediately — **do not** write the marker.
  2. **One-time marker guard**: If `opts.MarkerPath` already exists (`os.Stat` succeeds), return `(false, nil)`.
  3. **Live user-workspace guard**: Inspect `opts.LiveServers` (from `supervisor.Sockets()` / `tmux.ListServers`). Ignore infra/daemon servers (`daemon.ServerSocket` / `rk-daemon`) and test sockets (`rk-test-*`). If **any** non-daemon server is live, write the marker (best-effort, so an existing user who later kills all workspaces won't unexpectedly get `home` created) and return `(false, nil)`.
  4. **Existing snapshot/cohort guard**: If `opts.SnapStore != nil`:
     - Check `HasActiveCohort()`, `LoadShutdownCohort()` (non-nil and non-empty), and `List("")` (any live latest or tombstone).
     - If **any** snapshot history or cohort exists on disk, write the marker (best-effort) and return `(false, nil)` — this is an existing install or post-reboot machine, not a fresh install.
- **Seed action (when all 4 guards pass)**:
  1. Resolve `homeDir := tmux.ServerBirthDir()` (user `$HOME`, fallback `"/"`).
  2. Create tmux server `home` with session `home` and initial window named `home` at `homeDir`, using the existing `internal/tmux` server-birth-safe primitive (`tmux.CreateSession` or `tmux.CreateSessionForRestore` — verify exact signature in `internal/tmux/` so it applies managed `tmux.conf`, `CleanEnvForServer`, `ServerBirthDir`, and `@rk_srv_managed` birth stamp!).
     - Ensure the initial window is explicitly named `home` (e.g. `new-session -d -s home -n home -c <homeDir>` via `internal/tmux/`, or `CreateSession` + `RenameWindow` if `CreateSession` doesn't accept a window name — prefer adding/using a clean `internal/tmux/` helper with explicit argv slice per Constitution I).
  3. Write `<state>/home-seeded` atomically (`fsatomic.WriteFile`, mode `0o644`, small timestamp/version payload) **only after** session creation succeeds (if creation fails, log `slog.Warn` and return non-fatal error — daemon startup must never abort).
  4. Return `(true, nil)`.

#### 3. Backend: Wire into `serve.go` (`app/backend/cmd/xk/serve.go`)

- Call `daemon.SeedHomeWorkspaceIfFresh` in `serve.go` **after** `snapStore.ReconcileOnStartup(...)` and **before** `snapshotter.Start(ctx)` (and only when `allowBackgroundActuation` or non-allowlist production/normal serve — wait: check `allowBackgroundActuation` in `serve.go`! In `just dev` / normal `xk serve`, check how `allowBackgroundActuation` is gated so `just dev` on a clean VM works too while e2e rigs with `RK_SERVER_ALLOWLIST` are always skipped!).
- After seeding returns `seeded == true`, trigger supervisor socket discovery (or let `supervisor`'s socket watcher pick up the new `home` socket immediately; check if `supervisor.RefreshNow()` / socket scan exists so `home` appears on the very first SSE hello without waiting for the watcher poll!).

#### 4. Frontend: Snappy First-Open Landing (`app/frontend/src/components/host-overview-page.tsx`)

- Add a module-scoped boolean (per page load, resettable in tests) `let initialHomeRedirectConsumed = false;` (or a helper in `app/frontend/src/lib/initial-landing.ts` with a clean `resetInitialLandingForTest()` export).
- In `HostOverviewPage`, inside a `useEffect`:
  - Only consider redirecting when **all** of these hold:
    1. `!initialHomeRedirectConsumed`
    2. `serversLoaded` is `true`
    3. No `?settings=` search param is active (never yank a user out of `/?settings=hosts`!)
    4. Recovery offers are loaded and empty (`offers.length === 0`) — never hide post-reboot recovery offers!
    5. Non-infra workspaces (`servers.filter(s => !isInfraServer(s.name))`) consist of **exactly one** workspace, and its name is `"home"`.
    6. Attach `"home"` (`attachServer("home")`) so its sessions stream in; once `sessionsByServer.get("home")` resolves a landing window via `resolveServerLandingWindow` (remembered → active → first window):
       - Mark `initialHomeRedirectConsumed = true`
       - `navigate({ to: "/$server/$window", params: { server: "home", window: windowIdToUrlSegment(windowId) }, replace: true })`
  - If `serversLoaded` is true and the sole-`home` condition does **not** hold (e.g. multiple workspaces, or non-`home` workspace, or `?settings=`), mark `initialHomeRedirectConsumed = true` immediately so later kills down to `home` never unexpectedly bounce the user off Host Overview.
  - Because `initialHomeRedirectConsumed` flips to `true` on the first landing, explicitly clicking the Host crumb, pressing `Go to Host`, or navigating back to `/` stays on Host Overview.
- **Zero impact on existing Playwright e2e tests**: e2e fixture servers are named `rk-test-e2e-<token>-*` (never sole `"home"`), and `RK_SERVER_ALLOWLIST` disables backend seeding.

### Verification & PR Evidence (`W2`)

- Unit tests:
  - `app/backend/internal/daemon/seed_home_test.go` covering all 4 guards (allowlist skips without writing marker; existing marker skips; existing live user server writes marker & skips; existing snapshot/tombstone/cohort writes marker & skips; truly fresh start creates `home`/`home`/`home` at `$HOME` and writes marker; creation error leaves marker unwritten and is non-fatal).
  - `app/frontend/src/components/host-overview-page.test.tsx` covering: sole `home` workspace redirects to `/home/0` with `replace: true` on initial load; subsequent render of `/` does NOT re-redirect; `?settings=hosts` does NOT redirect; recovery offers present does NOT redirect; multiple workspaces or non-`home` workspace does NOT redirect.
- Playwright e2e + PR evidence:
  - Add an e2e spec + `just demo fresh-home-landing --before` (stubbing or seeding a single `home` server in the demo rig) showing `/` landing straight into the live `home` terminal tab on desktop and mobile.
- `just lint`, `just test-backend`, `just test-frontend`, `just test-e2e`, `just build`.
- Hydrate `docs/memory/hexokit/daemon-lifecycle.md`, `docs/memory/hexokit/ui/routes-and-shell.md`.

---

## Worker 3 (`W3`): `daemon-autorestore-on-reboot`

### Goal

Add an opt-in **"Autorestore on system restart"** setting (`daemon.autorestore`) under
**Settings → General → Daemon**, gated on **Daemon autostart** being enabled (supported on **both
Linux and macOS**). After a genuine OS reboot, when the daemon starts up, it automatically restores
every workspace in `.last-shutdown.json` asynchronously with **Resume agents** enabled
(`RestoreOptions{ResumeAgents: true}`).

### Detailed Design

#### 1. Backend: Settings Registry Key (`app/backend/internal/settings/settings.go`)

- Add `DaemonAutorestore bool` to `settings.Settings`.
- Register `"daemon.autorestore"` in `registry`:
  - `kind: "bool"`, `def: "false"`, `category: "general"` (check exact category enum used in `registry_test.go`!), `live: true`, `persist: true`.
  - Persists to `~/.config/hexokit/config.yaml` as `daemon.autorestore: true` (omitted when `false`, matching `tailscale.allow_tailnet_members`).
- Update `registry_test.go` and `settings_test.go` for the new key.

#### 2. Backend: Boot Autorestore Engine (`app/backend/internal/snapshot/autorestore.go` + `autorestore_test.go`)

- Add a dot-prefixed marker file inside `Store.dir`:
  ```go
  const autorestoreStateFile = ".autorestore.json"

  type AutorestoreState struct {
      BootID      string    `json:"bootId"`
      AttemptedAt time.Time `json:"attemptedAt"`
      Restored    []string  `json:"restored,omitempty"`
      Failed      []string  `json:"failed,omitempty"`
  }
  ```
  *(Dot-prefixed so `Store.List` ignores it and it can never collide with a valid tmux server name.)*
- Implement `RunAutorestoreOnBoot(ctx context.Context, opts AutorestoreOptions) AutorestoreSummary`:
  ```go
  type AutorestoreOptions struct {
      Enabled           bool
      AutostartEnabled  bool
      CurrentBootID     string
      Store             *Store
      LiveServers       []string
      PerServerTimeout  time.Duration // default 45s (covers tmux creates + agent resume sends)
      RestoreFn         func(ctx context.Context, server string, snap *Snapshot, ropts RestoreOptions) (*RestoreReport, error)
      Logger            *slog.Logger
  }
  ```
- **Decision rules (every condition tested in unit tests)**:
  1. If `!opts.Enabled || !opts.AutostartEnabled` → no-op (`Skipped: "disabled"`).
  2. If `opts.CurrentBootID == ""` → no-op (`Skipped: "unknown-boot-id"`) — never guess when `HostBootID` couldn't be read.
  3. Load `.last-shutdown.json` via `opts.Store.LoadShutdownCohort()`. If nil or `len(cohort.Servers) == 0` → no-op (`Skipped: "empty-cohort"`).
  4. **Genuine reboot check**: If `cohort.BootID == "" || cohort.BootID == opts.CurrentBootID` → no-op (`Skipped: "same-boot"`) — guarantees `xk daemon restart` or upgrade never triggers autorestore.
  5. **Once-per-boot dedupe**: Load `.autorestore.json`. If `state != nil && state.BootID == opts.CurrentBootID` → no-op (`Skipped: "already-attempted"`).
  6. Write `.autorestore.json` with `BootID: opts.CurrentBootID` *before* starting restores (or update it with final `Restored`/`Failed` after) so a crash/restart mid-restore never loops forever on the same boot!
  7. For each `server` in `cohort.Servers`:
     - Skip if `server` is already in `opts.LiveServers` (remove from shutdown cohort if live).
     - Load latest snapshot via `opts.Store.LoadLatest(server)`. If missing/error, record in `Failed` and continue.
     - Run `restoreFn(srvCtx, server, snap, RestoreOptions{ResumeAgents: true})` with `PerServerTimeout` (default `45s`, bounded by parent `ctx`).
     - On success: call `opts.Store.RemoveFromShutdownCohort(server)` and append to `Restored`; log `slog.Info`.
     - On error: **leave `server` in `.last-shutdown.json`** so it remains offered in Host Overview RECOVERY for manual inspection/retry; append to `Failed`; log `slog.Warn`.
  8. Atomically persist updated `.autorestore.json` with `Restored` and `Failed` lists.
- **Note on Constitution II (Disposable Daemon)**:
  - Autorestore is user-opted-in recovery triggered at boot from the sealed pre-shutdown backup cohort; once restored, tmux owns all live state and no live-state query ever reads from snapshots.

#### 3. Backend: Autostart Active Helper & `serve.go` Wiring

- In `app/backend/internal/daemon/autostart/autostart.go`, add a small pure helper `IsActiveSummary(summary string) bool` (or `(s Status) IsActive() bool`):
  - Returns `true` for **both** Linux `SummaryOnBoot` (`"on (boot)"`) and macOS `SummaryLoginOnly` (`"login only (not boot)"`) — i.e., `summary != "" && !strings.HasPrefix(summary, "off")`.
  - Mirrors `isAutostartEnabled` in `settings-autostart-row.tsx` so backend and frontend agree 100% on both Linux and macOS!
- In `app/backend/cmd/xk/serve.go`:
  - Right after `snapStore.ReconcileOnStartup(liveServers, bootID)` and `snapshotter.Start(ctx)` (and gated on `allowBackgroundActuation` so dev builds / e2e rigs don't unexpectedly restore the host's live servers!):
  - Check `settings.Load().DaemonAutorestore`. Only if `true`, spawn a background goroutine (never blocking HTTP listen):
    - Query `autostart.For(runtime.GOOS)` with a bounded `5s` timeout to check `st.IsActive()`.
    - If active, call `snapshot.RunAutorestoreOnBoot(ctx, ...)`.
    - When at least one server restores, notify SSE / supervisor (supervisor's socket watcher picks up new tmux sockets automatically; call `apiServer.NotifyRecoveryChanged()` or equivalent if present so Host Overview RECOVERY clears restored offers immediately!).

#### 4. Frontend: Settings → General → Daemon Row (`settings-autostart-row.tsx`, `settings-address.ts`)

- In `app/frontend/src/lib/settings-address.ts`, add:
  `autorestore: { tab: "general", section: "autorestore" }` to `SETTINGS_PLACES`.
- In `app/frontend/src/components/settings-autostart-row.tsx` (inside the existing `<SettingsTopic label="Daemon">`, directly below the `Daemon autostart` `<PreferenceRow>`):
  - Read `daemon.autorestore` from the settings registry (check how sibling rows in `settings-dialog.tsx` / `settings-general-panel.tsx` pass or access `useSettingsRegistry()`).
  - Render a second `<PreferenceRow>`:
    - `label="Autorestore on system restart"`
    - `sublabel="Automatically restore your previous workspaces and resume agent conversations when HexoKit starts after a reboot (macOS: after login)." ` (tailor subtly by `platform === "darwin"` vs `"linux"` if helpful)
    - `meta="daemon.autorestore"`
    - `scope="host"`
    - `anchor={SETTINGS_PLACES.autorestore}`
  - Toggle switch (`id="settings-daemon-autorestore-toggle"`, `data-testid="settings-daemon-autorestore-toggle"`, `role="switch"`):
    - `disabled={!enabled || autorestoreBusy}` where `enabled = isAutostartEnabled(autostart)` (true on both Linux `on (boot)` and macOS `login only (not boot)`!).
    - When `!enabled`, show a muted inline note: `"Requires Daemon autostart to be enabled."` (preserve the stored `daemon.autorestore` value when autostart is toggled off so flipping autostart back on restores the user's preference, while clearly rendering the control disabled while autostart is off).
    - Inline error feedback via `<TextSettingError>` if `commitSetting` fails.
  - Note: Check `Settings → All` table (`settings-all-panel.tsx`) — because `daemon.autorestore` is registered in `internal/settings`, it automatically appears in Settings → All with `Stored in: This host`!

### Verification & PR Evidence (`W3`)

- Unit tests:
  - `app/backend/internal/settings/registry_test.go` + `settings_test.go` (`daemon.autorestore` default, round-trip, live apply).
  - `app/backend/internal/daemon/autostart/autostart_test.go` (`Status.IsActive()` returns `true` for Linux `on (boot)` AND macOS `login only (not boot)`, `false` for all `off*` states).
  - `app/backend/internal/snapshot/autorestore_test.go`:
    - Skips when `daemon.autorestore` is `false`.
    - Skips when autostart is off.
    - Skips when `CurrentBootID == ""` or `cohort.BootID == CurrentBootID` (same boot / daemon restart).
    - Skips when `.autorestore.json` already matches `CurrentBootID` (idempotent on second daemon start in same boot).
    - On genuine reboot (`cohort.BootID != CurrentBootID`), calls `RestoreFn` with `RestoreOptions{ResumeAgents: true}` for every server in `.last-shutdown.json`, removes restored servers from `.last-shutdown.json`, leaves failed servers in `.last-shutdown.json`, and persists `.autorestore.json`.
  - `app/frontend/src/components/settings-autostart-row.test.tsx`:
    - Toggle disabled with *"Requires Daemon autostart"* note when autostart is off.
    - Toggle enabled and commits `daemon.autorestore` on Linux (`on (boot)`) AND macOS (`login only (not boot)`).
    - Turning autostart off disables the autorestore toggle without throwing.
- Playwright e2e + PR evidence:
  - Update `app/frontend/tests/e2e/settings-dialog.spec.ts` and `app/frontend/tests/demo/settings-autostart-row.demo.ts` (or new demo spec) via `just demo ... --before` showing the new `Autorestore on system restart` row under Settings → General → Daemon (disabled when autostart is off, interactive when autostart is on, desktop + mobile).
- `just lint`, `just test-backend`, `just test-frontend`, `just test-e2e "settings-dialog"`, `just build`.
- Hydrate `docs/memory/hexokit/configuration.md`, `docs/memory/hexokit/daemon-autostart.md`, `docs/memory/hexokit/layout-snapshots.md`, `docs/memory/hexokit/ui/dialogs-and-state.md`.

---

## Companion Change in `sahil87/hexokit-site` (Out-of-Repo)

- File: `sites/astro-starlight-terminal1/public/link` (deployed verbatim to `https://hexokit.com/link`):
  ```sh
  #!/bin/sh
  set -eu
  PATH="$PATH:/opt/homebrew/bin:/usr/local/bin:/home/linuxbrew/.linuxbrew/bin"
  export PATH
  if ! command -v xk >/dev/null 2>&1; then
    curl -fsSL https://hexokit.com/install | sh
  fi
  exec xk hosts link "$@"
  ```
- Shipped in its own `hexokit-site` PR alongside this plan so `https://hexokit.com/link` is live before W1 merges.
