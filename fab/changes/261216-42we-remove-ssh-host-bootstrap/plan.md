# Plan: Remove Run over SSH & xk hosts bootstrap (Plan Step H1)

**Change**: 261216-42we-remove-ssh-host-bootstrap
**Intake**: `intake.md`

## Requirements

### Backend: Retire SSH Host Bootstrap & Validator

#### R1: Remove `internal/hosts` SSH bootstrap engine and unused target validator
The backend SHALL remove `app/backend/internal/hosts/bootstrap.go`, `app/backend/internal/hosts/bootstrap_test.go`, `validate.ValidateRemoteTarget`, and `TestValidateRemoteTarget` completely, while preserving `internal/hosts` store/probe/validate functionality (`store.go`, `probe.go`, `validate.go`), `validate.ValidateRemoteName`, and `validate.ValidateSSHHost`.

- **GIVEN** the `app/backend/internal/hosts` and `app/backend/internal/validate` packages
- **WHEN** `go test ./internal/hosts/... ./internal/validate/...` runs
- **THEN** no `Bootstrap` or `ValidateRemoteTarget` symbols exist, and all remaining host-store, probe, name-validation, and `ssh_host` validation tests pass

#### R2: Remove `xk hosts bootstrap` CLI subcommand
`cmd/xk/hosts.go` SHALL NOT register a `bootstrap` subcommand on `hostsCmd` and SHALL NOT reference `hosts bootstrap` in command help, examples, seams (`hostsBootstrapFn`), or JSON result types. `help_dump_test.go` SHALL assert the exact remaining subcommand set `add`, `link`, `list`, `remove`, `check`.

- **GIVEN** the compiled `hexokit` / `xk` binary
- **WHEN** a user runs `xk hosts --help` or `xk hosts bootstrap user@box`
- **THEN** `xk hosts --help` lists `add`, `link`, `list`, `remove`, `check` with no `bootstrap` entry
- **AND** `xk hosts bootstrap user@box` exits non-zero as an unknown subcommand

#### R3: Remove `POST /api/hosts/connect-ssh` HTTP route
The HTTP router (`app/backend/api/router.go`) and hosts handler (`app/backend/api/hosts.go`) SHALL NOT register or implement `POST /api/hosts/connect-ssh`, `hostsConnectSSHFn`, or NDJSON SSH bootstrap streaming helpers, while preserving loopback-only `POST /api/hosts/link` (`isLoopbackRemoteAddr` and body-size limit) and all other `/api/hosts/*` endpoints.

- **GIVEN** a running `api.Server`
- **WHEN** a client sends `POST /api/hosts/connect-ssh`
- **THEN** the server responds with `404 Not Found` (no route registered)
- **AND** `POST /api/hosts/link`, `/api/hosts/add`, `/api/hosts/remove`, `/api/hosts/update-url`, and `/api/hosts/check` continue to pass all tests

### Desktop Shell: Retire SSH Bootstrap IPC, Helper, and Welcome Rung

#### R4: Remove Desktop Shell SSH bootstrap IPC, `ssh-bootstrap.ts`, and welcome `"or over SSH"` rung
`app/desktop` SHALL delete `src/ssh-bootstrap.ts` and `src/ssh-bootstrap.test.ts`, remove `hosts:connect-ssh`, `hosts:ssh-progress`, `remote:connect`, `remote:progress`, `bootstrapSshHost`, `runRkStreaming`, and the `__remote` preload bridge from `src/main.ts` and `src/preload.ts`, and remove `<section id="ssh">` / `wireSshSection` / `RemoteBridge` from `src/welcome/welcome.html` and `src/welcome/welcome.ts`. On macOS/Linux normal welcome, an `"or a URL"` divider SHALL still separate `#local` (`This Mac` / `This Machine`) from `#connect-form` (hidden on Windows and in dead-host recovery). Dead-host recovery `#recover-other` SHALL append `#connect-form` directly without `#ssh`. Obsolete SSH bootstrap e2e/demo specs (`ssh-tailscale-handoff.spec.ts`, `_ssh-xk-stub.cjs`, `ssh-tailscale-handoff.demo.ts`) SHALL be deleted, `dead-host-recovery` e2e/demo specs updated, and a shell demo added to cover Settings → Hosts → `Link new host`.

- **GIVEN** the compiled Electron Desktop Shell
- **WHEN** a window opens the welcome page, dead-host recovery, or Settings → Hosts
- **THEN** neither `#ssh`, `runkitShell.__remote`, `runkitShell.hosts.connectSsh`, nor `runkitShell.hosts.onSshProgress` exist
- **AND** all remaining Desktop Shell unit tests (`node --test "dist/**/*.test.js"`) and e2e specs (`dead-host-recovery`, `hosts-yaml-sync`) pass

### Frontend & Docs: Retire `Run over SSH` Tab, Wrappers, and Docs Mentions

#### R5: Simplify Settings → Hosts `LinkHostPanel` and remove client/shell SSH wrappers
`app/frontend/src/api/client.ts` SHALL remove `connectSshHost` (and its types), and `app/frontend/src/lib/shell.ts` SHALL remove `canConnectShellSsh`, `connectShellSsh`, and `onShellSshProgress` (and their types). `settings-remote-panel.tsx` and `settings-remote-other-hosts.tsx` SHALL remove `canAddViaSsh`, `AddSshHostForm`, `SshProgressLine`, `PROGRESS_URL_PATTERN`, `LOCK_COMMAND_PATTERN`, and the `Run on remote machine` / `Run over SSH` tab strip from `LinkHostPanel`. `LinkHostPanel` SHALL render `Run on remote machine` directly (showing the `New machine` | `Already installed` command view when `linkTargetCanonicalUrl !== ""`, or the Built-in Tailscale gate without `"use Run over SSH, or "` copy when empty).

- **GIVEN** a user viewing `Settings → Hosts` in a browser or Desktop Shell (both desktop and mobile viewports)
- **WHEN** the user clicks `Link new host`
- **THEN** `link-host-panel` opens directly into the `Run on remote machine` command view (when `linkTargetCanonicalUrl !== ""`) or the Built-in Tailscale gate (when empty), with no tab strip (`link-host-tab-command`, `link-host-tab-ssh`) and no `add-ssh-host-form`

#### R6: Update frontend tests, demos, and public install docs
`app/frontend/tests/e2e/settings-remote-ssh.spec.ts` and `app/frontend/tests/demo/ssh-tailscale-handoff.demo.ts` SHALL be deleted. `settings-remote-panel.test.tsx`, `settings-remote.spec.ts`, `settings-remote.demo.ts`, and `docs/site/install.md` SHALL be updated to reflect direct `Link new host` rendering and the two-option Desktop Shell welcome page, with all Playwright `test()` JSDoc intent comments updated in the same commit.

- **GIVEN** the updated test suites and docs
- **WHEN** `just lint`, `just test-backend`, `just test-frontend`, `just test-e2e "settings-remote"`, desktop compile/tests, and `just build` run
- **THEN** every gate passes with zero references to `connect-ssh`, `hosts bootstrap`, `AddSshHostForm`, or `Run over SSH` in active source, tests, or `docs/site/install.md`

### Non-Goals

- Implementing fast Go-orchestrated `xk hosts link --bootstrap` or terminal QR codes — owned by Wave 2 step H3 (`fast-hosts-link-bootstrap-qr`).
- Touching headless Linux `rk-desktop` detection or release `checksums.txt` — owned by Wave 1 step H2.
- Removing or modifying the per-host `ssh_host` configuration key (`Settings → Hosts → This host → SSH host`) or `validate.ValidateSSHHost`.

### Deprecated Requirements

#### One-shot SSH bootstrap to built-in Tailscale (`xk hosts bootstrap`, `bootstrap.go`, `POST /api/hosts/connect-ssh`, Desktop Shell SSH IPC, Settings `Run over SSH` tab, Welcome `"or over SSH"` rung)
**Reason**: Unnecessary onboarding complexity superseded by one-command remote linking (`curl -fsSL https://hexokit.com/link | sh -s -- <peer>` and `xk hosts link <peer>`).
**Migration**: Users onboard new machines via `Settings → Hosts → Link new host` (`Run on remote machine`) or `+ Add host` / `xk hosts add`.

## Tasks

### Phase 1: Backend Removal

- [x] T001 Delete `app/backend/internal/hosts/bootstrap.go` and `app/backend/internal/hosts/bootstrap_test.go`, and remove `ValidateRemoteTarget` and `TestValidateRemoteTarget` from `app/backend/internal/validate/validate.go` and `app/backend/internal/validate/validate_test.go` (preserving `ValidateRemoteName` and `ValidateSSHHost`) <!-- R1 -->
- [x] T002 Remove `hostsBootstrapCmd`, `hostsBootstrapFn`, `runHostsBootstrap`, `hostsBootstrapJSONResult`, flags, and `bootstrap` docs/tests from `app/backend/cmd/xk/hosts.go`, `app/backend/cmd/xk/hosts_test.go`, and `app/backend/cmd/xk/help_dump_test.go`; delete `app/backend/tests/demo/ssh-tailscale-handoff.demo` and add `app/backend/tests/demo/remove-ssh-host-bootstrap.demo` <!-- R2 -->
- [x] T003 Remove `POST /api/hosts/connect-ssh`, `hostsConnectSSHFn`, `hostsConnectGOOS`, NDJSON SSH bootstrap types/handlers, and tests from `app/backend/api/router.go`, `app/backend/api/hosts.go`, and `app/backend/api/hosts_test.go` (preserving `isLoopbackRemoteAddr` and body-size limit for `handleHostsLink`) <!-- R3 -->

### Phase 2: Desktop Shell Removal

- [x] T004 Delete `app/desktop/src/ssh-bootstrap.ts` and `app/desktop/src/ssh-bootstrap.test.ts`; remove `hosts:connect-ssh`, `hosts:ssh-progress`, `remote:connect`, `remote:progress`, `bootstrapSshHost`, `runRkStreaming`, `remoteErrorMessage`, `parseHostsConnectSshPayload`, `RK_REMOTE_CONNECT_TIMEOUT_MS`, and `__remote` from `app/desktop/src/main.ts` and `app/desktop/src/preload.ts`; update `app/desktop/src/local-daemon.test.ts` sample argv strings <!-- R4 -->
- [x] T005 Remove `<section id="ssh">`, SSH-only CSS, `RemoteBridge`, `getRemoteBridge`, `wireSshSection`, and `#ssh` DOM references from `app/desktop/src/welcome/welcome.html` and `app/desktop/src/welcome/welcome.ts`, preserving a standalone `"or a URL"` divider shown alongside `#local` on macOS/Linux normal welcome and clean `#connect-form` placement in `#recover-other` <!-- R4 -->
- [x] T006 Delete `app/desktop/tests/e2e/ssh-tailscale-handoff.spec.ts`, `app/desktop/tests/e2e/_ssh-xk-stub.cjs`, and `app/desktop/tests/demo/ssh-tailscale-handoff.demo.ts`; update `app/desktop/tests/e2e/dead-host-recovery.spec.ts` and `app/desktop/tests/demo/dead-host-recovery.demo.ts` (including JSDoc intent comments); add `app/desktop/tests/demo/remove-ssh-host-bootstrap.demo.ts` for Desktop Shell PR evidence <!-- R4 -->

### Phase 3: Frontend Removal, Docs & Verification

- [x] T007 [P] Remove `connectSshHost` and its types from `app/frontend/src/api/client.ts` and its tests from `app/frontend/src/api/client.test.ts`; remove `canConnectShellSsh`, `connectShellSsh`, `onShellSshProgress`, and their types/guards from `app/frontend/src/lib/shell.ts` and their tests from `app/frontend/src/lib/shell.test.ts` <!-- R5 -->
- [x] T008 Remove `AddSshHostForm`, `SshProgressLine`, `PROGRESS_URL_PATTERN`, `LOCK_COMMAND_PATTERN`, `canAddViaSsh`, and the `LinkHostPanel` tab strip from `app/frontend/src/components/settings-remote-other-hosts.tsx` and `app/frontend/src/components/settings-remote-panel.tsx`, rendering `Run on remote machine` (or the Built-in Tailscale gate without SSH copy) directly <!-- R5 -->
- [x] T009 Delete `app/frontend/tests/e2e/settings-remote-ssh.spec.ts` and `app/frontend/tests/demo/ssh-tailscale-handoff.demo.ts`; update `app/frontend/src/components/settings-remote-panel.test.tsx`, `app/frontend/tests/e2e/settings-remote.spec.ts`, `app/frontend/tests/demo/settings-remote.demo.ts`, and `docs/site/install.md`; run verification gates (`just lint`, `just test-backend`, `just test-frontend`, `just test-e2e "settings-remote"`, desktop compile/tests/e2e, `just build`) <!-- R6 -->

## Execution Order

- T001 precedes T002 and T003 (deleting `bootstrap.go` and `ValidateRemoteTarget` removes symbols referenced by `cmd/xk/hosts.go` and `api/hosts.go`).
- T004 precedes T005 and T006 (`main.ts`/`preload.ts` bridge removals before welcome/e2e updates).
- T007 precedes T008 (`client.ts`/`shell.ts` export removals before `settings-remote-other-hosts.tsx` and `settings-remote-panel.tsx` cleanup), and T008 precedes T009.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `app/backend/internal/hosts/bootstrap.go`, `bootstrap_test.go`, `validate.ValidateRemoteTarget`, and `TestValidateRemoteTarget` are deleted while `internal/hosts` store/probe/validate tests and `ValidateRemoteName`/`ValidateSSHHost` pass
- [x] A-002 R2: `xk hosts --help` lists only `add`, `link`, `list`, `remove`, `check`; `help_dump_test.go` and `cmd/xk/hosts_test.go` pass; `app/backend/tests/demo/remove-ssh-host-bootstrap.demo` exercises the CLI change
- [x] A-003 R3: `POST /api/hosts/connect-ssh` and `hostsConnectSSHFn` are removed from `api/router.go` and `api/hosts.go`, while `POST /api/hosts/link` and all other `/api/hosts/*` tests pass
- [x] A-004 R4: `app/desktop/src/ssh-bootstrap.ts` (+ test), `hosts:connect-ssh`, `hosts:ssh-progress`, `remote:connect`, `remote:progress`, `__remote`, and welcome `#ssh` are removed; welcome keeps `"or a URL"` divider alongside `#local` on macOS/Linux; Desktop Shell compiles and passes unit tests and updated `dead-host-recovery` e2e
- [x] A-005 R5: `connectSshHost`, `canConnectShellSsh`, `connectShellSsh`, `onShellSshProgress`, `AddSshHostForm`, `SshProgressLine`, `canAddViaSsh`, and `LinkHostPanel`'s tab strip are removed; `Link new host` renders `Run on remote machine` (or the Built-in Tailscale gate) directly
- [x] A-006 R6: Obsolete SSH e2e/demo files are deleted, `settings-remote-panel.test.tsx`, `settings-remote.spec.ts`, `settings-remote.demo.ts`, `docs/site/install.md`, and Playwright JSDoc intent comments are updated, and all verification gates (`just lint`, `just test-backend`, `just test-frontend`, `just test-e2e "settings-remote"`, desktop tests, `just build`) pass

### Behavioral Correctness

- [x] A-007 R5: Clicking `Link new host` in Settings → Hosts opens `link-host-panel` directly without `link-host-tab-command`, `link-host-tab-ssh`, or `add-ssh-host-form`, showing `link-host-command` (`New machine` | `Already installed`) when `linkTargetCanonicalUrl !== ""` and `link-host-tailscale-gate` (without `"use Run over SSH, or "` text) when empty
- [x] A-008 R4: Opening Desktop Shell welcome on macOS/Linux shows `#local`, the `"or a URL"` divider, and `#connect-form` with no SSH input; dead-host recovery `#recover-other` shows `#connect-form` directly without `#ssh`

### Removal Verification

- [x] A-009 R1: Repository search across `app/` finds zero remaining references to `connect-ssh`, `connectShellSsh`, `onShellSshProgress`, `AddSshHostForm`, `hostsBootstrap`, `hosts bootstrap`, `canAddViaSsh`, `connectSshHost`, `SshProgressLine`, `ValidateRemoteTarget`, `ssh-bootstrap`, `remote:connect`, `remote:progress`, or `__remote`
- [x] A-010 R6: Obsolete files `app/backend/tests/demo/ssh-tailscale-handoff.demo`, `app/frontend/tests/e2e/settings-remote-ssh.spec.ts`, `app/frontend/tests/demo/ssh-tailscale-handoff.demo.ts`, `app/desktop/tests/e2e/ssh-tailscale-handoff.spec.ts`, `app/desktop/tests/e2e/_ssh-xk-stub.cjs`, and `app/desktop/tests/demo/ssh-tailscale-handoff.demo.ts` are deleted

### Scenario Coverage

- [x] A-011 R2: `just test-backend` exercises `cmd/xk` (`hosts_test.go`, `help_dump_test.go`), `api` (`hosts_test.go`), `internal/hosts`, and `internal/validate`
- [x] A-012 R5: `just test-frontend` exercises `client.test.ts`, `shell.test.ts`, and `settings-remote-panel.test.tsx`; `just test-e2e "settings-remote"` exercises `settings-remote.spec.ts`

### Edge Cases & Error Handling

- [x] A-013 R3: Loopback-only `POST /api/hosts/link` still enforces `isLoopbackRemoteAddr` and body-size limit after removing `handleHostsConnectSSH`
- [x] A-014 R1: Per-host `ssh_host` setting and `ValidateSSHHost` remain unaffected by removal of SSH bootstrap

### Code Quality

- [x] A-015 Pattern consistency: Modified files follow surrounding Go and TypeScript conventions with no dead imports, unused types, or orphaned helpers
- [x] A-016 No unnecessary duplication: Shared helpers (`isLoopbackRemoteAddr`, `rkInvocationErrorMessage`, `CopyValueButton`) are retained cleanly where still used
- [x] A-017 Test intent comments: Every modified Playwright `test()` in `app/frontend/tests/e2e/` and `app/desktop/tests/e2e/` carries an accurate JSDoc `Proves:` and `Steps:` block matching the updated test body
- [x] A-018 PR evidence readiness: Committed demo inputs exist for CLI (`app/backend/tests/demo/remove-ssh-host-bootstrap.demo`), web (`app/frontend/tests/demo/settings-remote.demo.ts`), and Desktop Shell (`app/desktop/tests/demo/remove-ssh-host-bootstrap.demo.ts`)

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/backend/api/hosts.go:25` (`hostSelfResponse.OS`) and `app/frontend/src/api/client.ts:2900` (`HostSelfInfo.os`) — `self.os` from `GET /api/hosts` was previously consumed only by `settings-remote-panel.tsx` (`selfOs`) to gate `canAddViaSsh` on Windows and now has no frontend consumers.
- `app/desktop/src/local-daemon.ts:303` (`rkInvocationErrorMessage`'s optional `callbackStderr?: string` parameter) — previously passed only by the deleted raw-callback `runRkStreaming`; the remaining caller (`runRk` in `app/desktop/src/main.ts:2248`) uses `promisify(execFile)` which attaches `err.stderr` directly.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Retain `isLoopbackRemoteAddr` and body-size cap in `app/backend/api/hosts.go` (rename `hostsConnectMaxBodySize` if helpful) | Still required by `handleHostsLink` on line 516/522 | S:95 R:95 A:95 D:95 |
| 2 | Certain | Retain `isExecTimeout`, `rkTimeoutMessage`, and `rkInvocationErrorMessage` in `app/desktop/src/local-daemon.ts` | Still invoked by `runRk` in `app/desktop/src/main.ts` | S:95 R:95 A:95 D:95 |
| 3 | Confident | Place a standalone `"or a URL"` divider (`id="local-url-divider"`) between `#local` and `#connect-form` in `welcome.html`, toggled with `#local` on macOS/Linux normal welcome and hidden on Windows and recover mode | Preserves the visual separation that previously lived at the bottom of `<section id="ssh">` without breaking Windows or recovery layouts | S:75 R:90 A:85 D:85 |

3 assumptions (2 certain, 1 confident, 0 tentative).
