# Plan: What's-new reach for new installs and skipped minors, plus a welcome post

**Change**: 261206-rxi4-whats-new-reach-welcome-post
**Intake**: `intake.md`

## Requirements

### Announcements: Automatic hosted-post selection

#### R1: Release-post fallback, newer than the newest read post
`pickAnnouncement` (`app/frontend/src/lib/announcements.ts`) SHALL, after the compiled-notice and welcome steps, return the first post in feed order whose ID is a release post ID, whose minor is ≤ the running minor (numeric major/minor compare), and whose minor is strictly greater than the highest minor among the release-post IDs in `slot.posts_read` (no bound when none have been read). It SHALL return no release post when `slot.whats_new` is false or `slot.minor` is empty.

- **GIVEN** running minor `3.37`, `posts_read = ["3.27"]`, a feed of `3.36`, `3.30`, `3.27` (no `3.37`)
- **WHEN** `pickAnnouncement` runs
- **THEN** it returns the `3.36` post
- **AND** with `posts_read = ["3.36", "3.27"]` it returns `null`

- **GIVEN** running minor `3.37` with feed `3.37`, `3.37-b`, `3.36` and `posts_read = ["3.36"]`
- **WHEN** `pickAnnouncement` runs
- **THEN** it returns `3.37` (bare before suffixed). With `posts_read` containing `3.37-b`, it returns `null`.

- **GIVEN** a feed containing `3.38` while the running minor is `3.37`
- **WHEN** `pickAnnouncement` runs with no reads
- **THEN** `3.38` is never chosen (the newest ≤ running is)

#### R2: Selection order
Selection SHALL be: the newest undismissed compiled notice, then the welcome post (R6), then the release post (R1).

- **GIVEN** an undismissed notice, `slot.welcome = true`, and a feed containing `welcome` and an unread release post
- **WHEN** `pickAnnouncement` runs
- **THEN** it returns the notice. With the notice dismissed it returns the welcome post, and with `welcome` false it returns the release post.

### Announcements: Reserved welcome post ID

#### R3: `welcome` is a valid post ID everywhere post IDs are validated
The exact ID `welcome` SHALL be accepted alongside the release pattern by the Go post-ID validation used by `Store.MarkRead`, the post-directory validator, and the generator, and by the frontend's `isPostID`. It SHALL be defined once per language as a named constant (Go `announce.WelcomePostID`, TS `WELCOME_POST_ID`). Other non-release IDs SHALL remain invalid.

- **GIVEN** a daemon with the store wired
- **WHEN** `POST /api/announcements/posts/welcome/read` is called
- **THEN** it returns `200 {"status":"ok"}`, and `POST /api/announcements/posts/hello/read` still returns `400`

- **GIVEN** `docs/whats-new/welcome/index.html` passing the normal post rules
- **WHEN** `TestWhatsNewSourceTree` runs
- **THEN** the tree validates

#### R4: Feed and archive ordering
The generator SHALL emit `welcome` after every release post in `index.json` (the oldest position), and the archive `index.html` SHALL label it `Welcome` where release entries show their ID.

- **GIVEN** a source tree with published `3.25`, `3.24` and `welcome`
- **WHEN** the site is generated
- **THEN** `index.json` posts are ordered `3.25`, `3.24`, `welcome`, and the archive shows `Welcome` for that entry

#### R5: History placement and chip label
`announcementHistory` SHALL always include the welcome post (it is exempt from the running-minor filter) and SHALL place it first (oldest), before every release post and notice. `announcementVersion` SHALL return `Welcome` for it, so the preview's version chip reads **Welcome**. Release-minor comparisons SHALL never treat `welcome` as a version.

- **GIVEN** a slot with minor `3.26`, one notice since `3.26.4`, and posts `3.27`, `3.25`, `welcome`
- **WHEN** `announcementHistory` runs
- **THEN** it returns `welcome`, `3.25`, the notice (and not `3.27`)

### Announcements: Fresh-install signal

#### R6: Welcome eligibility
The welcome post SHALL be the automatic candidate only when `slot.whats_new` is true, `slot.welcome` is true, no compiled notice is undismissed, and the ambient feed contains a post with ID `welcome`.

- **GIVEN** `slot.welcome = true` but a feed without `welcome`
- **WHEN** `pickAnnouncement` runs
- **THEN** it falls through to the release-post rule

#### R7: Persisted welcome-pending flag
`announcements.json` (schema `1`) SHALL gain an optional `welcome_pending_at` timestamp. When a `shown`, `dismiss` or `read` mutation runs against a loaded state with zero notice entries, zero post marks and no `welcome_pending_at`, the same locked atomic write SHALL also set `welcome_pending_at` to the mutation time (UTC). `MarkRead("welcome")` SHALL remove `welcome_pending_at` in the same write that records the read. The flag SHALL be written before the route acknowledges (Constitution II).

- **GIVEN** an absent `announcements.json`
- **WHEN** `MarkShown("telemetry-notice")` succeeds
- **THEN** the file holds the notice's `first_shown_at` and a `welcome_pending_at`

- **GIVEN** a file with any existing notice entry or post mark
- **WHEN** another mark is written
- **THEN** no `welcome_pending_at` is added

- **GIVEN** a pending flag
- **WHEN** `MarkRead("welcome")` succeeds
- **THEN** `welcome_pending_at` is gone and `posts.welcome.read_at` is set, and later eviction of that mark by the 64-mark cap does not restore the flag

#### R8: Slot field
The host-global `announcements` slot SHALL carry `welcome: bool` (true while `welcome_pending_at` is present). `parseAnnouncementSlot` SHALL read it as an optional boolean that defaults to `false` when absent or not boolean.

- **GIVEN** an older daemon whose slot lacks `welcome`
- **WHEN** the frontend parses it
- **THEN** the slot parses with `welcome: false`

### Announcements: Content

#### R9: Welcome post page
`docs/whats-new/welcome/index.html` SHALL contain exactly the HTML in intake § 4 (status `published`).

- **GIVEN** the change is applied
- **WHEN** the file is compared with intake § 4
- **THEN** it matches byte for byte apart from trailing-newline normalization

#### R10: Authoring guide
`docs/whats-new/_README.md` SHALL exist and cover the points in intake § 5 (folder = post ID and the reserved `welcome`, required head fields and shared assets, page shape and media rules, who sees what, voice, and workflow).

- **GIVEN** an author opening `docs/whats-new/`
- **WHEN** they read `_README.md`
- **THEN** they find the post-ID rules, including `welcome`, and the preview and publish workflow

#### R11: End-to-end behavior is verified in the browser
The Playwright announcements spec SHALL cover the fresh-install flow (telemetry notice → close → Welcome corner card → Read opens the welcome post) and the skipped-minor fallback card, with constitution-conformant intent comments.

- **GIVEN** the e2e fixture serving a slot and feed
- **WHEN** the spec runs
- **THEN** both flows pass

### Non-Goals

- No change to the 64-mark cap, the ambient 24-hour rate limit, the reader, or the compiled registry.
- No new routes, settings, or surfaces.
- No hand-run PR evidence recordings in apply (ship-time `/git-pr` owns evidence).

### Design Decisions

#### Newest-read-minor bound for automatic posts
**Decision**: The automatic release post is the newest unread post newer than the newest read release post, up to the running minor.
**Why**: One card per upgrade with no chain through older posts, derived entirely from the existing `posts_read`. The 64-mark cap keeps the newest marks, so it can't change the answer.
**Rejected**: Chaining through all earlier minors (a fresh install walks the whole archive one card at a time); a last-N window (an arbitrary constant with the same chaining).
*Introduced by*: 261206-rxi4-whats-new-reach-welcome-post

#### First-ever mark arms the welcome post
**Decision**: The daemon sets `welcome_pending_at` in the same locked write as the first mark into a mark-less `announcements.json`, and clears it when the welcome post is read.
**Why**: Durable and server-side, so every browser agrees. For a fresh install the first mark is the telemetry notice's `shown`. Clearing on read makes the cap's eviction harmless.
**Rejected**: Requiring an otherwise empty state home (fragile); a browser-side guess from the first slot (not durable, and it disagrees across browsers).
*Introduced by*: 261206-rxi4-whats-new-reach-welcome-post

#### Reserved non-numeric post ID
**Decision**: The welcome post uses the literal ID `welcome`, accepted beside the release pattern.
**Why**: Explicit, and old clients drop it as an invalid ID, so publishing is safe.
**Rejected**: `0.0-welcome` (still needs chip special-casing and squats on the template preview range).
*Introduced by*: 261206-rxi4-whats-new-reach-welcome-post

## Tasks

### Phase 1: Setup

- [x] T001 [P] Add `WelcomePostID` and a `ValidPostID(id) bool` predicate (release ID or `welcome`) in `app/backend/internal/announce/registry.go`. Keep `ParsePostID` release-only. <!-- R3 -->
- [x] T002 [P] Create `docs/whats-new/welcome/index.html` with exactly the HTML in intake § 4, and create `docs/whats-new/_README.md` per intake § 5 <!-- R9 --> <!-- rework: README misdescribes _shared/_templates as unpublished and unvalidated (review should-fix) -->

### Phase 2: Core Implementation

- [x] T003 Store: add `welcome_pending_at` to `state`, arm it on the first-ever mark inside `update`, clear it in `MarkRead(WelcomePostID)`, accept `welcome` in `MarkRead` through `ValidPostID`, and expose the flag (e.g. extend `Snapshot` or add `WelcomePending()`) in `app/backend/internal/announce/store.go`, with tests in `store_test.go` <!-- R7 -->
- [x] T004 Slot and route: add `Welcome bool json:"welcome"` to `announcementsPayload` in `app/backend/api/announcements.go`, populated from the store, with tests in `api/announcements_test.go` (slot field, `welcome` read → 200, other non-release IDs → 400) <!-- R8 -->
- [x] T005 Validator and generator: accept the `welcome/` directory in `readPostTree` (`posts.go`), order it after release posts in `comparePosts`, label it `Welcome` in the archive (`post_site.go`), update `posts_test.go`, `post_site_test.go` and the golden (`testdata/posts.golden.json` or equivalent) <!-- R4 --> <!-- rework: preview feed puts welcome before the 0.0-template entries; posts_test welcome assertion is conditional (review must-fix and should-fix) -->
- [x] T006 Frontend IDs and slot: accept `WELCOME_POST_ID` in `isPostID` (`app/frontend/src/lib/whats-new.ts`), add `welcome` to `AnnouncementSlot` and `parseAnnouncementSlot` (default false), with tests in `whats-new.test.ts` and the contract test <!-- R8 -->
- [x] T007 Frontend selection: rewrite `pickAnnouncement` (notice → welcome → newest unread release post newer than the newest read, ≤ running), make `postMinor`, `announcementVersion` and `announcementHistory` welcome-aware in `app/frontend/src/lib/announcements.ts`, with tests in `announcements.test.ts` covering the intake § 1 table <!-- R1 --> <!-- rework: pickAnnouncement returns Welcome when minor is empty, violating A-016 (review must-fix) -->

### Phase 3: Integration & Edge Cases

- [x] T008 Playwright: extend `app/frontend/tests/e2e/_announcements.ts` fixtures (slot `welcome`, feed `welcome` entry and page) and `app/frontend/tests/e2e/announcements.spec.ts` with the fresh-install flow and the skipped-minor fallback, with intent comments <!-- R11 -->
- [x] T009 Run the verification gates: `just lint`, `cd app/backend && go test ./internal/announce/... ./api/...`, `cd app/frontend && npx tsc --noEmit`, `VITEST_MAX_WORKERS=3` vitest for the touched lib tests, and `just test-e2e announcements` <!-- R11 -->

## Execution Order

- T001 blocks T003, T004 and T005
- T006 blocks T007, and T007 blocks T008

## Acceptance

### Functional Completeness

- [x] A-001 R1: `pickAnnouncement` returns the newest unread release post newer than the newest read release minor, up to the running minor
- [x] A-002 R2: Selection order is notice → welcome → release post
- [x] A-003 R3: `welcome` is accepted by `MarkRead`, the read route, the validator, the generator and `isPostID`, each through a single named constant per language
- [x] A-004 R4: The feed puts `welcome` after all release posts, and the archive labels it `Welcome`
- [x] A-005 R5: History always includes `welcome`, first; the chip reads `Welcome`
- [x] A-006 R6: The welcome candidate requires `whats_new`, `slot.welcome`, no undismissed notice, and a `welcome` feed entry
- [x] A-007 R7: `welcome_pending_at` is armed on the first-ever mark and cleared in the same write as the welcome read
- [x] A-008 R8: The slot carries `welcome`, and the frontend defaults it to false
- [x] A-009 R9: `docs/whats-new/welcome/index.html` matches intake § 4 and validates
- [x] A-010 R10: `docs/whats-new/_README.md` covers the intake § 5 points

### Behavioral Correctness

- [x] A-011 R1: A read mark for the running minor (bare or suffixed) still suppresses all automatic release posts, as before

### Scenario Coverage

- [x] A-012 R1: Unit tests cover each row of the intake § 1 table
- [x] A-013 R11: Playwright covers the fresh-install flow and the skipped-minor fallback, and passes

### Edge Cases & Error Handling

- [x] A-014 R7: A store with existing marks never arms the flag, and cap eviction of the `welcome` mark does not re-arm it
- [x] A-015 R3: Non-release IDs other than `welcome` still return `400` from the read route
- [x] A-016 R1: A dev build (empty minor) and a disabled `whats_new` yield no hosted post

### Code Quality

- [x] A-017 Pattern consistency: New code follows the naming and structure of the surrounding announce/whats-new code
- [x] A-018 No unnecessary duplication: The welcome ID is a single constant per language, and existing helpers (`compareVersions`, `newestPostMarks`, `update`) are reused
- [x] A-019 Type narrowing: Frontend parsing uses guards, not `as` casts
- [x] A-020 Durable before acknowledged: The pending flag is written in the same atomic write as the triggering mark
- [x] A-021 No magic strings: `welcome` appears only through the named constants in code (tests and content excepted)
- [x] A-022 Comments state constraints only, with no narration or change IDs
- [x] A-023 Tests: Added and changed behavior has unit tests, and the UI flow has a Playwright test with intent comments

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Expose the pending flag from the store by extending the snapshot (or a sibling accessor) read in the same `load` | Mirrors how `Snapshot` already feeds `refreshAnnouncements`; one read per publication | S:70 R:90 A:80 D:70 |
| 2 | Confident | A `welcome` read mark is excluded from the newest-read-minor computation | `welcome` has no minor; intake § 1 defines `newestRead` over release IDs only | S:85 R:90 A:85 D:85 |
| 3 | Confident | Archive label `Welcome` is computed in the template data rather than changing the feed JSON | The feed's `id` must stay `welcome` for clients; only the human-facing archive changes | S:75 R:90 A:80 D:80 |
| 4 | Confident | PR evidence (just demo recordings) is left to ship-time `/git-pr` | `_pipeline.md` says evidence is ship-time only | S:90 R:85 A:90 D:90 |

4 assumptions (0 certain, 4 confident, 0 tentative).
