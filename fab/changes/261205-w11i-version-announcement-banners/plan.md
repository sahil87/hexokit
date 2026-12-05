# Plan: Version announcement banners

**Change**: 261205-w11i-version-announcement-banners
**Intake**: `intake.md`

## Requirements

### Run-kit: Announcement registry and state

#### R1: Notice registry and read marks

The daemon MUST compile an empty notice registry with typed kinds, validated IDs and links, and numeric release ordering. It MUST serialize shown, dismissed and read marks to the state home atomically before acknowledging a mutation, preserve existing timestamps, re-read external edits, treat missing or corrupt state as empty, and retain the 64 newest post marks.

- **GIVEN** a notice that has never been shown
- **WHEN** it is dismissed twice
- **THEN** the same first-shown and dismissal timestamps remain on disk and the notice is ineligible.

### Run-kit: Configuration and delivery

#### R2: Registry setting

The settings registry MUST expose `announcements.whats_new` with the agreed label, live metadata and a true default.

- **GIVEN** a host config without the key
- **WHEN** a user disables it and subsequently unsets it
- **THEN** the saved value is first false and then defaults to true.

#### R3: Host-global slot and mutations

The state socket MUST replay the announcements slot with the running minor, setting, all notices in order and post marks. The three POST routes MUST validate the IDs, acknowledge durable writes, and rebroadcast the slot. Settings updates MUST rebroadcast it as well.

- **GIVEN** two connected viewers and one unread post
- **WHEN** either viewer marks it read
- **THEN** both receive the updated marks.

### Run-kit: Announcement feed

#### R4: Hosted feed

The browser MUST derive list, post and thumbnail URLs from the build-time base. Ambient loading MUST require an enabled release minor and use a localStorage cache with a daily attempt limit per minor. Requests MUST terminate after five seconds. The client MUST validate schema and entries, render title and teaser as bounded text, and suppress failures in the ambient UI. Help MUST refetch the list on demand.

- **GIVEN** an enabled release minor with a valid cached list and a recent fetch attempt
- **WHEN** the page loads
- **THEN** the cache is used without another request.

#### R5: Selection and history

The UI MUST surface a notice before any post. A post MUST match the running minor and be unread. The pager MUST walk all registry entries and posts through the running minor, ordered oldest to newest, and include all posts for development builds. Paging MUST leave marks alone.

- **GIVEN** a current-minor post, a future-minor post and an eligible notice
- **WHEN** the app receives the slot
- **THEN** the notice takes priority and the future post is excluded from history.

### Run-kit UI: Announcement surfaces

#### R6: Small form

The app MUST display a nonmodal corner card on desktop or a ticker under the top bar on mobile and while the desktop layout shows a native web guest. The corner card MUST clear status chrome. The ticker MUST fit at 375 px and expose 36 px coarse controls. Read and dismiss MUST follow the intake's per-lane mutations.

- **GIVEN** an unread post and a native guest in the layout
- **WHEN** the small form renders
- **THEN** it renders a ticker outside the guest stage.

#### R7: Large banner and discovery

The app MUST provide a wide dialog with native notice content, a sandboxed and themed post iframe, keyboard and button paging, and an archive link on a failed Help load. Only the first slot of a page load MAY automatically open a notice. The overflow and palette MUST expose the agreed actions and enabled states.

- **GIVEN** the first slot contains an eligible notice
- **WHEN** the dialog renders and is closed
- **THEN** it reports shown, then dismisses the notice.
- **GIVEN** a framed post
- **WHEN** the post sends Escape or an arrow message from its own window
- **THEN** the dialog closes or pages accordingly.

### Run-kit: Verification

#### R8: User workflow and gates

The change MUST exercise the announcement workflow on desktop, mobile, and the affected Electron fallback with controlled fixtures, record evidence, and run the project gates.

- **GIVEN** a mocked feed and slot
- **WHEN** the workflow runs in the isolated rig
- **THEN** the surface, navigation, failure and dismissal behavior are verified without accessing the published site.

### Non-Goals

- Publishing infrastructure, real posts and notices, migration of older notices, card expiry, native Help menu and CLI verbs stay outside this change.

## Tasks

### Phase 1: Setup

- [x] T001 Add the registry setting and test persistence in `app/backend/internal/settings/settings.go`, `app/backend/internal/settings/announcement_test.go`, `app/backend/internal/settings/registry_test.go` and `app/backend/internal/settings/settings_test.go`. <!-- R2 -->

### Phase 2: Core Implementation

- [x] T002 Implement the registry, ID parsing and durable store in `app/backend/internal/announce/registry.go`, `app/backend/internal/announce/store.go`, `app/backend/internal/announce/store_test.go` and `app/backend/internal/apphome/apphome.go`. <!-- R1 -->
- [x] T003 Wire endpoints and slot in `app/backend/api/announcements.go`, `app/backend/api/announcements_test.go`, `app/backend/api/router.go`, `app/backend/api/settings.go`, `app/backend/api/settings_test.go`, `app/backend/api/sse.go`, `app/backend/api/state_ws.go` and `app/backend/cmd/rk/serve.go`. <!-- R3 -->
- [x] T004 Implement list loading and caching with unit tests in `app/frontend/src/lib/whats-new.ts` and `app/frontend/src/lib/whats-new.test.ts`. <!-- R4 -->
- [x] T005 Add slot parsing, client mutations and selection/history logic in `app/frontend/src/contexts/session-context.tsx`, `app/frontend/src/api/client.ts`, `app/frontend/src/lib/announcements.ts` and `app/frontend/src/lib/announcements.test.ts`. <!-- R5 -->

### Phase 3: Integration & Edge Cases

- [x] T006 Implement responsive small forms and guest-aware placement in `app/frontend/src/components/announcement-preview.tsx`, `app/frontend/src/components/announcement-preview.test.tsx`, `app/frontend/src/components/web-frame-native.tsx`, `app/frontend/src/lib/native-guest-presence.ts` and `app/frontend/src/globals.css`. <!-- R6 -->
- [x] T007 Add the reader, lifecycle, Help row and palette in `app/frontend/src/components/announcement-dialog.tsx`, `app/frontend/src/contexts/announcements-context.tsx`, `app/frontend/src/components/dialog.tsx`, `app/frontend/src/app.tsx`, `app/frontend/src/components/top-bar-overflow-menu.tsx`, `app/frontend/src/hooks/use-global-palette-actions.ts`, `app/frontend/src/lib/palette/announcements.ts`, `app/frontend/src/components/top-bar.tsx`, `app/frontend/src/components/settings-dialog.tsx`, `app/frontend/src/components/announcement-dialog.test.tsx`, `app/frontend/src/lib/palette/announcements.test.ts` and `app/frontend/src/hooks/use-global-palette-actions.test.tsx`. <!-- R7 -->
- [x] T008 Add mocked Playwright coverage and before/after evidence using `app/frontend/tests/e2e/_state-socket-mock.ts`, `app/frontend/tests/e2e/_announcements.ts`, `app/frontend/tests/e2e/announcements.spec.ts`, `app/frontend/tests/demo/announcements.demo.ts` and `app/desktop/tests/demo/announcements.demo.ts`; run the project gates. <!-- R8 -->

## Acceptance

### Functional Completeness

- [ ] A-001 R1: Registry invariants, notice history, idempotence, durable state and mark limits hold.
- [ ] A-002 R2: The setting defaults on, persists off and is exposed live in the registry.
- [ ] A-003 R3: The slot and all three POST routes carry the agreed payload and status behavior.
- [ ] A-004 R4: The list is fetched, validated, cached and refreshed as specified.
- [ ] A-005 R5: Notice priority and version-bounded history hold, including development mode.
- [ ] A-006 R6: The small form fits its viewport, clears status chrome and sends the correct mutations.
- [ ] A-007 R7: The reader, overflow and palette implement the agreed opening, closing, and paging paths.
- [ ] A-008 R8: The mocked workflow, recordings and gates are accounted for.

### Scenario Coverage

- [ ] A-009 R3: The replay reflects saved state and connected viewers receive updates.
- [ ] A-010 R7: A notice opens automatically at page load and appears in the small form if it becomes eligible later.

### Edge Cases & Error Handling

- [ ] A-011 R1: External edits, missing files and corrupt files are handled on read.
- [ ] A-012 R4: Failed ambient loads stay quiet and failed Help loads show an archive link.
- [ ] A-013 R6: The native guest uses the ticker and mobile has no horizontal overflow.

### Code Quality

- [ ] A-014 Pattern consistency: Code and tests follow neighboring conventions and remain focused.
- [ ] A-015 Reuse: The settings registry, socket, atomic writer, dialog and palette primitives are reused.
- [ ] A-016 Durable state: Mutations reach disk before acknowledgment and reads use the current file.
- [ ] A-017 Types: The Go notice kind is closed and untrusted frontend payloads are narrowed.
- [ ] A-018 Surface: No dependency, user route, polling or extra settings surface is introduced.
- [ ] A-019 Comments: Comments document constraints and test intent.

### Security

- [ ] A-020 R3: Notice IDs and hosted post IDs are validated before writes.
- [ ] A-021 R7: The iframe is sandboxed, sends no referrer, and only the current frame's agreed key messages are handled.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Any read mark for a minor suppresses further automatic cards for that minor | Reconciles suffix support in history with one surfaced post per minor | S:71 R:83 A:86 D:66 |
| 2 | Confident | Record failed ambient attempts for the 24-hour limit and keep the last good list cached | The intake caps requests and specifies a quiet failure for the small form | S:73 R:84 A:88 D:69 |
| 3 | Confident | Notices use numeric patch ordering within a minor and posts in the same minor retain their feed order | The notice supplies a full release while posts publish with only a minor | S:60 R:85 A:90 D:70 |

3 assumptions (0 certain, 3 confident, 0 tentative).
