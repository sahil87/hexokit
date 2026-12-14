# Plan: Retire SSH Tunnels & Move One-Shot SSH Bootstrap to `rk hosts bootstrap`

**Change**: 261214-v4qs-retire-ssh-tunnels-hosts-bootstrap
**Intake**: `intake.md`

## Requirements

### Backend Hosts Bootstrap (`internal/hosts` & `rk hosts bootstrap`)

#### R1: Pure leaf `internal/hosts` SSH bootstrap engine
`app/backend/internal/hosts/bootstrap.go` SHALL implement one-shot SSH bootstrap to built-in Tailscale without importing `internal/tmux`, `internal/daemon`, `internal/settings`, or `api`. All SSH subprocess invocations MUST use `exec.CommandContext` with explicit per-step timeouts (`20s` probe, `5m` install, `60s` daemon start, `5m30s` tailscale on), explicit argv slices (`ssh -o BatchMode=yes -o ConnectTimeout=5 -- <target> <literal-cmd>`), strict target validation (`validate.ValidateRemoteTarget`), and fixed PATH-prefixed literal remote commands (never interpolating user input). `Bootstrap(ctx, target, localVersion, opts, progress)` MUST execute in order: (1) validate target and optional `opts.Name`; (2) probe `rk --version`; (3) install via `curl -fsSL https://shll.ai/install | sh -s -- run-kit` when missing (`Installed = true`), or upgrade when `VersionOlder(remoteVer, localVersion)` is true (`Updated = true`, never downgrade, `"dev"` skips); (4) start remote daemon (`rk daemon start`, treating already-running / already-serving as success); (5) probe `rk whoami --json` and reuse a ready HTTPS `canonicalUrl` if present; (6) otherwise stream `rk tailscale on` over SSH (relaying each trimmed stderr line to `progress`) and extract the normalized HTTPS `canonicalUrl` from stdout (falling back once to `rk whoami --json`), failing cleanly with an actionable error and **no SSH tunnel fallback** if Tailscale enrollment fails or yields no HTTPS URL; (7) probe `<canonicalUrl>/api/health` best-effort (5 s), refuse self (`hosts.IsSelf`), and atomically save/update `~/.config/hexokit/hosts.yaml` via `hosts.Update` with name precedence (`opts.Name` → `DeriveName(healthInfo)` → `DeriveName(whoami)` → `DefaultNameFromTarget(target)`), recording a non-fatal `Warning` if local reachability probing fails.

- **GIVEN** a remote SSH target without `rk` installed and without Tailscale enabled
- **WHEN** `hosts.Bootstrap` runs
- **THEN** it installs `rk`, starts the remote daemon, streams `rk tailscale on` progress lines, verifies `<canonicalUrl>/api/health`, and atomically writes `{name, url, canonical_url}` to `hosts.yaml`
- **AND** it never creates `remotes.yaml`, never opens an `ssh -L` tunnel, and never invokes `tmux`

- **GIVEN** a remote SSH target that already has a ready `canonicalUrl` from `rk whoami --json`
- **WHEN** `hosts.Bootstrap` runs
- **THEN** it reuses the ready `canonicalUrl` without running `rk tailscale on` and registers or idempotently updates `hosts.yaml`

- **GIVEN** a hostile SSH target beginning with `-` (e.g., `-oProxyCommand=id`) or whitespace
- **WHEN** `hosts.Bootstrap` runs
- **THEN** it returns a validation error before spawning any subprocess

- **GIVEN** `rk tailscale on` exits non-zero or produces no HTTPS `canonicalUrl`
- **WHEN** `hosts.Bootstrap` runs
- **THEN** it returns an actionable error and does not fall back to any SSH tunnel

#### R2: `rk hosts bootstrap` CLI verb and `hosts` CLI simplification
`app/backend/cmd/rk/hosts.go` SHALL add `bootstrap <ssh-target>` under `hostsCmd` with `Args: usageArgs(cobra.ExactArgs(1))`, `SilenceUsage: true`, `--name`, and `--json` (inheriting global `--quiet`). Progress lines MUST go to stderr (`sink.Notef`, suppressed under `--quiet`). On success, `--json` MUST emit the standard `outputSink` envelope containing `{name, url, canonicalUrl, transport, remoteVersion?, installed, updated, probed, existing, warning?}`; human mode MUST print the bare canonical HTTPS URL on stdout (`sink.Dataf("%s\n", res.URL)`). `hosts list`, `hosts remove`, and `hosts check` MUST read and mutate only `~/.config/hexokit/hosts.yaml`, removing all `remotes.yaml` reads, `TransportSSH` entries, `target`/`source` fields, and `rk remote` hints. `help-dump` MUST include `hosts bootstrap` and omit `remote`.

- **GIVEN** a valid SSH target and `rk hosts bootstrap user@freshbox --json`
- **WHEN** bootstrap succeeds
- **THEN** stdout contains a valid `{ok: true, result: {name, url, canonicalUrl, transport, ...}}` JSON envelope and stderr carries streamed progress lines (empty under `--quiet`)

- **GIVEN** `rk hosts remove ghost` where `ghost` is absent from `hosts.yaml` (even if `~/.config/rk/remotes.yaml` exists on disk)
- **WHEN** the command runs
- **THEN** it exits non-zero with `unknown host "ghost"` and hint `rk hosts list` (never mentioning `rk remote remove`)

### Backend SSH Tunnel Retirement

#### R3: Retire `rk remote` CLI, `internal/remote/`, and `remotes.yaml` integrations
`app/backend/cmd/rk/remote.go`, `app/backend/cmd/rk/remote_test.go`, and the entire `app/backend/internal/remote/` directory SHALL be deleted, and `remoteCmd` SHALL be removed from `rootCmd` in `app/backend/cmd/rk/root.go`. `internal/hosts` SHALL remove `TransportSSH` (closed set becomes `tailnet`, `https`, `http`) and drop the `isSSH` parameter from `CanAutoSwitchURL`. `--host <name|url>` in `cmd/rk/mcp_client.go` MUST resolve strictly `hosts.yaml` → raw HTTP(S) URL with no `remotes.yaml` fallback. `cmd/rk/daemon_restart.go` (`--full`) MUST drop `rk-remotes` tunnel capture and post-restart reconnect. `internal/mcp/policy.go` SHALL remove `"remote"` from `neverTools` while retaining `"hosts"`. `internal/snapshot/restorable.go` SHALL remove `"rk-remotes"` from `infraServerName`. `rk url` MUST remain strictly bind-derived (`http://127.0.0.1:<port>`).

- **GIVEN** a built `rk` binary
- **WHEN** `rk remote` is invoked
- **THEN** Cobra exits with an unknown command error and `rk help-dump` contains no `remote` node

- **GIVEN** `--host unknownbox` with no matching `hosts.yaml` entry (even if `~/.config/rk/remotes.yaml` contains `unknownbox`)
- **WHEN** `rk mux panes -L work --json --host unknownbox` runs
- **THEN** resolution fails as an unknown host with hint `rk hosts list`

#### R4: Retire `3100–3199` tunnel port block from port policy
`app/backend/internal/portpolicy/ports.env` and `portpolicy.go` SHALL remove `PORTPOLICY_TUNNEL_START`, `PORTPOLICY_TUNNEL_END`, and the `Tunnel` reserved block. `portpolicy.Reserved()` MUST return only `rig` (`21000–21299`), `sentinel` (`21999`), and `gh-hooks` (`21900`), and `portpolicy.Summary()` MUST render `"rig 21000–21299, sentinel 21999, gh-hooks 21900"`. `scripts/e2e-env.sh` SHALL remove the deleted `PORTPOLICY_TUNNEL_*` vars from its `unset` list.

- **GIVEN** `rk ports` or `rk doctor` runs on the new build
- **WHEN** reserved blocks are formatted
- **THEN** `tunnel` / `3100–3199` does not appear and daemon ports in `3100–3199` trigger no reserved-block collision warning

#### R5: Simplify `/api/hosts/*` HTTP API and rewire `POST /api/hosts/connect-ssh`
`app/backend/api/hosts.go` and `api/router.go` SHALL remove `remotesPathFn`, `loadRemotesBestEffort`, and all `remotes.yaml` reads/hints from `handleHostsList`, `handleHostsRemove`, `handleHostsCheck`, and `handleHostsUpdateURL`. `hostListEntry` SHALL drop `target`, `source`, and `readOnly`. `POST /api/hosts/connect-ssh` (`handleHostsConnectSSH`) MUST remain loopback-only (non-Windows) and invoke `selfPath hosts bootstrap <target> --json`, streaming stderr lines as NDJSON `{"type":"progress","line":"..."}` frames and parsing stdout's JSON envelope into the terminal `{"type":"done","origin":...,"name":...,"transport":...,"warning":...}` frame (ignoring any legacy `"tailscale"` JSON key in the request body).

- **GIVEN** a loopback `POST /api/hosts/connect-ssh` request with `{"target":"user@freshbox"}`
- **WHEN** the handler executes
- **THEN** it invokes `rk hosts bootstrap user@freshbox --json`, streams progress frames, and returns a `done` frame with the direct HTTPS `origin`, `name`, and `transport` (`tailnet`/`https`)

- **GIVEN** `GET /api/hosts` when `~/.config/rk/remotes.yaml` exists on disk
- **WHEN** the endpoint responds
- **THEN** only `~/.config/hexokit/hosts.yaml` entries are returned and no entry has `transport: "ssh"` or `readOnly: true`

### Desktop Shell (`app/desktop/`)

#### R6: Desktop Shell `ssh-bootstrap.ts`, IPC rewiring, and tunnel removal
`app/desktop/src/remote-host.ts` and `remote-host.test.ts` SHALL be replaced by `app/desktop/src/ssh-bootstrap.ts` and `ssh-bootstrap.test.ts` owning `createLineSplitter()` and `parseHostsBootstrapJson(stdout)`. `app/desktop/src/main.ts` SHALL replace `connectRemoteHost` with `bootstrapSshHost(win, target, onProgress, options?: { switchToHost?: boolean })` invoking `rk hosts bootstrap <target> --json` via `execFile` with timeout, streaming stderr lines, reconciling `hosts.yaml`, enriching via best-effort `pingServer` (with eligible `*.ts.net` auto-switch), and returning `{ ok, host, origin, transport, warning? }`. Both `hosts:connect-ssh` (Settings → Remote, `switchToHost: false`) and welcome's `remote:connect` (`switchToHost: true`) SHALL delegate to `bootstrapSshHost`. `main.ts` SHALL remove `ensureRemoteConnected`, `remoteConnectsInFlight`, `remoteConnectedAt`, `markRemoteConnected`, `RK_REMOTE_ADD_TIMEOUT_MS`, and all `host.remote` branches. `recover.ts` SHALL remove `RecoverKind` `"remote"`, `RecoverVariant` `"ssh"`, `RecoverHost.remote`, and `case "ssh"`. `web-proxy.ts` SHALL remove `host.remote` handling. `welcome.html` / `welcome.ts` SHALL update SSH rung copy to reflect built-in Tailscale bootstrap (no tunnel) and remove `host.remote` from `RecoverState`.

- **GIVEN** the user submits `user@freshbox` in Settings → Remote → Add via SSH or the welcome page's "or over SSH" rung
- **WHEN** `rk hosts bootstrap user@freshbox --json` succeeds
- **THEN** progress lines stream to the UI, `freshbox` is reconciled into `hosts.json` + `hosts.yaml` with NO `remote` field, Settings stays open (`switchToHost: false`), and welcome switches to `freshbox` (`switchToHost: true`)

#### R7: Legacy `hosts.json` back-compat on retired `remote` entries
`app/desktop/src/hosts.ts` SHALL remove `remote?: string` from `HostEntry` and `HostInfo` and remove the `remote` parameter from `addHost`. When `loadHosts` parses an existing `<userData>/hosts.json` containing one or more legacy entries with a non-empty string `"remote"` property, it MUST silently drop those legacy SSH tunnel entries while preserving all valid non-tunnel entries intact, and if `activeId` pointed to a dropped entry, MUST fall back `activeId` to `hosts[0]?.id ?? null`. Any leftover `~/.config/rk/remotes.yaml` on disk MUST be ignored without error.

- **GIVEN** a legacy `<userData>/hosts.json` containing a local entry, a direct `.ts.net` entry, and a legacy `{"id":"old","name":"box","url":"http://127.0.0.1:3100","remote":"box"}` entry with `activeId: "old"`
- **WHEN** `loadHosts` reads the file
- **THEN** the legacy entry is dropped, the two valid entries load intact, and `activeId` falls back to the first remaining entry's `id`

### Frontend (`app/frontend/`)

#### R8: Simplify Settings → Remote, host transports, nameplate, and SystemCard
- `app/frontend/src/components/settings-remote-other-hosts.tsx` SHALL remove the `Enable built-in Tailscale (--tailscale)` checkbox from `AddSshHostForm`, update its helper note to describe always-on built-in Tailscale bootstrap, remove `item.readOnly` / `Remove with: rk remote remove ...` UI, remove `item.transport !== "ssh"` guards, and simplify `deriveShellTransport(url)`.
- `app/frontend/src/components/settings-remote-panel.tsx` and `settings-remote-this-host.tsx` SHALL remove `s.remote` filters and `readOnly` propagation/guards.
- `app/frontend/src/api/client.ts` and `app/frontend/src/lib/shell.ts` SHALL remove `"ssh"` from `HostTransport` (`"tailnet" | "https" | "http"`), drop `target`/`source`/`readOnly` from `HostListEntry`, drop `tailscale` from `connectSshHost` request payload, and drop `remote` from `ShellServer`.
- `app/frontend/src/lib/shell-strip.ts` and `app/frontend/src/components/desktop-shell/nameplate.tsx` SHALL remove `TUNNEL_PORT_MIN`/`TUNNEL_PORT_MAX` (`3100–3199`), `"tunnel"` from `HostKind` (`"local" | "net"`), `HOST_KIND_LABEL.tunnel`, and `KIND_GLYPHS.tunnel`.
- `app/frontend/src/components/system-card.tsx` and `app/frontend/src/components/server-dialogs.tsx` SHALL remove the `remotes` (`rk-remotes`) service row and `N remote tunnel(s)` blast-radius clause.

- **GIVEN** Settings → Remote → Other hosts → Add via SSH is opened
- **WHEN** the form renders
- **THEN** only the SSH target input, progress area, and Connect/Cancel controls appear (no Tailscale checkbox) and submitting sends `{ target }` without a `tailscale` toggle

- **GIVEN** the Host Overview page renders `SystemCard`
- **WHEN** `rk-daemon` sessions are displayed
- **THEN** only `jobs` and `code-server` service rows appear (no `remotes` row)

### Documentation & PR Evidence

#### R9: Update site docs, demo scripts, and e2e specs
`docs/site/install.md` SHALL remove the `xk remote connect` tmux 3.4 refusal clause and update the Desktop Shell welcome "over SSH" description from `xk remote` tunnel to `xk hosts bootstrap` + built-in Tailscale. CLI, web, and shell demo specs (`app/backend/tests/demo/`, `app/frontend/tests/demo/`, `app/desktop/tests/demo/`) and e2e tests (`app/frontend/tests/e2e/settings-remote-ssh.spec.ts`, `host-system-card.spec.ts`, `app/desktop/tests/e2e/ssh-tailscale-handoff.spec.ts`, `_ssh-rk-stub.cjs`) SHALL be updated so all test suites pass cleanly and `just demo` produces Before/After evidence across CLI, web (desktop + mobile), and Electron shell lanes.

- **GIVEN** the updated test and demo suites
- **WHEN** `just lint`, `just test-backend-race`, `just test-demo`, `just test-frontend`, `just test-e2e`, and Desktop unit + Electron e2e tests run
- **THEN** every suite passes with zero references to retired `rk remote` commands or `rk-remotes` tunnel sessions

### Design Decisions

#### Single-mode `rk hosts bootstrap` in leaf `internal/hosts`
**Decision**: Move one-shot SSH bootstrap into `internal/hosts/bootstrap.go` behind `rk hosts bootstrap <ssh-target> [--name NAME] [--json]`, always enrolling into built-in Tailscale (or reusing a ready `canonicalUrl`) with no tunnel fallback and no tmux dependency.
**Why**: Keeps `internal/hosts` a pure leaf package (no `internal/tmux` or `internal/daemon` coupling), eliminates the tmux ≥3.4 floor gate for SSH onboarding, and leaves HexoKit with one host store (`hosts.yaml`) and one host CLI (`rk hosts`).
**Rejected**: Keeping `rk remote connect --tailscale` or overloading `rk hosts add --ssh <target>` (retains a dead command family or conflates mutually exclusive `<url>` vs `<ssh-target>` positional semantics).
*Introduced by*: 261214-v4qs-retire-ssh-tunnels-hosts-bootstrap

#### Preserve `POST /api/hosts/connect-ssh` and `hosts:connect-ssh` wire names with `--json` CLI parsing
**Decision**: Keep the existing HTTP route (`POST /api/hosts/connect-ssh`) and Electron IPC channels (`hosts:connect-ssh`, `hosts:ssh-progress`, welcome `remote:connect`/`remote:progress`) while dropping the `tailscale` toggle and invoking `rk hosts bootstrap <target> --json` under the hood.
**Why**: Avoids unnecessary preload/bridge wire churn while replacing fragile stdout/stderr string scraping (`parseRemoteAddOutput`, `parseConnectOrigin`, warning prefix matching) with a single structured JSON envelope parse.
**Rejected**: Renaming all HTTP routes and Electron preload channels simultaneously (higher churn with zero user-visible benefit).
*Introduced by*: 261214-v4qs-retire-ssh-tunnels-hosts-bootstrap

#### Silent drop of legacy `remote`-tagged `hosts.json` entries on load
**Decision**: Filter out entries carrying a non-empty `remote` string during `parseHostList` in `app/desktop/src/hosts.ts` (re-pointing `activeId` to `hosts[0]?.id ?? null` if it referenced a dropped entry) and ignore any leftover `~/.config/rk/remotes.yaml` on disk.
**Why**: Existing Desktop Shell installs with pre-R9 SSH tunnel entries (`http://127.0.0.1:3100–3199`) upgrade cleanly without rejecting `hosts.json`, emptying valid hosts, or showing dead SSH recovery screens.
**Rejected**: Treating legacy `remote` entries as normal loopback URL entries (would misclassify `127.0.0.1:3100` as a broken local daemon stale-port error) or rejecting the whole file on parse (data loss).
*Introduced by*: 261214-v4qs-retire-ssh-tunnels-hosts-bootstrap

### Deprecated Requirements

#### `rk remote` CLI family and `~/.config/rk/remotes.yaml` v1 store
**Reason**: Hosts now connect directly over HTTPS / embedded `tsnet` via `~/.config/hexokit/hosts.yaml`; maintaining a second SSH-tunnel host store and CLI doubles the surface area for a rarely used transport.
**Migration**: One-shot SSH onboarding moves to `rk hosts bootstrap <ssh-target>` and `Settings → Remote → Add via SSH`, registering the remote's direct `*.ts.net` URL in `~/.config/hexokit/hosts.yaml`.

#### `rk-remotes` sibling tmux session, `3100–3199` port policy block, and `daemon restart --full` tunnel reconnect
**Reason**: No local `ssh -L` tunnels are created or managed by `rk`.
**Migration**: N/A — direct `tsnet` connections require no local port forwarding or tmux tunnel windows.

#### Desktop Shell `HostEntry.remote`, SSH tunnel heal (`ensureRemoteConnected`), and `RecoverVariant = "ssh"`
**Reason**: Desktop Shell connects directly to remote origins from `hosts.yaml`.
**Migration**: Legacy `remote`-tagged entries in `<userData>/hosts.json` are silently dropped on load; users re-add hosts via `Add via SSH` or `Add host` using their `*.ts.net` URL.

#### `TransportSSH`, `HostKind = "tunnel"`, and `SystemCard` / `ServerDialogs` `remotes` rows
**Reason**: All exclusively rendered `rk remote` SSH tunnel state (`127.0.0.1:3100–3199` / `rk-remotes`).
**Migration**: N/A — hosts use `tailnet`, `https`, `http`, or `local` transport classifications.

## Tasks

### Phase 1: Backend Bootstrap Engine & `internal/hosts` Simplification

- [x] T001 Create `app/backend/internal/hosts/bootstrap.go` and `app/backend/internal/hosts/bootstrap_test.go` implementing `DefaultNameFromTarget`, `VersionOlder`, `BootstrapOptions`, `BootstrapResult`, and `Bootstrap` (migrating Constitution-I SSH helpers from `internal/remote/{ssh.go,connect.go,name.go}` with zero tunnel/tmux dependencies) <!-- R1 -->
- [x] T002 Remove `TransportSSH` from `app/backend/internal/hosts/store.go` and `store_test.go`, simplify `CanAutoSwitchURL` / `CheckAndAutoSwitch` in `app/backend/internal/hosts/probe.go` and `probe_test.go` (drop `isSSH`), and update `remotes.yaml` comments in `app/backend/internal/hosts/validate.go` <!-- R3 -->

### Phase 2: Backend CLI, API, Port Policy & Tunnel Retirement

- [x] T003 Add `rk hosts bootstrap <ssh-target> [--name NAME] [--json]` and remove all `remotes.yaml` / `rk remote` merging and hints from `app/backend/cmd/rk/hosts.go` and `app/backend/cmd/rk/hosts_test.go` <!-- R2 -->
- [x] T004 Delete `app/backend/cmd/rk/remote.go`, `app/backend/cmd/rk/remote_test.go`, and `app/backend/internal/remote/`; remove `remoteCmd` from `app/backend/cmd/rk/root.go`; remove `remotes.yaml` lookup from `app/backend/cmd/rk/mcp_client.go`, `mcp_client_test.go`, and `host_dispatch_test.go`; remove `rk-remotes` reconnect from `app/backend/cmd/rk/daemon_restart.go` and `daemon_restart_test.go`; remove `"remote"` from `neverTools` in `app/backend/internal/mcp/policy.go` and `policy_test.go`; remove `"rk-remotes"` from `app/backend/internal/snapshot/restorable.go` and `restorable_test.go`; update stale comments in `cmd/rk/whoami.go`, `internal/validate/validate.go`, `internal/daemon/*.go`, `internal/ports/collector.go`, `internal/tmux/tmux.go` <!-- R3 -->
- [x] T005 [P] Remove `PORTPOLICY_TUNNEL_START`/`PORTPOLICY_TUNNEL_END` and `Tunnel` block from `app/backend/internal/portpolicy/ports.env`, `portpolicy.go`, `portpolicy_test.go`, `scripts/e2e-env.sh`, and update tests/comments in `app/backend/cmd/rk/{ports_test.go,doctor_test.go,serve_warn_test.go,reserved.go}` <!-- R4 -->
- [x] T006 Simplify `app/backend/api/hosts.go`, `app/backend/api/router.go`, and `app/backend/api/hosts_test.go` to drop `remotesPathFn`, `loadRemotesBestEffort`, `Target`/`Source`/`ReadOnly`, and rewire `POST /api/hosts/connect-ssh` onto `selfPath hosts bootstrap <target> --json` <!-- R5 -->

### Phase 3: Desktop Shell (`app/desktop/`)

- [x] T007 Replace `app/desktop/src/remote-host.ts` and `remote-host.test.ts` with `app/desktop/src/ssh-bootstrap.ts` and `ssh-bootstrap.test.ts` (`createLineSplitter`, `parseHostsBootstrapJson`); remove `remote` field/parameter from `app/desktop/src/hosts.ts`, add legacy `remote`-entry drop with `activeId` fallback in `parseHostList`, clean `hosts-yaml.ts` comments, and update `app/desktop/src/hosts.test.ts` <!-- R6 -->
- [x] T008 Rewire `app/desktop/src/main.ts` (`bootstrapSshHost`, `hosts:connect-ssh`, `remote:connect`), remove `ensureRemoteConnected` and all `host.remote` branches, update `app/desktop/src/recover.ts` (+ `recover.test.ts`), `app/desktop/src/web-proxy.ts` (+ `web-proxy.test.ts`), `app/desktop/src/preload.ts`, `app/desktop/src/welcome/welcome.ts`, `app/desktop/src/welcome/welcome.html`, and unit test references (`local-daemon.test.ts`, `window-registry.test.ts`) <!-- R6 -->

### Phase 4: Frontend (`app/frontend/`)

- [x] T009 [P] Simplify `app/frontend/src/api/client.ts`, `app/frontend/src/lib/shell.ts`, `app/frontend/src/components/settings-remote-other-hosts.tsx`, `settings-remote-panel.tsx`, and `settings-remote-this-host.tsx` (remove Tailscale checkbox, `readOnly` / `rk remote remove` notice, `"ssh"` transport, `s.remote` filter) and update `client.test.ts` and `settings-remote-panel.test.tsx` <!-- R8 -->
- [x] T010 [P] Remove `"tunnel"` (`3100–3199`) from `app/frontend/src/lib/shell-strip.ts` and `app/frontend/src/components/desktop-shell/nameplate.tsx`, remove `rk-remotes` rows/clauses from `app/frontend/src/components/system-card.tsx` and `app/frontend/src/components/server-dialogs.tsx`, and update unit tests (`shell-strip.test.ts`, `nameplate.test.tsx`, `titlebar-strip.test.tsx`, `system-card.test.tsx`, `server-dialogs.test.tsx`) <!-- R8 -->

### Phase 5: Docs, E2E, Demo Specs & Full Verification

- [x] T011 Update `docs/site/install.md`, Playwright e2e specs (`app/frontend/tests/e2e/settings-remote-ssh.spec.ts`, `app/frontend/tests/e2e/host-system-card.spec.ts`), Desktop e2e (`app/desktop/tests/e2e/_ssh-rk-stub.cjs`, `ssh-tailscale-handoff.spec.ts`), and demo scripts (`app/backend/tests/demo/ssh-tailscale-handoff.demo`, `app/frontend/tests/demo/ssh-tailscale-handoff.demo.ts`, `app/desktop/tests/demo/ssh-tailscale-handoff.demo.ts`) <!-- R9 -->
- [x] T012 Run full verification gates: `just lint`, `just test-backend-race`, `just test-demo`, `just test-frontend`, `just test-e2e`, Desktop `pnpm run compile && pnpm test` + Electron e2e (`ssh-tailscale-handoff`, `hosts-yaml-sync`, `dead-host-recovery`), and `just build` <!-- R9 -->

## Execution Order

- T001 and T002 unblock T003, T004, and T006.
- T005 is independent and can run alongside Phase 2 tasks.
- T007 unblocks T008.
- T009 and T010 can run in parallel with Phase 3 after API shapes in T006 are settled.
- T011 depends on T003–T010; T012 runs last as the full verification gate.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `app/backend/internal/hosts/bootstrap.go` implements one-shot SSH bootstrap → `tsnet` (probe, install/upgrade-if-older, `rk daemon start`, `rk whoami --json` reuse or streaming `rk tailscale on`, local health probe, self-dedupe, atomic `hosts.yaml` update, non-fatal offline warning) with zero imports on `internal/tmux`, `internal/daemon`, `internal/settings`, or `api`
- [x] A-002 R2: `rk hosts bootstrap <ssh-target> [--name NAME] [--json]` is registered on `hostsCmd` with `usageArgs`, streams progress to stderr (suppressed under `--quiet`), prints bare canonical URL on stdout in text mode and standard JSON envelope under `--json`, and appears in `rk help-dump`
- [x] A-003 R5: `POST /api/hosts/connect-ssh` invokes `rk hosts bootstrap <target> --json`, streams NDJSON progress frames, returns the direct HTTPS origin/name/transport/warning in the `done` frame, and `GET /api/hosts` serves only `hosts.yaml` entries
- [x] A-004 R6: Desktop Shell `app/desktop/src/ssh-bootstrap.ts` parses `rk hosts bootstrap --json`, and both `Settings → Remote → Add via SSH` (`hosts:connect-ssh`, `switchToHost: false`) and the welcome SSH rung (`remote:connect`, `switchToHost: true`) complete direct Tailscale registration without attaching a `remote` tag
- [x] A-005 R8: `Settings → Remote → Add via SSH` has no Tailscale checkbox, no `readOnly` / `rk remote remove` hints appear anywhere in the frontend, and `SystemCard` / `ServerDialogs` no longer show `remotes` / `rk-remotes` tunnels

### Behavioral Correctness

- [x] A-006 R2: `rk hosts list`, `rk hosts remove`, and `rk hosts check` operate exclusively on `~/.config/hexokit/hosts.yaml` (table header `NAME / TRANSPORT / URL / CANONICAL`, no `rk remote` hints)
- [x] A-007 R3: `--host <name|url>` resolves strictly `hosts.yaml` → raw HTTP(S) URL, `rk daemon restart --full` performs no remote tunnel reconnect, and `rk url` remains strictly bind-derived
- [x] A-008 R4: `portpolicy.Summary()` returns `"rig 21000–21299, sentinel 21999, gh-hooks 21900"` and ports `3100–3199` are no longer treated as a reserved block by `rk ports`, `rk doctor`, or `rk serve`
- [x] A-009 R7: `loadHosts` in `app/desktop/src/hosts.ts` silently drops legacy entries with non-empty `remote` strings while preserving valid entries and falling back `activeId` when needed, and ignores any leftover `~/.config/rk/remotes.yaml` on disk

### Removal Verification

- [x] A-010 R3: `app/backend/cmd/rk/remote.go`, `app/backend/cmd/rk/remote_test.go`, and `app/backend/internal/remote/` are deleted; `rk remote` is an unknown command and absent from `rk help-dump`; `"remote"` is removed from `internal/mcp` `neverTools` while `"hosts"` remains; `"rk-remotes"` is removed from `internal/snapshot/restorable.go`
- [x] A-011 R3: `TransportSSH` is removed from `internal/hosts` and `HostTransport` in `app/frontend/src/api/client.ts`; `isSSH` is removed from `hosts.CanAutoSwitchURL`
- [x] A-012 R6: `app/desktop/src/remote-host.ts` and `remote-host.test.ts` are deleted; `ensureRemoteConnected`, `HostEntry.remote`, `RecoverVariant = "ssh"`, and `webProxyModeFor` `remote` handling are completely removed
- [x] A-013 R8: `TUNNEL_PORT_MIN`/`TUNNEL_PORT_MAX` (`3100–3199`) and `"tunnel"` are removed from `HostKind`, `hostReach`, `HOST_KIND_LABEL`, and `Nameplate` (`KIND_GLYPHS`)

### Scenario Coverage

- [x] A-014 R1: Unit tests in `app/backend/internal/hosts/bootstrap_test.go` exercise cold install, version skew upgrade/no-downgrade/dev-skip, `whoami` reuse, streaming `tailscale on` handoff, unreachable-peer warning, self-dedupe refusal, and clean error without tunnel fallback
- [x] A-015 R7: Unit tests in `app/desktop/src/hosts.test.ts` and `ssh-bootstrap.test.ts` verify legacy `hosts.json` `remote`-entry drop + `activeId` fallback and `parseHostsBootstrapJson` valid/malformed/error envelopes
- [x] A-016 R9: Updated Playwright e2e (`settings-remote-ssh.spec.ts`, `host-system-card.spec.ts`), Electron e2e (`ssh-tailscale-handoff.spec.ts`), CLI demo (`just test-demo`), and `docs/site/install.md` all pass and carry valid Test Intent Comments

### Edge Cases & Error Handling

- [x] A-017 R1: When `rk tailscale on` fails or prints no HTTPS URL, `hosts.Bootstrap` returns an actionable error and makes no mutation to `hosts.yaml`
- [x] A-018 R2: Re-bootstrapping an already registered URL is idempotent; passing a conflicting `--name` or colliding derived name against a different URL returns a clear error without clobbering `hosts.yaml`

### Code Quality

- [x] A-019 Pattern consistency: New Go and TypeScript code follows naming, error-handling, `outputSink`, and pure-module patterns of surrounding code
- [x] A-020 No unnecessary duplication: Existing `hosts.ValidateName`, `hosts.NormalizeOrigin`, `hosts.Update`, `hosts.Probe`, `hosts.IsSelf`, and `validate.ValidateRemoteTarget` utilities are reused
- [x] A-021 Subprocess safety: Every Go `exec.CommandContext` and Node `execFile` call uses explicit argv slices and bounded timeouts — zero shell strings or `exec()`/`execSync()`
- [x] A-022 Closed-set enum discipline: `hosts.Transport` remains a closed-set named type with `ParseTransport` and exhaustive switches (`just lint` passes cleanly)
- [x] A-023 Frontend type narrowing: TypeScript code uses `if` guards and discriminated unions rather than unsafe `as` casts
- [x] A-024 Verification gates: `just lint`, `just test-backend-race`, `just test-demo`, `just test-frontend`, `just test-e2e`, Desktop unit + Electron e2e, and `just build` all pass

### Security

- [x] A-025 R1: Hostile SSH targets (leading `-`, whitespace, control chars, quotes) are rejected by `validate.ValidateRemoteTarget` before any `ssh` subprocess spawns, and `ssh` always receives `-o BatchMode=yes -- <target> <fixed-literal>`
- [x] A-026 R5: `POST /api/hosts/connect-ssh` enforces loopback-only remote address (rejecting `X-Forwarded-For`) and non-Windows gate before executing `rk hosts bootstrap`

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/backend/internal/ports/collector.go:62` (`ListeningNow`) and `app/backend/internal/ports/collector_test.go:164` (`TestListeningNow_OneShotSortedEnumeration`) — one-shot synchronous listening-port enumeration added solely for `rk remote add`'s local-port collision check; now has zero production callers across the repository.

## Deferred Findings

- should-fix — `app/desktop/src/main.ts:2301` — `showWedgedDaemonDialog` still displays stale user-facing detail `"Restarting briefly interrupts local SSH tunnels; they reconnect automatically."` after SSH tunnels and tunnel reconnect were retired.
- should-fix — `README.md:186,243,258` — still documents the retired `xk remote` CLI row, welcome SSH onboarding via `xk remote`, and `rk-remotes` / remote-tunnel reconnect under `xk daemon restart --full`.
- should-fix — `app/desktop/src/main.ts:2588-2592` — `parsimony (reuse-existing-utility)`: inline `resultOrigin.includes(".ts.net")` transport classification duplicates `isTsnetOrigin` from `./hosts` (and `classifyBootstrapTransport` in `./ssh-bootstrap`) and uses substring `includes` rather than hostname suffix matching.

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

8 assumptions (3 certain, 5 confident, 0 tentative).
