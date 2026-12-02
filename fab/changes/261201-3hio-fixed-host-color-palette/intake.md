# Intake: Fixed, theme-independent host colors with a hue × lightness palette

**Change**: 261201-3hio-fixed-host-color-palette
**Created**: 2026-12-01

## Origin

Conversational. The change was synthesized from a design discussion (261201) that produced the committed design study `docs/wiki/host-color-studies.html` (commit 80d37670, indexed in `docs/specs/index.md` § Wiki as "Host Color Studies"; it holds a live A/B comparison and a Decisions table D1–D4 plus open items 5–7). Dispatched by `/fab-proceed` in promptless mode: no questions were asked at intake; open decisions are recorded as graded assumptions below.

> **Title idea**: Fixed, theme-independent host colors with a hue × lightness palette.
>
> **Problem**: The desktop app's host-switching strip (host squares in the titlebar) is very valuable, but the host color set is too small to tell hosts apart. The user has 6 hosts now and plans 6 more (12+). Today's Host color control offers only 9 hues (purple, violet, blue, red, green, teal, magenta, slate, amber) with no shades; the user's strip already shows two identical greens. The user wants multiple lightness options of the same hue so a host's *type* is visible (hue = type, lightness step = individual host within the type).
>
> **Decisions made (user)**: D1 host colors become completely independent of the theme (fixed OKLCH L, C, h per cell → one hex everywhere; no theme-mean L/C, no contrast nudge on the host color itself). D2 scope is host color only (sidebar row/group/workspace colors keep theme-adapted rendering; the host palette keeps accepting the shared vocabulary as aliases). D3 option A — lightness steps — chosen over option B (vivid vs muted). D4 low contrast → 1px inset outline, never a color shift. The top-bar wash and titlebar tint may still blend the (now fixed) host color into the chrome — only the background varies.
>
> **Open items to address in this change**: O1 light-step neighbor collisions; O2 picker UX redesign; O3 lightness-aware selection and clash detection; backend acceptance of new stored values with zero migration; `docs/specs/themes.md` update; Constitution § PR Evidence recordings (shell lane + web desktop/mobile).

## Why

**The pain.** The desktop shell's titlebar strip (`app/frontend/src/components/desktop-shell/host-squares.tsx`, `titlebar-strip.tsx`) is the user's primary way to tell hosts apart and switch between them, and it only works if every host's square is visibly distinct. Today:

1. **The set is too small.** `HOST_COLOR_FAMILIES` in `app/frontend/src/lib/host-colors.ts` offers 9 hues and no shades. With 6 hosts the user's strip already shows two identical greens; at the planned 12+ hosts the set is exhausted.
2. **The same color renders differently per host.** The host color is stored on the host (`instance_color` in that host's `~/.config/hexokit/config.yaml`, `app/backend/internal/settings/settings.go` ~line 464, `SetInstanceColor`), so every client reads the same *descriptor*. But the desktop shell does NOT render other hosts' squares from that descriptor: each host's SPA computes `stripeHex` via `deriveAccentHexes` (`app/frontend/src/instance-accent.ts`) using ITS OWN theme, reports it through `ShellAccentReporter` (`components/desktop-shell/accent-reporter.tsx`) → the `accent:set` bridge → the shell persists it as `accentColor` per host (`app/desktop/src/hosts.ts` `setHostAccentColor`). Hues are fixed OKLCH angles (`HUE_FAMILIES`, `app/frontend/src/themes.ts` ~line 474), but lightness and chroma come from the theme (`themeColorStats` averages ansi[1..6] OKLab L and chroma, chroma floored at 0.05; `colorValueToHex` renders at theme mean L ± 0.14 for the `-light`/`-dark` shades), and `adjustBorderForContrast` then nudges the stripe to ≥3:1 (`BORDER_MIN_CONTRAST`) against the chrome — which can collapse a dark shade toward normal on dark themes. So "blue" on a host with theme X and "blue" on a host with theme Y are different squares side by side.
3. **Selection and clash detection are hue-only.** `snapHostColor` collapses shades (the selected-swatch highlight loses the step), and `classifyHostHex`/`usedHostHues` classify other hosts' cached hexes by OKLCH hue only — two shades of one hue falsely clash, and the clash advisory cannot tell steps apart.

**If we don't fix it**, the strip stops doing its one job once the user passes ~9 hosts, and even below that the theme-derived rendering makes nominally different colors converge (or identical choices diverge) depending on which host's theme rendered them.

**Why this approach.** The design study compared two ways to grow the set with fixed values. Option A (12 hues ~30° apart + slate, × 4 lightness steps = 52 cells) lets hue carry host *type* and lightness carry the host within the type; a sample 12-host strip (4 types × 3 hosts) keeps a minimum OKLab ΔE ×100 of **12.0**. Option B (12 hues × vivid/muted = 24) was rejected: only 2 hosts per hue, so a 3rd host borrows a neighbor hue that reads as another type (sample strip min ΔE **6.3**), and muted cells crowd toward gray (red/rose muted ΔE 2.2). Fixing the values (D1) is what makes 52 cells usable at all: a theme-adapted cell would drift and the contrast nudge would merge steps. Scoping to host color only (D2) keeps the sidebar's theme-adapted tints — where following the theme helps, since row colors are tints blended into a surface — while the host square is an identity marker that must be stable.

## What Changes

### 1. A fixed host palette (new, frontend)

Add a fixed host palette module (extending or replacing `app/frontend/src/lib/host-colors.ts`) defining 13 columns × 4 steps = **52 cells**, each a fixed OKLCH (L, C, h) resolved to ONE sRGB hex, identical on every theme and every host. Starting values (from the design study; final values tunable, see § 6):

- **12 chromatic hues** ~30° apart, in this column order: red 25, orange 55, amber 85, lime 120, green 150, teal 185, cyan 215, blue 250, violet 278, purple 305, magenta 335, rose 5 — plus **slate** (neutral: chroma 0.02, hue 250).
- **4 lightness steps** (rows): L = **0.86 light / 0.74 mid-light / 0.62 mid-dark / 0.50 dark**.
- **Target chroma 0.17**, reduced into the sRGB gamut (the study reduces C by ×0.95 per iteration, up to 40 iterations, until in gamut; the existing `oklchToHexInGamut` in `themes.ts` uses ×0.92/≤20 — either is acceptable as long as the final hexes are pinned).

Reference hexes produced by the study's algorithm (C after gamut reduction in parentheses) — these are the starting point the implementation pins (as a literal table or as a computed table with a test asserting these values):

| Hue (h) | light 0.86 | mid-light 0.74 | mid-dark 0.62 | dark 0.50 |
|---|---|---|---|---|
| red (25) | `#ffbfb8` (C 0.075) | `#fd8079` (C 0.153) | `#da534f` (C 0.170) | `#b02a2d` (C 0.170) |
| orange (55) | `#fec29a` (C 0.087) | `#fa8927` (C 0.170) | `#ca6800` (C 0.153) | `#954d0c` (C 0.119) |
| amber (85) | `#ffc846` (C 0.153) | `#d5a21b` (C 0.146) | `#a87f09` (C 0.125) | `#7e5e02` (C 0.102) |
| lime (120) | `#c3e151` (C 0.170) | `#9eb919` (C 0.170) | `#7c9206` (C 0.146) | `#5b6c00` (C 0.119) |
| green (150) | `#73f094` (C 0.170) | `#47c86e` (C 0.170) | `#03a14a` (C 0.170) | `#107737` (C 0.132) |
| teal (185) | `#2aefdd` (C 0.146) | `#22c4b5` (C 0.125) | `#0e9b8f` (C 0.107) | `#04736a` (C 0.087) |
| cyan (215) | `#75e3fd` (C 0.107) | `#23bedc` (C 0.125) | `#0f96ae` (C 0.107) | `#056f82` (C 0.087) |
| blue (250) | `#aed5ff` (C 0.071) | `#61b0fe` (C 0.138) | `#1289e7` (C 0.170) | `#0765ae` (C 0.138) |
| violet (278) | `#c6cdfe` (C 0.068) | `#98a2fd` (C 0.132) | `#7177ea` (C 0.170) | `#5152c1` (C 0.170) |
| purple (305) | `#ddc4fd` (C 0.083) | `#c38efc` (C 0.162) | `#9e66d7` (C 0.170) | `#7a41af` (C 0.170) |
| magenta (335) | `#fdb6ed` (C 0.107) | `#ea7dd5` (C 0.170) | `#c158ae` (C 0.170) | `#9a3289` (C 0.170) |
| rose (5) | `#ffbcca` (C 0.079) | `#fc7a9d` (C 0.162) | `#d55078` (C 0.170) | `#ac2856` (C 0.170) |
| slate (250, C 0.02) | `#c7d2de` (C 0.020) | `#a2acb7` (C 0.020) | `#7d8792` (C 0.020) | `#5b646f` (C 0.020) |

The host palette is **separate from** the shared `HUE_FAMILIES` (which keep their theme-adapted rendering for sidebar rows, groups and workspaces — D2). Note the host palette's hue angles intentionally differ from the shared families in places (amber 85 vs 90, violet 278 vs 270, purple 305 vs 290, magenta 335 vs 330) and add three hues the shared set lacks (cyan 215, rose 5) or names differently (lime 120 ≈ shared `olive` 120).

### 2. Stored descriptors: new cell values + aliases (zero migration)

- **New cells** are stored in `instance_color` under a step-suffixed name, e.g. `blue-2` (the user's example). (Assumed: canonical form `{hue}-{step}` with step 1..4 = light, mid-light, mid-dark, dark — the user gave `blue-2` as an example of a step-suffixed name; exact naming is the implementer's call within that shape.)
- **Every existing stored value keeps working** and resolves to a host cell via aliases (D2): bare family names (`blue`), `-dark`/`-light` suffixed names (`blue-dark`, `blue-light`), legacy numeric indices (`"4"`), and legacy blends (`"1+3"`). Aliases are read-side only — a stored value is never rewritten until the user picks again (today's snap behaviour carries over).
- **Alias → step mapping** (user decision): `-light` → step 2 (mid-light, 0.74), plain/normal family names and legacy numeric/blend descriptors → step 3 (mid-dark, 0.62), `-dark` → step 4 (dark, 0.50). Step 1 (light, 0.86) is reachable only through the new `{hue}-1` values. <!-- clarified: user mapped light → 2, plain → 3, dark → 4 --> Shared family names map to the host column of the same name; shared `olive` maps to `lime`; legacy descriptors map through their shared family (`"1"`→red, `"1+3"`→orange, `"3"`→amber, `"1+2"`→olive→lime, `"2"`→green, `"6"`→teal, `"4"`→blue, `"4+5"`→violet, `"1+4"`→purple, `"5"`→magenta, `"3+4"`→slate). Numeric descriptors that map to no owned family (e.g. `"7"`, `"2+5"`) keep resolving to no color, as today.
- **Backend acceptance.** `instance_color` is validated by `validate.ValidateColorValue` (apply) and normalized by `validate.NormalizeColorValue` (tolerant read) in `app/backend/internal/validate/validate.go`; both use the closed set `colorFamilyNames` (11 families × {bare, `-dark`, `-light`}) plus the numeric/blend rule. New host cell values MUST be accepted for `instance_color`, and existing values MUST remain valid (zero migration). (Assumed: add a host-only superset validator/normalizer (e.g. ValidateHostColorValue/NormalizeHostColorValue = shared rule ∪ the 52 `{hue}-{step}` names ∪ the new bare hue names cyan/lime/rose) wired only into the instance_color registry entry (settings.go ~line 464–478) and icontint, so the shared window/session/server color handlers' closed set is unchanged per D2.) The closed-set posture (Constitution I — the value reaches the settings file) is preserved: the new names are enumerated, never pattern-accepted.

### 3. Rendering: host color resolves to the fixed hex everywhere (D1)

- `deriveAccentHexes` (`app/frontend/src/instance-accent.ts`): `stripeHex` becomes the cell's **fixed hex** — no `colorValueToHex(value, theme.palette)`, no theme-mean L/C, and **no `adjustBorderForContrast`** on the host color. `washHex` (`INSTANCE_WASH_RATIO = 0.065`) and `titlebarHex` (`INSTANCE_TITLEBAR_RATIO = 0.35`) still blend the now-fixed host hex into the theme's chrome (`bgChrome`) — only the background varies.
- Consumers of `stripeHex` (`app.tsx` top-bar stripe/wash in browsers, `components/desktop-shell/titlebar-strip.tsx` active square + strip light `--rk-acc`, `components/settings-strip-prefs.tsx` effect preview, `ShellAccentReporter`) therefore all receive the fixed hex. The shell's per-host `accentColor` cache converges to the fixed hex as each host (running this version) is opened and reports it — so the same cell reads identically across hosts with different themes.
- **HOST hostname is plain text** (user decision): `components/sidebar/host-panel.tsx` (~line 65) stops tinting the hostname with `stripeHex` and renders it in normal text color like everything else. Host color appears only as color fills (squares, strip light, the top-bar stripe/wash), never as text color. <!-- clarified: user — "Host name should just use normal text like everything else" -->
- The browser top-bar 2px stripe uses the exact fixed hex with no treatment (it is a color bar, not text).
- `InstanceAccentProvider` (`contexts/instance-accent-context.tsx`) currently snaps the stored value to the 9-hue set only in the shell; with every alias mapping to an exact cell the "displayed" value becomes the resolved cell in both browser and shell. (Assumed: the fixed rendering applies in browsers too (D1 says independent of the theme everywhere), not only in the shell.)
- **PWA icon tint (backend).** `app/backend/internal/icontint/icontint.go` `familyHexByValue` maps each descriptor to a default-dark-theme hex for the Dock/Cmd-Tab icon and favicon tint (`icontint.Resolve`, used by `api/pwa.go`). It MUST resolve the new `{hue}-{step}` values (otherwise a new pick tints nothing), and should use the same fixed hexes so the icon matches the square. (Assumed: icontint's table is replaced by the fixed host palette (52 cells + aliases), mirrored Go↔TS with a parity test, following the existing mirror pattern.)

### 4. Low contrast → 1px inset outline, never a color shift (D4)

When a host square's WCAG contrast against the chrome is **below 2:1**, draw a **1px inset outline** — a light outline on dark chrome, a dark outline on light chrome — and keep the fill color exact. The study's rendering: `box-shadow: inset 0 0 0 1px rgba(255,255,255,.45)` when the chrome's relative luminance < 0.2, else `inset 0 0 0 1px rgba(0,0,0,.35)`. With option A values, **0/52** cells need it on dark chrome (`#1a1b20`) or dim (`#2b2d33`); **21/52** do on light chrome (`#eceae4`) — all 13 light-step cells plus amber, lime, green, teal, cyan, blue, violet and slate mid-light; **13/52** on white (`#ffffff`, the light step). Applies to the strip squares (`host-squares.tsx`, `rk-strip-sq` in `globals.css`) and to the picker cells (§ 5). (Assumed: the outline also applies to picker cells and the strip-dropdown/host-menu edge bars only where they render a square swatch; the native shell menu is not changed.)

### 5. Picker redesign — Settings → Appearance → Host color (O2)

Replace the one-row, 9-swatch `HostColorControl` (`app/frontend/src/components/settings-host-color.tsx`) with:

- **A hue × lightness grid**: hues as columns (13, in § 1 order), steps as rows (light → dark). Each cell is a radio (`role="radio"` within a `radiogroup`), `data-color-value` = its stored descriptor, with an accessible name naming hue + step (and "used by …" when applicable). Keyboard-first (Constitution V): arrow-key navigation across the grid. (Assumed: roving tabindex with arrow keys across rows/columns; Tab enters/leaves the grid as one stop.)
- **A None option** (clears `instance_color` → colorless host), as today.
- **A real-size preview of the whole strip** with all hosts: in the shell, every connected host's square (from `useShellServers()` `accentColor`) at true strip size, with this host's square showing the candidate/selected cell, on the current chrome, with the § 4 outline rule. (Assumed: in browsers (no host list) the preview shows this host's square alone.)
- **Host numbers on cells already used by other connected hosts** — shell only (browsers have no host list): a used cell shows that host's strip number (its position digit, the same digit the strip shows), replacing today's monograms. Label ink is theme-independent: black or white chosen from the fixed cell hex. <!-- clarified: user — squares carry only numbers, only in some cases (drag, settings page), theme-independent -->
- **Strip square labels unchanged in timing**: the strip keeps showing a square's digit only on hover, the key-hint chord, and drag; the digit ink becomes black/white from the fixed hex (theme-independent).
- **Clash advisory, never a block**: picking a cell another connected host uses shows an advisory (today's `hostColorClashMessage` copy pattern: "Same color as {names}. Pick another so the squares stay distinct."). Same hue at a different step is the intended "same type" use and is NOT a clash.
- The **HOST-panel swatch popover** (`components/sidebar/host-panel.tsx` → `SwatchPopover` with `hostColorSet`, `components/swatch-popover.tsx`, `HOST_COLOR_ROW`) shares the host color set today and must offer the same 52 cells (same descriptors, same selection semantics). (Assumed: the HOST-panel popover's host mode switches to the same hue × step grid (compact) rather than being removed.)
- **Mobile** (Settings is web UI → desktop and mobile viewports): 13 columns × coarse 32px targets (≥416px + gaps) do not fit 375px. (Assumed: on narrow/coarse viewports the grid adapts (e.g. transposes to steps as columns / hues as rows, or scrolls horizontally inside the row) with no horizontal page scroll.)

### 6. Light-step neighbor collisions (O1)

The light step (L 0.86) holds little chroma after gamut reduction, so adjacent hues nearly collide. Light-step neighbor ΔE ×100 with the starting values: **rose/red 2.8, red/orange 4.2, blue/violet 3.4, violet/purple 3.7**, purple/magenta 5.5, magenta/rose 5.6, cyan/blue 6.4 (all other light neighbors ≥ 7.6). For comparison, mid-light neighbors are ≥ 5.5, mid-dark ≥ 5.5, dark ≥ 4.5 (teal/cyan). The study offered two remedies: tune hue angles or chroma per cell, or advise against light shades of neighboring hues for different types. (Assumed: tune per-cell values (hue angle / chroma) in the light step to raise the worst light-step neighbor ΔE, keeping the study values elsewhere; pin the result with a unit test that reports the minimum neighbor ΔE per step; picker guidance is a fallback, not a substitute.)

### 7. Lightness-aware selection and clash detection (O3)

- **Selection highlight**: `snapHostColor` today collapses to one of 9 families, losing the step. Replace with a resolver that maps any stored descriptor (new cell value or alias) to its exact **(hue, step) cell**, so the selected cell in the grid is the actual stored step.
- **Other hosts' colors**: `classifyHostHex`/`usedHostHues` classify each other host's cached `accentColor` hex by hue only. With fixed values, a hex maps back to an exact cell. Alternatively hosts could report their descriptor alongside the hex. (Assumed: map hex → cell by exact match first, then nearest cell by full OKLab distance (lightness-aware) so hexes cached from older host versions or previous palette tunings still land on a sensible cell; no bridge/hosts.json change. Rejected for now: extending accent:set to carry the descriptor, which requires a shell (app/desktop) + bridge + hosts.json schema change and still leaves older shells hex-only.)
- `usedHostHues` becomes per-cell (key = hue + step); the clash advisory fires only for the same cell, not the same hue.

### 8. Spec and docs

- `docs/specs/themes.md` currently says owned families render theme-adapted (§ Owned hue families / § Theme adaptation / § Shade axis). Add that **host colors are a fixed, theme-independent palette** (52 cells, values, aliases, outline rule) distinct from the theme-adapted owned families.
- Memory hydrate later (hydrate stage), see § Affected Memory.

### 9. PR evidence (Constitution § PR Evidence)

- **Shell lane**: the strip squares are a desktop-shell visible change → a `just demo` recording with a spec under `app/desktop/tests/demo/` (the existing `shell-strip-host-squares.demo.ts` is the natural base) showing multiple hosts with distinct fixed cells, incl. same-hue different-step squares and the outline on light chrome. Before/after.
- **Web lane**: the Settings → Appearance → Host color picker is web UI → `just demo` desktop (1280×800) + mobile (375×812) recordings of the grid, selection, None, preview and clash advisory. Before/after.
- Tests: Vitest unit tests for the palette table, aliases, cell resolver, hex → cell classification, per-cell clash, outline predicate; Go tests for the host validator/normalizer and icontint resolution; Playwright e2e for the picker (with JSDoc intent comments per Constitution § Test Intent Comments).

### 10. Auto color for hosts with none (user decision)

When a host with no `instance_color` is opened in the desktop app, the host's SPA picks a **uniformly random cell** from the 52 and saves it to that host's `instance_color` through the existing settings API (durable before acknowledged — Constitution II; every client then sees it). Pick blindly: no clash avoidance against other hosts. **Never overwrite** — it fires only when no color is set; the user can change it anytime. Hosts only ever opened in a browser keep no color until one is picked. This reverses the earlier "no derived default — a fresh instance starts with no accent until the user picks one" rule (`instance-accent.ts` header comment) and, for hosts opened in the app, removes the near-black square the shell shows for a colorless host. <!-- clarified: user chose random, blind, desktop-app trigger, only if no color is present -->

## Affected Memory

- `run-kit/ui/visual-design`: (modify) § Instance Accent — fixed host palette (52 cells, values, aliases), `deriveAccentHexes` without theme L/C or contrast nudge, the outline rule; § Host color set rewritten for the hue × step grid and per-cell clash detection
- `run-kit/ui/dialogs-and-state`: (modify) Settings → Appearance → Host color row — grid picker, strip preview, monograms, None, clash advisory, mobile layout; HOST-panel popover host mode
- `run-kit/ui/top-bar`: (modify) Desktop-Shell Titlebar Strip host squares — fixed hexes and the <2:1 inset outline
- `run-kit/configuration`: (modify) `instance_color` row — accepted vocabulary (host cell values + aliases) and the host-only validator/normalizer
- `run-kit/pwa-and-push`: (modify) PWA identity assets — icon tint resolves through the fixed host palette
- `run-kit/desktop-shell`: (modify) `accentColor` semantics — the reported hex is now the fixed host cell hex (theme-independent)

## Impact

- **Frontend**: `src/lib/host-colors.ts` (palette, aliases, resolver, classification, clash), `src/instance-accent.ts` (`deriveAccentHexes`), `src/contexts/instance-accent-context.tsx` (displayed/snap logic), `src/components/settings-host-color.tsx` (grid picker + preview), `src/components/swatch-popover.tsx` + `src/components/sidebar/host-panel.tsx` (host mode), `src/components/desktop-shell/host-squares.tsx` + `src/globals.css` (`rk-strip-sq` outline), possibly `src/components/desktop-shell/titlebar-strip.tsx` (dropdown edge bars), `src/themes.ts` only for shared helpers (OKLCH conversions, contrast) — shared family rendering unchanged (D2). Tests alongside.
- **Backend (Go)**: `internal/validate/validate.go` (host-only superset validator/normalizer), `internal/settings/settings.go` (`instance_color` registry entry wiring), `internal/icontint/icontint.go` (fixed palette table + resolution), `api/pwa.go` (only if the resolver signature changes). Tests alongside.
- **Desktop shell (`app/desktop/src/`)**: no change expected — `accent:set` stays hex-only and `hosts.json` `accentColor` is unchanged in shape.
- **Docs**: `docs/specs/themes.md`.
- **Out of scope**: a cached square refreshing only after that host is opened in the app (user: "let it be — the next click on that host fixes it"). The colorless-host near-black square is addressed by § 10 for hosts opened in the app.
- **Compatibility**: zero migration — every existing `instance_color` value still validates and renders (as its alias cell). A config written with a new `{hue}-{step}` value read by an older rk binary fails its tolerant read (treated as no color) — acceptable downgrade behaviour. Hosts not yet upgraded keep reporting theme-derived hexes until upgraded and opened; the hex → nearest-cell classification tolerates them.
- **Constitution**: IV (no new settings surface — the existing Host color row is reworked in place), V (grid keyboard-navigable; Settings already palette-reachable), I (closed-set validation preserved), § PR Evidence (shell + web lanes), § Test Intent Comments.

## Open Questions

- Final per-cell values for the light step (O1): how far to tune hue/chroma, and what minimum neighbor ΔE counts as "distinct enough"?
- Exact stored-name scheme for new cells (`blue-2` vs `blue-mid-light` etc.) and whether a cell that coincides with an alias (e.g. blue mid-light ← `blue`/`"4"`) should write the alias or the new name.
- Mobile layout of the 13 × 4 grid at 375px.

## Clarifications

### Session 2026-12-01

| # | Question | Answer |
|---|----------|--------|
| 17 | Which step do the existing `-light` / plain / `-dark` shades map to? | light → 2, plain → 3, dark → 4 |
| 23 | Should the HOST hostname tint and the stripe get a legibility treatment? | Hostname uses normal text like everything else (tint removed) |
| 10, 26 | Labels inside squares? | Numbers only, only in some cases (drag, settings page), theme-independent ink |
| 24 | Fix stale cached squares now? | No — the next click on that host fixes it |
| 25 | Auto color for new hosts — when? | Random, blind pick when a host with no color is opened in the desktop app; never overwrite |
| 4 | 4, 5 or 6 lightness steps? | Keep 4 (after comparing the 5- and 6-step variants) |

### Session 2026-12-01 (bulk confirm)

| # | Action | Detail |
|---|--------|--------|
| 4 | Confirmed | — |
| 10 | Confirmed | — |
| 11 | Confirmed | — |
| 12 | Confirmed | — |
| 13 | Confirmed | — |
| 15 | Confirmed | — |
| 16 | Confirmed | — |
| 17 | Confirmed | — |
| 18 | Confirmed | — |
| 19 | Confirmed | — |
| 20 | Confirmed | — |
| 21 | Confirmed | — |
| 22 | Confirmed | — |
| 27 | Confirmed | — |

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Host colors become fixed values independent of the theme: fixed OKLCH L, C, h per cell → one hex everywhere; no theme-mean L/C and no contrast nudge (`adjustBorderForContrast`) on the host color itself | Discussed — user decision D1 | S:95 R:70 A:90 D:90 |
| 2 | Certain | Scope is host color only; sidebar row/group/workspace colors keep theme-adapted rendering; "blue" on a row and on a host square may differ | Discussed — user decision D2, visible consequence explicitly accepted | S:95 R:75 A:90 D:90 |
| 3 | Certain | Option A lightness steps (hue = host type, step = host within type) over option B vivid/muted | Discussed — user decision D3, backed by study evidence (sample strip min ΔE 12.0 vs 6.3) | S:95 R:60 A:90 D:95 |
| 4 | Confident | Starting palette: 12 hues (red 25, orange 55, amber 85, lime 120, green 150, teal 185, cyan 215, blue 250, violet 278, purple 305, magenta 335, rose 5) + slate (C 0.02, h 250); L 0.86/0.74/0.62/0.50; target C 0.17 gamut-reduced; 52 cells | Clarified — user confirmed 4 steps after comparing 4/5/6-step variants | S:95 R:80 A:75 D:70 |
| 5 | Certain | Low contrast (< 2:1 vs chrome) → 1px inset outline (light on dark chrome, dark on light chrome); fill color stays exact | Discussed — user decision D4 with study's exact rule | S:95 R:80 A:90 D:90 |
| 6 | Certain | Top-bar wash and titlebar tint keep blending the (now fixed) host hex into the chrome | Discussed — user stated only the background varies | S:90 R:85 A:90 D:90 |
| 7 | Certain | Existing stored values (`blue`, `blue-dark`/`-light`, `"4"`, `"1+3"`) keep working as aliases rendered via the fixed host palette; zero migration, no rewrite until the user picks again | Discussed — D2 + "existing values must remain valid (zero migration)"; matches today's snap-without-rewrite behaviour | S:90 R:65 A:85 D:85 |
| 8 | Certain | Update `docs/specs/themes.md` to state host colors are fixed/theme-independent; memory hydrated at the hydrate stage | Discussed — listed explicitly as an item for this change | S:90 R:90 A:90 D:90 |
| 9 | Certain | PR evidence: `just demo` shell-lane recording for the strip squares plus web desktop + mobile recordings for the picker, before/after | Constitution § PR Evidence; user named both lanes | S:90 R:85 A:95 D:90 |
| 10 | Confident | Picker: hue × step grid (hues as columns, steps as rows), real-size whole-strip preview, other hosts' strip numbers on cells they use (shell only; black/white ink from the fixed hex), None option, clash advisory never a block | Clarified — user changed to numbers instead of monograms | S:95 R:75 A:70 D:70 |
| 11 | Certain | Selection and clash detection become per-cell (hue + step); same hue at a different step is not a clash | Clarified — user confirmed | S:95 R:80 A:75 D:80 |
| 12 | Certain | PWA icon tint (`internal/icontint` `familyHexByValue`) switches to the fixed host palette so new values tint and the icon matches the square; Go↔TS mirror with a parity test | Clarified — user confirmed | S:95 R:80 A:80 D:75 |
| 13 | Certain | Fixed rendering applies in browsers too (top-bar stripe/wash, HOST tint), not only in the shell | Clarified — user confirmed | S:95 R:80 A:75 D:75 |
| 14 | Certain | Grid is keyboard-navigable (roving tabindex + arrow keys, one Tab stop) with accessible names naming hue + step | Constitution V keyboard-first; existing radiogroup pattern in `HostColorControl` | S:70 R:85 A:95 D:85 |
| 15 | Confident | No desktop-shell (`app/desktop/src/`) or bridge change: `accent:set` stays hex-only, `hosts.json` `accentColor` unchanged | Clarified — user confirmed | S:95 R:70 A:75 D:65 |
| 16 | Confident | Stored form for new cells is `{hue}-{step}` (e.g. `blue-2`, step 1..4 = light → dark), accepted by a host-only superset validator/normalizer wired into `instance_color` (and icontint) only, leaving the shared tmux color closed set unchanged | Clarified — user confirmed | S:95 R:45 A:65 D:55 |
| 17 | Confident | Alias → step mapping: `-light` → step 2, plain/legacy → step 3, `-dark` → step 4; `olive` → lime; new picks always write the `{hue}-{step}` name | Clarified — user changed to light 2, plain 3, dark 4 | S:95 R:75 A:65 D:50 |
| 18 | Confident | O1: tune light-step cells (hue angle and/or chroma) to raise the worst neighbor ΔE (rose/red 2.8, blue/violet 3.4, violet/purple 3.7), pinned by a unit test reporting min neighbor ΔE per step; picker guidance only as a supplement | Clarified — user confirmed | S:95 R:65 A:45 D:45 |
| 19 | Confident | O3: map other hosts' cached hexes to a cell by exact match, else nearest cell by full OKLab distance; reporting the descriptor over the bridge is not done | Clarified — user confirmed | S:95 R:65 A:60 D:45 |
| 20 | Confident | The HOST-panel swatch popover's host mode offers the same 52-cell grid (compact) rather than being removed or kept at one row | Clarified — user confirmed | S:95 R:80 A:65 D:55 |
| 21 | Confident | Mobile (375px): the 13 × 4 grid adapts (transpose or contained horizontal scroll) with no page-level horizontal scroll | Clarified — user confirmed | S:95 R:85 A:70 D:45 |
| 22 | Certain | Whole-strip preview shows all connected hosts in the shell, and this host's square alone in browsers | Clarified — user confirmed | S:95 R:85 A:80 D:70 |
| 23 | Certain | HOST hostname renders as plain text (host-color tint removed); host color is never used as a text color | Clarified — user decision: "should just use normal text like everything else" | S:95 R:85 A:85 D:85 |
| 24 | Certain | Out of scope: a cached square refreshing only after that host is opened; the colorless-host near-black square is covered by the auto color (#25) | Clarified — user: "let it be — the next click on that host fixes it" | S:95 R:80 A:85 D:85 |
| 25 | Certain | Auto color: a host with no `instance_color`, opened in the desktop app, picks a uniformly random cell (no clash avoidance) and saves it via the existing settings API; never overwrites an existing color; browser-only hosts stay colorless | Clarified — user decision (random/blind, desktop-app trigger, only if no color present) | S:95 R:75 A:85 D:80 |
| 26 | Certain | Strip squares keep showing digits only on hover / key-hint chord / drag; digit ink becomes black/white from the fixed hex (theme-independent) | Clarified — user: numbers only in some cases, theme-independent | S:95 R:85 A:85 D:85 |
| 27 | Confident | Browser top-bar 2px stripe uses the exact fixed hex with no legibility treatment | Clarified — user confirmed | S:95 R:85 A:65 D:65 |

27 assumptions (17 certain, 10 confident, 0 tentative, 0 unresolved).
