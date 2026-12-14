# Plan: Shutdown-Cohort Recovery & Idle Agent Conversation Restore

**Change**: 261214-ugn3-shutdown-cohort-agent-restore
**Intake**: `intake.md`

## Requirements

### Layout Snapshots: Pre-Shutdown Active Cohort

#### R1: Active cohort tracking (`.active.json`)
`internal/snapshot` SHALL maintain an atomic dot-prefixed manifest `.active.json` (`{bootId, updatedAt, servers[]}`) under `Store.dir` listing ONLY covered, non-infra, non-ephemeral tmux servers that currently have ≥1 user-facing session. Servers with 0 user-facing sessions (such as `_rk-ctl`-only empty servers) MUST leave the active set after one stable tick, and removed servers MUST leave on `OnServerRemoved`. `Store.List` MUST ignore dot-prefixed files so cohort manifests never appear as server snapshots. `.active.json` MUST be written atomically via `fsatomic.WriteFile` only when its sorted server list changes.

- **GIVEN** a covered workspace `work` whose last user-facing session closes while `_rk-ctl` holds the socket alive
- **WHEN** `Snapshotter` observes 0 user-facing sessions for one stable tick
- **THEN** `work` is removed from `.active.json`
- **AND** `Store.List("")` does not return `.active` or `.last-shutdown` as server rows

#### R2: Startup reconciliation & sealed shutdown cohort (`.last-shutdown.json`)
`Store.ReconcileOnStartup(liveServers, currentBootID)` SHALL run once at `rk serve` startup after initial socket enumeration and before `Snapshotter.Start`. Any server listed in `.active.json` that is not in `liveServers`, is not infrastructure, and still has a non-tombstoned `{server}.json` SHALL be sealed into `.last-shutdown.json` (`{bootId, shutdownAt, servers[]}`). An existing non-empty `.last-shutdown.json` MUST NOT be overwritten with an empty set on a subsequent reboot before any workspace becomes active. Any lingering non-live `{server}.json` absent from the resulting `.last-shutdown.json` cohort MUST be auto-tombstoned (`auditedKill: true`) once `.active.json` tracking is initialized. When `.last-shutdown.json` exists, `RestorableOffers` MUST return ONLY its non-live, non-infra members (carrying `ShutdownAt`); when `.last-shutdown.json` is absent and `.active.json` exists, `RestorableOffers` MUST return `[]`; when neither exists (bare `Store` or pre-upgrade first boot), `RestorableOffers` MUST preserve legacy lingering-live-latest behavior. Dismissing or restoring a server MUST remove it from `.last-shutdown.json` (removing the file when empty).

- **GIVEN** `.active.json` recorded `["kit", "work"]` before reboot, `old-empty` had a frozen `{server}.json` from an emptied `_rk-ctl` server, and `liveServers` is `[]` on boot
- **WHEN** `ReconcileOnStartup` runs and `RestorableOffers([])` is called
- **THEN** `.last-shutdown.json` contains `["kit", "work"]`, `old-empty` is auto-tombstoned, and `RestorableOffers` returns only `kit` and `work` with `shutdownAt` set

- **GIVEN** a normal `KillMode=process` daemon restart where `liveServers` still contains `["kit", "work"]`
- **WHEN** `ReconcileOnStartup` runs
- **THEN** `.last-shutdown.json` is not created and `RestorableOffers` returns `[]`

### Layout Snapshots: Agent Session Capture & Idle Resume

#### R3: Capture `@rk_pane_agent_session` in layout snapshots and offers
`tmux.ListLayoutPanes` (`internal/tmux/layout.go`) SHALL read `#{@rk_pane_chat}` and `#{@rk_pane_agent_session}` in `layoutPaneFormat` and populate `LayoutPane.AgentSession` preferring `@rk_pane_agent_session` over `@rk_pane_chat` (tolerating shorter legacy lines). `snapshot.Pane` SHALL persist `AgentSession` (`json:"agentSession,omitempty"`). `Offer` SHALL expose `ShutdownAt` and `ResumableCount`, and `OfferWindow` SHALL expose `AgentSessions` (`[{cli, ref, resumable}]`) while keeping `Resumable` true whenever any pane has a resumable `AgentSession` (or, for pre-upgrade snapshots without `AgentSession`, a resumable `Command`).

- **GIVEN** a pane carrying `@rk_pane_agent_session=claude:abc12345`
- **WHEN** `CaptureServer` captures the server and `RestorableOffers` builds an offer
- **THEN** `Pane.AgentSession` equals `"claude:abc12345"`, `OfferWindow.AgentSessions` includes `{cli:"claude", ref:"claude:abc12345", resumable:true}`, and `Offer.ResumableCount` counts it

#### R4: Opt-in idle-at-composer agent resume in restore engine
`snapshot.RestoreWithOptions(ctx, server, snap, opts)` SHALL support `RestoreOptions{ResumeAgents bool}` while `snapshot.Restore(ctx, server, snap)` MUST keep `ResumeAgents: false` (layout-only fresh shells). When `ResumeAgents` is `true`, any pane whose `AgentSession` passes `gigfacts.ValidChatRef` AND whose CLI prefix satisfies the installed `canResume` predicate (from `gigfacts`) SHALL spawn with `shellq.WithShellFallback(shellq.Interactive("gig start session --resume " + ref + " --"))` — with NO prompt argument, so the agent loads history and sits idle at the composer, falling back to an interactive shell on exit/error. Resume MUST work in any existing directory (including `$HOME` / non-git dirs) and across session-first, additional-window, and split panes. Non-agent commands MUST NEVER be launched. If `gig` is absent from `PATH`, restore MUST degrade to fresh shells with a report note rather than failing. `RestoredWindow` SHALL record `ResumedAgents` and `NotResumed`.

- **GIVEN** a snapshot with a `claude:<valid-id>` pane and a `doppler` pane, with `gig` on `PATH` and `canResume("claude") == true`
- **WHEN** `RestoreWithOptions(ctx, server, snap, RestoreOptions{ResumeAgents: true})` runs
- **THEN** the Claude pane is spawned with `${SHELL:-/bin/sh} -i -c 'gig start session --resume claude:<valid-id> --\nexit'; exec "${SHELL:-/bin/sh}"` (no prompt), `RestoredWindow.ResumedAgents` lists `"claude:<valid-id>"`, and the `doppler` pane spawns as a fresh shell

- **GIVEN** a snapshot pane with a malformed `AgentSession` (`"claude:../bad;rm -rf /"`)
- **WHEN** `RestoreWithOptions` runs with `ResumeAgents: true`
- **THEN** `ValidChatRef` rejects it, no resume command is composed, and the pane spawns as a fresh shell

### HTTP API, CLI & MCP Surface

#### R5: HTTP recovery API supports `resumeAgents` and cohort fields
`GET /api/recovery` (`api/recovery.go`) SHALL serve cohort-filtered offers including `shutdownAt`, `resumableCount`, and per-window `agentSessions`. `POST /api/recovery/restore` SHALL accept optional `"resumeAgents": bool` (default `false`), invoke `RestoreWithOptions`, remove the restored server from `.last-shutdown.json` on success, and return the enriched `snapshot.Report`. `POST /api/recovery/dismiss` MUST tombstone the server and remove it from `.last-shutdown.json`. `cmd/rk/serve.go` MUST wire `ReconcileOnStartup` and `SetResumableCLI` from `gigfacts`.

- **GIVEN** a pending cohort offer for `kit`
- **WHEN** a client sends `POST /api/recovery/restore` with `{"server":"kit","resumeAgents":true}`
- **THEN** the handler calls `RestoreWithOptions` with `ResumeAgents: true`, removes `kit` from `.last-shutdown.json`, and returns `200` with `resumedAgents` in the report

#### R6: CLI `rk mux snapshot offers` and `restore --resume|--all|--json` + MCP / `--host`
`cmd/rk/snapshot.go` SHALL:
1. Add `rk mux snapshot offers [--json]` returning the exact pre-shutdown cohort (`RestorableOffers(liveServers)`), with `--json` emitting the standard envelope (`{"ok":true,"result":[...]}` with `[]` when empty).
2. Update `rk mux snapshot show` to print captured `AgentSession` alongside `[command]` when present.
3. Extend `rk mux snapshot restore [<server>] [--at <ts>] [--resume] [--all] [--json]`: default remains layout-only fresh shells; `--resume` enables idle-at-composer agent resume (wiring `SetResumableCLI` from the `gigfacts` seed cache); `--all` restores every server in the pre-shutdown cohort (mutually exclusive with `<server>` and `--at`, exit 2 on misuse; exit 0 with clean notice when cohort is empty); `--json` emits the standard envelope.
4. Expose `snapshot_offers` (`ResultJSON`, `readOnlyAnn`, `--json` literal) and extend `snapshot_restore` with optional boolean `resume` (`--resume`) and `all` (`--all`) args (making `server` optional when `all: true`) in `internal/mcp/policy.go` so both MCP clients and `rk --host <vm>` support remote cohort inspection and recovery.

- **GIVEN** a dead shutdown cohort containing `kit` and `work`
- **WHEN** `rk mux snapshot offers --json` and `rk mux snapshot restore --all --resume` run (locally or over `--host <vm>` / MCP)
- **THEN** `offers` lists `kit` and `work` with agent counts, and `restore --all --resume` restores both servers with their resumable agents launched idle at the composer

### Host Overview UI, Command Palette & Agent Skill

#### R7: Host Overview Recovery UI & Command Palette parity
`app/frontend/src/components/recovery-section.tsx` and `app/frontend/src/lib/palette/recovery.ts` SHALL:
1. Display the pre-shutdown cohort with shutdown age and agent count (`N groups · M tabs · K agents · active before shutdown`).
2. Render a **Resume agents** checkbox **checked by default** whenever ≥1 resumable agent exists across offers, and pass `resumeAgents` to `POST /api/recovery/restore`.
3. Render per-row selection checkboxes (all checked by default) with header actions **Restore all (N)** / **Restore selected (N)** and **Dismiss all** / **Dismiss selected**, plus existing per-row **Restore** and **×** buttons.
4. Show per-agent resume pills in `RecoveryTree` (`<cli> · resume` vs `<cli> · shell only`) and toast a concise summary naming restored workspaces and resumed agents.
5. Register matching Command Palette actions (Constitution V) including restoring individual/all workspaces with the active resume mode and toggling resume-agents or restoring shells-only.

- **GIVEN** two shutdown-cohort offers (`kit` with 2 Claude panes, `work` with 1 Codex pane) on Host Overview
- **WHEN** the user unchecks `work` while leaving **Resume agents** checked and clicks **Restore selected (1)**
- **THEN** only `kit` is posted to `POST /api/recovery/restore` with `{"server":"kit","resumeAgents":true}` and a summary toast confirms the restore

#### R8: `rk skill restore` updated for cohort + `--resume` fast path
`docs/site/skill/restore.md` (synced to `app/backend/cmd/rk/skill/restore.md` via `scripts/sync-skill.sh`, staying ≤150 lines) SHALL document the fast path for both single-host (`xk mux snapshot offers --json` → `xk mux snapshot restore --all --resume`) and multi-VM (`xk hosts list --json` + `xk --host <name> mux snapshot offers/restore --all --resume`) as well as MCP (`snapshot_offers` → `snapshot_restore(all: true, resume: true)`), explicitly enforce the idle-at-composer rule (never auto-prompt resumed agents), and retain a compact `gig chat ls` fallback only for pre-upgrade snapshots lacking `agentSession`. All skill drift/command/MCP/E2E tests MUST pass.

- **GIVEN** an agent reading `xk skill restore` after a multi-VM reboot
- **WHEN** it validates commands and MCP tool invocations against CI guards (`TestSkillTopicCommandsResolve`, `TestSkillRestoreTopicMCPToolsResolve`, `TestSkillRestoreProcedureE2E`)
- **THEN** every command, flag, and MCP tool resolves cleanly and the page stays within the 150-line budget

### Non-Goals

- Desktop Host Hub multi-host recovery badge or cross-host modal UI (user confirmed single-host UI + CLI/MCP/skill is the target scope).
- Auto-prompting or briefing resumed agents after reboot (explicitly forbidden — agents MUST sit idle at the composer).
- Auto-relaunching non-agent shell commands (`doppler`, dev servers, tunnels).

### Design Decisions

#### Dot-prefixed cohort manifests inside `snapshots/`
**Decision**: Store `.active.json` and `.last-shutdown.json` directly inside `Store.dir` (`<state home>/snapshots/`) via `fsatomic.WriteFile`, with `Store.List` skipping dot-prefixed entries.
**Why**: Keeps all recovery-backup artifacts under the single Constitution II state-home carve-out (`snapshots/`), migrates automatically with the store, and guarantees zero filename collision with `{server}.json` because `validate.ValidateServerName` forbids dots.
**Rejected**: Unprefixed names like `active.json` (collide with `Store.List` and valid server names); a separate state directory (fragments recovery state and complicates store tests).
*Introduced by*: 261214-ugn3-shutdown-cohort-agent-restore

#### Pane-creation interactive shell wrapper for idle resume
**Decision**: Launch resumable agent conversations at pane-creation time via `shellq.WithShellFallback(shellq.Interactive("gig start session --resume <ref> --"))` instead of creating bare shells and typing commands with `send-keys`.
**Why**: Reuses `internal/riff/shell.go`'s proven pattern — gives full `.zshrc`/`.bashrc` environment, eliminates shell-prompt readiness races across multi-pane restores, prevents `Snapshotter` from overwriting the snapshot with bare `[zsh]` shells immediately after restore, and falls back cleanly to an interactive shell if `gig` exits or errors.
**Rejected**: Post-restore `tmux send-keys` loop (racy with slow shell startup/direnv, slow under 45s MCP timeout, races `Snapshotter`); bare non-interactive pane command without fallback (kills the pane if the user exits the agent or `gig` errors).
*Introduced by*: 261214-ugn3-shutdown-cohort-agent-restore

## Tasks

### Phase 1: Setup & Tmux Layout Primitives

- [x] T001 Extend `LayoutPane`, `layoutPaneFormat`, and `parseLayoutPanes` in `app/backend/internal/tmux/layout.go` (and `layout_test.go`) to capture `@rk_pane_chat` / `@rk_pane_agent_session` into `AgentSession`, and add optional pane-command support to `CreateSessionForRestore`, `CreateWindowAtIndex`, and `SplitWindow` (or `...WithCommand` helpers) using `exec.CommandContext` argv slices <!-- R3 -->
- [x] T002 [P] Add host boot-ID reader `app/backend/internal/snapshot/bootid.go` (Linux `/proc/sys/kernel/random/boot_id`, macOS `sysctl -n kern.boottime`, injectable seam) and unit tests <!-- R1 -->

### Phase 2: Core Snapshot Cohort & Resume Engine

- [x] T003 Add `.active.json` / `.last-shutdown.json` cohort persistence, `Store.ReconcileOnStartup`, `Store.RemoveFromShutdownCohort`, dot-file guard in `Store.List`, and `Store.Dismiss` cohort cleanup in `app/backend/internal/snapshot/cohort.go`, `store.go`, and tests <!-- R1 -->
- [x] T004 Update `Snapshotter` in `app/backend/internal/snapshot/snapshotter.go` (and `snapshotter_test.go`) to track servers with ≥1 user-facing session (dropping 0-session `_rk-ctl`-only servers after one stable tick and on `OnServerRemoved`) and persist `.active.json` only on membership change <!-- R1 -->
- [x] T005 Extend `snapshot.Pane`, `Offer`, `OfferWindow`, `RestorableOffers` (cohort-filtered + `ShutdownAt`, `ResumableCount`, `AgentSessions`, pre-upgrade fallback, `SetResumableCLI`) in `app/backend/internal/snapshot/snapshot.go`, `restorable.go`, and tests <!-- R2 -->
- [x] T006 Implement `RestoreOptions{ResumeAgents bool}` and `RestoreWithOptions` in `app/backend/internal/snapshot/restore.go` (and `restore_test.go`, `integration_test.go`) using `gigfacts.ValidChatRef`, installed `canResume`, `exec.LookPath("gig")` graceful degrade, `shellq.WithShellFallback(shellq.Interactive(...))`, and `ResumedAgents`/`NotResumed` report fields <!-- R4 -->

### Phase 3: Backend API, Daemon Wiring, CLI & MCP

- [x] T007 Update `app/backend/api/recovery.go` (and `recovery_test.go`) to accept `resumeAgents` in `POST /api/recovery/restore`, call `RestoreWithOptions`, remove restored servers from `.last-shutdown.json`, and wire `ReconcileOnStartup` + `SetResumableCLI` in `app/backend/cmd/rk/serve.go` <!-- R5 -->
- [x] T008 Update `app/backend/cmd/rk/snapshot.go` (and `snapshot_test.go`) to add `offers [--json]`, show `AgentSession` in `show`, extend `restore` with `--resume`, `--all`, and `--json`, and wire `SetResumableCLI` from the `gigfacts` seed cache <!-- R6 -->
- [x] T009 Expose `snapshot_offers` and extend `snapshot_restore` (`resume`, `all`, optional `server`) in `app/backend/internal/mcp/policy.go` and update MCP / host-dispatch / help-dump tests (`policy_test.go`, `exec_test.go`, `cmd/rk/mcp*_test.go`, `cmd/rk/host_dispatch_test.go`, `cmd/rk/help_dump_test.go`) <!-- R6 -->

### Phase 4: Host Overview UI, Palette & Skill

- [x] T010 [P] Update `app/frontend/src/api/client.ts` (and `client.test.ts`) with `RecoveryOffer` cohort/agent fields (`shutdownAt`, `resumableCount`, `agentSessions`) and `restoreRecoveryServer(server, { resumeAgents })` <!-- R7 -->
- [x] T011 Update `app/frontend/src/components/recovery-section.tsx`, `app/frontend/src/components/host-overview-page.tsx`, and `app/frontend/src/lib/palette/recovery.ts` (plus `recovery-section.test.tsx`, `recovery.test.ts`, `host-overview-page.test.tsx`) with per-row selection checkboxes, default-on `Resume agents` toggle, agent counts & per-tab resume pills, restore summary toast, and palette parity <!-- R7 -->
- [x] T012 [P] Update `docs/site/skill/restore.md`, sync to `app/backend/cmd/rk/skill/restore.md` via `scripts/sync-skill.sh`, and update/verify `TestSkillTopicCommandsResolve`, `TestSkillRestoreTopicMCPToolsResolve`, and `TestSkillRestoreProcedureE2E` <!-- R8 -->

### Phase 5: Verification & Demos

- [x] T013 Add CLI demo command list `app/backend/tests/demo/shutdown-cohort-restore.demo` and web Playwright demo spec `app/frontend/tests/demo/shutdown-cohort-restore.demo.ts` + E2E test coverage for Host Overview recovery cohort & resume toggle, and run full verification gates (`just lint`, `just test-backend-race`, `just test-frontend`, `just test-demo`, `just test-e2e`, `just build`) <!-- R7 -->

## Execution Order

- T001 blocks T005 and T006.
- T002 and T003 block T004, T005, and T007.
- T005 and T006 block T007, T008, and T009.
- T008 blocks T009 and T012.
- T010 blocks T011.
- T007, T009, T011, and T012 block T013.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `Snapshotter` maintains `.active.json` with only covered non-infra non-ephemeral servers holding ≥1 user-facing session, drops 0-session `_rk-ctl`-only servers after one stable tick, and `Store.List` ignores dot-prefixed manifests
- [x] A-002 R2: `Store.ReconcileOnStartup` seals dead active servers into `.last-shutdown.json`, auto-tombstones non-cohort lingering `{server}.json` orphans, preserves non-empty `.last-shutdown.json` across back-to-back empty reboots, and `RestorableOffers` serves only `.last-shutdown.json` members (with pre-upgrade fallback when neither manifest exists)
- [x] A-003 R3: `tmux.ListLayoutPanes` captures `@rk_pane_agent_session` (dual-reading `@rk_pane_chat`) into `snapshot.Pane.AgentSession`, and `Offer` / `OfferWindow` expose `shutdownAt`, `resumableCount`, and `agentSessions`
- [x] A-004 R4: `snapshot.RestoreWithOptions` with `ResumeAgents: true` spawns qualifying panes via `shellq.WithShellFallback(shellq.Interactive("gig start session --resume <ref> --"))` (idle at composer, zero prompt), leaves non-agent panes as fresh shells, and populates `RestoredWindow.ResumedAgents` / `NotResumed`
- [x] A-005 R5: `GET /api/recovery` serves enriched cohort offers and `POST /api/recovery/restore` accepts `resumeAgents`, invokes `RestoreWithOptions`, and clears the server from `.last-shutdown.json` on success
- [x] A-006 R6: `rk mux snapshot offers [--json]` and `rk mux snapshot restore [<server>] [--resume] [--all] [--json]` work locally and over MCP / `--host <vm>` (`snapshot_offers`, `snapshot_restore` with `resume`/`all`)
- [x] A-007 R7: Host Overview Recovery section displays cohort-only offers with agent counts, per-row selection checkboxes, default-on `Resume agents` checkbox, per-tab agent pills, summary toast, and Command Palette parity
- [x] A-008 R8: `docs/site/skill/restore.md` (synced to `cmd/rk/skill/restore.md`, ≤150 lines) documents single-host, multi-VM `--host`, and MCP cohort restore with `--resume` and the idle-at-composer rule

### Behavioral Correctness

- [x] A-009 R2: Normal `KillMode=process` daemon restarts with live servers produce zero false recovery offers and never touch `.last-shutdown.json`
- [x] A-010 R4: Default `snapshot.Restore` and default `rk mux snapshot restore <server>` (without `--resume`) remain 100% layout-only fresh shells
- [x] A-011 R6: `rk mux snapshot restore --all` combined with `<server>` or `--at` exits with usage error code 2; `--all` on an empty cohort exits 0 cleanly

### Scenario Coverage

- [x] A-012 R1: Unit/integration tests cover emptied `_rk-ctl` server leaving `.active.json`, startup reconciliation sealing dead cohort + auto-tombstoning strays, and back-to-back empty reboot preserving `.last-shutdown.json`
- [x] A-013 R4: Unit and live-tmux tests verify idle-at-composer resume launch argv (no prompt, interactive wrap + shell fallback), `$HOME`/non-git cwd support, multi-pane split resume, and non-agent command exclusion
- [x] A-014 R7: Frontend Vitest tests (`recovery-section.test.tsx`, `recovery.test.ts`, `client.test.ts`) and Playwright E2E test verify default-on `Resume agents`, partial checkbox selection (`Restore selected`), shells-only opt-out, and palette actions

### Edge Cases & Error Handling

- [x] A-015 R4: Missing `gig` binary on `PATH` degrades gracefully to fresh shells with a report note without failing layout restore
- [x] A-016 R4: Malformed or non-resumable `AgentSession` refs are skipped safely (recorded in `NotResumed`, pane opens as fresh shell)
- [x] A-017 R5: Startup reconciliation in `cmd/rk/serve.go` runs after initial socket scan and before `Snapshotter` overwrites `.active.json`

### Code Quality

- [x] A-018 Pattern consistency: All new Go and TypeScript code follows existing conventions, closed-set typing, and `just lint` (`golangci-lint`) passes cleanly
- [x] A-019 No unnecessary duplication: Reuses `internal/shellq`, `internal/fsatomic`, `internal/gigfacts`, and existing `internal/tmux` / `internal/snapshot` seams
- [x] A-020 Test suite green: `just test-backend-race`, `just test-frontend`, `just test-demo`, `just test-e2e`, and `just build` pass with zero failures and all new Playwright `test()` blocks carry Test Intent Comments (Constitution)

### Security

- [x] A-021 R4: Every `AgentSession` MUST pass `gigfacts.ValidChatRef` before reaching `shellq.Interactive`, and all tmux subprocesses use `exec.CommandContext` with explicit argument slices and timeouts (Constitution I)
- [x] A-022 R5: Every mutating HTTP route remains `POST` only (Constitution IX), and server names pass `validate.ValidateServerName` before any filesystem or tmux access

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/backend/internal/tmux/layout.go:470` (`buildRestoreSessionArgs`) — unexported one-line wrapper superseded by `buildRestoreSessionArgsWithCommand`; only called in `layout_test.go`
- `app/backend/internal/tmux/layout.go:533` (`buildRestoreWindowArgs`) — unexported one-line wrapper superseded by `buildRestoreWindowArgsWithCommand`; only called in `layout_test.go`

## Deferred Findings

- should-fix — `app/backend/internal/snapshot/restore.go:460-472` — `reuse-existing-utility`: `isPlainShellCommand` duplicates the shell-name set already exported by `tmux.IsShellCommand` (`app/backend/internal/tmux/tmux.go:847`); normalize `base := strings.TrimPrefix(path.Base(fields[0]), "-")` and delegate the lookup to `tmux.IsShellCommand(base)`.
- should-fix — `app/frontend/src/components/recovery-section.tsx:146-150,224-228` — `restoreOne` and `dismiss` call `syncSelection(next)` (which calls `setSelected` and mutates `seenServersRef.current`) inside a `setOffers(prev => ...)` state updater; remove `server` from `selected` in a separate `setSelected` call after `setOffers` to keep state updaters pure under React StrictMode.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Dot-prefixed `.active.json` and `.last-shutdown.json` manifests inside `Store.dir`, skipped by `Store.List` | `validate.ValidateServerName` forbids dots; keeps all recovery backups inside the Constitution II carve-out | S:90 R:90 A:95 D:95 |
| 2 | Confident | `ReconcileOnStartup` runs after initial supervisor socket scan and before `Snapshotter.Start` so `.active.json` is sealed before first tick writes | Prevents startup race where the first tick overwrites pre-reboot `.active.json` | S:85 R:85 A:90 D:90 |
| 3 | Confident | `snapshot_restore` MCP tool retains `ResultText` while adding optional `resume` and `all` boolean args and making `server` optional when `all: true` | Preserves backward compatibility with existing MCP callers and `TestTableSnapshotRecoveryRows` while supporting remote `--host` and agent restore | S:80 R:85 A:85 D:80 |
| 4 | Confident | `cmd/rk/snapshot.go` wires `SetResumableCLI` from `gigfacts` cached facts on CLI startup when `--resume` or `offers` runs | Constitution III requires deriving resumability from `gig` facts without invoking `gig` on hot paths | S:80 R:90 A:90 D:85 |

4 assumptions (1 certain, 3 confident, 0 tentative).
