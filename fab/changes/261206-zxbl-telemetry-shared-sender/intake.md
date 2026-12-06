# Intake: Daemon telemetry on the shared toolkit sender

**Change**: 261206-zxbl-telemetry-shared-sender
**Created**: 2026-12-06

## Origin

> Adopted from the branch `telemetry-shared-sender` (no PR yet). The code was authored off-pipeline and is being brought in via `/fab-adopt`.

The brief that produced the branch, in substance: move HexoKit's daemon telemetry onto the shared sender every shll tool imports (`github.com/sahil87/shll/src/telemetry` v0.1.0), delete the payload, POST, install-ID, state-file, retirement and attempt-budget code the library now owns, keep the recorder, report `pwa` when the client can say it runs as an installed app, keep `telemetry.enabled` as HexoKit's own switch beside the machine-wide shll opt-out, replace the in-app notice so viewers of the first one see the new facts, drop the `main.telemetryURL` ldflag, rewrite the public page, and cover the behaviour with tests through `telemetrytest.Isolate`.

Decisions fixed by the brief and treated as confirmed: `telemetry.enabled` stays and no longer deletes any install ID; `rk telemetry status` names the closed gate and prints the body from `telemetry.Inspect`; the daemon removes the retired `<state>/telemetry.json` on start; HexoKit's own in-app notice must have been shown for 24 hours before the daemon sends, whatever another tool printed in a terminal.

## Why

Every shll tool now reports, at most once per UTC day it is used, to one collector under one random install ID per machine. The rules sit in one Go library so the tools cannot drift apart. HexoKit shipped its own sender first, and that sender disagrees with the toolkit on every shared point: it mints an ID of its own in HexoKit's state home, keeps its own opt-out, and posts to a URL stamped by the release workflow. The dashboard at telemetry.hexokit.com counts machines by the shared ID, so a HexoKit that keeps a private ID is counted as a different machine from the tools beside it.

Left alone, HexoKit would also keep two copies of the contract (its own code and its own public table) that have to be edited whenever the collector changes, and a stamped URL that fails silently when the collector moves. That already happened once: released builds posted into a 404 until the stamp was corrected.

Sending through the library removes the duplicate code and the stamp, and makes the machine-wide opt-out (`shll telemetry disable`, `DO_NOT_TRACK`) work for HexoKit without further work here.

## What Changes

### 1. The sender calls `telemetry.Send`

`internal/telemetry/sender.go` keeps the single sender goroutine, the 60-second debounce that groups clients connecting together, and the wake-ups (recorder signal, a one-minute tick, the debounce timer). On each step it takes the recorder's snapshot and calls `shared.Send(ctx, "hexokit", version, clients)` with every kind seen that UTC day when a kind has not been answered for yet. That covers the first client connect of a day, a new kind, and a client that stays connected across UTC midnight.

Outcomes: `Sent`, `Rejected` and a skip for `ReasonSentToday` settle the day's kinds in memory. `Retired`, a development build, `DO_NOT_TRACK` and `CI` stop the sender for the life of the process. `Failed` and every other skip set a 15-minute recheck (`recheckPeriod`, the library's own hold on an unanswered request); the recheck fires while a client stays connected or when a new one connects.

Deleted: `contract.go` (payload, enums for daemon OS/arch/channel, install-ID minting), `state.go` (the state file, its lock, `Forget`), the POST, the 12-attempts-a-day budget, retirement bookkeeping, `Sender.OptOut`, and `Config.URL`/`Config.Brew`. The library owns all of it, including the daily state in `$XDG_STATE_HOME/shll/telemetry/hexokit.json`, so a restarted daemon does not resend.

A sender built for a development version (the library's `Inspect` reports no release version) never steps.

### 2. The recorder

`recorder.go` keeps live connection counts and the kinds observed on the current UTC day while HexoKit's switch is on. The opt-out latch that drove state cleanup is gone, since nothing is cleaned up. Kinds seen while the switch is off are still discarded. The 12-kind cap moves to the library.

### 3. Client kinds, including `pwa`

`clientkind.Kind` values are passed to the library as `telemetry.Client` strings (`contractClients`). No User-Agent is sent, stored or logged.

The SPA adds `standalone: true` to the state socket's `hello` when `display-mode: standalone` matches or iOS reports `navigator.standalone`. The daemon then reports the browser kind as `pwa` (`Kind.Installed`). The desktop shell keeps `shell` whatever the frame says.

### 4. Two switches and the status command

The daemon sends only when `telemetry.enabled` is on and the shared state allows it. Turning the HexoKit switch off changes nothing on disk beyond the setting: the `/api/settings` `warning` for failed cleanup and the frontend plumbing that read it are removed.

`rk telemetry status` reads `telemetry.Inspect` and `telemetry.ReadMachine` and reports `on`, or `off` with the reason and a typed gate: `development_build`, `hexokit_switch`, `do_not_track`, `ci`, `shared_state`, `shared_opt_out`, `retired`, `notice`. It prints HexoKit's switch, the machine's shared install ID, the last day sent and the request body. `--json` carries `enabled`, `gate`, `reason`, `hexokit_switch`, `install_id`, `sent_day`, `body` (`sent_clients` is gone: the library does not expose the kinds it has acknowledged).

Review rework added two guarantees, stated in `plan.md` § "What the two switches guarantee". A switch-off written by the app or the CLI takes a lock on the directory of the settings file (`settings.LockTelemetrySwitch`, used through `telemetry.WhileNotSending`); the sender rereads the switch under the same lock and holds it until the collector has answered. And each step captures the day's kinds before it reads the machine-wide switch and identifies the shared file and its opt-out marker, so a kind is sent only if that switch allowed telemetry when the kind was seen.

`rk telemetry enable|disable`, the Settings row description and the palette actions (`Telemetry: Disable for HexoKit` / `Enable for HexoKit`) say the switch covers HexoKit only and name `shll telemetry disable` and `DO_NOT_TRACK=1` for every tool.

### 5. Retired state

`telemetry.RemoveLegacyState`, called from `rk serve` before the sender starts, deletes `<state>/telemetry.json`, its `.lock` and any `telemetry.json.tmp-*`. `apphome.TelemetryPath` becomes `LegacyTelemetryPath`.

### 6. The in-app notice

The registry's one notice gets a new ID, `shared-telemetry-notice`, so a mark on `telemetry-notice` does not count. Its copy states the facts of `telemetry.Notice` (who sends, what, once a day, the shared ID, the 24 hours, both ways to turn it off for every tool) plus the kinds of client HexoKit adds. Its links are the public dashboard and the Settings row. The registry invariant's body cap rises from 240 to 600 code points to hold that.

The sender reads the mark through the existing `NoticeGate`. With a mark it calls `shared.MarkNoticeShown(mark)` so the library's gate opens no later than HexoKit's, then waits `GracePeriod` (`shared.NoticeGrace`) from the mark. A lost shared record is written again after the library reports it missing.

### 7. Release workflow

`-X main.telemetryURL=…` leaves `.github/workflows/release.yml`, and `main.telemetryURL` leaves `cmd/rk/root.go`. In its place the workflow stamps `-X main.telemetryRelease=true`, which carries no URL and marks an official release build. `cmd/rk` passes it as `telemetry.Config.Release`; without it the daemon never calls `Send` and `rk telemetry status` reports `development_build`, whatever the version. `scripts/build.sh` is unchanged, so `just build`, `just up` and `just prod` binaries stay silent.

### 8. Documentation and evidence inputs

`docs/site/telemetry.md` is rewritten: what HexoKit sends and when, the shared ID, both switches, the 24-hour rule, the dashboard, the status command, and a link to the public contract in place of a second copy of the table. Collector-side statements are limited to what the dashboard says. The README row for `rk telemetry` is updated.

`app/backend/tests/demo/telemetry.demo` is the CLI transcript input. The two web demos (`telemetry`, `telemetry-notice`) run the same steps on both builds, and `telemetry-notice` shows the daemon's own compiled notice through a new `showDaemonNotices` helper. The rig seeds both notice IDs as dismissed.

## Affected Memory

- `run-kit/telemetry`: (modify) the shared sender, what stays in HexoKit (recorder, triggers, the two gates of its own), the `pwa` surface, status gates, retired state removal; the private-repository link is removed
- `run-kit/announcements`: (modify) the notice ID, copy, links and the body cap
- `run-kit/configuration`: (modify) `telemetry.enabled` as HexoKit's own switch, no cleanup on off, the retired state path
- `run-kit/architecture/cli`: (modify) `rk telemetry` output, gates and JSON fields
- `run-kit/architecture/backend-packages`: (modify) `internal/telemetry`, `internal/clientkind`, `apphome.LegacyTelemetryPath`, the new module dependency
- `run-kit/architecture/testing`: (modify) rig seeding of both notice IDs and the `showDaemonNotices` helper
- `run-kit/build-and-release`: (modify) the telemetry URL ldflag is gone; which builds send
- `run-kit/api-and-sockets`: (modify) `standalone` on `hello`; `/api/settings` no longer returns a telemetry `warning`

## Impact

- Backend: `app/backend/internal/telemetry/` (rewritten sender and status, trimmed recorder, new `legacy.go`), `internal/clientkind`, `internal/announce/registry.go`, `internal/settings/settings.go` (description only), `internal/apphome`, `api/state_ws.go`, `api/settings.go`, `api/router.go`, `cmd/rk/telemetry.go`, `cmd/rk/serve.go`, `cmd/rk/root.go`, `go.mod`/`go.sum` (one new module, standard library only).
- Frontend: `src/lib/state-socket.ts`, `src/lib/palette/telemetry.ts`, `src/api/client.ts`, `src/components/settings-registry-seam.ts`, `src/hooks/use-global-palette-actions.ts`.
- Tests in the diff: `internal/telemetry/sender_test.go` (new, on `telemetrytest.Isolate`), `cmd/rk/telemetry_test.go`, `api/settings_test.go`, `api/state_ws_test.go`, `internal/announce/store_test.go`, `internal/clientkind/clientkind_test.go`, `src/lib/state-socket.test.ts`, `src/lib/palette/telemetry.test.ts`, `src/components/settings-dialog.test.tsx`, `tests/e2e/telemetry-notice.spec.ts`, `tests/e2e/telemetry.spec.ts`.
- Build: `.github/workflows/release.yml`. `scripts/test-e2e.sh` (rig seed).
- Net size: the v1 sender, state and their 1,300-line test file are removed; the new sender, status and tests are smaller.

## Open Questions

- None. `scripts/build.sh` stamps the latest tag as a plain `x.y.z` version, which the library alone would take for a release. The coordinator decided that a locally built daemon must not send, so the release stamp in § 7 gates it.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | `telemetry.enabled` stays as HexoKit's own switch and never touches the shared ID | Stated in the brief as a decision already made | S:95 R:80 A:90 D:95 |
| 2 | Certain | The daemon needs its own in-app notice shown 24 hours before it sends | Stated in the brief; the terminal notice of another tool must not count | S:95 R:75 A:90 D:90 |
| 3 | Certain | The retired `<state>/telemetry.json`, lock and temp files are deleted on daemon start | Stated in the brief | S:95 R:70 A:90 D:95 |
| 4 | Certain | Installed apps are reported through a `standalone` boolean on `hello` | The brief asked for `pwa` if the addition is small; one optional field and one mapping method | S:80 R:85 A:80 D:75 |
| 5 | Confident | The notice body cap rises from 240 to 600 code points | The toolkit notice's facts do not fit in 240; the cap is a registry test invariant, not a layout limit | S:55 R:85 A:70 D:65 |
| 6 | Confident | The notice links are the dashboard and Settings; the docs-page link is dropped | Clients render at most two links and the toolkit notice names the dashboard | S:60 R:90 A:70 D:60 |
| 7 | Confident | A gate that cannot change inside the process stops the sender; every other skip rechecks after 15 minutes | Keeps Send calls bounded and matches the library's own hold | S:65 R:85 A:80 D:70 |
| 8 | Confident | `rk telemetry status` passes no clients to `Inspect`, and says so | The command runs without a daemon and cannot know the day's kinds | S:60 R:90 A:75 D:65 |
| 9 | Confident | `sent_clients` leaves the status JSON | The library exposes the last day sent, not the kinds acknowledged | S:60 R:80 A:80 D:70 |
| 10 | Certain | Only a binary carrying the release workflow's `main.telemetryRelease` stamp sends; `scripts/build.sh` is unchanged | Decided by the coordinator after the first ship: local builds never sent before and must not start | S:95 R:80 A:90 D:90 |
| 11 | Confident | The new notice's `since` is `3.28.5` | The next patch after the latest tag; the value only orders notices in history | S:50 R:90 A:65 D:60 |

11 assumptions (5 certain, 6 confident, 0 tentative, 0 unresolved).
