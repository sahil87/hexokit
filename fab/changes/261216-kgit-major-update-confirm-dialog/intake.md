# Intake: Major-Version Update Confirmation Popup & allowMajor Gate

**Change**: 261216-kgit-major-update-confirm-dialog
**Created**: 2026-12-16

## Origin

> Execute step H3.5 (Major-version update confirmation popup & allowMajor gate: amber major-bump UpdateChip, MajorUpdateConfirmDialog on all 4 UI update triggers, allowMajor check in POST /api/update forwarding --allow-major to shll update) of the revised plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-16-fast-host-link-and-direct-install.md. Read the whole plan first (Decisions and Rules bind you), then implement only the H3.5 Brief.

This change implements **step H3.5** of the cross-repo rollout plan `fab/plans/sahil/26-12-16-fast-host-link-and-direct-install.md` (written 2026-12-16). It is strictly scoped to **H3.5 only** and is the direct prerequisite for release gate **RH1.5 (`v3.44.0`)**, which must ship before `v4.0.0` (`H4` / `RH2`).

## Why

HexoKit `v4.0.0` (`H4`) raises the `tmux` hard floor from `3.4` to `3.8` and moves hosts onto `shll`-managed `tmux >= 3.8`. Upgrading an existing `v3.x` host onto `tmux >= 3.8` requires cycling all running tmux servers on that computer, which terminates live terminal processes and active agent runs (after HexoKit snapshots workspaces for recovery).

Today, every UI update trigger (`UpdateChip`, overflow-menu version row, palette `HexoKit: Update Now`, and check-updates toast `"Update Now"`) fires `POST /api/update` immediately on click with a green accent chip and zero confirmation, and `POST /api/update` runs `shll update --yes` unconditionally. If `v4.0.0` shipped without this gate:

1. A user clicking the familiar green update chip mid-session would unexpectedly kill every running terminal and agent on the host.
2. Any API caller or stale client firing `POST /api/update` without explicit major-bump opt-in could trigger a session-cycling major upgrade by accident.

Shipping H3.5 first as `v3.44.0` (`RH1.5`) — in parallel with `shll`'s `--allow-major` refusal guard (`S1` / `RS1`) — ensures:
- `v3.44.0+` users see an unmistakable amber major-bump indicator and must explicitly confirm `MajorUpdateConfirmDialog` before cycling sessions.
- Non-major (minor/patch) updates retain their exact zero-friction one-click behavior and green styling.
- `POST /api/update` enforces the `allowMajor` contract server-side (409 Conflict when unconfirmed) and forwards `--allow-major` to `shll update` only when explicitly confirmed.

## What Changes

### 1. Backend Major-Version Detection (`app/backend/internal/updatecheck/updatecheck.go`)

Add pure, exported major-bump helpers reusing the existing `normalizeTag`, `parseMajorMinor`, and `isSelfTool` primitives:

- `IsMajorIncrease(installed, latest string) bool`:
  - Strips any leading `"v"` and whitespace on both inputs via `normalizeTag`.
  - Parses major/minor via `parseMajorMinor` on both inputs; returns `false` if either fails to parse (e.g. `"dev"`, empty, malformed).
  - Returns `lMaj > iMaj`.
- `FindSelfMajorIncrease(tools []ToolVerdict) (ToolVerdict, bool)`:
  - Scans `tools` for the first row where `isSelfTool(t.Tool)` (`"hexokit"`, `"rk"`, `"run-kit"`) and `IsMajorIncrease(t.Installed, t.Latest)`.
  - Returns `(t, true)` when found, else `(ToolVerdict{}, false)`.
- `HasSelfMajorIncrease(tools []ToolVerdict) bool`:
  - Thin wrapper returning `_, ok := FindSelfMajorIncrease(tools); return ok`.

Unit tests in `app/backend/internal/updatecheck/updatecheck_test.go` covering:
- `IsMajorIncrease`: major bump (`3.44.0` → `4.0.0`, `v3.44.0` → `v4.0.0`), minor bump (`3.43.0` → `3.44.0` = false), patch bump (`3.44.0` → `3.44.1` = false), equal (`4.0.0` → `4.0.0` = false), downgrade (`4.0.0` → `3.44.0` = false), dev/malformed (`"dev"`, `""`, `"3"` = false).
- `HasSelfMajorIncrease` / `FindSelfMajorIncrease`: matches `hexokit`, `rk`, `run-kit`; ignores sibling major bumps (e.g. `fab-kit` `2.17.0` → `3.0.0` = false); returns false for minor/patch self bumps and empty slices.

### 2. Backend `POST /api/update` `allowMajor` Gate (`app/backend/api/update.go`)

Extend `updateRequest` with an additive boolean field:

```go
type updateRequest struct {
	Force      bool `json:"force"`
	AllowMajor bool `json:"allowMajor"`
}
```

Tolerant JSON decode stays unchanged: absent/empty/`{}` body decodes to `Force: false, AllowMajor: false`.

In `handleUpdate`:
1. Keep the daemon-running gate first (`!daemonRunningFn()` → `409 Conflict`).
2. Enforce the major-update gate when `s.updateChecker != nil` and `!allowMajor`:
   - Inspect `snap := s.updateChecker.Snapshot()`.
   - When `v, ok := updatecheck.FindSelfMajorIncrease(snap.Tools); ok`:
     - On `force: true` (full-roster update, which will upgrade `hexokit`) OR when `hexokit` is included in the scoped `snap.Matched` set (i.e. `v.Notable` is true — which is always true under `minor`/`patch` notify policy):
       - Reject with **`409 Conflict`** and JSON error body:
         ```
         HexoKit v<latest> is a major release that requires cycling all tmux sessions on this host — confirm the major-update dialog (or pass allowMajor: true) only when ready.
         ```
         (where `<latest>` is `v.Latest`, already normalized without leading `v`, so `v4.0.0`).
     - If `!force` and the scoped `snap.Matched` set contains ONLY sibling tools (self not in `Matched`), do not block the sibling-only update.
3. In `handleShllUpdate(w, r, shllPath, force, allowMajor)`:
   - Keep `--yes` unconditional as today: `args := []string{shllPath, "update", "--yes"}`.
   - When `allowMajor` is `true`, append `"--allow-major"` **before** any positional tool names:
     - Scoped non-force: `[shllPath, "update", "--yes", "--allow-major", matched...]`
     - Force: `[shllPath, "update", "--yes", "--allow-major"]`
   - When `allowMajor` is `false`, keep argv byte-identical to today (`[shllPath, "update", "--yes", matched...]` or `[shllPath, "update", "--yes"]`) so older `shll` binaries without `--allow-major` continue working for minor/patch updates.
4. In `handleSelfUpdate(w, r, force, allowMajor)` (shll-absent fallback):
   - The 409 major gate already ran before dispatch (or applies before spawning); on confirmed self-update (`allowMajor: true`), spawn `[]string{selfPath, "update"}` as today — do **not** pass `--allow-major` to `selfPath update` yet because `xk update` does not accept `--allow-major` until step H4 (passing an unknown Cobra flag would exit 1).

Unit tests in `app/backend/api/update_test.go`:
- Minor/patch self update with `allowMajor: false` (or `{}`) succeeds with unchanged argv (`[shll, "update", "--yes", ...]`, no `--allow-major`).
- Sibling-only major bump (e.g. `fab-kit 2.x → 3.0.0`) with `allowMajor: false` is NOT blocked by the self major gate.
- Major self bump (`3.44.0 → 4.0.0`) without `allowMajor` returns `409 Conflict` with error containing `HexoKit v4.0.0 is a major release` and `allowMajor: true` — on both non-force (`{}`) and force (`{"force":true}`) requests, and spawns no job window.
- Major self bump with `{"allowMajor":true}` spawns `shll update --yes --allow-major <matched...>` (non-force) and with `{"force":true,"allowMajor":true}` spawns `shll update --yes --allow-major` (force).
- Major self bump on shll-absent fallback: without `allowMajor` returns `409`; with `allowMajor: true` spawns `[selfPath, "update"]`.

### 3. Frontend Major-Version Detection & API Client (`app/frontend/src/lib/palette/update.ts`, `app/frontend/src/api/client.ts`, `app/frontend/src/contexts/session-context.tsx`)

#### Pure Helpers (`app/frontend/src/lib/palette/update.ts`)
- Export `SELF_TOOL_NAMES: ReadonlySet<string> = new Set(["hexokit", "xk", "rk", "run-kit"])` (single source of truth; import from here in `session-context.tsx` instead of keeping a duplicate private constant).
- Export `MajorHexokitUpdate = { current: string; latest: string }`.
- Export `isMajorIncrease(current: string, latest: string): boolean`:
  - Strips optional leading `v` and whitespace from both inputs.
  - Parses numeric `major.minor` (requiring at least two non-negative integer dot-separated segments, matching Go's `parseMajorMinor`; returns `false` on `"dev"`, `""`, malformed strings).
  - Returns `latestMajor > currentMajor`.
- Export `findMajorHexokitUpdate(tools: UpdateActionTool[]): MajorHexokitUpdate | null`:
  - Finds the first entry where `SELF_TOOL_NAMES.has(t.tool)` and `isMajorIncrease(t.current, t.latest)`.
  - Returns `{ current: stripLeadingV(t.current), latest: stripLeadingV(t.latest) }`, or `null` if none.

#### API Client (`app/frontend/src/api/client.ts`)
- Export `type UpdateTriggerOptions = { allowMajor?: boolean }`.
- Extend `triggerUpdate(opts?: UpdateTriggerOptions): Promise<UpdateTriggerResult>`:
  - Body is `opts?.allowMajor ? { allowMajor: true } : {}` (keeping `{}` byte-identical when omitted/false).
- Extend `triggerForceUpdate(opts?: UpdateTriggerOptions): Promise<UpdateTriggerResult>`:
  - Body is `opts?.allowMajor ? { force: true, allowMajor: true } : { force: true }`.

#### Session Context (`app/frontend/src/contexts/session-context.tsx`)
- Zero new SSE fields — `current` and `latest` already ride every `UpdateTool` row.
- Thread `opts?: UpdateTriggerOptions` through `updateNow` and `forceUpdateNow` on `SessionContextValue` and `useUpdateNotification()` (and `StandaloneSessionContextProvider`).
- Derive `majorHexokitUpdate: MajorHexokitUpdate | null` and `isMajorUpdate: boolean` in `useUpdateNotification()`:
  - When `isDev` is true: `majorHexokitUpdate = null`, `isMajorUpdate = false`.
  - Otherwise: `findMajorHexokitUpdate(tools) ?? findMajorHexokitUpdate(ambientTools)` (checking the effective feed first and falling back to ambient tools so a pending ambient major HexoKit update is never missed if a manual check or dismissal occurred).
  - `isMajorUpdate = majorHexokitUpdate !== null`.
  - Provider-absent fallback returns `majorHexokitUpdate: null`, `isMajorUpdate: false`.

### 4. Shared `MajorUpdateConfirmDialog` & Context (`app/frontend/src/contexts/major-update-context.tsx`, `app/frontend/src/components/major-update-dialog.tsx`, `app/frontend/src/app.tsx`)

#### Context (`app/frontend/src/contexts/major-update-context.tsx`)
Mirror `contexts/gui-restart-context.tsx` / `contexts/gui-off-context.tsx`:
```ts
export type MajorUpdateConfirmRequest = {
  request: (info: MajorHexokitUpdate) => Promise<boolean>;
};
```
- Exports `MajorUpdateConfirmProvider` and `useMajorUpdateConfirm(): MajorUpdateConfirmRequest | undefined`.
- Mounted **once** at the layout level inside `AppLayoutContent` (`app/frontend/src/app.tsx`), wrapping `<PaletteActionsProvider>` and the main layout (alongside `GuiOffRequestProvider` and `GuiRestartRequestProvider`), rendering the single `<MajorUpdateConfirmDialog>` when open.
- If `request(info)` is invoked while a previous dialog is already open, resolve the superseded promise with `false` before replacing the pending state.

#### Modal Component (`app/frontend/src/components/major-update-dialog.tsx`)
Uses the shared `<Dialog>` primitive (`app/frontend/src/components/dialog.tsx`), which automatically provides:
- `useFocusTrap(dialogRef, true, onClose)` — initial focus lands on the first focusable control (`Cancel`), Tab wraps cleanly, and `Escape` invokes `onClose` (cancel).
- `useOccludes("modal", true)` — registers with the overlay-presence system so native web-tile guests in Desktop Shell hide cleanly behind the dialog.
- Backdrop click invokes `onClose` (cancel).

Dialog props: `{ current: string; latest: string; onCancel: () => void; onConfirm: () => void }`.

Dialog content (exact copy):
- **Title**: `Major update: HexoKit v{current} → v{latest}`
- **Body**:
  - Paragraph 1: `This major release requires `<code>`tmux >= 3.8`</code>` and `<strong>`will cycle all running tmux sessions and agents on this computer`</strong>`.`
  - Paragraph 2: `HexoKit will snapshot your workspaces first so you can restore windows afterwards, but all live terminal processes and active agent runs on this host will stop.`
  - Paragraph 3: `Only continue when you are ready to cycle every session on this computer.`
- **Actions** (in DOM order so `Cancel` receives initial focus via `useFocusTrap`):
  1. **`Cancel`** — `button type="button"`, `controlClass({ variant: "confirm" })`, calls `onCancel`.
  2. **`Cycle sessions & update to v{latest}`** — `button type="button"`, `controlClass({ variant: "confirm", danger: true })`, calls `onConfirm`.

### 5. Warning Styling & Wiring All 4 UI Update Triggers

#### Surface 1: Top-bar `UpdateChip` (`app/frontend/src/components/top-bar.tsx`)
- Read `isMajorUpdate` and `majorHexokitUpdate` from `useUpdateNotification()`.
- When `isMajorUpdate` is `true`:
  - Chip border & text styling switches from `border-accent-green text-accent-green hover:border-accent-green` to `border-signal-yellow text-signal-yellow hover:border-signal-yellow` (amber warning).
  - Visible label:
    - Single HexoKit match (`singleRunKit`): `` `⬆ v${latest} (major)` ``
    - Multi-tool set containing a major HexoKit bump: `` `⬆ updates (${tools.length}) · major` ``
  - Tooltip / `aria-label` (`restLabel`):
    - Single HexoKit match with `current`: `` `Major update HexoKit: v${current} → v${latest} — cycles all tmux sessions on this host` ``
    - Multi-tool set: `` `Major update (${updateChipToolSummary(tools)}) — cycles all tmux sessions on this host` ``
- When `isMajorUpdate` is `false`: chip styling, label, and tooltip stay byte-identical to today.

#### Surface 2: Overflow-menu version row & badge (`app/frontend/src/components/top-bar-overflow-menu.tsx`)
- Read `isMajorUpdate` from `useUpdateNotification()`.
- In `asUpdateSurface` mode when `isMajorUpdate` is `true`:
  - Row color switches from `text-accent-green` to `text-signal-yellow`.
  - Row text appends major indicator: `` `HexoKit v${current} → v${latest} (major) ⬆` `` (single) or `` `Toolkit updates (${tools.length}) · major ⬆` `` (multi).
  - `aria-label` carries the same major-update session-cycling warning text as `UpdateChip`.
  - Overflow chevron attention dot (`data-testid="overflow-attention"`) switches from `bg-accent-green` to `bg-signal-yellow` when `isMajorUpdate` is `true`.
- Click continues to call `triggerUpdate` from `useUpdateClick()`.

#### Shared Trigger Gate (`app/frontend/src/hooks/use-update-click.ts`)
- Consumes `majorHexokitUpdate` from `useUpdateNotification()` and `confirmMajor = useMajorUpdateConfirm()`.
- Guards against re-entry while awaiting confirmation (`awaitingConfirmRef`).
- When `majorHexokitUpdate !== null`:
  - Does **not** set `updating = true` yet.
  - Fails closed if `confirmMajor` is unavailable (never fires `allowMajor: true` unconfirmed).
  - Awaits `confirmMajor.request(majorHexokitUpdate)`:
    - If `false` (cancelled / Escape / backdrop): returns cleanly with `updating` still `false` and zero API calls.
    - If `true` (confirmed): sets `clickKeyRef.current = key`, `setUpdating(true)`, and invokes `run({ allowMajor: true })` (where `run = manualOnly ? forceUpdateNow : updateNow`) with the existing `.then(consumeUpdateWatchTarget)` / `.catch(errorToast)` handling.
- When `majorHexokitUpdate === null`: keeps the exact synchronous one-click flow calling `run()` (no `allowMajor`, no dialog).

#### Surface 3: Command Palette `HexoKit: Update Now` (`app/frontend/src/hooks/use-global-palette-actions.ts`)
- Reads `majorHexokitUpdate` from `useUpdateNotification()` and `confirmMajor = useMajorUpdateConfirm()`.
- In `buildMaintenanceActions`'s `onForceUpdate` callback:
  - When `majorHexokitUpdate !== null`: awaits `confirmMajor?.request(majorHexokitUpdate)`; only if `true`, calls `forceUpdateNow({ allowMajor: true })` with `.then(consumeUpdateWatchTarget)` / `.catch(errorToast)`. If cancelled or provider absent, aborts cleanly.
  - When `majorHexokitUpdate === null`: calls `forceUpdateNow()` directly as today.

#### Surface 4: Check-Updates Result Toast `"Update Now"` (`app/frontend/src/hooks/use-update-check.ts`)
- Reads `majorHexokitUpdate` from `useUpdateNotification()` and `confirmMajor = useMajorUpdateConfirm()`.
- Computes `const majorUpdate = findMajorHexokitUpdate(relevant) ?? majorHexokitUpdate` (capturing a major HexoKit bump found by the check itself even if an ambient sibling update holds feed precedence).
- In the toast action's `onSelect`:
  - When `majorUpdate !== null`: awaits `confirmMajor?.request(majorUpdate)`; only if `true`, calls `forceUpdateNow({ allowMajor: true })` with `.catch(errorToast)` (plus `consumeUpdateWatchTarget` or existing error handling).
  - When `majorUpdate === null`: calls `forceUpdateNow()` directly as today.

### 6. Verification & PR Evidence

- **Backend unit tests**: `app/backend/internal/updatecheck/updatecheck_test.go`, `app/backend/api/update_test.go` (`just test-backend-race`).
- **Frontend unit tests**:
  - `app/frontend/src/lib/palette/update.test.ts` (`isMajorIncrease`, `findMajorHexokitUpdate`).
  - `app/frontend/src/api/client.test.ts` (`triggerUpdate({ allowMajor: true })`, `triggerForceUpdate({ allowMajor: true })`).
  - `app/frontend/src/components/major-update-dialog.test.tsx` (renders title/copy, initial focus on `Cancel`, Escape cancels, backdrop cancels, confirm button invokes `onConfirm`).
  - `app/frontend/src/components/top-bar.update-chip.test.tsx` (amber major styling/label/tooltip for single & multi-tool major updates, green preserved for minor/patch, clicking major chip opens dialog without firing `updateNow`, cancel leaves state idle, confirm fires `updateNow({ allowMajor: true })`; overflow-menu row amber styling + intercept).
  - `app/frontend/src/hooks/use-update-click.test.tsx` and `app/frontend/src/hooks/use-update-check.test.tsx` (major intercept + cancel + confirm `allowMajor: true`, non-major unchanged).
- **Playwright E2E test** (`app/frontend/tests/e2e/major-update-confirm.spec.ts`, with file-header setup comment and per-test `Proves:`/`Steps:` JSDoc comments per Constitution § Test Intent Comments):
  - Uses `_state-socket-mock.ts` to emit a major `update-available` payload (`hexokit 3.44.0 → 4.0.0`) and intercepts `POST /api/update` via `page.route`.
  - Verifies amber `⬆ v4.0.0 (major)` chip styling, clicking opens `MajorUpdateConfirmDialog` with focus on `Cancel`, Escape/Cancel dismisses without firing `POST /api/update`, clicking chip again and clicking `Cycle sessions & update to v4.0.0` sends `POST /api/update` with `{ allowMajor: true }`.
  - Also verifies palette `HexoKit: Update Now` and check-updates toast `"Update Now"` open the same confirmation dialog and only POST `{ force: true, allowMajor: true }` after confirmation.
- **PR Evidence (`just demo`)**:
  - Add `app/frontend/tests/demo/major-update-confirm.demo.ts` and record Before/After desktop + mobile videos via `just demo major-update-confirm --before`, showing that before H3.5 clicking the update chip fires immediately with green styling, and after H3.5 it renders amber `⬆ v4.0.0 (major)` and opens `MajorUpdateConfirmDialog` (Cancel → reopen → Confirm).
  - No `app/desktop/src/` or shell-only SPA code paths are modified (overlay presence uses the existing `<Dialog>` `useOccludes("modal", true)` contract), so no desktop shell recording is required.
- **Full gates**: `just lint`, `just test-backend-race`, `just test-frontend`, `just test-e2e`, `just build`.

## Affected Memory

- `hexokit/ui/updates-and-notifications`: (modify) Document `isMajorIncrease` / `findMajorHexokitUpdate` / `majorHexokitUpdate` / `isMajorUpdate` on `useUpdateNotification()`, amber warning styling on `UpdateChip` and overflow-menu version row, the layout-mounted `MajorUpdateConfirmDialog` + `MajorUpdateConfirmProvider`, and major-update interception across all 4 UI update triggers (`UpdateChip`, overflow-menu row, palette `HexoKit: Update Now`, check-updates toast `"Update Now"`).
- `hexokit/api-and-sockets`: (modify) Document the additive `allowMajor` boolean on `POST /api/update`, the `409 Conflict` refusal when HexoKit has a pending major increase without `allowMajor: true`, and forwarding `--allow-major` to `shll update` when `allowMajor: true`.

## Impact

- **Backend**:
  - `app/backend/internal/updatecheck/updatecheck.go` & `updatecheck_test.go`
  - `app/backend/api/update.go` & `update_test.go`
- **Frontend**:
  - `app/frontend/src/lib/palette/update.ts` & `update.test.ts`
  - `app/frontend/src/api/client.ts` & `client.test.ts`
  - `app/frontend/src/contexts/session-context.tsx`
  - `app/frontend/src/contexts/major-update-context.tsx` *(new)*
  - `app/frontend/src/components/major-update-dialog.tsx` & `major-update-dialog.test.tsx` *(new)*
  - `app/frontend/src/app.tsx` (mount `MajorUpdateConfirmProvider` + `<MajorUpdateConfirmDialog>` once in `AppLayoutContent`)
  - `app/frontend/src/hooks/use-update-click.ts` & `use-update-click.test.tsx`
  - `app/frontend/src/hooks/use-update-check.ts` & `use-update-check.test.tsx`
  - `app/frontend/src/hooks/use-global-palette-actions.ts`
  - `app/frontend/src/components/top-bar.tsx` & `top-bar.update-chip.test.tsx`
  - `app/frontend/src/components/top-bar-overflow-menu.tsx`
- **E2E & Demo**:
  - `app/frontend/tests/e2e/major-update-confirm.spec.ts` *(new)*
  - `app/frontend/tests/demo/major-update-confirm.demo.ts` *(new)*
- **API compatibility**: 100% backward-compatible additive JSON field (`allowMajor?: boolean` on `POST /api/update`); zero new SSE fields; minor/patch update flows and `shll update` argv remain unchanged when `allowMajor` is false/omitted.

## Open Questions

None — all requirements, copy, API contracts, and architectural boundaries are fully specified in the H3.5 brief and grounded in existing codebase conventions.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope strictly to H3.5 (major-update confirmation modal, amber chip/menu styling, `POST /api/update` `allowMajor` gate & `--allow-major` forwarding to `shll update`); do not touch `xk update` CLI flags or `tmux >= 3.8` floor (deferred to H4) | Explicitly required by user prompt and H3.5 brief in `fab/plans/sahil/26-12-16-fast-host-link-and-direct-install.md` (H3.5 ships as `v3.44.0` before `v4.0.0`) | S:95 R:95 A:95 D:95 |
| 2 | Certain | On the `shll`-absent `handleSelfUpdate` fallback path, enforce the `allowMajor` 409 gate before spawning, and when `allowMajor: true` spawn `[selfPath, "update"]` without `--allow-major` | `app/backend/cmd/xk/upgrade.go` does not define `--allow-major` until H4; passing an unknown Cobra flag in H3.5 would break self-update; plan brief explicitly permits proceeding on confirmed self-update | S:90 R:90 A:95 D:90 |
| 3 | Certain | When `allowMajor` is `false` on `POST /api/update`, omit `--allow-major` from `shll update` argv, and only trigger the 409 major gate when HexoKit is actually in the update scope (`force: true` or HexoKit in `Snapshot().Matched`) | Keeps minor/patch updates compatible with pre-S1 `shll` binaries and prevents blocking unrelated sibling-only scoped updates | S:90 R:90 A:95 D:90 |
| 4 | Certain | Mount `MajorUpdateConfirmDialog` once in `AppLayoutContent` behind `MajorUpdateConfirmProvider`, built on the shared `<Dialog>` primitive (which owns `useFocusTrap` and `useOccludes("modal", true)` — the codebase's overlay-presence hook) | Mirrors existing `GuiRestartRequestProvider` / `GuiOffRequestProvider` pattern in `app/frontend/src/app.tsx` and guarantees native web-tile occlusion, Escape dismissal, and initial focus on `Cancel` | S:90 R:90 A:95 D:90 |
| 5 | Certain | Match the amber warning treatment (`text-signal-yellow` / `bg-signal-yellow` + `(major)` / `· major` label + session-cycling aria-label) on the overflow-menu version-row update surface and attention dot when `isMajorUpdate` is true | Keeps top-bar `UpdateChip` and its overflow-menu twin visually consistent across desktop and mobile viewports (no bar↔menu drift) | S:80 R:90 A:85 D:85 |
| 6 | Certain | Check `findMajorHexokitUpdate(relevant) ?? majorHexokitUpdate` in `useUpdateCheck`'s toast `"Update Now"` handler and `findMajorHexokitUpdate(tools) ?? findMajorHexokitUpdate(ambientTools)` in `useUpdateNotification()` | Ensures all 4 UI entry points intercept a major HexoKit update even when an ambient sibling update holds feed precedence or after chip dismissal | S:85 R:90 A:95 D:90 |
| 7 | Certain | Use `controlClass({ variant: "confirm" })` for `Cancel` (first focusable) and `controlClass({ variant: "confirm", danger: true })` for `Cycle sessions & update to v{latest}` inside `<Dialog>` | Matches HexoKit's shared `Control` primitive vocabulary (`app/frontend/src/components/control.tsx`) for destructive confirmation pairs | S:85 R:95 A:95 D:90 |
| 8 | Certain | Fail closed if `MajorUpdateConfirmProvider` is absent when `majorHexokitUpdate !== null` (never invoke `allowMajor: true` unconfirmed), while leaving non-major update paths unchanged for isolated hook/component tests | Prevents accidental unconfirmed major upgrades while keeping existing non-major unit tests unaffected | S:85 R:90 A:95 D:90 |

8 assumptions (8 certain, 0 confident, 0 tentative, 0 unresolved).
