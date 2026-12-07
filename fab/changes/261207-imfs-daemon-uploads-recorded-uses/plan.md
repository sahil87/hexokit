# Plan: Daemon Uploads the Uses Other Tools Record

**Change**: 261207-imfs-daemon-uploads-recorded-uses
**Intake**: `intake.md`

> Adopted change — code authored off-pipeline. Apply was skipped; this plan is reverse-engineered from the branch diff to feed hydrate.

## Requirements

### Shared library

The backend requires `github.com/sahil87/shll/src/telemetry` v0.2.1. The daemon's own ping goes out through `upload.Send`, which is what `telemetry.Send` was in v0.1.0. Everything else the daemon reads (`MarkNoticeShown`, `Inspect`, `ReadMachine`, the outcome and reason types, `NoticeGrace`) stays in package `telemetry`.

### Upload of recorded uses

The toolkit's command-line tools record a use in `$XDG_STATE_HOME/shll/telemetry/<tool>.json` and leave the sending to `shll telemetry flush`. The daemon sends those uses as well, for a machine with no shll or one too old to upload.

- On its one-minute tick, after that iteration's step, the sender runs `upload.Flush` under a context bounded at five seconds and waits for it no longer than that. Daemon start, a client connection and the HTTP handlers never wait on it.
- The shared uploader reads each tool's state file with no deadline, so `upload.Flush` runs in a goroutine beside the sender. When the bound ends first, the sender gives the switch lock back and goes on; the uploader can then start no request and write no file. No other upload starts until that one has returned, so at most one is ever left reading.
- The uploader rereads a tool's file while it holds the machine's telemetry lock. Each upload first lists the shared state directory, inside the same bounded goroutine, and sends nothing while it holds a pipe, a device or a link, so one found there is not read under that lock.
- Only a build that ever sends uploads: the `main.telemetryRelease` stamp and a release version, checked once on the first step.
- HexoKit's switch stops the upload. The sender takes the switch lock without waiting, rereads `telemetry.enabled` under it, and holds the lock until `upload.Flush` returns. A switch-off written through `WhileNotSending` lands before that read or after the upload. With the lock busy or the settings unreadable, that tick uploads nothing.
- The upload waits for neither HexoKit's in-app notice nor a connected client. The shared uploader checks the machine's notice gate, `DO_NOT_TRACK`, `CI`, the machine-wide opt-out, each tool's retirement and the UTC day itself, and drops a use recorded on an earlier day. A stop the collector asked of HexoKit's own version does not stop the upload.
- The upload skips a tick on which the daemon's own request is armed, or within one tick after that request, so the sender never holds the switch lock twice in a row and a switch write's six-second wait outlasts one hold.
- Tool names, outcomes and reasons are logged at debug level only. No payload is logged.

### Non-Goals

- Bounding a read the shared library makes while it holds the machine's telemetry lock. A state file swapped for a pipe after the directory was listed, or a filesystem that stops answering mid-upload, can leave the upload goroutine parked in the library with that lock held until the daemon exits; the tools then record nothing and HexoKit's own ping cannot reserve an attempt. The sender itself and HexoKit's switch stay free.

### Design Decisions

#### A read parked under the shared library's lock is the library's to bound

**Decision**: Run the upload in one goroutine beside the sender, bound the sender's wait and its hold on the switch lock, refuse to upload while the shared state directory holds a pipe, a device or a link, and go no further.
**Why**: The lock and the reads under it are inside the library (`reserve` and `complete` in v0.2.1), and a goroutine blocked in a read cannot be stopped from outside. The same hold already exists on `main` for the daemon's own ping, where `upload.Send` rereads `hexokit.json` and `telemetry.json` under that lock on the sender goroutine, and in `shll telemetry flush`. Reaching it takes the machine's own user replacing a state file with a pipe in the seconds an upload runs, and that user can hold the same lock with one `flock` command.
**Rejected**: Running the upload in a child process the daemon kills at the bound. It would release every lock, but it adds a hidden command and a process start each minute, and the brief fixed the upload as a call from the sender's goroutine. Closing the library's lock descriptor from outside, which can close an unrelated file.
*Introduced by*: 261207-imfs-daemon-uploads-recorded-uses

### HexoKit's own ping

The recorder, the debounce, the gates, the in-app notice and the status gates behave as before. The request records its step time for the spacing rule above.

### `rk telemetry status`

The command describes HexoKit's own ping. When the closed gate is `notice` or `retired`, the text output carries one more line under `Closed gate` saying the daemon can still send the uses the other shll tools record, and the command's long help says so. JSON output is unchanged.

### Words

- The Settings description of `telemetry.enabled` says HexoKit also sends the daily pings the other shll tools record on this machine, and that Off turns telemetry off for HexoKit only: it sends nothing, and the other tools stay on.
- The in-app notice keeps its ID `shared-telemetry-notice`. Its second paragraph opens `HexoKit's own pings wait 24 hours after this notice first appears.` and ends `The Settings switch turns it off for HexoKit.` The body stays within 640 characters.
- `docs/site/telemetry.md` says who sends for the command-line tools, what the daemon sends for them and when, what stops the daemon sending anything, how the notice applies to each kind of ping, what the Settings switch stops, and which status gates hold HexoKit's own ping only.

### Tests

Backend tests cover the upload's gates, the dropped earlier-day use, the unanswered upload, a pipe in the shared state directory, a read that never returns, the tick through `Run`, the spacing from the daemon's own request and both sides of the switch lock, with the recorded use written as the tool's state file under `telemetrytest.Isolate`. The CLI test covers the status line. Playwright covers the Settings row and the daemon's own compiled notice on desktop and mobile.

## Tasks

- [x] Adopted: implementation authored outside the pipeline (see branch `261207-imfs-daemon-uploads-recorded-uses`). <!-- rework: review cycle 1 — a state file that cannot be read held the switch lock; status, notice and docs wording; Run tick coverage --> <!-- rework: review cycle 2 — a pipe in the shared state directory could be reread under the machine's telemetry lock; stalled-upload test and docs wording --> <!-- rework: review cycle 3 (revise requirements) — the directory listing joins the bounded upload; the lock the shared library holds while it rereads is recorded as a non-goal with its reasons -->

## Acceptance

- [x] Adopted: code already authored; a diff-only review runs in this pipeline.

## Assumptions

0 assumptions.
