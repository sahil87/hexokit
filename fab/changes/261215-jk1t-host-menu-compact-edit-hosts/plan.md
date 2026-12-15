# Plan: Compact Host Menu & Edit Hosts Action

**Change**: 261215-jk1t-host-menu-compact-edit-hosts
**Intake**: `intake.md`

## Requirements

### UI / Desktop Shell: Compact `HostMenu` Scale & Edit Hosts Footer

#### R1: Compact `HostMenu` Typography & Row Density
`HostMenu` (`app/frontend/src/components/desktop-shell/host-menu.tsx`) SHALL render at HexoKit's shared compact menu scale (`font-mono`, `text-xs`, `min-h-[28px] coarse:min-h-[40px]`, `py-1.5`, `min-w-[200px] max-w-[280px] rounded-md`) so its row height, typography, and overall footprint match `TopBarOverflowMenu` and `TtyOverflowMenu`.

- **GIVEN** the user opens the host switcher menu (`+` or `●+N` in `SidebarHead`)
- **WHEN** `HostMenu` renders
- **THEN** host rows and footer rows render at `text-xs` (`12px`) with `min-h-[28px] coarse:min-h-[40px]` (`28px` fine) and dimmed origins/hints at `text-[10.5px]`–`text-[11px]`
- **AND** the menu container stays within `min-w-[200px] max-w-[280px]`.

#### R2: `"Edit Hosts"` Footer Item Routing to Settings → Hosts
`HostMenu` SHALL render an **`Edit Hosts`** `role="menuitem"` row in its footer (below a `border-t border-border` divider, immediately after `+ Add Host…` when `canAdd` is true, or as the sole footer item when `canAdd` is false) that closes the menu and navigates to `SETTINGS_PLACES.hosts` (`Settings → Hosts`), participating in the roving-tabindex `ArrowUp`/`ArrowDown` cycle while remaining non-movable under `⌥↑`/`⌥↓` and unaffected by `Delete`/`Backspace`/`F2`.

- **GIVEN** `HostMenu` is open
- **WHEN** the user clicks `Edit Hosts`
- **THEN** `HostMenu` closes and `openSettings(SETTINGS_PLACES.hosts)` is called.

- **GIVEN** `HostMenu` is open with keyboard focus on `+ Add Host…`
- **WHEN** the user presses `ArrowDown`
- **THEN** focus moves to `Edit Hosts`, and another `ArrowDown` wraps to the first host row.

### Design Decisions

#### Compact `MENU_ROW_BASE` Density & Always-Available `Edit Hosts` Footer
**Decision**: Align `HostMenu` rows to `text-xs min-h-[28px] coarse:min-h-[40px] py-1.5` inside a `min-w-[200px] max-w-[280px] rounded-md font-mono` container, and add an unconditional `Edit Hosts` footer menuitem calling `openSettings(SETTINGS_PLACES.hosts)`.
**Why**: Eliminates the ~30% oversized `text-sm py-2` appearance compared to sibling HexoKit menus and gives one-click access to the full Settings → Hosts management view alongside `+ Add Host…`.
**Rejected**: Gating `Edit Hosts` behind `canAdd` (Settings → Hosts is always available regardless of shell bridge add capability).
*Introduced by*: 261215-jk1t-host-menu-compact-edit-hosts

## Tasks

### Phase 1: Implementation & Unit Tests

- [x] T001 Tighten `HostMenu` styling to HexoKit's compact `text-xs` / `min-h-[28px] coarse:min-h-[40px]` / `min-w-[200px] max-w-[280px]` scale and add the `Edit Hosts` footer row (`SETTINGS_PLACES.hosts`) wired into roving-tabindex focus and keyboard handling in `app/frontend/src/components/desktop-shell/host-menu.tsx`. <!-- R1, R2 -->
- [x] T002 Update and add unit tests in `app/frontend/src/components/desktop-shell/titlebar-strip.test.tsx` covering `Edit Hosts` click routing, roving arrow cycle, non-movability, and compact menu classes. <!-- R1, R2 -->

### Phase 2: Verification & Demo Evidence

- [x] T003 Run `tsc --noEmit`, `just test-frontend`, `just build`, and author `app/frontend/tests/demo/host-menu-compact.demo.ts` for Before/After PR evidence. <!-- R1, R2 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `HostMenu` container uses `min-w-[200px] max-w-[280px] rounded-md font-mono` and every host and footer row uses `text-xs` + `min-h-[28px] coarse:min-h-[40px]` + `py-1.5`.
- [x] A-002 R2: `Edit Hosts` (`role="menuitem"`) renders in `HostMenu`'s footer (with or without `canAdd`) and clicking it closes the menu and calls `openSettings(SETTINGS_PLACES.hosts)`.

### Behavioral Correctness

- [x] A-003 R2: `ArrowDown` / `ArrowUp` roves cleanly across host rows → `+ Add Host…` (when `canAdd`) → `Edit Hosts` → wraps to row 0; `⌥↑`/`⌥↓`, `Delete`/`Backspace`, and `F2` never reorder, remove, or open edit dialogs on footer rows.

### Scenario Coverage

- [x] A-004 R2: `titlebar-strip.test.tsx` tests `Edit Hosts` routing (`SETTINGS_PLACES.hosts`), roving cycle with and without `canAdd`, and `⌥↑`/`⌥↓` fallthrough.

### Code Quality

- [x] A-005 Pattern consistency: `HostMenu` row density, typography, and Settings navigation follow HexoKit's existing `MENU_ROW_BASE` and `SETTINGS_PLACES` conventions.
- [x] A-006 Verification gates: `cd app/frontend && npx tsc --noEmit`, `just test-frontend`, and `just build` pass cleanly.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Add `Edit Hosts` footer row calling `openSettings(SETTINGS_PLACES.hosts)` | Requested directly by user | S:95 R:95 A:95 D:95 |
| 2 | Certain | Tighten `HostMenu` to `text-xs`, `min-h-[28px] coarse:min-h-[40px]`, `py-1.5`, `min-w-[200px] max-w-[280px]`, `rounded-md`, `font-mono` | Matches HexoKit's shared menu density | S:95 R:95 A:95 D:95 |
| 3 | Confident | Render `Edit Hosts` unconditionally in the footer after `+ Add Host…` (when `canAdd`) | Settings → Hosts needs no optional shell add capability | S:85 R:95 A:90 D:90 |

3 assumptions (2 certain, 1 confident, 0 tentative).

## Deletion Candidates

None — this change adds the `Edit Hosts` footer action and tightens `HostMenu` styling without making existing code redundant.

