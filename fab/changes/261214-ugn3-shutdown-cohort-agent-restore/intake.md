# Intake: Shutdown-Cohort Recovery & Idle Agent Conversation Restore

**Change**: 261214-ugn3-shutdown-cohort-agent-restore
**Created**: 2026-12-14

## Origin

Initiated from a `/fab-discuss` session exploring post-reboot recovery ergonomics across HexoKit VMs, followed by `/fab-proceed`.

> User prompts (key turns):
> 1. "When a machine running hexokit restarts, and all the agent sessions get lost, we do have the infra in hexokit to restore the workspaces, groups and tabs. We also have the infra ( I think ) to restore teh agent converstations. But today I do it by asking an agent to go to all my hexokit VMs and restore the converstations on the tabs there. The way I restore the workspaces is by going to the host page, remove the test related stray workspaces it suggests, leaving behind the ones that I know are correct and the clicking "Restore all". But this restores only the terminals at the correct cwds. What we need now is a better restore experience. Any suggestions?"
> 2. "agreed with your recommendations. In Layer 3, I ideally don't want to look at workspace / tmux servers which were already closed. I ideally just want to see what all was active just before the shutdown happened. That I feel is the biggest gap right now. I see too much over there. If this happens, the test-related stray workspaces problem also goes away. After a reboot, I do want resumed agents to sit idle at the composer. Why? Because I don't we'll be able to distinguish between agents who finished their work and were idle, vs agents that were working. 90% of agents are generally idle in my workflow. Resuming all oof them will be dangerous. Drive this from both UI and command. Primary workflow is via Host page UI. But I should be able to tell an operator or a conductor (any agent that has loaded shll skills hk) and it should be able to handle it"
> 3. Confirming design choices: "1 yes 2 yes 3 yes - no need to bundle multi-host recovery." (1 = Host page UI checks "Resume agents" by default; 2 = CLI `rk mux snapshot restore <server>` stays layout-only by default with `--resume` opt-in; 3 = single-host + CLI/MCP/skill package, no Desktop Host Hub multi-host recovery UI bundled.)
> 4. "proceed"

### Decisions Locked in Discussion

1. **Pre-shutdown active cohort only**: The Host Overview Recovery zone and `rk mux snapshot offers` MUST show ONLY the workspaces that genuinely had ≥1 user-facing session right before the machine shutdown / mass server death — never already-closed workspaces (including `_rk-ctl`-only empty servers), test strays, or un-dismissed leftovers from prior reboots.
2. **Always idle at the composer — never auto-prompt**: Resumed agents load their conversation history via `gig start session --resume <cli>:<id> --` with NO trailing prompt argument and sit idle waiting for input. Auto-prompting is explicitly forbidden because ~90% of agents are idle at any moment and continuing finished agents would be dangerous.
3. **Host page UI default = Resume agents ON**: The Host page Recovery section shows a **Resume agents** checkbox checked by default, plus per-row checkboxes so users can restore all or a subset with one click (and uncheck "Resume agents" to fall back to shells-only).
4. **CLI default = layout-only, `--resume` opt-in**: `rk mux snapshot restore <server>` preserves its existing layout-only default for backward compatibility with scripts and tests; `--resume` opts into idle-at-composer agent resumption, and `--all` restores the entire pre-shutdown cohort.
5. **Single-host + CLI/MCP/skill scope**: No Desktop Host Hub multi-host badge/modal in this change. Exposing the new CLI flags/subcommand in the MCP policy table (`internal/mcp/policy.go`) automatically makes `rk --host <vm>` and MCP work across VMs so an Operator, Conductor, or any agent with `shll skill hexokit` / `rk skill restore` can handle multi-VM recovery cleanly.

## Why

1. **Already-closed workspaces and test strays flood the Host page Recovery zone.**
   Two interacting gaps in `internal/snapshot` and `internal/tmuxctl` cause closed workspaces to resurface after every reboot:
   - **`_rk-ctl` + zero-session guard trap**: Closing every group/tab in a workspace leaves its tmux socket alive because `_rk-ctl` holds the `exit-empty` floor (`internal/tmuxctl/client.go`). `Store.Write` skips 0-session captures to preserve the last good snapshot, and because the socket stays alive, `OnSocketRemoved` never tombstones `{server}.json`. When the machine eventually reboots, `_rk-ctl` dies and `RestorableOffers` resurrects a workspace that was emptied days or weeks earlier.
   - **Accumulated multi-reboot orphans**: `RestorableOffers` currently lists *every* `{server}.json` with `DiedAt == nil` whose socket isn't live. Anything not manually dismissed after a previous reboot, or killed while `rk serve` was down, lingers forever and forces the user to manually click `×` on stray rows before clicking `Restore all`.
2. **Snapshots drop `@rk_pane_agent_session`, making agent recovery forensic and race-prone.**
   `tmux.ListLayoutPanes` (`internal/tmux/layout.go`) captures `cwd` and `pane_current_command`, but omits `@rk_pane_agent_session` (`<cli>:<id>`). Consequently, `snapshot.Restore` only opens bare shells, the daemon's `Snapshotter` promptly overwrites `{server}.json` with `[zsh]` shells within seconds, and `rk skill restore` forces an agent to do fragile timestamp-matching via `gig chat ls --cwd ...` on every VM.
3. **Why this approach**:
   - Tracking an atomic `.active.json` manifest (non-infra, non-ephemeral servers with ≥1 user-facing session) and sealing dead members into `.last-shutdown.json` on daemon startup solves the closed-workspace and multi-reboot orphan problem at the root while respecting Constitution II (plain-file recovery backup carve-out, never answers live-state queries).
   - Capturing `@rk_pane_agent_session` in `layoutPaneFormat` adds zero subprocesses and gives `snapshot.Restore` exact, validated `<cli>:<id>` identities to launch through HexoKit's proven `shellq.Interactive` + `shellq.WithShellFallback` wrapper (`gig start session --resume <cli>:<id> --`), eliminating both the forensic `gig chat ls` dance and the `[zsh]` snapshot-overwrite race.
   - Wiring the same engine through `/api/recovery`, `rk mux snapshot offers|restore`, `internal/mcp/policy.go` (hence root `--host <vm>`), and `docs/site/skill/restore.md` keeps UI, CLI, and agent/Conductor workflows 100% consistent.

## What Changes

### 1. Pre-Shutdown Active Cohort Tracking (`app/backend/internal/snapshot/`)

Add two dot-prefixed atomic JSON manifests inside `Store.dir` (`<state home>/snapshots/`):
- **`.active.json`** — live-updated active cohort:
  ```json
  {
    "bootId": "<host boot identifier>",
    "updatedAt": "2026-12-14T12:00:00Z",
    "servers": ["hexokit", "work"]
  }
  ```
- **`.last-shutdown.json`** — sealed recovery cohort from the most recent shutdown / mass death:
  ```json
  {
    "bootId": "<previous boot identifier>",
    "shutdownAt": "2026-12-14T12:00:00Z",
    "servers": ["hexokit", "work"]
  }
  ```

Dot-prefixed filenames cannot collide with any valid tmux server name (`validate.ValidateServerName` allows `[A-Za-z0-9_-]` only, no dots). Update `Store.List` (`store.go`) to skip dot-prefixed files (`strings.HasPrefix(e.Name(), ".")`).

**Host boot ID helper** (`bootid.go` with injectable `readBootID` seam for tests):
- Linux: read trimmed `/proc/sys/kernel/random/boot_id`.
- macOS / fallback: `sysctl -n kern.boottime` (parsed/trimmed) or empty string on error (never fails startup; empty `bootId` still reconciles via dead-server detection).

**`Snapshotter` active-set maintenance (`snapshotter.go`)**:
- Track per-server whether the latest observed capture had ≥1 user-facing session (`len(snap.Sessions) > 0`), excluding infra servers (`infraServerName`) and ephemeral servers (`@rk_srv_ephemeral`).
- When a server captures with `len(snap.Sessions) > 0`, add it to the active set; when a server captures with `len(snap.Sessions) == 0` (i.e. `_rk-ctl`-only empty server) and remains empty for one full stable tick (avoiding transient tab-recreation gaps), remove it from the active set; when `OnServerRemoved` fires, remove it from the active set.
- Persist `.active.json` atomically (`fsatomic.WriteFile`) **only when the sorted server slice changes** (zero steady-state disk churn).

**Startup reconciliation (`Store.ReconcileOnStartup(liveServers []string, currentBootID string)`)** — called once during `rk serve` startup right after the supervisor's initial socket enumeration (before `Snapshotter.Start` overwrites `.active.json`):
1. Load existing `.active.json` (if present and non-empty).
2. Identify every server in `.active.json` that is NOT in `liveServers` and NOT `infraServerName(s)` and still has a non-tombstoned `{server}.json` snapshot.
3. If ≥1 such dead active server exists, write `.last-shutdown.json` with `{ bootId: prev.BootID, shutdownAt: prev.UpdatedAt, servers: deadActive }` (preserving an existing non-empty `.last-shutdown.json` if the machine rebooted again before anything became active — i.e., never clobber `.last-shutdown.json` with an empty set; if both exist with dead servers from back-to-back partial runs, replace with the newly departed cohort only when `prev.Servers` was non-empty and had dead entries).
4. Auto-tombstone any lingering non-live `{server}.json` (with `DiedAt == nil`) that is NOT in the resulting `.last-shutdown.json` cohort and NOT in `liveServers` (stamping `diedAt: now`, `auditedKill: true` or `false` — `auditedKill: true` for reconciled stale orphans so they never re-qualify as offers, while preserving them in tombstone/history for `rk mux snapshot list --all` / `--at`).
5. Also handle upgrade migration cleanly: if `.active.json` does NOT exist on first start after upgrade, leave existing `.last-shutdown.json` absent; if a pre-upgrade reboot just happened before `.active.json` was ever written, `RestorableOffers` does NOT silently drop offers only if `.last-shutdown.json` is absent AND `.active.json` was never created? **Decision**: Keep it simple and predictable — once `ReconcileOnStartup` initializes `.active.json`, `.last-shutdown.json` is the sole authority for `RestorableOffers` when `.last-shutdown.json` or `.active.json` exists; on a brand-new store that has neither cohort file (e.g., unit tests calling `Store.Write` directly or first boot immediately after a pre-upgrade reboot), fall back to legacy lingering-live-latest offers until the first `.active.json` is written. Wait — once `rk serve` boots after upgrade, any lingering pre-upgrade `{server}.json` files for dead servers would only be reconciled if `.active.json` existed; on the very first run with no `.active.json`, we can write `.active.json` from `liveServers` (those with ≥1 session) without auto-tombstoning pre-upgrade files, OR auto-tombstone them once `.active.json` exists on the next shutdown. That guarantees zero surprise data loss during an upgrade-over-reboot while making every subsequent shutdown 100% cohort-exact!

**Cohort cleanup on Restore / Dismiss**:
- `Store.Dismiss(server)` tombstones `{server}.json` (`auditedKill: true`) AND removes `server` from `.last-shutdown.json` (deleting `.last-shutdown.json` when empty).
- When `RestorableOffers(liveServers)` runs:
  - If `.last-shutdown.json` exists, offer ONLY servers listed in `.last-shutdown.json` that are NOT in `liveServers`, NOT infra, and have a loadable `{server}.json` latest snapshot (filtering out already-restored/live servers automatically; also drop live servers from `.last-shutdown.json` or ignore them).
  - If `.last-shutdown.json` does NOT exist AND `.active.json` exists, return `[]` (no shutdown cohort pending — zero stray offers!).
  - If NEITHER `.last-shutdown.json` NOR `.active.json` exists (bare `Store` without daemon startup, or pre-upgrade first run), preserve existing lingering-live-latest behavior.
- Expose `ShutdownAt *time.Time` on `Offer` (from `.last-shutdown.json`'s `shutdownAt`, falling back to `TakenAt`) so the UI can show accurate `"Active before shutdown · X ago"` instead of stale last-layout-change age.

### 2. Capture `@rk_pane_agent_session` in Layout Snapshots (`app/backend/internal/tmux/layout.go`, `app/backend/internal/snapshot/`)

- Extend `tmux.LayoutPane` with `AgentSession string` (the reconciled `<cli>:<id>` reference, `""` when unset).
- Append `#{" + LegacyAgentSessionOption + "}` (`@rk_pane_chat`) and `#{" + AgentSessionOption + "}` (`@rk_pane_agent_session`) to `layoutPaneFormat` in `app/backend/internal/tmux/layout.go`.
- In `parseLayoutPanes`: parse tolerances for shorter lines (backward compatibility with existing tests/fixtures); prefer `@rk_pane_agent_session`, fall back to `@rk_pane_chat` (exact dual-read rule used by `parsePanes` in `tmux.go`).
- Extend `snapshot.Pane` with `AgentSession string \`json:"agentSession,omitempty"\``.
- Map `AgentSession` in `layoutWindowToSnapshot` (`snapshot.go`).
- Update `Offer` / `OfferWindow` (`restorable.go`):
  - Add `ResumableCount int \`json:"resumableCount"\`` on `Offer` (total panes with a resumable agent session across the server) and `ShutdownAt *time.Time \`json:"shutdownAt,omitempty"\``.
  - Add `AgentSessions []OfferAgentSession \`json:"agentSessions,omitempty"\`` on `OfferWindow`, where each entry carries `{ "cli": "claude", "ref": "claude:<id>", "resumable": true }`.
  - Set `OfferWindow.Resumable` to `true` when any pane has a resumable `AgentSession` (via `gigfacts.ValidChatRef` + installed `canResume` predicate) OR (backward compatibility for pre-upgrade snapshots without `AgentSession`) when any pane's `Command` satisfies `offersResumable`.

### 3. Opt-In Idle-at-Composer Agent Resume in Restore Engine (`app/backend/internal/snapshot/restore.go`, `app/backend/internal/tmux/layout.go`)

- Add `RestoreOptions` struct and `RestoreWithOptions(ctx, server, snap, opts RestoreOptions) (*Report, error)`, keeping `Restore(ctx, server, snap)` as a thin wrapper calling `RestoreWithOptions(..., RestoreOptions{})` (layout-only default preserved).
  ```go
  type RestoreOptions struct {
      // ResumeAgents launches each pane with a captured, valid, resumable
      // AgentSession via `gig start session --resume <ref> --` wrapped in an
      // interactive shell with fallback (`; exec "$SHELL"`), sitting idle at
      // the composer with NO prompt sent. Non-agent commands are never run.
      ResumeAgents bool
  }
  ```
- **Safe pane command composition** (reusing `internal/shellq`, matching `internal/riff/shell.go`):
  - A pane qualifies for resume ONLY when:
    1. `opts.ResumeAgents` is `true`,
    2. `pane.AgentSession != ""`,
    3. `gigfacts.ValidChatRef(pane.AgentSession)` is `true` (strict safe-character floor — Constitution I, no shell metacharacters can ever enter the command string), and
    4. The CLI prefix before `:` satisfies `canResume(cli)` (installed by the daemon/CLI from `gigfacts` cached facts via `SetResumableCLI` / reusing the gigfacts predicate — Constitution III).
  - For qualifying panes, compose the shell string using `shellq.WithShellFallback(shellq.Interactive("gig start session --resume " + pane.AgentSession + " --"))`, producing:
    ```sh
    ${SHELL:-/bin/sh} -i -c 'gig start session --resume <cli>:<id> --
    exit'; exec "${SHELL:-/bin/sh}"
    ```
  - **No prompt argument is ever appended**: the agent loads its transcript and waits idle at the composer.
  - **Works in any directory** (including `$HOME` / non-git checkouts) and for **any pane position** (session first pane, additional windows, and split panes).
  - Extend `tmux.CreateSessionForRestore`, `tmux.CreateWindowAtIndex`, and `tmux.SplitWindow` (or add `...WithCommand` variants in `internal/tmux/layout.go`) to accept an optional `command string` positional argument passed to tmux only when non-empty (empty = fresh login shell as today). Every subprocess continues using `exec.CommandContext` with explicit argument slices (Constitution I).
  - Extend `snapshot.RestoredWindow` with `ResumedAgents []string \`json:"resumedAgents,omitempty"\`` (each resumed `<cli>:<id>`) and `NotResumed []string \`json:"notResumed,omitempty"\`` (former commands or non-resumable agent sessions left as fresh shells with reason) so callers (UI, CLI, MCP, agents) get an exact structured receipt.
  - Note on pre-existing `gig` binary check: if `opts.ResumeAgents` is true and `gig` is not on `PATH`, degrade gracefully to fresh shells with a clear report note (`gig not found on PATH — restored as fresh shells`) rather than failing the layout restore.

### 4. HTTP API (`app/backend/api/recovery.go`)

- `GET /api/recovery`:
  - Returns `{ "offers": [ ... ] }` using the updated `Store.RestorableOffers(live)` (cohort-filtered, carrying `shutdownAt`, `resumableCount`, and per-window `agentSessions`).
- `POST /api/recovery/restore`:
  - Extend `recoveryServerBody` with additive `ResumeAgents bool \`json:"resumeAgents,omitempty"\`` (default `false` for backward compatibility; UI passes `true` when the checkbox is checked).
  - Wire `snapshot.RestoreWithOptions(ctx, body.Server, snap, snapshot.RestoreOptions{ResumeAgents: body.ResumeAgents})`.
  - Remove `body.Server` from `.last-shutdown.json` on successful restore (best-effort) so it immediately clears from the cohort.
- `POST /api/recovery/dismiss`:
  - Unchanged route/body; `Store.Dismiss` tombstones AND removes the server from `.last-shutdown.json`.
- Wire `snapStore.ReconcileOnStartup(...)` in `app/backend/cmd/rk/serve.go` right after `supervisor.Start(ctx)` completes its initial socket scan (before or coordinated with `snapshotter.Start(ctx)` so `.active.json` is read and sealed BEFORE the first tick writes the new boot's `.active.json`).
- Wire `snapshot.SetResumableCLI` (from `gigfacts`) in both `serve.go` (daemon) and `cmd/rk/snapshot.go` (CLI, reading from the gigfacts seed cache without invoking `gig` on hot paths — Constitution III).

### 5. CLI (`app/backend/cmd/rk/snapshot.go`)

Extend `rk mux snapshot` (and its hidden root alias `rk snapshot`):

- **New subcommand `rk mux snapshot offers [--json]`**:
  - Lists the exact pre-shutdown recovery cohort (`Store.RestorableOffers(liveServers)`), showing server, shutdown age, groups, tabs, and resumable agent count.
  - `--json` emits the standard envelope `{"ok": true, "result": [...]}` with `server`, `taken_at`, `shutdown_at`, `sessions`, `windows`, `resumable_agents`, and `layout` (or sessions/windows summary). Empty cohort emits `"result": []`.
- **Extend `rk mux snapshot show <server> [--at <ts>]`**:
  - Render captured `AgentSession` alongside `[command]` on each pane line (e.g. `[claude · claude:abc123]`) when present.
- **Extend `rk mux snapshot restore [<server>] [--at <ts>] [--resume] [--all] [--json]`**:
  - Default (no `--resume`): layout-only fresh shells (100% backward compatible).
  - `--resume`: enables `RestoreOptions{ResumeAgents: true}` — resumes every captured resumable agent pane idle at its composer.
  - `--all`: restores every server in the pre-shutdown cohort (`RestorableOffers`); mutually exclusive with `<server>` and `--at` (usage error exit 2 if combined). If the cohort is empty, reports nothing to restore cleanly (exit 0).
  - `--json`: emits the standard JSON envelope with per-server restore report(s) (`server`, `sessions`, `resumed_agents`, `skipped`, `notes`).
  - Human report prints resumed agents clearly (e.g. `resumed: claude:<id> (idle at composer)`) and non-agent former commands as informational.

### 6. MCP Policy Table & `--host` Support (`app/backend/internal/mcp/policy.go`)

- Add read-only tool **`snapshot_offers`** (`Path: "mux snapshot offers"`, `Result: ResultJSON`, `Annotations: readOnlyAnn`, `--json` literal) so `rk --host <vm> mux snapshot offers --json` and MCP clients get the exact pre-shutdown cohort.
- Update **`snapshot_restore`** (`Path: "mux snapshot restore"`):
  - Make `server` optional (required unless `all: true`), keep `at` optional integer, add optional boolean flags `resume` (`--resume`) and `all` (`--all`), and support `--json` (or keep text / switch to structured JSON — let's check existing MCP tests: keep backward-compatible `ResultText` or add `--json`? Note `snapshot_restore` currently has `ResultText` and `TestTableSnapshotRecoveryRows` pins its text format; adding `resume` and `all` optional boolean args while keeping `ResultText` avoids breaking any existing MCP caller and works seamlessly with `rk --host <vm> mux snapshot restore <server> --resume` and `rk --host <vm> mux snapshot restore --all --resume`!).
  - Update `snapshotRestoreDescription` and `snapshotListDescription` to document `snapshot_offers`, `resume` (idle at composer, never prompts), and `all`.

### 7. Host Page Recovery UI & Command Palette (`app/frontend/src/components/recovery-section.tsx`, `app/frontend/src/api/client.ts`, `app/frontend/src/lib/palette/recovery.ts`, `app/frontend/src/components/host-overview-page.tsx`)

- **API client (`app/frontend/src/api/client.ts`)**:
  - Extend `RecoveryOffer` with `shutdownAt?: string`, `resumableCount?: number`, and `RecoveryOfferWindow` with `agentSessions?: Array<{ cli: string; ref: string; resumable: boolean }>`.
  - Update `restoreRecoveryServer(server: string, opts?: { resumeAgents?: boolean })` to send `{ server, resumeAgents: opts?.resumeAgents ?? false }` to `POST /api/recovery/restore`.
- **Recovery hook & section (`recovery-section.tsx`)**:
  - Add `resumeAgents` state (default **`true`**) with a compact, labeled checkbox in the Recovery section header: **`Resume agents (N)`** (disabled/hidden only if `totalResumable === 0`, or shown clearly as `Resume agents (0)` / hidden when 0 — hiding or showing muted when 0 keeps single-shell workspaces clean; showing when `totalResumable > 0` checked by default is clearest).
  - Add per-row **selection checkboxes** (all offers selected by default, since the cohort only contains workspaces active right before shutdown):
    - Header actions when offers exist: **`Restore selected (N)`** (reads **`Restore all (N)`** when all are selected) + **`Dismiss all`** (or **`Dismiss selected`** when a subset is checked).
    - Individual row **`Restore`** button and **`×`** dismiss button remain for single-click per-workspace actions, respecting the `Resume agents` checkbox.
  - Row metadata line:
    - `{offer.sessionCount} group(s) · {offer.windowCount} tab(s)` + (when `resumableCount > 0`) ` · {resumableCount} agent(s)` + ` · active before shutdown ({age})`.
  - Expanded tree (`RecoveryTree`):
    - For windows with captured `agentSessions`, show concise per-agent pill(s) (e.g. `claude · resume` when `resumeAgents` is checked, `claude · shell only` when unchecked), falling back to the existing `resumable` pill for pre-upgrade snapshots without `agentSessions`.
  - Toast feedback after restore: concise summary naming how many workspaces restored and how many agents resumed idle at composer (e.g., `Restored kit (3 agents resumed)`).
- **Command Palette parity (`lib/palette/recovery.ts`, Constitution V)**:
  - Keep `Workspace: Restore <name>`, `Restore all previous workspaces`, `Workspace: Dismiss recovery <name>`, and `Dismiss all previous workspaces` — passing the current `resumeAgents` toggle (default `true`), plus add `Recovery: Restore all (shells only)` (or toggle `Recovery: Toggle resume agents`) so both resume and shells-only modes are reachable via `Cmd+K`.

### 8. Agent Skill (`docs/site/skill/restore.md` → synced to `cmd/rk/skill/restore.md`)

Update `docs/site/skill/restore.md` (staying strictly within the ≤150-line budget and syncing via `scripts/sync-skill.sh`):
- Lead with the fast path for both single-host and multi-VM recovery:
  1. Single host: `xk mux snapshot offers --json` → `xk mux snapshot restore --all --resume` (or per-server `xk mux snapshot restore <server> --resume`).
  2. Multi-VM (Conductor / Operator / any agent with `shll skill hexokit`): enumerate hosts with `xk hosts list --json` and run `xk --host <name> mux snapshot offers --json` → `xk --host <name> mux snapshot restore --all --resume` per host with offers.
  3. Over MCP: `snapshot_offers()` → `snapshot_restore(all: true, resume: true)` (or per-server `snapshot_restore(server, resume: true)`).
- State the **idle-at-composer rule** explicitly: resumed agents sit idle waiting for input — do NOT auto-prompt them unless the user explicitly asks to nudge a specific tab, and report any pane sitting on a trust prompt (`waiting`) or any non-agent commands (`doppler`, dev servers) left as shells.
- Keep a compact fallback section referencing `gig chat ls --cwd` ONLY for pre-upgrade snapshots that lack `agentSession` (or panes that were mid-boot when shutdown occurred).
- Keep the `KillMode=process` check before planned updates/restarts.
- Verify `TestSkillTopicCommandsResolve`, `TestSkillRestoreTopicMCPToolsResolve`, and `TestSkillRestoreProcedureE2E` pass (updating/extending E2E coverage for `offers` + `--resume`).

## Affected Memory

- `run-kit/layout-snapshots`: (modify) document `.active.json` / `.last-shutdown.json` shutdown-cohort manifests, startup reconciliation, `snapshot.Pane.AgentSession`, `RestoreOptions.ResumeAgents`, `rk mux snapshot offers` and `restore --resume|--all`, and the updated `rk skill restore` fast path
- `run-kit/api-and-sockets`: (modify) document `GET /api/recovery` cohort fields (`shutdownAt`, `resumableCount`, `agentSessions`) and `POST /api/recovery/restore` `resumeAgents` field
- `run-kit/mcp`: (modify) document `snapshot_offers` tool and `snapshot_restore`'s `resume` and `all` arguments
- `run-kit/ui/routes-and-shell`: (modify) document Host Overview Recovery section's cohort-only offers, per-row selection checkboxes, default-on `Resume agents` toggle, and palette parity

## Impact

- **Backend**:
  - `app/backend/internal/tmux/layout.go` (+ tests): capture `@rk_pane_agent_session` / `@rk_pane_chat` in `layoutPaneFormat`; optional command arg on restore mutators (`CreateSessionForRestore`, `CreateWindowAtIndex`, `SplitWindow`).
  - `app/backend/internal/snapshot/` (`snapshot.go`, `store.go`, `cohort.go`, `bootid.go`, `snapshotter.go`, `restore.go`, `restorable.go` + tests): cohort manifests, startup reconcile, `AgentSession` capture, `RestoreWithOptions` + `shellq` resume composition, enriched `Offer` & `Report`.
  - `app/backend/api/recovery.go` (+ `recovery_test.go`): `resumeAgents` in restore body, cohort cleanup on restore.
  - `app/backend/cmd/rk/serve.go`: wire `ReconcileOnStartup` after initial supervisor scan and `SetResumableCLI` from gigfacts.
  - `app/backend/cmd/rk/snapshot.go` (+ `snapshot_test.go`): `offers` subcommand, `--resume`, `--all`, `--json` on `restore`, `AgentSession` in `show`, wire `SetResumableCLI` from gigfacts cache.
  - `app/backend/internal/mcp/policy.go` (+ `policy_test.go`, `exec_test.go`, `cmd/rk/mcp*_test.go`, `cmd/rk/host_dispatch_test.go`): add `snapshot_offers`, extend `snapshot_restore` with `resume` and `all`.
  - `docs/site/skill/restore.md` + `app/backend/cmd/rk/skill/restore.md` (via `scripts/sync-skill.sh`) + `help_dump_test.go` (if CLI help snapshot changes).
- **Frontend**:
  - `app/frontend/src/api/client.ts` (+ `client.test.ts`): `RecoveryOffer` cohort/agent fields and `restoreRecoveryServer` `resumeAgents` option.
  - `app/frontend/src/components/recovery-section.tsx` (+ `recovery-section.test.tsx`): checkboxes, `Resume agents` default-on toggle, agent counts & per-tab pills, restore summary toast.
  - `app/frontend/src/lib/palette/recovery.ts` (+ `recovery.test.ts`) & `host-overview-page.tsx`: keyboard parity for resume vs shells-only restore.
- **Verification & PR Evidence (Constitution § PR Evidence)**:
  - Go lint (`just lint`), Go race tests (`just test-backend-race`), frontend typecheck + Vitest (`just test-frontend`), e2e (`just test-e2e`), CLI demo transcript (`app/backend/tests/demo/<name>.demo`), and Playwright web demo recording (`app/frontend/tests/demo/<name>.demo.ts`, desktop + mobile) via `just demo`.

## Open Questions

None — all design decisions were resolved during discussion.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Host Overview Recovery section shows only the pre-shutdown active cohort (≥1 user-facing session right before shutdown), excluding `_rk-ctl`-only empty servers and prior-reboot orphans | Discussed — user stated this is the biggest gap and eliminates stray/test workspaces | S:95 R:85 A:95 D:95 |
| 2 | Certain | Resumed agents launch idle at the composer via `gig start session --resume <cli>:<id> --` with zero prompt sent | Discussed — user confirmed ~90% of agents are idle and auto-prompting is dangerous | S:95 R:95 A:95 D:95 |
| 3 | Certain | Host page UI has "Resume agents" checked by default; CLI `rk mux snapshot restore` stays layout-only by default with `--resume` opt-in | Discussed — user confirmed "1 yes 2 yes" explicitly | S:95 R:95 A:95 D:95 |
| 4 | Certain | Scope is single-host + CLI/MCP/skill; Desktop Host Hub multi-host badge is out of scope | Discussed — user confirmed "3 yes - no need to bundle multi-host recovery" | S:95 R:95 A:95 D:95 |
| 5 | Certain | Cohort manifests use dot-prefixed files (`.active.json`, `.last-shutdown.json`) under `<state home>/snapshots/` written atomically via `fsatomic.WriteFile` | Constitution II (plain-file recovery carve-out) + `validate.ValidateServerName` forbids dots so zero collision with `{server}.json` | S:85 R:90 A:95 D:95 |
| 6 | Confident | Reuse `shellq.WithShellFallback(shellq.Interactive(...))` for pane-creation resume launch (same pattern as `internal/riff/shell.go`) | Strong codebase precedent — gives interactive shell env, zero send-keys timing races, and clean shell fallback on exit/error | S:80 R:85 A:90 D:85 |
| 7 | Confident | Expose `snapshot_offers` MCP tool and optional `resume`/`all` boolean args on `snapshot_restore` while keeping `snapshot_restore` `ResultText` for backward compatibility | Codebase `internal/mcp/policy.go` + `cmd/rk/host_dispatch.go` routes `--host <vm>` through MCP; additive args avoid breaking existing callers | S:80 R:85 A:85 D:80 |
| 8 | Confident | Pre-upgrade fallback: if neither `.active.json` nor `.last-shutdown.json` exists yet on disk, `RestorableOffers` falls back to legacy lingering-live-latest offers until `.active.json` is initialized | Avoids losing pending offers during an upgrade-across-reboot and preserves existing bare-Store unit tests | S:75 R:90 A:90 D:85 |

8 assumptions (5 certain, 3 confident, 0 tentative, 0 unresolved).
