# Intake: Remove Run over SSH & xk hosts bootstrap (Plan Step H1)

**Change**: 261216-42we-remove-ssh-host-bootstrap
**Created**: 2026-12-16

## Origin

> Execute step H1 (Remove Run over SSH completely: UI, /api/hosts/connect-ssh, Desktop Shell IPC, xk hosts bootstrap, internal/hosts/bootstrap.go) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-16-fast-host-link-and-direct-install.md. Read the whole plan first (Decisions and Rules bind you), then implement only the H1 Brief.

Initiated directly from step **H1** of the multi-repo rollout plan `fab/plans/sahil/26-12-16-fast-host-link-and-direct-install.md` (Wave 1, zero dependencies). All architectural decisions for H1 are locked in the plan's **Decisions Already Taken** table and **H1 Brief**; H3 (`fast-hosts-link-bootstrap-qr`) serializes behind H1 so `cmd/xk/hosts.go` has zero merge conflicts.

## Why

1. **Unnecessary onboarding complexity.** With one-command remote linking (`curl -fsSL https://hexokit.com/link | sh -s -- <fqdn>` and `xk hosts link <fqdn>`), maintaining a separate SSH-driven bootstrap pipeline (`internal/hosts/bootstrap.go`, `xk hosts bootstrap`, `POST /api/hosts/connect-ssh`, Desktop Shell `hosts:connect-ssh`/`remote:connect` IPC, welcome-page `"or over SSH"` rung, and the Settings → Hosts `Run over SSH` tab) duplicates host onboarding across every layer of the stack.
2. **Large maintenance & test surface.** The SSH bootstrap path carries its own streaming NDJSON HTTP handler, Desktop Shell streaming `execFile` wrapper (`runRkStreaming`, `ssh-bootstrap.ts`), two separate Electron IPC groups (`hosts:connect-ssh`/`hosts:ssh-progress` and `__remote`/`remote:connect`/`remote:progress`), UI forms/progress parsers (`AddSshHostForm`, `SshProgressLine`), and dedicated e2e/demo rigs (`_ssh-xk-stub.cjs`, `ssh-tailscale-handoff.*`, `settings-remote-ssh.spec.ts`).
3. **Unblocks Wave 2 (H3).** Removing `xk hosts bootstrap` cleanly from `cmd/xk/hosts.go` and `internal/hosts/` simplifies `Settings → Hosts` to a single clean onboarding path (`Link new host` → `Run on remote machine` + `+ Add host`) and gives H3 (`xk hosts link --bootstrap`) a clean file baseline.

## What Changes

Remove the Run over SSH / `xk hosts bootstrap` feature completely across backend, Desktop Shell, frontend, tests/demos, and docs/memory, while preserving all non-bootstrap host management (`hosts.yaml` store, `xk hosts add|link|list|remove|check`, `POST /api/hosts/{add,remove,update-url,link,check}`, Desktop Shell `hosts:*` non-SSH methods, and the per-host `ssh_host` configuration setting).

### 1. Backend (`app/backend/`)

- **Delete `internal/hosts` SSH bootstrap engine:**
  - Delete `app/backend/internal/hosts/bootstrap.go` and `app/backend/internal/hosts/bootstrap_test.go`.
  - Keep `store.go`, `probe.go`, `validate.go`, and their tests intact.
- **Remove `xk hosts bootstrap` CLI subcommand (`app/backend/cmd/xk/hosts.go` & `hosts_test.go`):**
  - Remove `hostsBootstrapCmd`, `hostsBootstrapFn`, `runHostsBootstrap`, `hostsBootstrapJSONResult`, and `hostsCmd.AddCommand(hostsBootstrapCmd)` + flag registrations.
  - Remove `hosts bootstrap` references from `hostsCmd.Long` / `Example`.
  - Remove `hosts bootstrap` test cases from `app/backend/cmd/xk/hosts_test.go`.
  - Update `app/backend/cmd/xk/help_dump_test.go` (`wantSubcommands` for `hosts` changes from `{"add", "bootstrap", "link", "list", "remove", "check"}` to `{"add", "link", "list", "remove", "check"}`).
- **Remove `POST /api/hosts/connect-ssh` HTTP route (`app/backend/api/`):**
  - Remove `r.Post("/api/hosts/connect-ssh", s.handleHostsConnectSSH)` and `hostsConnectSSHFn` field from `app/backend/api/router.go`.
  - Remove `hostsConnectSSHTimeout`, `hostsConnectSSHRequest`, `hostsConnectSSHDone`, `hostsConnectSSHFrame`, `writeNDJSONFrame`, `handleHostsConnectSSH`, `hostsBootstrapEnvelope`, `runHostsConnectSSH`, and any now-unused imports/helpers from `app/backend/api/hosts.go`.
  - Remove `POST /api/hosts/connect-ssh` tests from `app/backend/api/hosts_test.go`.
- **Clean up unused validator (`app/backend/internal/validate/`):**
  - Remove `ValidateRemoteTarget` from `app/backend/internal/validate/validate.go` and `TestValidateRemoteTarget` from `app/backend/internal/validate/validate_test.go` (only used by `bootstrap.go`, `runHostsBootstrap`, and `handleHostsConnectSSH`).
  - Keep `ValidateRemoteName` (used by `hosts.yaml` store/API) and `ValidateSSHHost` (used by the `ssh_host` config setting).
- **Backend CLI demo (`app/backend/tests/demo/`):**
  - Delete `app/backend/tests/demo/ssh-tailscale-handoff.demo`.
  - Add a CLI demo (e.g., `app/backend/tests/demo/remove-ssh-host-bootstrap.demo`) running `xk hosts --help` and `xk hosts bootstrap --help` (verifying `bootstrap` is absent from `hosts --help` and rejected on invocation) for Before/After CLI transcript PR evidence per Constitution § PR Evidence.

### 2. Desktop Shell (`app/desktop/`)

- **Delete `ssh-bootstrap` pure module:**
  - Delete `app/desktop/src/ssh-bootstrap.ts` and `app/desktop/src/ssh-bootstrap.test.ts`.
- **Remove SSH bootstrap plumbing & IPC from `app/desktop/src/main.ts`:**
  - Remove imports from `./ssh-bootstrap`, `RK_REMOTE_CONNECT_TIMEOUT_MS`, `HostsConnectSshResult`, `runRkStreaming`, `remoteErrorMessage`, `bootstrapSshHost`, and `parseHostsConnectSshPayload`.
  - Remove `ipcMain.handle("hosts:connect-ssh", ...)` and `hosts:ssh-progress` emission.
  - Remove `ipcMain.handle("remote:connect", ...)` and `remote:progress` emission (its sole implementation was calling `bootstrapSshHost` / `rk hosts bootstrap`, which no longer exists).
  - Keep `rkInvocationErrorMessage` / `isExecTimeout` / `rkTimeoutMessage` in `app/desktop/src/local-daemon.ts` (still used by `runRk`); update `app/desktop/src/local-daemon.test.ts` sample argv strings from `hosts bootstrap` to a live command (e.g., `daemon start`).
- **Remove preload bindings (`app/desktop/src/preload.ts`):**
  - Remove `connectSsh` (`hosts:connect-ssh`) and `onSshProgress` (`hosts:ssh-progress`) from the `hosts` bridge group and file header comment.
  - Remove the `__remote` bridge group (`remote:connect`, `remote:progress`) and its header comment.
- **Remove `"or over SSH"` rung from Welcome & Dead-Host Recovery (`app/desktop/src/welcome/`):**
  - In `app/desktop/src/welcome/welcome.html`: remove `<section id="ssh">` and its SSH-only CSS rules; place a standalone `<div id="local-url-divider" class="divider" hidden>or a URL</div>` (or keep the divider toggled alongside `#local`) so macOS/Linux welcome still visually separates `This Mac`/`This Machine` from the URL form while Windows hides it and recovery mode leaves `#connect-form` clean under `#recover-other`.
  - In `app/desktop/src/welcome/welcome.ts`: remove `RemoteBridge`, `getRemoteBridge`, `wireSshSection`, `sshSection` / `sshTarget` / `sshConnect` / `sshProgress` / `sshError` element lookups, and `#ssh` DOM manipulation in `wireRecoverPage` and bootstrap init. Ensure `recover.other.append(els.form)` and toggling the "or a URL" divider work cleanly in both normal welcome and recover modes.
- **Desktop tests & demos (`app/desktop/tests/`):**
  - Delete `app/desktop/tests/e2e/ssh-tailscale-handoff.spec.ts`, `app/desktop/tests/e2e/_ssh-xk-stub.cjs`, and `app/desktop/tests/demo/ssh-tailscale-handoff.demo.ts`.
  - Update `app/desktop/tests/e2e/dead-host-recovery.spec.ts` and `app/desktop/tests/demo/dead-host-recovery.demo.ts` to remove assertions expecting `#ssh` / `#ssh-target` inside `#recover-other` (verify `#connect-form` / `#url` visibility instead, updating JSDoc intent comments per Constitution § Test Intent Comments).
  - Add/update a shell demo spec (e.g., `app/desktop/tests/demo/remove-ssh-host-bootstrap.demo.ts` or update an existing hosts demo) showing Settings → Hosts → `Link new host` opening the command panel directly with no SSH tab (required by Constitution § PR Evidence because `app/desktop/src/` is touched).

### 3. Frontend (`app/frontend/`)

- **Simplify `LinkHostPanel` (`app/frontend/src/components/settings-remote-other-hosts.tsx`):**
  - Remove `AddSshHostForm`, `SshProgressLine`, `PROGRESS_URL_PATTERN`, `LOCK_COMMAND_PATTERN`, and unused imports (`connectSshHost`, `connectShellSsh`, `onShellSshProgress`, and `safeHttpUrl` if no longer referenced in that file).
  - Remove `canAddViaSsh` prop from `OtherHostsCard` and `LinkHostPanel`, plus `surface`, `onSavedBrowser`, and `onSavedShell` props from `LinkHostPanel` (which were only forwarded to `AddSshHostForm`).
  - Remove the `Run on remote machine` / `Run over SSH` tab strip (`role="tablist"`, `link-host-tab-command`, `link-host-tab-ssh`) and `activeTab` state from `LinkHostPanel`.
  - `LinkHostPanel` renders the `Run on remote machine` flow directly:
    - When `linkTargetCanonicalUrl !== ""`: renders the `New machine` | `Already installed` toggle, command `<code>` (`data-testid="link-host-command"`), `CopyValueButton`, `Done` button, and live-arrival note.
    - When `linkTargetCanonicalUrl === ""`: renders the Built-in Tailscale gate (`data-testid="link-host-tailscale-gate"`), dropping `"use Run over SSH, or "` from the remote-shell copy so it reads: `"Auto-link requires Built-in Tailscale on this computer. Switch to your local host to enable it, or add a host URL with + Add host."`
- **Remove `canAddViaSsh` plumbing (`app/frontend/src/components/settings-remote-panel.tsx`):**
  - Remove `canConnectShellSsh` import, `canAddViaSsh` computation, and `canAddViaSsh={canAddViaSsh}` prop pass.
- **Remove client & shell wrappers (`app/frontend/src/api/client.ts` & `app/frontend/src/lib/shell.ts`):**
  - Remove `connectSshHost` and its request/response/frame types from `app/frontend/src/api/client.ts` and its unit test block from `app/frontend/src/api/client.test.ts`.
  - Remove `canConnectShellSsh`, `connectShellSsh`, `onShellSshProgress`, and their types/guards from `app/frontend/src/lib/shell.ts` and their test cases from `app/frontend/src/lib/shell.test.ts`.
- **Frontend tests & demos (`app/frontend/tests/` & `src/components/`):**
  - Delete `app/frontend/tests/e2e/settings-remote-ssh.spec.ts` and `app/frontend/tests/demo/ssh-tailscale-handoff.demo.ts`.
  - Update `app/frontend/src/components/settings-remote-panel.test.tsx`: remove `connectSshHost` / `canConnectShellSsh` / `connectShellSsh` / `onShellSshProgress` mocks and SSH-tab tests; verify `Link new host` opens `link-host-panel` directly without a tab strip (`link-host-tab-ssh` / `add-ssh-host-form` absent) in both ready and Tailscale-gated states across browser and Desktop Shell.
  - Update `app/frontend/tests/e2e/settings-remote.spec.ts`: update the `Link new host` test (and its JSDoc intent comment) so clicking `Link new host` opens the command panel / Tailscale gate directly with zero SSH tab.
  - Update `app/frontend/tests/demo/settings-remote.demo.ts`: remove the `link-host-tab-ssh` click (keeping the `Link new host` open + `New machine` / `Already installed` demonstration for desktop + mobile Before/After evidence).

### 4. Documentation (`docs/site/`)

- Update `docs/site/install.md` (line 114) to describe the welcome page's two connection methods (**This Mac** / **This Machine** and **a URL**) without the removed **over SSH** (`xk hosts bootstrap`) rung.

## Affected Memory

- `hexokit/hosts`: (modify) remove `xk hosts bootstrap` CLI subcommand, `internal/hosts/bootstrap.go` requirement, and the SSH bootstrap design decision; update host-onboarding overview to reflect `hosts add` and `hosts link` only.
- `hexokit/api-and-sockets`: (modify) remove `POST /api/hosts/connect-ssh` route entry, `connectSshHost` client entry, `connect-ssh` mention in `notifyHostsChanged()`, and the `POST /api/hosts/connect-ssh` design decision.
- `hexokit/desktop-shell`: (modify) remove `src/ssh-bootstrap.ts` / `ssh-bootstrap.test.ts` / `ssh-tailscale-handoff.spec.ts`, the `SSH Remote Bootstrap` section, `hosts:connect-ssh`/`hosts:ssh-progress`/`remote:connect`/`remote:progress` IPC channels and `__remote` bridge group, welcome page `"or over SSH"` rung, and `canConnectShellSsh`/`connectShellSsh`/`onShellSshProgress` SPA wrappers.
- `hexokit/ui/dialogs-and-state`: (modify) update Settings → Hosts `LinkHostPanel` description to remove the `Run over SSH` tab, `canAddViaSsh` gating, and `AddSshHostForm`, reflecting direct rendering of `Run on remote machine`.
- `hexokit/architecture/cli`: (modify) remove `bootstrap <ssh-target>` and `hostsBootstrapFn` from the `hosts` CLI row.
- `hexokit/architecture/backend-packages`: (modify) remove `bootstrap.go` mention from `internal/hosts` row and `ValidateRemoteTarget` / `hosts bootstrap` mention from `internal/validate` row.
- `hexokit/architecture/overview`: (modify) remove the `SSH bootstrap (internal/hosts/bootstrap.go)` bullet from the security / subprocess inventory.
- `hexokit/toolkit-standards`: (modify) update or remove the `xk hosts bootstrap sahil@buildbox --quiet` example in the `--quiet` specification if it references the deleted subcommand.

## Impact

- **Backend**: `app/backend/internal/hosts/`, `app/backend/cmd/xk/hosts.go`, `app/backend/cmd/xk/hosts_test.go`, `app/backend/cmd/xk/help_dump_test.go`, `app/backend/api/router.go`, `app/backend/api/hosts.go`, `app/backend/api/hosts_test.go`, `app/backend/internal/validate/validate.go`, `app/backend/internal/validate/validate_test.go`, `app/backend/tests/demo/`.
- **Desktop Shell**: `app/desktop/src/main.ts`, `app/desktop/src/preload.ts`, `app/desktop/src/ssh-bootstrap.ts` (delete), `app/desktop/src/ssh-bootstrap.test.ts` (delete), `app/desktop/src/local-daemon.test.ts`, `app/desktop/src/welcome/welcome.html`, `app/desktop/src/welcome/welcome.ts`, `app/desktop/tests/e2e/`, `app/desktop/tests/demo/`.
- **Frontend**: `app/frontend/src/components/settings-remote-other-hosts.tsx`, `app/frontend/src/components/settings-remote-panel.tsx`, `app/frontend/src/components/settings-remote-panel.test.tsx`, `app/frontend/src/api/client.ts`, `app/frontend/src/api/client.test.ts`, `app/frontend/src/lib/shell.ts`, `app/frontend/src/lib/shell.test.ts`, `app/frontend/tests/e2e/`, `app/frontend/tests/demo/`.
- **Docs**: `docs/site/install.md`, `docs/memory/hexokit/*`.
- **Verification**: `just lint`, `just test-backend`, `just test-frontend`, `just test-e2e "settings-remote"`, desktop compile + unit tests + e2e (`dead-host-recovery`, `hosts-yaml-sync`), `just build`, and `just demo` Before/After evidence covering CLI (`hosts --help` / `hosts bootstrap`), web UI (desktop + mobile Settings → Hosts → `Link new host`), and Desktop Shell (`app/desktop/src/` touched).

## Open Questions

None — all scope, removal boundaries, and follow-on sequencing are settled by `fab/plans/sahil/26-12-16-fast-host-link-and-direct-install.md`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Remove Run over SSH completely across backend, Desktop Shell, and frontend (including `internal/hosts/bootstrap.go`, `xk hosts bootstrap`, `POST /api/hosts/connect-ssh`, `hosts:connect-ssh`/`hosts:ssh-progress` IPC, `AddSshHostForm`, and the `LinkHostPanel` tab strip) | Explicitly locked in plan Decisions table ("Remove completely") and H1 Brief | S:95 R:85 A:95 D:95 |
| 2 | Certain | Also remove Desktop Shell's welcome-page `"or over SSH"` rung (`#ssh`), `wireSshSection`, `__remote` preload bridge, `remote:connect`/`remote:progress` IPC, and `ssh-bootstrap.ts`, keeping the `"or a URL"` divider between `#local` and `#connect-form` | `remote:connect` exclusively invoked `rk hosts bootstrap`, which is being deleted; keeping a dead UI rung or dead IPC handler would break welcome and dead-host recovery | S:85 R:85 A:95 D:90 |
| 3 | Certain | Preserve the `ssh_host` per-host setting (`Settings → Hosts → This host → SSH host`), `ValidateSSHHost`, and `ValidateRemoteName` | Only the SSH bootstrap onboarding flow is retired; `ssh_host` is an unrelated user setting for host identity/links and `ValidateRemoteName` validates `hosts.yaml` names | S:90 R:90 A:95 D:95 |
| 4 | Certain | Remove unused `ValidateRemoteTarget` and `TestValidateRemoteTarget` from `internal/validate` | Codebase search confirms zero callers outside the deleted `bootstrap.go`, `runHostsBootstrap`, and `handleHostsConnectSSH` | S:80 R:90 A:90 D:85 |
| 5 | Certain | Delete obsolete `ssh-tailscale-handoff` test/demo specs and `_ssh-xk-stub.cjs`, update `dead-host-recovery` and `settings-remote` specs/demos, and produce CLI + web (desktop & mobile) + Desktop Shell `just demo` Before/After evidence | Constitution § PR Evidence requires CLI transcripts for CLI surface removal, desktop+mobile web demos for UI changes, and shell demos when touching `app/desktop/src/` | S:85 R:90 A:85 D:85 |
| 6 | Confident | Update `docs/site/install.md` welcome-page description to remove the `"over SSH"` (`xk hosts bootstrap`) rung | Keeps published install docs accurate after the welcome page drops the SSH section; easily revised if site docs are managed separately | S:65 R:90 A:75 D:75 |

6 assumptions (5 certain, 1 confident, 0 tentative, 0 unresolved).
