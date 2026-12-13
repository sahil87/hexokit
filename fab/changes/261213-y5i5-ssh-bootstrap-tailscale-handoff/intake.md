# Intake: SSH Bootstrap Tailscale Handoff & Auto-Add

**Change**: 261213-y5i5-ssh-bootstrap-tailscale-handoff
**Created**: 2026-12-13

## Origin

> Execute step R6 (SSH bootstrap auto-install / --tailscale handoff / auto-add) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-12-tsnet-remote-hosts.md. Read the whole plan first (Decisions and Rules bind you), then implement only the R6 Brief.

This is **step R6 (Phase 2 — Follow-on)** of `fab/plans/sahil/26-12-12-tsnet-remote-hosts.md`. All Phase 1 prerequisites are shipped and verified on this branch:
- **R1**: Embedded `tsnet` substrate (`internal/tailnet`), `tailscale.*` settings, `WhoIs` guard, `/api/tailscale/*`, `event: tailscale`, and `canonicalUrl` on `/api/health`.
- **R2**: `xk tailscale` (`on`, `off`, `logout`, `status`, `rename`), `xk whoami` (`--json`, `-q`), and `xk doctor` `tailscale` row.
- **R3**: Shared `~/.config/hexokit/hosts.yaml` v1 (`internal/hosts`), `xk hosts` CLI, `/api/hosts*` HTTP API, and `--host` lookup (`hosts.yaml` → `remotes.yaml` → URL).
- **R4**: `Settings → Remote` UI tab (`SettingsRemotePanel`, `SettingsRemoteThisHost`, `SettingsRemoteOtherHosts`) for web + mobile.
- **R5**: Desktop Shell `hosts.yaml` direct disk sync (`app/desktop/src/hosts-yaml.ts`), `runkitShell.hosts` bridge, and `canonicalUrl` self-dedupe.

Binding decisions from the plan (do not reopen):
1. **Off by default; zero breakage for existing setups.** `remotes.yaml` stays schema `version: 1`, `rk url` stays strictly bind-derived, and boxes without Tailscale keep the existing `remotes.yaml` + `ssh -L` tunnel path unchanged.
2. **Explicit hosts only — no auto-discovery.** Hosts connect via explicit Manual, SSH-bootstrap, or (deferred) QR modes.
3. **One host list per machine (`~/.config/hexokit/hosts.yaml`), no running-daemon requirement** for Desktop Shell.
4. **Aligned with shipped Settings Scopes** (`scope="app"` in Desktop Shell, `scope="host"` in browser).

## Why

Today, onboarding a remote Linux/macOS box over SSH requires a manual multi-step dance if the user wants direct HTTPS Tailscale access instead of a laptop-bound `ssh -L` tunnel:

1. `rk remote connect <name>` always derives the remote loopback port via `rk url` and opens a local `ssh -L` tunnel window in `rk-remotes` — even when the remote box ALREADY has a ready `canonicalUrl` (`tsnet` or `tailscale serve`). That leaves users tied to a brittle local tunnel (no mobile access, breaks on laptop sleep) instead of registering the direct HTTPS URL in `hosts.yaml`.
2. Bootstrapping a fresh box with built-in Tailscale requires running `rk remote connect`, SSHing in separately to run `xk tailscale on`, copying the `xk whoami` URL, and running `xk hosts add <url>` locally.
3. **Settings → Remote → Other hosts** only supports pasting an already-reachable URL (`+ Add host`); users in the Desktop Shell or viewing their local host in a browser have no way to bootstrap and add an SSH-reachable machine from Settings without switching to the welcome page or a terminal.

Extending `rk remote connect` with automatic `whoami --json` direct-URL handoff + an opt-in `--tailscale` flag, and surfacing **Add via SSH** inside **Settings → Remote → Other hosts** (over the existing `rk remote` CLI seam), closes the loop so a brand-new SSH-only machine can go from zero to a registered direct HTTPS peer in one step while keeping pure SSH-tunnel hosts 100% intact.

## What Changes

### 1. Remote SSH Bootstrap, `whoami` Probe & `--tailscale` Handoff (`app/backend/internal/remote/`)

Extend `internal/remote/` while keeping its pure-core + package-seam architecture (`runCmdFn`, `runCmdStreamFn`, `tmuxRunFn`, `tmuxOutputFn`, `tmuxVersionFn`, `dialFn`, plus new `hostsProbeFn` / `hostsPathFn` or explicit path/client parameters) and Constitution I invariants (fixed compile-time remote command literals, `exec.CommandContext` with explicit timeouts, zero user input interpolated into remote shell strings):

- **Fixed remote command literals (`app/backend/internal/remote/ssh.go`)**:
  - Add:
    ```go
    remoteWhoamiJSONCmd  = remotePathPrefix + " rk whoami --json"
    remoteTailscaleOnCmd = remotePathPrefix + " rk tailscale on"
    ```
  - Add timeout constant:
    ```go
    // sshTailscaleOnTimeout bounds remote `rk tailscale on` (5m default wait + SSH overhead).
    sshTailscaleOnTimeout = 5*time.Minute + 30*time.Second
    ```
  - Add a streaming subprocess seam `runCmdStreamFn` (defaulting to `runCmdStreamImpl`) and `sshExecStream(ctx, target, remoteCmd, timeout, onStderrLine func(string)) execResult`:
    - Runs `ssh -o BatchMode=yes -o ConnectTimeout=5 <target> <remoteCmd>` under `context.WithTimeout(ctx, timeout)`.
    - Reads remote `stderr` incrementally line-by-line (e.g. `bufio.Scanner`) and calls `onStderrLine(line)` as each non-empty trimmed line arrives (also buffering stderr for error tails), while capturing `stdout` in full.
    - This relays `rk tailscale on`'s live login URL (`https://login.tailscale.com/a/...`), Tailnet Lock signing command, admin approval URL, and `"Waiting for HTTPS certificate..."` messages immediately to the local terminal or UI stream.

- **Remote `whoami --json` parser (`app/backend/internal/remote/ssh.go`)**:
  - Parse the `{"ok": true, "result": {"canonicalUrl", "name", "hostname", "transport", "daemonRunning"}}` envelope emitted by `rk whoami --json`.
  - Pure helper `parseRemoteWhoami(stdout string) (remoteWhoami, bool)` — returns `(info, true)` when `ok == true` and JSON decodes cleanly; malformed/missing/older-rk output returns `(_, false)` so callers degrade silently to the existing tunnel path without failing connect.

- **`ConnectOptions` & `ConnectWithOptions` (`app/backend/internal/remote/connect.go`)**:
  - Keep existing `Connect(ctx, storePath, nameOrTarget, localVersion, progress)` signature as a thin wrapper calling `ConnectWithOptions` with zero-value options (so all existing callers, including `rk daemon restart --full`, keep working identically).
  - Add `ConnectOptions`:
    ```go
    type ConnectOptions struct {
        // Tailscale invokes `rk tailscale on` on the remote when it has no ready
        // canonicalUrl yet, relaying login/cert progress locally and registering
        // the resulting canonicalUrl in local hosts.yaml.
        Tailscale bool
        // HostsPath overrides ~/.config/hexokit/hosts.yaml (defaults to hosts.DefaultPath()).
        HostsPath string
        // HTTPClient overrides the HTTP client used to probe direct tailnet reachability.
        HTTPClient *http.Client
        // SelfCanonicalURL and SelfOrigins identify the local host for self-dedupe.
        SelfCanonicalURL string
        SelfOrigins      []string
    }
    ```
  - Extend `ConnectResult` with additive fields:
    ```go
    type ConnectResult struct {
        Remote        Remote
        Origin        string          // final origin: direct canonicalUrl OR http://127.0.0.1:<local_port>
        RemoteVersion string
        Installed     bool
        Updated       bool
        DirectURL     string          // non-empty when handoff selected a direct canonicalUrl
        Transport     hosts.Transport // tailnet | https | http | ssh
        HostName      string          // registered hosts.yaml name (or Remote.Name on ssh path)
        AddedToHosts  bool            // true when hosts.yaml was created/updated
        Warning       string          // non-fatal warning (e.g., direct URL registered but not locally reachable)
    }
    ```
  - **Target resolution & tmux floor gate**:
    - When `opts.Tailscale` is `false` (default):
      - Keep the existing local tmux 3.4 floor gate at entry before any SSH (`TestConnect_BelowFloorRefusesBeforeAnySubprocess` contract stays intact).
      - Load `remotes.yaml` and resolve `f.Find(nameOrTarget)` — if absent, error with `"no remote named %q — register it first: rk remote add <target>"`.
    - When `opts.Tailscale` is `true`:
      - Do NOT require local tmux ≥ 3.4 (no local tmux tunnel is opened on the `--tailscale` path).
      - Try `Load(storePath)` + `f.Find(nameOrTarget)` if `storePath` exists; if not registered in `remotes.yaml`, validate `nameOrTarget` with `validate.ValidateRemoteTarget` (rejecting hostile `-o...` targets before any SSH!), derive fallback name via `DefaultName(nameOrTarget)`, and proceed directly without mutating `remotes.yaml`.
  - **Bootstrap & daemon steps (1–4)**: unchanged — probe `rk --version`, install when missing (`remoteInstallCmd`), auto-update when older (never downgrade), `rk daemon start` (already-up counts as success).
  - **Step 4b — Direct Tailscale probe (`rk whoami --json`)**:
    - Run `sshExec(ctx, target, remoteWhoamiJSONCmd, sshProbeTimeout)`.
    - If `sshUnreachable`, return `authFailureError`.
    - If `whoami` succeeds and yields a valid normalized `canonicalUrl` (ready `tsnet` or `tailscale serve`):
      - Verify local direct reachability via `hosts.Probe(ctx, opts.HTTPClient, canonicalURL)` (5 s timeout).
      - **If reachable**:
        - Check `hosts.IsSelf(canonicalURL, info.CanonicalURL, opts.SelfCanonicalURL, opts.SelfOrigins)` — if self, refuse with a clear error rather than registering self.
        - Auto-register/update `canonicalURL` in local `hosts.yaml` via `hosts.Update` (idempotent on URL match, updates `canonical_url`, resolves name precedence: registered `r.Name` → `hosts.DeriveName` from probed health / `whoami.Name` → `DefaultName(target)`).
        - Emit progress: `progress("direct access verified at %s — saved to hosts.yaml as %s", canonicalURL, hostName)`.
        - Return `ConnectResult` with `Origin: canonicalURL`, `DirectURL: canonicalURL`, `Transport: hosts.ClassifyTransport(canonicalURL)`, `HostName: hostName`, `AddedToHosts: true`. Skip steps 5–7 (`rk url` and `ssh -L` tunnel are NOT needed; any existing `remotes.yaml` entry is left untouched).
      - **If NOT locally reachable**:
        - When `opts.Tailscale` is `false`: emit progress `progress("remote has canonical URL %s, but it is not directly reachable from this machine — falling back to SSH tunnel", canonicalURL)` and fall through cleanly to steps 5–7 (`rk url` + `ssh -L` tunnel).
        - When `opts.Tailscale` is `true`: check `hosts.IsSelf`, still register `canonicalURL` in `hosts.yaml` (the user explicitly requested `--tailscale` handoff), set `res.Warning = fmt.Sprintf("registered %s in hosts.yaml, but could not verify direct reachability from this machine (%v)", canonicalURL, probeErr)`, emit the warning via `progress`, and return `Origin: canonicalURL`.
  - **Step 4c — `--tailscale` activation (only when `opts.Tailscale == true` and Step 4b found no ready `canonicalUrl`)**:
    - Emit `progress("enabling built-in Tailscale on %s…", displayName)`.
    - Run `sshExecStream(ctx, target, remoteTailscaleOnCmd, sshTailscaleOnTimeout, func(line string) { progress("%s", line) })`.
    - On `sshUnreachable`, return `authFailureError`; on non-zero exit, return error carrying stderr tail.
    - Extract the canonical URL from stdout (final non-empty line, validated via `hosts.NormalizeOrigin`). If stdout lacks a valid HTTPS URL, fall back once to `sshExec(ctx, target, remoteWhoamiJSONCmd, sshProbeTimeout)`; if still empty, return an actionable error.
    - Best-effort `hosts.Probe(ctx, opts.HTTPClient, canonicalURL)` (5 s timeout) to verify direct reachability and learn `instanceName`/`hostname`; check `hosts.IsSelf`; register/update in local `hosts.yaml` via `hosts.Update`. If probe failed, record `res.Warning` and emit via `progress` while still succeeding with `Origin: canonicalURL`.
    - Return `ConnectResult` with `Origin: canonicalURL`, `DirectURL: canonicalURL`, `Transport: hosts.ClassifyTransport(canonicalURL)`, `HostName: hostName`, `AddedToHosts: true`.
  - **Steps 5–7 (SSH tunnel fallback — unchanged when `opts.Tailscale == false` and no reachable direct URL)**:
    - `rk url` port derivation → foreign-squatter check → tmux `rk-remotes` tunnel window → TCP readiness wait → return `http://127.0.0.1:<local_port>`.

### 2. CLI Surface (`app/backend/cmd/rk/remote.go`)

- Keep the exact six `rk remote` subcommands (`add`, `connect`, `list`, `status`, `disconnect`, `remove`) — no `update` verb.
- Add `--tailscale` bool flag (default `false`) to `rk remote connect <name|target>`:
  - Usage: `rk remote connect <name|target> [--tailscale]`
  - Update `remoteConnectCmd.Long` to document:
    1. Automatic `rk whoami --json` probe after starting the remote daemon — when direct tailnet/HTTPS access succeeds, registers the host in `hosts.yaml` and prints the canonical URL without opening an `ssh -L` tunnel.
    2. `--tailscale` — accepts a registered remote OR a direct SSH target (`user@host` / SSH alias), runs `rk tailscale on` on the remote (relaying login URLs and cert progress to stderr), and auto-adds the resulting canonical URL to local `hosts.yaml`.
    3. Boxes without Tailscale keep the existing `remotes.yaml` + `ssh -L` tunnel path unchanged.
- Wire `runRemoteConnect` to `remote.ConnectWithOptions`:
  - Pass `HostsPath` from `hostsPathFn()` (reusing `cmd/rk/hosts.go`'s package seam for test isolation) and `HTTPClient` from `hostsHTTPClientFn` plus local self identity (best-effort from `selfHealthFn`) for self-dedupe.
  - Preserve Principle 9 data-vs-chatter split:
    - All progress, installed/updated notes, login URLs, and warnings write via `sink.Notef` (stderr, dropped by `--quiet` / `-q`).
    - Only the final origin URL (`res.Origin` — either `https://<fqdn>` or `http://127.0.0.1:<port>`) writes via `sink.Dataf("%s\n", res.Origin)` (stdout, survives `--quiet`).
- Verify conformance against `shll standards principles` and `shll standards help-dump`, and update any `docs/site/skill/` topic that documents `rk remote`.

### 3. Local-Host Browser Streaming API (`app/backend/api/hosts.go`, `router.go`, `app/frontend/src/api/client.ts`)

- Add `POST /api/hosts/connect-ssh` (`handleHostsConnectSSH`, uniform POST per Constitution IX):
  - **Local-host security gate**:
    - Reject non-loopback requests with `403 {"error":"SSH bootstrap is only available when viewing the local host"}` — checks `isLoopbackRemoteAddr(r.RemoteAddr)` AND that `X-Forwarded-For` is empty (preventing proxied or `tsnet` remote callers from triggering local SSH).
    - Reject on `runtime.GOOS == "windows"` with `400 {"error":"SSH bootstrap is not supported on Windows"}`.
  - **Input validation before any exec (Constitution I)**:
    - JSON body: `{"target": "<ssh-target>", "tailscale": false}`.
    - Trim `target`; validate with `validate.ValidateRemoteTarget(target)` — `400` on invalid or empty target before spawning any subprocess.
  - **Execution via the existing `rk remote` CLI seam (Constitution III)**:
    - Uses injectable seam `s.hostsConnectSSHFn` (defaulting to spawning `resolveSelfPathFn()` via `exec.CommandContext` under a bounded `hostsConnectSSHTimeout = 10 * time.Minute` context derived from `r.Context()` so client disconnect cancels the subprocess cleanly):
      - When `tailscale == true`: runs `[selfPath, "remote", "connect", target, "--tailscale"]`.
      - When `tailscale == false`: runs `[selfPath, "remote", "add", target]` (parsing `Name:`/`Local:`), then `[selfPath, "remote", "connect", name]`.
    - Streams `Content-Type: application/x-ndjson` (`Cache-Control: no-cache`, `X-Content-Type-Options: nosniff`), flushing each JSON line via `http.Flusher`:
      ```json
      {"type":"progress","line":"connecting to buildbox…"}
      {"type":"progress","line":"Sign in to Tailscale:"}
      {"type":"progress","line":"  https://login.tailscale.com/a/123456"}
      {"type":"done","origin":"https://hk-buildbox.tail1234.ts.net","name":"buildbox","transport":"tailnet","warning":""}
      ```
      or on failure:
      ```json
      {"type":"error","error":"ssh to user@box failed non-interactively..."}
      ```
- Add typed streaming client `connectSshHost({ target, tailscale }, onProgress, signal)` in `app/frontend/src/api/client.ts` reading the NDJSON body incrementally via `ReadableStream` + line splitter.

### 4. Desktop Shell Handoff & `runkitShell.hosts` SSH Bridge (`app/desktop/src/`)

- **Pure parsing helpers (`app/desktop/src/remote-host.ts` + `remote-host.test.ts`)**:
  - Add pure helper `classifyConnectOrigin(origin: string, tunnelOrigin?: string): "direct" | "tunnel"` — returns `"direct"` when `origin` is a non-loopback `http(s)` origin (e.g. `https://hk-box.tail1234.ts.net`) or differs from the SSH tunnel origin; `"tunnel"` for the `http://127.0.0.1:<lp>` tunnel origin.
  - Add pure helper `extractTailscaleAuthUrl(line: string): string | null` (optional shared/mirrored helper if needed in welcome/shell) and keep `parseRemoteAddOutput`, `parseConnectOrigin`, `createLineSplitter` electron-free and covered under `node --test`.
- **Direct-handoff handling in `connectRemoteHost` (`app/desktop/src/main.ts`)**:
  - Support options `{ tailscale?: boolean; switchToHost?: boolean }` (default `{ tailscale: false, switchToHost: true }` for welcome page, `{ switchToHost: false }` for Settings → Remote):
    - When `tailscale` is `true`: invoke `runRkStreaming(["remote", "connect", target, "--tailscale"], RK_REMOTE_CONNECT_TIMEOUT_MS, onProgress)` directly (no `rk remote add` required).
    - When `tailscale` is `false`: invoke `runRk(["remote", "add", target])` then `runRkStreaming(["remote", "connect", info.name], ...)`.
    - Classify the returned `origin` via `classifyConnectOrigin`:
      - **`"direct"` (Tailscale handoff succeeded)**:
        - Run `reconcileHostsYaml()` so the entry written to `hosts.yaml` by `rk remote connect` is immediately imported into `hosts.json` (preserving `id` and viewer metadata).
        - Best-effort `pingServer(origin)` to populate `accentColor` / `canonicalUrl` if reachable (without failing if the user enrolled a box with `--tailscale` from a non-tailnet machine).
        - Never tag the entry with `remote: info.name` and never call `markRemoteConnected` (it is a direct/tailnet host, not an SSH tunnel).
        - Rebuild menu, broadcast `servers:changed`, and if `switchToHost` is true, call `switchToHost(win, host.id)`.
      - **`"tunnel"` (SSH tunnel fallback)**:
        - Keep existing flow: `pingServer(origin)` gate → `markRemoteConnected(info.name)` → dedupe on `remote === info.name` → `addHost(userDataDir(), info.name, origin, info.name, { setActive: switchToHost, yamlPath: resolveHostsYamlPath() })` → rebuild menu + broadcast `servers:changed` (+ `switchToHost` when `switchToHost` is true).
  - Also fix the existing known gap where `connected.notInstalled` returned raw error instead of `"The HexoKit daemon is not installed on this machine"`.
- **Additive `runkitShell.hosts` SSH bridge (`app/desktop/src/preload.ts`, `main.ts`, `app/frontend/src/lib/shell.ts`)**:
  - Expose on `runkitShell.hosts`:
    - `connectSsh(payload: { target: string; tailscale?: boolean; switchToHost?: boolean })` → `ipcRenderer.invoke("hosts:connect-ssh", payload)`
    - `onSshProgress(handler: (line: string) => void): () => void` → subscribes to `"hosts:ssh-progress"` and returns an unsubscribe disposer.
  - Main-side `ipcMain.handle("hosts:connect-ssh", ...)`:
    - Gated with `isHostsMutationSender(event)` (registered host origins + welcome) and rejected on `process.platform === "win32"`.
    - Validates payload (`target` non-empty string, optional boolean `tailscale` and `switchToHost` defaulting to `false`).
    - Streams progress lines to `event.sender.send("hosts:ssh-progress", line)` while `connectRemoteHost` runs, returning `{ ok: true, host, origin, transport, warning? } | { ok: false, error }`.
  - Structural narrowing in `app/frontend/src/lib/shell.ts`:
    - `canConnectShellSsh()`: true when `runkitShell.hosts.connectSsh` and `onSshProgress` are functions (additive — older shells gracefully omit the **Add via SSH** button in Settings without breaking existing `hosts.*` functionality).
    - `connectShellSsh(input)` and `onShellSshProgress(handler)`.

### 5. `Settings → Remote → Other hosts` — **Add via SSH** UI (`app/frontend/src/components/`)

- Update `SettingsRemotePanel` (`settings-remote-panel.tsx`) and `SettingsRemoteOtherHosts` (`settings-remote-other-hosts.tsx`):
  - Determine `canAddViaSsh`:
    - In Desktop Shell (`surface === "shell"`): `canConnectShellSsh() && shellInfo()?.platform !== "win32"`.
    - In browser (`surface === "browser"`): `hostReach(window.location.origin).kind === "local"` AND daemon OS (`self.os` from `GET /api/hosts`) is not `"windows"`.
    - Hidden when viewing a remote host in a plain browser (e.g., phone or remote Tailscale tab) or on Windows.
  - Render an **Add via SSH** button beside `+ Add host` in the **Other hosts** header (mutually exclusive inline forms so only one form is open at a time).
  - Inline `AddSshHostForm` (`data-testid="add-ssh-host-form"`):
    - **SSH target** text input (`id="add-ssh-target"`, placeholder `user@box or ssh-alias`), Enter submits.
    - **Enable built-in Tailscale (`--tailscale`)** checkbox (`id="add-ssh-tailscale"`, unchecked by default per Core Principle 1 — off by default) with concise helper text explaining that a box already running Tailscale automatically uses its direct HTTPS URL, and checking this enables built-in Tailscale during bootstrap.
    - **Connect** and **Cancel** buttons (`Cancel` aborts an in-flight browser fetch via `AbortController` and closes the form when idle).
    - **Live progress panel** (`data-testid="add-ssh-progress"`):
      - Renders streamed progress lines in order as they arrive.
      - Extracts any `https://...` login/admin URL in a progress line (validated with `safeHttpUrl`) and renders a clickable external link (`target="_blank" rel="noopener noreferrer"`) + `CopyValueButton`, and renders `tailscale lock sign ...` lines with a `CopyValueButton`, so interactive Tailscale enrollment works smoothly from Settings on both desktop and mobile viewports.
    - **Completion & errors**:
      - On success: refreshes the host list (`onShellHostsRefresh()` in shell, `onAddedBrowserHost(warning)` in browser), closes the form, and surfaces any non-fatal `warning` via the existing status banner.
      - On failure: renders the actionable error inline (`TextSettingError`), preserving the target input and progress log so the user can read the `ssh <target>` hint and retry.
  - Command palette (Constitution V): existing `Settings: Remote` opens the Remote tab; confirm all new controls in the form are fully keyboard-reachable (Tab / Enter / Space / Escape).

## Affected Memory

- `run-kit/remote-hosts`: (modify) Document `rk remote connect`'s `whoami --json` direct-Tailscale handoff, `--tailscale` flag (including unregistered targets and local tmux-floor exemption on the non-tunnel path), streaming stderr relay, `hosts.yaml` auto-add, and `ConnectWithOptions`.
- `run-kit/hosts`: (modify) Note `rk remote connect` as an additional writer to `hosts.yaml` via `hosts.Update` and `POST /api/hosts/connect-ssh` local-host streaming seam.
- `run-kit/api-and-sockets`: (modify) Add `POST /api/hosts/connect-ssh` (loopback-only NDJSON streaming endpoint wrapping `rk remote`).
- `run-kit/desktop-shell`: (modify) Document direct-origin handoff in `connectRemoteHost` (no `remote` tag on direct Tailscale URLs, `hosts.yaml` reconciliation) and additive `runkitShell.hosts.{connectSsh,onSshProgress}` channels.
- `run-kit/ui/dialogs-and-state`: (modify) Document **Add via SSH** inside `Settings → Remote → Other hosts` (visibility rules, `--tailscale` checkbox, streamed progress with clickable Tailscale auth links).
- `run-kit/toolkit-standards`: (modify) If `help-dump` fixtures or `docs/site/skill/` topics change for `rk remote connect --tailscale`.

## Impact

- **Backend Go (`app/backend/`)**:
  - `internal/remote/ssh.go`, `internal/remote/connect.go`, `internal/remote/ssh_test.go`, `internal/remote/connect_test.go`
  - `cmd/rk/remote.go`, `cmd/rk/remote_test.go`
  - `api/hosts.go`, `api/router.go`, `api/hosts_test.go`
  - `app/backend/tests/demo/ssh-tailscale-handoff.demo` (CLI Before/After transcript)
- **Desktop Shell (`app/desktop/`)**:
  - `src/remote-host.ts`, `src/remote-host.test.ts`
  - `src/preload.ts`, `src/main.ts`
  - `tests/e2e/ssh-tailscale-handoff.spec.ts` (with `Proves:`/`Steps:` JSDoc comments)
  - `tests/demo/ssh-tailscale-handoff.demo.ts` (shell recording — required per Constitution § PR Evidence)
- **Frontend SPA (`app/frontend/`)**:
  - `src/api/client.ts`, `src/api/client.test.ts`
  - `src/lib/shell.ts`, `src/lib/shell.test.ts`
  - `src/components/settings-remote-panel.tsx`, `src/components/settings-remote-other-hosts.tsx`, `src/components/settings-remote-panel.test.tsx`
  - `tests/e2e/settings-remote-ssh.spec.ts` (with `Proves:`/`Steps:` JSDoc comments)
  - `tests/demo/ssh-tailscale-handoff.demo.ts` (web desktop + mobile recordings)
- **Docs**:
  - `docs/site/skill/` (if `rk remote` is listed there)
  - Memory files listed in § Affected Memory (hydrated in hydrate stage)

## Open Questions

None — all architectural choices are bounded by `fab/plans/sahil/26-12-12-tsnet-remote-hosts.md` and existing R1–R5 contracts.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | `rk remote connect <target> --tailscale` accepts both registered remotes and unregistered SSH targets (validated via `ValidateRemoteTarget`) without mutating `remotes.yaml`, while plain `connect` without `--tailscale` still requires `rk remote add` | Plan Goal explicitly shows `rk remote connect user@box --tailscale` as a single command, while existing `connect_test.go` asserts unregistered targets error with the `rk remote add` hint when connecting via tunnel | S:85 R:85 A:90 D:85 |
| 2 | Certain | Plain `rk remote connect` keeps the entry local tmux ≥ 3.4 floor gate intact, while `--tailscale` bypasses it because no local tmux tunnel window is ever created | Preserves `TestConnect_BelowFloorRefusesBeforeAnySubprocess` security contract while allowing `--tailscale` onboarding on thin machines without tmux 3.4 | S:80 R:90 A:90 D:85 |
| 3 | Confident | Direct handoff verifies local reachability via `hosts.Probe` (5 s) before skipping the `ssh -L` tunnel: without `--tailscale`, an unreachable remote `canonicalUrl` warns and falls back to the SSH tunnel; with `--tailscale`, it registers the `canonicalUrl` in `hosts.yaml` with a non-fatal reachability warning | Plan specifies "no permanent `ssh -L` tunnel needed when direct tailnet access succeeds"; fallback prevents breaking non-tailnet clients, while `--tailscale` succeeds even when enrolling a headless box from a non-tailnet bastion | S:75 R:75 A:80 D:70 |
| 4 | Certain | Remote commands `remoteWhoamiJSONCmd` and `remoteTailscaleOnCmd` are compile-time fixed literals prefixed with `remotePathPrefix`, streamed over `ssh -o BatchMode=yes -o ConnectTimeout=5` via `exec.CommandContext` | Constitution I forbids interpolating user input into remote shell commands; `rk tailscale on` already streams login URLs and cert progress to stderr and emits the bare cert-gated URL to stdout | S:85 R:85 A:90 D:85 |
| 5 | Confident | Auto-added `hosts.yaml` entry name prefers registered `remotes.yaml` name → `hosts.DeriveName` (probed health / `whoami.Name`) → `remote.DefaultName(target)`, checks `hosts.IsSelf`, and updates idempotently on URL match | Matches `internal/hosts` validation/dedupe rules and preserves user-chosen names for existing `remotes.yaml` entries | S:70 R:80 A:80 D:75 |
| 6 | Certain | Browser local-host "Add via SSH" uses `POST /api/hosts/connect-ssh` gated to loopback clients (`isLoopbackRemoteAddr`, no `X-Forwarded-For`, non-Windows), wrapping the local `rk remote` CLI seam and streaming NDJSON progress lines | Satisfies Constitution IX (uniform POST), Constitution III (wraps `rk remote`), Code Quality (no client polling), and Plan R6's "(when running in Desktop Shell or viewing the local host)" security boundary | S:80 R:80 A:85 D:80 |
| 7 | Certain | Desktop Shell exposes additive `runkitShell.hosts.{connectSsh,onSshProgress}` (non-switching by default in Settings → Remote) and handles direct-URL handoff in `connectRemoteHost` without attaching the `remote` SSH-tunnel tag | Matches R5's additive `runkitShell.hosts` bridge, prevents direct Tailscale entries from triggering SSH tunnel healing, and keeps Settings → Remote non-switching | S:80 R:85 A:85 D:80 |
| 8 | Confident | The **Enable built-in Tailscale (`--tailscale`)** checkbox in the Settings **Add via SSH** form defaults to unchecked | Aligns with Plan Core Principle 1 ("Off by default; zero breakage for existing setups"); boxes already running Tailscale still auto-handoff to their direct URL even when unchecked | S:65 R:90 A:75 D:70 |

8 assumptions (5 certain, 3 confident, 0 tentative, 0 unresolved).
