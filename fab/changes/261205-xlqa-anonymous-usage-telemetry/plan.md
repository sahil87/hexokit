# Plan: Anonymous usage telemetry

**Change**: 261205-xlqa-anonymous-usage-telemetry  
**Intake**: [intake.md](intake.md)

## Requirements

### Configuration: Telemetry preference

#### R1: Live opt-out
The settings registry MUST provide the default-on, live `telemetry.enabled` preference in Behavior. An invalid value MUST read as false. The key MUST serialize only when false and SHALL have no environment override. The install identity SHALL live in the state home.

- **GIVEN** a missing, valid, or malformed telemetry value
- **WHEN** the registry loads and saves the configuration
- **THEN** the missing value defaults to true, a malformed value stays off, and only false is serialized.

### Backend: Anonymous daily usage

#### R2: Coarse client kinds
The classifier MUST produce the intake's four typed, allowlisted client buckets and share its UA matching with the existing terminal device classification. Only Mozilla-bearing state-socket clients that complete hello SHALL be counted. The User-Agent SHALL never be retained, logged, or sent.

- **GIVEN** a browser, Electron shell, or automated client opening a state socket
- **WHEN** it completes hello
- **THEN** the recorder receives only qualified, coarse client kinds, and disconnects decrement the corresponding live count.

#### R3: Daily collection, delivery, and state
The daemon MUST keep active counts and daily observed kinds, including live connections at UTC rollover; the recorder's observation day only moves forward — no acknowledgement, retry, or stale timestamp may roll it back to an earlier day or erase observations of the current day. When the setting, collector URL, release version, gate and grace period, retirement, and daily set permit, it MUST debounce for 60 seconds and POST the intake's v1 payload with a 10-second deadline. It MUST enforce both 12-per-day limits, retain acknowledged cumulative kinds, honor the response table, and retry transient errors at the next natural trigger. It MUST mint a random v4 identity only when sending is due, write state atomically with mode 0600, recover from invalid state, and forget the identity on an observed opt-out.

State ownership (corrected in rework cycle 3; intake § 3 "State file"):
- All telemetry identity and accounting state — install ID, sent day, sent and attempted kinds, daily count, retired version — lives only in `<state>/telemetry.json`. `config.yaml` carries only `telemetry.enabled`; no counter, comment, or other telemetry file is written to the config home.
- The daemon is the only writer of `telemetry.json`. The CLI only deletes it, after its opt-out is saved. The cross-process registry write lock guards `config.yaml` only; the state file needs no lock beyond the sender's in-process serialization and atomic rename.
- A request MAY be sent only after its reservation — the attempt count, the attempted client kinds, and any newly minted ID — is durably written to the state file, so a same-day retry after a failed attempt (5xx, 429, timeout) and a daemon restart still carries the cumulative set. If that write fails, nothing is sent (fail closed). This covers an opt-out whose delete failed: a state directory that cannot be written cannot carry a new reservation.
- A 410 is recorded in the state file as the retired version. Until that write succeeds the sender MUST NOT send for that version, and it retries the write at the next trigger.
- On an observed opt-out (Settings, CLI, or a hand edit to `config.yaml`) the daemon forgets the identity: it removes the install ID and all daily history. If a retired version is recorded, the state file is rewritten to hold only that `retired_version` (no ID, no history), so the 410 survives the opt-out; otherwise the file is deleted. The CLI `disable` follows the same rule. If this cleanup fails, it MUST NOT send with that identity again while running, keeps retrying the cleanup at each trigger, and status reports the failure.

- **GIVEN** an open notice gate and an eligible release with an active browser
- **WHEN** the debounce elapses and the collector acknowledges the payload
- **THEN** only the contracted fields are sent and the acknowledgement reaches disk.
- **GIVEN** an existing identity and a settings opt-out
- **WHEN** the daemon observes the off setting
- **THEN** the state file is deleted and a later send uses a new identity.
- **GIVEN** a POST started just before UTC midnight with clients connecting after midnight
- **WHEN** its response is handled after midnight
- **THEN** the recorder stays on the new day with its observations intact.
- **GIVEN** a state file that cannot be written
- **WHEN** a ping would otherwise be due
- **THEN** no request is sent.
- **GIVEN** a failed attempt for Chrome and a same-day daemon restart
- **WHEN** Safari connects and the retry is sent
- **THEN** the request carries both Chrome and Safari under the same install ID.
- **GIVEN** a recorded 410 for the running version
- **WHEN** telemetry is disabled and re-enabled, and a fresh daemon starts from the same files
- **THEN** no ID remains after the opt-out, status reports the collector retirement, and nothing is sent for that version.

#### R4: Release and notice wiring
The daemon MUST use a closed `NoticeGate` in this change. The release workflow alone SHALL stamp the collector URL.

- **GIVEN** the workflow-built release and a connected client
- **WHEN** the daemon checks the gate
- **THEN** the gate reports that no notice was shown, and there is no ping or newly minted identity.

### Controls: CLI and dashboard

#### R5: CLI controls and status
The CLI MUST expose `rk telemetry status|enable|disable` in Cobra and the machine-readable help tree. Status MUST show the effective reason, identity, last sent day, and sent kinds, with a JSON form. Enable and disable MUST write through the registry without a daemon. Disable MUST also remove telemetry state. The CLI SHALL never send or mint an identity.

- **GIVEN** a source build or a release in any notice or retirement state
- **WHEN** an operator runs `rk telemetry status`
- **THEN** it reports the corresponding reason and existing state.

#### R6: Dashboard controls
The Settings overlay MUST render the Behavior switch from the registry. The global palette MUST offer the corresponding Enable or Disable action and persist through the settings API. Both workflows MUST work at desktop and mobile sizes.

- **GIVEN** telemetry is enabled in the registry
- **WHEN** a viewer disables it in Settings and then enables it from the palette
- **THEN** the daemon observes both durable changes and the controls reflect the current preference.

### Public documentation: Contract and privacy

#### R7: Public telemetry page
The site MUST publish the v1 example and field rules, timing and release rules, collected and excluded data, transit and retention details, and opt-out and status instructions.

- **GIVEN** a reader opens the telemetry documentation
- **WHEN** they review the data policy or look for the opt-out
- **THEN** they can verify the exact payload and control the preference locally.

### Non-Goals

- Notice delivery and opening the gate, PWA detection, an environment opt-out, other toolkit telemetry, a doctor row, and collector changes.
- Apply-stage PR evidence capture and memory hydration.
- Opt-outs the daemon never observes (a hand edit to `config.yaml` made and reverted while it is not running) and hand edits or deletions of `telemetry.json`. Per the intake, their worst case is one extra ping or a new ID.
- A 410 whose write to the state file fails (for example, the state directory turns read-only during the request) and a daemon restart before the next retry. The running sender suppresses that version; after such a restart the worst case is one extra request, which the collector answers with 410 again.

## Tasks

### Phase 1: Setup

- [x] T001 Add and test the registry preference and state path in `app/backend/internal/settings/settings.go`, `app/backend/internal/settings/settings_test.go`, `app/backend/internal/settings/registry_test.go`, `app/backend/api/settings_test.go`, `app/backend/internal/apphome/apphome.go`, and `app/backend/internal/apphome/apphome_test.go`. <!-- R1 --> <!-- rework: settings.Update serializes only within one process; a concurrent daemon save can revert a CLI opt-out — add a cross-process lock around the read-modify-write; an existing-but-unreadable config.yaml must not read telemetry as on --> <!-- rework: cycle 2: preference reads must not depend on the write lock (lock contention is not a read failure); a failed settings save must not advance the reset counter --> <!-- rework: cycle 3 (revise requirements): remove the telemetry generation counter — the config.yaml comment, `telemetry.reset`, and `InvalidateTelemetry`; config.yaml carries only `telemetry.enabled`; keep the cross-process registry write lock -->

### Phase 2: Core Implementation

- [x] T002 Share UA matching in `app/backend/internal/clientkind/clientkind.go` and `app/backend/api/terminals_ws.go`, and pin buckets in `app/backend/internal/clientkind/clientkind_test.go`. <!-- R2 -->
- [x] T003 Implement the recorder, v1 payload, persistence, sender, and status evaluation in `app/backend/internal/telemetry/recorder.go`, `app/backend/internal/telemetry/contract.go`, `app/backend/internal/telemetry/state.go`, `app/backend/internal/telemetry/sender.go`, `app/backend/internal/telemetry/status.go` and test them in `app/backend/internal/telemetry/contract_test.go` and `app/backend/internal/telemetry/sender_test.go`. <!-- R3 --> <!-- rework: disabled-interval client kinds leak after re-enable; status reports the reserved attempt day instead of the last confirmed send; sender must fail closed when config.yaml exists but cannot be read --> <!-- rework: cycle 2: opt-out observed during an in-flight POST must forget/invalidate; a 410 must be recorded even if the preference read fails; transient read failures must not erase eligible observations; status must report a settings-read error as its own reason --> <!-- rework: cycle 3 (revise requirements): implement R3 state ownership — all state in telemetry.json, durable reservation before any send, 410 persisted before suppression is lifted, no state-dir lock, forward-only observation day --> <!-- rework: manual (revise requirements): persist attempted client kinds in the reservation; on opt-out keep only retired_version in telemetry.json (delete the file when there is none) in the daemon and in `rk telemetry disable`; status reports the retirement after an opt-out -->

### Phase 3: Integration & Edge Cases

- [x] T004 Connect eligibility and lifecycle to `app/backend/api/router.go`, `app/backend/api/state_ws.go`, and test them in `app/backend/api/state_ws_test.go`. <!-- R2 -->
- [x] T005 Wire the closed gate and opt-out in `app/backend/cmd/rk/serve.go`, `app/backend/cmd/rk/root.go` and `app/backend/api/settings.go`; stamp the URL in `.github/workflows/release.yml`. <!-- R4 --> <!-- rework: POST /api/settings confirms disable while the old install ID survives a failed delete, so re-enable can reuse it -->
- [x] T006 Register and test the CLI in `app/backend/cmd/rk/root.go`, `app/backend/cmd/rk/telemetry.go`, `app/backend/cmd/rk/telemetry_test.go`, `app/backend/cmd/rk/help_dump_test.go`. <!-- R5 -->
- [x] T007 Implement Settings and palette controls in `app/frontend/src/components/settings-dialog.tsx`, `app/frontend/src/components/settings-dialog.test.tsx`, `app/frontend/src/components/command-palette.tsx`, `app/frontend/src/app.tsx`, `app/frontend/src/hooks/use-global-palette-actions.ts`, and `app/frontend/src/lib/palette/telemetry.ts`, `app/frontend/src/lib/palette/telemetry.test.ts`. Add verification and a ship-stage demo spec in `app/frontend/tests/e2e/telemetry.spec.ts` and `app/frontend/tests/demo/telemetry.demo.ts`. <!-- R6 --> <!-- rework: palette Telemetry toggle does not update the open Settings dialog's switch; demo spec must branch on DEMO_VARIANT and assert both controls on the after build -->

### Phase 4: Polish

- [x] T008 Document the public contract in `docs/site/telemetry.md` and link it from `README.md`. <!-- R7 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: The registry exposes a live Behavior setting with a default of true and false-only serialization, and the identity path is under the state home. <!-- Re-review cycle 3: The registry still defaults on and serializes the preference only when false. The config writer emits no generation comment or telemetry sidecar, and the identity stays in the state home. -->
- [x] A-002 R2: Qualified completed state sockets record the four coarse buckets and remove their active count on disconnect. <!-- Review: The state-socket test verified balanced callbacks after hello and excluded script clients. -->
- [ ] A-003 R3: The daemon sends cumulative v1 requests on qualifying days and durably maintains acknowledgement, retry, and retirement state. <!-- Re-review cycle 3: The old directory-lock and midnight cases pass. A 503 followed by a same-day restart lost the attempted Chrome kind from the next request. A restart before retrying a failed 410 write also let the retired version send again. -->
- [x] A-004 R4: The collector URL is release-only and the wired notice gate reports that the notice has never been shown. <!-- Review: Only the release workflow stamps the URL. The daemon wires closedTelemetryNotice. -->
- [ ] A-005 R5: Status, enable, and disable work from the CLI and appear in the help dump. <!-- Re-review cycle 3: CLI enable, disable and help registration work. After a persisted 410 and an observed Settings off/on cycle, the shared CLI status reader returned on while the running sender continued to honor the retirement. -->
- [x] A-006 R6: Settings and the global palette read and change the preference. <!-- Re-review: Both desktop and mobile Playwright cases verified that a palette write reaches disk and immediately updates the switch in the already-open Settings dialog. -->
- [x] A-007 R7: The public page exposes the v1 contract and local privacy controls. <!-- Review: The linked public page covers the v1 payload, release and notice timing, retention, and local controls. -->

### Behavioral Correctness

- [x] A-008 R2: Existing terminal classification tests pass, including the default iPad UA behavior. <!-- Review: The backend suite passed TestDeviceClass and the classifier table, including the default Macintosh iPad UA. -->
- [x] A-009 R3: The receiver sees only v1 keys, valid values, a bounded payload, and bounded per-day attempts. <!-- Re-review cycle 3: The v1 contract and both daily caps passed. Removing a legacy config comment after attempt 12 preserved the same ID and count and produced no 13th request. -->
- [ ] A-010 R5: Status displays each prescribed reason and the same state in JSON. <!-- Re-review cycle 3: The normal status reasons and text/JSON tests pass. After an observed Settings off/on cycle cleared the on-disk 410, the status value used by both output formats reported enabled even though the daemon still suppressed that version. -->

### Scenario Coverage

- [x] A-011 R3: Local HTTP tests cover debounce, cumulative sets, rollover, lazy identity, opt-out, and all response classes. <!-- Re-review cycle 3: Loopback tests cover debounce, cumulative sets, lazy identity, observed opt-out and the response table. The midnight response preserved the new day’s disconnected clients, a failed reservation sent nothing, and the live sender retried a failed retirement write. -->
- [x] A-012 R6: Playwright exercises both controls on desktop and mobile through the isolated rig. <!-- Re-review: Both viewport cases passed on a throwaway rig with a private tmux socket directory, including a palette write while Settings stayed open. -->

### Edge Cases & Error Handling

- [x] A-013 R1: Malformed telemetry values are off and the default round-trips without adding a key. <!-- Re-review cycle 3: Registry tests verified fail-closed parsing and byte-identical round trips for a canonical config with the default preference. Generation metadata has been removed. -->
- [ ] A-014 R3: Every gate blocks independently, corrupt state recovers, and disabling during delivery cannot restore the forgotten ID. <!-- Re-review cycle 3: The independent gates and corrupt-state recovery tests pass. An observed opt-out during delivery removes the ID. A restart after a failed 410 write can reopen the retirement gate for the same version. -->

### Code Quality

- [x] A-015 Pattern consistency: Registry, Cobra, app home, and palette patterns remain consistent and reuse existing utilities. <!-- Review: The implementation uses the registry, Cobra command tree, state-home resolver, and global action list. -->
- [x] A-016: Closed sets have named types and parsers, with narrowly scoped functions. <!-- Review: Client and daemon payload buckets have named Go types and parsers. -->
- [x] A-017: Frontend code narrows setting values and uses the established settings API. <!-- Review: Both UI paths check for a boolean and use the settings API. -->
- [ ] A-018: Daemon-owned state changes persist synchronously and reconcile external deletion; telemetry state has a single owner (`telemetry.json`) and no telemetry data is written to the config home. <!-- Re-review cycle 3: The sender is the sole state writer and a failed reservation prevents delivery. The file omits attempted client kinds after a transient response, and a 410 whose write failed survives only in process memory until a retry. -->
- [x] A-019: The UI behavior has automated coverage and a demo spec for the ship stage. <!-- Re-review: Component and desktop/mobile browser tests cover the mounted switch. The demo now selects the before variant explicitly and asserts both controls and the final enabled state on the feature build. -->
- [x] A-020: The change adds no polling in the browser, route, database, or subprocess. <!-- Review: The sender runs on the daemon. The palette reads on open and writes through the existing route. -->

### Security

- [x] A-021 R3: Opt-out removes state, outgoing requests are time-bounded, and collector redirects do not forward the request. <!-- Re-review cycle 3: The loopback tests verified opt-out cleanup before and during delivery, suppression after failed deletion, and a fresh ID once the running daemon could remove the file. Timeout and redirect checks passed. -->
- [x] A-022 R2: The raw User-Agent and private workspace data stay out of telemetry state, logs, and requests. <!-- Review: The classifier outputs four allowlisted fields. The payload and state contain no raw UA or workspace identifiers. -->

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Count attempted requests toward the daily cap and retain acknowledged clients separately | The intake caps pings, including retries, and counts acknowledgements by kind | S:75 R:80 A:85 D:65 |
| 2 | Confident | Keep the first observed kinds when more than 12 qualify in a day, retaining same-day acknowledged kinds across restarts | Stable membership preserves cumulative reporting at the fixed contract limit | S:65 R:80 A:85 D:65 |
| 3 | Confident | Refuse redirects on the telemetry POST | The collector destination is fixed by the release contract | S:75 R:80 A:85 D:65 |

3 assumptions (0 certain, 3 confident, 0 tentative).

## Deletion Candidates

- `settings.Save` in `app/backend/internal/settings/write.go:39` — All production callers now use Update. The full-document replacement function remains in use by test fixtures and could move to test support if those callers migrate.

## Deferred Findings

- should-fix — `app/backend/internal/settings/settings.go:601` — The Settings description promises one ping per active day. A new client kind or a retry can cause up to 12 attempts. Use the same frequency description as the public page.
