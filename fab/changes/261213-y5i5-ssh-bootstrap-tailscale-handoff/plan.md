# Plan: SSH Bootstrap Tailscale Handoff & Auto-Add

**Change**: 261213-y5i5-ssh-bootstrap-tailscale-handoff
**Intake**: `intake.md`

## Requirements

### Remote SSH Bootstrap (`app/backend/internal/remote/`)

#### R1: Fixed remote command literals, streaming SSH exec, and `whoami` parser
`internal/remote/ssh.go` SHALL define compile-time fixed remote literals `remoteWhoamiJSONCmd = remotePathPrefix + " rk whoami --json"` and `remoteTailscaleOnCmd = remotePathPrefix + " rk tailscale on"` with `sshTailscaleOnTimeout = 5*time.Minute + 30*time.Second`. It SHALL provide a package-level streaming subprocess seam `runCmdStreamFn` and `sshExecStream(ctx, target, remoteCmd, timeout, onStderrLine)` running `ssh -o BatchMode=yes -o ConnectTimeout=5 <target> <remoteCmd>` via `exec.CommandContext` while streaming non-empty trimmed stderr lines to `onStderrLine` and buffering full stdout/stderr. It SHALL provide pure `parseRemoteWhoami(stdout)` decoding `{"ok":true,"result":{...}}` and returning `(_, false)` on malformed or older-rk output.

- **GIVEN** a remote host running `rk tailscale on` that writes a Tailscale login URL to stderr and `https://hk-box.tail1234.ts.net\n` to stdout
- **WHEN** `sshExecStream` executes `remoteTailscaleOnCmd`
- **THEN** each non-empty trimmed stderr line is delivered incrementally to `onStderrLine`
- **AND** the returned `execResult.stdout` holds the canonical URL while zero user input is ever interpolated into the remote command string

#### R2: Automatic direct Tailscale handoff and `hosts.yaml` auto-add on `ConnectWithOptions`
`internal/remote/connect.go` SHALL keep `Connect(...)` as a backward-compatible wrapper around `ConnectWithOptions(ctx, storePath, nameOrTarget, localVersion, opts, progress)`. After bootstrapping/updating `rk` and starting the remote daemon (steps 1–4), `ConnectWithOptions` SHALL probe `remoteWhoamiJSONCmd`. When `whoami` reports a valid normalized `canonicalUrl` and local `hosts.Probe` (5 s bound) succeeds, it SHALL refuse self-registration (`hosts.IsSelf`), atomically register or idempotently update the entry in local `hosts.yaml` (`hosts.Update`, name precedence: registered `remotes.yaml` name → `hosts.DeriveName` → `DefaultName(target)`), leave `remotes.yaml` untouched, skip steps 5–7 (`rk url` and `ssh -L` tunnel), and return `Origin = canonicalUrl`, `DirectURL = canonicalUrl`, `Transport = hosts.ClassifyTransport(canonicalUrl)`, `HostName`, and `AddedToHosts = true`. When `whoami` fails/returns `local-only` or when `hosts.Probe` fails with `opts.Tailscale == false`, it SHALL warn (when a `canonicalUrl` existed but was unreachable) and fall through cleanly to steps 5–7 (`rk url` + `ssh -L` tunnel).

- **GIVEN** a registered remote whose `rk whoami --json` reports `https://hk-buildbox.tail1234.ts.net` and local `hosts.Probe` returns `200 {"status":"ok"}`
- **WHEN** `ConnectWithOptions` runs without `--tailscale`
- **THEN** the entry is persisted in local `hosts.yaml`, zero tmux tunnel commands execute, and `res.Origin` is `https://hk-buildbox.tail1234.ts.net`

- **GIVEN** a registered remote whose `rk whoami --json` reports `https://hk-buildbox.tail1234.ts.net` but local `hosts.Probe` fails
- **WHEN** `ConnectWithOptions` runs with `Tailscale: false`
- **THEN** progress notes the fallback to SSH tunnel and steps 5–7 open the `ssh -L` tunnel returning `http://127.0.0.1:<local_port>`

#### R3: Opt-in `--tailscale` enrollment and unregistered target support
When `opts.Tailscale` is `true`, `ConnectWithOptions` SHALL bypass the local tmux ≥ 3.4 floor gate (no local tmux tunnel is created) and SHALL resolve `nameOrTarget` against `remotes.yaml` first, falling back to treating an unregistered argument as a raw SSH target validated via `validate.ValidateRemoteTarget` without mutating `remotes.yaml` (plain `Connect` with `Tailscale: false` MUST keep both the entry tmux ≥ 3.4 floor gate and the `remotes.yaml` lookup requirement unchanged). If Step 4b (`whoami --json`) found no ready `canonicalUrl`, `ConnectWithOptions` SHALL run `remoteTailscaleOnCmd` via `sshExecStream` relaying stderr lines through `progress`, extract the normalized HTTPS URL from stdout (falling back once to `remoteWhoamiJSONCmd` if needed), check `hosts.IsSelf`, and register/update `hosts.yaml`. If local `hosts.Probe` fails under `Tailscale: true`, it SHALL still persist the entry in `hosts.yaml` and return `Origin = canonicalUrl` with a non-fatal `Warning`.

- **GIVEN** an unregistered valid SSH target `user@freshbox` on a machine with tmux < 3.4 and a remote box with `tailscale.enabled: false`
- **WHEN** `ConnectWithOptions` runs with `Tailscale: true`
- **THEN** it bootstraps/starts the remote daemon, streams `rk tailscale on` stderr login/cert lines to `progress`, registers the resulting `canonicalUrl` in local `hosts.yaml`, does not create a `remotes.yaml` entry or tmux tunnel, and returns `Origin = canonicalUrl`

- **GIVEN** a hostile unregistered target `-oProxyCommand=id` with `Tailscale: true`
- **WHEN** `ConnectWithOptions` runs
- **THEN** `ValidateRemoteTarget` rejects it before any subprocess executes

### CLI Surface (`app/backend/cmd/rk/remote.go`)

#### R4: `rk remote connect --tailscale` flag and Principle 9 output contract
`cmd/rk/remote.go` SHALL keep the exact six subcommands (`add`, `connect`, `list`, `status`, `disconnect`, `remove` — no `update` verb) and add `--tailscale` (bool, default `false`) to `rk remote connect <name|target>`, updating `remoteConnectCmd.Long` to document direct Tailscale handoff, `--tailscale`, and `hosts.yaml` registration. `runRemoteConnect` SHALL wire `hostsPathFn()`, `hostsHTTPClientFn`, and best-effort local self identity into `remote.ConnectWithOptions`, emit all progress/install/update/warning chatter via `sink.Notef` (stderr, suppressed by `--quiet`), and emit ONLY `res.Origin` via `sink.Dataf` (stdout, preserved by `--quiet`).

- **GIVEN** `rk remote connect user@box --tailscale --quiet` against a stubbed SSH remote
- **WHEN** the command succeeds
- **THEN** stdout contains only `https://hk-box.tail1234.ts.net\n`, stderr is empty, exit code is `0`, and `hosts.yaml` contains the registered host

### Local-Host Browser Streaming API (`app/backend/api/`, `app/frontend/src/api/`)

#### R5: Loopback-only `POST /api/hosts/connect-ssh` NDJSON seam and typed client
`app/backend/api/hosts.go` and `router.go` SHALL expose `POST /api/hosts/connect-ssh` (uniform POST per Constitution IX) gated strictly to loopback callers (`isLoopbackRemoteAddr(r.RemoteAddr)` AND empty `X-Forwarded-For` — returning `403` otherwise) and non-Windows hosts (`400` on `windows`). It SHALL validate `req.Target` via `validate.ValidateRemoteTarget` (`400` before any exec) and invoke the local `rk remote` CLI seam (`resolveSelfPathFn()`, injectable via `s.hostsConnectSSHFn`) under a 10-minute context derived from `r.Context()`, streaming `application/x-ndjson` lines (`progress`, `done`, `error`) flushed via `http.Flusher`. `app/frontend/src/api/client.ts` SHALL provide `connectSshHost({ target, tailscale }, onProgress, signal)` consuming the NDJSON stream incrementally.

- **GIVEN** a `POST /api/hosts/connect-ssh` request arriving with a non-loopback `RemoteAddr` or non-empty `X-Forwarded-For`
- **WHEN** `handleHostsConnectSSH` handles it
- **THEN** it responds `403` without spawning any subprocess

- **GIVEN** a valid loopback `POST /api/hosts/connect-ssh` request with `{"target":"user@box","tailscale":true}`
- **WHEN** the CLI seam streams progress lines and prints `https://hk-box.tail1234.ts.net`
- **THEN** the response streams `{"type":"progress",...}` frames followed by `{"type":"done","origin":"https://hk-box.tail1234.ts.net","transport":"tailnet",...}`

### Desktop Shell Handoff & Bridge (`app/desktop/src/`)

#### R6: Direct Tailscale handoff in `connectRemoteHost` and additive `runkitShell.hosts` SSH bridge
`app/desktop/src/remote-host.ts` SHALL add electron-free pure helper `classifyConnectOrigin(origin, tunnelOrigin?)` distinguishing `"direct"` non-loopback origins from `"tunnel"` loopback origins. `app/desktop/src/main.ts` `connectRemoteHost` SHALL accept `{ tailscale?: boolean; switchToHost?: boolean }`: when `tailscale: true`, invoke `rk remote connect <target> --tailscale` directly; when `classifyConnectOrigin` yields `"direct"`, reconcile `hosts.yaml` (`reconcileHostsYaml()`), best-effort enrich `accentColor`/`canonicalUrl` via `pingServer`, NEVER attach `remote: info.name` or call `markRemoteConnected`, and optionally switch only when `switchToHost` is true; also surface `connected.notInstalled` cleanly as `"The HexoKit daemon is not installed on this machine"`. `preload.ts` and `main.ts` SHALL expose additive `runkitShell.hosts.connectSsh(payload)` (`hosts:connect-ssh`, gated by `isHostsMutationSender` and rejected on `win32`, default `switchToHost: false`) and `runkitShell.hosts.onSshProgress(handler)` (`hosts:ssh-progress`, returning unsubscribe).

- **GIVEN** `connectRemoteHost` runs `rk remote connect` and stdout ends with `https://hk-box.tail1234.ts.net` while `hosts.yaml` now contains `box`
- **WHEN** `connectRemoteHost` completes
- **THEN** the host entry in `hosts.json` carries `url: "https://hk-box.tail1234.ts.net"` with NO `remote` field and `markRemoteConnected` is not invoked

### Settings → Remote → Other hosts UI (`app/frontend/src/`)

#### R7: **Add via SSH** inline flow in Settings → Remote → Other hosts
`app/frontend/src/lib/shell.ts` SHALL structurally narrow `canConnectShellSsh()`, `connectShellSsh()`, and `onShellSshProgress()` additively on `runkitShell.hosts`. `SettingsRemotePanel` and `SettingsRemoteOtherHosts` SHALL render an **Add via SSH** button beside `+ Add host` ONLY when in Desktop Shell (`canConnectShellSsh() && shellInfo()?.platform !== "win32"`) OR in a browser viewing a local non-Windows host (`hostReach(window.location.origin).kind === "local" && selfOs !== "windows"`). The inline `AddSshHostForm` SHALL provide an SSH target input, an unchecked-by-default **Enable built-in Tailscale (`--tailscale`)** checkbox, Connect/Cancel controls (aborting in-flight browser fetch on Cancel), and a live progress feed rendering `safeHttpUrl`-validated clickable login/admin links and copyable `tailscale lock sign` commands via `CopyValueButton`. On success, it refreshes the host list without switching away from Settings and surfaces any non-fatal warning.

- **GIVEN** a user opens Settings → Remote → Other hosts in Desktop Shell (Linux/macOS) or a local-host browser
- **WHEN** they click **Add via SSH**, enter `user@box`, optionally check **Enable built-in Tailscale**, and click **Connect**
- **THEN** streamed progress lines (including clickable Tailscale login links) render live, the host list refreshes upon completion, and errors render inline without losing the entered target

- **GIVEN** a user opens Settings → Remote → Other hosts in a plain browser connected to a remote `https://hk-box.tail1234.ts.net` URL
- **WHEN** the panel renders
- **THEN** the **Add via SSH** button is not rendered

### Verification & PR Evidence

#### R8: Unit tests, Playwright e2e specs, and 3-lane `just demo` evidence specs
The change SHALL include unit tests covering all new backend, desktop, and frontend logic, Playwright e2e specs under `app/frontend/tests/e2e/` and `app/desktop/tests/e2e/` with mandatory `Proves:` and `Steps:` JSDoc blocks (Constitution § Test Intent Comments), and committed demo specs for all three lanes (`app/backend/tests/demo/ssh-tailscale-handoff.demo`, `app/frontend/tests/demo/ssh-tailscale-handoff.demo.ts`, `app/desktop/tests/demo/ssh-tailscale-handoff.demo.ts`) per Constitution § PR Evidence.

- **GIVEN** the implementation is complete
- **WHEN** `just lint`, `just test-backend`, `just test-frontend`, `app/desktop` compile + `node --test`, and the new e2e/demo specs run
- **THEN** all lint, unit, e2e, and demo checks pass cleanly

### Design Decisions

#### Direct-URL handoff probes local reachability before skipping SSH tunnel
**Decision**: After `rk whoami --json` returns a `canonicalUrl`, `ConnectWithOptions` probes `GET <canonicalUrl>/api/health` (5 s timeout) locally before skipping `ssh -L`; without `--tailscale`, an unreachable `canonicalUrl` warns and falls back to the SSH tunnel, while `--tailscale` still registers `canonicalUrl` in `hosts.yaml` with a non-fatal warning.
**Why**: Prevents stranding non-tailnet clients that SSH into a Tailscale-enabled box while letting `--tailscale` complete onboarding from a bastion or headless host.
**Rejected**: Blindly skipping the tunnel without probing (breaks non-tailnet laptops) or failing `--tailscale` when the local box lacks tailnet reachability (discards a successful remote Tailscale enrollment).
*Introduced by*: 261213-y5i5-ssh-bootstrap-tailscale-handoff

#### Loopback-only `POST /api/hosts/connect-ssh` NDJSON seam wrapping `rk remote`
**Decision**: Browser local-host **Add via SSH** calls `POST /api/hosts/connect-ssh`, restricted to loopback `RemoteAddr` with empty `X-Forwarded-For` on non-Windows hosts, spawning the local `rk remote` binary via `resolveSelfPathFn()` and streaming NDJSON progress lines.
**Why**: Preserves Constitution IX (POST-only mutations), Constitution III (CLI owns SSH bootstrap and tunnels), and the plan's security boundary (only Desktop Shell or local-host browser can trigger local SSH).
**Rejected**: Allowing SSH bootstrap over `tsnet` or remote origins (enables remote-initiated SSH from the daemon host) or polling a job status endpoint (banned by Code Quality).
*Introduced by*: 261213-y5i5-ssh-bootstrap-tailscale-handoff

## Tasks

### Phase 1: Backend Remote Substrate & CLI

- [x] T001 Add `remoteWhoamiJSONCmd`, `remoteTailscaleOnCmd`, `sshTailscaleOnTimeout`, `runCmdStreamFn`/`sshExecStream`, and `parseRemoteWhoami` in `app/backend/internal/remote/ssh.go` with unit tests in `app/backend/internal/remote/ssh_test.go` <!-- R1 -->
- [x] T002 Implement `ConnectOptions`, `ConnectWithOptions`, `whoami` direct-URL reachability handoff, `hosts.yaml` auto-add/self-dedupe, `--tailscale` streaming enrollment, unregistered target validation, and conditional tmux floor bypass in `app/backend/internal/remote/connect.go` with unit tests in `app/backend/internal/remote/connect_test.go` <!-- R2 --> <!-- R3 -->
- [x] T003 Add `--tailscale` flag, updated help text, and `hosts.yaml` / self-health seam wiring to `rk remote connect` in `app/backend/cmd/rk/remote.go` with unit tests in `app/backend/cmd/rk/remote_test.go` (and update `docs/site/skill/` if applicable) <!-- R4 -->

### Phase 2: Local-Host HTTP Streaming Seam & Frontend Client

- [x] T004 Add loopback-only `POST /api/hosts/connect-ssh` NDJSON streaming handler (`handleHostsConnectSSH`, `hostsConnectSSHFn` seam) in `app/backend/api/hosts.go` and `app/backend/api/router.go` with unit tests in `app/backend/api/hosts_test.go` <!-- R5 -->
- [x] T005 [P] Add streaming `connectSshHost` client and NDJSON parser in `app/frontend/src/api/client.ts` with unit tests in `app/frontend/src/api/client.test.ts` <!-- R5 -->

### Phase 3: Desktop Shell Handoff & `runkitShell.hosts` SSH Bridge

- [x] T006 [P] Add pure `classifyConnectOrigin` helper in `app/desktop/src/remote-host.ts` with `node:test` coverage in `app/desktop/src/remote-host.test.ts` <!-- R6 -->
- [x] T007 Update `connectRemoteHost` for direct-URL Tailscale handoff (`reconcileHostsYaml`, no `remote` tag, `notInstalled` message) and expose additive `hosts:connect-ssh` / `hosts:ssh-progress` IPC in `app/desktop/src/main.ts` and `app/desktop/src/preload.ts` <!-- R6 -->

### Phase 4: Settings → Remote → Other hosts UI

- [x] T008 Add structural narrowing helpers `canConnectShellSsh`, `connectShellSsh`, and `onShellSshProgress` in `app/frontend/src/lib/shell.ts` with unit tests in `app/frontend/src/lib/shell.test.ts` <!-- R7 -->
- [x] T009 Add **Add via SSH** visibility gating and inline `AddSshHostForm` (SSH target, unchecked-by-default `--tailscale` checkbox, streamed progress with clickable `safeHttpUrl` login links & copyable Tailnet Lock commands, Cancel abort) in `app/frontend/src/components/settings-remote-panel.tsx` and `app/frontend/src/components/settings-remote-other-hosts.tsx`, with unit tests in `app/frontend/src/components/settings-remote-panel.test.tsx` <!-- R7 -->

### Phase 5: E2E Specs, Demo Specs & Verification

- [x] T010 Add Playwright e2e specs `app/frontend/tests/e2e/settings-remote-ssh.spec.ts` and `app/desktop/tests/e2e/ssh-tailscale-handoff.spec.ts` (each with `Proves:` and `Steps:` JSDoc comments) <!-- R8 -->
- [x] T011 [P] Add committed 3-lane PR evidence demo specs: `app/backend/tests/demo/ssh-tailscale-handoff.demo`, `app/frontend/tests/demo/ssh-tailscale-handoff.demo.ts`, and `app/desktop/tests/demo/ssh-tailscale-handoff.demo.ts` <!-- R8 -->
- [x] T012 Run verification gates (`just lint`, `just test-backend`, `just test-frontend`, desktop compile + `node --test`, Playwright e2e specs, and `just build`) and fix any issues <!-- R8 -->

## Execution Order

- T001 blocks T002, which blocks T003.
- T004 depends on T003's `--tailscale` CLI contract; T005 can run in parallel with T004.
- T006 blocks T007; T007 and T008 can precede T009.
- T010 and T011 run after T003, T004, T005, T007, T009; T012 runs last.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `remoteWhoamiJSONCmd`, `remoteTailscaleOnCmd`, `sshTailscaleOnTimeout`, `runCmdStreamFn`/`sshExecStream`, and `parseRemoteWhoami` exist in `app/backend/internal/remote/ssh.go` with unit tests
- [x] A-002 R2: `ConnectWithOptions` probes `rk whoami --json`, verifies local reachability via `hosts.Probe`, checks `hosts.IsSelf`, updates `hosts.yaml` atomically, and skips opening `ssh -L` when directly reachable
- [x] A-003 R3: `ConnectWithOptions` with `Tailscale: true` accepts registered or validated unregistered targets, bypasses the local tmux floor gate, streams `rk tailscale on` stderr to `progress`, and registers the resulting `canonicalUrl` in `hosts.yaml`
- [x] A-004 R4: `rk remote connect <name|target> --tailscale` flag is registered, six-verb surface is preserved, help text is updated, and stdout emits only the final origin URL under Principle 9
- [x] A-005 R5: `POST /api/hosts/connect-ssh` streams NDJSON `progress`/`done`/`error` frames via the local `rk remote` CLI seam and `connectSshHost` in `app/frontend/src/api/client.ts` consumes them incrementally
- [x] A-006 R6: Desktop Shell `connectRemoteHost` distinguishes direct Tailscale origins from SSH tunnel origins (reconciling `hosts.yaml` with no `remote` tag) and exposes additive `runkitShell.hosts.{connectSsh,onSshProgress}`
- [x] A-007 R7: **Settings → Remote → Other hosts** renders **Add via SSH** in Desktop Shell (non-Windows) and local-host browser (non-Windows), hidden on remote browser origins and Windows, with unchecked-by-default `--tailscale`, streamed progress, clickable auth URLs, and copyable Tailnet Lock commands
- [x] A-008 R8: Unit tests, Playwright e2e specs (with `Proves:`/`Steps:` JSDoc comments), and all 3 `just demo` specs (`cli`, `web`, `shell`) are committed and passing

### Behavioral Correctness

- [x] A-009 R2: Boxes without Tailscale (or whose `canonicalUrl` is unreachable locally without `--tailscale`) keep the existing `remotes.yaml` + `ssh -L` tunnel flow and `http://127.0.0.1:<local_port>` origin unchanged
- [x] A-010 R3: Plain `rk remote connect` without `--tailscale` preserves the entry local tmux ≥ 3.4 hard refusal and the `remotes.yaml` registration requirement
- [x] A-011 R6: Desktop Shell Settings **Add via SSH** defaults `switchToHost: false` (does not switch away from Settings), while welcome-page SSH connect still switches to the connected host and handles direct Tailscale origins without tagging `remote`

### Scenario Coverage

- [x] A-012 R2: Automated test exercises `whoami --json` direct handoff (zero tmux tunnel calls, `hosts.yaml` updated, idempotent re-connect) and unreachable-canonical fallback to SSH tunnel
- [x] A-013 R3: Automated test exercises `--tailscale` on an unregistered target with streamed login URL relay and `hosts.yaml` auto-add, plus non-fatal warning when local reachability fails
- [x] A-014 R7: Frontend/Playwright tests exercise both Desktop Shell and local-host browser **Add via SSH** flows (including clickable Tailscale auth URL rendering and hidden state on remote browser origin)

### Edge Cases & Error Handling

- [x] A-015 R2: Older remote `rk` without `whoami` subcommand or malformed `whoami` JSON degrades silently to the existing `rk url` + tunnel path without failing connect
- [x] A-016 R2: Self-dedupe refuses registering this host's own `canonicalUrl` into `hosts.yaml`
- [x] A-017 R6: Missing `rk` binary during Desktop Shell `connectRemoteHost` connect leg surfaces `"The HexoKit daemon is not installed on this machine"` cleanly

### Code Quality

- [x] A-018 Pattern consistency: Go backend uses named closed-set types/seams, frontend uses structural type narrowing (no `as` assertions), and no client polling is introduced
- [x] A-019 No unnecessary duplication: Reuses `internal/hosts` (`NormalizeOrigin`, `Probe`, `DeriveName`, `IsSelf`, `Update`), `validate.ValidateRemoteTarget`, `resolveSelfPathFn`, `safeHttpUrl`, and `CopyValueButton`
- [x] A-020 Verification gates: `just lint`, `just test-backend`, `just test-frontend`, desktop compile + `node --test`, and `just build` pass cleanly

### Security

- [x] A-021 R1: All subprocess calls in Go (`exec.CommandContext`) and Node (`execFile`) use explicit argument slices and bounded timeouts; zero user input is interpolated into remote command strings, and hostile targets (`-oProxyCommand=...`) are rejected by `ValidateRemoteTarget` before any subprocess runs
- [x] A-022 R5: `POST /api/hosts/connect-ssh` rejects non-loopback `RemoteAddr`, non-empty `X-Forwarded-For`, and Windows hosts before spawning any subprocess, and `hosts:connect-ssh` IPC enforces `isHostsMutationSender` and rejects `win32`

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

None — this change adds new functionality without making existing code redundant.

## Deferred Findings

- should-fix — `app/desktop/src/main.ts:2579` — `directOrigin.includes(".ts.net")` matches `.ts.net` anywhere in the origin string instead of checking the hostname suffix (`new URL(directOrigin).hostname.endsWith(".ts.net")`) as `hosts.ClassifyTransport` and `hostReach` do.
- should-fix — `app/frontend/src/lib/shell.ts:1056-1066` — `narrowShellTransport` duplicates `parseHostTransport` in `app/frontend/src/api/client.ts:2812` (`reuse-existing-utility`); exporting and reusing `parseHostTransport` avoids keeping two copies of the closed transport set.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | `ConnectWithOptions` wraps `Connect` so callers like `rk daemon restart --full` require no signature changes | Existing internal callers only need default options; additive `ConnectOptions` avoids churn | S:85 R:95 A:95 D:90 |
| 2 | Confident | `POST /api/hosts/connect-ssh` wraps the local `rk remote` binary via `resolveSelfPathFn()` rather than calling `remote.ConnectWithOptions` directly in the HTTP handler | Matches Constitution III (`handleRestart`/`handleOperatorStart` precedent), ensures identical CLI/shell/browser behavior and `RK_CONFIG_DIR`/env inheritance, and stays mockable via `hostsConnectSSHFn` | S:75 R:85 A:85 D:80 |
| 3 | Confident | `AddSshHostForm` parses `https://...` URLs and `tailscale lock sign ...` commands out of streamed progress lines using `safeHttpUrl` without requiring a custom structured CLI protocol | Keeps `rk remote connect` stderr human-readable under Principle 9 and works uniformly across both Desktop Shell IPC and browser NDJSON streams | S:75 R:90 A:85 D:80 |

3 assumptions (1 certain, 2 confident, 0 tentative).
