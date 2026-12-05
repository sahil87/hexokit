# Plan: Telemetry notice announcement

**Change**: 261205-igip-telemetry-notice-announcement
**Intake**: `intake.md`

## Requirements

### Announcements: the telemetry notice

#### R1: The registry carries the telemetry notice
`announce.Registry()` SHALL return exactly one compiled notice, identified by an exported constant
`announce.TelemetryNoticeID = "telemetry-notice"`, of kind `KindMustSee`, with the user-approved text
reproduced verbatim:

- Title: `HexoKit now sends anonymous usage pings`
- Body: `Once a day while you use it, this install reports its version, platform and the kind of client connected. No names, paths or terminal content. Sending starts 24 hours after this notice first appears.`

It SHALL carry two links, in this order: `What is sent` → `https://hexokit.com/docs/telemetry/`, and
`Settings` → a `?settings=…` search-parameter link that lands on the `telemetry.enabled` row, using the
most specific address `app/frontend/src/lib/settings-address.ts` supports. `Since` SHALL be a bare
`MAJOR.MINOR.PATCH` equal to the next patch after the newest release tag at implementation time. The
entry MUST satisfy the existing registry invariants.

- **GIVEN** a build of this change
- **WHEN** `announce.Registry()` is called
- **THEN** it returns one entry whose ID is `TelemetryNoticeID`, kind is `KindMustSee`, and whose title and body equal the approved strings byte for byte
- **AND** the existing registry invariant test passes

- **GIVEN** a daemon with no `announcements.json`
- **WHEN** a client connects to `/ws/state`
- **THEN** the `announcements` slot's `entries` contains the telemetry notice with `dismissed: false`

### Telemetry: the notice gate

#### R2: The gate reads the announcements state file
`daemonTelemetryConfig()` SHALL return a `telemetry.Config` whose `Gate` reports
`Store.FirstShownAt(announce.TelemetryNoticeID)` from a store built on `apphome.AnnouncementsPath()`.
Because that function serves both the daemon and the `rk telemetry status` CLI, both processes MUST
derive the answer from the file on disk, never from daemon memory. The always-closed
`closedTelemetryNotice` gate SHALL be removed when nothing else uses it.

- **GIVEN** an `announcements.json` in which `telemetry-notice` has a `first_shown_at` of time T
- **WHEN** the gate's `ShownAt()` is called from a fresh process
- **THEN** it returns `(T, true)`

#### R3: The gate fails closed
If the announcements path cannot be resolved, or the state file is missing, malformed or of an unknown
schema, the gate MUST report "not shown" so that nothing is sent.

- **GIVEN** no `announcements.json`, or one containing invalid JSON
- **WHEN** `ShownAt()` is called
- **THEN** it returns `(zero time, false)`
- **AND** `rk telemetry status` reads `off — waiting for the in-app notice to be shown`

#### R4: Status follows the notice
With telemetry enabled on a build that has a collector URL and a release version,
`rk telemetry status` SHALL report, in order as the notice ages: waiting for the notice; then
`off — notice shown <time>; sending starts <time + 24h>`; then `on`.

- **GIVEN** the notice was first shown at T
- **WHEN** status is read at a time before T + `telemetry.GracePeriod`
- **THEN** the reason is `notice shown <T>; sending starts <T + GracePeriod>`
- **WHEN** status is read at or after T + `telemetry.GracePeriod`
- **THEN** telemetry reports enabled with no reason

### Testing: rigs and evidence

#### R5: Test rigs start with the notice dismissed
Every automated rig that starts a daemon on a fresh state home (the e2e lane, the demo lanes, and the
desktop-shell lanes) SHALL start with `telemetry-notice` already dismissed, arranged once in shared
test infrastructure. Product code MUST NOT gain any switch, environment variable or build condition
that hides the notice for tests.

- **GIVEN** a fresh `just test-e2e` rig
- **WHEN** any spec that uses the real state socket loads the app
- **THEN** no announcement reader or preview is shown for the telemetry notice
- **AND** the control-gallery screenshot baselines are unchanged

#### R6: The notice has its own spec and recording
A Playwright spec SHALL prove, on desktop and mobile viewports, that the reader shows the notice with
the approved title and body, that `Settings` opens the settings overlay at the telemetry row, and that
closing the reader dismisses the notice. Each `test()` MUST carry the JSDoc intent block and the file
its header comment (Constitution § Test Intent Comments). A `just demo` spec SHALL record the same
flow for PR evidence.

- **GIVEN** a slot whose entries contain the telemetry notice, undismissed
- **WHEN** the app loads
- **THEN** the reader opens on the notice, `shown` is reported, and closing it reports `dismiss`

### Docs: the public page

#### R7: The public page describes the notice
`docs/site/telemetry.md` SHALL state that an in-app notice is shown first and that sending starts 24
hours after it is first shown, consistent with the notice text. No other content changes.

- **GIVEN** the published page
- **WHEN** a reader looks for when sending starts
- **THEN** the page says it begins 24 hours after the in-app notice first appears

### Non-Goals

- Any change to the announcements mechanism, the reader, the preview, or the telemetry sender beyond the gate wiring
- Any change to the collector, its repo, or the payload contract
- A hosted what's-new post about telemetry
- Rewording the approved notice text

### Design Decisions

#### The gate is a second store over the same file
**Decision**: `daemonTelemetryConfig()` builds its own `announce.Store` from `apphome.AnnouncementsPath()` and the gate calls `FirstShownAt` on it, separately from the store handed to the API server.
**Why**: `daemonTelemetryConfig()` is called by the daemon and by the `rk telemetry status` CLI, which is a different process; a store re-reads the file on every call, so both see the same durable answer (Constitution II: external writes win).
**Rejected**: passing the API server's store into the telemetry config — the CLI has no API server, so status would disagree with the daemon.
*Introduced by*: 261205-igip-telemetry-notice-announcement

#### Rigs are seeded, the product is not switched
**Decision**: test rigs write an `announcements.json` that marks the notice dismissed when they lay out their state home.
**Why**: a must-see notice opens a focus-trapping reader on every fresh state home, which would break unrelated specs; seeding uses the same file a real dismissal writes.
**Rejected**: a product-code flag or environment variable that hides notices under test — forbidden by Constitution § Test Integrity and by the env-var rule in Constitution IV.
*Introduced by*: 261205-igip-telemetry-notice-announcement

#### The notice spec drives the reader through the state-socket mock
**Decision**: the notice's own e2e and demo specs inject the slot through `app/frontend/tests/e2e/_announcements.ts`; gate behaviour against the real store is proven in Go.
**Why**: all specs in a run share one daemon, so un-dismissing the notice on the real rig would surface the reader in specs running in parallel.
**Rejected**: resetting the rig's `announcements.json` inside the spec — races with parallel workers.
*Introduced by*: 261205-igip-telemetry-notice-announcement

## Tasks

### Phase 1: Setup

- [x] T001 Read `docs/memory/run-kit/announcements.md`, `docs/memory/run-kit/telemetry.md`, `app/backend/internal/announce/{registry,store}.go`, `app/backend/internal/telemetry/status.go`, `app/backend/cmd/rk/{serve,telemetry}.go` and `app/frontend/src/lib/settings-address.ts`; determine the newest release tag and the exact `?settings=` address of the `telemetry.enabled` row <!-- R1 -->

### Phase 2: Core Implementation

- [x] T002 Add `TelemetryNoticeID` and the notice entry to `app/backend/internal/announce/registry.go` with the approved title/body verbatim, the two links, and `Since` set to the next patch after the newest tag <!-- R1 -->
- [x] T003 Extend the announce package tests (`app/backend/internal/announce/`): exactly one entry with `TelemetryNoticeID`, kind `KindMustSee`, title/body equal to the approved strings, links as specified; fix any existing Go test or golden that assumed an empty registry (`app/backend/api/announcements_test.go`, slot tests) <!-- R1 -->
- [x] T004 In `app/backend/cmd/rk/serve.go`, replace `closedTelemetryNotice` with a gate backed by `announce.NewStore(apphome.AnnouncementsPath(), announce.Registry())` and `FirstShownAt(announce.TelemetryNoticeID)`; fail closed when the path cannot be resolved <!-- R2 -->
- [x] T005 Add Go tests for the gate with the real store against a temp state dir: not shown with no file, not shown with a corrupt file, shown at T after `MarkShown`, and the `rk telemetry status` reason before the notice, inside the grace period and after it (`app/backend/cmd/rk/`) <!-- R3 -->
- [x] T006 [P] Update `docs/site/telemetry.md` so it says an in-app notice appears first and sending starts 24 hours after it is first shown <!-- R7 -->

### Phase 3: Integration & Edge Cases

- [x] T007 Seed every automated rig's state home with an `announcements.json` (schema 1) marking `telemetry-notice` shown and dismissed: the rig layout in `scripts/test-e2e.sh` (all rigs it lays out), and confirm `scripts/demo.sh`, `just pw` rigs and the desktop lanes under `app/desktop/tests/` inherit it or seed the same way; add no product-code switch <!-- R5 -->
- [x] T008 Add `app/frontend/tests/e2e/telemetry-notice.spec.ts` (file header + per-test JSDoc intent blocks; desktop and mobile): reader opens on the notice with the approved text, `Settings` lands on the telemetry row, closing reports `dismiss`; drive the slot through `_announcements.ts` and say so in the header <!-- R6 -->
- [x] T009 Add `app/frontend/tests/demo/telemetry-notice.demo.ts` recording the notice, the `Settings` link, turning telemetry off and closing the reader <!-- R6 -->
- [x] T010 Fix any frontend unit or e2e test that assumed an empty compiled registry or breaks with the seeded state file <!-- R5 -->

### Phase 4: Polish

- [x] T011 Run the verification gates in order through `just` (`just lint`, `just test-backend`, frontend type check, `just test`, `just build`) and `just test-e2e "control-gallery"`; confirm the control-gallery baselines are unchanged <!-- R5 -->

## Execution Order

- T002 blocks T003, T004 and T008
- T004 blocks T005
- T007 must land before T011's e2e run

## Acceptance

### Functional Completeness

- [x] A-001 R1: `announce.Registry()` returns exactly one entry, with ID `TelemetryNoticeID`, kind `KindMustSee`, the approved title and body verbatim, and the two specified links <!-- Review: The title (39 bytes) and body (199 bytes) match R1 and the Playwright fixture byte for byte. The latest tag is v3.26.3 and the notice has Since 3.26.4. -->
- [x] A-002 R2: `daemonTelemetryConfig()` returns a gate that reports `FirstShownAt(TelemetryNoticeID)` from the announcements state file, and `closedTelemetryNotice` is gone <!-- Review: Both the daemon and the CLI call daemonTelemetryConfig(). Store.FirstShownAt opens the announcements file on every read. The prior empty registry and closed gate are still described in the two memory topics slated for hydrate. -->
- [x] A-003 R3: with a missing, malformed or unresolvable state file the gate reports "not shown" <!-- Review: The real-store tests cover a missing file, invalid JSON, an unknown schema, a zero timestamp and an unavailable path. -->
- [x] A-004 R4: `rk telemetry status` reports the waiting, grace-period and on states as the notice ages <!-- Review: TestTelemetryCLIStatusUsesAnnouncementState checks the CLI output before the mark, one nanosecond before the deadline, and exactly at the deadline. -->
- [x] A-005 R5: every automated rig starts with the notice dismissed through shared test infrastructure <!-- Review: scripts/test-e2e.sh calls make_state_home for the single rig and each multi-worker rig. Desktop e2e, web demo and shell demo all use this harness. just pw attaches to an existing daemon. The headless Go home-migration test boots a prepopulated legacy install and opens no viewer. -->
- [x] A-006 R6: a notice e2e spec and a demo spec exist and pass on desktop and mobile <!-- Review: All four notice cases and both desktop/mobile demos passed in review. The before/after recordings exist. The demo uses the fixture for the notice and the real daemon for the preference. -->
- [x] A-007 R7: `docs/site/telemetry.md` describes the notice and the 24-hour start

### Behavioral Correctness

- [x] A-008 R2: on a release build with the notice never shown, status still reads `off — waiting for the in-app notice to be shown` and nothing is sent <!-- Review: TestTelemetryDueConditions verifies an unseen notice suppresses both a ping and creation of an install ID. -->
- [x] A-009 R1: the notice body's "24 hours" matches `telemetry.GracePeriod`

### Removal Verification

- [x] A-010 R2: no always-closed gate type remains wired into `daemonTelemetryConfig()`

### Scenario Coverage

- [x] A-011 R3: Go tests cover the gate before any mark, inside the grace period, after it, and with a corrupt file, using the real `announce.Store`
- [x] A-012 R6: the e2e spec asserts the approved title and body, the `Settings` destination, and the `dismiss` call <!-- Review: Both viewports exercised the all/telemetry.enabled URL, visible switch, shown and dismiss marks, and a reload after dismissal. -->
- [x] A-013 R1: a test proves the `announcements` slot (or `Store.Snapshot`) carries the notice undismissed on a fresh state file

### Edge Cases & Error Handling

- [x] A-014 R3: the CLI and the daemon agree on the gate when the state file changes on disk between calls
- [x] A-015 R5: the control-gallery screenshot baselines are unchanged and no unrelated spec sees a reader <!-- Review: The diff contains no baseline edits. T011 records byte-identical gallery captures on the base and change. The real-socket telemetry settings spec passed on desktop and mobile. -->

### Code Quality

- [x] A-016 Pattern consistency: new code follows the naming and structure of `internal/announce`, `internal/telemetry` and `cmd/rk`
- [x] A-017 No unnecessary duplication: the notice ID is defined once and reused by the registry, the gate and Go tests
- [x] A-018 No magic strings: the notice ID is a named constant; no change IDs or PR numbers in comments
- [x] A-019 Tests cover the added behaviour; every new Playwright `test()` carries the intent JSDoc and the spec file a header comment
- [x] A-020 No product-code switch, env var or build condition hides the notice for tests
- [x] A-021 The verification gates pass through `just` recipes (`just lint`, backend tests, frontend type check, `just test`, `just build`) <!-- Review: Open. The full just test run recorded under T011 exited 1 on the two gallery snapshots and three Xvnc GUI cases also seen on base. The review reran lint, the frontend type check, affected Go tests and 15 browser tests successfully. A separate full backend rerun ended on SIGTERM after the API package passed. T011 records an earlier full backend pass. CI verification remains pending. --> <!-- Sequencer: met on CI. All checks on PR #1287 passed at commit 62bc4027, the reviewed tree: Backend (go test), Frontend (vitest + tsc), Code bridge, E2E shards 1-4 (including control-gallery), Desktop, and the CI gate. `just lint` and `just build` passed locally under T011. The five local browser failures reproduce on the base commit and do not occur on CI. -->

### Security

- [x] A-022 R3: no test or code path in this change can contact the real collector, and the gate cannot open without a durable `first_shown_at` <!-- Review: Only the release workflow stamps the production collector URL. The CLI test uses a loopback HTTP server, the browser rigs build without a collector URL, and a missing or zero first_shown_at closes the gate. -->

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`
- **T011 local verification, recorded as observed (2026-12-05, shared dev box under heavy load).** Passed: `just setup`, `just lint`, `just test-backend` (on rerun), `just check`, the backend, release and frontend-unit phases of `just test` (6,867 frontend tests, with Vitest limited to four workers), `just build`, all four telemetry-notice Playwright tests, and the before/after demos on desktop and mobile. The full browser phase of `just test` exited 1: 694 passed, 6 flaky, 2 skipped, 5 failed. The five failures are not caused by this change: both control-gallery captures differ from the committed baselines by 56 anti-aliasing pixels, and the captures are byte-identical to captures taken on the base commit `59646386` (verified by the sequencer with `cmp`); the committed baselines are unchanged. Three real-Xvnc GUI cases could not reach the GUI, and a representative one fails at the same reachability check on the base. The worker returned `status: failure` for T011 on the non-zero exit; the sequencer marked the task done on this evidence, with CI on the PR as the arbiter for the browser suite.

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant.

## Deferred Findings

- scope — `app/backend/internal/announce/registry.go:47` — The approved “Once a day” wording understates how often a report may be sent. A new client kind can trigger a second successful ping on the same UTC day, as documented in `docs/site/telemetry.md:5` and exercised in `app/backend/internal/telemetry/sender_test.go:200`. Revising the notice requires fresh copy approval.
- should-fix — `app/frontend/tests/demo/telemetry-notice.demo.ts:22` — The recording selects an empty or populated notice list from the before/after flag. Both recordings could therefore look correct against the same binary. Source the entries from the running build’s announcements slot and replay them as undismissed in the fixture so each recording reflects the build it exercises.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | The notice text, kind and ID are exactly as the intake states | The user approved the wording verbatim; `must-see` is the only kind the registry has | S:95 R:80 A:95 D:95 |
| 2 | Certain | The gate is a store built inside `daemonTelemetryConfig()` over `apphome.AnnouncementsPath()` | That function is shared by the daemon and the CLI on `main`; the store re-reads the file per call | S:85 R:80 A:95 D:85 |
| 3 | Confident | Rigs are seeded with a dismissed notice in the state-home layout of `scripts/test-e2e.sh`, with other lanes inheriting or seeding the same way | The intake names this as the example approach; the exact files each lane needs are for apply to confirm | S:65 R:80 A:75 D:65 |
| 4 | Confident | The notice's e2e and demo specs use the state-socket mock; real-store behaviour is proven in Go | One daemon is shared by parallel Playwright workers, so un-dismissing on the real rig would leak the reader into other specs | S:60 R:80 A:80 D:65 |
| 5 | Confident | `Since` is the next patch after the newest tag | Ordering only; releases are tag-driven | S:60 R:90 A:80 D:70 |
| 6 | Confident | The `Settings` link uses the most specific `?settings=` address the address module supports for the telemetry row | The intake leaves the exact address to implementation | S:55 R:90 A:80 D:70 |

6 assumptions (2 certain, 4 confident, 0 tentative).
