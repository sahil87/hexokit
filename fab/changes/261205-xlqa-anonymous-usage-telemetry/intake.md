# Intake: Anonymous usage telemetry

**Change**: 261205-xlqa-anonymous-usage-telemetry
**Created**: 2026-12-05

## Origin

Conversational, from a `/fab-discuss` session on 2026-12-05. The user's opening request:

> Lets talk about telemetry. I want to get an idea of how many people are (actively) using hexokit. I am
> more interested in HexoKit and not so much about other tools in the toolkit. Obviously, I would want
> people to be able to opt out of telemetry […] by just going to HexoKit settings and saying disable
> telemetry. But the bigger question is, where is this telemetry really saved? And what is the data that
> we want to save?

Decisions the user made explicitly during the discussion:

- "ping happens if daemon is on, with active client(s). And daemon can do the ping."
- "I would also track the client kind […] it helps us know hexokit client usage — and what OSs /
  browser folks use for it."
- "Lets end env opt out for now, and just do the settings opt out."
- "Identity — yes, random". "Active definition — yes, client connected days". "hexokit only (with tool
  if we want to expand later)".
- The collector is a Cloudflare Worker + D1 in the **private** repo `sahil87/hexokit-telemetry`. It is
  **built, deployed and live** at `https://telemetry.hexokit.com` (verified 2026-12-05: `GET /health`
  → 200, `GET /v1/ping` → 405). Its defaults (400-day retention, collector-stamped day, no country,
  rate limit) were confirmed by the user.
- Because the collector repo is private, **this repo publishes the payload contract and the privacy
  statement**.

This is one of three sibling changes, split so this one and the announcements change can be built in
parallel with no shared code:

| Change | Depends on | Ships |
|---|---|---|
| `261205-w11i-version-announcement-banners` | nothing | the banner mechanism, with an empty registry |
| `261205-xlqa-anonymous-usage-telemetry` (this) | nothing | the sender, **dormant behind a closed notice gate** |
| `261205-igip-telemetry-notice-announcement` | both merged | the notice entry + opens the gate |

**The consequence for this change: when it merges, no install sends anything.** Everything is built and
tested, but the notice gate (§ 5) is wired closed. Do not import or reference `internal/announce` here;
that package may not exist on this branch.

## Why

There is no measure of HexoKit use. GitHub counts release-asset downloads, which measures installs and
upgrades, not use; hexokit.com is GitHub Pages and has no server logs. Product decisions (which client
surfaces to invest in, which platforms matter, whether anyone uses the desktop shell or a phone) are
being made blind.

The unit that matters is the daemon with a person attached. `rk` CLI calls are mostly made by agents,
and a daemon under `rk daemon autostart` runs forever whether or not anyone looks at it. So the signal
is: **a UTC day on which at least one UI client was connected to this daemon**.

Why this design over the alternatives discussed:

- **CLI-invocation pings** (the ccusage model) were rejected: agent-driven, noisy, and not what the
  user wants to know.
- **An ID-less design** (weekly/monthly "first ping" flags) was considered and rejected once client
  kinds were added: "how many installs used a phone this month" needs dedupe across days. A random
  install ID tied to nothing makes every question a distinct count.
- **An env-var opt-out** was dropped by the user. It would also have needed amendments to
  Constitution IV and the shll `config-home` standard, and it is the weakest lever for a daemon
  (a variable in `.zshrc` never reaches a daemon started by systemd or launchd).
- **A hosted analytics product** was rejected in favour of an owned collector that stores only an
  allowlist of fields and never the IP.

## What Changes

### 1. The contract this change implements (verbatim from the deployed collector)

The collector's copy is `docs/contract-v1.md` in the private repo `sahil87/hexokit-telemetry`. It is
reproduced here in full because that repo may not be readable where this change is built. **Do not
change it**; a contract change is made in both repos together.

**Request.** `POST https://telemetry.hexokit.com/v1/ping`, body is JSON, at most 2048 bytes.

```json
{
  "schema": 1,
  "tool": "hexokit",
  "install_id": "3f2b8c1e-9a4d-4c7b-8e21-5d6f7a8b9c0d",
  "version": "2.14.0",
  "os": "linux",
  "arch": "amd64",
  "channel": "brew",
  "clients": [
    { "surface": "browser", "os": "macos", "browser": "chrome", "form": "desktop" },
    { "surface": "shell",   "os": "macos", "browser": "electron", "form": "desktop" }
  ]
}
```

| Field | Rule | On violation |
|---|---|---|
| `schema` | integer `1` | 400 `unsupported_schema` |
| `tool` | allowlist: `hexokit` | 400 `unknown_tool` |
| `install_id` | lowercase UUID v4: `^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$` | 400 `bad_install_id` |
| `version` | `^\d{1,4}\.\d{1,4}\.\d{1,4}$` (dev builds never send) | 400 `bad_version` |
| `os` (daemon) | enum: `linux` `darwin` `windows` `freebsd` `other` | see enum rule |
| `arch` | enum: `amd64` `arm64` `other` | see enum rule |
| `channel` | enum: `brew` `other` | see enum rule |
| `clients` | array of 1–12 objects, duplicates collapsed | 400 `bad_clients` |
| `clients[].surface` | enum: `browser` `shell` `pwa` `other` | see enum rule |
| `clients[].os` | enum: `macos` `windows` `linux` `ios` `android` `chromeos` `other` | see enum rule |
| `clients[].browser` | enum: `chrome` `safari` `firefox` `edge` `electron` `other` | see enum rule |
| `clients[].form` | enum: `desktop` `mobile` `other` | see enum rule |

**Enum rule.** A value that is a string matching `^[a-z0-9_-]{1,24}$` but is not in the enum is stored
as `other`. Anything else (wrong type, wrong shape, missing) is 400 `bad_field`.

**Unknown fields** at any level are ignored and never stored.

**The day is stamped by the collector**: the UTC date at receipt. The client sends no date or time.

**Repeats are fine.** Several pings for the same `(day, tool, install_id)` update that one row (last
write wins for `version`/`os`/`arch`/`channel`) and union the client kinds. The intended daemon
behaviour is one ping at the first client connect of a UTC day, and another only when a client kind
appears that it hasn't reported that day, each carrying the cumulative set.

**Responses.**

| Status | Meaning | Client behaviour |
|---|---|---|
| 204 | accepted | mark the day as sent |
| 400 | invalid; body `{"error":"<code>"}` | drop silently, do not retry that payload |
| 404 / 405 | wrong path / method | drop silently |
| 410 | reserved: collector retired | stop sending until the daemon is upgraded |
| 413 | body over 2048 bytes | drop silently |
| 429 | rate limited | try again at the next natural trigger |
| 5xx | collector fault | try again at the next natural trigger |

What the collector stores: `day`, `tool`, `install_id`, `schema`, `version`, `os`, `arch`, `channel`,
and the set of client kinds. It never stores or logs the IP address, the request's User-Agent, any
header, or any time finer than the day. Rows are deleted after 400 days.

### 2. Client kinds — coarse buckets, captured at the state socket

Every UI client (browser tab, desktop shell, phone) opens `/ws/state`
(`app/backend/api/state_ws.go`, `handleStateWS`). That handler has the upgrade request, so the
User-Agent is available there with no frontend change.

**Which connections count.** Only a `/ws/state` connection that completed `hello` **and** whose
User-Agent contains `Mozilla/` (every browser and Electron sends it). Anything else — an empty
User-Agent, `curl`, a Go or Node client, the MCP transport, the CLI — is not a client and never
triggers a ping.

**Bucketing.** A pure function, e.g. `clientkind.Classify(userAgent string) Kind`, returning four
typed closed-set values. First match wins, in this order:

| Field | Rule (substring match on the User-Agent) |
|---|---|
| `surface` | `Electron/` → `shell`; otherwise `browser`. (`pwa` is in the contract but **not sent in v1**: installed-PWA detection needs a frontend hint) |
| `browser` | `Electron/` → `electron`; `Edg/` or `EdgA/` or `EdgiOS/` → `edge`; `Firefox/` or `FxiOS/` → `firefox`; `Chrome/` or `CriOS/` or `Chromium/` → `chrome`; `Safari/` → `safari`; else `other` |
| `os` | `iPhone` or `iPad` or `iPod` → `ios`; `Android` → `android`; `CrOS` → `chromeos`; `Windows` → `windows`; `Macintosh` or `Mac OS X` → `macos`; `Linux` or `X11` → `linux`; else `other` |
| `form` | `iPhone`, `iPod`, `iPad`, `Android`, `Mobi` or `Tablet` → `mobile`; otherwise `desktop` (tablets count as `mobile`) |

Each field is a named Go type with constants and a `Parse` function (`code-quality.md`: a new closed
set is never a bare string). **The raw User-Agent never leaves the classifier**: it is not stored,
logged, or sent.

`app/backend/api/terminals_ws.go` already has `deviceClass(ua string)` (phone / tablet / desktop /
desktop-shell / unknown). Do not grow a second independent UA sniffer beside it: put the shared
substring logic in one place (a small `internal/clientkind` package is the suggested home) and have
`deviceClass` use it, keeping `deviceClass`'s existing return values and its tests unchanged. Known
limitation, already documented there and inherited here: iPadOS Safari sends a Macintosh User-Agent by
default, so a default-settings iPad buckets as `macos` / `desktop`.

### 3. `internal/telemetry` — recorder and sender

A new package, started from `app/backend/cmd/rk/serve.go` next to the update checker
(`updatecheck.New(version, selfBrew)` at the `apiServer.SetVersion(...)` site), which is the model for
a daemon background loop that is suppressed on dev builds.

**Recorder.** `handleStateWS` calls `Recorder.Connected(kind)` after `hello` and
`Recorder.Disconnected(kind)` when the connection drops. The recorder keeps:

- the multiset of currently connected client kinds;
- the set of kinds seen so far on the current UTC day.

A client that stays connected across UTC midnight counts for the new day too: a ticker (once a
minute is plenty) notices the day change and seeds the new day's set from the currently connected
kinds. "Connected" is the definition — it does not require focus or input.

**When a ping is due.** All of these must hold:

1. `telemetry.enabled` is true (§ 4), read at decision time via `settings.Load()` like
   `cron_ticker` does (`internal/cron/ticker.go`).
2. The collector URL is non-empty (§ 6) — i.e. this is a release build.
3. The running version matches `^\d{1,4}\.\d{1,4}\.\d{1,4}$` (so never `dev`).
4. The notice gate is open (§ 5).
5. The collector has not retired this version (a stored 410, below).
6. Today's seen-set is non-empty and contains at least one kind not yet acknowledged today.

When due, wait 60 seconds (so a burst of connects at page load becomes one ping), then send the
**cumulative** set for today. At most 12 pings per UTC day.

**Sending.** `net/http` with a context and a 10-second timeout (Constitution § Process Execution spirit:
nothing here may block the daemon; it runs in its own goroutine). `POST` the JSON body with
`Content-Type: application/json` and `User-Agent: hexokit/<version>`. Payload fields:

| Field | Source |
|---|---|
| `schema` | constant `1` |
| `tool` | constant `"hexokit"` |
| `install_id` | the state file (below) |
| `version` | the ldflags `main.version`, leading `v` stripped |
| `os`, `arch` | `runtime.GOOS`, `runtime.GOARCH` mapped onto the contract enums (anything else → `other`) |
| `channel` | `brew` when this binary is a Homebrew install (the same `selfBrew` / `internal/selfpath.BrewKegs` signal the update checker uses), else `other` |
| `clients` | today's cumulative set, deduplicated, capped at 12 |

**Handling the response** (the contract's table):

- 204 → record today's acknowledged set in the state file.
- 400, 404, 405, 413 → record the set as acknowledged too (do not retry that payload); log at debug.
- 410 → record `retired_version: <running version>` and stop until the running version differs.
- 429, 5xx, timeout, network error → leave it unacknowledged. Retry at the next trigger: a new
  client connect, or an hourly tick while a client is still connected. No tighter retry loop.

Failures are silent to the user: debug-level `slog` only, never a toast, never an error surfaced
through the API.

**State file** — `<state>/telemetry.json` (`apphome.StateDir()`; add `apphome.TelemetryPath()` beside
`VAPIDPath()`), written with `fsatomic.WriteFile`, mode `0600`:

```json
{
  "schema": 1,
  "install_id": "3f2b8c1e-9a4d-4c7b-8e21-5d6f7a8b9c0d",
  "sent_day": "2026-12-06",
  "sent_clients": [
    { "surface": "browser", "os": "macos", "browser": "chrome", "form": "desktop" }
  ],
  "sent_count": 1,
  "retired_version": ""
}
```

- **The install ID is minted lazily**, the first time a ping is actually about to be sent (random
  UUID v4 from `crypto/rand`, lowercase). An install that opted out before the gate opened never
  gets one.
- **It must not live in `config.yaml`.** The config home is often dotfiles-managed; a synced ID would
  merge several machines into one.
- **Disabling forgets it.** Whenever the sender observes `telemetry.enabled == false` and the file
  exists, it deletes the file. Re-enabling later mints a new ID. This holds whichever way the setting
  was changed (Settings row, CLI, or a hand edit of `config.yaml`).
- Corrupt or absent file → treated as no ID and nothing sent today. Worst case is one extra ping and
  a new ID (Constitution II: the file is not a source of truth for anything a user depends on).
- Written before the in-memory state is treated as acknowledged (durable before acknowledged).

### 4. The opt-out — one registry setting

Add to the `internal/settings` registry (`app/backend/internal/settings/settings.go`), modelled on the
`easter_eggs` entry:

```go
{
    key: "telemetry.enabled", kind: "bool", def: "true",
    desc: "Sends one anonymous usage ping per day of use: this install's version, platform, and the kinds of client that connected. No names, paths, or terminal content. Off stops sending and forgets this install's ID.",
    category: "behavior", ui: true, live: true,
    …
}
```

- `ui: true` puts it on the single settings surface; `live: true` because the sender reads it at
  decision time, so no daemon restart is needed.
- **Fail closed on a bad value.** `easter_eggs` keeps its default (on) when the value does not parse;
  this key does the opposite: any value that `strconv.ParseBool` rejects reads as **false**. A typo in
  a privacy switch must not leave telemetry on.
- Serialize only when false (`telemetry.enabled: false`), so an untouched file round-trips
  byte-identically like the other keys.
- **No env var form.** Constitution IV reserves env forms for deployment keys, and the user dropped
  the env opt-out.

**Palette (Constitution V).** A toggle action for the setting (`Telemetry: Disable` when on,
`Telemetry: Enable` when off), registered the way other setting-backed palette actions are
(`app/frontend/src/lib/palette/`).

### 5. The notice gate — built, and wired closed

Sending must not begin until a person has been shown the in-app notice, plus a grace period. That
notice is delivered by the announcements mechanism, which is a separate change. This change defines
the seam and leaves it closed:

```go
// NoticeGate reports when the telemetry notice was first shown to any client.
type NoticeGate interface {
    ShownAt() (time.Time, bool)
}

// GracePeriod is how long after the notice is first shown before the first ping may be sent.
const GracePeriod = 24 * time.Hour
```

The gate is open when `ShownAt()` returns `(t, true)` and `now >= t + GracePeriod`.

In `serve.go`, wire a gate that always returns `(time.Time{}, false)`. With that wiring **nothing is
ever sent**, which is the intended state of `main` until
`261205-igip-telemetry-notice-announcement` replaces it. Unit tests exercise the open path with a fake
gate.

### 6. Release builds only — the collector URL is stamped by ldflags

Add `var telemetryURL string` in `package main` (`app/backend/cmd/rk/`), beside `version`, and pass it
into the telemetry package. Stamp it in **`.github/workflows/release.yml` only**, in the same
`go build -ldflags` line that sets `main.version` (currently line ~111):

```
-X main.version=${{ steps.version.outputs.version }} -X main.telemetryURL=https://telemetry.hexokit.com/v1/ping
```

Do **not** add it to `scripts/build.sh`: `just build` stamps a real version from the `VERSION` file,
and a from-source build must not send. An empty URL disables sending regardless of every other
condition. The e2e rigs and `just dev` run `version == "dev"` and are doubly excluded; this matters
because each e2e run gets a fresh temporary state home and would otherwise mint a new ID every run.

### 7. CLI — `rk telemetry status|enable|disable`

A new top-level command in `app/backend/cmd/rk/`, shaped like `rk daemon autostart on|off|status`
(`daemon_autostart.go`).

- `rk telemetry disable` / `rk telemetry enable` set `telemetry.enabled` through the settings package
  (the same write path other CLI verbs use for registry keys), so they work whether or not the daemon
  is running. `disable` also removes `<state>/telemetry.json`. Both print one confirming line.
- `rk telemetry status` prints the effective state and **the reason**, one of:
  - `off — disabled in settings`
  - `off — this build has no collector (built from source or a dev build)`
  - `off — waiting for the in-app notice to be shown`
  - `off — notice shown <time>; sending starts <time>`
  - `off — the collector asked this version to stop`
  - `on`

  followed by the install ID (or `not created yet`), the last day sent, and the client kinds sent
  that day. `--json` emits the same as an object.
- **The CLI itself never sends a ping** and never mints an ID.

Constitution § Toolkit Standards: before changing the CLI surface, check the change against
`shll standards` (at least `principles` and `help-dump`); the new verbs must appear correctly in
`rk help-dump`.

### 8. The public page — contract and privacy statement

A new `docs/site/telemetry.md`, published on hexokit.com with the other `docs/site` pages. Check
`shll standards readme-extraction` before adding it (Constitution § Toolkit Standards). It is the
public promise the collector has to keep, so it states facts only:

- what HexoKit sends and when: one ping per UTC day on which a client was connected, starting 24 hours
  after the in-app notice is first shown; release builds only;
- the payload, as the example and field table from § 1;
- what is never sent or stored: session, window or host names, paths, repository names, agent names,
  command arguments, terminal content, the raw User-Agent; the collector does not store the IP
  address or anything finer than the day;
- that Cloudflare, as the network operator, necessarily handles the IP in transit, and the collector
  uses it in memory for rate limiting only;
- where it goes: a Cloudflare Worker and D1 database at `telemetry.hexokit.com`, operated by the
  project; rows are deleted after 400 days;
- how to turn it off: the Settings row, `rk telemetry disable`, or `telemetry.enabled: false` in
  `~/.config/hexokit/config.yaml`; and that turning it off deletes the install ID;
- how to see your own state: `rk telemetry status`.

The page must be accurate while the gate is still closed: "starts 24 hours after the in-app notice is
first shown" is true before and after the sibling change lands.

### 9. Tests and evidence

- **Go**:
  - classifier table test over real User-Agent strings (Chrome/Edge/Firefox/Safari on
    macOS/Windows/Linux, iPhone Safari, iPad default UA, Android Chrome, ChromeOS, Electron, `curl`,
    empty);
  - **a contract pin**: marshal a representative payload and assert it against § 1 — exact key set,
    the `install_id` and `version` regexes, every enum value the daemon can emit is in the contract's
    enum, body ≤ 2048 bytes with 12 clients;
  - sender against an `httptest` server: each due-condition individually blocks sending (setting off,
    empty URL, dev version, gate closed, gate inside the grace period, retired); debounce coalesces a
    burst; cumulative set on a second ping; 12-per-day cap; each response class from the table;
    midnight rollover with a client still connected; disabling deletes the state file; the ID is not
    minted until the first real send; corrupt state file;
  - settings: `telemetry.enabled` parse/serialize round-trip and the fail-closed parse;
  - CLI: each `status` reason line.
- **Frontend**: the palette toggle; the Settings row appears and flips the key.
- **Playwright e2e** with intent comments: the Settings row and the palette toggle, desktop and
  mobile.
- **PR evidence** (Constitution § PR Evidence): the Settings row and palette toggle are user-visible,
  so a `just demo` recording on desktop and mobile is required. The ping itself has no UI; the PR body
  states how it was validated (the `httptest` suite) and that no real ping can be sent from this
  change because the gate is closed.
- Never point a test at the real collector.
- Run the gates in `fab/project/code-quality.md` § Verification.

### Out of scope

- The in-app notice and opening the gate (`261205-igip-telemetry-notice-announcement`).
- Any dependency on `internal/announce`.
- Installed-PWA detection (`surface: pwa`).
- An env-var opt-out, `DO_NOT_TRACK`, and any constitution amendment.
- Telemetry for other toolkit tools, and making this a shll standard.
- Any change to the collector or its repo.
- A `rk doctor` row.

## Affected Memory

- `run-kit/telemetry`: (new) what is sent and when, the due-conditions, the notice gate seam and its closed default, the state file and lazy/forgotten install ID, client-kind bucketing, response handling, release-only URL stamping, and the pointer to the collector repo and contract
- `run-kit/configuration`: (modify) the `telemetry.enabled` key, its fail-closed parse, and that it has no env form
- `run-kit/architecture/cli`: (modify) the `rk telemetry status|enable|disable` verbs
- `run-kit/architecture/backend-packages`: (modify) the new `internal/telemetry` and `internal/clientkind` packages, `apphome.TelemetryPath()`, and `deviceClass` now sharing the classifier
- `run-kit/build-and-release`: (modify) the `main.telemetryURL` ldflag, stamped in the release workflow only

## Impact

- **Backend**: new `app/backend/internal/telemetry/` and `app/backend/internal/clientkind/`;
  `app/backend/api/state_ws.go` (recorder calls at connect/disconnect);
  `app/backend/api/terminals_ws.go` (`deviceClass` delegates to the shared classifier);
  `app/backend/internal/settings/settings.go` (one registry entry + the `Settings` field);
  `app/backend/internal/apphome/apphome.go` (path helper); `app/backend/cmd/rk/serve.go` (wiring,
  closed gate), `app/backend/cmd/rk/main.go` or `root.go` (the `telemetryURL` var), a new
  `app/backend/cmd/rk/telemetry.go`.
- **Frontend**: `app/frontend/src/lib/palette/` (toggle action); the settings surface picks the key up
  from the registry; e2e and demo specs.
- **Release**: `.github/workflows/release.yml` (one `-X` flag).
- **Docs**: `docs/site/telemetry.md`.
- **Network**: the daemon gains one outbound HTTPS destination, `telemetry.hexokit.com`, in release
  builds once the gate opens. No new dependency.
- **Parallel work**: `261205-w11i-version-announcement-banners` is being built at the same time and
  also touches `router.go`, `serve.go`, `sse.go`/`state_ws.go`, `apphome.go` and `lib/palette/`. The
  edits are additive in different places; expect trivial merge conflicts in registration lists only.

## Open Questions

- None blocking. Installed-PWA detection and a `rk doctor` row are deliberately deferred.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | The daemon sends; an active day is a UTC day with at least one UI client connected | Discussed — user: "ping happens if daemon is on, with active client(s). And daemon can do the ping" and "Active definition — yes, client connected days" | S:95 R:70 A:90 D:90 |
| 2 | Certain | Identity is a random install ID kept in the state home, never in `config.yaml` | Discussed — user: "Identity — yes, random"; the dotfiles-sync reason for the location was stated and not disputed | S:90 R:65 A:85 D:90 |
| 3 | Certain | Opt-out is the `telemetry.enabled` setting only; no env var | Discussed — user: "Lets end env opt out for now, and just do the settings opt out" | S:95 R:80 A:90 D:95 |
| 4 | Certain | The payload, endpoint and response handling follow contract v1 exactly as deployed | The collector is live and its contract was read from the deployed repo on 2026-12-05; the user confirmed its defaults | S:95 R:55 A:95 D:95 |
| 5 | Certain | Client kinds are sent as coarse buckets; the raw User-Agent is never stored, logged or sent | Discussed — user asked for client kind (OS and browser); the bucket-only rule was proposed and accepted | S:85 R:70 A:85 D:85 |
| 6 | Certain | HexoKit only, with a `tool` field for later expansion | Discussed — user: "hexokit only (with tool if we want to expand later)" | S:95 R:85 A:90 D:95 |
| 7 | Certain | Release builds only: the collector URL is an ldflags-stamped variable set in the release workflow, not in `scripts/build.sh` | Discussed — stated as the design ("stamped into release builds via ldflags"); dev and e2e exclusion is required to avoid ID inflation | S:80 R:80 A:85 D:85 |
| 8 | Certain | This repo publishes the contract and privacy statement as a `docs/site` page | Discussed — follows from the user making the collector repo private | S:85 R:85 A:85 D:85 |
| 9 | Confident | Sending is gated on a `NoticeGate` and a 24-hour grace period, and this change wires the gate closed so nothing is sent until the sibling change lands | The grace period was proposed as a default and not objected to; the closed-gate split is what lets this change run in parallel with announcements | S:65 R:80 A:75 D:70 |
| 10 | Confident | A client is a `/ws/state` connection that completed `hello` with a `Mozilla/` User-Agent | Every UI surface opens the state socket; the `Mozilla/` filter keeps scripts and non-browser clients from counting | S:55 R:80 A:80 D:65 |
| 11 | Certain | A client connected across UTC midnight counts for the new day ("connected", not "focused") | Clarified — user chose "Yes, connected counts" when asked on 2026-12-05, accepting that an idle open tab counts each day | S:95 R:75 A:90 D:90 |
| 12 | Confident | Ping on the first client of the day and again only when a new client kind appears, cumulative set, 60 s debounce, max 12 a day, hourly retry while unacknowledged | The first two are the contract's stated intended behaviour; the numeric values are chosen here and are easy to change | S:60 R:85 A:75 D:65 |
| 13 | Certain | The install ID is minted lazily and deleted whenever the setting is observed off | Clarified — user chose "Delete it" when asked on 2026-12-05, accepting a new ID on re-enable | S:90 R:75 A:90 D:90 |
| 14 | Confident | An unparseable `telemetry.enabled` value reads as false (fail closed), unlike `easter_eggs` | A typo in a privacy switch must not leave telemetry on | S:50 R:85 A:80 D:75 |
| 15 | Confident | CLI is `rk telemetry` with `status`, `enable` and `disable` verbs, with `status` printing the reason for the effective state | Proposed in the discussion as the CLI shape and listed among the accepted defaults; modelled on `rk daemon autostart` | S:70 R:80 A:80 D:75 |
| 16 | Certain | `surface: pwa` is not sent in v1 | Listed among the accepted defaults; it is the only client kind that needs a frontend change | S:70 R:90 A:80 D:80 |
| 17 | Confident | The UA logic is shared with the existing `deviceClass` through a small `internal/clientkind` package | code-quality.md forbids duplicating utilities; the package name and exact split are a suggestion | S:45 R:80 A:80 D:60 |
| 18 | Confident | The setting sits in the existing `behavior` category | There is no privacy category and adding one was not discussed | S:35 R:90 A:55 D:50 |
| 19 | Certain | A new state-home file needs no constitution amendment (treated as an rk-managed asset like `vapid.json`) | Clarified — user chose "No amendment" when asked on 2026-12-05 | S:90 R:60 A:90 D:90 |

19 assumptions (12 certain, 7 confident, 0 tentative, 0 unresolved).
