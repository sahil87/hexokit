# Plan: Major-Version Update Confirmation Popup & allowMajor Gate

**Change**: 261216-kgit-major-update-confirm-dialog
**Intake**: `intake.md`

## Requirements

### Backend: Major-Version Detection & `POST /api/update` Gate

#### R1: Backend major-version detection helpers
`app/backend/internal/updatecheck` SHALL export `IsMajorIncrease(installed, latest string) bool`, `FindSelfMajorIncrease(tools []ToolVerdict) (ToolVerdict, bool)`, and `HasSelfMajorIncrease(tools []ToolVerdict) bool`. `IsMajorIncrease` SHALL normalize optional leading `"v"` and whitespace on both inputs, parse `major.minor` via `parseMajorMinor`, return `false` for unparseable versions (`"dev"`, empty, malformed), and return `lMaj > iMaj`. `FindSelfMajorIncrease` and `HasSelfMajorIncrease` SHALL match only rows where `isSelfTool(t.Tool)` (`"hexokit"`, `"rk"`, `"run-kit"`) and `IsMajorIncrease(t.Installed, t.Latest)` are both true, ignoring sibling tool major bumps.

- **GIVEN** `installed = "3.44.0"` and `latest = "4.0.0"` (or `"v3.44.0"` and `"v4.0.0"`)
- **WHEN** `IsMajorIncrease(installed, latest)` is called
- **THEN** it returns `true`
- **AND** for minor/patch/equal/downgrade/dev inputs (`"3.43.0"` → `"3.44.0"`, `"3.44.0"` → `"3.44.1"`, `"4.0.0"` → `"4.0.0"`, `"dev"` → `"4.0.0"`) it returns `false`

- **GIVEN** a `[]ToolVerdict` containing `fab-kit` `2.17.0 → 3.0.0` and `hexokit` `3.44.0 → 3.45.0`
- **WHEN** `HasSelfMajorIncrease(tools)` is called
- **THEN** it returns `false`
- **AND** when `hexokit` (or `rk` / `run-kit`) has `3.44.0 → 4.0.0`, `FindSelfMajorIncrease(tools)` returns `(verdict, true)` and `HasSelfMajorIncrease(tools)` returns `true`

#### R2: `POST /api/update` `allowMajor` gate & `--allow-major` forwarding
`POST /api/update` (`app/backend/api/update.go`) SHALL accept an additive `allowMajor` boolean (`json:"allowMajor"`) on `updateRequest` with tolerant decode (absent/empty/`{}` decodes to `allowMajor: false`). When the daemon is running and `s.updateChecker` reports a pending self major increase in the update scope (`force: true` checking `Snapshot().Tools`, or `!force` when the self major row is in `Snapshot().Matched`) and `!req.AllowMajor`, the handler MUST reject with `409 Conflict` and JSON error `"HexoKit v<latest> is a major release that requires cycling all tmux sessions on this host — confirm the major-update dialog (or pass allowMajor: true) only when ready."` without spawning any job window. When `req.AllowMajor` is `true` and `shll` is present, `handleShllUpdate` SHALL insert `"--allow-major"` into the `shll update` argv immediately after `"--yes"` and before any positional tool names. When `req.AllowMajor` is `false`, `shll update` argv MUST remain unchanged (no `--allow-major`). On the `shll`-absent `handleSelfUpdate` path, the `409` major gate MUST still apply when `!req.AllowMajor`; when `req.AllowMajor` is `true`, it SHALL spawn `[selfPath, "update"]` without `--allow-major`.

- **GIVEN** the daemon is running and `updateChecker` reports `hexokit 3.44.0 → 4.0.0`
- **WHEN** a client sends `POST /api/update` with `{}` or `{"force":true}` (no `allowMajor: true`)
- **THEN** the server responds `409 Conflict` with the major-release error message naming `HexoKit v4.0.0` and `allowMajor: true`
- **AND** `runJobFn` is NOT invoked

- **GIVEN** the daemon is running, `shll` is present, and `updateChecker` reports `hexokit 3.44.0 → 4.0.0`
- **WHEN** a client sends `POST /api/update` with `{"allowMajor":true}` (or `{"force":true,"allowMajor":true}`)
- **THEN** `runJobFn` is invoked with `[shllPath, "update", "--yes", "--allow-major", matched...]` (or `[shllPath, "update", "--yes", "--allow-major"]` for force)
- **AND** for a minor/patch update with `allowMajor: false`, `runJobFn` is invoked without `--allow-major`

- **GIVEN** the daemon is running, `shll` is absent, and `updateChecker` reports `hexokit 3.44.0 → 4.0.0`
- **WHEN** a client sends `POST /api/update` with `{"allowMajor":true}`
- **THEN** `runJobFn` is invoked with `[selfPath, "update"]` (no unknown `--allow-major` flag)

### Frontend: Major-Version Detection, API Client & Context

#### R3: Frontend major-version helpers, client `allowMajor` passthrough & `useUpdateNotification`
`app/frontend/src/lib/palette/update.ts` SHALL export `SELF_TOOL_NAMES`, `MajorHexokitUpdate`, `isMajorIncrease(current, latest)`, and `findMajorHexokitUpdate(tools)` (matching Go's major-increase semantics and stripping any leading `"v"`). `app/frontend/src/api/client.ts` SHALL extend `triggerUpdate(opts?: { allowMajor?: boolean })` and `triggerForceUpdate(opts?: { allowMajor?: boolean })` to include `allowMajor: true` in the `POST /api/update` JSON body only when `opts?.allowMajor` is true. `app/frontend/src/contexts/session-context.tsx` SHALL thread `opts` through `updateNow` and `forceUpdateNow`, import `SELF_TOOL_NAMES` from `lib/palette/update.ts`, and derive `majorHexokitUpdate: MajorHexokitUpdate | null` and `isMajorUpdate: boolean` inside `useUpdateNotification()` over the effective and ambient tool feeds (always `null`/`false` when `isDev` or outside `SessionProvider`) with zero new SSE fields.

- **GIVEN** an SSE `update-available` payload containing `{ tool: "hexokit", current: "3.44.0", latest: "4.0.0" }` on a non-dev daemon
- **WHEN** `useUpdateNotification()` is called
- **THEN** `majorHexokitUpdate` equals `{ current: "3.44.0", latest: "4.0.0" }` and `isMajorUpdate` is `true`
- **AND** when `triggerUpdate({ allowMajor: true })` or `triggerForceUpdate({ allowMajor: true })` is called, `POST /api/update` receives `{"allowMajor":true}` or `{"force":true,"allowMajor":true}` respectively; when called without `allowMajor`, the bodies remain `{}` and `{"force":true}`

### Frontend: Confirmation Dialog & All 4 UI Update Triggers

#### R4: Layout-mounted `MajorUpdateConfirmDialog` & `MajorUpdateConfirmProvider`
`app/frontend/src/contexts/major-update-context.tsx` SHALL provide `MajorUpdateConfirmProvider` and `useMajorUpdateConfirm()` exposing `request(info: MajorHexokitUpdate): Promise<boolean>`. `app/frontend/src/components/major-update-dialog.tsx` SHALL render `MajorUpdateConfirmDialog` built on the shared `<Dialog>` primitive (giving `useFocusTrap` with initial focus on `Cancel`, Escape/backdrop dismissal resolving `false`, and `useOccludes("modal", true)` so Desktop Shell native web guests hide behind it). The dialog MUST display title `Major update: HexoKit v{current} → v{latest}`, the three warning paragraphs explaining `tmux >= 3.8`, workspace snapshotting, and that all running tmux sessions and active agent runs on this host will stop, and two buttons in DOM order: `Cancel` (`controlClass({ variant: "confirm" })`) and `Cycle sessions & update to v{latest}` (`controlClass({ variant: "confirm", danger: true })`). `AppLayoutContent` in `app/frontend/src/app.tsx` SHALL mount the provider and single dialog once at the layout level.

- **GIVEN** `MajorUpdateConfirmProvider` is mounted in `AppLayoutContent`
- **WHEN** `request({ current: "3.44.0", latest: "4.0.0" })` is called
- **THEN** `MajorUpdateConfirmDialog` renders with title `Major update: HexoKit v3.44.0 → v4.0.0` and initial keyboard focus on `Cancel`
- **AND** clicking `Cancel`, pressing `Escape`, or clicking the backdrop closes the dialog and resolves `false`
- **AND** clicking `Cycle sessions & update to v4.0.0` closes the dialog and resolves `true`

#### R5: Amber warning styling & major-update intercept on all 4 UI triggers
When `isMajorUpdate` is `true`:
1. `UpdateChip` (`app/frontend/src/components/top-bar.tsx`) SHALL render with `border-signal-yellow text-signal-yellow hover:border-signal-yellow`, label `⬆ v{latest} (major)` (when `singleRunKit`) or `⬆ updates (N) · major` (multi-tool), and tooltip/`aria-label` naming the major transition and tmux session cycling.
2. `TopBarOverflowMenu` (`app/frontend/src/components/top-bar-overflow-menu.tsx`) SHALL render its update-surface version row in `text-signal-yellow` with `(major)` / `· major` label and session-cycling `aria-label`, and its overflow attention dot in `bg-signal-yellow`.
3. All 4 UI update triggers MUST intercept whenever a major HexoKit update is pending, show `MajorUpdateConfirmDialog`, and only invoke `updateNow({ allowMajor: true })` / `forceUpdateNow({ allowMajor: true })` after explicit confirmation (failing closed if no confirm provider is mounted):
   - Top-bar `UpdateChip` (`hooks/use-update-click.ts`)
   - Overflow-menu version row update surface (`hooks/use-update-click.ts`)
   - Command palette `HexoKit: Update Now` (`hooks/use-global-palette-actions.ts`)
   - Check-updates result toast `"Update Now"` action (`hooks/use-update-check.ts`, checking `findMajorHexokitUpdate(relevant) ?? majorHexokitUpdate`)
4. Non-major updates (`isMajorUpdate === false`) MUST retain their existing green styling and immediate one-click behavior with zero extra clicks.

- **GIVEN** a pending major update `hexokit 3.44.0 → 4.0.0`
- **WHEN** the user triggers an update from any of the 4 UI surfaces (chip, overflow menu row, command palette, or check-updates toast)
- **THEN** `MajorUpdateConfirmDialog` opens and NO `POST /api/update` request is sent yet (and `UpdateChip` stays idle, not `updating…`)
- **AND** cancelling leaves everything untouched with zero requests sent
- **AND** confirming sends `POST /api/update` with `allowMajor: true`

- **GIVEN** a pending minor update `hexokit 3.44.0 → 3.45.0`
- **WHEN** the user clicks `UpdateChip`
- **THEN** `UpdateChip` renders green `⬆ v3.45.0` and triggers `POST /api/update` with `{}` immediately without opening `MajorUpdateConfirmDialog`

### Verification & Evidence

#### R6: E2E test & PR evidence demo recording
A Playwright E2E spec (`app/frontend/tests/e2e/major-update-confirm.spec.ts`) with file-header and per-test `Proves:`/`Steps:` JSDoc comments (per Constitution § Test Intent Comments) SHALL verify the amber major chip, dialog open/Cancel/Escape/Confirm flow sending `{ allowMajor: true }`, and palette/toast intercepts. A demo spec (`app/frontend/tests/demo/major-update-confirm.demo.ts`) SHALL record Before/After desktop + mobile PR evidence via `just demo major-update-confirm --before`.

- **GIVEN** the throwaway e2e rig started by `just test-e2e`
- **WHEN** `just test-e2e "major-update-confirm"` runs
- **THEN** all Playwright assertions pass verifying amber styling, modal cancel/escape, confirmed `allowMajor: true` payload, and palette/toast intercepts

### Non-Goals

- Modifying `xk update` CLI flags (`--allow-major`, `--post-swap`) or raising the `tmux` version floor to `3.8` — deferred to step H4 (`v4.0.0`).
- Adding new SSE fields to `event: update-available` — `current` and `latest` already ride every `UpdateTool` row.
- Desktop-shell native Electron code changes (`app/desktop/src/`) — `<Dialog>` already registers `useOccludes("modal", true)`.

### Design Decisions

#### Layout-mounted `MajorUpdateConfirmProvider` over per-surface modal state
**Decision**: Mount one `MajorUpdateConfirmDialog` in `AppLayoutContent` behind `MajorUpdateConfirmProvider` (`contexts/major-update-context.tsx`), mirroring `GuiRestartRequestProvider` / `GuiOffRequestProvider`.
**Why**: All four UI triggers (top-bar chip, overflow menu which unmounts its rows on close, command palette which closes on select, and toast which auto-dismisses) live in transient or separate subtrees. A single layout-level promise-based confirm provider ensures the dialog survives menu/palette/toast teardown, works identically on every route including boards, and registers one `useOccludes("modal", true)` layer via `<Dialog>`.
**Rejected**: Per-component local dialog state inside `UpdateChip` / `TopBarOverflowMenu` / `useUpdateCheck` — menu rows and toasts unmount immediately on click, taking local dialogs with them and duplicating modal markup across four sites.
*Introduced by*: 261216-kgit-major-update-confirm-dialog

#### Conditional `--allow-major` forwarding only on `shll` path when `allowMajor: true`
**Decision**: Forward `--allow-major` to `shll update --yes --allow-major [...]` strictly when `req.AllowMajor` is `true`, omit it when `false`, and omit it on the `shll`-absent `handleSelfUpdate` fallback (`[selfPath, "update"]`).
**Why**: H3.5 ships as `v3.44.0` before S1/H4 land on every machine. Keeping minor/patch `shll update` argv unchanged preserves compatibility with pre-S1 `shll`, and omitting `--allow-major` on `selfPath update` avoids Cobra unknown-flag errors on `v3.44.0`'s own `xk update` binary (which gains `--allow-major` in H4).
**Rejected**: Unconditionally passing `--allow-major` or forwarding it to `xk update` in H3.5 — would break older `shll` and `v3.44.0`'s `xk update`.
*Introduced by*: 261216-kgit-major-update-confirm-dialog

## Tasks

### Phase 1: Backend Major Detection & API Gate

- [x] T001 Implement `IsMajorIncrease`, `FindSelfMajorIncrease`, and `HasSelfMajorIncrease` in `app/backend/internal/updatecheck/updatecheck.go` and add unit tests in `app/backend/internal/updatecheck/updatecheck_test.go` <!-- R1 -->
- [x] T002 Add `AllowMajor` to `updateRequest`, enforce the `409 Conflict` major-update gate, and forward `--allow-major` to `shll update` when `allowMajor: true` in `app/backend/api/update.go`; add unit tests in `app/backend/api/update_test.go` <!-- R2 -->

### Phase 2: Frontend Detection, Client, Context & Confirmation Dialog

- [x] T003 [P] Export `SELF_TOOL_NAMES`, `MajorHexokitUpdate`, `isMajorIncrease`, and `findMajorHexokitUpdate` in `app/frontend/src/lib/palette/update.ts`, add `allowMajor` options to `triggerUpdate`/`triggerForceUpdate` in `app/frontend/src/api/client.ts`, expose `majorHexokitUpdate`/`isMajorUpdate` and `opts` passthrough in `app/frontend/src/contexts/session-context.tsx`, and add unit tests in `app/frontend/src/lib/palette/update.test.ts` and `app/frontend/src/api/client.test.ts` <!-- R3 -->
- [x] T004 [P] Create `app/frontend/src/contexts/major-update-context.tsx` and `app/frontend/src/components/major-update-dialog.tsx`, mount the single provider and dialog in `AppLayoutContent` (`app/frontend/src/app.tsx`), and add unit tests in `app/frontend/src/components/major-update-dialog.test.tsx` <!-- R4 -->

### Phase 3: Warning Styling & Wiring All 4 UI Update Triggers

- [x] T005 Update `UpdateChip` (`app/frontend/src/components/top-bar.tsx`) and `TopBarOverflowMenu` (`app/frontend/src/components/top-bar-overflow-menu.tsx`) for amber `signal-yellow` major-bump styling/labels/tooltips, wire `useMajorUpdateConfirm` interception across `app/frontend/src/hooks/use-update-click.ts`, `app/frontend/src/hooks/use-global-palette-actions.ts`, and `app/frontend/src/hooks/use-update-check.ts`, and add unit tests in `app/frontend/src/components/top-bar.update-chip.test.tsx`, `app/frontend/src/hooks/use-update-click.test.tsx`, and `app/frontend/src/hooks/use-update-check.test.tsx` <!-- R5 -->

### Phase 4: E2E, Demo Spec & Verification Gates

- [x] T006 Add Playwright E2E spec `app/frontend/tests/e2e/major-update-confirm.spec.ts` (with `Proves:`/`Steps:` JSDoc comments) and demo spec `app/frontend/tests/demo/major-update-confirm.demo.ts`, then run `just lint`, `just test-backend-race`, `just test-frontend`, `just test-e2e "major-update-confirm"`, and `just build` <!-- R6 -->

## Execution Order

- T001 blocks T002 (`api/update.go` calls `updatecheck.FindSelfMajorIncrease`)
- T003 and T004 are independent of T001–T002 and of each other, except T004 imports `MajorHexokitUpdate` type from `lib/palette/update.ts` (so T003 before T004 avoids duplicate type definitions)
- T003 and T004 block T005
- T001–T005 block T006

## Acceptance

### Functional Completeness

- [x] A-001 R1: `updatecheck.IsMajorIncrease`, `FindSelfMajorIncrease`, and `HasSelfMajorIncrease` exist, handle `"v"`-prefixed and bare semver, ignore sibling major bumps and unparseable/`"dev"` versions, and have passing Go unit tests
- [x] A-002 R2: `POST /api/update` decodes `allowMajor`, rejects unconfirmed major HexoKit updates with `409 Conflict` and the required message, forwards `--allow-major` to `shll update` when `allowMajor: true`, preserves non-major argv without `--allow-major`, and proceeds on confirmed `shll`-absent self-update without unknown flags
- [x] A-003 R3: `lib/palette/update.ts` exports `SELF_TOOL_NAMES`, `isMajorIncrease`, and `findMajorHexokitUpdate`; `client.ts` sends `allowMajor: true` when passed; `useUpdateNotification()` exposes `majorHexokitUpdate` and `isMajorUpdate` with zero new SSE fields
- [x] A-004 R4: `MajorUpdateConfirmProvider` and `MajorUpdateConfirmDialog` mount once in `AppLayoutContent`, use `<Dialog>` (`useFocusTrap` + `useOccludes("modal", true)`), render the exact title, three warning paragraphs, `Cancel` (initial focus), and `Cycle sessions & update to v{latest}` danger button
- [x] A-005 R5: `UpdateChip` and `TopBarOverflowMenu` render amber `signal-yellow` major-bump styling, labels, and tooltips when `isMajorUpdate` is true; all 4 UI update triggers (`UpdateChip`, overflow-menu row, palette `HexoKit: Update Now`, check-updates toast `"Update Now"`) open `MajorUpdateConfirmDialog` and pass `allowMajor: true` only after confirmation
- [x] A-006 R6: `app/frontend/tests/e2e/major-update-confirm.spec.ts` and `app/frontend/tests/demo/major-update-confirm.demo.ts` exist and `just lint`, `just test-backend-race`, `just test-frontend`, `just test-e2e "major-update-confirm"`, and `just build` all pass

### Behavioral Correctness

- [x] A-007 R2: Non-major (minor/patch) updates via `POST /api/update` with `{}` or `{"force":true}` succeed with unchanged `shll update --yes [...]` argv (no `--allow-major`)
- [x] A-008 R5: Non-major updates in the UI keep green styling (`accent-green`), original labels (`⬆ v{latest}` / `⬆ updates (N)`), and immediate one-click trigger with no confirmation dialog

### Scenario Coverage

- [x] A-009 R4: Clicking `Cancel`, pressing `Escape`, or clicking backdrop on `MajorUpdateConfirmDialog` dismisses without calling `POST /api/update` and leaves `UpdateChip` idle (not `updating…`)
- [x] A-010 R5: Clicking `Cycle sessions & update to v{latest}` sends `POST /api/update` with `allowMajor: true` across all 4 UI update entry points (including manual check finding a major HexoKit update when an ambient sibling update holds feed precedence)

### Edge Cases & Error Handling

- [x] A-011 R2: A sibling-only major update (e.g. `fab-kit 2.x → 3.0.0`) does not trigger the HexoKit self-major 409 gate or UI confirmation dialog
- [x] A-012 R5: Calling a major-update trigger when `MajorUpdateConfirmProvider` is absent fails closed (never fires `allowMajor: true` unconfirmed); rapid double-click while dialog is open does not duplicate requests

### Code Quality

- [x] A-013 Pattern consistency: New Go and TypeScript code follows existing naming, `Control` primitive (`controlClass`), `<Dialog>` / `useOccludes`, and layout-provider (`GuiRestartRequestProvider`) patterns
- [x] A-014 No unnecessary duplication: `SELF_TOOL_NAMES` has one source in `lib/palette/update.ts`; `updatecheck` reuses `normalizeTag`/`parseMajorMinor`/`isSelfTool`; one layout-mounted `MajorUpdateConfirmDialog` serves all 4 triggers
- [x] A-015 Comment discipline & test intent: No comment narration or history/PR citations; all Playwright `test()` blocks carry `Proves:` and `Steps:` JSDoc comments and file-header setup comments per Constitution § Test Intent Comments
- [x] A-016 Security & subprocess discipline: No shell strings; `shll update` argv built with explicit argument slice and validated tool names (Constitution I)

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

None — this change adds new functionality without making existing code redundant

## Deferred Findings

- should-fix — `app/frontend/tests/e2e/major-update-confirm.spec.ts:6` — File-header setup comment states `` `/api/servers` returns `[]` ``, whereas `setupMajorUpdateMock` (lines 48–54) fulfills `[{ name: "test", sessionCount: 1 }]` so the mobile terminal-route test can load `/test/1`. Update the file-header comment to match the stubbed response.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Mount `MajorUpdateConfirmDialog` once in `AppLayoutContent` behind `MajorUpdateConfirmProvider` using `<Dialog>` (`useFocusTrap` + `useOccludes("modal", true)`) | Mirrors `GuiRestartRequestProvider` / `GuiOffRequestProvider` in `app/frontend/src/app.tsx`; survives menu/palette/toast unmount and hides Desktop Shell native web guests | S:90 R:90 A:95 D:90 |
| 2 | Certain | Keep `handleSelfUpdate` (`shll`-absent fallback) on `[selfPath, "update"]` after passing the `allowMajor` 409 gate, without forwarding `--allow-major` | `xk update` (`cmd/xk/upgrade.go`) does not accept `--allow-major` until H4; avoids unknown Cobra flag errors while still enforcing the 409 gate | S:90 R:90 A:95 D:90 |
| 3 | Certain | Export `SELF_TOOL_NAMES` from `lib/palette/update.ts` and import it in `session-context.tsx` | Single source of truth for self-tool matching across `singleRunKit` and `findMajorHexokitUpdate` | S:85 R:95 A:95 D:95 |

3 assumptions (3 certain, 0 confident, 0 tentative).
