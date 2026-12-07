# Intake: Daemon Uploads the Uses Other Tools Record

**Change**: 261207-imfs-daemon-uploads-recorded-uses
**Created**: 2026-12-07

## Origin

> Adopted from branch `261207-imfs-daemon-uploads-recorded-uses` (created as the `wt` worktree branch `telemetry-v2`; no PR existed at adoption). The code was authored off-pipeline and is brought in via `/fab-adopt`.

The work was done one-shot from a written brief by an orchestrating agent acting for the repo owner, who was not available. The brief fixed these decisions, which the human-confirmation checkpoint treats as confirmed:

- Move the daemon to the toolkit's shared telemetry library v0.2.x. The brief named v0.2.0; a mid-task correction moved it to v0.2.1, which changes only how a command-line tool starts the uploader.
- On the sender's existing one-minute tick, call `upload.Flush` from the sender's own goroutine with a bounded context.
- Only official release builds flush (the `main.telemetryRelease` stamp).
- HexoKit's switch stops the flush too, under the lock the switch write already shares with the sender.
- The flush does not wait for HexoKit's own in-app notice and needs no connected client.
- No tool name, payload or outcome is logged above debug level, and a payload is never logged.
- HexoKit's own ping stays exactly as it is.
- `rk telemetry status` output changes only where it is now untrue. A notice wording fix must keep the notice ID and must not restart anyone's 24 hours.

## Why

Library v0.2.0 changed who sends for the toolkit's command-line tools (shll, fab-kit, gig, wt, idea, tu, hop). A tool no longer makes a request. It records its use in `$XDG_STATE_HOME/shll/telemetry/<tool>.json` and starts `shll telemetry flush`, which sends the ping. A machine that has HexoKit but no shll, or an shll too old to know `flush`, would record uses that nothing ever sends, so those installs would drop out of the counts.

The library also moved its network code to a new package, `github.com/sahil87/shll/src/telemetry/upload`. `telemetry.Send` no longer exists, so the daemon cannot stay on v0.1.0's call and take the new version.

The daemon already carries a network stack, already runs a sender goroutine with a one-minute tick, and already honours the machine's rules through the shared library. Having it call `upload.Flush` covers the machines shll does not, without a new process, a new schedule or a new setting.

Several user-facing statements were written when HexoKit sent only its own ping. With the daemon also sending for other tools they are no longer accurate: who sends for the command-line tools, what the Settings switch stops, and what `rk telemetry status` means by `off` while only the notice gate is closed.

## What Changes

### Shared library v0.2.1 and the `upload` package

`app/backend/go.mod` requires `github.com/sahil87/shll/src/telemetry v0.2.1`. `internal/telemetry/sender.go` calls `upload.Send` where it called `shared.Send`; the behaviour is the same. Tests that seeded state through `shared.Send` call `upload.Send`.

### The daemon uploads recorded uses

`Sender.Run` notes when the one-minute ticker fired and, on that iteration, calls `Sender.flush` after the step. `flush`:

- returns at once unless the build ever sends (`Config.releaseBuild()`, the release stamp plus a release version, checked once on the first step and kept in `Sender.official`);
- returns when the daemon's own request is armed or went out within the last tick (`ownRequestNear`), so the sender never holds the switch lock twice in a row and a switch write, which waits six seconds, outlasts any one hold;
- takes `settings.LockTelemetrySwitch(0)`, rereads `telemetry.enabled` under it, and returns when the switch is off or unreadable;
- runs the upload in a goroutine beside the sender with a context bounded by `flushTimeout` (5 seconds), and holds the lock until it returns or the bound ends. The goroutine first lists the shared state directory (`sharedStatePlain`, which opens no file) and sends nothing while it holds a pipe, a device or a link, because the uploader rereads a tool's file under the machine's telemetry lock with no deadline; then it calls `upload.Flush`. The uploader reads state files with no deadline; once its context has ended it can start no request and write no file, and no other upload starts until it has returned (`Sender.stalled`);
- logs each tool's outcome and reason at debug level only.

`upload.Flush` applies the machine's rules itself: `DO_NOT_TRACK`, `CI`, the machine-wide opt-out, the shared notice gate, a per-tool retirement, and dropping a use recorded on an earlier UTC day. The flush is therefore not gated on HexoKit's in-app notice, on a connected client, or on a stop the collector asked of HexoKit's own version.

### HexoKit's own ping

Unchanged: the recorder, the debounce, the gates, the notice and the status gates. `send` records the step time of the request (`Sender.requested`) for `ownRequestNear`.

### `rk telemetry status`

When the closed gate is `notice` or `retired`, the output gains one line under `Closed gate`: `This gate holds HexoKit's own ping only: the daemon can still send the uses the other shll tools record.` The command's long help says the same. `telemetry.Gate.OwnPingOnly()` names the two gates. No JSON field changes.

### Words

- `docs/site/telemetry.md`: who sends for the command-line tools, a new section on what the daemon sends for them, the list of what stops the daemon sending anything, the notice section, the switch-off paragraph, and the status example and gate notes.
- `telemetry.enabled` description (Settings): adds `HexoKit also sends the daily pings the other shll tools record on this machine.` and replaces `Off stops HexoKit's pings only.` with `Off turns telemetry off for HexoKit only: it sends nothing, and the other tools stay on.`
- In-app notice (`shared-telemetry-notice`, same ID): `HexoKit starts sending 24 hours after this notice first appears.` becomes `HexoKit's own pings wait 24 hours after this notice first appears.`, and the last sentence changes from `The Settings switch stops HexoKit's pings only.` to `The Settings switch turns it off for HexoKit.` The body is exactly at its 640-character cap.
- Palette labels and the notice's **Turn off for HexoKit** button are unchanged.

### Tests and demo inputs

- `internal/telemetry/flush_test.go`: a stamped build with the switch on uploads a recorded use under the machine's ID with no client and no in-app notice; an unstamped build, a stamped development version, the switch off, unreadable settings, `DO_NOT_TRACK` and `CI` upload nothing and leave the use; a use recorded yesterday is dropped; an unanswered upload holds neither a client connection nor the daemon's own ping; a pipe in the shared state directory is never handed to the uploader; an upload whose read never returns holds neither the sender nor the switch, and sends nothing when the read does return; a tick of `Run` uploads and a start or a connection does not; the upload stays clear of the daemon's own request; a switch-off waits for an upload in flight; no upload starts while the switch is being written. A recorded use is put in place by writing the tool's state file.
- `cmd/rk/telemetry_test.go`: the new status line appears for the `notice` and `retired` gates only.
- Playwright: `telemetry.spec.ts` checks the Settings row's wording; `telemetry-notice.spec.ts` gains a case that reads the daemon's own compiled notice and the Settings row it links to, on desktop and mobile.
- Demo inputs: `telemetry-notice.demo.ts` runs the same strip steps on both passes; `telemetry.demo.ts` checks each build's wording.

## Affected Memory

- `run-kit/telemetry`: (modify) the upload of recorded uses, the `upload` package, what the HexoKit switch guarantees, and the status line for own-ping-only gates
- `run-kit/announcements`: (modify) the notice's sentence about the Settings switch
- `run-kit/configuration`: (modify) what `telemetry.enabled` off stops, and that the switch lock also covers the upload
- `run-kit/architecture/cli`: (modify) `rk telemetry status` line and help for the `notice` and `retired` gates
- `run-kit/architecture/backend-packages`: (modify) `internal/telemetry` responsibilities and the library dependency at v0.2.1 with `upload`
- `run-kit/architecture/testing`: (modify) the notice spec's daemon-notice case and the demo inputs' shape

## Impact

- `app/backend/internal/telemetry/` (`sender.go`, `sendlock.go`, `status.go`, new `flush_test.go`, `sender_test.go`)
- `app/backend/cmd/rk/telemetry.go` and its test
- `app/backend/internal/settings/settings.go` (one description string), `app/backend/internal/announce/registry.go` (one sentence)
- `app/backend/go.mod`, `go.sum`
- `app/frontend/tests/e2e/` (three files), `app/frontend/tests/demo/` (two files), `app/frontend/src/components/settings-dialog.test.tsx`
- `docs/site/telemetry.md`
- No API route, wire format, setting key or JSON field changes. The daemon makes outbound requests it did not make before, only from official release builds.

## Open Questions

- None.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Flush from the sender goroutine on the one-minute tick, bounded, gated on the release stamp and HexoKit's switch under the shared lock, not on the in-app notice or a connected client | Stated in the brief as decisions already made | S:95 R:80 A:95 D:95 |
| 2 | Certain | Use library v0.2.1 | Mid-task correction from the orchestrator; the tag exists and differs from v0.2.0 only in how tools start the uploader | S:95 R:95 A:95 D:95 |
| 3 | Confident | A stop the collector asked of HexoKit's own version does not stop the upload of other tools' uses | The contract makes 410 a per-tool, per-version answer and `upload.Flush` applies it per recorded use; the brief did not rule on it | S:55 R:80 A:70 D:65 |
| 4 | Confident | The upload skips a tick on which the daemon's own request is armed or was just made | Keeps the six-second switch-write wait longer than any one hold of the lock; the brief asked that a switch-off not race a flush | S:60 R:85 A:80 D:70 |
| 5 | Confident | `rk telemetry status` gains one line for the `notice` and `retired` gates, and its long help says the same | With only those gates closed the daemon still sends for other tools, so a bare `off` would mislead; the brief allows an output change where the output is untrue | S:65 R:85 A:70 D:60 |
| 6 | Confident | The notice's last sentence is reworded under the same ID | The switch now stops more than HexoKit's pings; nobody is sent more than the notice already described, so marks on the notice still stand | S:60 R:70 A:65 D:60 |
| 7 | Confident | The notice's 24-hour sentence is narrowed to HexoKit's own pings under the same ID | The daemon can send another tool's recorded use sooner, where a terminal notice is more than 24 hours old; review asked for the qualification and the wording fits the 640-character cap | S:55 R:75 A:65 D:60 |
| 8 | Confident | Tests put a recorded use in place by writing the tool's state file | `telemetrytest.Isolate` has no variant that defers the upload: `telemetry.Start` under it uploads at once | S:70 R:90 A:80 D:70 |

8 assumptions (2 certain, 6 confident, 0 tentative, 0 unresolved).
