# Plan: Fixed, theme-independent host colors with a hue × lightness palette

**Change**: 261201-3hio-fixed-host-color-palette
**Intake**: `intake.md`

## Requirements

### Palette: Fixed identity cells

#### R1: Fixed 52-cell host palette
The host palette SHALL contain 13 ordered hues (red, orange, amber, lime, green, teal, cyan, blue, violet, purple, magenta, rose, slate) × four lightness steps (L 0.86/0.74/0.62/0.50), stored canonically as `{hue}-{step}` with step 1 lightest and step 4 darkest. Every cell MUST resolve to one pinned sRGB hex independent of theme. The light step SHOULD be tuned so adjacent chromatic hues have OKLab ΔE×100 of at least 4.0, without changing the other steps' starting values; tests MUST report the minimum neighbor ΔE for every step.

- **GIVEN** any light or dark theme
- **WHEN** a host cell such as `blue-2` is resolved
- **THEN** it returns the same pinned hex in both themes
- **AND** the palette contains exactly 52 unique cell descriptors and its light-step neighbor minimum meets the tuned floor

#### R2: Exact alias and projected-hex resolution
Host descriptors MUST resolve to an exact cell. Existing bare families, `-light`/plain/`-dark` shades, owned legacy indices/blends, and `olive` MUST map respectively to step 2/3/4 and `lime`; unknown legacy descriptors MUST remain colorless. New picks MUST write `{hue}-{step}` without rewriting aliases. Other hosts' cached hexes MUST classify by exact hex first, then nearest full OKLab distance, and usage/clash detection MUST be per cell rather than per hue.

- **GIVEN** stored values `blue-light`, `blue`, `blue-dark`, `4`, `1+2`, and `7`
- **WHEN** they are resolved for host display
- **THEN** they select `blue-2`, `blue-3`, `blue-4`, `blue-3`, `lime-3`, and no cell respectively
- **AND** two different steps of one hue do not constitute a clash

### Persistence: Host-only vocabulary and icon tint

#### R3: Closed-set backend acceptance and fixed PWA tint
A host-only validator/normalizer MUST accept the shared color vocabulary plus the enumerated 52 cell names and bare `cyan`/`lime`/`rose`, and MUST be wired only to `instance_color`; shared window/session/server validation MUST remain unchanged. `icontint.Resolve` MUST resolve every cell and alias to the same fixed hex as the frontend, with a Go↔JSON parity test, while malformed or unowned values remain untinted.

- **GIVEN** an `instance_color` write containing `cyan-1`, `blue-4`, or `blue-9`
- **WHEN** the backend validates and normalizes it
- **THEN** the first two are accepted canonically and the last is rejected
- **AND** icon tint for every accepted cell matches the frontend's pinned hex

### Rendering: Stable host identity

#### R4: Fixed accent rendering and plain hostname
`deriveAccentHexes` MUST use the resolved fixed cell hex directly for `stripeHex`, without theme mean lightness/chroma or contrast adjustment; wash and titlebar blends MAY continue against theme chrome. This behavior MUST apply in browser and shell, and the HOST-panel hostname MUST use ordinary primary text rather than host color.

- **GIVEN** one host descriptor rendered under two different themes
- **WHEN** accent hexes are derived
- **THEN** both `stripeHex` values equal the cell's exact fixed hex
- **AND** only the chrome-dependent wash/titlebar blends differ, while hostname text carries no host-color inline style

#### R5: Contrast outline and fixed-ink strip digits
Every colored host square and picker cell whose WCAG contrast against current chrome is below 2:1 MUST receive a 1px inset light-on-dark/dark-on-light outline without changing its fill. Strip digits MUST retain their hover/chord/drag-only visibility and MUST use black or white ink selected from the fixed cell hex.

- **GIVEN** a light-step cell on light chrome and the same cell on dark chrome
- **WHEN** its square renders
- **THEN** the light-chrome square has the prescribed dark inset outline and its fill remains exact
- **AND** digit visibility timing is unchanged and its ink depends only on the cell hex

### Picker: Shared hue × step experience

#### R6: Settings grid, preview, numbers, and clash advisory
Settings → Appearance → Host color MUST offer a keyboard-navigable radio grid of all 52 cells with accessible hue/step names, roving tabindex, arrows, a None action, and exact selected-cell highlighting. It MUST show a real-size whole-strip preview (all connected hosts in shell, this host alone in browsers), other hosts' strip numbers on their exact used cells, and a non-blocking same-cell clash advisory. At 375px the grid MUST remain usable through contained scrolling or adaptation without page-level horizontal overflow.

- **GIVEN** the settings picker with another host using `blue-2`
- **WHEN** the user arrows to and selects `blue-2`, then `blue-3`
- **THEN** the used cell shows that host's strip number and selecting `blue-2` shows an advisory without blocking
- **AND** selecting `blue-3` clears the advisory, saves the canonical descriptor, updates the real-size preview, and causes no page overflow at 375px

#### R7: HOST-panel compact grid
The HOST-panel swatch popover's host mode MUST offer the same 52 cells, canonical descriptors, exact selection semantics, None action, fixed fills, contrast outlines, and arrow-key navigation as Settings, in a compact contained layout; non-host label/session/server pickers MUST keep their existing theme-adapted behavior.

- **GIVEN** the HOST-panel host-color popover and a legacy stored descriptor
- **WHEN** it opens and a new step is chosen
- **THEN** the alias's exact cell is selected and the new canonical `{hue}-{step}` value is saved
- **AND** the popover stays open on selection and does not alter non-host picker rendering

### Lifecycle: Automatic initial identity

#### R8: One-time random shell assignment
When the desktop shell's SPA authoritatively finds no `instance_color`, it MUST choose one uniformly random cell from all 52 and save it through the existing settings API. It MUST run only in the shell, only when no color is set, and MUST never overwrite an existing or user-selected color; browser-only hosts remain colorless.

- **GIVEN** a shell-opened host whose authoritative settings read returns no color
- **WHEN** the accent provider finishes that read
- **THEN** exactly one uniformly selected canonical cell is optimistically displayed and persisted through the existing API
- **AND** an existing descriptor, a browser mount, or a later user selection is never overwritten by automatic assignment

### Documentation: Theme contract

#### R9: Host-color specification
`docs/specs/themes.md` MUST distinguish fixed host identity colors from theme-adapted row/group/workspace colors and document the 52 cells, canonical descriptors, aliases, fixed rendering, per-cell clashes, and <2:1 outline rule.

- **GIVEN** a reader of the theme specification
- **WHEN** they compare host and sidebar color behavior
- **THEN** the specification unambiguously states which palette is fixed and which remains theme-adapted

### Non-Goals

- No desktop bridge, `hosts.json`, or native shell-menu schema changes; cached colors converge when each host next reports.
- No migration or rewrite of existing stored aliases.
- No changes to sidebar row/group/workspace palette rendering.
- No PR-evidence recordings during apply; the orchestrator owns later evidence work.

### Deprecated Requirements

#### Nine theme-adapted host hues
**Reason**: Host identity needs 52 stable cells and exact lightness-aware selection.
**Migration**: Existing descriptors resolve through aliases; new selections use `{hue}-{step}`.

#### Host-color hostname text tint
**Reason**: Host color is an identity fill, never a text color.
**Migration**: HOST hostname uses normal primary text.

## Tasks

### Phase 1: Setup

- [x] T001 Add the canonical 52-cell data to `configs/host-colors.json`; rebuild `app/frontend/src/lib/host-colors.ts` around fixed cells and tune/pin the light step with minimum-neighbor-ΔE reporting in `app/frontend/src/lib/host-colors.test.ts`. <!-- R1 -->

### Phase 2: Core Implementation

- [x] T002 Implement descriptor aliases, canonical writes, exact/nearest OKLab hex classification, per-cell host usage and clash helpers in `app/frontend/src/lib/host-colors.ts` with tests in `app/frontend/src/lib/host-colors.test.ts`. <!-- R2 --> <!-- rework: manual — #RGB cached hexes misread as red-1; normalize #RGB/#RRGGBBAA to #rrggbb and skip malformed values before classification, outline and ink -->
- [x] T003 Add host-only validation/normalization in `app/backend/internal/validate/validate.go`, wire `instance_color` in `app/backend/internal/settings/settings.go`, mirror the fixed palette in `app/backend/internal/icontint/icontint.go`, and add validator/settings/icon parity tests including `configs/host-colors.json`. <!-- R3 -->
- [x] T004 Resolve fixed host accents in `app/frontend/src/instance-accent.ts` and `app/frontend/src/contexts/instance-accent-context.tsx`, remove hostname tint in `app/frontend/src/components/sidebar/host-panel.tsx`, and update affected unit tests. <!-- R4 -->
- [x] T005 Add shared contrast-outline/fixed-ink helpers and apply them to `app/frontend/src/components/desktop-shell/host-squares.tsx`, `app/frontend/src/globals.css`, and any square-swatch consumers, preserving active/drag shadows and digit timing with unit tests. <!-- R5 --> <!-- rework: manual — Settings strip-effect preview's active square lacked --rk-sq-outline; apply hostColorOutline there with a unit test -->

### Phase 3: Integration & Edge Cases

- [x] T006 Build a reusable radio grid in `app/frontend/src/components/host-color-grid.tsx`; use it for the Settings control in `app/frontend/src/components/settings-host-color.tsx` with whole-strip preview, host numbers, None, per-cell advisory, keyboard navigation, contained mobile overflow, unit tests, and `app/frontend/tests/e2e/host-color-picker.spec.ts` with required intent comments. <!-- R6 --> <!-- rework: ArrowRight/ArrowLeft wrap across rows; clamp horizontal movement within each 13-cell row --> <!-- rework: cycle 3 — inline boxShadow outline overrides the ring-2 selection shadow; selected low-contrast cells show no selection --> <!-- rework: manual — Playwright lacked clash coverage; add a shell-bridge test for used-cell numbers and same-cell vs different-step advisory -->
- [x] T007 Integrate the same compact host grid into host mode in `app/frontend/src/components/swatch-popover.tsx` and its HOST-panel mount without changing non-host modes; add selection/keyboard/regression tests. <!-- R7 --> <!-- rework: manual — the All settings instance_color row still mounted the theme-adapted label picker; mount host mode there with a dialog regression test --> <!-- rework: manual — host popover duplicated the swatch popover's Escape/outside-click dismissal; extract hooks/use-popover-dismiss.ts and use it in both -->
- [x] T008 Add guarded uniform-random initial assignment for colorless shell hosts in `app/frontend/src/contexts/instance-accent-context.tsx` and test shell/browser, existing-color, single-write, and user-selection cases. <!-- R8 --> <!-- rework: auto-assign POST races a user pick; the random save can land last and overwrite the user value — sequence/guard so a user pick always wins --> <!-- rework: manual — the initial read's success/failure handlers still overwrote an early user pick/clear; guard both with userSetRef, regression tests for a stale read and a failed read -->

### Phase 4: Polish

- [x] T009 Update `docs/specs/themes.md` with the fixed host palette, descriptor/alias contract, fixed rendering, per-cell usage, and outline behavior. <!-- R9 -->
- [x] T010 Make automatic host-color initialization conditional on the SERVER: add a backend write that sets `instance_color` ONLY when it is currently unset, checked and written atomically under the settings lock (POST only per Constitution IX — e.g. a documented `if_unset`/init body contract on the existing settings route or a dedicated POST route; validated by the host-only validator), returning the resulting stored value. The frontend auto-assignment uses it instead of the plain setColor path and adopts the returned value (so a concurrent window, a user pick, or an external writer that got there first always wins). User picks keep the plain write. Backend tests: unset → writes; already set → no write, returns existing; concurrent calls → exactly one value persists. Frontend tests: two providers / external write between read and init → the existing value wins. <!-- rework: cycle 2 revise plan — cross-window/external-writer race; a client-side guard cannot fix it, the existing-color-wins check must be server-side and atomic -->

## Execution Order

- T001 supplies the canonical data consumed by T002–T008.
- T002 and T003 may proceed independently after T001; T004–T007 depend on T002's resolver, and T003 also depends on T001's JSON for parity.
- T005's shared square treatment is consumed by T006 and T007.
- T006's reusable grid blocks T007; T008 follows T004's provider changes.
- T009 is independent of implementation order but remains the final documentation task.

## Acceptance

### Functional Completeness

- [x] A-001 R1: Exactly 52 fixed cells resolve identically across themes, light-step neighbors meet ΔE×100 ≥4.0, and tests report each step's minimum.
- [x] A-002 R2: All legacy aliases select exact cells, new picks are canonical, cached hexes classify lightness-aware, and clashes are same-cell only.
- [x] A-003 R3: Host-only backend validation accepts the enumerated superset without widening shared colors, and icon tint matches every fixed cell.
- [x] A-004 R4: Browser and shell stripes use exact fixed fills, chrome blends remain theme-dependent, and HOST hostname is plain text.
- [x] A-005 R5: Low-contrast squares/cells get the specified inset outline with exact fills, and strip digits retain timing with fixed-hex ink.
- [x] A-006 R6: Settings provides the complete accessible grid, preview, numbers, None, non-blocking same-cell advisory, and 375px containment.
- [x] A-007 R7: HOST-panel host mode uses the same compact 52-cell grid and semantics while non-host popovers are unchanged.
- [x] A-008 R8: A colorless host opened in the shell receives one uniformly random persisted cell and no existing/browser/user value is overwritten.
- [x] A-009 R9: The theme specification accurately separates fixed host colors from theme-adapted owned families.

### Behavioral Correctness

- [x] A-010 R2: `blue-light`/`blue`/`blue-dark` select steps 2/3/4, `olive` maps to lime, and unowned numeric descriptors remain colorless.
- [x] A-011 R4: Changing themes never changes `stripeHex` or the square's reported `accentColor` for the same descriptor.
- [x] A-012 R6: Same-hue different-step selection produces no clash, while same-cell selection advises and still saves.

### Removal Verification

- [x] A-013 R4: Theme mean-L/C derivation, host contrast nudging, nearest-hue snapping, and hostname tint are absent from host rendering.
- [x] A-014 R6: The nine-swatch/monogram picker is fully replaced by numbered exact-cell usage.

### Scenario Coverage

- [x] A-015 R6: Unit and Playwright coverage exercises grid arrows, selection, None, preview, clash behavior, and no 375px page overflow with compliant intent comments.
- [x] A-016 R8: Provider tests prove one automatic write only for authoritative colorless shell loads.

### Edge Cases & Error Handling

- [x] A-017 R2: Older/stale projected hexes fall back to the nearest full-OKLab cell without throwing or blocking selection.
- [x] A-018 R3: Invalid cell names and unowned legacy descriptors fail closed for settings writes and icon tint.
- [x] A-019 R5: Active, focus, uncolored, add, and dragged squares keep their existing geometry and non-inset shadow behavior.

### Code Quality

- [x] A-020 Pattern consistency: New TypeScript and Go code follows neighboring naming, error handling, module, and test conventions.
- [x] A-021 No unnecessary duplication: Palette data, color math, grid behavior, outline/ink logic, and settings writes are reused rather than reimplemented.
- [x] A-022 Focused implementation: Components and helpers remain focused, type-narrowed, and free of narration-only comments or magic descriptors.
- [x] A-023 Test coverage: New and changed behavior has colocated Vitest/Go tests and affected user workflows have Playwright coverage.
- [x] A-024 Keyboard and persistence: Every picker action is keyboard reachable, settings writes use the existing durable API, and no new settings surface or polling is introduced.

### Security

- [x] A-025 R3: The backend host palette remains an enumerated closed set; arbitrary color strings cannot reach the settings file.

## Notes

- Apply owns task checkboxes only; review owns Acceptance checkboxes.
- Run tests only through the project `just` recipes, with TypeScript checking via `cd app/frontend && npx tsc --noEmit`.

## Deletion Candidates

- None — this change adds new functionality without leaving existing code redundant or unused.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | `configs/host-colors.json` is the canonical pinned hex table; TypeScript consumes it and Go mirrors it with a parity test | Existing `@configs` JSON pattern gives both runtimes one reviewable source without runtime palette drift | S:95 R:90 A:90 D:90 |
| 2 | Confident | Light-step tuning targets minimum adjacent chromatic-hue OKLab ΔE×100 ≥4.0; other steps retain the study values | Intake requires improvement but sets no numeric floor; 4.0 clears every reported collision while remaining attainable in the light gamut | S:75 R:75 A:60 D:55 |
| 3 | Certain | Narrow layouts use a contained horizontal grid scroller rather than page overflow or a second transpose implementation | Explicitly allowed by intake and already matches the shared swatch band's interaction model | S:90 R:90 A:85 D:80 |
| 4 | Confident | Automatic assignment uses one mount-guarded `Math.random()` index over the 52-cell array and existing optimistic `setColor` error handling | Uniform blind selection and the existing write seam are specified; retry/backoff policy was not requested | S:85 R:80 A:80 D:75 |
| 5 | Certain | The settings preview and used-cell numbers derive from the shell server list order and existing `squareDigit` mapping | This guarantees the preview numbers match the actual strip without a bridge change | S:90 R:90 A:90 D:85 |

5 assumptions (4 certain, 1 confident, 0 tentative).
