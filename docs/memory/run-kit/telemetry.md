---
type: memory
description: "Anonymous HexoKit usage telemetry: v1 payload, client buckets, the release gate and on-disk notice grace period, durable daily delivery, retirement, opt-out, and status."
---
# Anonymous Usage Telemetry

**Domain**: run-kit

## Overview

`internal/telemetry` measures installations with a connected UI client on a UTC day. `rk serve` runs the sender in a daemon goroutine and wires the recorder into `/ws/state`.

## Requirements

### Requirement: Coarse client kinds

The state socket records a client only after completing `hello` with a User-Agent containing `Mozilla/`. Disconnect decrements the live count. The recorder receives a typed `internal/clientkind` tuple of `surface`, `os`, `browser`, and `form`. The raw User-Agent stays outside telemetry state, logs, and requests.

| Field | Classification |
|---|---|
| `surface` | Electron → `shell`. Other qualifying clients, including installed PWAs, → `browser`. |
| `os` | iPhone/iPad/iPod → `ios`, followed by Android, ChromeOS, Windows, macOS, Linux, and `other`. |
| `browser` | Electron, Edge, Firefox, Chrome/Chromium, Safari, then `other`, using the first matching marker. |
| `form` | Phone, tablet, Android, or mobile markers → `mobile`. Other clients → `desktop`. |

Terminal `deviceClass` delegates to the same marker scanner through `clientkind.TerminalDevice` and retains separate phone and tablet labels. An iPadOS Safari User-Agent with only Macintosh desktop markers classifies as `macos` and `desktop`.

### Requirement: Delivery eligibility

Sending requires an enabled live preference, a nonempty release-stamped collector URL, a numeric `major.minor.patch` release version with up to four digits per component, an elapsed notice grace period, and a version above any recorded retirement. The current UTC day must have an unacknowledged client kind and room in its attempt budget.

The recorder keeps live counts and the distinct kinds observed on its current UTC day. The observation day advances only forward, and rollover seeds the next day from live connections. Each send waits for a 60-second debounce. A lock timeout after the debounce elapses leaves it elapsed so the next natural trigger can attempt the reservation immediately. Each day permits up to 12 attempts, carrying a cumulative set of up to 12 distinct client kinds per request.

#### Scenario: Client stays connected at UTC rollover

- **GIVEN** an eligible daemon and a live client across UTC midnight
- **WHEN** the sender observes the new day
- **THEN** the client counts toward the new day's set, and an older acknowledgement leaves the new observations intact

### Requirement: Notice grace period

Both `rk serve` and `rk telemetry status` obtain the gate from `daemonTelemetryConfig()`. Each builds its own `announce.Store` at `apphome.AnnouncementsPath()`. The gate calls `Store.FirstShownAt(announce.TelemetryNoticeID)` on each check, reading `<state>/announcements.json` from disk. An unresolvable path, a missing, unreadable, or malformed file, an unknown schema, or a missing or zero `first_shown_at` keeps the gate closed. A valid first-shown mark starts a 24-hour grace period. [Announcement marks](/run-kit/announcements.md#host-marks-and-delivery)

When the other eligibility checks pass, status reports `off — waiting for the in-app notice to be shown` before the mark, `off — notice shown <time>; sending starts <deadline>` during the grace period, and `on` at or after the deadline. Status formats both times in UTC using RFC 3339.

### Requirement: Payload and collector responses

The daemon POSTs v1 JSON to `https://telemetry.hexokit.com/v1/ping` with a 10-second deadline and redirect following disabled. It sends `Content-Type: application/json` and `User-Agent: hexokit/<version>`. The contract caps the body at 2048 bytes. The fields are `schema: 1`, `tool: hexokit`, the lowercase random v4 `install_id`, the release `version` without a leading `v`, runtime daemon `os` and `arch`, the `brew` or `other` release `channel`, and the cumulative `clients` tuples. The collector assigns the UTC receipt day and unions client kinds for repeated pings from the same tool and installation on that day.

| Response | Sender behavior |
|---|---|
| `204` | Acknowledges the set and records the last confirmed day and kinds. |
| `400`, `404`, `405`, `413` | Acknowledges the set for retry suppression and leaves the last confirmed send history intact. Logs the rejection at debug level. |
| `410` | Suppresses the running version immediately and persists the highest retired version by semantic version order. That version and all older releases are ineligible. A failed retirement write is retried on subsequent triggers. |
| `429`, `5xx`, timeout, or network failure | Leaves the set unacknowledged and retries on a subsequent client connection or an hourly check while a client remains connected. The attempt consumes a daily slot. |

The payload excludes workspace and host identifiers, terminal content, client UA strings, and dates or times. The collector keeps allowlisted fields and the receipt day for 400 days. It uses IP addresses in memory for rate limiting and excludes them and headers from storage. [Public telemetry contract and privacy statement](../../site/telemetry.md)

### Requirement: Durable reservation and state ownership

`apphome.TelemetryPath()` resolves `<state>/telemetry.json`. The file holds the install ID, attempt day and count, attempted and acknowledged client kinds, confirmed send history, and retirement. Daemon and CLI state mutations share one persistent `<state>/telemetry.json.lock` with a bounded two-second wait. Under the lock, each reservation atomically writes the incremented attempt count, cumulative attempted kinds, and a newly minted ID when needed before the POST can start. Writes use `fsatomic.WriteFile` with mode `0600`. A failed reservation suppresses the POST, and a same-day retry after restart reuses the stored ID and attempted set. Absent or invalid state is eligible for a fresh ID when a send is due.

Before posting, the sender rechecks consent and the reserved ID. It applies acknowledgements only to the matching ID and attempt day. A `410` can update retirement even if opt-out has cleared the reservation.

### Requirement: Opt-out and status

The live `telemetry.enabled` preference is available in Settings under Behavior, through the palette actions **Telemetry: Enable** and **Telemetry: Disable**, and through `rk telemetry`. An observed opt-out clears the ID and daily history under the state lock. It deletes `telemetry.json` or rewrites it with only the highest `retired_version`. The same cleanup removes matching `telemetry.json.tmp-<pid>-<attempt>` files when directory listing succeeds. A listing failure skips the sweep, and a failure to remove a listed temp file fails cleanup. The running sender retries failed cleanup on subsequent triggers and suppresses sends while cleanup is pending.

Status reads atomically published state without taking the lock. It checks state-file readability, directory write and search access, and read-write access to an existing sidecar. It reports filesystem failures while retaining readable send history. Successful listing can expose leftover temp files, and a directory listing error alone does not change eligibility. [Settings registry](/run-kit/configuration.md#settings-registry) · [CLI status and controls](/run-kit/architecture/cli.md#telemetry-commands)

#### Scenario: State directory is writable and searchable with mode `0300`

- **GIVEN** a confirmed send and a directory that cannot be listed
- **WHEN** the daemon observes an opt-out
- **THEN** canonical cleanup succeeds, status clears the ID and history, and an eligible send after re-enable uses a fresh ID

## Scope Limits

The feature covers HexoKit UI connections. The registry preference has no environment override. The CLI status command is the telemetry diagnostic surface. The collector contract and service are owned separately. [Private collector repository and `docs/contract-v1.md`](https://github.com/sahil87/hexokit-telemetry/blob/HEAD/docs/contract-v1.md)

Direct edits or deletions of telemetry state and preference changes that the daemon never observes are outside the cleanup contract. Interrupted writes and lock contention can leave temp files in an unlistable directory, miss or add a daily ping, or leave status temporarily stale. A restart before an outstanding retirement write succeeds can lead to one more POST that returns `410`.

## Design Decisions

### One state lock for daemon and CLI

**Decision**: Serialize reservation, acknowledgement, retirement, and opt-out around the same persistent sidecar. Keep all durable telemetry state in `telemetry.json`.

**Why**: Each writer can see the latest record before changing it. A cleanup racing a 410 preserves the highest retirement, and a late acknowledgement can only apply to its own reservation.

**Rejected**: Lock-free claim, rename, and link handoffs permit cleanup and response processing to race.

*Introduced by*: 261205-xlqa-anonymous-usage-telemetry

### Retirement is a version threshold

**Decision**: Store the highest retired release. Resume eligibility on an upgrade above it.

**Why**: The collector's 410 stop applies until upgrade and survives both opt-out and rollback with a single marker.

**Rejected**: Exact-version matching permits older release versions to send after a rollback.

*Introduced by*: 261205-xlqa-anonymous-usage-telemetry

### Notice before collection

**Decision**: Require a durable first-shown mark and a 24-hour grace period before a release can send telemetry.

**Why**: The grace period gives viewers time to turn off telemetry after seeing the notice.

**Rejected**: Treating build eligibility or the default-on preference as proof of notice.

*Introduced by*: 261205-xlqa-anonymous-usage-telemetry

### Lazy identity in the local state home

**Decision**: Create a random install ID with the first durable reservation and clear it on opt-out.

**Why**: An opaque key lets the collector count distinct installations across days and client kinds. Keeping it in the state home avoids merging installations through synced dotfiles.

**Rejected**: ID-less counters cannot deduplicate installations across multiple days and client kinds.

*Introduced by*: 261205-xlqa-anonymous-usage-telemetry
