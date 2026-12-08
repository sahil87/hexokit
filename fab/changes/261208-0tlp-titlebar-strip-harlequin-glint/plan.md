# Plan: Titlebar Strip — Harlequin, Rays and the Glint Switch

**Change**: 261208-0tlp-titlebar-strip-harlequin-glint
**Intake**: `intake.md`

## Requirements

### Strip preferences: Effect set

#### R1: Nine strip effects
`STRIP_EFFECTS` SHALL be `glow`, `livery`, `halftone`, `hex`, `scan`, `edge`, `harlequin`, `rays`, `flat` (display/grid order, flat last), mirrored verbatim in `app/frontend/src/lib/shell-strip.ts` and `app/desktop/src/prefs.ts`. Both strict parsers SHALL reject an unknown effect id.

- **GIVEN** a store holding `strip.effect: "harlequin"`
- **WHEN** the SPA parses its prefs payload
- **THEN** the effect resolves to Harlequin and the Settings grid shows nine cards in the stated order
- **AND** an unknown id (e.g. `"laser"`) still rejects the whole SPA payload

### Strip preferences: Motion set and Glint

#### R2: Five base motions, sweep accepted as legacy
`STRIP_MOTIONS` SHALL be `cut`, `fade`, `slide`, `flash`, `wipe` in both mirrors. `sweep` SHALL NOT be offered in Settings but SHALL remain an accepted stored value (see R4).

- **GIVEN** Settings open on a fresh install
- **WHEN** the On switch row renders
- **THEN** it shows exactly five chips — Cut, Fade, Slide, Flash, Wipe — with Slide marked default
- **AND** no chip offers `sweep`

#### R3: `strip.glint` boolean preference
The shell store SHALL carry `strip.glint` (boolean, default `true`), broadcast on `prefs:changed` like the other strip keys. The SPA's strict parser SHALL tolerate an added `glint` key; a present non-boolean `glint` SHALL reject the SPA payload; an absent `glint` SHALL resolve per R4 (behaviour-preserving inference). The desktop parser SHALL fall back per key: a non-boolean or absent `glint` SHALL NOT discard the other strip keys. `setShellPref("strip.glint", boolean)` SHALL be type-narrowed with no `as` casts.

- **GIVEN** a prefs payload `{ strip: { effect: "glow", motion: "slide", glint: true } }`
- **WHEN** the SPA parses it
- **THEN** glint is on
- **AND** a payload with `glint: "yes"` is rejected whole (SPA) while the desktop parser keeps effect/motion and applies the default

#### R4: Legacy `sweep` preserves behaviour exactly
A stored `motion: "sweep"` SHALL render exactly as today (slide transition + crossing highlight): the SPA SHALL resolve it to motion `slide` and glint on, overriding any stored glint value. The desktop store SHALL keep accepting, storing and broadcasting `"sweep"` raw so older host SPAs render it; on the next `strip.motion` or `strip.glint` write with `sweep` stored, the store SHALL first rewrite motion to `slide` and glint to `true`, then apply the incoming key. A pre-glint stored payload (no `glint` key) SHALL resolve glint as `motion === "sweep"` so every saved choice — including a stored plain `slide` or `cut` — keeps its exact behaviour.

- **GIVEN** a store with `motion: "sweep"` and no glint key
- **WHEN** the new SPA reads it
- **THEN** Settings shows Slide pressed and Glint checked, and switching hosts slides with the highlight
- **AND** a store with `motion: "slide"` and no glint key shows Glint unchecked and never fires the highlight
- **AND** writing `strip.glint: false` while `sweep` is stored yields `{ motion: "slide", glint: false }`

#### R5: Defaults and reduced motion
Defaults SHALL be effect `glow`, motion `slide`, glint `true` (fresh installs see today's slide + sweep arrival). `prefers-reduced-motion` SHALL resolve motion to `cut` AND suppress glint entirely (no sweep overlay ever fires). Existing installs SHALL keep their stored values under R4's inference.

- **GIVEN** a fresh install
- **WHEN** the first host switch happens
- **THEN** the light slides and the highlight crosses once
- **AND** with reduced motion active, the same switch cuts with no highlight

### Strip effects: CSS

#### R6: Harlequin effect
`globals.css` SHALL add `rk-strip-fx-harlequin`: one accent-colour diamond lattice via a tiled rotated-square checker mask (diamond faces ~0.78 alpha, corner faces ~0.2, bright hairline on the diagonal edges) intersected with the radial fade at `var(--rk-ax)`, tile fixed at **12px** (named constant, not a user setting, no CSS knob).

- **GIVEN** Harlequin selected on a host colour
- **WHEN** the strip renders at any band width
- **THEN** repeating diamonds in two tones fade outward from the active square with crisp diagonal lines
- **AND** switching hosts slides/animates the pattern via the `--rk-ax` anchor like the other lit effects

#### R7: Rays effect
`globals.css` SHALL add `rk-strip-fx-rays`: a `repeating-conic-gradient` fan of thin rays anchored at `var(--rk-ax) 50%`, radially masked and faded, with a faint core wash on the layer's `::before`.

- **GIVEN** Rays selected
- **WHEN** the strip renders
- **THEN** light rays fan out from the active square and fade with distance
- **AND** the effect tracks `--rk-ax` under slide/fade/wipe

#### R8: Nameplate halo
`.rk-strip-fx-harlequin` and `.rk-strip-fx-rays` SHALL join the textured-treatment nameplate text-shadow halo list.

- **GIVEN** Harlequin or Rays selected over a light band
- **WHEN** the nameplate renders over the texture
- **THEN** the text keeps its halo so it stays legible

### Motion behaviour

#### R9: Five arrival motions plus composable glint
The strip SHALL implement: `cut` (instant), `fade` (position/colour cut; layer opacity 0→1, 0.5s), `slide` (the `@property` transitions at today's timing — the only motion carrying the transition class), `flash` (cut; full-band `.rk-strip-flash` accent wash pulses once, 0.55s), `wipe` (cut; layer clip-path curtain always travelling **left→right**, 0.55s), and the glint overlay (the existing sweep, 0.9s, from the old square) firing for every motion whenever effective glint is on — including `cut`.

- **GIVEN** any motion selected
- **WHEN** a host switch completes
- **THEN** the arrival matches the table and, with glint on, exactly one highlight crosses the band
- **AND** switching leftward under `wipe` still wipes left→right

#### R10: Attach-path wiring
`titlebar-strip.tsx` SHALL wire `rk-strip-motion-${appliedMotion}`, render the flash overlay, hold the layer ref, and drive all one-shots from `onShellAttached`: subscribe unless effective motion is `cut` and glint is off; re-seat `--rk-ax`/`--rk-acc` at the previous square only for `slide`; fire glint (needs a previous square — skip it when the host was removed), fade, flash and wipe from the same path. Restarts use the remove-class → forced reflow → add-class pattern.

- **GIVEN** a switch from host A to host B
- **WHEN** the new view attaches
- **THEN** the light is seated at A's square for slide, the chosen one-shot plays, and glint sweeps from A
- **AND** with cut + glint off, no attach work runs at all

### Prefs plumbing and UI

#### R11: Hook surface
`use-strip-prefs.ts` SHALL expose `glint`, `appliedGlint` (false under reduced motion) and `setGlint`; `DEFAULT_PREFS` includes glint true; the doc comments describe the new default.

- **GIVEN** the prefs hook mounted with the shell bridge
- **WHEN** `setGlint(false)` is called
- **THEN** `setShellPref("strip.glint", false)` is invoked and the state follows the broadcast

#### R12: Settings UI
`settings-strip-prefs.tsx` SHALL render nine effect cards (labels/notes per intake § 10) with roving arrows traversing all nine; five motion chips (Slide default tag) and a native "Glint highlight" checkbox with the study's help text, bound to `prefs.glint` / `prefs.setGlint`; the On switch sublabel SHALL state that reduced motion uses Cut without the glint.

- **GIVEN** Settings open
- **WHEN** the user arrows through the effect grid or toggles Glint
- **THEN** focus reaches all nine cards and the toggle persists through the shell store

#### R13: Desktop prefs store
`app/desktop/src/prefs.ts` SHALL implement R1/R2/R3/R4/R5 store-side: updated sets, `defaultPrefs()` with glint true, per-key parse with the absent-glint inference, boolean-only `strip.glint` writes, sweep normalization, `sweep` still accepted on write; `main.ts` `prefs:set` needs no key allow-list change (verify).

- **GIVEN** an old prefs file on disk
- **WHEN** the new desktop app loads and saves it
- **THEN** every stored choice renders identically and the file gains a correct glint value only through R4's rules

#### R14: Tests
The unit suites named in intake § 12 SHALL be updated/added for lists, parsing, legacy resolution, inference, effective values, store normalization, Settings UI, and attach-path behaviours.

- **GIVEN** the full frontend and desktop unit suites
- **WHEN** they run
- **THEN** they pass with the new behaviour covered and no stale effect/motion enumerations left

#### R15: PR evidence
A shell recording via `just demo` (spec under `app/desktop/tests/demo/`) SHALL show Harlequin and Rays, the five motions, and the Glint toggle; the PR body SHALL include Before/After evidence and state that the web lane cannot show the shell-gated controls.

- **GIVEN** the demo rig
- **WHEN** `just demo <name> --before` runs
- **THEN** a shell webm pair is produced and embedded in the PR body

### Non-Goals

- A per-user Harlequin tile-size setting — the tile is a 12px constant (user decision).
- A Trail motion — rejected in the study.
- Glint as its own motion value — it is a boolean.
- Backend/Go changes, new routes, or a second settings surface.

### Design Decisions

#### Glint is a boolean, not a motion
**Decision**: Split the crossing highlight out of `strip.motion` into `strip.glint`.
**Why**: `sweep` was a superset of `slide`, not an arrival style; every future motion would otherwise need a "+ sweep" twin.
**Rejected**: keeping `sweep` as a peer motion — it duplicated slide + glint and doubled the chip row.
*Introduced by*: 261208-0tlp-titlebar-strip-harlequin-glint

#### Legacy inference preserves every saved choice
**Decision**: An absent `glint` key resolves as `motion === "sweep"` (both parsers); the store normalizes `sweep` on the next write.
**Why**: a stored plain `slide` or `cut` explicitly opted out of the highlight; only `sweep` carried it.
**Rejected**: defaulting absent glint to `true` everywhere — it would silently add the highlight for users who chose plain slide/cut.
*Introduced by*: 261208-0tlp-titlebar-strip-harlequin-glint

## Tasks

### Phase 1: Setup

- [x] T001 `app/frontend/src/lib/shell-strip.ts`: effect/motion sets, defaults, `DEFAULT_STRIP_GLINT`, `StripPrefs.glint`, strict `parseStripPrefs` (glint tolerant/validated, legacy `sweep` → slide + glint, absent-glint inference), `resolveLegacyMotion`, `effectiveGlint` <!-- R1 R2 R3 R4 R5 -->
- [x] T002 [P] `app/desktop/src/prefs.ts`: mirrored sets/defaults, store shape with glint, per-key parse with absent-glint inference, boolean-only glint setter, `sweep` acceptance and next-write normalization; verify `app/desktop/src/main.ts` `prefs:set` needs no change <!-- R1 R2 R3 R4 R5 R13 -->
- [x] T003 [P] `app/frontend/src/lib/shell.ts`: widen `setShellPref` key→value typing for `"strip.glint"` (no casts) <!-- R3 -->

### Phase 2: Core Implementation

- [x] T004 `app/frontend/src/globals.css`: `rk-strip-fx-harlequin` (12px tile constant), `rk-strip-fx-rays`, halo list, transition selector reduced to slide, `.rk-strip-flash` overlay and fade/flash/wipe one-shot keyframes, updated comments <!-- R6 R7 R8 R9 -->
- [x] T005 `app/frontend/src/components/desktop-shell/titlebar-strip.tsx`: motion/effect class wiring, flash overlay element, layer ref, `onShellAttached` logic per R10, doc comment update <!-- R9 R10 -->
- [x] T006 `app/frontend/src/hooks/use-strip-prefs.ts`: `glint`, `appliedGlint`, `setGlint`, defaults, comments <!-- R11 -->
- [x] T007 `app/frontend/src/components/settings-strip-prefs.tsx`: nine cards, five chips with Slide default tag, Glint highlight checkbox with help text, sublabel update <!-- R12 -->

### Phase 3: Tests and Evidence

- [x] T008 [P] Frontend unit tests per intake § 12: `lib/shell-strip.test.ts`, `lib/shell.test.ts`, `hooks/use-strip-prefs.test.ts`, `components/settings-strip-prefs.test.tsx`, `components/desktop-shell/titlebar-strip.test.tsx`, plus fixture updates in `components/settings-dialog.test.tsx` and `contexts/instance-accent-context.test.tsx` <!-- R14 -->
- [x] T009 [P] `app/desktop/src/prefs.test.ts`: defaults, per-key fallback, absent-glint inference, sweep acceptance/normalization, new ids round-trip <!-- R14 -->
- [x] T010 `app/desktop/tests/demo/shell-strip-host-squares.demo.ts` (or a new `shell-strip-glint.demo.ts`): cover Harlequin, Rays, the five motions and the Glint toggle; record Before/After with `just demo <name> --before` <!-- R15 -->
- [x] T011 Verification gates: `just lint`, frontend type check, `just test-frontend`, `just test-backend-race` (or `just test`) and targeted e2e/Playwright per code-quality § Verification <!-- R14 -->
- [x] T012 Rework cycle 1 (review must-fixes): desktop parse defaults a present non-boolean `glint` (inference stays absent-only) + test corrected; attach path cancels a previous layer one-shot before the current arrival + consecutive-attach test; demo seeds the pre-legacy `sweep` on both lanes, colors both hosts, records the legacy arrival before any motion/glint write, and opens Appearance first to require and toggle Glint on the After lane <!-- R3 R9 R10 R4 R15 -->
- [x] T013 Rework cycle 2 (review must-fix): a settings-change effect cancels every one-shot the new effective settings no longer call for — a stranded wipe/fade when motion changes, a stranded flash when motion leaves flash, a stranded sweep when glint goes off, and all of them on entering Cut with glint off — without subscribing the idle Cut path; rapid-reattach tests cover Wipe → Cut + glint off, Flash + glint → Fade + no glint, and a same-settings change that must keep its one-shot <!-- R9 R10 -->

## Execution Order

- T001 and T002 share the same contract in two languages of truth — implement together or in strict lockstep.
- T004/T005/T006/T007 depend on T001's exported types and defaults.
- T008/T009 follow their implementation tasks; T010/T011 come last.

## Acceptance

### Functional Completeness

- [x] A-001 R1: Both `STRIP_EFFECTS` mirrors list the nine ids in the stated order; Settings renders nine cards with the intake's labels/notes
- [x] A-002 R2: Both `STRIP_MOTIONS` mirrors list five ids; Settings shows five chips and no sweep chip
- [x] A-003 R3: `strip.glint` round-trips through the shell store and broadcast; SPA payloads with a boolean glint parse, non-boolean rejects, absent resolves per R4
- [x] A-004 R4: Stored `sweep` renders slide + highlight identically; stored plain `slide`/`cut` without glint key never fires the highlight; next write normalizes sweep
- [x] A-005 R5: Fresh defaults are glow/slide/glint-on; reduced motion forces cut and suppresses glint
- [x] A-006 R6: Harlequin renders the two-tone 12px diamond lattice masked from the active square
- [x] A-007 R7: Rays renders the masked conic fan with core wash, anchored on `--rk-ax`
- [x] A-008 R8: Both new effects halo the nameplate
- [x] A-009 R9: All five motions and the composable glint behave per the table; wipe always runs left→right — A Wipe in progress cleared on entry to Cut with Glint off. The same rapid return left the wipe class active on the previous snapshot.
- [x] A-010 R10: Attach path seats only for slide, fires glint/fade/flash/wipe correctly, skips glint without a previous square, and no-ops for cut + glint off — A preference broadcast cleared Flash and Glint before reattachment. A subsequent Fade attach started only Fade. Cut with Glint off had no attach listener.
- [x] A-011 R11: Hook exposes glint/appliedGlint/setGlint with correct reduced-motion behaviour
- [x] A-012 R12: Settings shows nine cards, five chips with the default tag, and a keyboard-reachable Glint checkbox bound to the pref
- [x] A-013 R13: Desktop store parses old files without behaviour change and normalizes on write; `main.ts` verified

### Behavioral Correctness

- [x] A-014 R4: A pre-change `sweep` preference produces the same visual arrival before and after (verified in the shell demo Before/After) — Re-review: Verified that both recordings exercise the seeded pre-glint sweep on the return to the first colored host, before the demo writes a motion or Glint preference.
- [x] A-015 R5: Reduced-motion preference yields cut with no sweep overlay in the component tests
- [x] A-016 R9: Slide is the only motion carrying the CSS transition class; fade/flash/wipe never transition `--rk-ax`

### Scenario Coverage

- [x] A-017 R14: New/updated unit tests cover both mirrors, both parsers, legacy resolution, attach path, settings UI and store normalization; suites pass — All 7,044 frontend tests passed on a full rerun after one CronList sorting assertion failed on the first run. All 391 desktop tests passed. Five of six focused checks failed against the previous snapshot, and all six passed against the rework.
- [x] A-018 R15: A shell recording shows Harlequin, Rays, the motions and the Glint toggle, with a Before counterpart — Re-review: Verified the recording pair and the After sequence that opens Appearance, toggles Glint off and on, and switches host after each toggle.

### Edge Cases & Error Handling

- [x] A-019 R3: A non-boolean `glint` rejects the SPA payload whole and falls back per key in the desktop store — Re-review: Confirmed that a present malformed Glint keeps the default true and preserves adjacent preferences. An absent Glint still uses the stored motion.
- [x] A-020 R10: A missing previous square still plays fade/flash/wipe and skips glint instead of erroring
- [x] A-021 R4: Toggling Glint off while `sweep` is stored writes slide + glint false rather than being ignored

### Code Quality

- [x] A-022 Pattern consistency: new CSS follows the `rk-strip-fx-*` / `rk-strip-*-go` conventions; new TS follows the named-type + `Parse` discipline
- [x] A-023 No unnecessary duplication: the existing sweep overlay, restart pattern and `@property` model are reused; no parallel motion machinery
- [x] A-024 No magic numbers: the Harlequin tile is a named constant; timings sit with their keyframes
- [x] A-025 **N/A**: No switch over either strip type was added. Exhaustive switches: any new switch over `StripEffect`/`StripMotion` lists every case or carries `//exhaustive:ignore` with a reason
- [x] A-026 Comment discipline: comments state constraints only — no narration, no change IDs
- [x] A-027 Type narrowing: no `as` casts added in the bridge or parsers

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/frontend/src/components/desktop-shell/titlebar-strip.tsx:476` — The settings-change effect clears incompatible layer classes, and `restartOneShot` clears the selected class. All 17 lit-band tests passed in an isolated copy with the unconditional two-class removal omitted.

## Deferred Findings

- should-fix — `docs/memory/run-kit/desktop-shell.md:421` — During hydration, update the stored motion list and Glint migration rules here, the effect and arrival descriptions in ui/top-bar.md:336, and the Settings controls in ui/dialogs-and-state.md:221.
- should-fix — `app/frontend/src/components/desktop-shell/titlebar-strip.test.tsx:428` — The keyboard cleanup failure occurred once during initial review and did not recur in either full frontend run in this pass. Its cause remains unverified.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Effects order is glow, livery, halftone, hex, scan, edge, harlequin, rays, flat in both mirrors | Approved study order; strict parsers gate on it | S:95 R:85 A:95 D:95 |
| 2 | Certain | Motions are cut, fade, slide, flash, wipe; glint is a boolean, not a motion | Explicit user decision from the study session | S:95 R:85 A:90 D:95 |
| 3 | Certain | Harlequin tile is a fixed 12px constant; no user setting | Explicit user decision after slider review | S:95 R:90 A:90 D:95 |
| 4 | Certain | Wipe always travels left→right regardless of switch direction | Explicit user decision | S:95 R:90 A:90 D:95 |
| 5 | Certain | Trail is not implemented | Rejected in the study | S:95 R:90 A:95 D:95 |
| 6 | Certain | Reduced motion forces cut and suppresses glint | Intake assumption 8; matches product rule | S:95 R:85 A:90 D:95 |
| 7 | Confident | Glint fires for every motion, including cut; the attach subscription is skipped only when cut and glint are both off | Brief: highlight fires whenever glint is on | S:80 R:85 A:80 D:70 |
| 8 | Confident | One-shot timings follow the study (fade 0.5s, flash 0.55s, wipe 0.55s); `rk-strip-*-go` naming | Study is the visual source of truth | S:80 R:85 A:80 D:70 |
| 9 | Confident | Legacy `sweep` resolves at SPA read time and stays raw in the store; normalization on next strip write | Keeps older host SPAs rendering unchanged | S:75 R:70 A:70 D:65 |
| 10 | Certain | Absent `glint` resolves as `motion === "sweep"`, not `true`, in both parsers | Resolves intake Open Question #13: a stored plain slide/cut explicitly opted out of the highlight; only behaviour-preserving reading honours "existing installs keep what they stored" | S:85 R:80 A:80 D:85 |
| 11 | Confident | Missing previous square: play fade/flash/wipe, skip glint, no re-seat | Mirrors today's early return; non-positional one-shots need no origin | S:55 R:90 A:75 D:70 |
| 12 | Confident | Evidence is a shell recording via `just demo`; the PR body notes the web lane cannot show shell-gated controls | Constitution § PR Evidence selection rule | S:75 R:85 A:75 D:70 |
| 13 | Certain | Memory updates land in `run-kit/desktop-shell`, `run-kit/ui/top-bar`, `run-kit/ui/dialogs-and-state` | Intake Affected Memory | S:80 R:90 A:85 D:80 |
| 14 | Certain | Unknown effect/motion ids still reject the whole SPA payload (older viewers fall back to defaults) | Accepted version-skew degrade | S:85 R:80 A:85 D:80 |

14 assumptions (9 certain, 5 confident, 0 tentative).
