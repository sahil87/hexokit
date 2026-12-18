---
type: memory
description: "Anonymous HexoKit usage telemetry through the shared shll sender. Covers client kinds including PWA, UTC-day recording and rechecks, the upload of uses the other shll tools record, the HexoKit and machine-wide switches, the in-app notice strip, shared state, and CLI status gates."
---
# Anonymous Usage Telemetry

**Domain**: run-kit

## Overview

`xk serve` records UI connections through `/ws/state` and runs one sender goroutine. HexoKit decides when to offer the day's client kinds to the shared Go library `github.com/sahil87/shll/src/telemetry`, whose `upload` package talks to the collector. Once a minute the same sender uploads the uses the toolkit's command-line tools record.

## Requirements

### Requirement: Coarse client kinds

After a valid `hello`, the state socket records connections whose User-Agent contains `Mozilla/`. Disconnect decrements the live count. The recorder receives only the typed `internal/clientkind.Kind` tuple. Telemetry never stores, logs, or sends the raw User-Agent.

| Field | Classification |
|---|---|
| `surface` | Electron is `shell`. A browser client that sends `standalone: true` is `pwa` through `Kind.Installed()`. Other qualifying clients are `browser`. |
| `os` | The first match in order is iOS, Android, ChromeOS, Windows, macOS, or Linux. The fallback is `other`. |
| `browser` | The first match in order is Electron, Edge, Firefox, Chrome/Chromium, or Safari. The fallback is `other`. |
| `form` | Phone, tablet, Android, or mobile markers yield `mobile`. Other clients are `desktop`. |

The SPA sets `standalone: true` when `(display-mode: standalone)` matches or iOS reports `navigator.standalone === true`. The terminal's `deviceClass` uses the same marker scanner through `clientkind.TerminalDevice` and retains separate phone and tablet labels. An iPadOS Safari User-Agent with only Macintosh desktop markers classifies as `macos` and `desktop`. [State socket hello](/hexokit/api-and-sockets.md#wire-protocol-json-text-frames-both-directions)

### Requirement: Delivery eligibility

The recorder tracks live connections and distinct client kinds seen on the current UTC day while `telemetry.enabled` is on. It discards observations when it reads the switch as off. Clients still connected count when recording resumes. The observation day advances only forward, and UTC rollover seeds the next day from live clients and starts a fresh debounce.

The sender wakes on a connection signal, a one-minute tick, or the one-minute debounce timer. The first connection of the UTC day, a new kind that day, or a connection that spans midnight can make a ping due. The debounce groups nearby connections. Once the gates pass and at least one kind is pending, the sender passes the day's observed kinds to `upload.Send(ctx, "hexokit", version, clients)`.

- `Sent`, `Rejected`, and `ReasonSentToday` settle the offered kinds in memory for that day.
- A build without the release stamp, a development version, retirement, or a send skip for `DO_NOT_TRACK` or `CI` stops processing for the life of the daemon.
- A failed send or other recoverable skip schedules a recheck after 15 minutes. The tick can recheck while a client stays connected, and another connection can trigger a recheck once the hold elapses.

### Requirement: Upload of recorded uses

The command-line tools (shll, fab-kit, gig, wt, idea, tu, hop) make no request. Each records its use in `$XDG_STATE_HOME/shll/telemetry/<tool>.json` and starts `shll telemetry flush`, which sends the ping. The daemon uploads those uses as well, for a machine with no shll or one too old to upload.

On an iteration of `Sender.Run` that the one-minute ticker started, `Sender.flush` runs after the step. It uploads only when all of these hold:

- The build ever sends: the release stamp and a release version, checked on the first step and kept in `Sender.official`.
- The daemon's own request is neither armed nor less than one tick old (`ownRequestNear`).
- No earlier upload is still reading (`Sender.stalled`).
- The sender takes `settings.LockTelemetrySwitch(0)` and reads `telemetry.enabled` as on under it.

The upload runs in one goroutine beside the sender, under a context bounded by `flushTimeout` (five seconds). It lists the shared state directory with `sharedStatePlain` and stops when the directory holds a pipe, a device or a link, or when the listing outlived the bound. Otherwise it calls `upload.Flush(ctx)`, which sends one ping for each tool with a use recorded that UTC day and not yet answered. The sender waits for the goroutine until the context ends and releases the switch lock either way. A goroutine that has not returned by then is kept in `Sender.stalled`, and no other upload starts until it returns. With its context ended, the library starts no request and writes no file.

`upload.Flush` applies the machine's rules to each use: `DO_NOT_TRACK` and `CI` in the daemon's environment, the machine-wide opt-out, the shared notice gate, a retirement of that tool's version, and the UTC day. It drops a use recorded on an earlier day and holds a tool off for 15 minutes after an unanswered attempt. The upload waits for neither HexoKit's in-app notice nor a connected client, and a retirement of HexoKit's own version does not stop it. Tool names, outcomes and reasons are logged at debug level only, and no payload is logged.

#### Scenario: A recorded use on a machine without shll
- **GIVEN** an official release build with `telemetry.enabled` on, no client connected, and `wt.json` holding a use recorded today
- **WHEN** the sender's tick fires
- **THEN** the collector receives one ping for `wt` under the machine's install ID
- **AND** `wt.json` holds that day as sent and carries no recorded use

### Requirement: Notice grace period

Both `xk serve` and `xk telemetry status` use the `NoticeGate` from `daemonTelemetryConfig()`. It reads the first-shown mark for `shared-telemetry-notice` from the announcement store in `<state>/announcements.json`. A missing, unreadable, malformed, or zero mark keeps the gate closed. Only the mark for this in-app notice qualifies, even if the shared state contains a mark from another tool's terminal notice.

The frontend records that mark when the notice strip first displays the notice. Each page load reports `shown` at most once per notice, so the 24-hour grace period starts at the first render of the strip. [Notice strip](/hexokit/announcements.md#notice-strip)

The sender copies the in-app timestamp with `shared.MarkNoticeShown(mark)` and waits until 24 hours after the in-app mark. The shared library uses its own `notice.json` under the shll telemetry state directory. If `Send` reports a missing shared mark or active shared grace period, the daemon clears its in-memory record of the copy and tries again on recheck. The in-app grace period gates HexoKit's own ping only: a recorded use is uploaded under the shared notice gate alone. [Compiled notice and host marks](/hexokit/announcements.md#compiled-notices)

### Requirement: Shared payload and state

The library owns the v1 payload, compiled endpoint `https://telemetry.shll.ai/v1/ping`, daily send state, 15-minute hold on unanswered requests, and retirement. Its machine-wide file `~/.config/shll/telemetry.json` holds the random install ID shared by the shll tools and the machine-wide opt-out. Daily state lives in `$XDG_STATE_HOME/shll/telemetry/hexokit.json`, with `~/.local/state` as the default state root. Each command-line tool has a file of its own beside it, holding its last day sent and, until it is sent, the use recorded that day. It suppresses repeat pings for the same kinds after a daemon restart on the same UTC day. A new kind can qualify for another same-day ping under the same ID.

Only an official release build sends. `cmd/xk` sets `telemetry.Config.Release` from `main.telemetryRelease`, which the release workflow alone stamps as `true`. Without it `Config.sendingVersion()` hands the library an empty version, so the daemon calls neither `Send` nor `Flush` and status reports `development_build`, whatever `main.version` holds. The library also requires a numeric `x.y.z` release version and blocks sending when `DO_NOT_TRACK` is nonempty and differs from `0`, when `CI` is nonempty, or when the collector has retired that release. The public contract defines the payload fields, client enums, and collector responses. [Public telemetry contract](https://github.com/shllai/shll-cli/blob/main/src/telemetry/contract-v1.md) · [Release version stamping](/hexokit/build-and-release.md)

### Requirement: What the two switches guarantee

HexoKit's own switch, `telemetry.enabled`, is available in Settings under Behavior, through **Telemetry: Enable for HexoKit** and **Telemetry: Disable for HexoKit** in the palette, and through `xk telemetry enable` and `xk telemetry disable`. Switching it off changes only the setting on disk. The machine-wide switch is controlled through `shll telemetry disable` and `shll telemetry enable`. `DO_NOT_TRACK=1` also suppresses sending in processes that inherit it.

1. **A saved HexoKit switch-off stops everything the daemon sends: its own ping and the upload of recorded uses.** Settings writes that include the switch and CLI switch writes acquire `settings.LockTelemetrySwitch` before saving. The lock is on the directory containing the resolved `config.yaml` target, so processes that reach the same file through different links or use different state homes share it. The directory itself is the lock target. The sender makes one non-blocking attempt at that lock, rereads the switch, and holds the lock through the shared send and collector response. The attempt runs before any deadline exists, so a descheduled sender still takes a free lock. A busy lock skips that step's send, and a later step arms a fresh debounce. The upload of recorded uses takes the same lock the same way, rereads the switch under it once for the whole upload, and holds the lock until the upload returns or its bound ends; a busy lock skips that tick's upload. The upload keeps clear of a tick on which the daemon's own request is armed or less than a tick old, so the sender never holds the lock twice in a row and a writer's six-second wait (`switchLockWait`) outlasts one hold. A writer that cannot acquire the lock saves nothing and returns an error. Hand edits take effect on the sender's next read, which for recorded uses is the start of the next upload.
2. **A ping only includes kinds observed while the machine-wide switch allows telemetry.** The sender snapshots the day's kinds, reads the machine-wide switch, then stats the shared config and its `telemetry.json.disabled` marker without opening them. It compares file identity, modification time, and size with the preceding step. On the first sample, on a file change, or when the switch first reads as on after being off, the sender keeps only currently connected kinds and clears its in-memory acknowledgements. It skips that step's send and arms a fresh debounce if the snapshot showed active clients and HexoKit's switch on. An off reading discards all observations. The sender checks the shared file identities again under the HexoKit switch lock immediately before calling `Send`.

A shared file change can drop a kind whose client has disconnected even if the switch stayed on, so a ping can carry fewer kinds than connected that day. The daemon reads shared telemetry files in the sender goroutine and in the one upload goroutine it starts. If a read stalls, daemon startup and client connections can still proceed, and a stalled upload holds neither the sender nor the switch lock.

### Requirement: Status gates

`xk telemetry status` reads `shared.Inspect`, `shared.ReadMachine`, and the HexoKit setting without writing state or sending a ping. It reports the first closed gate in this order.

| Gate | Condition |
|---|---|
| `development_build` | The binary lacks the release stamp, or the library considers its version ineligible. |
| `hexokit_switch` | HexoKit's switch is off or its settings are unreadable. |
| `do_not_track` | The calling process sets `DO_NOT_TRACK` to a nonempty value other than `0`. |
| `ci` | The calling process has a nonempty `CI` value. |
| `shared_state` | The machine-wide telemetry file cannot be used. |
| `shared_opt_out` | Machine-wide opt-out is active. |
| `retired` | The collector has stopped this release. |
| `notice` | The in-app mark is missing, its 24-hour grace period is active, or the in-app mark still needs to be recorded in shared state. |

The gates describe HexoKit's own ping. `Gate.OwnPingOnly()` is true for `notice` and `retired`: with either as the closed gate the daemon can still upload recorded uses, and the text output says so in a line under `Closed gate`. Every other closed gate stops both.

With no closed gate, status reports `on`. The output also shows HexoKit's switch, the shared install ID, the last UTC day recorded by the library, and a sample request body from `Inspect` without the day's client kinds. The CLI evaluates the environment of the command itself. [Status output and JSON fields](/hexokit/architecture/cli.md#telemetry-commands)

### Requirement: Retired HexoKit state cleanup

At daemon startup, `telemetry.RemoveLegacyState` resolves `<state>/telemetry.json` through `apphome.LegacyTelemetryPath` and removes the file, its `.lock` sidecar, and matching `telemetry.json.tmp-*` files. Cleanup errors are logged at debug level and startup proceeds.

## Design Decisions

### One shared sender contract

**Decision**: Use the shll telemetry library for the payload, transport, identity, and send state.

**Why**: The tools share a machine ID and one implementation of the collector contract.

**Rejected**: A HexoKit-specific sender with its own identity and a build-stamped collector URL.

*Introduced by*: 261206-zxbl-telemetry-shared-sender

### The daemon uploads what the command-line tools record

**Decision**: Call `upload.Flush` on the sender's one-minute tick, gated on the release stamp and HexoKit's switch, and leave every other rule to the library.

**Why**: The tools record a use and rely on `shll telemetry flush` to send it. A machine with HexoKit and no usable shll would never have those uses sent. A use exists only because the machine's shared notice gate was open when the tool recorded it, and the library checks that gate again.

**Rejected**: Waiting for HexoKit's own in-app notice as well, which would hold back pings the machine's notice already covers. Stopping the upload when the collector retires HexoKit's own version, since a retirement answers for one tool and version and the library applies it per recorded use.

*Introduced by*: 261207-imfs-daemon-uploads-recorded-uses

### The upload runs beside the sender and its wait is bounded

**Decision**: Run the upload in one goroutine, bound the sender's wait and its hold on the switch lock at `flushTimeout`, upload nothing while the shared state directory holds a pipe, a device or a link, and start no second upload while one is still reading. A read parked inside the library under the machine's telemetry lock is left to the library to bound.

**Why**: The library reads state files with no deadline, and rereads a tool's file in `reserve` and `complete` while holding the machine's lock. A goroutine blocked in a read cannot be stopped from outside. The same hold exists for the daemon's own ping, where `upload.Send` rereads `hexokit.json` and `telemetry.json` under that lock, and in `shll telemetry flush`. Reaching it takes the machine's own user swapping a state file for a pipe in the seconds an upload runs.

**Rejected**: Calling `upload.Flush` on the sender goroutine, where a read that never returns holds the sender and the switch lock for good. A child process killed at the bound, which releases every lock but adds a hidden command and a process start each minute. Closing the library's lock descriptor from outside, which can close an unrelated file.

*Introduced by*: 261207-imfs-daemon-uploads-recorded-uses

### The upload keeps clear of the daemon's own request

**Decision**: Skip the upload on a tick where the daemon's own request is armed or less than one tick old.

**Why**: A switch write polls for the lock and gives up after six seconds. Two holds back to back, each up to five seconds, could outlast it and fail a switch-off that should have succeeded.

**Rejected**: Lengthening the writer's wait to cover two holds, which makes a Settings toggle wait up to eleven seconds behind an unresponsive collector.

*Introduced by*: 261207-imfs-daemon-uploads-recorded-uses

### Only the release workflow's binaries send

**Decision**: Gate sending on a build stamp, `main.telemetryRelease`, that only `.github/workflows/release.yml` sets. The stamp carries no URL.

**Why**: `scripts/build.sh` stamps the latest tag as a numeric version, and the library takes any numeric version for a release. A daemon built from source would otherwise report itself as an install of that release.

**Rejected**: Relying on the version's shape alone, or changing the version `scripts/build.sh` stamps, which update checks also read.

*Introduced by*: 261206-zxbl-telemetry-shared-sender

### The earlier per-install ID is not carried over

**Decision**: Delete the ID that releases through 3.28.4 kept in `<state>/telemetry.json` and send under the machine's shared ID.

**Why**: The shared ID belongs to the machine and every shll tool on it. An install that sent under the earlier ID is counted once more, as a new ID.

**Rejected**: Copying the earlier ID into the shared file, which would hand one tool's ID to every other tool on the machine.

*Introduced by*: 261206-zxbl-telemetry-shared-sender

### HexoKit requires its own notice

**Decision**: Require the in-app first-shown mark and its 24-hour grace period. Copy the mark to the shared library.

**Why**: HexoKit viewers get time to use the controls after seeing the notice in the app.

**Rejected**: Opening HexoKit's notice gate based on a mark produced by another tool's terminal notice.

*Introduced by*: 261206-zxbl-telemetry-shared-sender

### Serialize switch saves with sending

**Decision**: Use the resolved settings directory lock for explicit switch writes and the send boundary.

**Why**: A successful switch-off rules out an in-flight ping continuing after the write, including when the daemon and CLI reach the file through different paths.

**Rejected**: A lock in the state home or a switch check without synchronization with settings writers.

*Introduced by*: 261206-zxbl-telemetry-shared-sender

### A zero wait makes its attempt before any clock starts

**Decision**: `settings.LockTelemetrySwitch` first calls `filelock.TryExclusive`, a single non-blocking `flock`. Only a positive wait falls back to `filelock.Exclusive` under a deadline. A busy lock returns `context.DeadlineExceeded` either way.

**Why**: The sender passes a zero wait. A short deadline created before the attempt can expire while the goroutine is descheduled, and `Exclusive` checks the context first, so a free lock went untried and the ping was skipped.

**Rejected**: Making `Exclusive` attempt before checking its context. Its other callers rely on a canceled context taking no lock.

*Introduced by*: 261207-4w54-fix-three-flaky-backend-tests

### Verify the capture against machine-wide state

**Decision**: Verify shared file identity after capturing the day's kinds and again before sending. On a change, rebuild observations from live connections.

**Why**: A switch cycle between checks can make a disconnected client's eligibility unknowable. Performing shared reads in the sender keeps the connection path independent of them.

**Rejected**: Carrying disconnected kinds across shared file changes or reading shared files during connection setup.

*Introduced by*: 261206-zxbl-telemetry-shared-sender
