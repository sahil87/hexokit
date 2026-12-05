# Intake: Version announcement banners

**Change**: 261205-w11i-version-announcement-banners
**Created**: 2026-12-05

## Origin

Conversational, from a `/fab-discuss` session on 2026-12-05 about adding usage telemetry. The telemetry
design needs a one-time in-app notice, and the user asked for that to become a reusable mechanism:

> The one-time banner, I've been thinking about it for some time. Can we have some sort of a feature
> where we can manage this on an ongoing bases, where we expose banners on certain version upgrades?
> Because this seems like a nice way to communicate to users.

Decisions reached in that discussion (the user did not object to any; the first four were stated as
defaults and accepted):

- Content ships compiled into the release; nothing is fetched remotely.
- Dismissal is stored per host by the daemon, not per browser in localStorage.
- A fresh install does not get a backlog of old announcements.
- One banner at a time, at most one new entry per release, always dismissible, never modal, with a
  palette entry (Constitution V).
- The telemetry notice will be the first real entry, but it is NOT part of this change.

This is one of three sibling changes drafted together. They are split so that this change and
`261205-xlqa-anonymous-usage-telemetry` can be built in parallel with no shared code:

| Change | Depends on | Ships |
|---|---|---|
| `261205-w11i-version-announcement-banners` (this) | nothing | the mechanism, with an empty registry |
| `261205-xlqa-anonymous-usage-telemetry` | nothing | the sender, dormant behind a closed notice gate |
| `261205-igip-telemetry-notice-announcement` | both merged | the first entry + opens the gate |

## Why

HexoKit has no way to tell a user something once. The only upgrade-time signals are the update chip
(tells you a newer version exists) and the Easter eggs. Anything that needs a sentence — "this release
starts sending anonymous usage pings, here is the switch", "the default layout changed" — has nowhere
to go, so it either goes unsaid or gets a bespoke one-off notice with its own localStorage key
(`hexokit-compose-default-notice`, `hexokit-gui-wm-strip-dismissed`, `hexokit-update-dismissed` are
three of those already).

Without a mechanism, the telemetry notice becomes a fourth bespoke notice, and it has a requirement
the localStorage pattern cannot meet: the **daemon** has to know a person has seen it, because sending
is gated on that. localStorage is per browser origin, so a notice dismissed on the laptop reappears on
the phone and in the desktop shell, and the daemon never learns about any of them.

Why this shape and not the alternatives:

- **Remote-fetched announcements** (a JSON file on hexokit.com) would let us reach users without a
  release, but they open a remote-content channel into the UI, add an outbound fetch, and do nothing
  on offline hosts. Rejected for v1. The one thing compiled-in content cannot do is reach users on old
  versions, and the update chip already covers that.
- **Frontend-only registry with localStorage dismissal** is the existing pattern and is rejected for
  the two reasons above (repeats per device; daemon cannot gate on it).

## What Changes

### 1. The registry — compiled-in, owned by the backend

A new package `app/backend/internal/announce`. The registry is a Go slice literal in that package, so
the daemon computes eligibility in one place and every client (browser, desktop shell, phone) gets the
same answer. The frontend bundle is embedded in the same binary, so registry and UI never skew.

```go
// Kind is the closed set of announcement kinds.
type Kind string

const (
    KindWhatsNew Kind = "whats-new" // shown only to installs that upgraded past Since
    KindMustSee  Kind = "must-see"  // shown to every install, fresh or upgraded, until dismissed
)

func ParseKind(s string) (Kind, error)

type Link struct {
    Label string // button text, e.g. "What is sent"
    Href  string // absolute https URL, or an in-app search-param link such as "?settings=<key>"
}

type Entry struct {
    ID    string // stable slug, ^[a-z0-9-]{1,48}$, never reused
    Since string // the release that introduced it, "MAJOR.MINOR.PATCH"
    Kind  Kind
    Title string // one short line, plain text
    Body  string // one or two sentences, plain text — no HTML, no Markdown
    Links []Link // zero, one or two
}
```

Per `fab/project/code-quality.md`, `Kind` is a named type with constants and a `Parse` function;
switches over it carry `//exhaustive:enforce` where a new kind should force a decision.

**The registry ships empty in this change.** The first entry is added by
`261205-igip-telemetry-notice-announcement`. A registry test asserts: IDs unique and well-formed,
`Since` parses, at most one entry per `Since` value, `Title` ≤ 60 runes, `Body` ≤ 240 runes, at most
two links, every `Href` is either `https://…` or starts with `?`.

### 2. Durable state — one small file in the state home

`<state>/announcements.json`, where `<state>` is `apphome.StateDir()` (`$XDG_STATE_HOME/hexokit/`).
Add `apphome.AnnouncementsPath()` beside `VAPIDPath()`. Write with `fsatomic.WriteFile`, mode `0600`.

```json
{
  "schema": 1,
  "baseline_version": "2.15.0",
  "entries": {
    "telemetry-notice": {
      "first_shown_at": "2026-12-06T10:00:00Z",
      "dismissed_at": "2026-12-06T10:00:40Z"
    }
  }
}
```

- `baseline_version` is recorded once: the running version the first time a daemon with this feature
  starts and finds no file. It is never rewritten afterwards.
- `first_shown_at` is set once, the first time any client reports it rendered the banner.
- `dismissed_at` is set when any client dismisses it.

Constitution II applies:

- **Durable before acknowledged**: the dismiss and shown endpoints write the file before returning 200.
- **External writes win**: every read goes through the file (stat-stamp check or plain re-read; the
  file is tiny). The in-memory copy never overwrites a changed file with a stale value.
- **Corrupt or absent file degrades to a fresh start**: baseline becomes the running version, nothing
  is dismissed, nothing has been shown. That re-shows must-see entries and nothing else, which is the
  safe direction.
- A dev build (`version == "dev"`, or any version that does not parse as `MAJOR.MINOR.PATCH`) records
  no baseline; only must-see entries are eligible in it.

The constitution is not amended for this file: it is treated as an ordinary rk-managed asset like
`vapid.json`, and the memory docs record it.
<!-- clarified: no constitution amendment for the new state-home file — user chose "No amendment" on 2026-12-05 -->

### 3. Eligibility

An entry is **eligible** when it is not dismissed and either:

- its kind is `must-see`, or
- its kind is `whats-new`, the running version parses, a baseline exists, and
  `Since > baseline_version` (semver compare).

So a fresh install at 2.20.0 records baseline 2.20.0 and sees no `whats-new` entry with
`Since <= 2.20.0`; after upgrading to 2.21.0 it sees the 2.21.0 entry. Must-see entries show on every
install regardless of baseline.

**Order**: must-see before whats-new; within a kind, higher `Since` first. The client shows the first
eligible entry only — one banner at a time. Dismissing it reveals the next.

### 4. Delivery — a host-global slot on the state socket

Follow the existing host-global slot pattern in `app/backend/api/sse.go` (`cachedVersionJSON`,
`cachedUpdateAvailableJSON`, replayed by `replayGlobalSlots` right after `hello`). Add a slot of type
`announcements`, replayed on connect and re-broadcast to every state connection whenever the state
file changes through the API, so a dismissal on one device clears the banner on the others live.

Payload — every registry entry that is eligible **or** already dismissed, in display order:

```json
{
  "entries": [
    {
      "id": "telemetry-notice",
      "kind": "must-see",
      "since": "2.15.0",
      "title": "…",
      "body": "…",
      "links": [{ "label": "…", "href": "…" }],
      "dismissed": false
    }
  ]
}
```

Dismissed entries are included so the palette's "show latest" action (below) can re-display one.
With an empty registry the slot carries `{"entries":[]}`.

### 5. API — two POST endpoints (Constitution IX)

Registered in `app/backend/api/router.go`:

| Route | Effect | Responses |
|---|---|---|
| `POST /api/announcements/{id}/shown` | sets `first_shown_at` if unset | 200; 404 if the id is not in the registry |
| `POST /api/announcements/{id}/dismiss` | sets `dismissed_at` if unset (and `first_shown_at` if unset) | 200; 404 if the id is not in the registry |

Both are idempotent. `{id}` is validated against `^[a-z0-9-]{1,48}$` and then against the registry
before anything is written (Constitution I: validate user input). Neither takes a body.

The package also exports, for other backend packages:

```go
// FirstShownAt reports when the entry was first rendered to any client.
func (s *Store) FirstShownAt(id string) (time.Time, bool)
```

This is the seam `261205-igip-telemetry-notice-announcement` uses to gate telemetry. Nothing in this
change calls it outside tests.

### 6. Frontend — one banner strip, all routes

A new component (suggested `app/frontend/src/components/announcement-banner.tsx`) rendered once in the
app shell so it appears on every route (Host `/`, tmux Server, Terminal, Board), directly under the
top bar. `CronStaleBanner` (`app/frontend/src/components/cron-stale-banner.tsx`) is the nearest
existing banner; follow its visual language rather than inventing a new one.

- Reads the `announcements` slot from the state socket (the same context that surfaces `version` and
  `update-available`).
- Shows the first entry with `dismissed: false`. Title, body, up to two link buttons, and a dismiss
  control.
- On first render of an entry it calls `POST …/shown` once (per page load is fine; the endpoint is
  idempotent).
- Dismiss calls `POST …/dismiss`; the banner disappears when the slot rebroadcasts.
- **Never modal**, never steals focus, never covers the terminal: it takes its own row and the layout
  reflows.
- Link `href` handling: an `https://` href opens in a new tab with `rel="noopener noreferrer"`; an
  href beginning with `?` is applied as an in-app search-param navigation (this is how an entry links
  to the settings overlay, which is URL-addressable via `?settings=` per Constitution IV).
- Mobile (375px): the strip must not cause horizontal page scroll; body text wraps; the dismiss and
  link controls meet the `coarse:` touch-target size used elsewhere (36px).
- Monospace and theme tokens like the rest of the UI; respects `prefers-reduced-motion`.
- It adds no route and no settings surface (Constitution IV).

**Palette (Constitution V)** — two actions, registered the way existing actions are
(`app/frontend/src/lib/palette/*.ts`, `use-global-palette-actions.ts`):

| Action | Behaviour | Available when |
|---|---|---|
| `Announcements: Dismiss` | dismisses the banner currently shown | a banner is showing |
| `Announcements: Show latest` | re-displays the highest-`Since` entry in the slot, even if dismissed; dismissing it again just hides it | the slot has at least one entry |

The dismiss control and both link buttons are reachable by keyboard (focusable, Enter/Space).

### 7. Tests and evidence

- **Go** (`internal/announce`): eligibility table (fresh install, upgrade, must-see, dismissed, dev
  build, unparseable version), baseline recorded once and never rewritten, corrupt and absent file,
  dismiss/shown idempotence and durability (file on disk before return), external edit of the file is
  honoured on next read, registry invariants (§ 1). API handler tests for 200/404 and id validation.
- **Frontend unit**: banner renders the first undismissed entry, hides when none, link handling for
  both href forms, palette action availability.
- **Playwright e2e** with the required intent comments (Constitution § Test Intent Comments). The
  registry is empty in this change, so the e2e spec injects an `announcements` slot through the
  existing state-socket mock (`app/frontend/tests/e2e/_state-socket-mock.ts`) and stubs the two POST
  routes with `page.route`. Cover desktop and mobile viewports: banner visible, dismiss via the
  control, dismiss via the palette, show-latest via the palette, no horizontal overflow at 375px.
- **PR evidence** (Constitution § PR Evidence): this is user-visible UI, so a `just demo` recording on
  both desktop and mobile is required, using the same mocked slot. "Before" is the absence of the
  strip.
- Run the gates in `fab/project/code-quality.md` § Verification (`just lint`, backend tests, frontend
  type check, `just test`, `just build`).

### Out of scope

- Any real registry entry (the telemetry notice is `261205-igip-telemetry-notice-announcement`).
- Remote-fetched announcements.
- Migrating the three existing localStorage notices onto this mechanism.
- A CLI verb for announcements.
- Per-entry expiry, scheduling, or targeting by platform.

## Affected Memory

- `run-kit/announcements`: (new) the registry, kinds, eligibility and baseline rule, the state file, the socket slot, the two endpoints, the banner and palette actions, and the "one entry per release" rule
- `run-kit/api-and-sockets`: (modify) the two `POST /api/announcements/…` routes and the `announcements` host-global slot
- `run-kit/architecture/backend-packages`: (modify) the new `internal/announce` package and `apphome.AnnouncementsPath()`
- `run-kit/ui-patterns`: (modify) the announcement strip as the single place for one-time notices, and that new one-off localStorage notices should use it instead

## Impact

- **Backend**: new `app/backend/internal/announce/`; `app/backend/internal/apphome/apphome.go` (path
  helper); `app/backend/api/sse.go` (new cached global slot + replay + rebroadcast);
  `app/backend/api/router.go` and a new handler file; `app/backend/cmd/rk/serve.go` (construct the
  store, pass the running version).
- **Frontend**: new banner component and its test; `app/frontend/src/app.tsx` (mount);
  the session/state context that parses global slots; `app/frontend/src/api/client.ts` (two calls);
  `app/frontend/src/lib/palette/` (two actions); a new e2e spec and a demo spec under
  `app/frontend/tests/`.
- **No new dependency, no new route, no settings key, no env var, no CLI change.**
- **Parallel work**: `261205-xlqa-anonymous-usage-telemetry` is being built at the same time and also
  touches `router.go`, `serve.go`, `sse.go`/`state_ws.go`, `apphome.go` and `lib/palette/`. The edits
  are additive in different places; expect trivial merge conflicts in registration lists only.

## Open Questions

- Should the three existing localStorage notices move onto this mechanism later? (Out of scope here;
  recorded so it is not lost.)

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Content is compiled into the release; nothing is fetched remotely | Discussed — proposed with the remote alternative and its costs; user accepted and said the collector-independent design was fine | S:85 R:75 A:85 D:85 |
| 2 | Certain | Dismissal and first-shown state are stored per host by the daemon in the state home, not in localStorage | Discussed — required so the daemon can gate telemetry on "seen", and so a notice does not repeat per device | S:85 R:70 A:85 D:85 |
| 3 | Certain | Fresh installs get no backlog: `whats-new` entries show only when `Since` is newer than the recorded baseline; `must-see` entries always show | Discussed — stated as the rule, with the telemetry notice as the must-see exception | S:80 R:80 A:85 D:80 |
| 4 | Certain | One banner at a time, at most one entry per release, dismissible, never modal, with palette actions | Discussed — guardrails listed and accepted; palette entry is required by Constitution V | S:85 R:85 A:90 D:85 |
| 5 | Confident | The registry lives in Go and the daemon computes eligibility; the frontend only renders the slot | The discussion said "a typed list in the frontend"; moved to the backend because the daemon owns baseline, dismissal and version, and telemetry needs a backend seam. Frontend is embedded in the same binary so there is no skew | S:55 R:70 A:80 D:70 |
| 6 | Confident | Delivery is a host-global state-socket slot (`announcements`), modelled on `version` / `update-available` | Matches the existing pattern and the "no client polling" rule in code-quality.md; gives live cross-device dismissal for free | S:55 R:75 A:90 D:80 |
| 7 | Confident | Two endpoints, `shown` and `dismiss`, both POST and idempotent; `first_shown_at` is recorded in this change even though only the sibling change reads it | POST per Constitution IX; `shown` is the seam the notice gate needs and is cheap to include here | S:60 R:80 A:85 D:75 |
| 8 | Confident | The registry ships empty and e2e/demo inject entries through the existing state-socket mock | Keeps this change independent of telemetry so the two can run in parallel; `_state-socket-mock.ts` already exists for this kind of injection | S:60 R:85 A:80 D:70 |
| 9 | Confident | Entry content is plain text with up to two links; a link is either `https://` or an in-app `?…` search-param link | Avoids rendering HTML/Markdown from a registry; the settings overlay is already URL-addressable via `?settings=` | S:50 R:80 A:80 D:65 |
| 10 | Confident | "Show latest" re-displays locally without un-dismissing on the daemon | Simplest behaviour that satisfies "a palette entry to reopen the latest"; no restore endpoint needed | S:55 R:90 A:75 D:65 |
| 11 | Certain | A new state-home file needs no constitution amendment (treated as an rk-managed asset like `vapid.json`) | Clarified — user chose "No amendment" when asked on 2026-12-05 | S:90 R:60 A:90 D:90 |
| 12 | Confident | The strip sits directly under the top bar on every route and follows `CronStaleBanner`'s look | Placement and styling were not discussed; this is the least surprising spot and reuses an existing banner's vocabulary | S:35 R:75 A:55 D:45 |

12 assumptions (5 certain, 7 confident, 0 tentative, 0 unresolved).
