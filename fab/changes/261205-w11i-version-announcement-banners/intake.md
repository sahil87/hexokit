# Intake: Version announcement banners

**Change**: 261205-w11i-version-announcement-banners
**Created**: 2026-12-05

## Origin

Conversational. First drafted from a `/fab-discuss` session on 2026-12-05 about usage telemetry, where
the user asked for the one-time telemetry notice to become a reusable mechanism:

> The one-time banner, I've been thinking about it for some time. Can we have some sort of a feature
> where we can manage this on an ongoing bases, where we expose banners on certain version upgrades?
> Because this seems like a nice way to communicate to users.

That first intake described a one-line notice tied to a release, compiled into the binary. A second
`/fab-discuss` session the same day redesigned it. The user's asks, in order:

> 1) Copy of the banners. They need to be funny, self-deprecating and provide a summary of changes
> (sometimes across the shll toolkit instead of just hexokit). There will also be assets
> (images/videos/animations) on these banners. Which means a manual review process.
> 2) Where will they be stored - because we'll need to iterate on it
> 3) Future banners - many times I will create the next "n" banners that in fact talk about features
> which have long existed but no one knows about [...] so the feed looks busy at all times
> 4) Ability to look at these banners on demand. From somewhere in Help > ..... And below the banners
> < , > signs that allow you to see historical banners.

Decisions the user then made, in their words or by accepting a stated recommendation:

- "lets link this only to "minor" releases, not patch releases."
- "Why not a larger banner - like our older settings page. Which could open when you click on Read on
  the corner card option you provided OR directly open if needed."
- "Can banners be just a simple html page we design" — yes.
- Posts are hosted, not compiled in: "What if we include videos / images etc. The binary size keeps
  increasing."
- Hosting moved from the separate site repo to this one: "What if... we keep the release notes on a
  github page from the hexokit repo itself?" The recommendation given was a folder on `main` with a
  tight size limit per post; the user answered "Ok, go ahead". For the address the user chose a
  subdomain: "lets do it right now - releases.hexokit.com".
- Posts live at the root of that subdomain, a post is at most 1 MB, and Settings gets an off switch
  for the what's-new card. The user chose each of these, and confirmed the remaining proposed details
  as a group, when asked on 2026-12-05 (see Assumptions).
- "Make it two changes - first app side, then publish side." This change is the app side.
- The telemetry notice stays inside the app as plain text ("1 ok").
- "rest of your recommendations stand": start with four banner styles; only a must-see notice opens
  the large banner by itself; the small form is a corner card on desktop and a one-line ticker on a
  phone.

Three design studies were written during the discussion and are the visual reference for this change.
Open them in a browser. Where a study disagrees with this intake (the studies still speak of
hexokit.com hosting, and the first one of dates), this intake is right.

| Study | What it settles |
|---|---|
| `docs/wiki/announcement-feed-studies.html` | the first redesign; mostly superseded |
| `docs/wiki/announcement-banner-looks.html` | the corner card and the ticker (looks 5 and 1) |
| `docs/wiki/announcement-banner-content.html` | the large banner, its `‹ ›` pager, and seven example posts, three of which become templates in the publishing change |

Sibling changes, all in this repo:

| Change | Depends on | Ships |
|---|---|---|
| `261205-w11i-version-announcement-banners` (this) | nothing | the in-app mechanism: notice registry, read marks, corner card, large banner, Help entry |
| `261205-z23y-whats-new-posts-publishing` | this merged | the posts folder, shared styles, three templates, post checks, the list generator, the Pages workflow, the release reminder, the draft preview |
| `261205-xlqa-anonymous-usage-telemetry` | nothing | the sender, dormant behind a closed notice gate |
| `261205-igip-telemetry-notice-announcement` | this and xlqa merged | the first notice entry + opens the gate |

`261205-igip-telemetry-notice-announcement` was written against the first intake. The Go types it
names (`KindMustSee`, `(*Store).FirstShownAt`, title ≤ 60 runes, body ≤ 240 runes, two links) are kept
here unchanged. What changed for it is presentation: a must-see notice now opens the large banner on
page load instead of adding a strip under the top bar, so igip's e2e setup section needs a refresh
before it is built.

Until the publishing change has run once, `https://releases.hexokit.com/index.json` does not exist
and the app shows no post. That is the designed failure path, so this change can ship first.

A draft change in the `hexokit-site` repo (`261205-10nx-whats-new-banner-pages`) was written when the
plan was to host on hexokit.com. It was withdrawn when hosting moved here.

## Why

HexoKit has no way to tell a user something once. The only upgrade-time signals are the update chip
and the Easter eggs. Anything that needs a sentence has nowhere to go, so it goes unsaid or gets a
bespoke notice with its own localStorage key (`hexokit-compose-default-notice`,
`hexokit-gui-wm-strip-dismissed`, `hexokit-update-dismissed` are three of those already). Features
ship and nobody finds them.

Two different needs sit under "banner", and they pull in opposite directions:

- **A must-see notice** (the telemetry notice is the first). The daemon gates sending on the notice
  having been shown, so "shown" has to be reliable, per host, and work with no internet. That means
  compiled in, plain text, state held by the daemon.
- **A what's-new post** per minor release: funny copy, a summary across the toolkit, images, video or
  animation, written and revised by hand. That wants to be editable without a release and must not
  grow the binary.

So this change builds two lanes behind one small UI.

Why this shape and not the alternatives considered:

- **Everything compiled in** (the first intake). Rejected by the user for posts: media would grow the
  binary with every release, and a wording fix would need a release.
- **Everything hosted.** Rejected for must-see notices: an iframe that failed to load has shown
  nothing, and a notice about network requests should not begin with one.
- **Posts hosted from the `hexokit-site` repo on hexokit.com.** Worked through and then dropped. It
  needed a contract document in another repo, nothing reminded anyone to write a post when a minor
  shipped, and a draft could not be previewed inside the app. Hosting from this repo removes all
  three: the post is reviewed in the same pull request as the feature, the release script can check
  for it, and a dev build can load posts from the checkout.
- **Posts written here and copied to hexokit.com by the site's daily sync.** Rejected: the sync only
  handles Markdown, it would copy the media into the site repo anyway, and a fix would take up to a
  day to appear.
- **One post per release.** The repo has 505 release tags and ships several patch releases a day, so
  a per-release banner is noise. Minors come 8 to 28 days apart (3.20 on Sep 16 through 3.25 on Dec 3).
- **A tall banner in the page flow.** Measured in the looks study: it takes about 10 terminal rows on
  desktop and most of a phone screen.

The cost of hosting here, accepted by the user: media is committed to the product repo and is checked
out in every worktree. The publishing change limits a post to 1 MB for that reason.

## What Changes

### 1. Lane A — must-see notices, compiled in (`app/backend/internal/announce`)

A new package. The registry is a Go slice literal, so the daemon decides eligibility in one place and
every client gets the same answer.

```go
// Kind is the closed set of compiled-in announcement kinds.
type Kind string

const (
    KindMustSee Kind = "must-see" // shown to every install until dismissed
)

func ParseKind(s string) (Kind, error)

type Link struct {
    Label string // button text, e.g. "What is sent"
    Href  string // absolute https URL, or an in-app search-param link such as "?settings=<key>"
}

type Entry struct {
    ID    string // stable slug, ^[a-z0-9-]{1,48}$, never reused; must not be "posts"
    Since string // the release that introduced it, "MAJOR.MINOR.PATCH"; used for ordering only
    Kind  Kind
    Title string // one short line, plain text
    Body  string // one or two sentences, plain text — no HTML, no Markdown
    Links []Link // zero, one or two
}
```

`Kind` stays a named type with a `Parse` function per `fab/project/code-quality.md`, even with one
value, because the sibling change igip names `KindMustSee` and a second kind may follow.

**The registry ships empty.** A registry test asserts: IDs unique and well-formed, `Since` parses,
`Title` ≤ 60 runes, `Body` ≤ 240 runes, at most two links, every `Href` is `https://…` or starts
with `?`.

A notice is **eligible** when it is not dismissed. Order: higher `Since` first. Nothing in this lane
depends on a baseline version; the first intake's `whats-new` kind and `baseline_version` are gone.

### 2. Durable state — one file in the state home

`<state>/announcements.json`, where `<state>` is `apphome.StateDir()`. Add
`apphome.AnnouncementsPath()` beside `VAPIDPath()`. Write with `fsatomic.WriteFile`, mode `0600`.

```json
{
  "schema": 1,
  "entries": {
    "telemetry-notice": {
      "first_shown_at": "2026-12-20T10:00:00Z",
      "dismissed_at": "2026-12-20T10:00:40Z"
    }
  },
  "posts": {
    "3.26": { "read_at": "2026-12-21T09:12:00Z" }
  }
}
```

- `entries` holds lane A state. `first_shown_at` is set once, the first time any client reports it
  rendered the notice. `dismissed_at` is set when any client dismisses it.
- `posts` holds lane B read marks, keyed by post id (§ 5). Keep at most the 64 newest marks; drop the
  oldest beyond that.

Constitution II applies: the endpoints write the file before returning 200; every read goes through
the file so an external edit wins; a corrupt or absent file degrades to a fresh start (nothing
dismissed, nothing read), which re-shows notices and the current post and nothing worse. The
constitution is not amended; the file is an rk-managed asset like `vapid.json`.
<!-- clarified: no constitution amendment for the new state-home file — user chose "No amendment" on 2026-12-05 -->

### 3. Delivery — a host-global slot, three endpoints, one setting

**Slot.** Follow the host-global slot pattern in `app/backend/api/sse.go` (`cachedVersionJSON`,
`cachedUpdateAvailableJSON`, replayed by `replayGlobalSlots`). Add a slot of type `announcements`,
replayed on connect and re-broadcast whenever the state file changes through the API or the setting
changes, so a dismissal on one device clears it on the others.

```json
{
  "minor": "3.26",
  "whats_new": true,
  "entries": [
    {
      "id": "telemetry-notice", "kind": "must-see", "since": "3.26.0",
      "title": "…", "body": "…",
      "links": [{ "label": "…", "href": "…" }],
      "dismissed": false
    }
  ],
  "posts_read": ["3.25", "3.26"]
}
```

- `minor` is `MAJOR.MINOR` of the running version, or `""` when the version does not parse (a dev
  build).
- `whats_new` mirrors the setting below.
- `entries` carries every registry entry, dismissed or not, in display order. Dismissed ones are
  included so the large banner's pager can show them again.
- With an empty registry and no marks the slot is
  `{"minor":"…","whats_new":true,"entries":[],"posts_read":[]}`.

**Endpoints** (all `POST`, Constitution IX; registered in `app/backend/api/router.go`; none takes a
body; all idempotent):

| Route | Effect | Responses |
|---|---|---|
| `POST /api/announcements/{id}/shown` | sets `first_shown_at` if unset | 200; 404 if the id is not in the registry |
| `POST /api/announcements/{id}/dismiss` | sets `dismissed_at` if unset (and `first_shown_at` if unset) | 200; 404 if the id is not in the registry |
| `POST /api/announcements/posts/{id}/read` | sets `posts[id].read_at` if unset | 200; 400 if the id is malformed |

`{id}` for the first two is validated against `^[a-z0-9-]{1,48}$` and then against the registry.
`{id}` for the third is a post id, validated with the post-id function in § 5. The
daemon cannot check that a post is published, since it never fetches the list; the format check and
the 64-mark cap bound what a caller can store (Constitution I).

The package exports, for other backend packages:

```go
// FirstShownAt reports when the entry was first rendered to any client.
func (s *Store) FirstShownAt(id string) (time.Time, bool)
```

This is the seam igip uses to gate telemetry. Nothing in this change calls it outside tests.

**Setting.** One key in the `internal/settings` registry: `announcements.whats_new`, boolean, default
`true`, label "Show what's-new banners (loaded from GitHub Pages)". When off, the app makes no list
request on page load and shows no corner card or ticker for posts. Must-see notices ignore it, and
Help → What's new still works on demand. The user chose to add this switch. It appears on the existing settings surface through the
registry; no new surface is added (Constitution IV).

### 4. Lane B — posts published from this repo with GitHub Pages

The app carries no post content. Posts live in this repo under `docs/whats-new/` and are published
with GitHub Pages by the sibling change `261205-z23y-whats-new-posts-publishing`, at the root of
`releases.hexokit.com`:

```
https://releases.hexokit.com/                 the archive page
https://releases.hexokit.com/index.json       the list
https://releases.hexokit.com/3.26/            one post
https://releases.hexokit.com/3.26/thumb.webp
```

The owner set this up on 2026-12-05 and it was checked the same day: `releases.hexokit.com` is a
`CNAME` to `sahil87.github.io`; the repository's Pages source is "GitHub Actions" with that custom
domain; the address answers over HTTPS with a 404 because nothing is published yet. GitHub Pages sends
`access-control-allow-origin: *` and no `X-Frame-Options` (observed on hexokit.com, which is also
GitHub Pages), so the browser can fetch the list cross-origin and frame a post.

The base address is one frontend constant, `WHATS_NEW_BASE`, defaulting to the address above and
overridable at build time with the Vite variable `VITE_WHATS_NEW_BASE` (the publishing change's
draft preview uses it; production builds use the default). Every other address is derived from it: the list is
`<base>index.json`, a post is `<base><id>/`, a thumbnail is `<base><id>/thumb.webp`.

**The list** is a static file, newest first. It carries no addresses:

```json
{
  "schema": 1,
  "generated_at": "2026-12-20T10:00:00Z",
  "posts": [
    {
      "id": "3.26",
      "title": "Three tools changed. One of them on purpose.",
      "teaser": "A roundup across hexokit, fab-kit and gig.",
      "thumb": true
    }
  ]
}
```

**The browser fetches the list, not the daemon.** The content is consumed by the browser, and a daemon
on a private network may have no internet while the viewer's laptop or phone does.

Client rules:

- **When to fetch on page load:** only when the slot has `whats_new: true` and a non-empty `minor`.
  At most one request per browser per 24 hours for a given `minor`; the last good list is cached in
  localStorage (per-viewer state, Constitution IV) and reused in between. A dev build (`minor: ""`)
  never fetches on load. This is one fetch, not polling.
- **Validation.** `schema` must be `1`, otherwise treat the list as empty. Drop any post whose `id`
  fails the id pattern in § 5. Truncate `title` to 80 characters and `teaser` to 160. Render both as
  text, never as HTML. Ignore unknown fields.
- **Which post is surfaced:** the newest post whose minor (the id without its suffix) equals the
  slot's `minor` and whose `id` is not in `posts_read`. One post at a time. Posts for other minors are
  never surfaced by themselves.
- **Failure:** a network error, a non-200, a timeout (5 s) or an invalid body all mean "no post".
  Nothing is shown and nothing is reported to the user.
- **Order with lane A:** while any must-see notice is undismissed, no post is surfaced.

### 5. What the app and a post page agree on

The publishing change owns the pages. This change owns the app's half of four small agreements, and
is where they are defined:

- **Post id.** `^[0-9]{1,3}\.[0-9]{1,4}(-[a-z0-9]{1,16})?$`: a minor version, optionally with a short
  suffix (`3.26`, `3.26-b`). The **minor** is the part before any suffix. The suffix leaves room for a
  second post on the same minor later. One exported Go function in `internal/announce` parses and
  validates a post id; the endpoint in § 3 uses it and the publishing change's checks will too. The
  frontend has the same pattern for list validation.
- **The list format** in § 4.
- **Theme.** The app appends its current colours to a post's address as a hash:
  `#mode=dark&bg=0f1115&fg=d7dae0&muted=7d8490&line=2a2e37&accent=5fd38d` (hex without `#`, read from
  the app's theme tokens when the banner opens). The page applies them.
- **Keys.** A framed page may send
  `{ source: "hexokit-whats-new", type: "key", key: "Escape" | "ArrowLeft" | "ArrowRight" }` to its
  parent. The app accepts nothing else from the frame (§ 7).

### 6. The small form — corner card on desktop, ticker on a phone

Reference: looks 5 and 1 in `docs/wiki/announcement-banner-looks.html`, and the closed state of the
mock in `docs/wiki/announcement-banner-content.html`.

**Corner card** (desktop; use the shared `isMobileViewport()` rule to decide):

- Floats at the bottom right of the app's main area, 12 px from each edge, about 288 px wide. It
  sits above the terminal and below dialogs, the palette, menus and flyouts.
- Header: "What's new", a chip with the post's minor, and a dismiss `×`.
- The thumbnail when the list says `thumb: true` (16:9, lazy-loaded, `alt` = the title).
- Title (two lines at most), teaser (two lines at most).
- One button: **Read**, which opens the large banner on this post.
- It never takes focus when it appears. It is not modal.
- It adds no route and no settings surface.

This reverses the first intake's "never covers the terminal" rule for the card's own footprint
(about 290 × 300 px in the study). The user chose it knowing that.

**Ticker** (phone): one row in the page flow under the top bar with the minor chip, the title
truncated with an ellipsis, Read and `×`. No teaser. Read and `×` meet the 36 px `coarse:` target.
It must not cause horizontal page scroll at 375 px.

**In the desktop shell**, a native web-tile guest (`WebContentsView`) is composited above the SPA's
DOM, so a floating card over a guest would be hidden. The card is not modal-class and must not
register overlay presence (that would hide the guest for as long as the card is up). Toasts solved
the same problem by anchoring off the stage (`docs/memory/run-kit/ui/dialogs-and-state.md` § Overlay
Presence and § Error toast system). So: when the current layout shows a native web-tile guest, use
the ticker instead of the card. The ticker sits in the page flow, off the stage.

The card also has to clear the toast stack, which anchors `fixed bottom-1 right-2` over the status
bar's right end: the card's bottom edge stays above the status bar.

**A must-see notice in the small form.** A notice normally opens the large banner on page load
(§ 7). If one becomes eligible while a page is already open, it shows in the small form instead, with
a yellow edge, its title as the title, Read and `×`. `×` dismisses it.

**Dismiss and read.** `×` on a post calls `POST …/posts/{id}/read`; `×` on a notice calls
`POST …/{id}/dismiss`. The small form disappears when the slot rebroadcasts.

### 7. The large banner

Reference: the open state of the mock in `docs/wiki/announcement-banner-content.html`.

A dialog built on the existing `Dialog` (`app/frontend/src/components/dialog.tsx`), which already
provides the scrim, the centered card, the bottom sheet on small screens, and overlay-presence
registration (so native web-tile guests step aside while it is open). It needs a wider size than
today's, about 720 px.

- **Header:** "What's new", the minor chip, a close `×`.
- **Body, post:** an iframe, full width, 420 px tall on desktop; on a phone it fills the sheet with a
  360 px minimum.
  - `sandbox="allow-scripts allow-popups allow-popups-to-escape-sandbox"` with **no**
    `allow-same-origin`, `referrerpolicy="no-referrer"`, a `title` attribute.
  - `src` is `<base><id>/` plus the theme hash described in § 5, read from the app's theme tokens at
    open time.
  - The only message accepted from the frame is
    `{ source: "hexokit-whats-new", type: "key", key: "Escape" | "ArrowLeft" | "ArrowRight" }`, and
    only when `event.source` is this iframe's window. It maps to close, older, newer. This keeps the
    banner keyboard-operable when focus is inside the frame (Constitution V). Everything else from
    the frame is ignored.
- **Body, must-see notice:** native. Title, body, up to two link buttons, a yellow top edge, no
  motion. Link handling: an `https://` href opens in a new tab with `rel="noopener noreferrer"`; an
  href beginning with `?` is applied as an in-app search-param navigation (this is how a notice links
  to the settings overlay via `?settings=`).
- **Footer:** `‹` older, position pips, "N of M", `›` newer. `‹` and `›` are native buttons. Left and
  Right arrow keys do the same; Escape closes.
- **What the pager walks:** every listed post whose minor is not newer than the running `minor`, plus
  every registry entry (dismissed or not), merged in version order, oldest to newest. A dev build
  shows every listed post. Paging does not change any read mark.

**How it opens:**

| Trigger | Opens on | Side effect |
|---|---|---|
| **Read** on the small form | that post or notice | post: `POST …/posts/{id}/read`; notice: `POST …/{id}/shown` |
| **Help → What's new** (§ 8) | the newest item | refetches the list |
| **Page load with an undismissed must-see notice** | that notice | `POST …/{id}/shown` once it has rendered |

Only a must-see notice opens the banner by itself, and only on page load, never in the middle of a
session, because an opening dialog takes the keyboard away from the terminal. A post never opens by
itself.

**Closing** a notice that was opened by page load, or from its small form, calls
`POST …/{id}/dismiss`. Closing a post changes nothing further (it was marked read on open).

**When the list cannot be fetched** and the banner was opened from Help: show the registry entries if
there are any, and a one-line message "Could not load what's new" with a link that opens the archive
page (`<base>`) in a new tab.

### 8. Help entry and palette (Constitution V)

- **Top-bar overflow menu, App section** (`app/frontend/src/components/top-bar-overflow-menu.tsx`): a
  **What's new** row beside Help and Help topics, with a count when a post or notice is unread.
- **Palette**, registered the way existing actions are (`app/frontend/src/lib/palette/*.ts`,
  `use-global-palette-actions.ts`):

| Action | Behaviour | Available when |
|---|---|---|
| `Help: What's new` | opens the large banner on the newest item | always |
| `Announcements: Dismiss` | dismisses the small form currently shown | a small form is showing |
| `Announcements: Older post` | pager `‹` | the large banner is open and an older item exists |
| `Announcements: Newer post` | pager `›` | the large banner is open and a newer item exists |

### 9. Tests and evidence

- **Go** (`internal/announce`): notice eligibility and order; dismiss, shown and read idempotence and
  durability (file on disk before return); the 64-mark cap; corrupt and absent file; an external edit
  honoured on the next read; registry invariants (§ 1); post-id parsing. API handler tests for
  200/404/400 and id validation on all three routes. The slot's `minor` for a release version and for
  a dev build, and `whats_new` following the setting.
- **Frontend unit:** list validation (each rule in § 4, truncation, unknown schema); post selection by
  minor and read marks; the 24-hour fetch rule; notice-before-post ordering; small-form choice (card,
  ticker, shell fallback); pager contents and order; the frame message filter; the theme hash; link
  handling for both href forms; palette action availability.
- **Playwright e2e** with the required intent comments (Constitution § Test Intent Comments). The
  registry is empty and the rig is a dev build, so the spec injects an `announcements` slot through
  `app/frontend/tests/e2e/_state-socket-mock.ts`, and uses `page.route` to stub the three POST routes,
  the list and one post page. **No test may reach the real published site**; the user confirmed this.
  Cover desktop and mobile: card visible, Read opens the banner, pager, dismiss by control and by
  palette, Help → What's new, the must-see open-on-load path with a mocked entry, list failure, no
  horizontal overflow at 375 px.
- **PR evidence** (Constitution § PR Evidence): a `just demo` recording on desktop and mobile using
  the same mocks. "Before" is the absence of the card. If apply touches `app/desktop/src/` or a
  shell-only SPA path (the native web-tile fallback in § 6 may), a shell recording is required as well.
- Run the gates in `fab/project/code-quality.md` § Verification.

### Out of scope

- The publishing side: the posts folder, shared styles and script, templates, post checks, the list
  generator, the Pages workflow, the release reminder and the draft preview
  (`261205-z23y-whats-new-posts-publishing`).
- Any real notice (the telemetry notice is igip) and any real post.
- Telling an older version about a newer minor's post.
- More than one surfaced post per minor, though ids allow a suffix for it later.
- Retiring a card after some days; it stays until dismissed.
- A native Help menu in the desktop shell.
- Migrating the three existing localStorage notices onto this mechanism.
- A CLI verb for announcements.

## Affected Memory

- `run-kit/announcements`: (new) the two lanes, the notice registry and its limits, the state file, the slot, the three endpoints, the post id, the list format and client validation, the theme hash and key message, the small forms, the large banner, and the "one post per minor" rule
- `run-kit/api-and-sockets`: (modify) the three `POST /api/announcements/…` routes and the `announcements` host-global slot
- `run-kit/architecture/backend-packages`: (modify) the new `internal/announce` package and `apphome.AnnouncementsPath()`
- `run-kit/configuration`: (modify) the `announcements.whats_new` setting
- `run-kit/ui/updates-and-notifications`: (modify) the corner card, ticker and large banner as the single place for one-time notices, and that new one-off localStorage notices should use it instead
- `run-kit/ui/keyboard-and-palette`: (modify) the four palette actions
- `run-kit/ui/top-bar`: (modify) the What's new row in the overflow menu's App section

## Impact

- **Backend**: new `app/backend/internal/announce/` (registry, store, post-id function);
  `app/backend/internal/apphome/apphome.go` (path helper); `app/backend/internal/settings/` (one key);
  `app/backend/api/sse.go` (new cached global slot, replay, rebroadcast); `app/backend/api/router.go`
  and a new handler file; `app/backend/cmd/rk/serve.go` (construct the store, pass the running
  version).
- **Frontend**: new corner-card, ticker and large-banner components with tests;
  `app/frontend/src/components/dialog.tsx` (a wider size); `app/frontend/src/app.tsx` (mount); the
  session/state context that parses global slots; `app/frontend/src/api/client.ts` (three calls); a
  small module for the list (base address, fetch, validate, cache); `top-bar-overflow-menu.tsx` (one
  row); `app/frontend/src/lib/palette/` (four actions); a new e2e spec and a demo spec under
  `app/frontend/tests/`.
- **New outbound request**: the browser fetches the list from `releases.hexokit.com` (at most daily)
  and loads a post page in an iframe when the user opens one. Both are off when the setting is off.
- **No new dependency, no new app route, no env var at runtime, no `rk` CLI change.**
- **Parallel work**: `261205-xlqa-anonymous-usage-telemetry` also touches `router.go`, `serve.go`,
  `sse.go`/`state_ws.go`, `apphome.go` and `lib/palette/`. The edits are additive in different
  places; expect small conflicts in registration lists only.
- **Also in this branch**: the three design studies under `docs/wiki/`, their rows in
  `docs/specs/index.md`, and the intake of the publishing change.

## Open Questions

- Should the three existing localStorage notices move onto this mechanism later?
- Confirm during apply that a plain `<iframe>` to `releases.hexokit.com` loads inside the Electron
  shell's SPA. Nothing found blocks it (see assumption 20), but no existing surface frames an outside
  origin there: Help topics load outside pages through the native web-tile guest.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | What's-new posts are hosted, not compiled in, and shown in an iframe | Discussed — user chose hosting because media would keep growing the binary | S:95 R:60 A:85 D:90 |
| 2 | Certain | Posts are published with GitHub Pages from this repo at the root of `https://releases.hexokit.com/`; the base address is one constant | Clarified — user confirmed on 2026-12-05 — user proposed hosting from this repo, named the subdomain, set up DNS and Pages, and chose the root over a `/whats-new/` path | S:95 R:60 A:90 D:95 |
| 3 | Certain | A must-see notice (the telemetry notice) stays compiled in as plain text with daemon-held state | Discussed — user answered "ok" to keeping it in the app so "shown" is reliable for the telemetry gate | S:90 R:65 A:90 D:90 |
| 4 | Certain | One post per minor release; patch releases never surface a post | Discussed — user: "link this only to minor releases, not patch releases" | S:95 R:75 A:90 D:90 |
| 5 | Certain | A large banner the size of the old settings dialog, opened by Read on the small form or directly, with `‹ ›` history | Discussed — user asked for exactly this | S:90 R:70 A:85 D:85 |
| 6 | Certain | The small form is a corner card on desktop and a one-line ticker on a phone | Discussed — recommended, and the user said the recommendations stand; it reverses "never covers the terminal" for the card's footprint | S:85 R:75 A:80 D:85 |
| 7 | Certain | Only a must-see notice opens the large banner by itself, and only on page load | Discussed — recommended and accepted; an opening dialog takes the keyboard from the terminal | S:85 R:80 A:85 D:85 |
| 8 | Certain | Read state is stored per host by the daemon, not in localStorage | Carried from the first intake, where it was discussed and accepted; the telemetry gate needs it | S:85 R:70 A:85 D:85 |
| 9 | Certain | The new state-home file needs no constitution amendment | Clarified — user chose "No amendment" on 2026-12-05 | S:90 R:60 A:90 D:90 |
| 10 | Certain | A setting `announcements.whats_new`, default on, turns off the page-load request and the post card; must-see notices ignore it | Clarified — user confirmed on 2026-12-05 — chose "Yes, add it" | S:95 R:80 A:90 D:95 |
| 11 | Certain | The browser, not the daemon, fetches the list, at most once per 24 hours per minor, cached in localStorage; Help → What's new always refetches | Clarified — user confirmed on 2026-12-05 | S:90 R:80 A:90 D:90 |
| 12 | Certain | An install is not shown posts for a newer minor; the pager walks listed posts up to the running minor plus all registry entries, oldest to newest | Clarified — user confirmed on 2026-12-05 ("an install on 3.26 is not shown posts for 3.27") | S:90 R:85 A:85 D:90 |
| 13 | Certain | The corner card has Read and `×` only; `‹ ›` live in the large banner | Clarified — user confirmed on 2026-12-05 | S:90 R:90 A:90 D:90 |
| 14 | Certain | Opening a post marks it read; `×` on the small form marks it read; closing a notice dismisses it | Clarified — user confirmed on 2026-12-05 | S:90 R:85 A:90 D:90 |
| 15 | Certain | In the desktop shell, when a native web-tile guest is on screen the ticker is used instead of the card, and the card never registers overlay presence | Clarified — user confirmed on 2026-12-05; the documented toast decision is the precedent | S:90 R:70 A:85 D:90 |
| 16 | Certain | The post iframe is sandboxed without `allow-same-origin`; the theme goes in the address hash; the only accepted message is a forwarded Escape or arrow key | Clarified — user confirmed on 2026-12-05 | S:90 R:75 A:85 D:90 |
| 17 | Certain | The registry ships empty; e2e and the demo inject a slot and stub the published site with `page.route`; no test reaches the live site | Clarified — user confirmed on 2026-12-05 | S:90 R:85 A:85 D:90 |
| 18 | Confident | The list is `index.json` with `id`, `title`, `teaser`, `thumb` and no addresses; every address is derived from the base | Fewer fields to validate and nothing remote can point the iframe elsewhere; proposed, not put to the user | S:55 R:70 A:80 D:70 |
| 19 | Confident | A post id is a minor with an optional short suffix; the read endpoint checks the format only and keeps the 64 newest marks | The daemon never fetches the list, so it cannot check existence; the pattern and the cap were proposed, not put to the user | S:50 R:75 A:80 D:65 |
| 20 | Confident | A plain iframe to `releases.hexokit.com` loads in the Electron shell's SPA with no shell change | Checked 2026-12-05: `app/desktop/src/main.ts` has no `will-frame-navigate`, `webRequest` or CSP handler, and its `will-navigate` guard covers main-frame navigation only; not run, so apply confirms it | S:40 R:70 A:75 D:70 |
| 21 | Confident | The base address can be overridden at build time with `VITE_WHATS_NEW_BASE` | Needed by the publishing change's draft preview, which the user confirmed; the variable itself was not discussed | S:50 R:85 A:75 D:65 |
| 22 | Confident | `Kind` is kept as a one-value named type and the entry limits stay at 60/240/2 links | The sibling change igip is written against these names and limits | S:60 R:80 A:85 D:75 |

22 assumptions (17 certain, 5 confident, 0 tentative, 0 unresolved).
