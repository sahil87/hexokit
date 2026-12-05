# Intake: Telemetry notice announcement

**Change**: 261205-igip-telemetry-notice-announcement
**Created**: 2026-12-05

## Origin

Conversational, from a `/fab-discuss` session on 2026-12-05 about usage telemetry. The user agreed
that telemetry needs a one-time in-app notice ("Yes, we can probably have a one time banner in the
web-ui announcing this feature") and asked for that to be the first use of a reusable announcements
mechanism.

The work was split into three changes so the two large ones could be built in parallel. Both are now
merged and released:

| Change | PR | State |
|---|---|---|
| `261205-xlqa-anonymous-usage-telemetry` | #1268 | merged, released in v3.26.0 — the sender exists and sends nothing |
| `261205-w11i-version-announcement-banners` | #1274 (+ #1276) | merged — compiled must-see notices and hosted what's-new posts |
| `261205-igip-telemetry-notice-announcement` (this) | — | the notice entry + opens the gate |

**This intake was revised on 2026-12-05 after both siblings merged**, to match what they actually
shipped. The user then asked for this change to be started ("Do you want to start on the third one
here yourself?").

What exists on `main` (verified at commit `59646386`):

- `app/backend/internal/announce/registry.go` — `Registry()` returns an empty `[]Entry`. `Entry` has
  `ID`, `Since`, `Kind`, `Title`, `Body`, `Links`. The only kind is `KindMustSee`. Registry invariants:
  ID `^[a-z0-9-]{1,48}$` (and not `posts`), `Since` a bare `MAJOR.MINOR.PATCH` used **only for
  ordering**, title ≤ 60 code points, body ≤ 240, at most two links, each `https://…` or a `?…`
  search-parameter link.
- `app/backend/internal/announce/store.go` — `NewStore(path, entries)`, `MarkShown`, `Dismiss`, and
  `(*Store).FirstShownAt(id string) (time.Time, bool)`. The store re-reads
  `apphome.AnnouncementsPath()` (`<state home>/announcements.json`) on every call.
- `app/backend/internal/telemetry/status.go` — `type NoticeGate interface { ShownAt() (time.Time, bool) }`,
  `const GracePeriod = 24 * time.Hour`, and `Config{URL, Version, Gate}`.
- `app/backend/cmd/rk/serve.go` — `closedTelemetryNotice` (always "not shown") and
  `daemonTelemetryConfig()`, which returns `telemetry.Config{… Gate: closedTelemetryNotice{}}`.
  **`daemonTelemetryConfig()` is used by both the daemon and the `rk telemetry status` CLI**
  (`cmd/rk/telemetry.go`). The announcements store is created separately, at
  `apiServer.SetAnnouncements(announce.NewStore(path, announce.Registry()))`.
- `docs/site/telemetry.md` — the public page. Existing in-app links to `docs/site` pages use
  `https://hexokit.com/docs/<page>/` (e.g. `https://hexokit.com/docs/notifications/`).
- `docs/memory/run-kit/announcements.md` and `docs/memory/run-kit/telemetry.md` — read both first.

## Why

HexoKit now contains a complete telemetry sender that never sends, and an announcements mechanism
with no compiled notice in it. Telemetry was deliberately left dormant so that no install could send a
ping before a person had been told about it and given time to opt out. This change supplies the
notice and connects the two, which is the moment telemetry becomes real.

Doing it as its own change keeps the consent step reviewable on its own: the exact words users see,
the link to what is sent, the way to turn it off, and the rule that sending starts only after the
notice has been shown.

If this is not done, telemetry stays off forever and the question it was built to answer (how many
installs are actively used, and with which clients) stays unanswered.

## What Changes

### 1. The first compiled notice

Add one entry to `Registry()` in `app/backend/internal/announce/registry.go`, and export a constant
for its ID so the registry and the gate cannot drift apart:

```go
// TelemetryNoticeID is the compiled notice that gates usage telemetry.
const TelemetryNoticeID = "telemetry-notice"

{
    ID:    TelemetryNoticeID,
    Since: "<next release>",
    Kind:  KindMustSee,
    Title: "HexoKit now sends anonymous usage pings",
    Body:  "Once a day while you use it, this install reports its version, platform and the kind of client connected. No names, paths or terminal content. Sending starts 24 hours after this notice first appears.",
    Links: []Link{
        {Label: "What is sent", Href: "https://hexokit.com/docs/telemetry/"},
        {Label: "Settings", Href: "?settings=<address of the telemetry.enabled row>"},
    },
}
```

- **The title and body are approved by the user verbatim** ("Use as drafted", 2026-12-05). Do not
  reword them. If the grace period constant in `internal/telemetry` is ever not 24 hours, the body
  sentence must change to match the constant, not the other way round.
- **`Since`** is used only for ordering, and this is the only entry. Releases are tag-driven (there is
  no `VERSION` file; `scripts/release.sh` computes the next tag and changes no tracked file), so set
  it to the next patch after the newest tag at implementation time
  (`git tag --sort=-v:refname | head -1`; `v3.26.3` when this intake was revised).
- **"What is sent"** follows the existing `https://hexokit.com/docs/<page>/` form for `docs/site`
  pages.
- **"Settings"** is a search-parameter link. `app/frontend/src/lib/settings-address.ts` defines
  `?settings=<tab>[/<section>[/<item>]]`; use the most specific address that lands on the
  `telemetry.enabled` row (Settings → General → Behaviour), built the way that file's destination
  builders produce it. The reader closes and merges the parameter into the current route for `?`
  links, so no reader change is needed.
- The entry must pass the existing registry invariant test.

Because it is `must-see`, every install shows it once — fresh installs and upgrades alike — until it
is dismissed. Existing installs must see it; they are the ones being opted in.

No UI is built in this change. The shipped behaviour already does what is needed: on the first valid
`announcements` slot the reader opens automatically on the newest undismissed compiled notice, reports
`shown` after it renders, and reports `dismiss` when the reader closes
(`docs/memory/run-kit/announcements.md` § Preview and reader). Dismissing the notice does **not** opt
out; the setting is the switch.

### 2. Open the gate

Replace `closedTelemetryNotice` in `app/backend/cmd/rk/serve.go` with a gate backed by the
announcements store:

```go
type announcedTelemetryNotice struct{ store *announce.Store }

func (g announcedTelemetryNotice) ShownAt() (time.Time, bool) {
    return g.store.FirstShownAt(announce.TelemetryNoticeID)
}
```

- `daemonTelemetryConfig()` serves both the daemon and the `rk telemetry status` CLI, which are
  different processes. Both must see the same answer, so the gate has to read the state file, not
  daemon memory. `announce.NewStore(path, announce.Registry())` re-reads the file on each call, so a
  store built inside `daemonTelemetryConfig()` from `apphome.AnnouncementsPath()` works for both.
- **Fail closed.** If the announcements path cannot be resolved, or the store cannot be built, the
  gate reports "not shown" and nothing is sent.
- Remove `closedTelemetryNotice` if nothing else uses it.

The resulting behaviour, end to end:

1. A release build starts. Telemetry is enabled by default but the gate is closed: nothing is sent.
   `rk telemetry status` reads `off — waiting for the in-app notice to be shown`.
2. A client connects. The reader opens on the notice and reports `shown`; the daemon records
   `first_shown_at` durably.
3. For the next 24 hours nothing is sent. Status reads
   `off — notice shown <time>; sending starts <time>`.
4. After 24 hours, on the next active day, the first ping is sent — unless the user turned the
   setting off in the meantime, in which case nothing is ever sent and no install ID is ever created.

An install whose `announcements.json` is lost or corrupt has no `first_shown_at`, so the gate closes
again, the notice shows again, and the 24 hours restart. That is the safe direction and needs no
special handling.

### 3. Docs

- `docs/site/telemetry.md`: adjust only where needed so it describes the notice the way the UI shows
  it (a notice appears first; sending starts 24 hours after it is first shown). No other content
  change.
- Hydrate `docs/memory/run-kit/telemetry.md` and `docs/memory/run-kit/announcements.md`: the registry
  is no longer empty, and the gate is no longer hard-wired closed.

### 4. Tests and evidence

- **Go**:
  - the registry invariant test passes with the new entry; a test that the registry contains exactly
    one entry with `TelemetryNoticeID` and that it is `KindMustSee`;
  - the gate, using the real `announce.Store` against a temp state dir: closed before any mark,
    closed inside the grace period after `MarkShown`, open after it; closed when the state file is
    missing or corrupt; and the CLI status line for each of those states.
- **The notice now appears on every fresh rig.** Every e2e rig starts with a fresh temporary state
  home, so on first load the reader — a focus-trapping modal — will open over the app in **every**
  spec that uses the real state socket. This will break unrelated specs, the control-gallery
  screenshot baselines, the desktop-shell e2e lane and the demo lanes unless handled. Handle it
  **once, in shared test infrastructure**, not per spec — for example by seeding the rig's temporary
  state home with an `announcements.json` that marks `telemetry-notice` dismissed, or by dismissing it
  through `POST /api/announcements/telemetry-notice/dismiss` in a global setup step. Cover all rigs:
  `scripts/test-e2e.sh` / `scripts/e2e-env.sh`, `scripts/demo.sh`, and the desktop lane under
  `app/desktop/tests/`. Do not add a product-code switch that hides the notice for tests
  (Constitution § Test Integrity).
- **Playwright e2e** for the notice itself, with intent comments (Constitution § Test Intent
  Comments), desktop and mobile: the reader opens on the notice with the approved title and body;
  "Settings" lands on the telemetry row in the settings overlay; closing the reader dismisses it and
  it stays gone after a reload. If the shared rig cannot give this spec a daemon with fresh marks,
  drive it through the existing state-socket mock (`app/frontend/tests/e2e/_announcements.ts`) and
  say so in the spec header; the Go tests remain the authority for gate behaviour.
- **PR evidence** (Constitution § PR Evidence): a `just demo` recording on desktop and mobile showing
  the notice in the reader, the "Settings" link, turning telemetry off, and closing the reader.
  "Before" is the base branch with no notice. No desktop-shell recording is required unless the diff
  touches `app/desktop/src/` or a shell-only SPA path.
- **No test may contact the real collector.** Dev and e2e builds have no collector URL, so they
  cannot.
- Run the gates in `fab/project/code-quality.md` § Verification.

### Out of scope

- Any change to the announcements mechanism, the reader, or the telemetry sender beyond the gate
  wiring.
- Any change to the collector, its repo, or the payload contract.
- A hosted what's-new post about telemetry.

## Affected Memory

- `run-kit/telemetry`: (modify) the gate is backed by the `telemetry-notice` compiled notice and reads the announcements state file from both the daemon and the CLI; the end-to-end sequence from first notice to first ping
- `run-kit/announcements`: (modify) the registry's first entry, the exported `TelemetryNoticeID`, and the shared test-infrastructure handling for a must-see notice on fresh rigs
- `run-kit/architecture/testing`: (modify) how e2e and demo rigs start with the telemetry notice already dismissed

## Impact

- `app/backend/internal/announce/registry.go` (one entry, one exported constant) and its tests;
  `app/backend/cmd/rk/serve.go` (gate) and tests for the CLI status line;
  `docs/site/telemetry.md`; e2e/demo rig scripts under `scripts/`, the desktop e2e lane setup, a new
  notice spec and demo spec under `app/frontend/tests/`.
- **Behavioural impact is large even though the diff is small**: after this ships in a release, every
  install shows the notice once and, unless the user opts out, starts sending one ping per active day
  to `telemetry.hexokit.com` 24 hours later.
- Every e2e and demo rig is affected by the notice (see § 4).

## Open Questions

- None. The notice wording was approved by the user on 2026-12-05 ("Use as drafted").

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | The telemetry notice is the first compiled notice and telemetry does not send until it has been shown | Discussed — user agreed to a one-time notice and asked for it to be the first use of the announcements mechanism | S:90 R:70 A:85 D:90 |
| 2 | Certain | The exact title and body text in § 1 | Clarified — user chose "Use as drafted" when shown the wording on 2026-12-05 | S:90 R:85 A:90 D:90 |
| 3 | Certain | The entry is `must-see` | It is the only kind the shipped registry has, and existing installs are the ones being opted in | S:85 R:75 A:95 D:95 |
| 4 | Certain | The gate reads `Store.FirstShownAt` for the notice ID from the state file, in both the daemon and the CLI | `daemonTelemetryConfig()` is shared by both processes on `main`, and the store re-reads the file on every call | S:80 R:80 A:95 D:85 |
| 5 | Confident | Sending starts 24 hours after the notice is first shown; closing it is not required and does not opt out | The grace period was proposed in the discussion, not objected to, shipped as `GracePeriod`, and is stated in the approved body text | S:75 R:75 A:85 D:80 |
| 6 | Confident | Two links: `https://hexokit.com/docs/telemetry/` and a `?settings=` address for the telemetry row | The URL follows the form existing in-app links use for `docs/site` pages; the settings address format is defined in `lib/settings-address.ts` | S:60 R:90 A:85 D:75 |
| 7 | Confident | `Since` is the next patch after the newest tag at implementation time | It only affects ordering and this is the only entry; releases are tag-driven so no exact value can be known in advance | S:55 R:90 A:80 D:70 |
| 8 | Confident | Test rigs start with the notice already dismissed, done once in shared test infrastructure and never through a product-code switch | A focus-trapping reader on every fresh rig would break unrelated specs; Constitution § Test Integrity forbids changing product code for tests | S:60 R:80 A:80 D:65 |

8 assumptions (4 certain, 4 confident, 0 tentative, 0 unresolved).
