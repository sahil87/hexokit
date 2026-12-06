# Plan: Daemon telemetry on the shared toolkit sender

**Change**: 261206-zxbl-telemetry-shared-sender
**Intake**: `intake.md`

> Adopted change — code authored off-pipeline. Apply was skipped; this plan is reverse-engineered from the branch diff to feed hydrate.

## Requirements

### Sending

The daemon reports through the shll toolkit's shared sender. It calls `Send` for `hexokit` with every client kind seen on the current UTC day whenever one of those kinds has not been answered for yet: at the first client connect of a day, when a new kind connects, and for a client still connected after UTC midnight. A one-minute debounce groups clients that connect together. The library owns the payload, the endpoint, the machine's install ID, the daily state, the retry hold and retirement, so a daemon restarted during the day sends nothing again.

An accepted or rejected ping, and the library's "already sent today", settle the day's kinds. A retired version, a development build, `DO_NOT_TRACK` and `CI` stop the sender until the process ends. Any other result is tried again after 15 minutes, while a client stays connected or when one connects.

### Client kinds

Each connected client is reduced to surface, OS, browser family and form before it reaches the sender. The SPA says in the state socket's `hello` whether it runs as an installed web app, and the daemon reports such a browser client as `pwa`. The desktop shell is always `shell`. A User-Agent is never sent, stored or logged.

### Switches, notice and status

The daemon sends only when HexoKit's `telemetry.enabled` switch is on and the machine's shared state allows it. Turning HexoKit's switch off changes only that setting. Kinds seen while it is off are discarded.

The registry's telemetry notice has a new ID and states the toolkit notice's facts. The daemon sends only after that in-app notice has been shown for 24 hours, and records the mark with the shared library so both gates agree. A notice another tool printed in a terminal does not open HexoKit's gate.

`rk telemetry status` reports whether the daemon sends, the closed gate when it does not, HexoKit's switch, the shared install ID, the last day sent, and the body a ping carries. `enable` and `disable` say that they change HexoKit's switch only and name the machine-wide ways to turn telemetry off.

### What the two switches guarantee

A switch-off of HexoKit's own switch that the app or `rk telemetry disable` reports as saved is never followed by a ping. The sender takes a lock, rereads the switch under it, and holds it until the collector has answered; both writers take the same lock around the save and change nothing when they cannot get it. The lock is on the directory that holds the settings file itself, after following a `config.yaml` link, so every process that reads one switch shares one lock whatever its state home and whichever link it reached the file through, and no lock file is created. An edit to `config.yaml` by hand takes no lock and is honoured from the sender's next read.

A client kind reaches a ping only if the machine-wide switch allowed telemetry when the kind was seen. Each step captures the day's kinds, then reads the machine-wide switch, then identifies the shared file and the opt-out marker the shared sender can leave beside it, without opening either. Turning that switch off or on rewrites them, so files unchanged since the previous step mean the reading held for everything captured. When they have changed, or on the first reading that is on after one that was off, the step keeps only the kinds of clients still connected, forgets what it took as answered, sends nothing, and arms one debounce; when the switch is off it discards everything. The files are identified once more under the lock, immediately before the request.

Two limits are accepted. A kind whose client has left is dropped whenever the shared file changes, even if the change was unrelated to the switch, so a ping may carry fewer kinds than were connected. All reads of the shared library's files happen on the sender's own goroutine, so a shared file that cannot be read stalls telemetry and nothing else: not daemon start, not a client connection.

### Retired state and the release build

On start the daemon deletes the state file of the earlier sender, its lock and its temp files. The release workflow no longer stamps a telemetry URL. It stamps `main.telemetryRelease=true` instead, and only a binary carrying that stamp sends: a local build with a release-shaped version sends nothing and reports `development_build`.

### Documentation

The public telemetry page describes the behaviour above, links to the public contract and the dashboard, and limits collector-side statements to what the dashboard says.

## Tasks

- [x] Adopted: implementation authored outside the pipeline (see branch `261206-zxbl-telemetry-shared-sender`). <!-- rework: review cycle 1 — recheck HexoKit's switch right before Send; discard kinds seen during the machine-wide opt-out; no shared-file read on daemon start or a client connection; new debounce at UTC rollover; status and copy corrections --> <!-- rework: review cycle 2 — a lock shared by the request and every write of HexoKit's switch; kinds dropped when the shared file changed since the last step; acknowledgements reset with it; copy and test corrections --> <!-- rework: review cycle 3 (revise requirements: "What the two switches guarantee") — the lock sits beside the settings file and a writer that cannot take it saves nothing; kinds are captured before the machine switch is read and the shared file identified, and a changed file ends the step; the first identification happens on the sender goroutine --> <!-- rework: manual round after the three automatic cycles — the lock is on the directory of the settings file's link target; the opt-out marker is part of the identification; a client connected through an opt-out counts again; a change arms the debounce; lock errors are told apart; a change arms the debounce only for clients still connected, after the day is recorded -->

## Acceptance

- [x] Adopted: code already authored; a diff-only review runs in this pipeline.

## Assumptions

0 assumptions.

## Deferred Findings

- should-fix — `app/backend/internal/telemetry/sender.go:149` — The deadline uses today.active from the earlier snapshot. If the last client disconnects before resync takes the recorder lock, resync retains zero kinds but this branch still arms a deadline. A client arriving 59 seconds later can send after one second. Have resync report whether it retained any kinds under its lock and use that result to arm the deadline. Cover a disconnect between snapshot and resync followed by a connection just before the old deadline. The test at sender_test.go:564 connects an hour later, after intervening idle steps.
- scope — `app/backend/api/settings.go:126` — An unrelated settings update through a second config.yaml alias can restore telemetry.enabled after an acknowledged disable. The explicit switch writers and sender share the target-directory lock. On both this branch and the merge base, internal/settings/write.go:52 locks an alias-local sidecar and line 34 saves the whole registry. Addressing that pre-existing race requires a registry-wide locking decision that accounts for older processes still using the alias-local lock.
