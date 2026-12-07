# Plan: Telemetry Notice as a Strip Under the Top Bar

**Change**: 261207-qak3-telemetry-notice-strip
**Intake**: `intake.md`

## Requirements

### Frontend: Notice strip

#### R1 — A compiled notice renders as an inline strip under the top bar
The app MUST render the newest undismissed compiled notice (`slot.entries`, newest first, `dismissed === false`) as a full-width inline strip directly under the top bar, on every viewport, and it MUST NOT render while the layout is a chrome-less popout.
The strip MUST be a flex row in the app-layout flow (not an overlay), MUST use `border-b border-border bg-bg-card` with a 2 px yellow left edge, and MUST NOT animate.
The telemetry facts MUST stay compiled into the binary; the strip SHALL read only the host `announcements` slot.

**GIVEN** a fresh install where `shared-telemetry-notice` is undismissed **WHEN** the app loads **THEN** the strip appears under the top bar with a 2 px yellow left edge and pushes the stage down.
**GIVEN** a chrome-less popout **WHEN** a notice is undismissed **THEN** no strip renders.

#### R2 — Strip controls: Details, Turn off for HexoKit, Got it
Collapsed by default, the strip SHALL show the notice title, `Details ▾`, `Turn off for HexoKit` (the telemetry notice only), and `Got it`.
`Details` SHALL toggle an expanded body (paragraphs split on `\n\n`, rendered as text, plus the notice links) in place, with internal scrolling so short viewports never lose the stage; it MUST NOT write any mark.
`Got it` SHALL dismiss the notice via `POST /api/announcements/{id}/dismiss`.
`Turn off for HexoKit` SHALL `commitTelemetryPreference(false)`, and only after the commit resolves dismiss the notice; a failed commit SHALL show an error toast and leave the strip up.
HTTPS links SHALL open in a new tab with `noopener noreferrer`; `?` search-param links SHALL merge their params into the current route and dismiss the notice.
The strip SHALL send `shown` once per page load for the notice it displays.

**GIVEN** an expanded strip **WHEN** the user follows the Settings link **THEN** the route gains `?settings=all/telemetry.enabled` and the notice is dismissed.
**GIVEN** a failed settings write **WHEN** the user presses Turn off **THEN** a toast appears and the strip stays.

#### R3 — Compiled notices leave the What's-new flow
`pickAnnouncement` MUST NOT return a notice and MUST return nothing while any compiled notice is undismissed (the automatic post preview is held).
`announcementHistory` MUST exclude notices.
The reader MUST NOT auto-open for a notice and MUST NOT render notices; the notice-only reader plumbing (`noticeToDismiss`, `dismissedElsewhere`, `shownOnThisOpen`, `sawInitialSlot`) SHALL be removed.
`AnnouncementPreview` (card/ticker) and the version/key helpers SHALL lose their notice branches, including the yellow edge.
The Help error state MUST NOT mention compiled notices.

**GIVEN** an undismissed notice and the welcome post **WHEN** the slot arrives **THEN** the strip shows and no What's-new card opens; after Got it, the welcome card appears.
**GIVEN** Help → What's new **THEN** history lists posts only.

#### R4 — Every strip control has a palette action
The palette SHALL register `Notice: Got it` (while an undismissed notice exists), `Notice: Show details` / `Notice: Hide details` (while one exists), and `Telemetry: Open details page` (always).
`Announcements: Dismiss` SHALL remain, now applying to posts only because `preview` never holds a notice.

**GIVEN** an undismissed notice **WHEN** the palette opens **THEN** both Notice actions are listed and selecting them do what the strip controls do.

#### R5 — Tests and PR evidence fixtures
Vitest SHALL cover the posts-only selection/history, the strip behaviors, and the new palette actions.
Playwright `telemetry-notice.spec.ts` SHALL exercise the strip at 1280×800 and 375×812; `announcements.spec.ts` and `_announcements.ts` SHALL stop assuming notices appear in the card, ticker, reader, or history.
Every Playwright `test()` SHALL keep its JSDoc **Proves:/Steps:** block and the file header.
`tests/demo/telemetry-notice.demo.ts` SHALL show the strip flow so ship can record before/after.

#### R6 — Documentation
The `docs/whats-new/_README.md` bullet "Must-see compiled notices come first" SHALL describe the strip as separate from What's-new, with the card waiting until it is dismissed.

### Non-Goals
- No backend, API, registry, store, or telemetry-gate change.
- No desktop-shell recording (the diff touches no shell-only SPA path).

### Design Decisions

#### Strip, not modal or corner card
**Decision**: Render compiled notices in an inline strip under the top bar and hold the What's-new preview while one is undismissed.
**Why**: A consent-style disclosure reads as a cookie banner, not release news; an inline strip works on mobile and beside a native web guest where an overlay card cannot sit, and "one thing at a time" keeps the fresh install ordered notice → welcome → newest release.
**Rejected**: Keeping notices in the reader/preview (current), or a bottom strip above the bottom bar (user rejected option (b)).

#### Use the defined `signal-yellow` token
**Decision**: The strip's left edge uses `border-l-signal-yellow`.
**Why**: `accent-yellow` has no `--color-accent-yellow` theme token, so today's notice-ticker `border-l-accent-yellow` emits no CSS; `--color-signal-yellow` is the defined signal hue the rest of the app uses for attention.
**Rejected**: Adding a one-off `accent-yellow` token for a color that already exists as `signal-yellow`.

## Tasks

### Phase 1: Setup

- [x] T001 [P] Refactor `app/frontend/src/lib/announcements.ts` to a posts-only view: `pickAnnouncement` returns `WhatsNewPost | null` and returns `null` while `firstUnreadNotice` is set; `announcementHistory` returns posts only; `announcementVersion`/`announcementKey` take a post; keep notice parsing and `noticeLinkKind`; add `TELEMETRY_NOTICE_ID` and `searchLinkParams(href)`. Update `app/frontend/src/lib/announcements.test.ts`. <!-- R3 -->

### Phase 2: Core Implementation

- [x] T002 Update `app/frontend/src/contexts/announcements-context.tsx`: expose `notice`, `noticeExpanded`, `toggleNoticeDetails`, `dismissNotice`; drop the first-slot auto-open and all notice reader plumbing; `preview` becomes `WhatsNewPost | null`; `unreadCount` counts only the post preview. <!-- R1,R2,R3 --> <!-- rework: track notice IDs already marked shown for this page load in the provider (survives strip unmount/remount and notice switches) and reuse the provider's mark/error handling; remove the narrating comment at announcements-context.tsx:64 -->
- [x] T003 [P] Make `app/frontend/src/components/announcement-preview.tsx` and `app/frontend/src/components/announcement-dialog.tsx` posts-only: one `post` prop, no notice branch, no yellow edge, no notice link handling; update `announcement-preview.test.tsx` and `announcement-dialog.test.tsx`. <!-- R3 -->
- [x] T004 Create `app/frontend/src/components/notice-strip.tsx` (title, Details toggle, Turn off for the telemetry ID, Got it, expanded body with links, `shown` mark, max-height scroll) and `app/frontend/src/components/notice-strip.test.tsx`. <!-- R1,R2 --> <!-- rework: at phone widths put the controls on their own row (title must not shrink to a sliver); cap the expanded body (max-height + internal scroll) so the stage keeps positive height even at 360x640; report display to the provider instead of a component-local shown guard -->
- [x] T005 Mount the strip in `app/frontend/src/app.tsx` directly under the top bar, gated `!popoutChromeless && notice`, and wire the new context fields. <!-- R1 -->

### Phase 3: Integration & Edge Cases

- [x] T006 Add `buildNoticeActions` to `app/frontend/src/lib/palette/announcements.ts` and `buildTelemetryDetailsAction` to `app/frontend/src/lib/palette/telemetry.ts`, wire both in `app/frontend/src/hooks/use-global-palette-actions.ts`, and extend the two palette tests. <!-- R4 --> <!-- rework: add a palette action for the expanded strip's Settings control with the same route (?settings=all/telemetry.enabled) and the same dismissal -->
- [x] T007 Rewrite `app/frontend/tests/e2e/telemetry-notice.spec.ts` for the strip on desktop and mobile (yellow edge, shown mark, Details, Settings link + dismiss, Got it, Turn off, no reader), with Proves/Steps blocks. <!-- R5,R2,R1 --> <!-- rework: e2e must cover expanded-strip stage height at a small phone viewport (e.g. 360x640) and shown-once across notice switches -->
- [x] T008 Update `app/frontend/tests/e2e/announcements.spec.ts` and `app/frontend/tests/e2e/_announcements.ts` for posts-only card/ticker/reader/history, and add the fresh-install strip-then-welcome case. <!-- R5,R3 --> <!-- rework: fix the announcements.spec.ts:214 intent (describe the verified error + archive-link behavior, not 'keeps hosted history'); restore the fresh-install continuation assertions (reading welcome opens it first in history, marks it read, then the card hands over to the release post) -->

### Phase 4: Polish

- [x] T009 Update `app/frontend/tests/demo/telemetry-notice.demo.ts` to record the strip, its details, and the Settings link. <!-- R5 --> <!-- rework: make the --before pass work on the base build (follow Settings from the base reader) so both before and after recordings cover the flow -->
- [x] T010 Update the "Must-see compiled notices come first" bullet in `docs/whats-new/_README.md`. <!-- R6 -->

## Execution Order

T001 → T002 → T005; T003 and T004 depend on T001's types and may run in parallel after it. T006 depends on T002/T004. T007–T008 depend on T005/T006. T009–T010 are independent of runtime code but follow the final copy.

## Acceptance

### Functional Completeness

- [x] A-001 R1: The newest undismissed compiled notice renders as a full-width inline strip under the top bar on desktop and mobile, with `bg-bg-card`, a bottom border, and a 2 px yellow left edge.
- [x] A-002 R1: The strip does not render in a chrome-less popout and pushes the stage down instead of overlaying it.
- [x] A-003 R2: Collapsed shows the title, `Details`, the telemetry-only `Turn off for HexoKit`, and `Got it`; at 375 px nothing overflows horizontally.
- [x] A-004 R2: `Details` toggles an in-place body of paragraphs and links without writing a mark; the body scrolls rather than collapsing the stage. <!-- Re-review: On the touch rig at 360 × 640, expansion left 228 px of stage below a 256 px scrollable body. At 375 px the title measured 357 px wide with controls on the next row. -->
- [x] A-005 R2: `Got it` posts `dismiss`; `Turn off for HexoKit` commits `telemetry.enabled=false` and then dismisses; a failed commit shows a toast and keeps the strip.
- [x] A-006 R2: HTTPS links open externally with `noopener noreferrer`; the Settings search link merges into the route and dismisses.
- [x] A-007 R2: The strip sends `shown` exactly once per page load for the displayed notice. <!-- Re-review: The provider tracks shown IDs for its lifetime. The browser test switched from telemetry to another notice and back and observed one shown mark per ID. -->
- [x] A-008 R3: `pickAnnouncement` never returns a notice and returns `null` while a notice is undismissed; history contains no notices.
- [x] A-009 R3: The reader never auto-opens for a notice and renders no notice body or notice links.
- [x] A-010 R3: The card and ticker carry no notice branch and no yellow edge.
- [x] A-011 R4: The palette lists `Notice: Got it`, `Notice: Show details`/`Notice: Hide details`, and `Telemetry: Open details page`, wired to the same behaviors.
- [x] A-012 R5: The frontend unit suite and type check pass. <!-- Re-review: just check passed and just test-frontend passed all 7,002 tests across 315 files. -->
- [x] A-013 R5: The telemetry-notice and announcements Playwright specs pass on desktop and mobile.
- [x] A-014 R6: The README bullet describes the strip and the held card.

### Behavioral Correctness

- [x] A-015 R3: On a fresh install the strip shows and no What's-new card opens; after Got it the welcome post card appears.
- [x] A-016 R3: After dismissal the strip disappears without any reader interaction.
- [x] A-017 R2: `Turn off for HexoKit` is absent for a non-telemetry compiled notice.

### Removal Verification

- [x] A-018 R3: `noticeToDismiss`, `dismissedElsewhere`, `shownOnThisOpen`, and `sawInitialSlot` are gone from the announcements context.
- [x] A-019 R3: The `{ type: "notice" }` `AnnouncementItem` variant and its render branches are gone.
- [x] A-020 R3: The Help error copy no longer mentions compiled notices still being available.

### Scenario Coverage

- [x] A-021 R5: A Playwright case proves the strip at 1280×800 and 375×812, including the Settings link and dismissal marks.
- [x] A-022 R5: A Vitest case covers collapsed/expanded, Got it, Turn off success and failure, the Settings link, the shown mark, and the telemetry-ID gate.

### Edge Cases & Error Handling

- [x] A-023 R2: A failed `shown`/`dismiss` mark surfaces through the existing toast path without breaking the strip.
- [x] A-024 R1: A slot update that dismisses the notice elsewhere removes the strip here.

### Code Quality

- [x] A-025 Pattern consistency: the strip reuses `noticeLinkKind`, the palette builders, `commitTelemetryPreference`, and the toast idiom rather than duplicating them.
- [x] A-026 No unnecessary duplication: the removed notice branches leave no dead helpers, constants, or props.
- [x] A-027 No comment narration and no change-ID/PR references in comments. <!-- Re-review: The comment narrating the notice-ID reset was removed. -->
- [x] A-028 Existing Playwright `test()` intent comments match the rewritten bodies and file headers still cover shared setup. <!-- Re-review: The feed-failure intent now matches the error and archive assertions. The fresh-install intent covers reading welcome and handing off to the release card. -->

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | The strip uses `border-l-signal-yellow` (not the intake's `border-l-accent-yellow`) | `accent-yellow` has no theme token, so the class emits nothing; `signal-yellow` is the defined attention hue | S:80 R:90 A:95 D:85 |
| 2 | Confident | Notice state (`notice`, expanded) lives in `AnnouncementsProvider`; the strip sends `shown` on first render | The palette must drive the same controls, and marks must survive route-level remounts within a page load | S:75 R:85 A:85 D:80 |
| 3 | Confident | `AnnouncementItem` is removed; preview/reader/history use `WhatsNewPost` directly | Only posts remain, so the discriminated union is dead weight | S:80 R:80 A:90 D:80 |
| 4 | Confident | The expanded body caps at `40vh` with internal scroll | The intake leaves the mechanism open but requires the strip not to starve the terminal | S:70 R:90 A:85 D:80 |
| 5 | Confident | Expanded state resets when the displayed notice ID changes | A new notice opens collapsed, matching the default | S:60 R:90 A:80 D:70 |

5 assumptions (1 certain, 4 confident, 0 tentative, 0 unresolved).

## Deletion Candidates

- `app/frontend/src/lib/announcements.ts:131` — `announcementKey` adds the same prefix to every post ID. Reader selection can use the unique post ID directly now that history contains only posts.
