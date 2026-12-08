# Intake: Titlebar Strip — Harlequin, Rays and the Glint Switch

**Change**: 261208-0tlp-titlebar-strip-harlequin-glint
**Created**: 2026-12-08

## Origin

Conversational. The user reviewed a live design study published as an artifact (https://claude.ai/artifact/DvhD7SC88xhSV3gYCGHMSQ, "Host Strip Effects") and approved its shape. `/fab-proceed` dispatched this intake promptless from a synthesized description of that conversation:

> Titlebar strip — two new effects and a Glint-switch motion model. Grow `strip.effect` from 7 to 9 with Harlequin and Rays; reduce motions to five (`cut`, `fade`, `slide`, `flash`, `wipe`) and add a composable boolean `strip.glint` (default true) that fires the existing sweep highlight on every switch. A stored `sweep` keeps working as `slide` + glint on. Fresh installs default to `slide` + glint (today's Slide + sweep look).

Decisions taken in the conversation (all reproduced below as Certain/Confident assumptions):

- Harlequin tile is a **fixed 12px constant**, not a user setting (the study's "Diamond" slider existed only to pick the value).
- **Wipe always travels left→right**, regardless of which direction the switch went.
- **Glint is a composable boolean, not a motion.**
- Rejected: a **Trail** motion (dropped from the study — "it never read as its own motion"); **Glint as its own motion**; keeping **sweep** as a separate motion (it duplicated slide + glint); a **per-user Harlequin tile-size** setting.
- Accepted version-skew degrade: an unknown effect/motion id still rejects the whole strict payload, so an older host SPA viewing a store holding `harlequin`/`rays`/`fade`/`flash`/`wipe` falls back to its own defaults until updated.

## Why

The titlebar strip (the 28px band the desktop shell draws above the top bar, lit from the active host square) offers seven effects and three motions (`slide`, `sweep`, `cut`). Two problems:

1. **The motion set conflates two axes.** `sweep` is "slide plus a one-shot highlight" — it is not a different way for the light to arrive, it is slide with an ornament. Every new arrival style (fade, flash, wipe) would need a "+ sweep" twin to offer the highlight, doubling the chip row. Splitting the highlight into its own boolean (`strip.glint`) makes the motion row purely "how the light arrives" and lets the highlight compose with any of them.
2. **The effect palette lacks a geometric/pattern treatment and a radiant one.** Harlequin (diamond lattice) and Rays (conic fan from the square) were designed and judged in the study alongside the shipped seven.

If we don't do this, adding any new motion means multiplying chips, and the "sweep" name keeps reading as a peer of "slide" when it is a superset of it.

Why this approach: the study rendered the shipped CSS verbatim next to the new candidates, so the visuals are already reviewed. Keeping the `--rk-ax`/`--rk-dx`/`--rk-acc` @property model means both new effects slide/fade with every motion for free. Resolving legacy `sweep` to `slide` + glint keeps every saved preference rendering identically.

## What Changes

### 1. Effect and motion sets (both strict parsers gate on them — change together)

`app/frontend/src/lib/shell-strip.ts` and `app/desktop/src/prefs.ts` (mirrors; Electron main cannot import the SPA bundle):

```ts
export const STRIP_EFFECTS = [
  "glow", "livery", "halftone", "hex", "scan", "edge", "harlequin", "rays", "flat",
] as const;                                   // display/grid order — flat stays last
export const STRIP_MOTIONS = ["cut", "fade", "slide", "flash", "wipe"] as const;

export const DEFAULT_STRIP_EFFECT: StripEffect = "glow";
export const DEFAULT_STRIP_MOTION: StripMotion = "slide";
export const DEFAULT_STRIP_GLINT = true;
```

`sweep` is no longer in `STRIP_MOTIONS` (it is not offered in Settings) but remains an **accepted legacy stored value** — see § 3.

### 2. New pref `strip.glint` (boolean, default `true`)

- Desktop store shape: `strip: { effect: StripEffect; motion: StripMotion | "sweep"; glint: boolean }` (or equivalent typing that keeps `sweep` readable — see § 3).
- `parsePrefs` (desktop, per-key fallback): `glint` absent or non-boolean → `DEFAULT_STRIP_GLINT` without discarding the other keys (existing per-key discipline).
- `setPref(dir, "strip.glint", value)`: accepts only a boolean; anything else returns `null` (nothing written).
- Broadcast: `strip.glint` goes out on `prefs:changed` like the other strip keys (`prefChangeChannels` default branch — no change needed there beyond confirming).
- SPA bridge (`app/frontend/src/lib/shell.ts`): `setShellPref` widens to accept `"strip.glint"` with a boolean value (keep it type-narrowed — e.g. overloads or a key→value map type; no `as` casts per code-quality). `getShellStripPrefs` / `onShellPrefsChange` keep delegating to `parseStripPrefs`.
- SPA `parseStripPrefs` (strict): still requires `effect` and `motion` and rejects the whole payload on an unknown effect/motion id; **tolerates** an added `glint` key; `glint` absent (older shell) → `true`; `glint` present but non-boolean → reject the payload (strict, like the other fields) <!-- assumed: non-boolean glint rejects the payload in the SPA's strict parser, matching how it treats a malformed effect/motion; the desktop parser instead falls back per key -->.

### 3. Legacy `sweep` compatibility — no saved preference may change behaviour

A stored `motion: "sweep"` MUST render exactly as today: the slide transition plus the sweep highlight. It resolves as **motion `slide` + glint on**.

Placement of the resolution <!-- assumed: resolve at read time on the SPA side and leave the stored value raw until the next strip write; normalizing on desktop load would change what older host SPAs (which still understand `sweep`) render -->:

- **Desktop store** keeps accepting `"sweep"` on read (`parsePrefs`) and on write (`setPref("strip.motion", "sweep")` — an older host SPA's Settings still writes it), and stores/broadcasts it raw, so older host SPAs that understand `sweep` keep rendering it.
- **Normalize on the next new-style write**: when the stored motion is `sweep` and `setPref` receives `strip.motion` (any of the five) or `strip.glint`, it first rewrites motion `sweep` → `slide` and glint → `true`, then applies the incoming key. So a user who toggles Glint off while `sweep` is stored ends with `{ motion: "slide", glint: false }`, not a silently-ignored toggle.
- **SPA** `parseStripPrefs` accepts `"sweep"` and returns the resolved shape `{ motion: "slide", glint: true }` (a stored `sweep` wins over any stored `glint` value — `sweep` by definition carries the highlight). Expose a small pure helper (e.g. `resolveLegacyMotion`) so it is unit-testable.
- Settings therefore shows **Slide** pressed and **Glint highlight** checked for a stored `sweep`.

### 4. Defaults and reduced motion

- Fresh install: `DEFAULT_STRIP_MOTION = "slide"`, `DEFAULT_STRIP_GLINT = true` → visually today's Slide + sweep arrival. Existing installs keep whatever they stored (a stored `slide` with no `glint` key reads glint `true` — **note**: this adds the highlight for installs that explicitly chose plain "Light slides" before, because absence cannot be distinguished from a fresh install. See Open Questions / Assumption #13).
- `effectiveMotion(motion, reduced)` still returns `cut` under `prefers-reduced-motion`. Add `effectiveGlint(glint, reduced)` → `false` when reduced. Reduced motion suppresses glint entirely (no sweep overlay ever fires).

### 5. Harlequin effect (new) — `globals.css`

A repeating diamond lattice: one accent colour (`--rk-acc`) masked through a tiled rotated-square checker — diamond faces ~78% alpha, corner triangles ~20% alpha, a bright 0.8-unit hairline on every diagonal edge — intersected with the radial fade anchored at `var(--rk-ax)`. Implemented like the hex mesh (background + SVG mask + radial mask, `mask-composite: intersect`). Tile is a fixed **12px** constant (no CSS var knob). Reference CSS from the study (replace `var(--hara-size, 12px)` with `12px`):

```css
.rk-strip-fx-harlequin .rk-strip-layer {
  background: var(--rk-acc);
  mask:
    url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 20 20'%3E%3Crect width='20' height='20' fill='%23fff' opacity='0.2'/%3E%3Cpath d='M10 0.5 19.5 10 10 19.5 0.5 10z' fill='%23fff' opacity='0.78'/%3E%3Cpath d='M10 0.5 19.5 10 10 19.5 0.5 10z' fill='none' stroke='%23fff' stroke-width='0.8'/%3E%3C/svg%3E")
      0 0 / 12px 12px repeat,
    radial-gradient(
        farthest-side at var(--rk-ax) 50%,
        #000 0,
        #000 24%,
        rgba(0, 0, 0, 0.5) 58%,
        transparent 92%
      )
      0 50% / calc(var(--rk-ax) + max(420px, 75%)) 150px no-repeat;
  mask-composite: intersect;
}
```

Note: Harlequin draws on `.rk-strip-layer` itself (not `::before`), so the fade/wipe one-shots on the layer (§ 8) apply to it directly. The 12px value should be a named constant in the CSS comment or a custom property declared once (code-quality: no magic numbers) — e.g. `--rk-harlequin-tile: 12px` on the effect rule.

### 6. Rays effect (new) — `globals.css`

`repeating-conic-gradient` thin rays anchored at the active square centre, radially masked and faded, with a faint core wash on `::before`. Same `--rk-ax` anchor so it slides/fades with every motion. Reference CSS from the study:

```css
.rk-strip-fx-rays .rk-strip-layer {
  background: repeating-conic-gradient(
    from -14deg at var(--rk-ax) 50%,
    color-mix(in srgb, var(--rk-acc) 78%, transparent) 0deg 1.2deg,
    transparent 1.2deg 7.6deg
  );
  mask: radial-gradient(
      farthest-side at var(--rk-ax) 50%,
      #000 0,
      rgba(0, 0, 0, 0.55) 38%,
      transparent 88%
    )
    0 50% / calc(var(--rk-ax) + max(470px, 78%)) 190px no-repeat;
}
.rk-strip-fx-rays .rk-strip-layer::before {
  background: radial-gradient(
      farthest-side at var(--rk-ax) 50%,
      color-mix(in srgb, var(--rk-acc) 26%, transparent) 0%,
      transparent 100%
    )
    0 50% / calc(var(--rk-ax) + max(300px, 75%)) 120px no-repeat;
}
```

Caveat for apply: the layer's `mask` also clips its `::before` (a mask on an element applies to its pseudo-children), so the core wash is radially masked too — that is how the study rendered it and is the approved look.

### 7. Nameplate halo list

Both new effects join the textured-treatment text-shadow halo:

```css
.rk-strip-fx-halftone .rk-strip-nameplate,
.rk-strip-fx-hex .rk-strip-nameplate,
.rk-strip-fx-scan .rk-strip-nameplate,
.rk-strip-fx-harlequin .rk-strip-nameplate,
.rk-strip-fx-rays .rk-strip-nameplate { text-shadow: 0 0 2px var(--rk-strip-bg), 0 0 5px var(--rk-strip-bg), 0 0 9px var(--rk-strip-bg), 0 0 14px var(--rk-strip-bg); }
```

### 8. Motion behaviours (`globals.css` + `titlebar-strip.tsx`)

Every host switch is a cross-view detach/attach; the newly shown view receives `onShellAttached(previousId)`. All motion one-shots fire from that path.

| Motion | Position/colour | One-shot |
|---|---|---|
| `cut` | instant (no transition class) | none |
| `fade` | cut | `.rk-strip-layer` animates opacity 0→1, 0.5s ease-out |
| `slide` | today's `@property` transition (`--rk-ax`/`--rk-dx` 0.6s `cubic-bezier(0.2,0.8,0.2,1)`, `--rk-acc` 0.6s ease) — only motion with the transition class | none |
| `flash` | cut | a new full-band overlay `.rk-strip-flash` (accent 42% wash) pulses once, 0.55s ease-out (0% → opacity 0, 18% → 1, 100% → 0) |
| `wipe` | cut | `.rk-strip-layer` clip-path curtain `inset(0 100% 0 0)` → `inset(0 0 0 0)`, 0.55s `cubic-bezier(0.3,0.7,0.2,1)` — **always left→right** |
| glint (composable) | — | existing `.rk-strip-sweep` overlay animates from the old square (`--rk-from`), 0.9s — fires for **any** motion (including `cut`) whenever effective glint is on |

Reference CSS from the study (rename to the codebase's `rk-strip-*-go` convention):

```css
.rk-strip-flash { position: absolute; inset: 0; pointer-events: none; opacity: 0;
  background: color-mix(in srgb, var(--rk-acc) 42%, transparent); }
.rk-strip-flash.rk-strip-flash-go { animation: rk-strip-flash 0.55s ease-out both; }
@keyframes rk-strip-flash { 0% { opacity: 0; } 18% { opacity: 1; } 100% { opacity: 0; } }

.rk-strip-layer.rk-strip-fade-go { animation: rk-strip-fade 0.5s ease-out both; }
@keyframes rk-strip-fade { 0% { opacity: 0; } 100% { opacity: 1; } }

.rk-strip-layer.rk-strip-wipe-go { animation: rk-strip-wipe 0.55s cubic-bezier(0.3, 0.7, 0.2, 1) both; }
@keyframes rk-strip-wipe { from { clip-path: inset(0 100% 0 0); } to { clip-path: inset(0 0 0 0); } }
```

CSS class changes:
- `.rk-strip-motion-slide, .rk-strip-motion-sweep { transition: … }` → `.rk-strip-motion-slide { transition: … }` (the root only ever carries one of the five `rk-strip-motion-*` classes; `sweep` has resolved to `slide` before render).
- The `/* One-shot sweep highlight on a host switch (motion: sweep). */` comment becomes the glint overlay's description; the overlay CSS and keyframes are reused unchanged.
- Update the "Reduced motion needs no media query here" comment to cover glint and the new one-shots (they never fire because effective motion is `cut` and effective glint is `false`).

`titlebar-strip.tsx`:
- Root className: `rk-strip-fx-${effect}` (unchanged wiring, two more values) and `rk-strip-motion-${appliedMotion}` (five values).
- Add a `flashRef` overlay `<div aria-hidden="true" className="rk-strip-flash" onAnimationEnd={…remove go class} />` beside the sweep overlay; give the layer a ref and an `onAnimationEnd` that removes `rk-strip-fade-go` / `rk-strip-wipe-go`.
- `onShellAttached` effect: currently returns early for `cut` and only seats for slide/sweep. New logic — subscribe unless **both** effective motion is `cut` **and** effective glint is off. On attach: find the previous square, compute `fromAx`; if motion is `slide`, do today's `rk-strip-notrans` re-seat of `--rk-ax`/`--rk-acc` at the previous square then measure (transition slides it); otherwise just set the new values (`--rk-acc` = `stripeHex`, `measureLight()`). Then: if glint → restart `rk-strip-sweep-go` on the sweep overlay with `--rk-from = fromAx`; if `fade` → restart `rk-strip-fade-go` on the layer; if `flash` → restart `rk-strip-flash-go` on the flash overlay; if `wipe` → restart `rk-strip-wipe-go` on the layer. Restart = remove class, force reflow (`void el.offsetWidth`), add class (existing pattern). Keep the restart helper small (no god function; code-quality > 50 lines).
- If the previous square can't be found (host removed), still play the non-positional one-shots for fade/flash/wipe; glint needs `fromAx`, so skip glint in that case <!-- assumed: no previous square → skip glint (no origin to sweep from) but still play fade/flash/wipe -->.
- Update the component's header doc comment (it names `strip.motion` and "slide from that square — absent the signal it cuts").

### 9. `use-strip-prefs.ts`

`StripPrefsState` gains:

```ts
glint: boolean;          // stored glint (resolved: stored `sweep` → true)
appliedGlint: boolean;   // effective: false under prefers-reduced-motion
setGlint: (on: boolean) => void;   // setShellPref("strip.glint", on)
```

`DEFAULT_PREFS` becomes `{ effect: DEFAULT_STRIP_EFFECT, motion: DEFAULT_STRIP_MOTION, glint: DEFAULT_STRIP_GLINT }`. The hook doc comment's "Glow + Light slides" default note becomes "Glow + Slide with glint". `StripPrefs` (lib) gains `glint: boolean`.

### 10. Settings UI (`settings-strip-prefs.tsx`)

**Host strip effect** — nine cards in `STRIP_EFFECTS` order, labels/notes:

| id | Label | Note |
|---|---|---|
| glow | Glow | Radial light on the active square |
| livery | Livery | Colour panel with a slanted cut |
| halftone | Halftone | Dot grids thinning outwards |
| hex | Hex mesh | Honeycomb fading from the square |
| scan | Scanlines | Scanlines fading across |
| edge | Edge light | Light rising from the bottom edge |
| harlequin | Harlequin | Diamond lattice in two tones |
| rays | Rays | Light rays fanning from the square |
| flat | Flat | Even fill across the band |

Roving arrow keys must traverse all nine (the existing handler clamps to `STRIP_EFFECTS.length - 1`, so it follows automatically — cover it in a test).

**On switch** — five chips in `STRIP_MOTIONS` order: `Cut`, `Fade`, `Slide`, `Flash`, `Wipe`; **Slide** carries a "default" marker (small tag inside the chip, as in the study; accessible name should remain usable — e.g. `aria-label="Slide"` or the visible text "Slide default" — tests will select by name). Below the chips, a **"Glint highlight"** checkbox (native `<input type="checkbox">` with a `<label>`, keyboard-reachable), checked = `prefs.glint`, onChange → `prefs.setGlint(checked)`, with a "default on" marker and help text: *"One highlight crosses the band on every switch. Works with any motion; off leaves the light's arrival bare."* The row sublabel stays "Reduced motion always uses Cut." — extend it to mention glint is also suppressed (e.g. "Reduced motion always uses Cut, without the glint.") <!-- assumed: sublabel wording extended to mention glint suppression; exact copy is free -->. The row `meta` stays `strip.motion`; the glint control may carry its own `strip.glint` meta text if `PreferenceRow` supports it, otherwise mention it in the help text.

Constitution V (Keyboard-First / palette completeness): the strip prefs are reached through the settings surface (existing `Settings: Strip appearance` palette entry opens `appearance/strip`), so no new palette actions are required for a checkbox inside it.

### 11. Desktop prefs store (`app/desktop/src/prefs.ts`)

- Update header comment ("The SPA mirrors the titlebar strip's effect and motion sets") to include glint.
- `defaultPrefs()` → `strip: { effect: "glow", motion: "slide", glint: true }`.
- `isStripMotion` accepts the five; add `isStoredStripMotion` (five + `"sweep"`) for parse/setPref acceptance, or equivalent.
- `setPref`: `strip.glint` boolean branch; the sweep-normalizing rule in § 3.
- `main.ts` `prefs:set` handler already delegates to `setPref` and broadcasts — verify no allow-list of keys there needs `strip.glint`.

### 12. Tests

- `app/frontend/src/lib/shell-strip.test.ts`: new lists/order; `parseStripPrefs` accepts `harlequin`/`rays`/the five motions; tolerates `glint`; absent glint → `true`; `sweep` → `{ motion: "slide", glint: true }` (even with `glint: false` stored); unknown id still rejects; `effectiveMotion`/`effectiveGlint` under reduced motion.
- `app/frontend/src/hooks/use-strip-prefs.test.ts`: `glint`/`appliedGlint`/`setGlint` (calls `setShellPref("strip.glint", …)`); reduced motion → `appliedGlint false`; defaults before the shell answers.
- `app/frontend/src/components/settings-strip-prefs.test.tsx`: nine cards with labels/notes; arrow keys reach the ninth card; five chips with Slide default marker; legacy `sweep` shows Slide pressed + Glint checked; checkbox toggles call `setGlint`.
- `app/frontend/src/lib/shell.test.ts`: `setShellPref("strip.glint", false)` forwards; payloads with `glint` parse; the existing `setShellPref("strip.motion", "sweep")` assertion is updated/kept as legacy-write passthrough.
- `app/frontend/src/components/desktop-shell/titlebar-strip.test.tsx`: existing sweep tests (lines ~1900–1930) rewritten: stored `sweep` → root class `rk-strip-motion-slide` and the attach fires `rk-strip-sweep-go`; glint off + slide → no sweep; glint on + cut → sweep fires, no re-seat; fade/wipe → layer gets the go class; flash → flash overlay go class; reduced motion → `rk-strip-motion-cut` and no sweep even with glint on; `rk-strip-fx-harlequin` / `rk-strip-fx-rays` applied.
- `app/desktop/src/prefs.test.ts`: defaults include `glint: true`; absent glint defaults without discarding others; non-boolean glint falls back; `setPref("strip.glint", …)` validation; stored `sweep` still loads raw; `setPref("strip.motion","sweep")` still accepted; normalization on next `strip.motion`/`strip.glint` write; `harlequin`/`rays` round-trip.
- `app/frontend/src/components/settings-dialog.test.tsx`, `app/frontend/src/contexts/instance-accent-context.test.tsx`: update any strip-prefs fixtures that enumerate effects/motions.
- E2E: no `app/frontend/tests/e2e` spec currently enumerates effect cards or motion chips (grep found none); if apply finds one, update it with Proves/Steps intent comments (Constitution § Test Intent Comments).

### 13. Evidence (Constitution § PR Evidence)

UI-visible desktop-shell change that touches `app/desktop/src/` → a **shell recording** via `just demo` with a spec under `app/desktop/tests/demo/` is required. Extend `app/desktop/tests/demo/shell-strip-host-squares.demo.ts` (its effect loop at ~line 84 iterates `["Halftone", "Hex mesh", "Scanlines", "Edge light", "Glow"]` — add `Harlequin` and `Rays`) or add a new demo spec (e.g. `shell-strip-glint.demo.ts`) that: picks Harlequin and Rays and shows each across the 1280px band; steps through the five motions with host switches; toggles Glint off/on. `settings-scope.demo.ts` only asserts the "Host strip effect" group is visible — check it still passes. The Settings surface also renders in the web SPA only inside the shell (`canSet` gates the group on the prefs bridge), so a web desktop/mobile recording would not show the controls — the PR states that per the selection rule <!-- assumed: strip prefs only render with the shell prefs bridge, so the web lane cannot show the change; shell recording is the evidence and the PR body notes the web-lane gap -->. Use `--before` for a Before/After pair.

## Affected Memory

- `run-kit/desktop-shell`: (modify) § Desktop App Prefs — `strip.effect` gains `harlequin`/`rays` (nine, display order); `strip.motion` becomes `cut`/`fade`/`slide`/`flash`/`wipe` with legacy `sweep` accepted and normalized on next write; new `strip.glint` boolean (default true) and its per-key fallback.
- `run-kit/ui/top-bar`: (modify) § Desktop-Shell Titlebar Strip → Band light — two new effects, five motions with their one-shots, the composable glint overlay, attach-path rules, reduced-motion suppression of glint.
- `run-kit/ui/dialogs-and-state`: (modify) Settings app-prefs row — nine preview cards, five motion chips with Slide default, the Glint highlight checkbox.

## Impact

- `app/frontend/src/lib/shell-strip.ts` — sets, defaults, `StripPrefs.glint`, `parseStripPrefs`, legacy resolution, `effectiveGlint`.
- `app/frontend/src/lib/shell.ts` — `setShellPref` key/value typing for `strip.glint`.
- `app/frontend/src/hooks/use-strip-prefs.ts` — glint state/setter/effective value.
- `app/frontend/src/components/settings-strip-prefs.tsx` — cards, chips, checkbox.
- `app/frontend/src/components/desktop-shell/titlebar-strip.tsx` — class wiring, flash overlay, layer ref, attach-path motion/glint logic.
- `app/frontend/src/globals.css` — `rk-strip-fx-harlequin`, `rk-strip-fx-rays`, halo list, motion transition selector, fade/flash/wipe one-shots, comments.
- `app/desktop/src/prefs.ts` (+ verify `main.ts` `prefs:set`) — store shape, parse, setters, legacy normalization.
- Tests listed in § 12; demo spec(s) under `app/desktop/tests/demo/`.
- Version skew: new shell + older host SPA — a stored new effect/motion id rejects the older SPA's strict payload → its defaults (accepted); `glint` key ignored by older SPAs. Older shell + new SPA — no `glint` key → `true`; `setShellPref("strip.glint")` refused by the older store → toggle has no effect (state follows the broadcast, so no rollback needed).
- No backend (Go) changes; no new routes or settings surfaces (Constitution IV satisfied — same single settings surface).

## Open Questions

- Installs that stored plain `slide` before this change will see the glint highlight appear (absent `glint` key reads `true`). The brief says "no saved preference may change behaviour" for `sweep` explicitly and "existing installs keep stored values"; it does not say whether a stored `slide` without a `glint` key should be treated as `glint: false`. Defaulting a missing key to `true` everywhere is the simpler contract and matches the stated defaults; the alternative (desktop store infers `glint: false` when it loads a pre-glint file whose motion is `slide`) is doable in `parsePrefs` only (the SPA cannot distinguish). Recorded as a Tentative assumption (#13) rather than deferred — easily reversed in `/fab-clarify`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | `STRIP_EFFECTS` = glow, livery, halftone, hex, scan, edge, harlequin, rays, flat — in that display/grid order, mirrored in `lib/shell-strip.ts` and `app/desktop/src/prefs.ts` | Discussed — user approved the study's order and the dual-mirror rule | S:95 R:85 A:95 D:95 |
| 2 | Certain | `STRIP_MOTIONS` = cut, fade, slide, flash, wipe; Glint is a separate boolean `strip.glint`, not a motion | Discussed — user rejected Glint-as-motion and sweep-as-motion | S:95 R:80 A:90 D:95 |
| 3 | Certain | Defaults: effect `glow`, motion `slide`, glint `true` | Discussed — fresh installs see today's slide + sweep look | S:95 R:85 A:90 D:95 |
| 4 | Certain | Harlequin tile fixed at 12px, not a user setting; study CSS (78%/20% alpha, 0.8 hairline, radial 24/58/92% mask, `mask-composite: intersect`) is the reference | Discussed — user decision; tile-size setting rejected | S:95 R:85 A:90 D:95 |
| 5 | Certain | Rays = `repeating-conic-gradient` from -14deg at `var(--rk-ax) 50%`, 1.2deg/7.6deg rays, radial mask, `::before` core wash — study CSS verbatim | Discussed — approved study implementation | S:90 R:85 A:90 D:90 |
| 6 | Certain | Wipe curtain always travels left→right regardless of switch direction | Discussed — explicit user decision | S:95 R:90 A:90 D:95 |
| 7 | Certain | Trail motion is dropped and not implemented | Discussed — rejected, not legible as its own motion | S:95 R:90 A:95 D:95 |
| 8 | Certain | Reduced motion resolves motion to `cut` AND suppresses glint entirely | Discussed — explicit in brief | S:95 R:85 A:90 D:95 |
| 9 | Confident | Glint fires for every motion including `cut` whenever effective glint is on; the attach subscription is skipped only when motion is `cut` and glint is off | Brief: "fires for whichever motion is chosen whenever glint is on" | S:80 R:85 A:80 D:70 |
| 10 | Confident | Fade/Flash/Wipe one-shots use the study's timings (0.5s, 0.55s, 0.55s) and a new `.rk-strip-flash` overlay element; classes renamed to `rk-strip-*-go` | Study is the visual source of truth; naming follows existing `rk-strip-sweep-go` | S:80 R:85 A:80 D:70 |
| 11 | Tentative | Legacy `sweep` is resolved at read time in the SPA (→ slide + glint true, overriding any stored glint) and stored/broadcast raw; desktop `setPref` still accepts `sweep` and normalizes it to slide + glint true on the next `strip.motion`/`strip.glint` write | Keeps older host SPAs (which understand `sweep`) rendering unchanged; brief says "resolve as slide + glint" without fixing where | S:50 R:60 A:45 D:40 |
| 12 | Confident | SPA strict `parseStripPrefs` tolerates an added `glint` key, defaults it to true when absent, rejects the payload on a non-boolean glint; desktop parse falls back per key | Brief § 12 plus the two parsers' existing strict vs per-key disciplines | S:80 R:80 A:80 D:70 |
| 13 | Tentative | A pre-existing stored `slide` with no `glint` key reads glint `true` (the highlight appears for those users); no inference of `false` from file age | Simplest uniform contract matching stated defaults; the SPA cannot tell absent-old from absent-fresh; brief guards only `sweep` explicitly | S:40 R:70 A:30 D:35 |
| 14 | Certain | Settings: five chips with a "default" tag on Slide, plus a native "Glint highlight" checkbox with the study's help text and a "default on" tag | Discussed — approved study surface | S:85 R:90 A:85 D:80 |
| 15 | Confident | Attach path with no findable previous square: skip glint (no origin) but still play fade/flash/wipe | Mirrors today's early return; one-shots don't need an origin | S:55 R:90 A:75 D:70 |
| 16 | Confident | Shell recording via `just demo` (extend `shell-strip-host-squares.demo.ts` or add a glint demo) is the PR evidence; web lane cannot show the shell-gated controls and the PR notes that | Constitution § PR Evidence selection rule; Settings group renders only with the shell prefs bridge | S:75 R:85 A:75 D:70 |
| 17 | Certain | Memory updates land in `run-kit/desktop-shell`, `run-kit/ui/top-bar`, `run-kit/ui/dialogs-and-state` | Those files currently document strip.effect/motion sets, band light and the Settings row | S:80 R:90 A:85 D:80 |
| 18 | Certain | Unknown effect/motion ids still reject the whole strict SPA payload (older viewers fall back to defaults until updated) | Discussed — accepted version-skew degrade | S:85 R:80 A:85 D:80 |

18 assumptions (11 certain, 5 confident, 2 tentative, 0 unresolved).
