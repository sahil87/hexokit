# Intake: Retire SSH Tunnels & Move One-Shot SSH Bootstrap to `rk hosts bootstrap`

**Change**: 261214-v4qs-retire-ssh-tunnels-hosts-bootstrap
**Created**: 2026-12-14

## Origin

> Execute step R9 (Retire SSH tunnels (rk remote, remotes.yaml, 3100–3199) & move one-shot SSH bootstrap to rk hosts bootstrap) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-12-tsnet-remote-hosts.md. Read the whole plan first (Decisions and Rules bind you), then implement only the R9 Brief.

One-shot invocation of `/fab-new` executing Step **R9** of `fab/plans/sahil/26-12-12-tsnet-remote-hosts.md` (R1–R6 and R8 are already merged on `main`; HEAD is `fcb740e70`). Binding decisions from the plan's *Decisions already taken* table:

- **Retire SSH tunnels**: remove `rk remote`, `~/.config/rk/remotes.yaml` integration, the `rk-remotes` sibling tmux session, the `3100–3199` tunnel port block, `HostEntry.remote`, and Desktop Shell SSH tunnel heal.
- **Keep one-shot SSH bootstrap → `tsnet`**: move it to `rk hosts bootstrap <ssh-target>` + **Add via SSH** in `Settings → Remote` (and the welcome page's SSH rung), always enrolling into built-in Tailscale / direct `canonicalUrl` with zero tunnel fallback.
- **`rk url` remains strictly bind-derived** (`http://127.0.0.1:<port>`) for local daemon scripts and `rk doctor`.

## Why

1. **Duplicate host stores and surfaces.** With embedded `tsnet` (R1–R5), SSH-to-`tsnet` handoff (R6), and single-address `*.ts.net` auto-switch (R8) shipped, HexoKit hosts connect directly over HTTPS/Tailscale via `~/.config/hexokit/hosts.yaml`. Keeping the legacy SSH tunnel subsystem (`rk remote`, `~/.config/rk/remotes.yaml`, `rk-remotes` tmux windows, reserved ports `3100–3199`, `HostEntry.remote`, `readOnly` SSH rows, tunnel heal in Desktop Shell, `remotes` rows on the Host System card) doubles the host-store, CLI, API, and UI surface for a rarely used transport.
2. **Ongoing maintenance and UX complexity.** Every host feature (`--host`, `xk hosts list/check/remove`, `GET /api/hosts`, `Settings → Remote`, Desktop Shell `hosts.ts`/`recover.ts`/`web-proxy.ts`/`main.ts`, `daemon restart --full`, `portpolicy`, `shell-strip.ts`) has to carry special-case branches for SSH tunnel loopback origins (`127.0.0.1:3100–3199`), read-only rows pointing to `rk remote remove`, and an "Enable built-in Tailscale (--tailscale)" checkbox that implies tunneling is the default.
3. **Why keep one-shot SSH bootstrap under `rk hosts bootstrap`.** Installing `rk`, starting the daemon, and running `rk tailscale on` over SSH is still the fastest way to onboard a brand-new remote VM onto a tailnet. Moving that one-shot flow into `internal/hosts` + `rk hosts bootstrap <ssh-target>` preserves the valuable onboarding workflow while leaving HexoKit with **one host store (`hosts.yaml`)** and **one host CLI (`rk hosts`)**.

## What Changes

### 1. Move One-Shot SSH Bootstrap → `tsnet` into `internal/hosts` & `rk hosts bootstrap`

- **New file `app/backend/internal/hosts/bootstrap.go`** (plus `bootstrap_test.go`, moving pure SSH bootstrap helpers from `internal/remote/{ssh.go,connect.go,name.go}`):
  - Keeps `internal/hosts` a pure leaf package (imports only stdlib + `rk/internal/updatecheck` + `rk/internal/validate`; **no** `internal/tmux`, `internal/daemon`, `internal/settings`, or `api` imports — no tmux ≥3.4 floor gate is needed because no local tmux tunnel window is ever created).
  - Preserves Constitution I security posture verbatim:
    - All subprocess calls use `exec.CommandContext` with explicit argv slices and per-step timeouts (`sshProbeTimeout = 20s`, `sshInstallTimeout = 5m`, `sshDaemonStartTimeout = 60s`, `sshTailscaleOnTimeout = 5m30s`).
    - SSH invocation always passes `BatchMode=yes`, `ConnectTimeout=5`, `--`, `<target>`, `<fixed-literal-command>`.
    - Strict target validation via `validate.ValidateRemoteTarget(target)` (non-empty, leading-`-` rejection, `ValidateSSHHost`).
    - Fixed PATH-prefixed literal remote commands (`PATH="$PATH:/opt/homebrew/bin:/usr/local/bin:/home/linuxbrew/.linuxbrew/bin" rk ...`) — never string-interpolating user input:
      - `rk --version`
      - `curl -fsSL https://shll.ai/install | sh -s -- run-kit`
      - `rk daemon start`
      - `rk whoami --json`
      - `rk tailscale on`
  - Public API in `internal/hosts`:
    - `DefaultNameFromTarget(target string) (string, error)` (extracted from `internal/remote/name.go`: text after last `@`, `.` → `-`, validated with `hosts.ValidateName`).
    - `VersionOlder(remoteVer, localVer string) bool` (extracted from `internal/remote/ssh.go`: semver comparison, `"dev"` skips).
    - `BootstrapOptions`: `{ Name string, HostsPath string, HTTPClient *http.Client, SelfCanonicalURL string, SelfOrigins []string }`.
    - `BootstrapResult`: `{ Name string, URL string, CanonicalURL string, Transport Transport, RemoteVersion string, Installed bool, Updated bool, Probed bool, Existing bool, Warning string }`.
    - `Bootstrap(ctx context.Context, target, localVersion string, opts BootstrapOptions, progress func(format string, a ...any)) (BootstrapResult, error)`:
      1. Validate `target` (`validate.ValidateRemoteTarget`) and optional `opts.Name` (`hosts.ValidateName`). Derive fallback display name for progress messages via `DefaultNameFromTarget` (falling back to `target` if `--name` is supplied).
      2. Probe `rk --version` over SSH; map SSH auth/host-key/network failures cleanly.
      3. If `rk` is missing, install via `curl -fsSL https://shll.ai/install | sh -s -- run-kit` and re-probe version (`Installed = true`).
      4. Else if `VersionOlder(remoteVer, localVersion)`, run the installer to upgrade (`Updated = true`; never downgrade; `"dev"` skips).
      5. Ensure remote daemon is running (`rk daemon start`; `already running` / `already serving on` count as success).
      6. Probe `rk whoami --json` on the remote. If it returns a ready HTTPS `canonicalUrl` (normalized via `NormalizeOrigin`), reuse it directly.
      7. Otherwise stream `rk tailscale on` over SSH (relaying each stderr line — including Tailscale login URLs, Tailnet Lock signing commands, and cert progress — to `progress`), extract the normalized HTTPS `canonicalUrl` from stdout (falling back once to `rk whoami --json`). If `rk tailscale on` fails, is cancelled, or yields no canonical HTTPS URL, **fail cleanly with an actionable error — no SSH tunnel fallback**.
      8. Best-effort local reachability probe `hosts.Probe(ctx, opts.HTTPClient, canonicalURL)` (5 s timeout). Check `hosts.IsSelf(canonicalURL, targetCanonical, opts.SelfCanonicalURL, opts.SelfOrigins)` and refuse self-registration.
      9. Atomically save/update `~/.config/hexokit/hosts.yaml` via `hosts.Update`:
         - Name precedence: explicit `opts.Name` → `hosts.DeriveName(healthInfo)` → `hosts.DeriveName(whoami)` → `DefaultNameFromTarget(target)`.
         - Re-bootstrapping an already registered URL is idempotent (updates `canonical_url` if changed; errors if an explicit `--name` conflicts with the existing name or if the derived name collides with a different URL).
      10. If local `hosts.Probe` failed, still register and attach a non-fatal `Warning` (`registered <url> in hosts.yaml, but could not verify direct reachability from this machine (<err>)`).
- **New CLI subcommand `rk hosts bootstrap <ssh-target> [--name NAME] [--json]`** in `app/backend/cmd/rk/hosts.go`:
  - Registered on `hostsCmd` with `Args: usageArgs(cobra.ExactArgs(1))`, `SilenceUsage: true`, `--name`, `--json` (and inherits global `--quiet`).
  - Progress lines write to stderr via `sink.Notef` (dropped under `--quiet`).
  - Under `--json`, emits the standard `sink.JSONResult(hostsBootstrapJSONResult{...})` envelope on stdout (and `sink.JSONError` on operational failure).
  - Under human mode, emits the canonical HTTPS URL on stdout via `sink.Dataf("%s\n", res.URL)` so scripts can do `url=$(xk hosts bootstrap user@box -q)`.
  - Update `hostsCmd` `Long:` and `Example:` blocks and `help-dump` tests (`hosts_test.go`) to include `bootstrap` and remove all `remotes.yaml` / `rk remote` prose.

### 2. Retire the SSH Tunnel Subsystem in Backend (`app/backend/`)

- **Delete `app/backend/cmd/rk/remote.go` and `app/backend/cmd/rk/remote_test.go`**; remove `rootCmd.AddCommand(remoteCmd)` from `app/backend/cmd/rk/root.go`.
- **Delete `app/backend/internal/remote/`** (all files: `connect.go`, `connect_test.go`, `main_test.go`, `name.go`, `name_test.go`, `ports.go`, `ssh.go`, `ssh_test.go`, `status.go`, `store.go`, `store_test.go`, `tunnel.go`, `tunnel_test.go`).
- **Simplify `app/backend/internal/hosts/`**:
  - Remove `TransportSSH` from `Transport` enum and `validTransports` (`store.go`, `store_test.go`).
  - Simplify `CanAutoSwitchURL` and `CheckAndAutoSwitch` in `probe.go` / `probe_test.go` (drop the `isSSH bool` parameter and `TransportSSH` branches; loopback + `.ts.net` eligibility checks remain unchanged).
  - Update comments in `validate.go` that referenced `remotes.yaml`.
- **Simplify `app/backend/cmd/rk/hosts.go` and `hosts_test.go`**:
  - Remove `internal/remote` import, `loadRemotesBestEffortForCLI`, `remotes.yaml` merging in `hosts list` / `hosts check`, `rk remote remove` conflict hint in `hosts remove`, and `rk remote connect` hint in `hosts check`.
  - `hosts list` table columns become `NAME\tTRANSPORT\tURL\tCANONICAL`; JSON entries drop `target` and `source`.
  - Unknown host in `hosts remove` / `hosts check` simply reports `unknown host "<name>"` with hint `rk hosts list`.
- **Simplify `app/backend/api/hosts.go`, `api/router.go`, and `api/hosts_test.go`**:
  - Remove `internal/remote` import, `remotesPathFn` field on `Server` (`api/router.go`), `remotesPath()`, `loadRemotesBestEffort()`, and all `remotes.yaml` fallbacks from `handleHostsList`, `handleHostsRemove`, `handleHostsCheck`, and `handleHostsUpdateURL`.
  - `hostListEntry` drops `Target`, `Source`, and `ReadOnly` (every entry comes from `hosts.yaml` and is mutable).
  - Rewire `handleHostsConnectSSH` (`POST /api/hosts/connect-ssh`) and `runHostsConnectSSH` to invoke `selfPath hosts bootstrap <target> --json`:
    - Stream stderr progress lines as NDJSON `{"type":"progress","line":"..."}` frames.
    - Parse stdout JSON envelope (`{"ok":true,"result":{...}}`) for `origin` (`url`), `name`, `transport`, and `warning` — no more `rk remote add` step, no `parseRemoteAddOutput`, no tunnel branch.
    - Request body accepts `{ "target": string, "name"?: string }` (any legacy `"tailscale"` field in JSON is harmlessly ignored by `json.Decoder`).
- **Simplify `--host` dispatch (`app/backend/cmd/rk/mcp_client.go`, `mcp_client_test.go`, `host_dispatch_test.go`)**:
  - Remove `internal/remote` import, `mcpHostRemote`, `remotesPathFn`, and `remotes.yaml` lookup.
  - `--host <name|url>` now resolves strictly: `hosts.yaml` → raw HTTP(S) URL.
  - Update error message when no hosts are registered (`no hosts are registered`, hint `rk hosts list`).
- **Simplify `app/backend/cmd/rk/daemon_restart.go` and `daemon_restart_test.go`**:
  - Remove `internal/remote` import, `listTunnelsFn`, `remoteConnectFn`, `upRemoteNames`, and `reconnectRemotes`.
  - Update `--full` help text and `Long:` prose to remove `rk-remotes` and remote-tunnel reconnect mentions.
- **Retire tunnel port block `3100–3199` from port policy**:
  - `app/backend/internal/portpolicy/ports.env`: remove `PORTPOLICY_TUNNEL_START=3100` and `PORTPOLICY_TUNNEL_END=3199` (and their comments).
  - `app/backend/internal/portpolicy/portpolicy.go` & `portpolicy_test.go`: remove `Tunnel` var, required keys check for `PORTPOLICY_TUNNEL_*`, and `Tunnel` from `Reserved()`. `Summary()` becomes `"rig 21000–21299, sentinel 21999, gh-hooks 21900"`.
  - `scripts/e2e-env.sh`: remove `PORTPOLICY_TUNNEL_START PORTPOLICY_TUNNEL_END` from the `unset` list.
  - Update affected port-collision / doctor / ports tests (`cmd/rk/ports_test.go`, `cmd/rk/doctor_test.go`, `cmd/rk/serve_warn_test.go`, `cmd/rk/reserved.go` comment) to test against remaining reserved blocks (`rig` / `sentinel` / `gh-hooks`).
- **MCP policy & cleanups**:
  - `app/backend/internal/mcp/policy.go` & `policy_test.go`: remove `"remote"` from `neverTools` (keeping `"hosts"` so `rk hosts bootstrap` remains permanently excluded from MCP exposure).
  - `app/backend/internal/snapshot/restorable.go` & `restorable_test.go`: remove `"rk-remotes"` from `infraServerName` switch and test cases.
  - `app/backend/internal/validate/validate.go`: keep `ValidateRemoteName` and `ValidateRemoteTarget` (still used by `hosts.ValidateName` and `hosts.Bootstrap`), updating doc comments to reference `hosts.yaml` / `rk hosts bootstrap` instead of `rk remote` / `rk-remotes`.
  - Update stale comments in `cmd/rk/whoami.go`, `internal/daemon/{daemon,codeserver,jobs,daemon_test}.go`, `internal/ports/collector.go`, `internal/tmux/tmux.go`.
  - Update `docs/site/install.md` (remove `xk remote connect` tmux 3.4 refusal clause and update the welcome "over SSH" description from `xk remote` tunnel to `xk hosts bootstrap` + built-in Tailscale).

### 3. Rewire Desktop Shell SSH Bootstrap & Retire Tunnel Machinery (`app/desktop/`)

- **Replace `app/desktop/src/remote-host.ts` (and `remote-host.test.ts`) with slim `app/desktop/src/ssh-bootstrap.ts` (and `ssh-bootstrap.test.ts`)**:
  - Delete `remote-host.ts` and `remote-host.test.ts` (`parseRemoteAddOutput`, `parseConnectOrigin`, `classifyConnectOrigin` are obsolete).
  - `ssh-bootstrap.ts` owns pure helpers: `createLineSplitter()` (streamed stderr line framing) and `parseHostsBootstrapJson(stdout: string)` (parses `rk hosts bootstrap <target> --json` envelope into `{ name, url, canonicalUrl, transport, warning }` or `null`).
- **Update `app/desktop/src/hosts.ts` (and `hosts.test.ts`, `hosts-yaml.ts`)**:
  - Remove `remote?: string` from `HostEntry` and `HostInfo`, and drop the `remote` parameter from `addHost` (cleanly shifting `options` or updating callers).
  - **Back-compat on legacy `<userData>/hosts.json`**: in `parseHostList`, when an entry carries a non-empty string `"remote"` property (a retired SSH tunnel entry pointing at `http://127.0.0.1:3100–3199`), **drop that entry cleanly** instead of rejecting the file or persisting `remote`. If `activeId` pointed to a dropped entry, fall back `activeId` to `hosts[0]?.id ?? null`. Never touch or crash on an existing `~/.config/rk/remotes.yaml` on disk.
  - Simplify `isDirectRemoteEntry`, `canAutoSwitchHostUrl`, `syncHostsWithYaml`, `setHostUrl`, `setHostCanonicalUrl`, and `hostInfos` (no `entry.remote` guards remain).
  - Clean comment in `hosts-yaml.ts` referencing `remotes.yaml`.
- **Update `app/desktop/src/main.ts`**:
  - Replace `connectRemoteHost` with `bootstrapSshHost(win, target, onProgress, options?: { switchToHost?: boolean })`:
    - Runs `runRkStreaming(["hosts", "bootstrap", target, "--json"], RK_REMOTE_CONNECT_TIMEOUT_MS, onProgress)`.
    - Parses stdout via `parseHostsBootstrapJson(stdout)`.
    - Reconciles `hosts.yaml` (`reconcileHostsYaml()`), enriches `accentColor` / `canonicalUrl` via best-effort `pingServer(origin)` (including `tryAutoSwitchHostUrl` if eligible), optionally calls `switchToHost(win, entry.id)` when `switchToHost` is true, and returns `{ ok: true, host, origin, transport, warning? }`. No `remote` tag, no `markRemoteConnected`, no tunnel branch.
  - Delete `RK_REMOTE_ADD_TIMEOUT_MS`, `remoteConnectsInFlight`, `remoteConnectedAt`, `markRemoteConnected`, `ensureRemoteConnected`, and all `host.remote` branches across view attach (`attachHostView`), `hosts:check`, `servers:set-url`, and `recover:*` IPC handlers.
  - Keep `hosts:connect-ssh` / `hosts:ssh-progress` (used by `Settings → Remote → Add via SSH`, ignoring any `tailscale` field in payload) and keep welcome's `remote:connect` / `remote:progress` wired straight to `bootstrapSshHost(win, target, ..., { switchToHost: true })`.
- **Update `app/desktop/src/recover.ts` (and `recover.test.ts`), `web-proxy.ts` (and `web-proxy.test.ts`), `welcome/welcome.ts`, `welcome/welcome.html`, `preload.ts`**:
  - `recover.ts`: remove `"remote"` from `RecoverKind`, `"ssh"` from `RecoverVariant`, `remote?: string` from `RecoverHost`, and the `case "ssh"` branch in `recoverCopy`.
  - `web-proxy.ts`: remove `remote?: string` from `webProxyModeFor`.
  - `welcome.html` / `welcome.ts`: update comments/copy on the "or over SSH" rung (enrolls via `rk hosts bootstrap` + built-in Tailscale, no tunnel); remove `host.remote` from `RecoverState` (`recover.editToggle` is always visible for URL/local recovery).
  - `preload.ts`: update `hosts.connectSsh` payload type (drop required `tailscale?: boolean` — keep optional/omitted) and update doc comments.
- **Update Desktop tests & stubs**:
  - `app/desktop/tests/e2e/_ssh-rk-stub.cjs`: stub `args[0] === "hosts" && args[1] === "bootstrap"` (emitting progress on stderr + JSON envelope on stdout), removing `remote add` / `remote connect` stubs.
  - `app/desktop/tests/e2e/ssh-tailscale-handoff.spec.ts` and `app/desktop/tests/demo/ssh-tailscale-handoff.demo.ts`: update for checkbox-free `Add via SSH` flow and welcome SSH bootstrap.
  - Update `local-daemon.test.ts`, `window-registry.test.ts`, `tunnel-proxy.test.ts` where `rk remote` or `3100` tunnel examples were used (keep `tunnel-proxy` tests — those test `/ws/tunnel` web-tile proxying, NOT SSH tunnels — just avoid misleading `3100` tunnel comments if any).

### 4. Simplify Frontend (`app/frontend/`)

- **`app/frontend/src/components/settings-remote-other-hosts.tsx`**:
  - Remove the `Enable built-in Tailscale (--tailscale)` checkbox and state from `AddSshHostForm`; replace its helper note with concise copy explaining that SSH bootstrap installs/starts HexoKit and enables built-in Tailscale on the remote box to register its direct HTTPS URL.
  - Remove `item.readOnly` / `Remove with: rk remote remove ...` notice and `item.transport !== "ssh"` guards.
  - Simplify `deriveShellTransport(url: string)` (drop `remote` parameter and `reach.kind === "tunnel"` branch).
- **`app/frontend/src/components/settings-remote-panel.tsx` & `settings-remote-this-host.tsx`**:
  - Remove `s.remote` filter, `entry.readOnly` propagation, and `!peer.readOnly` guard (every peer in `hosts.yaml` is removable).
- **`app/frontend/src/api/client.ts` & `app/frontend/src/lib/shell.ts`**:
  - `HostTransport = "tailnet" | "https" | "http"` (remove `"ssh"`).
  - `HostListEntry` drops `target`, `source`, and `readOnly`.
  - `connectSshHost` payload drops `tailscale` (sends `{ target }`); `ShellServer` drops `remote?: string`; `narrowShellTransport` drops `"ssh"`.
- **`app/frontend/src/lib/shell-strip.ts` & `app/frontend/src/components/desktop-shell/nameplate.tsx`**:
  - Remove `TUNNEL_PORT_MIN = 3100`, `TUNNEL_PORT_MAX = 3199`, `"tunnel"` from `HostKind` (`"local" | "net"`), `HOST_KIND_LABEL.tunnel`, and `KIND_GLYPHS.tunnel`.
- **`app/frontend/src/components/system-card.tsx` & `app/frontend/src/components/server-dialogs.tsx`**:
  - Remove the `remotes` (`rk-remotes`) row from `deriveServiceRows` in `system-card.tsx` (leaving `jobs` and `code-server`).
  - Remove the `rk-remotes` tunnel count clause from `protectedBlastRadius` in `server-dialogs.tsx`.
- **Update Frontend tests & demos**:
  - `settings-remote-panel.test.tsx`, `client.test.ts`, `shell-strip.test.ts`, `nameplate.test.tsx`, `titlebar-strip.test.tsx`, `system-card.test.tsx`, `server-dialogs.test.tsx`.
  - Playwright e2e: `app/frontend/tests/e2e/settings-remote-ssh.spec.ts` (update for checkbox-free bootstrap-only flow; preserve Test Intent Comments), `app/frontend/tests/e2e/host-system-card.spec.ts` (remove `rk-remotes` session assertion).
  - Demos for PR evidence (`just demo <name> --before`):
    - CLI: new or updated `app/backend/tests/demo/hosts-bootstrap.demo` (and update/retire `ssh-tailscale-handoff.demo` since `rk remote` is gone — verify `just test-demo` passes!) showing `rk hosts --help`, `rk hosts bootstrap --help`, `rk hosts bootstrap` end-to-end with stubbed `ssh`, `rk ports`, and absence of `rk remote`.
    - Web: `app/frontend/tests/demo/ssh-tailscale-handoff.demo.ts` (or `hosts-bootstrap.demo.ts`) covering desktop + mobile viewports.
    - Shell: `app/desktop/tests/demo/ssh-tailscale-handoff.demo.ts` (or `hosts-bootstrap.demo.ts`).

## Affected Memory

- `run-kit/remote-hosts`: (remove) Retire `docs/memory/run-kit/remote-hosts.md` and append a tombstone row to `docs/memory/_shared/removed-domains.md` per FKF §3.3 convention.
- `_shared/removed-domains`: (modify) Add removal-ledger tombstone row for `run-kit/remote-hosts.md`.
- `run-kit/hosts`: (modify) Document `internal/hosts/bootstrap.go`, `rk hosts bootstrap <ssh-target>`, removal of `remotes.yaml` read-merging, `TransportSSH`, and `rk remote remove` hints.
- `run-kit/api-and-sockets`: (modify) Update `GET /api/hosts` (single store, no `remotes.yaml` / `readOnly` / `transport: "ssh"`) and `POST /api/hosts/connect-ssh` (delegates to `rk hosts bootstrap --json`, always Tailscale).
- `run-kit/desktop-shell`: (modify) Replace SSH tunnel heal (`ensureRemoteConnected`, `remote-host.ts`, `HostEntry.remote`, `RecoverVariant = "ssh"`) with `ssh-bootstrap.ts` / `rk hosts bootstrap --json`, and document legacy `hosts.json` `remote`-entry drop on load.
- `run-kit/configuration`: (modify) Remove `PORTPOLICY_TUNNEL_START`/`PORTPOLICY_TUNNEL_END` (`3100–3199`) from port policy and drop `remotes.yaml` references.
- `run-kit/daemon-lifecycle`: (modify) Remove `rk-remotes` sibling session and `daemon restart --full` remote-tunnel reconnect.
- `run-kit/mcp`: (modify) Update `--host` resolution (`hosts.yaml` → raw URL only; no `remotes.yaml`) and remove `"remote"` from `neverTools`.
- `run-kit/toolkit-standards`: (modify) Update command-surface notes (`rk remote` removed, `rk hosts bootstrap` added).
- `run-kit/ui/dialogs-and-state`: (modify) Update `Settings → Remote` (checkbox-free `Add via SSH`, no `readOnly` SSH rows) and `ServerDialogs` blast-radius copy (no `rk-remotes` tunnels).
- `run-kit/ui/top-bar`: (modify) Update `hostReach` / `HostKind` / `Nameplate` (`"tunnel"` kind and `3100–3199` range retired).
- `run-kit/ui/routes-and-shell`: (modify) Update `SystemCard` service rows (`jobs`, `code-server` only — `remotes` row removed).

## Impact

- **Backend**: `app/backend/internal/hosts/` (new `bootstrap.go` + `bootstrap_test.go`, updated `store.go`, `probe.go`, `validate.go`), `app/backend/internal/remote/` (deleted), `app/backend/cmd/rk/{hosts.go,remote.go(del),root.go,daemon_restart.go,mcp_client.go,whoami.go,reserved.go}` (+ tests), `app/backend/api/{hosts.go,router.go,hosts_test.go}`, `app/backend/internal/portpolicy/{ports.env,portpolicy.go,portpolicy_test.go}`, `app/backend/internal/mcp/{policy.go,policy_test.go}`, `app/backend/internal/snapshot/{restorable.go,restorable_test.go}`, `app/backend/internal/validate/validate.go`, `app/backend/internal/daemon/*.go` (comments), `scripts/e2e-env.sh`, `docs/site/install.md`.
- **Desktop Shell**: `app/desktop/src/{ssh-bootstrap.ts(new),remote-host.ts(del),hosts.ts,hosts-yaml.ts,main.ts,preload.ts,recover.ts,web-proxy.ts,welcome/welcome.ts,welcome/welcome.html}` (+ unit tests, e2e `_ssh-rk-stub.cjs`, `ssh-tailscale-handoff.spec.ts`, demo spec).
- **Frontend**: `app/frontend/src/components/{settings-remote-other-hosts.tsx,settings-remote-panel.tsx,settings-remote-this-host.tsx,system-card.tsx,server-dialogs.tsx,desktop-shell/nameplate.tsx}`, `app/frontend/src/lib/{shell.ts,shell-strip.ts}`, `app/frontend/src/api/client.ts` (+ Vitest specs, Playwright e2e `settings-remote-ssh.spec.ts`, `host-system-card.spec.ts`, demo spec).
- **Verification**: `just lint`, `just test-backend-race`, `just test-demo`, `just test-frontend`, `just test-e2e`, Desktop `node --test` + Electron e2e, plus `just demo <name> --before` across all three required PR evidence lanes (CLI transcript, web desktop+mobile video, Electron shell video).

## Open Questions

None — all three intake questions from the R9 plan brief (`rk hosts bootstrap` verb name, welcome page SSH rung rewiring, and `internal/mcp` `neverTools` `"remote"` removal) were resolved against the plan and live codebase.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Retire SSH tunnels (`rk remote`, `remotes.yaml`, `rk-remotes`, `3100–3199`, `HostEntry.remote`, tunnel heal) while preserving one-shot SSH bootstrap → `tsnet` | Binding decision in `fab/plans/sahil/26-12-12-tsnet-remote-hosts.md` § Decisions already taken and § R9 | S:95 R:85 A:95 D:95 |
| 2 | Certain | Keep `rk url` strictly bind-derived (`http://127.0.0.1:<port>`) | Binding decision in plan § Decisions already taken; `rk doctor` and local daemon scripts depend on it | S:95 R:90 A:95 D:95 |
| 3 | Certain | Remove `"remote"` from `internal/mcp` `neverTools` while keeping `"hosts"` | Verified in `app/backend/internal/mcp/policy.go` & `policy_test.go`; `"hosts"` already blocks `rk hosts bootstrap` from ever gaining an MCP policy row | S:90 R:90 A:95 D:95 |
| 4 | Confident | Name the CLI verb `rk hosts bootstrap <ssh-target> [--name NAME] [--json]` rather than overloading `rk hosts add --ssh` | Proposed in plan § R9 title and Settle at intake #1; cleaner Cobra args/flags than mutually exclusive `<url>` vs `--ssh` | S:80 R:70 A:80 D:75 |
| 5 | Confident | Keep the Desktop Shell welcome page's "or over SSH" rung and rewire it directly onto `rk hosts bootstrap` (removing only legacy SSH tunnel recovery from `recover.ts`) | Verified `welcome.html` and `ssh-tailscale-handoff.spec.ts` already use the welcome SSH rung for direct-handoff onboarding; rewiring preserves zero-friction first-run SSH enrollment without tunnel code | S:75 R:80 A:85 D:75 |
| 6 | Confident | Keep `POST /api/hosts/connect-ssh` and Electron IPC `hosts:connect-ssh` / `hosts:ssh-progress` channel names while dropping the `tailscale` checkbox/option and invoking `rk hosts bootstrap <target> --json` | Avoids unnecessary wire/preload churn while replacing fragile stdout/stderr scraping with the structured `--json` envelope | S:70 R:80 A:80 D:75 |
| 7 | Confident | Remove `TransportSSH` (`internal/hosts` & `client.ts`), `"tunnel"` from `HostKind`/`hostReach`/`Nameplate`, and the `remotes` (`rk-remotes`) row from `SystemCard` and `ServerDialogs` | All existed solely to represent `rk remote` SSH tunnels (`3100–3199` / `rk-remotes`); keeping them would leave dead UI and unreachable types | S:70 R:75 A:85 D:75 |
| 8 | Confident | On legacy `<userData>/hosts.json` load, silently drop any entry with a non-empty `remote` string (re-pointing `activeId` if needed) without corrupting other entries, and ignore any leftover `~/.config/rk/remotes.yaml` on disk | Matches plan § R9 back-compat rule; prevents upgrade crashes or empty host lists for users who previously had SSH tunnel entries | S:75 R:75 A:85 D:75 |

8 assumptions (3 certain, 5 confident, 0 tentative, 0 unresolved).
