# Plan: Mid-Conversation Agent Switching Launcher UI (H2)

**Change**: 261216-w1sa-agent-switch-launcher-ui
**Intake**: `intake.md`

## Requirements

### API Client & Cached Gig Data

#### R1: Gig Preset Session Metadata & CLI Capabilities
The frontend API client (`app/frontend/src/api/client.ts`) and machine preset cache (`app/frontend/src/lib/agent-presets.ts`, `app/frontend/src/hooks/use-machine-agent-preset-info.ts`) SHALL decode and cache each preset's resolved `session: { cli, model, effort }` triple and each CLI's `can: { fork, export, import }` capability flags from `GET /api/gig/presets`.

- **GIVEN** `GET /api/gig/presets` returns `{ installed: true, presets: [...], clis: [...], machine_default: "..." }` with `session` on presets and `fork`/`export`/`import` on `clis[].can`
- **WHEN** `loadMachineAgentPresetInfo()` or `useMachineAgentPresetInfo()` resolves
- **THEN** the returned `MachineAgentPresetInfo` includes `presets` with `session` intact, `clis` with full `can` capabilities, and `machineDefault`
- **AND** subsequent reads within the 30 s cache TTL reuse the cached promise with zero extra network calls

#### R2: Fork API Client Preset Parameter & Switch Receipt
`forkWindow()` in `app/frontend/src/api/client.ts` SHALL accept an optional `agentPreset?: string` parameter, serialize it as the `agent_preset` query parameter when non-empty, and type the JSON response with optional `worktreePath`, `mode` (`"fork" | "native" | "canonical" | "prompt"`), and `targetCli` fields.

- **GIVEN** a caller invokes `forkWindow("work", "@7", "worktree", true, "codex")`
- **WHEN** the HTTP `POST` request is sent
- **THEN** the URL is `/api/windows/%407/fork?where=worktree&detached=true&agent_preset=codex&server=work` (with server query appended via `withServer`)
- **AND** when `agentPreset` is omitted or empty, `agent_preset` is omitted from the query string
- **AND** the returned promise resolves with `{ server, session, window, windowId, worktreePath?, mode?, targetCli? }`

### Pure Launcher Preset MRU Store

#### R3: Persistent 3-Slot Launcher Preset MRU
The MRU module (`app/frontend/src/lib/launcher-preset-mru.ts`) SHALL persist up to 3 recently used preset names under `localStorage` key `hexokit-launcher-preset-mru`, filter out deleted/unknown names against the live preset list, seed up to 3 diverse presets on first use, and promote selected presets to index `0`.

- **GIVEN** `localStorage["hexokit-launcher-preset-mru"]` is absent, empty, or contains only deleted preset names
- **WHEN** `resolvePresetMru(stored, presets, inheritedName)` runs against a live preset list
- **THEN** it returns up to 3 preset names from `presets`, preferring presets with distinct `session.cli` values different from the inherited preset's CLI (excluding `inheritedName` first), filling remaining slots from remaining presets if fewer than 3 distinct non-inherited CLIs exist
- **AND** when `promotePresetMru(current, name)` runs, `name` moves to index `0`, duplicates are removed, and length is capped at 3
- **AND** malformed JSON or unavailable `localStorage` degrades gracefully to `[]` without throwing

### Pure Tab Launcher Model

#### R4: Widened Row 2 Capability Gate & Transfer Fidelity Resolution
`app/frontend/src/lib/tab-launcher.ts` SHALL widen Row 2 (`fork-here`, `fork-wt`) availability using `canExport` and `selectedPreset`, resolve transfer fidelity (`native` | `canonical` | `prompt` | `null`), and derive dynamic option titles, subtitles, and Row 2 badges.

- **GIVEN** a window with `agentProvider: "agy"`, `canFork: false`, `canExport: true`
- **WHEN** `disabledReasonForOption` evaluates `fork-here` with `selectedPreset: null` (`Auto`) or `selectedPreset: codexPreset`
- **THEN** it returns `null` (enabled) in both cases
- **AND** when a window has `agentProvider: "gemini"`, `canFork: false`, `canExport: false`, `Auto` returns `"gemini cannot fork"` and an explicit preset returns `"gemini cannot export"`
- **AND** when a window has `agentProvider: "claude"`, `canFork: true`, `canExport: false`, `Auto` is enabled while an explicit preset returns `"claude cannot export"`
- **AND** when `resolveTransferMode(srcCli, targetCli, cliCaps)` runs: same CLI with `target.canImport` returns `"native"`, cross-CLI with `target.canImport` returns `"canonical"`, target without `canImport` returns `"prompt"`, and non-exportable source or unknown target returns `null`
- **AND** `titleForOption` / `subtitleForOption` / `badgeForOption` render `"Start <preset>"` on Row 1 when a preset is chosen, `"Fork <src> chat"` on Row 2 under `Auto`, `"Fork → <preset>"` for same-CLI explicit preset, and `"Switch → <preset>"` with fidelity badge for cross-CLI explicit preset

### TabLauncherOverlay Variant A2 UI

#### R5: A2 Preset Strip, Resolved Subline & Searchable Popover
`TabLauncherOverlay` (`app/frontend/src/components/tab-launcher-overlay.tsx`) SHALL render the Variant A2 preset bar between the overlay header and the 2×3 matrix whenever `presets.length > 0`, and omit it cleanly when gig is absent or returns no presets.

- **GIVEN** `TabLauncherOverlay` blooms (`⌘T` or `⌘D` hold / `openBloomed`) with a non-empty `presets` array
- **WHEN** the dialog renders
- **THEN** it resets selection to `Auto` (`null`) and shows `[● Auto]`, up to 3 MRU chips using `CliIcon` from `app/frontend/src/components/cli-icons.tsx`, and `[All N ▾ P]` toggle button
- **AND** a resolved subline below the chip row displays `session: <cli> · <model> · <effort>` (or `inherited: <name> (...)` under `Auto`) on the left and the transfer fidelity badge (or `fresh agent only` when no active agent) on the right
- **AND** pressing `P` or clicking `All N ▾` opens an anchored searchable popover with an auto-focused filter input matching preset name, CLI, or model, grouped as `Auto (inherited / same CLI)`, `Custom`, `Repo` (if present), and `Built-in`
- **AND** when `presets` is absent or empty, no preset bar is rendered and existing overlay layout and footer hints remain intact

#### R6: Layered Keyboard Interaction Inside TabLauncherOverlay
`TabLauncherOverlay` SHALL support `[` / `]` preset cycling, `P` popover open, and two-layer `Escape` handling while preventing popover keystrokes from triggering matrix actions.

- **GIVEN** `TabLauncherOverlay` is bloomed with presets present and the popover is closed
- **WHEN** the user presses `[` or `]`
- **THEN** `selectedPreset` cycles across `[null, ...presets]` (wrapping), displays the active preset visibly in the chip strip without mutating `localStorage` MRU until explicit click/popover-pick/launch, and clamps matrix focus if the focused Row 2 cell becomes disabled
- **WHEN** the user presses `P` (without Cmd/Ctrl/Alt)
- **THEN** the searchable popover opens and focuses the search input
- **WHEN** the popover is open and the user types digits `1`–`6`, `[`, `]`, `Tab`, or arrow keys
- **THEN** matrix hotkeys and destination toggle are suppressed; `↑`/`↓` navigate popover items, `Enter` picks the highlighted item (promoting non-null presets to MRU and returning focus to the dialog card), and `Escape` closes the popover without dismissing `TabLauncherOverlay`
- **WHEN** the popover is closed and the user presses `1`–`6` or `Enter`
- **THEN** `onLaunch(actionId, destination, selectedPresetName ?? undefined)` fires and promotes any selected preset to MRU

### Launch Wiring, Command Palette & Sidebar Parity

#### R7: `⌘T` / `⌘D` Launch Wiring & `useForkWindow` Preset Support
`app/frontend/src/app.tsx` and `app/frontend/src/hooks/use-fork-window.ts` SHALL wire the selected preset through Row 1 (`spawnRiff`) and Row 2 (`useForkWindow` / `forkWindow`) for both `tab` and `split` destinations, leaving Row 0 terminals unaffected and leaving the source pane untouched.

- **GIVEN** a user selects preset `codex` in `TabLauncherOverlay` and triggers `agent-here` (`2`) or `agent-wt` (`5`)
- **WHEN** `executeTabLauncherAction` executes for `tab` or `split`
- **THEN** `spawnRiff` receives `agentPreset: "codex"` (and `detached: true` for `split`)
- **GIVEN** a user selects preset `codex` and triggers `fork-here` (`3`) or `fork-wt` (`6`)
- **WHEN** `executeTabLauncherAction` executes for `tab` or `split`
- **THEN** `forkWindow` receives `"codex"` as `agentPreset` (with `detached: true` for `split`), the `tab` path creates a placeholder ghost row named `<source>-codex`, and a successful switch toasts `Switched to codex (<mode>)`
- **AND** Row 0 (`term-here`, `term-wt`) ignores `agentPreset`

#### R8: Command Palette Switch Actions & Widened Fork Gate
`app/frontend/src/components/sidebar/row-flyout-card.tsx` and `app/frontend/src/lib/palette/fork.ts` (wired in `app/frontend/src/app.tsx`) SHALL widen `canForkWindow` to `agentCanFork === true || agentCanExport === true` and expose `Tab: Switch Agent…` and `Tab: Switch Agent in New Worktree…` `subList` palette actions whenever `agentCanExport === true` and presets are available (Constitution V).

- **GIVEN** a window with `agentCanFork: false` and `agentCanExport: true` (e.g. `agy`, `copilot`, `opencode`, `kimi`)
- **WHEN** `canForkWindow(win)` is evaluated
- **THEN** it returns `true`, enabling the sidebar flyout fork rows, `+ Tab` caret menu fork rows, and `⌘K` `Tab: Fork` / `Tab: Fork in New Worktree`
- **GIVEN** a non-daemon window with `agentCanExport: true` and non-empty gig presets
- **WHEN** the command palette (`⌘K`) builds window actions
- **THEN** it includes `Tab: Switch Agent…` (`id: "switch-agent-window"`) and `Tab: Switch Agent in New Worktree…` (`id: "switch-agent-window-worktree"`), each opening a `subList` of presets showing `<cli> · <model> · <effort>` and transfer mode, and picking a preset invokes `handleForkWindow(server, windowId, where, preset.name)`
- **AND** when `agentCanExport` is falsy or no presets exist, both switch actions are omitted

### Verification, E2E & PR Evidence

#### R9: Unit Tests, Playwright E2E Spec & `just demo` PR Evidence
The change SHALL ship colocated Vitest unit tests, a Playwright E2E spec with `Proves:` / `Steps:` JSDoc comments (Constitution § Test Intent Comments), and a `just demo` spec covering desktop and mobile viewports (Constitution § PR Evidence), passing `just lint`, `just test`, and `just build`.

- **GIVEN** the H2 implementation is complete
- **WHEN** `just lint`, `just test-frontend`, `just test-e2e`, `just build`, and `just demo cmd-t-agent-switch --before` run
- **THEN** all unit tests, Playwright E2E tests (`app/frontend/tests/e2e/cmd-t-agent-switch.spec.ts`), and production build pass cleanly
- **AND** `app/frontend/tests/demo/cmd-t-agent-switch.demo.ts` produces Before/After desktop (1280×800) and mobile (375×812) recordings on the throwaway rig

### Non-Goals

- Backend Go changes or `gig` CLI changes — H1 (`261216-x2bp-agent-switch-backend`) and `G1`/`RG` already shipped all server/CLI contracts.
- Bare CLI targets without a preset — target vocabulary is strictly gig presets per plan Decisions.
- In-place pane replacement — switching is 100% additive (new tab or split pane), never killing the source pane.

### Design Decisions

#### Option A2 MRU Chip Strip + Searchable Popover in TabLauncherOverlay
**Decision**: Render `[● Auto]`, up to 3 MRU preset chips, `[All N ▾ P]` searchable popover, and a resolved session/fidelity subline inside `TabLauncherOverlay` above the 2×3 matrix.
**Why**: Preserves 2×3 muscle memory and instant `1`–`6` hotkeys while giving 1-click access to daily presets and scaling cleanly to 12+ presets without wrapping.
**Rejected**: Option A1 (compact single pill — requires 2 clicks for every non-adjacent switch) and Option A3 (wrapped chip grid — wraps to 3–4 rows at 12 presets and overshadows the action matrix).
*Introduced by*: 261216-w1sa-agent-switch-launcher-ui

#### Lazy MRU Persistence on `[` / `]` Cycling
**Decision**: Cycling presets with `[` / `]` displays the active preset in the chip strip without writing to `localStorage` (`hexokit-launcher-preset-mru`); MRU persistence triggers only on explicit chip click, popover selection, or launch.
**Why**: Prevents stepping through 12+ presets with `[` / `]` from evicting the user's actual frequently used presets from the 3-slot MRU.
**Rejected**: Promoting every intermediate `[` / `]` step into `localStorage`, which would overwrite all 3 MRU slots during a single browse pass.
*Introduced by*: 261216-w1sa-agent-switch-launcher-ui

## Tasks

### Phase 1: Setup & API / Cache Layer

- [x] T001 Extend `GigPresetRow`, `FabAgentPreset`, `GigCli["can"]`, `ForkWindowResult`, and `forkWindow(..., agentPreset?)` in `app/frontend/src/api/client.ts` and update tests/fixtures in `app/frontend/src/api/client.test.ts`, `app/frontend/src/test-utils/gig-fixtures.ts`, and `app/frontend/tests/e2e/_gig-stub.ts` <!-- R1 --> <!-- R2 -->
- [x] T002 Extend `MachineAgentPresetInfo` and `loadMachineAgentPresetInfo()` in `app/frontend/src/lib/agent-presets.ts` to preserve `session` on presets and include `clis`, update `app/frontend/src/lib/agent-presets.test.ts`, and verify `app/frontend/src/hooks/use-machine-agent-preset-info.ts` exposes `{ presets, clis, machineDefault }` <!-- R1 -->

### Phase 2: Core Pure Models

- [x] T003 [P] Create pure MRU store `app/frontend/src/lib/launcher-preset-mru.ts` (`hexokit-launcher-preset-mru`, max 3, stale filtering, diverse-CLI seeding, promotion) with unit tests in `app/frontend/src/lib/launcher-preset-mru.test.ts` <!-- R3 -->
- [x] T004 [P] Extend `app/frontend/src/lib/tab-launcher.ts` with `canExport`, `selectedPreset`, `inheritedPreset`, `cliCaps`, `buildCliCapsMap`, `resolveTransferMode`, widened `disabledReasonForOption`, `shortModelName`, `formatPresetSession`, `titleForOption`, `subtitleForOption`, and `badgeForOption`, plus comprehensive unit tests in `app/frontend/src/lib/tab-launcher.test.ts` <!-- R4 -->

### Phase 3: UI Components, Launch Wiring & Command Palette

- [x] T005 Implement Variant A2 preset strip (`[● Auto]`, up to 3 MRU chips using `CliIcon`, `[All N ▾ P]` searchable popover with Custom/Repo/Built-in grouping, resolved session/fidelity subline, `[`/`]` cycling, `P` open, two-layer `Esc`, matrix hotkey suppression while popover open, graceful no-gig omission) in `app/frontend/src/components/tab-launcher-overlay.tsx` and update unit tests in `app/frontend/src/components/tab-launcher-overlay.test.tsx` <!-- R5 --> <!-- R6 -->
- [x] T006 Update `useForkWindow` in `app/frontend/src/hooks/use-fork-window.ts` (and `app/frontend/src/hooks/use-fork-window.test.tsx`) to accept optional `agentPreset`, name ghost rows `<source>-<preset>`, and toast switch fidelity mode; widen `canForkWindow` in `app/frontend/src/components/sidebar/row-flyout-card.tsx` (and `app/frontend/src/components/sidebar/row-flyout-card.test.tsx`) to `agentCanFork === true || agentCanExport === true` <!-- R7 --> <!-- R8 -->
- [x] T007 Add `buildSwitchAgentActions` (`Tab: Switch Agent…` and `Tab: Switch Agent in New Worktree…` `subList` actions) in `app/frontend/src/lib/palette/fork.ts` (and `app/frontend/src/lib/palette/fork.test.ts`), and wire cached `useMachineAgentPresetInfo()`, resolved `inheritedPresetName`, `canExport`, `executeTabLauncherAction(..., agentPreset?)`, and `buildSwitchAgentActions` in `app/frontend/src/app.tsx` (and `app/frontend/src/app.test.tsx`) <!-- R7 --> <!-- R8 -->

### Phase 4: E2E, Demo Evidence & Verification Gates

- [x] T008 Add Playwright E2E spec `app/frontend/tests/e2e/cmd-t-agent-switch.spec.ts` (with file-header and per-`test()` `Proves:` / `Steps:` JSDoc comments) verifying `⌘T`/`⌘D` A2 preset strip, `P` popover search & `Esc` layering, MRU persistence across re-open, `claude` → `codex` switch, Row 1 preset launch, `agy` widened Row 2 gate, and `⌘K` `Tab: Switch Agent…` <!-- R9 -->
- [x] T009 Add PR-evidence demo spec `app/frontend/tests/demo/cmd-t-agent-switch.demo.ts` exercising desktop (1280×800 `⌘T`/`⌘D` A2 preset strip, `P` search, switch launch, `⌘K`) and mobile (375×812 `⌘K` `Tab: Switch Agent…` + widened flyout fork) <!-- R9 -->
- [x] T010 Run verification gates (`just lint`, `just test-frontend`, `just test-e2e "cmd-t-agent-switch"`, `just test-e2e "tab-launcher"`, `just build`) and fix any regressions or type issues <!-- R9 -->

## Execution Order

- T001 blocks T002, T004, T005, T006, T007
- T003 and T004 are parallelizable after T001
- T003 + T004 block T005
- T002 + T005 + T006 block T007
- T007 blocks T008, T009, T010

## Acceptance

### Functional Completeness

- [x] A-001 R1: `GigPresetRow`, `FabAgentPreset`, `GigCli["can"]`, and `loadMachineAgentPresetInfo()` decode and cache preset `session: { cli, model, effort }` and CLI `can: { fork, export, import }` from `GET /api/gig/presets`
- [x] A-002 R2: `forkWindow()` sends `agent_preset` when provided, omits it when empty/absent, and types `worktreePath`, `mode`, and `targetCli` on the response
- [x] A-003 R3: `launcher-preset-mru.ts` persists up to 3 preset names under `hexokit-launcher-preset-mru`, filters deleted names, seeds up to 3 diverse non-inherited CLIs on first use, and promotes picked/launched presets to index 0
- [x] A-004 R4: `tab-launcher.ts` widens Row 2 availability for `canExport`, resolves `native` / `canonical` / `prompt` / `null` transfer fidelity, and computes dynamic Row 1 & Row 2 titles, subtitles, and badges
- [x] A-005 R5: `TabLauncherOverlay` renders Variant A2 (`[● Auto]`, up to 3 MRU `CliIcon` chips, `[All N ▾ P]` searchable grouped popover, resolved session/fidelity subline) when presets exist and omits it cleanly when gig is absent
- [x] A-006 R6: `TabLauncherOverlay` supports `[`/`]` cycling, `P` popover open, popover search/navigation (`↑`/`↓`/`Enter`), two-layer `Esc` (closes popover without dismissing overlay), and suppresses matrix hotkeys while popover is open
- [x] A-007 R7: `executeTabLauncherAction` and `useForkWindow` forward `agentPreset` to `spawnRiff` (Row 1) and `forkWindow` (Row 2) for both `tab` and `split`, ignore it on Row 0, name switch ghosts `<source>-<preset>`, and toast returned transfer mode
- [x] A-008 R8: `canForkWindow` accepts `agentCanFork || agentCanExport`, and `⌘K` registers `Tab: Switch Agent…` and `Tab: Switch Agent in New Worktree…` `subList` actions gated on `agentCanExport` and available presets

### Behavioral Correctness

- [x] A-009 R4: Non-native-fork exportable agents (`agy`, `copilot`, `opencode`, `kimi`) have Row 2 enabled under both `Auto` and explicit preset selection, while non-exportable agents (`gemini`) report `<provider> cannot export` on explicit preset selection and `<provider> cannot fork` under `Auto`
- [x] A-010 R6: Pressing `1`–`6`, `[`, `]`, or `Tab` while the preset search popover is open never launches a matrix option or toggles Tab/Split, and pressing `Esc` closes only the popover while returning focus to the launcher dialog
- [x] A-011 R7: Switching from `⌘T` / `⌘D` is strictly additive (opens a new tab or split via `forkWindow`, never killing the active pane) and resets preset selection to `Auto` on subsequent launcher opens while preserving MRU chip order

### Scenario Coverage

- [x] A-012 R9: Colocated Vitest unit tests cover `client.ts`, `agent-presets.ts`, `launcher-preset-mru.ts`, `tab-launcher.ts`, `tab-launcher-overlay.tsx`, `use-fork-window.ts`, `palette/fork.ts`, `row-flyout-card.tsx`, and `app.tsx`
- [x] A-013 R9: Playwright E2E spec `app/frontend/tests/e2e/cmd-t-agent-switch.spec.ts` passes with `Proves:` and `Steps:` JSDoc comments on every `test()` and a file-header setup comment
- [x] A-014 R9: Demo spec `app/frontend/tests/demo/cmd-t-agent-switch.demo.ts` runs on desktop and mobile viewports via `just demo` without errors, and `just lint`, `just test-frontend`, `just test-e2e`, and `just build` pass

### Edge Cases & Error Handling

- [x] A-015 R3: Corrupt JSON, non-array values, or throwing `localStorage` in `launcher-preset-mru.ts` fall back safely without throwing
- [x] A-016 R5: When `presets` is empty/undefined (gig absent), `TabLauncherOverlay` omits the A2 bar cleanly and preserves existing `1`–`6`, arrow, `Tab`, and `Esc` behavior
- [x] A-017 R6: Cycling via `[`/`]` to a preset that disables the currently selected Row 2 cell (e.g. `canFork: true, canExport: false`) clamps matrix selection to a valid enabled cell

### Code Quality

- [x] A-018 Pattern consistency: New code follows existing TypeScript/React/Tailwind patterns, uses type narrowing over `as` assertions, and reuses `CliIcon`, `loadMachineAgentPresetInfo`, `resolveAgentPreset`, and `PaletteAction.subList` without duplication
- [x] A-019 Focused functions & clean comments: Helper functions stay focused (no unnecessary god functions), magic strings/keys use named constants, and comments state invariants/contracts rather than narrating lines or citing change IDs
- [x] A-020 Keyboard-first & no polling: Every launcher and switch action is reachable via keyboard (`⌘T`/`⌘D` and `⌘K`), and preset metadata uses the existing cached fetch with no polling interval

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/frontend/src/hooks/use-machine-agent-presets.ts` (`useMachineAgentPresets`) — `AppShell` (`app.tsx`) migrated to `useMachineAgentPresetInfo()`, leaving only one caller (`app/frontend/src/hooks/use-global-palette-actions.ts:265`) that could read `useMachineAgentPresetInfo()?.presets !== undefined` directly.

## Deferred Findings

- should-fix — `app/frontend/src/components/tab-launcher-overlay.tsx:651-658` — When `selectedPreset` is non-null and the window's `canExport` prop is `false` (e.g. a fresh `claude` pane with no transcript on disk yet while `cliCaps.get("claude").canExport` is `true`), Row 2 is disabled (`claude cannot export`) but the resolved subline still renders `<TransferBadge>` because `subTransferMode` checks `cliCaps` without gating on the window-level `canExport` flag.
- should-fix — `app/frontend/tests/e2e/cmd-t-agent-switch.spec.ts:226-391` — Per-test `Steps:` JSDoc comments in tests 1–4 mention `Spoof macOS platform` and `Hold ⌘T` / `hold ⌘D`, whereas the test bodies do not spoof the platform and instead open the launcher via `Tab: New Tab Launcher` (palette) and `Shift+Ctrl+D` hold (`bloomLauncher`); similarly `app/frontend/tests/demo/cmd-t-agent-switch.demo.ts:110` says `hold ⌘T` where the body holds `Shift+Ctrl+D` and presses `Tab`. Update the `Steps:` descriptions to mirror the actual test bodies per Constitution § Test Intent Comments.
- should-fix — `app/frontend/src/components/tab-launcher-overlay.tsx:136-1199` — `TabLauncherOverlay` grew to ~1,060 lines with the Variant A2 preset strip, resolved subline, and searchable popover inlined; extracting `LauncherPresetBar` / `LauncherPresetPopover` subcomponents would keep the overlay component focused.
- should-fix — `docs/memory/hexokit/ui/lenses-and-layout.md:318-327` — Hydrate cross-reference: `TabLauncherOverlay` and `lib/tab-launcher.ts` are documented in `ui/lenses-and-layout.md` (not only `ui/dialogs-and-state.md`), and `canForkWindow`'s `agentCanFork === true` gate is also documented in `docs/memory/hexokit/ui/status-signals.md:148,391` (not only `ui/sidebar.md` and `ui/keyboard-and-palette.md`); update both during hydrate.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use Variant A2 (`[● Auto]` + up to 3 MRU chips + `[All N ▾ P]` searchable popover + resolved session/fidelity subline) inside `TabLauncherOverlay` | Explicitly locked in plan Decisions table and `docs/wiki/cmd-t-agent-switch-studies.html` | S:95 R:85 A:95 D:95 |
| 2 | Certain | Place the pure MRU store in `app/frontend/src/lib/launcher-preset-mru.ts` rather than bloating `tab-launcher.ts` | Keeps `tab-launcher.ts` focused on layout/matrix logic and mirrors single-purpose `lib/*-store.ts` modules | S:80 R:95 A:90 D:85 |
| 3 | Confident | Display an active preset outside the top-3 MRU in the chip strip while cycling with `[` / `]` without writing `localStorage` until click/popover-pick/launch | Keeps the active preset visibly highlighted without thrashing the 3-slot MRU during keyboard browsing | S:65 R:85 A:80 D:70 |
| 4 | Certain | Include `Repo` preset group alongside `Custom` and `Built-in` in the searchable popover (omitted when empty) | Matches `agent-presets.ts` `presetGroup()` taxonomy so repo-scoped presets never silently disappear | S:85 R:95 A:90 D:90 |

4 assumptions (3 certain, 1 confident, 0 tentative).
