# Plan: Lobe CLI Icons & 4-State Presence Pip (StatusDot Simplification)

**Change**: 261212-j876-lobe-cli-icons-four-state-pip
**Intake**: `intake.md`

## Requirements

### UI: Inbuilt Lobe CLI Icons & Terminal Fallback

#### R1: Inbuilt `@lobehub/icons` CLI & Terminal Glyph Resolution
`StatusDot` MUST render an inbuilt vector icon representing the window's active agent CLI using official `@lobehub/icons-static-svg` geometry (`claude`, `codex`, `pi`, `gemini`, `copilot`, `kimi`, `opencode`, `agy`, `amp`, `goose`, `kilocode`, `qwen`, `cursor`), a generic `agent` icon when an unknown custom `gig` CLI is active, or the `terminal` (`>_`) icon when no agent is running.

- **GIVEN** a window with `agentProvider` set to a known CLI (e.g., `"claude"`, `"codex"`, `"pi"`, `"gemini"`, `"copilot"`, `"kimi"`, `"opencode"`, `"agy"`) or a pane command matching a known CLI binary/comm name
- **WHEN** `resolveWindowCli(win)` and `<StatusDot win={win} />` evaluate the window
- **THEN** `StatusDot` renders the corresponding `@lobehub/icons` SVG glyph (`data-testid="status-cli-icon"`, `data-cli="<cli>"`)
- **AND** when `agentProvider` names a custom unknown CLI (or `agentState` is non-empty with no matched CLI name), it renders the generic `"agent"` fallback icon
- **AND** when no agent is running on the window, it renders the `"terminal"` (`>_`) icon

### UI: 4-State Bottom-Right Presence Pip Model

#### R2: 4-State Presence Pip Vocabulary (`none` · `working` · `waiting` · `unread`) and Retirement of `failed` & Fab Stage Dot Hues
`statusDotState(win, opts)` and `<StatusDot />` SHALL encode live window status using a 4-state model (`"none" | "working" | "waiting" | "unread"`), rendering no pip for `"none"` and a `6px` bottom-right corner pip for the three active/attention states (`working` → `bg-signal-blue`, `waiting` → `bg-signal-yellow` with `.rk-waiting-halo`, `unread` → `bg-accent-green`), and MUST retire the `failed` red-center/bullseye dot overlay and Fab stage hues (`building`/`prReady`) from the dot.

- **GIVEN** a window at rest with no unread completion (`agentState === "idle"` or plain terminal `activity === "idle"`, `unread: false`)
- **WHEN** `<StatusDot win={win} />` renders
- **THEN** `state.status` is `"none"` and `StatusDot` renders ONLY the CLI/Terminal icon with no `[data-testid="status-pip"]` element
- **GIVEN** a window that is working (`agentState === "active"` for an agent window, or `activity === "active"` for a plain terminal window)
- **WHEN** `<StatusDot win={win} />` renders
- **THEN** `state.status` is `"working"` and `StatusDot` renders the CLI/Terminal icon plus a bottom-right corner pip with `bg-signal-blue`
- **GIVEN** a window with `agentState === "waiting"` (regardless of `fabChange` or `fabDisplayState`)
- **WHEN** `<StatusDot win={win} />` renders
- **THEN** `state.status` is `"waiting"`, `state.waiting` is `true`, and `StatusDot` renders the CLI icon plus a bottom-right corner pip with `bg-signal-yellow` and the `.rk-waiting-halo` pulsing ring (which degrades to a static 2px yellow ring under `prefers-reduced-motion: reduce`)
- **GIVEN** a window with `fabDisplayState === "failed"` or `fabChange` set
- **WHEN** `<StatusDot win={win} />` renders
- **THEN** no red center, 9px bullseye, or Fab stage color is rendered on the dot (PR failure remains on the right-edge PR glyph)

#### R3: Completed & Unread State Tracking and Read-Clearing on Selection
When a non-selected window's agent transitions from `"active"` or `"waiting"` to `"idle"`, the per-viewer unread store (`tab-unread.ts`, persisted to `localStorage` under `hexokit-unread-tabs`) MUST mark that window as `unread` (`status: "unread"`, rendering a `bg-accent-green` bottom-right pip), and selecting/viewing the window MUST clear its unread state back to `"none"`.

- **GIVEN** a non-selected window whose `agentState` transitions from `"active"` to `"idle"`
- **WHEN** the session update is observed
- **THEN** the window is marked unread (`useWindowUnread` returns `true`, `statusDotState` returns `status: "unread"`, and `<StatusDot />` renders a `bg-accent-green` bottom-right pip)
- **WHEN** the user selects/clicks that window row (or the window becomes the selected active window)
- **THEN** `markWindowRead` clears the unread state and `<StatusDot />` returns to `status: "none"` (icon only, no pip)

#### R4: Compositional Accessible Label & Watched Underbar Preservation
`dotLabel(win, state, watched?)` MUST compose the accessible `aria-label` from the resolved CLI/terminal identity, the 4-state status word (`"idle"`, `"working"`, `"waiting [<dur>]"`, `"completed (unread)"`), and the optional `" — watched"` / `" — watched (operator stale)"` suffix, while preserving the `1px` neutral watched underbar (`data-testid="status-dot-watched-bar"`).

- **GIVEN** a window with CLI `"claude"`, `agentState: "waiting"`, `agentIdleDuration: "3m"`, and `watched: { stale: false }`
- **WHEN** `dotLabel` and `<StatusDot />` evaluate the window
- **THEN** `aria-label` is `"claude — waiting 3m — watched"` and `[data-testid="status-dot-watched-bar"]` renders beneath the icon

### Non-Goals

- Modifying the right-edge PR glyph (`prOwnsGlyph`, `prGlyphColor`, `prGlyphIcon`, or `+N` multi-PR count) — remote PR state remains on the right-edge glyph.
- Modifying the `fab`, `pr`, `agt`, `ctx`, `out`, or `opr` register lines in the PANE panel, row flyout card, or status bar.

### Design Decisions

#### Option C: Lobe CLI Icon + 4-State Bottom-Right Presence Pip
**Decision**: Replace the standalone 7px `StatusDot` circle with a `15px` CLI/Terminal icon carrying an optional `6px` bottom-right corner status pip (`none` = no pip, `working` = solid blue pip, `waiting` = pulsating yellow pip, `unread` = solid green pip that clears to `none` when read).
**Why**: Now that HexoKit tracks agent CLI identity, showing the CLI icon directly answers what is running in the tab without spending a dot hue on "ad-hoc agent vs plain shell". Evicting Fab stage hues and `failed` red-center from the dot (already covered by the PR glyph and register surfaces) collapses the status indicator from 24+ states to 4 intuitive presence states, leaving resting/read tabs completely free of dot clutter while adding the missing "completed in background & unread" signal.
**Rejected**: Keeping a separate 7px dot beside a 13px CLI icon (costs ~18px of horizontal tab-name budget); coloring the CLI stroke itself without a pip (poor colorblind/silhouette contrast between idle and working on thin icons).
*Introduced by*: 261212-j876-lobe-cli-icons-four-state-pip

### Deprecated Requirements

#### StatusDot 4-Hue Journey & Failed Red-Center / Bullseye Overlay
**Reason**: Retired to reduce cognitive load; PR failure is already shown by the right-edge PR glyph (`prGlyphColor`) and workflow/CLI identity is now shown by the CLI icon and register surfaces.
**Migration**: Replaced by `CliIcon` + the 4-state presence pip (`none`, `working`, `waiting`, `unread`) in `status-dot.tsx` and `pr-status-model.ts`.

## Tasks

### Phase 1: Setup

- [x] T001 Create `app/frontend/src/components/cli-icons.tsx` (inbuilt `@lobehub/icons-static-svg` vector paths for `claude`, `codex`, `pi`, `gemini`, `copilot`, `kimi`, `opencode`, `agy`, `amp`, `goose`, `kilocode`, `qwen`, `cursor` + `agent` fallback + `terminal` `>_` icon, `resolveWindowCli(win)`, and `<CliIcon>`) and `app/frontend/src/lib/tab-unread.ts` (per-viewer `localStorage` unread store, transition observer, `markWindowRead`, and `useWindowUnread`) <!-- R1, R3 --> <!-- rework: guard resolveUnreadState when isSelected is undefined and remove unused markWindowUnread -->

### Phase 2: Core Implementation

- [x] T002 Update `app/frontend/src/components/pr-status-model.ts` and `app/frontend/src/components/status-dot-label.ts` to replace `DotPhase`/`DotShape`/`fabPhase`/`PHASE_HUE`/`failed` with the 4-state presence model (`DotStatus`, `PIP_COLOR`, `statusDotState(win, opts)`, and `dotLabel(win, state, watched)`) <!-- R2, R4 --> <!-- rework: remove duplicate OtherOpenPrSummary/otherOpenPrSummary from rebase -->
- [x] T003 Update `app/frontend/src/components/status-dot.tsx`, `app/frontend/src/components/sidebar/window-row.tsx`, and `app/frontend/src/components/session-tiles/session-tiles.tsx` to render `<CliIcon>` + the 4-state bottom-right corner pip + optional watched underbar and wire unread transition observation and read-clearing on tab selection <!-- R1, R2, R3, R4 -->

### Phase 3: Integration & Edge Cases

- [x] T004 Update unit and e2e tests in `app/frontend/src/components/pr-status-model.test.ts`, `app/frontend/src/components/status-dot.test.tsx`, `app/frontend/src/signal-color-tokens.test.ts`, `app/frontend/src/components/sidebar/window-row.test.tsx`, `app/frontend/tests/e2e/row-minimalism.spec.ts`, `app/frontend/tests/e2e/agent-next-waiting.spec.ts`, and `app/frontend/tests/e2e/row-flyout.spec.ts` <!-- R1, R2, R3, R4 --> <!-- rework: remove duplicate otherOpenPrSummary test block and update _codex-hook-replay.ts expectReplayState -->

### Phase 4: Polish

- [x] T005 Save the interactive design study at `docs/wiki/tab-cli-and-status-studies.html` and update `docs/specs/index.md`, `docs/specs/status-pyramid.md`, and `docs/site/status-dot.md` <!-- R1, R2, R3, R4 --> <!-- rework: fix typo in docs/site/status-dot.md -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `cli-icons.tsx` provides inbuilt `@lobehub/icons` SVGs for all 8 `gig` CLIs (`claude`, `codex`, `pi`, `gemini`, `copilot`, `kimi`, `opencode`, `agy`), `tu` CLIs (`amp`, `goose`, `kilocode`, `qwen`, `cursor`), generic `agent`, and `terminal` (`>_`), and `resolveWindowCli(win)` resolves them from `agentProvider`, `monitoredAgent`, pane commands, or `agentState`
- [x] A-002 R2: `statusDotState(win, opts)` and `StatusDot` implement the 4-state model (`none` = icon only, `working` = blue pip, `waiting` = pulsating yellow pip with `.rk-waiting-halo`, `unread` = green pip)
- [x] A-003 R3: `tab-unread.ts` marks a non-selected window `unread` when its `agentState` transitions from `active`/`waiting` to `idle` and clears `unread` back to `none` when the window is selected/viewed
- [x] A-004 R4: `dotLabel` composes `<cli> — <status>[ — watched]` and `StatusDot` preserves `[data-testid="status-dot-watched-bar"]` when `watched` is passed

### Behavioral Correctness

- [x] A-005 R2: Under `prefers-reduced-motion: reduce`, the waiting pip's `.rk-waiting-halo::after` renders a static 2px yellow ring with `animation-name: none`

### Removal Verification

- [x] A-006 R2: `DotPhase`, `DotShape`, `fabPhase`, `PHASE_HUE`, and the `failed` red-center / 9px bullseye overlay are removed from `pr-status-model.ts` and `status-dot.tsx`

### Scenario Coverage

- [x] A-007 R1: Unit tests verify `resolveWindowCli` and `<StatusDot />` icon rendering across known CLIs, custom agent fallback, and plain terminal windows
- [x] A-008 R3: Unit tests verify `unread` state transition (`working → idle` on unselected tab lights green pip; selecting tab clears pip to `none`)

### Edge Cases & Error Handling

- [x] A-009 R2: Plain terminal windows flowing output (`activity === "active"`, no agent) render `"terminal"` icon with `"working"` blue pip, while agent windows ignore `activity === "active"` when `agentState === "idle"`

### Code Quality

- [x] A-010 Pattern consistency: New code follows naming and structural patterns of surrounding code
- [x] A-011 No unnecessary duplication: Existing utilities and signal color tokens (`bg-signal-blue`, `bg-signal-yellow`, `bg-accent-green`) are reused
- [x] A-012 Type safety: Frontend type check (`tsc --noEmit`) passes with no `as` cast abuse

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Option C (`15px` Lobe CLI/Terminal icon + `6px` bottom-right presence pip) replaces the standalone 7px circle inside `StatusDot` so all mounts stay unified | User locked Option C and 4-state model in `/fab-discuss` | S:98 R:90 A:95 D:98 |
| 2 | Certain | Place `.rk-waiting-halo` on the `role="img"` element (or pip) so reduced-motion static ring and existing e2e computed-style checks continue to work seamlessly | Preserves compositor-only pulse animation and reduced-motion accessibility | S:90 R:92 A:95 D:92 |
| 3 | Confident | Track unread completions per-viewer in `localStorage` (`hexokit-unread-tabs`) keyed by `${server}:${windowId}` (or `windowId` when server is empty) | Follows Constitution IV (per-viewer state in `localStorage`) | S:85 R:90 A:90 D:88 |

3 assumptions (2 certain, 1 confident, 0 tentative).
