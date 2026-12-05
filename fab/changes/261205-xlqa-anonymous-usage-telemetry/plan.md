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
The daemon MUST keep active counts and daily observed kinds, including live connections at UTC rollover. When the setting, collector URL, release version, gate and grace period, retirement, and daily set permit, it MUST debounce for 60 seconds and POST the intake's v1 payload with a 10-second deadline. It MUST enforce both 12-per-day limits, retain acknowledged cumulative kinds, honor the response table, and retry transient errors at the next natural trigger. It MUST mint a random v4 identity only when sending is due, write state atomically with mode 0600, recover from invalid state, and forget the identity on opt-out.

- **GIVEN** an open notice gate and an eligible release with an active browser
- **WHEN** the debounce elapses and the collector acknowledges the payload
- **THEN** only the contracted fields are sent and the acknowledgement reaches disk.
- **GIVEN** an existing identity and a settings opt-out
- **WHEN** the daemon observes the off setting
- **THEN** the state file is deleted and a later send uses a new identity.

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

## Tasks

### Phase 1: Setup

- [x] T001 Add and test the registry preference and state path in `app/backend/internal/settings/settings.go`, `app/backend/internal/settings/settings_test.go`, `app/backend/internal/settings/registry_test.go`, `app/backend/api/settings_test.go`, `app/backend/internal/apphome/apphome.go`, and `app/backend/internal/apphome/apphome_test.go`. <!-- R1 -->

### Phase 2: Core Implementation

- [x] T002 Share UA matching in `app/backend/internal/clientkind/clientkind.go` and `app/backend/api/terminals_ws.go`, and pin buckets in `app/backend/internal/clientkind/clientkind_test.go`. <!-- R2 -->
- [x] T003 Implement the recorder, v1 payload, persistence, sender, and status evaluation in `app/backend/internal/telemetry/recorder.go`, `app/backend/internal/telemetry/contract.go`, `app/backend/internal/telemetry/state.go`, `app/backend/internal/telemetry/sender.go`, `app/backend/internal/telemetry/status.go` and test them in `app/backend/internal/telemetry/contract_test.go` and `app/backend/internal/telemetry/sender_test.go`. <!-- R3 -->

### Phase 3: Integration & Edge Cases

- [x] T004 Connect eligibility and lifecycle to `app/backend/api/router.go`, `app/backend/api/state_ws.go`, and test them in `app/backend/api/state_ws_test.go`. <!-- R2 -->
- [x] T005 Wire the closed gate and opt-out in `app/backend/cmd/rk/serve.go`, `app/backend/cmd/rk/root.go` and `app/backend/api/settings.go`; stamp the URL in `.github/workflows/release.yml`. <!-- R4 -->
- [x] T006 Register and test the CLI in `app/backend/cmd/rk/root.go`, `app/backend/cmd/rk/telemetry.go`, `app/backend/cmd/rk/telemetry_test.go`, `app/backend/cmd/rk/help_dump_test.go`. <!-- R5 -->
- [x] T007 Implement Settings and palette controls in `app/frontend/src/components/settings-dialog.tsx`, `app/frontend/src/components/settings-dialog.test.tsx`, `app/frontend/src/components/command-palette.tsx`, `app/frontend/src/app.tsx`, `app/frontend/src/hooks/use-global-palette-actions.ts`, and `app/frontend/src/lib/palette/telemetry.ts`, `app/frontend/src/lib/palette/telemetry.test.ts`. Add verification and a ship-stage demo spec in `app/frontend/tests/e2e/telemetry.spec.ts` and `app/frontend/tests/demo/telemetry.demo.ts`. <!-- R6 -->

### Phase 4: Polish

- [x] T008 Document the public contract in `docs/site/telemetry.md` and link it from `README.md`. <!-- R7 -->

## Acceptance

### Functional Completeness

- [ ] A-001 R1: The registry exposes a live Behavior setting with a default of true and false-only serialization, and the identity path is under the state home.
- [ ] A-002 R2: Qualified completed state sockets record the four coarse buckets and remove their active count on disconnect.
- [ ] A-003 R3: The daemon sends cumulative v1 requests on qualifying days and durably maintains acknowledgement, retry, and retirement state.
- [ ] A-004 R4: The collector URL is release-only and the wired notice gate reports that the notice has never been shown.
- [ ] A-005 R5: Status, enable, and disable work from the CLI and appear in the help dump.
- [ ] A-006 R6: Settings and the global palette read and change the preference.
- [ ] A-007 R7: The public page exposes the v1 contract and local privacy controls.

### Behavioral Correctness

- [ ] A-008 R2: Existing terminal classification tests pass, including the default iPad UA behavior.
- [ ] A-009 R3: The receiver sees only v1 keys, valid values, a bounded payload, and bounded per-day attempts.
- [ ] A-010 R5: Status displays each prescribed reason and the same state in JSON.

### Scenario Coverage

- [ ] A-011 R3: Local HTTP tests cover debounce, cumulative sets, rollover, lazy identity, opt-out, and all response classes.
- [ ] A-012 R6: Playwright exercises both controls on desktop and mobile through the isolated rig.

### Edge Cases & Error Handling

- [ ] A-013 R1: Malformed telemetry values are off and the default round-trips without adding a key.
- [ ] A-014 R3: Every gate blocks independently, corrupt state recovers, and disabling during delivery cannot restore the forgotten ID.

### Code Quality

- [ ] A-015 Pattern consistency: Registry, Cobra, app home, and palette patterns remain consistent and reuse existing utilities.
- [ ] A-016: Closed sets have named types and parsers, with narrowly scoped functions.
- [ ] A-017: Frontend code narrows setting values and uses the established settings API.
- [ ] A-018: Daemon-owned state changes persist synchronously and reconcile external deletion.
- [ ] A-019: The UI behavior has automated coverage and a demo spec for the ship stage.
- [ ] A-020: The change adds no polling in the browser, route, database, or subprocess.

### Security

- [ ] A-021 R3: Opt-out removes state, outgoing requests are time-bounded, and collector redirects do not forward the request.
- [ ] A-022 R2: The raw User-Agent and private workspace data stay out of telemetry state, logs, and requests.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Count attempted requests toward the daily cap and retain acknowledged clients separately | The intake caps pings, including retries, and counts acknowledgements by kind | S:75 R:80 A:85 D:65 |
| 2 | Confident | Keep the first observed kinds when more than 12 qualify in a day, retaining same-day acknowledged kinds across restarts | Stable membership preserves cumulative reporting at the fixed contract limit | S:65 R:80 A:85 D:65 |
| 3 | Confident | Refuse redirects on the telemetry POST | The collector destination is fixed by the release contract | S:75 R:80 A:85 D:65 |

3 assumptions (0 certain, 3 confident, 0 tentative).
