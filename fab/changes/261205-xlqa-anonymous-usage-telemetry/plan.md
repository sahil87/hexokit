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
- The daemon sender and the CLI serialize every read-modify-write of `telemetry.json` (reservation, acknowledgement, retirement, opt-out cleanup, and the CLI's `disable`) under one cross-process lock on a sidecar file in the state home, with a bounded blocking wait. Writes stay atomic (temp file + rename, mode 0600), and status reads without the lock. If the lock cannot be taken in time, the daemon keeps its in-memory state, sends nothing, and retries at the next trigger; the CLI reports an error. No claim, rename-away, or link-publication protocol is used. A lock timeout leaves an already-elapsed debounce elapsed, so the next natural trigger attempts the reservation immediately instead of starting a new 60-second wait. (Revised in fab-fff rerun cycle 3: the lock-free CLI/daemon handoff kept producing interleaving races.)
- A request MAY be sent only after its reservation — the attempt count, the attempted client kinds, and any newly minted ID — is durably written to the state file, so a same-day retry after a failed attempt (5xx, 429, timeout) and a daemon restart still carries the cumulative set. If that write fails, nothing is sent (fail closed). This covers an opt-out whose delete failed: a state directory that cannot be written cannot carry a new reservation.
- A 410 is recorded in the state file as the retired version. Until that write succeeds the sender MUST NOT send for that version, and it retries the write at the next trigger.
- On an observed opt-out (Settings, CLI, or a hand edit to `config.yaml`) the daemon forgets the identity: it removes the install ID and all daily history. If a retired version is recorded, the state file is rewritten to hold only that `retired_version` (no ID, no history), so the 410 survives the opt-out; otherwise the file is deleted. Under the state lock, cleanup also removes leftover telemetry temp files (`telemetry.json.tmp-*` from an interrupted atomic write) before the opt-out is confirmed, when the state directory can be listed. If it cannot be listed, the sweep is skipped and does not fail the opt-out; the canonical `telemetry.json` cleanup alone decides success (leftovers in an unlistable directory fall under the crash-time Non-Goal). The CLI `disable` follows the same rule. If this cleanup fails, it MUST NOT send with that identity again while running, keeps retrying the cleanup at each trigger, and status reports the failure.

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
- Crash-time and lock-timeout timing edge cases beyond those R3 handles (leftover temp files removed on opt-out; an elapsed debounce kept across a lock timeout): process termination at other points of a write, lock contention that outlasts the bounded wait, and how either interacts with UTC rollover. Their worst case is one missed or one extra ping for a day, or a transiently stale `rk telemetry status`; they need no further mechanism.
- A 410 whose write to the state file fails (for example, the state directory turns read-only during the request) and a daemon restart before the next retry. The running sender suppresses that version; after such a restart the worst case is one extra request, which the collector answers with 410 again.

## Tasks

### Phase 1: Setup

- [x] T001 Add and test the registry preference and state path in `app/backend/internal/settings/settings.go`, `app/backend/internal/settings/settings_test.go`, `app/backend/internal/settings/registry_test.go`, `app/backend/api/settings_test.go`, `app/backend/internal/apphome/apphome.go`, and `app/backend/internal/apphome/apphome_test.go`. <!-- R1 --> <!-- rework: settings.Update serializes only within one process; a concurrent daemon save can revert a CLI opt-out — add a cross-process lock around the read-modify-write; an existing-but-unreadable config.yaml must not read telemetry as on --> <!-- rework: cycle 2: preference reads must not depend on the write lock (lock contention is not a read failure); a failed settings save must not advance the reset counter --> <!-- rework: cycle 3 (revise requirements): remove the telemetry generation counter — the config.yaml comment, `telemetry.reset`, and `InvalidateTelemetry`; config.yaml carries only `telemetry.enabled`; keep the cross-process registry write lock --> <!-- rework: fab-fff rerun 2 cycle 1: a registry write must not replace an existing read-only config.yaml (or a read-only symlink target) via atomic rename -->

### Phase 2: Core Implementation

- [x] T002 Share UA matching in `app/backend/internal/clientkind/clientkind.go` and `app/backend/api/terminals_ws.go`, and pin buckets in `app/backend/internal/clientkind/clientkind_test.go`. <!-- R2 -->
- [x] T003 Implement the recorder, v1 payload, persistence, sender, and status evaluation in `app/backend/internal/telemetry/recorder.go`, `app/backend/internal/telemetry/contract.go`, `app/backend/internal/telemetry/state.go`, `app/backend/internal/telemetry/sender.go`, `app/backend/internal/telemetry/status.go` and test them in `app/backend/internal/telemetry/contract_test.go` and `app/backend/internal/telemetry/sender_test.go`. <!-- R3 --> <!-- rework: disabled-interval client kinds leak after re-enable; status reports the reserved attempt day instead of the last confirmed send; sender must fail closed when config.yaml exists but cannot be read --> <!-- rework: cycle 2: opt-out observed during an in-flight POST must forget/invalidate; a 410 must be recorded even if the preference read fails; transient read failures must not erase eligible observations; status must report a settings-read error as its own reason --> <!-- rework: cycle 3 (revise requirements): implement R3 state ownership — all state in telemetry.json, durable reservation before any send, 410 persisted before suppression is lifted, no state-dir lock, forward-only observation day --> <!-- rework: manual (revise requirements): persist attempted client kinds in the reservation; on opt-out keep only retired_version in telemetry.json (delete the file when there is none) in the daemon and in `rk telemetry disable`; status reports the retirement after an opt-out --> <!-- rework: fab-fff rerun cycle 1: CLI disable cleanup must not unlink a retirement-only file the daemon wrote concurrently; a settings-read error must not discard a received 204/400/410 response --> <!-- rework: fab-fff rerun cycle 2: an interrupted or failed CLI cleanup must not strand the claimed record; daemon and CLI recover any stranded claim before treating state as clean --> <!-- rework: fab-fff rerun cycle 3 (revise requirements): replace the claim/rename/link cleanup protocol with one cross-process state-file lock shared by daemon and CLI; within that lock, cleanup strips the current record to retired-only (keeping the newest retirement) --> <!-- rework: manual 2: opt-out cleanup removes leftover telemetry.json.tmp-* files under the state lock; a lock timeout keeps an elapsed debounce elapsed so the next trigger reserves immediately --> <!-- rework: fab-fff rerun 2 cycle 1: opt-out cleanup keeps the highest retired_version (semver), never a cached older one; status reports a pending/failed cleanup and the leftover ID even when the setting is on --> <!-- rework: fab-fff rerun 2 cycle 2: retired_version is a threshold (running version <= recorded retirement is blocked, matching 'stop until upgraded'); status probes exactly the operations the daemon needs (lock open RW, dir write/search, state read) instead of directory listing --> <!-- rework: fab-fff rerun 2 cycle 3 (revise requirements): the temp-file sweep is skipped when the state dir cannot be listed and never fails the opt-out; status and daemon agree in the mode-0300 case -->

### Phase 3: Integration & Edge Cases

- [x] T004 Connect eligibility and lifecycle to `app/backend/api/router.go`, `app/backend/api/state_ws.go`, and test them in `app/backend/api/state_ws_test.go`. <!-- R2 -->
- [x] T005 Wire the closed gate and opt-out in `app/backend/cmd/rk/serve.go`, `app/backend/cmd/rk/root.go` and `app/backend/api/settings.go`; stamp the URL in `.github/workflows/release.yml`. <!-- R4 --> <!-- rework: POST /api/settings confirms disable while the old install ID survives a failed delete, so re-enable can reuse it -->
- [x] T006 Register and test the CLI in `app/backend/cmd/rk/root.go`, `app/backend/cmd/rk/telemetry.go`, `app/backend/cmd/rk/telemetry_test.go`, `app/backend/cmd/rk/help_dump_test.go`. <!-- R5 -->
- [x] T007 Implement Settings and palette controls in `app/frontend/src/components/settings-dialog.tsx`, `app/frontend/src/components/settings-dialog.test.tsx`, `app/frontend/src/components/command-palette.tsx`, `app/frontend/src/app.tsx`, `app/frontend/src/hooks/use-global-palette-actions.ts`, and `app/frontend/src/lib/palette/telemetry.ts`, `app/frontend/src/lib/palette/telemetry.test.ts`. Add verification and a ship-stage demo spec in `app/frontend/tests/e2e/telemetry.spec.ts` and `app/frontend/tests/demo/telemetry.demo.ts`. <!-- R6 --> <!-- rework: palette Telemetry toggle does not update the open Settings dialog's switch; demo spec must branch on DEMO_VARIANT and assert both controls on the after build -->

### Phase 4: Polish

- [x] T008 Document the public contract in `docs/site/telemetry.md` and link it from `README.md`. <!-- R7 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: The registry exposes a live Behavior setting with a default of true and false-only serialization, and the identity path is under the state home. <!-- The registry and state-home checks passed. Registry updates also preserved the saved opt-out when config.yaml or its symlink target was read-only. -->
- [x] A-002 R2: Qualified completed state sockets record the four coarse buckets and remove their active count on disconnect. <!-- The state-socket test counted one connect and one disconnect after a browser hello. A missing or invalid hello and script UAs produced zero callbacks. -->
- [x] A-003 R3: The daemon sends cumulative v1 requests on qualifying days and durably maintains acknowledgement, retry, and retirement state. <!-- A 2.15.0 retirement survived opt-out and blocked fresh 2.15.0 and 2.14.0 senders. The cumulative delivery, restart, response and retry tests passed with a loopback collector. -->
- [x] A-004 R4: The collector URL is release-only and the wired notice gate reports that the notice has never been shown. <!-- The release workflow stamps the collector URL. The production build script omits that flag, and serve wires a notice gate whose ShownAt returns false. -->
- [x] A-005 R5: Status, enable, and disable work from the CLI and appear in the help dump. <!-- The CLI verb and help-dump tests passed. In a mode-0300 state directory, CLI disable removed the install ID and daily history, kept the recorded retirement, and status reported that retirement. -->
- [x] A-006 R6: Settings and the global palette read and change the preference. <!-- Both desktop and mobile Settings and palette round trips persisted the new value and updated the open Settings switch. -->
- [x] A-007 R7: The public page exposes the v1 contract and local privacy controls. <!-- The README links to the public page. It gives the v1 example and field rules, collection timing, exclusions, transit, retention, and local controls. -->

### Behavioral Correctness

- [x] A-008 R2: Existing terminal classification tests pass, including the default iPad UA behavior. <!-- The terminal classifier and client-kind tables passed, including the Macintosh UA used by default on iPad. -->
- [x] A-009 R3: The receiver sees only v1 keys, valid values, a bounded payload, and bounded per-day attempts. <!-- The v1 contract and daily-cap tests passed under the race detector. The receiver saw the bounded key set and client list, and restarting preserved the attempt cap. -->
- [x] A-010 R5: Status displays each prescribed reason and the same state in JSON. <!-- The text and JSON status tests passed for each prescribed reason. In a mode-0300 directory, status showed the old ID after the first delivery, an empty ID after opt-out, and the fresh ID after delivery resumed. A mode-0400 lock still produced a permission error with the old ID visible. -->

### Scenario Coverage

- [x] A-011 R3: Local HTTP tests cover debounce, cumulative sets, rollover, lazy identity, opt-out, and all response classes. <!-- Loopback tests cover debounce, cumulative kinds across restart, UTC rollover, lazy identity, opt-out, response classes, and reservation on the first connection after a lock timeout. -->
- [x] A-012 R6: Playwright exercises both controls on desktop and mobile through the isolated rig. <!-- Both telemetry.spec.ts cases passed through just test-e2e on the isolated rig at 1280×800 and 375×812. -->

### Edge Cases & Error Handling

- [x] A-013 R1: Malformed telemetry values are off and the default round-trips without adding a key. <!-- The registry tests verified that malformed values read as off and the default round-trips without adding telemetry.enabled. -->
- [x] A-014 R3: Every gate blocks independently, corrupt state recovers, and disabling during delivery cannot restore the forgotten ID. <!-- Gate, corrupt-state and in-flight opt-out tests passed. After a 2.15.0 retirement, status reported retirement and both equal-version and rolled-back senders stayed silent across restart. The upgrade test sent after the running version increased. -->

### Code Quality

- [x] A-015 Pattern consistency: Registry, Cobra, app home, and palette patterns remain consistent and reuse existing utilities. <!-- The change uses the existing settings registry, Cobra command tree, apphome state resolver, atomic file writer and global palette registration. -->
- [x] A-016: Closed sets have named types and parsers, with narrowly scoped functions. <!-- The classifier and payload use named Go types and parsers for client and daemon buckets. Go lint passed. -->
- [x] A-017: Frontend code narrows setting values and uses the established settings API. <!-- The switch and palette both check the registry value is boolean and send their changes through the existing settings endpoint. -->
- [x] A-018: Daemon-owned state changes persist synchronously and reconcile external deletion; telemetry state has a single owner (`telemetry.json`) and no telemetry data is written to the config home. <!-- Under the shared sidecar lock, CLI disable stripped the ID and daily history, and older-daemon cleanup preserved the highest retirement in telemetry.json. Configuration held only the preference. A-003 covers how the sender interprets that retirement after rollback. -->
- [x] A-019: The UI behavior has automated coverage and a demo spec for the ship stage. <!-- Component and Playwright tests cover the controls. The demo spec selects the base or feature variant and verifies the switch after the palette action. -->
- [x] A-020: The change adds no polling in the browser, route, database, or subprocess. <!-- The sender uses a daemon goroutine. The palette fetches the existing settings endpoint on open and commits on selection. -->

### Security

- [x] A-021 R3: Opt-out removes state, outgoing requests are time-bounded, and collector redirects do not forward the request. <!-- With directory listing denied, an observed opt-out deleted telemetry.json, skipped a leftover temp file, and allowed delivery with a fresh ID after re-enable. A second opt-out after directory listing was restored removed the leftover. CLI disable preserved only retired_version when present. Deadline and redirect tests passed. -->
- [x] A-022 R2: The raw User-Agent and private workspace data stay out of telemetry state, logs, and requests. <!-- The classifier returns four allowlisted fields. The JSON state and request types contain no raw UA, host names, repository paths or terminal data. -->

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Count attempted requests toward the daily cap and retain acknowledged clients separately | The intake caps pings, including retries, and counts acknowledgements by kind | S:75 R:80 A:85 D:65 |
| 2 | Confident | Keep the first observed kinds when more than 12 qualify in a day, retaining same-day acknowledged kinds across restarts | Stable membership preserves cumulative reporting at the fixed contract limit | S:65 R:80 A:85 D:65 |
| 3 | Confident | Refuse redirects on the telemetry POST | The collector destination is fixed by the release contract | S:75 R:80 A:85 D:65 |

3 assumptions (0 certain, 3 confident, 0 tentative).

## Deletion Candidates

- `settings.Save` in `app/backend/internal/settings/write.go:40` — All production callers now use Update. The full-document replacement function remains in use by test fixtures and could move to test support if those callers migrate.
- `app/backend/internal/operator/store.go:246` — The existing operator lock loop can delegate bounded flock acquisition to `fsatomic.AcquireLock` while retaining the operator timeout and `ErrBusy` contract.

## Deferred Findings

- should-fix — `app/backend/internal/settings/settings.go:601` — The Settings description promises one ping per active day. A new client kind or a retry can cause up to 12 attempts. Use the same frequency description as the public page.
- should-fix — `app/backend/api/settings.go:39` — With a saved opt-out and a temporarily unreadable config.yaml, GET /api/settings reports telemetry.enabled as true. Settings and the palette display the wrong preference until read access returns.
