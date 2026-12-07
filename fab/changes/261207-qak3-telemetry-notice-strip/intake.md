# Intake: Telemetry Notice as a Strip Under the Top Bar

**Change**: 261207-qak3-telemetry-notice-strip
**Created**: 2026-12-07

## Origin

> Also, while doing this - I want the telemetry notice out of the usual "what-new" notifications. It can be handles seaprately (like a cookie banner) - this is one of ht options in the design study.

Then, choosing between the two placements offered:

> I meant (a) Strip under the top bar, with a yellow edge

Conversational. This came up while designing the sibling change `261207-7l0t-whats-new-posts-live-with-release` (release posts go live with their release), and was split into its own change. The two meet only at `pickAnnouncement`: this change takes compiled notices out of it, and the sibling doesn't touch it.

Option (a) corresponds to the design studies' "strip" shape: the feed study's Shape C ("Quiet … a must-see notice still gets a strip"), and the existing mobile/native-guest ticker, which already gives notices a yellow left edge. Option (b), a strip at the bottom of the main area above the bottom bar, was rejected by the user.

## Why

**Problem**: the must-see telemetry notice travels through the same pipeline as What's-new posts.
- On a fresh install `AnnouncementsProvider` auto-opens the What's-new **reader dialog** on the notice (`contexts/announcements-context.tsx`, the `useLayoutEffect` on the first slot).
- `pickAnnouncement` puts the notice first in the corner card/ticker slot.
- `announcementHistory` lists it in Help → What's new forever.

A consent-style notice reads as just another release post. It interrupts with a modal, and it clutters the What's-new history with something that isn't news.

**Consequence if not fixed**: the What's-new surfaces keep two jobs (release news and a legal-ish disclosure). The first thing a new user sees is a modal dialog, and the history keeps showing a notice that was already acknowledged.

**Why this approach**: a cookie-banner-style strip is the familiar pattern for "here's what we collect; OK / turn off". It's non-modal, stays until acknowledged, and is separate from news.
- Placing it under the top bar with a yellow edge reuses the inline ticker slot and styling the app already has. That slot works on mobile and beside an Electron native web guest, where an overlay card can't sit.
- The notice stays **compiled into the binary**, as the announcement studies required: a notice about network requests must not depend on a network request, and must work offline.

## What Changes

### 1. New component: the notice strip

`app/frontend/src/components/notice-strip.tsx` (name is the planner's call). It renders the **newest undismissed compiled notice** from the host `announcements` slot (`slot.entries`, newest first, `dismissed` flag). Today that's only `shared-telemetry-notice`. The component is generic over compiled notices (`kind: "must-see"`), with one telemetry-specific button (below).

**Placement**: directly under the top bar, full width, in the same app-layout position where the What's-new ticker mounts today (`app.tsx` ~line 578, the `previewPlacement === "ticker"` branch). It's an inline flex row, not an overlay, so it pushes the stage down and never covers a native web guest. It's hidden in chromeless popouts, the same `!popoutChromeless` condition as the ticker. On every viewport (desktop, mobile, native-guest layouts) the notice uses this strip, never the corner card.

**Look**: `border-b border-border bg-bg-card` with a **yellow left edge** (`border-l-2 border-l-accent-yellow`), matching today's notice ticker. No motion. Monospace like the rest of the app.

**Collapsed (default)**:

```
▌ HexoKit and the other shll tools send anonymous usage pings     [Details ▾] [Turn off for HexoKit] [Got it]
```

- Title: the notice's `title`. On desktop it truncates to one line with a `title` tooltip. At 375 px it wraps, and the buttons drop to a second row. No horizontal scroll, and the 36 px coarse-pointer targets the ticker already uses (`coarse:min-h-9 coarse:min-w-9`).
- **Details ▾** toggles the expanded state. It doesn't mark anything.
- **Turn off for HexoKit** (telemetry notice only; shown when `notice.id === "shared-telemetry-notice"`): calls the existing `commitTelemetryPreference(false)` from `lib/palette/telemetry.ts`. After the commit resolves it dismisses the notice. On error it shows a toast (same message pattern as the palette toggle) and leaves the strip up.
  - The label says "for HexoKit" because the Settings switch stops HexoKit's pings only. The machine-wide opt-out is `shll telemetry disable`, which the body explains.
- **Got it**: dismisses the notice (`POST /api/announcements/{id}/dismiss`).

**Expanded**: the strip grows in place (still inline, no dialog) to show the notice `body` as paragraphs (split on `\n\n`, rendered as text) and its `links`, with the same link rules the reader uses today:
- HTTPS links open in a new tab with `noopener noreferrer`.
- `?`-search-param links (e.g. `?settings=all/telemetry.enabled`) merge into the current route. Following the Settings link also **dismisses** the notice, matching today's behavior where following it from the reader dismisses.

The expanded body may need a max height with internal scroll on short viewports. That's a planner/implementation detail; the strip must not push the terminal to zero height.

**Marks**:
- `shown` is sent once, when the strip first renders a given notice (per page load, guarded like today's `shownOnThisOpen` ref). This is what starts the daemon's 24-hour telemetry grace period (`NoticeGate` → `Store.FirstShownAt("shared-telemetry-notice")`, `cmd/rk/serve.go`), and it is still the first-ever mark that arms `welcome_pending_at` on a fresh install. No backend change.
- `dismiss` on Got it, on Turn off (after a successful commit), and on following the Settings link.
- If another viewer dismisses the notice, the slot update removes the strip here too, since the strip renders from `slot.entries`.

### 2. Compiled notices leave the What's-new flow

In `lib/announcements.ts` and `contexts/announcements-context.tsx`:

- `pickAnnouncement` no longer returns notices. The automatic What's-new preview (welcome post, then the release post rule) is **held while any compiled notice is undismissed**. On a fresh install the order stays: telemetry notice (now the strip) → welcome post → newest release post. The user sees one thing at a time.
- `announcementHistory` no longer includes notices. Help → What's new shows posts only.
- Remove the first-slot auto-open of the reader for an undismissed notice (the `useLayoutEffect` with `sawInitialSlot`), and the reader's `noticeToDismiss` / `dismissedElsewhere` / `shownOnThisOpen` plumbing that exists only for notices.
- The reader no longer renders compiled notices. Remove the notice branch of the reader body, the notice link handling there (move what the strip needs into the strip or a shared helper), and the `AnnouncementItem` `{type: "notice"}` variant if nothing else uses it.
- `AnnouncementPreview` (card/ticker) and `announcementVersion` / `announcementKey` lose their notice branches, including the yellow-edge styling. The ticker and card are posts-only.
- The Help error state ("Could not load what's new" + "Open archive") no longer mentions compiled notices being available.

### 3. Palette actions (Constitution V)

Every strip control needs a palette action:

| Action id | Label | When | Does |
|---|---|---|---|
| `notice-dismiss` | `Notice: Got it` | an undismissed notice exists | dismiss the newest undismissed notice |
| `notice-details` | `Notice: Show details` / `Notice: Hide details` | an undismissed notice exists | toggle the strip's expanded state |
| `telemetry-details` | `Telemetry: Open details page` | always | open `https://telemetry.hexokit.com` in a new tab. This is how the facts stay reachable after dismissal. |
| `telemetry-toggle` (existing) | `Telemetry: Disable for HexoKit` / `Enable…` | unchanged | unchanged. Together with `Notice: Got it` it covers the strip's Turn off button. |

`Announcements: Dismiss` (`announcement-dismiss`) now applies to What's-new posts only, since `preview` never holds a notice. The exact labels can be adjusted to match existing palette naming during planning.

### 4. Backend

No change. `announce.Registry()`, `KindMustSee`, the store, the shown/dismiss routes, the `announcements` slot and the telemetry `NoticeGate` all stay as they are.

### 5. Tests and evidence

- **Vitest**: `lib/announcements.test.ts` covers `pickAnnouncement` returning no notice and holding posts while a notice is undismissed, and history excluding notices. A notice-strip component test covers collapsed/expanded, Got it → dismiss, Turn off → commit then dismiss, a failed commit keeping the strip, the Settings link dismissing, the `shown` mark sent once, and the Turn off button only on the telemetry ID. The palette builder gets a test for the new actions.
- **Playwright** (`app/frontend/tests/e2e/`): rewrite `telemetry-notice.spec.ts` for the strip at desktop 1280×800 and mobile 375×812:
  - strip visible under the top bar with the yellow edge
  - shown mark posted
  - Details expands the body and links
  - Settings link → overlay at `telemetry.enabled` and dismissal reported
  - Got it removes the strip and reports dismissal
  - Turn off flips the setting and dismisses
  - no reader dialog opens

  Update `announcements.spec.ts` and the `_announcements.ts` fixture wherever they assume a notice appears in the card, ticker, reader or history. Add a case: a fresh install with an undismissed notice shows the strip and no What's-new card, and after Got it the welcome post card appears. Each `test()` keeps its JSDoc **Proves:/Steps:** block (Constitution § Test Intent Comments).
- **PR evidence**: `just demo telemetry-notice --before` on desktop and mobile (update `app/frontend/tests/demo/telemetry-notice.demo.ts`). Also update `announcements.demo.ts` (web) if it shows the notice.
  - `app/desktop/tests/demo/announcements.demo.ts` exists. If the diff doesn't touch `app/desktop/src/` or shell-only SPA paths, a shell recording isn't required. Update that demo only if it asserts notice behavior that changed.

## Affected Memory

- `run-kit/announcements`: (modify)
  - Compiled notices: notices no longer appear in What's-new history and are never chosen by the automatic preview. Describe the notice strip.
  - Preview and reader: drop notice auto-open, the notice reader rendering and the yellow notice edge on the card/ticker. The What's-new preview is held while a notice is undismissed.
  - Add a Design Decision: the notice is a strip separate from What's new (cookie-banner pattern; option (a) chosen over a bottom strip; it stays compiled in).
- `run-kit/telemetry`: (modify) Notice grace period: the first-shown mark is now recorded when the notice strip first renders.

## Impact

- **Frontend**:
  - `src/components/announcement-preview.tsx`, `src/contexts/announcements-context.tsx`, `src/lib/announcements.ts`, `src/components/announcement-dialog.tsx` (reader notice branch)
  - `src/app.tsx` (mount the strip)
  - `src/lib/palette/announcements.ts`, `src/lib/palette/telemetry.ts`, `src/hooks/use-global-palette-actions.ts`
  - new `src/components/notice-strip.tsx` and its test
- **Tests and demos**: `app/frontend/tests/e2e/{telemetry-notice,announcements}.spec.ts`, `_announcements.ts`, `app/frontend/tests/demo/{telemetry-notice,announcements}.demo.ts`, possibly `app/desktop/tests/demo/announcements.demo.ts`.
- **Backend**: none. **API**: none.
- **Docs**: `docs/whats-new/_README.md`'s "Must-see compiled notices come first" bullet under "Who sees what" changes to: compiled notices show as a strip under the top bar, separate from What's-new, and the card waits until they're dismissed. The sibling change also edits that README, so whichever lands second rebases.

## Open Questions

- Should the collapsed strip show only the title, or the title plus a short fixed second line (e.g. "Starts 24 hours after this first appears")? The intake assumes title only, with the full body one click away. See Assumption 5.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Strip under the top bar with a yellow left edge, inline (not overlay), on all viewports | Asked — user chose option (a) over a bottom strip | S:95 R:85 A:90 D:95 |
| 2 | Certain | Notices leave the What's-new flow: not in `pickAnnouncement`, not in history, no reader auto-open | Discussed — user: "out of the usual what's-new notifications", handled separately | S:90 R:80 A:90 D:90 |
| 3 | Certain | Notice stays compiled into the binary; backend, marks, routes and telemetry gate unchanged | Discussed — studies' reasoning (no network dependency for a network notice) still holds; `shown` keeps feeding the 24h gate | S:90 R:85 A:90 D:90 |
| 4 | Confident | What's-new automatic preview is held while a notice is undismissed (one thing at a time on a fresh install) | Recommended in discussion; user didn't object | S:75 R:90 A:80 D:75 |
| 5 | Tentative | Collapsed strip shows title only; Details expands the full body and links in place | Cookie-banner convention; body is 640 chars and can't fit a strip. User hasn't weighed in on the collapsed content | S:60 R:90 A:70 D:60 |
| 6 | Confident | Buttons: Details ▾, Turn off for HexoKit (telemetry ID only; commit then dismiss), Got it | Discussed — "Got it / Turn off / Details" proposed; "for HexoKit" because the switch is HexoKit-only | S:75 R:90 A:80 D:75 |
| 7 | Confident | `shown` is sent when the strip first renders; following the Settings link dismisses | Mirrors today's reader semantics (shown on render, Settings link dismisses) | S:75 R:85 A:85 D:80 |
| 8 | Confident | Palette: `Notice: Got it`, `Notice: Show/Hide details`, `Telemetry: Open details page`; existing toggle unchanged | Constitution V requires every control in the palette; the details page keeps facts reachable after dismissal | S:70 R:95 A:80 D:70 |
| 9 | Confident | No shell recording required unless the diff touches shell-only paths; web desktop+mobile `just demo` evidence with `--before` | Constitution § PR Evidence selection rule | S:75 R:90 A:85 D:80 |

9 assumptions (3 certain, 5 confident, 1 tentative, 0 unresolved).
