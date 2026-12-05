---
type: memory
description: "Compiled notices, including the must-see telemetry notice, and hosted What's new posts. Covers the registry, durable marks, state socket and POST routes, post validation, the generated feed and archive, browser caching, and the reader's iframe contract."
---
# Announcements

## Compiled notices

`app/backend/internal/announce/registry.go` defines the compiled `Registry()`. Each notice has `id`, `since`, `kind`, `title`, `body`, and `links`. `kind` accepts `must-see`. `since` is a bare `MAJOR.MINOR.PATCH` release used for numeric ordering. IDs are stable and unique, match `^[a-z0-9-]{1,48}$`, and reserve `posts` for the read endpoint. The registry invariant test caps the plain-text title at 60 Unicode code points, the plain-text body at 240, and links at two `{label, href}` pairs. Links are HTTPS URLs or `?` search-parameter links.

The registry contains one `must-see` notice with ID `telemetry-notice` (`announce.TelemetryNoticeID`) and `since` set to `3.26.4`. **What is sent** links to `https://hexokit.com/docs/telemetry/`. **Settings** opens the overlay at `telemetry.enabled` via `?settings=all/telemetry.enabled`. The saved first-shown mark starts the 24-hour grace period. [Telemetry notice gate](/run-kit/telemetry.md#requirement-notice-grace-period)

All compiled notices appear in history, including dismissed notices. Any undismissed notice is eligible regardless of the hosted-feed setting. The newest eligible notice takes priority in automatic selection.

## Host marks and delivery

`apphome.AnnouncementsPath()` resolves `<state home>/announcements.json`. Schema `1` stores `entries` keyed by notice ID with optional `first_shown_at` and `dismissed_at` timestamps, and `posts` keyed by post ID with a required `read_at` timestamp. `shown` sets the first-shown time once. `dismiss` sets it if absent and records dismissal once. `Store.FirstShownAt(id)` exposes the saved first-shown time. `read` records the first read of a post. Mutations use UTC timestamps and retain the newest 64 post marks by read time, with ID as a stable tie-breaker.

Each read opens the current file. A missing or malformed file or an unknown schema yields empty marks. Missing, null, or zero post read timestamps are ignored. Writers take an exclusive lock on the state directory with a two-second acquisition deadline. The directory inode stays stable through replacement. The lock covers the fresh load, mutation, and atomic mode-`0600` write via `fsatomic.WriteFile`, so independent stores preserve each other's marks and acknowledge successful writes after persistence.

The host-global `announcements` slot on `/ws/state` carries `{minor, whats_new, entries, posts_read}`. `minor` is `MAJOR.MINOR` derived from the daemon release, or `""` for development and unparseable versions. `entries` includes the whole registry newest first with a `dismissed` flag per notice. `posts_read` contains saved post IDs. The daemon refreshes from disk before replay after `hello` and publishes changes to connected viewers. Successful mark writes and commits to `announcements.whats_new` refresh and broadcast the slot. Snapshot publication is serialized across those paths.

| Route | Effect |
|---|---|
| `POST /api/announcements/{id}/shown` | Records first display of a compiled notice. |
| `POST /api/announcements/{id}/dismiss` | Dismisses a compiled notice and records first display if absent. |
| `POST /api/announcements/posts/{id}/read` | Records a valid hosted post ID as read. |

The routes return `200 {"status":"ok"}` on success. Malformed, reserved, or unknown notice IDs return `404`. Invalid post IDs return `400`. An unavailable store returns `503` and a persistence failure returns `500`. Post IDs are validated by shape on the host. [API and sockets](/run-kit/api-and-sockets.md#host-global-announcements-slot)

## Hosted post authoring

`docs/whats-new/` holds hand-authored HTML pages for minor releases. A post directory uses the post ID as its name and serves `index.html`. Directories and files prefixed with `_` at the source root are reserved. `_shared/` holds the common stylesheet and script. `_templates/` holds the `live-miniature`, `toolkit-map`, and `compiler-warnings` drafts. Underscore-prefixed template entries are reserved for support files.

| Required head field | Contract |
|---|---|
| `<title>` | Feed title, up to 80 Unicode code points. |
| `<meta name="description">` | Feed teaser, up to 160 Unicode code points. |
| `<meta name="hexokit:status">` | `draft` or `published`. A reviewed post enters the public feed and archive when its status is `published`. |
| `<meta name="robots">` | `noindex`. |

Each post and template includes exactly one of each shared asset declaration.

```html
<link rel="stylesheet" href="../_shared/banner.css">
<script src="../_shared/banner.js" defer></script>
```

The link permits `type="text/css"` as its sole optional attribute. The script requires an empty body. Duplicate tags, duplicate attributes, and extra attributes such as `integrity`, `media`, and `async` fail validation. The validator resolves both paths from the emitted page.

The post directory budget is 1,000,000 bytes. Images use WebP or SVG, and `img` elements require alt text. Video uses WebM with a poster, `muted`, `playsinline`, and `loop`. The shared script manages playback, leaving the poster visible under reduced motion. Outside anchors open with `target="_blank"` and `rel="noopener"`.

The Go validator checks each post and template, including drafts. It checks files and declared references in HTML, SVG, and CSS against the generated post directory or `_shared/`. External resource URLs, symlinks, dot-prefixed paths, module scripts, CSS `@import`, `image-set()`, and escapes in CSS resource syntax fail validation. Authors and reviewers verify that resources loaded dynamically by scripts stay within the same asset boundary.

## Hosted feed

`app/frontend/src/lib/whats-new.ts` uses `https://releases.hexokit.com/` by default. `VITE_WHATS_NEW_BASE` overrides the base at build time. The browser derives `index.json`, `{id}/`, and `{id}/thumb.webp` from that base. IDs match `^[0-9]{1,3}\.[0-9]{1,4}(?:-[a-z0-9]{1,16})?$`. The part before the optional suffix is the post's release minor.

The Go generator emits `index.json` in schema `1` with a UTC `generated_at` and a `posts` array. Each entry contains `id`, `title`, `teaser`, and `thumb`. The thumbnail flag reflects the presence of `thumb.webp`. Major and minor numbers sort newest first. Within the same minor, the bare ID precedes suffixed IDs. The public tree contains published pages and shared assets. Its light/dark `index.html` archive links each listed version and shows its title and teaser. An empty feed uses `"posts": []`. [What's new publishing](/run-kit/build-and-release.md#whats-new-publishing)

The browser accepts `generated_at` as optional information. It drops invalid entries and repetitions after the first valid entry for an ID, truncates title and teaser to 80 and 160 Unicode code points, and renders both as text. List fetches require HTTP `200` and use a five-second timeout, `credentials: "omit"`, `referrerPolicy: "no-referrer"`, and `cache: "no-cache"`.

`TestWhatsNewSourceTree` validates the real `docs/whats-new/` in the backend test suite. `TestPostSiteGolden` checks generated JSON against `posts.golden.json`, which the frontend validator also consumes in `whats-new.contract.test.ts`.

Ambient loading requires an enabled setting and a nonempty running minor. It allows one attempt per rolling 24 hours for each browser origin, feed base, and minor. An IndexedDB read-write transaction reserves the attempt across tabs, including viewers on plain HTTP. A best-effort localStorage token claim covers browsers where IndexedDB is unavailable. localStorage keeps the attempt state and last successful list, and storage subscriptions deliver changes within and across tabs. A pending refresh can display the last successful list. Failure silences the ambient preview and counts toward the limit. The initiating tab keeps the completed result in memory if localStorage rejects the write. Ambient loading runs when the enabled minor becomes available.

The live `announcements.whats_new` setting defaults on. Settings → General → Behaviour exposes **Show what's-new banners (loaded from GitHub Pages)**. Off suppresses ambient hosted previews and requests. Help loads the feed on demand independently of the ambient cache and setting, including on development builds. A failed Help request shows **Could not load what's new** and **Open archive** with compiled notices still available. [Settings registry](/run-kit/configuration.md#settings-registry)

## Preview and reader

On the first valid slot, the newest undismissed compiled notice can open the reader automatically if it is closed. A notice eligible after that slot uses the preview. With no eligible notice, the preview can show the first hosted post in feed order for the running minor. Any valid read mark for the same minor, including a suffixed ID, suppresses further automatic post previews for that minor.

The root `AnnouncementsProvider` exposes a preview and reader on the app layout. The preview is a nonmodal 288 px desktop corner card with a version chip, Read and dismiss controls, two-line title and teaser, and an optional lazy thumbnail. It clears the status bar and the measured toast stack. On mobile or when the desktop layout contains an active native web guest, the preview is an inline ticker below the top bar with a one-line title and 36 px coarse-pointer controls. Must-see notices have a yellow edge. The preview stays hidden while the reader is open.

Read or dismiss on a hosted preview records the post as read. Opening an eligible notice automatically or via Read reports `shown` after it renders, then `dismiss` when the reader closes. The preview's dismiss control sends `dismiss` directly. Slot updates clear the corresponding preview and close an automatically opened or preview-opened notice if another viewer dismisses it. Opening Help and paging through history leave marks alone.

The reader uses the shared `Dialog` `wide-sheet` size, a centered panel up to 720 px or a mobile bottom sheet. It traps focus and registers modal presence so the Electron web guest yields while it is open. Help opens at the newest item once the list and host slot are available. History pages oldest to newest by numeric release and reverses feed order within each post minor. It includes hosted posts through the running minor, or all posts for an explicit empty minor. Before the host slot arrives, a successful Help fetch shows **Waiting for the host version…**. The footer offers older and newer buttons, position pips, and a count. Escape closes the reader and the unmodified left and right arrow keys page through it.

The reader renders compiled notice text inline. HTTPS notice links open in a new tab with `noopener noreferrer`. Search-parameter links close the reader and merge parameters into the current route.

## Hosted page contract

The post iframe uses the feed title as its accessible name and loads `{id}/` with `referrerPolicy="no-referrer"` and `sandbox="allow-scripts allow-popups allow-popups-to-escape-sandbox"`. The reader samples the app theme on open and encodes it in the URL fragment as `mode=light|dark` and the `bg`, `fg`, `muted`, `line`, and `accent` tokens. Each color is included when it is a six-digit hex value and encoded lowercase without `#`.

The templates fit a 660 × 420 px viewport and remain usable at 320 px wide. `banner.js` applies valid fragment colors to the `--bn-*` CSS variables. Missing and invalid colors fall back to the stylesheet's system-theme palette. Reduced-motion styles leave the content in its resting state.

The shared script forwards unmodified Escape, Left Arrow, and Right Arrow in a framed page. The reader accepts a `postMessage` from the current iframe's window with exactly the fields `source: "hexokit-whats-new"`, `type: "key"`, and `key: "Escape" | "ArrowLeft" | "ArrowRight"`. These keys invoke the same close and paging actions as the reader controls.
