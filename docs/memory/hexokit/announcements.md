---
type: memory
description: "Compiled notices, including the must-see telemetry notice rendered as a strip under the top bar, and hosted What's new posts, including the fresh-install welcome post. Covers the registry, durable marks and the welcome-pending flag, state socket and POST routes, post validation, release-derived liveness, the generated feed and archive, browser caching, automatic preview selection, and the reader's iframe contract."
---
# Announcements

## Compiled notices

`app/backend/internal/announce/registry.go` defines the compiled `Registry()`. Each notice has `id`, `since`, `kind`, `title`, `body`, and `links`. `kind` accepts `must-see`. `since` is a bare `MAJOR.MINOR.PATCH` release used for numeric ordering. IDs are stable and unique, match `^[a-z0-9-]{1,48}$`, and reserve `posts` for the read endpoint. The registry invariant test caps the plain-text title at 60 Unicode code points, the plain-text body at 640, and links at two `{label, href}` pairs. Links are HTTPS URLs or `?` search-parameter links.

The registry contains one `must-see` notice, **HexoKit and the other shll tools send anonymous usage pings**, with ID `shared-telemetry-notice` (`announce.TelemetryNoticeID`) and `since` set to `3.28.5`. It names HexoKit, shll, fab-kit, gig, wt, idea, tu, and hop as senders. It describes the tool name and version, the machine's OS and CPU type, installation method, and random ID shared by the tools on the machine. CLI tools report once per day of use. HexoKit reports the kinds of clients that connected on the first connection each day and when a new kind connects. The notice excludes names, paths, commands, and content from the payload.

The copy states that HexoKit's own pings wait 24 hours after the first display of this notice. It gives `shll telemetry disable` and `DO_NOT_TRACK=1` as toolkit-wide opt-outs and says the Settings switch turns it off for HexoKit. The body is 640 characters, the cap the registry test sets. **Details and public numbers** links to the public dashboard. **Settings** opens the overlay at `telemetry.enabled` via `?settings=all/telemetry.enabled`. [Public dashboard](https://telemetry.hexokit.com) · [Telemetry notice gate](/hexokit/telemetry.md#requirement-notice-grace-period)

The newest undismissed notice renders as an inline notice strip under the top bar. Compiled notices never appear in What's-new history and are never chosen by the automatic preview. Any undismissed notice is eligible regardless of the hosted-feed setting, and it holds every automatic post preview until it is dismissed.

## Notice strip

`app/frontend/src/components/notice-strip.tsx` renders the newest undismissed entry from the host `announcements` slot directly under the top bar. It is full width and inline in the layout, so it pushes the stage down rather than covering it, and it never renders in a chrome-less popout. The strip uses `bg-bg-card`, a bottom border, and a 2 px `signal-yellow` left edge (`signal-yellow` is the defined attention hue; `accent-yellow` has no theme token). It does not animate.

Collapsed, the strip shows the notice `title`, **Details**, **Turn off for HexoKit** only for `shared-telemetry-notice`, and **Got it**. The title truncates to one line where there is room and wraps on phones, where the controls move to their own row.

- **Details** expands the body in place as paragraphs split on `\n\n`, with the notice links beneath. The body caps at 40 vh and scrolls internally, so short viewports keep a usable stage. Details writes no mark.
- **Got it** posts `dismiss`.
- **Turn off for HexoKit** commits `telemetry.enabled=false` and dismisses only after the write succeeds; a failed write shows an error toast and leaves the strip up.
- HTTPS links open in a new tab with `noopener noreferrer`. A `?` link merges its parameters into the current route and dismisses the notice.

The `AnnouncementsProvider` tracks the notices already reported per page load, and the strip reports each displayed notice once, so `shown` is posted at most once per notice per page load. That mark starts the telemetry grace period. A slot update that dismisses the notice elsewhere removes the strip.

The palette carries the same controls (Constitution V): **Notice: Show details** / **Notice: Hide details** and **Notice: Got it** while a notice is undismissed, **Notice: Open settings** when the notice has a `?` settings link, and always **Telemetry: Open details page** for the public dashboard. HexoKit's own switch is **Telemetry: Disable for HexoKit** / **Enable for HexoKit**.

## Host marks and delivery

`apphome.AnnouncementsPath()` resolves `<state home>/announcements.json`. Schema `1` stores `entries` keyed by notice ID with optional `first_shown_at` and `dismissed_at` timestamps, and `posts` keyed by post ID with a required `read_at` timestamp. `shown` sets the first-shown time once. `dismiss` sets it if absent and records dismissal once. `Store.FirstShownAt(id)` exposes the saved first-shown time. `read` records the first read of a post. Mutations use UTC timestamps and retain the newest 64 post marks by read time, with ID as a stable tie-breaker.

An optional top-level `welcome_pending_at` timestamp marks the welcome post as pending. A `shown`, `dismiss`, or `read` mutation that writes into a loaded state with no notice entries, no post marks, and no pending flag also sets `welcome_pending_at` in the same locked write. On a fresh install that first mark is the telemetry notice's `shown`. Reading the post `welcome` records its mark and removes the flag in the same write, including when the mark already exists. Arming requires an empty state, so evicting the `welcome` mark under the 64-mark cap leaves the flag unset. A missing, malformed, or unknown-schema file counts as empty, so deleting the file re-arms the welcome post. `Store.Snapshot()` returns the notices, the read marks, and whether the flag is present, all from one load.

Each read opens the current file. A missing or malformed file or an unknown schema yields empty marks. Missing, null, or zero post read timestamps are ignored. Writers take an exclusive lock on the state directory with a two-second acquisition deadline. The directory inode stays stable through replacement. The lock covers the fresh load, mutation, and atomic mode-`0600` write via `fsatomic.WriteFile`, so independent stores preserve each other's marks and acknowledge successful writes after persistence.

The host-global `announcements` slot on `/ws/state` carries `{minor, whats_new, entries, posts_read, welcome}`. `minor` is `MAJOR.MINOR` derived from the daemon release, or `""` for development and unparseable versions. `entries` includes the whole registry newest first with a `dismissed` flag per notice. `posts_read` contains saved post IDs. `welcome` is true while `welcome_pending_at` is present. The daemon refreshes from disk before replay after `hello` and publishes changes to connected viewers. Successful mark writes and commits to `announcements.whats_new` refresh and broadcast the slot. Snapshot publication is serialized across those paths.

| Route | Effect |
|---|---|
| `POST /api/announcements/{id}/shown` | Records first display of a compiled notice. |
| `POST /api/announcements/{id}/dismiss` | Dismisses a compiled notice and records first display if absent. |
| `POST /api/announcements/posts/{id}/read` | Records a valid hosted post ID, a release ID or `welcome`, as read. Reading `welcome` also clears the welcome-pending flag. |

The routes return `200 {"status":"ok"}` on success. Malformed, reserved, or unknown notice IDs return `404`. Invalid post IDs return `400`. An unavailable store returns `503` and a persistence failure returns `500`. Post IDs are validated by shape on the host through `announce.ValidPostID`: a release ID or the reserved `announce.WelcomePostID`. [API and sockets](/hexokit/api-and-sockets.md#host-global-announcements-slot)

## Hosted post authoring

`docs/whats-new/` holds hand-authored HTML pages for minor releases and the welcome post. A post directory uses the post ID as its name and serves `index.html`. A release post uses `MAJOR.MINOR`, or `MAJOR.MINOR-suffix` for another post in the same minor. `welcome/` is the one reserved non-release ID, validated under the same rules as release posts. Directories and files prefixed with `_` at the source root are reserved. `_shared/` holds the common stylesheet and script, which are validated and published. `_templates/` holds starting-point templates, which are validated like posts and appear only in preview builds. Underscore-prefixed template entries are reserved for support files. Other reserved entries, such as `_README.md`, are neither validated nor published.

`docs/whats-new/_README.md` is the authoring guide. It covers post-ID naming including `welcome/`, the required head fields and shared assets, page shape and media rules, which posts reach the corner card, voice, and the preview and merge workflow.

`docs/whats-new/welcome/index.html` is the published welcome post. Its feed title is **Welcome. Here is where everything is.** It covers workspaces, groups, and tabs as tmux servers, sessions, and windows, the ⌘K palette, the ⌘J operator drawer, and **Agent: Spawn**, and ends with `xk tutorial`. It uses only the shared assets and an inline `<style>`. The copy depends on those labels and keys staying current.

| Required head field | Contract |
|---|---|
| `<title>` | Feed title, up to 80 Unicode code points. |
| `<meta name="description">` | Feed teaser, up to 160 Unicode code points. |
| `<meta name="robots">` | `noindex`. |

A page carries no status field. A `<meta name="hexokit:status">` element fails validation wherever it sits in the page, head or body; a release post goes live when its minor is released.

Each post and template includes exactly one of each shared asset declaration.

```html
<link rel="stylesheet" href="../_shared/banner.css">
<script src="../_shared/banner.js" defer></script>
```

The link permits `type="text/css"` as its sole optional attribute. The script requires an empty body. Duplicate tags, duplicate attributes, and extra attributes such as `integrity`, `media`, and `async` fail validation. The validator resolves both paths from the emitted page.

The post directory budget is 1,000,000 bytes. Images use WebP or SVG, and `img` elements require alt text. Video uses WebM with a poster, `muted`, `playsinline`, and `loop`. The shared script manages playback, leaving the poster visible under reduced motion. Outside anchors open with `target="_blank"` and `rel="noopener"`.

The Go validator checks each post and template. It checks files and declared references in HTML, SVG, and CSS against the generated post directory or `_shared/`. External resource URLs, symlinks, dot-prefixed paths, module scripts, CSS `@import`, `image-set()`, and escapes in CSS resource syntax fail validation. Authors and reviewers verify that resources loaded dynamically by scripts stay within the same asset boundary.

## Hosted feed

`app/frontend/src/lib/whats-new.ts` uses `https://releases.hexokit.com/` by default. `VITE_WHATS_NEW_BASE` overrides the base at build time. The browser derives `index.json`, `{id}/`, and `{id}/thumb.webp` from that base. Release IDs match `^[0-9]{1,3}\.[0-9]{1,4}(?:-[a-z0-9]{1,16})?$`, and the part before the optional suffix is the post's release minor. `isPostID` also accepts the reserved `WELCOME_POST_ID` (`welcome`), which has no release minor, and `isReleasePostID` accepts release IDs only. Clients that predate the reserved ID drop the `welcome` entry as invalid.

The Go generator emits `index.json` in schema `1` with a UTC `generated_at` and a `posts` array. Each entry contains `id`, `title`, `teaser`, and `thumb`. The thumbnail flag reflects the presence of `thumb.webp`. Major and minor numbers sort newest first. Within the same minor, the bare ID precedes suffixed IDs. A public build lists release posts whose minor is at or below the released version, plus the welcome post; an `--upcoming` preview lists every release post. The welcome post is the last entry in every build, after release posts and, in an upcoming preview build, after the `0.0-templateN` template entries. The public tree contains the live pages and shared assets. Its embedded `archive.html` renders the self-contained light/dark `index.html` archive with the HexoKit hexagon-cube brand mark and favicon, server-rendered links carrying each post's label, title, and teaser, a quick-jump version rail, Feed / Grid / Reader views (with `←`/`→`/`Escape` paging and `#reader=<id>` deep links), and lazy auto-sized post iframes themed via the URL fragment. `--upcoming` builds add an author preview bar (Release posts / Templates switch with `_templates/<name>` labels, 660 px / 320 px viewport toggle, title/teaser character-budget readouts, a 288 px corner-card preview in Reader mode, and `upcoming` badges on minors above an optional `--released-through` tag). The label is the post ID, or **Welcome** for the welcome post, while the feed `id` stays `welcome`. An empty feed uses `"posts": []`. [What's new publishing](/hexokit/build-and-release.md#whats-new-publishing)

The browser accepts `generated_at` as optional information. It drops invalid entries and repetitions after the first valid entry for an ID, truncates title and teaser to 80 and 160 Unicode code points, and renders both as text. List fetches require HTTP `200` and use a five-second timeout, `credentials: "omit"`, `referrerPolicy: "no-referrer"`, and `cache: "no-cache"`.

`TestWhatsNewSourceTree` validates the real `docs/whats-new/` in the backend test suite. It also requires the welcome post. `TestPostSiteGolden` checks generated JSON, including a final `welcome` entry, against `posts.golden.json`, which the frontend validator also consumes in `whats-new.contract.test.ts`.

Ambient loading requires an enabled setting and a nonempty running minor. It allows one attempt per rolling 24 hours for each browser origin, feed base, and minor. An IndexedDB read-write transaction reserves the attempt across tabs, including viewers on plain HTTP. A best-effort localStorage token claim covers browsers where IndexedDB is unavailable. localStorage keeps the attempt state and last successful list, and storage subscriptions deliver changes within and across tabs. A pending refresh can display the last successful list. Failure silences the ambient preview and counts toward the limit. The initiating tab keeps the completed result in memory if localStorage rejects the write. Ambient loading runs when the enabled minor becomes available.

The live `announcements.whats_new` setting defaults on. Settings → General → Behaviour exposes **Show what's-new banners (loaded from GitHub Pages)**. Off suppresses ambient hosted previews and requests. Help loads the feed on demand independently of the ambient cache and setting, including on development builds. A failed Help request shows **Could not load what's new** and **Open archive**. [Settings registry](/hexokit/configuration.md#settings-registry)

## Preview and reader

`pickAnnouncement` selects the automatic preview, and an undismissed compiled notice holds it entirely, so the notice strip and the preview never compete. The order is:

1. The welcome post, when `whats_new` is on, the minor is nonempty, the slot's `welcome` is true, and the ambient feed contains `welcome`.
2. The first release post in feed order whose minor is no newer than the running minor and newer than the highest minor among the read release IDs in `posts_read`. With no release post read, there is no lower bound.

With `whats_new` off or an empty minor, no hosted post is selected. Minors compare numerically by major and minor. The `welcome` read mark never counts as a release minor. Any read mark for the running minor, bare or suffixed, suppresses every automatic release post. Reading a fallback post records only its own ID, so an upgrade across several minors produces at most one automatic release card, and older unread posts stay in history. On a fresh install, dismissing the notice strip reveals the welcome post as the card or ticker. Reading or dismissing it clears the flag, and later loads fall through to the release-post rule.

The root `AnnouncementsProvider` exposes a preview and reader on the app layout. The preview is a nonmodal 288 px desktop corner card with a version chip (the post's release minor, or **Welcome** for the welcome post), Read and dismiss controls, two-line title and teaser, and an optional lazy thumbnail. It clears the status bar, the measured toast stack, and a compose strip docked at the stage bottom (the strip publishes `--rk-compose-strip-clearance` from `lib/compose-strip-clearance.ts`; a strip docked in a tile that ends mid-stage is ignored). On mobile or when the desktop layout contains an active native web guest, the preview is an inline ticker below the top bar with a one-line title and 36 px coarse-pointer controls. The preview stays hidden while the reader is open.

Read or dismiss on a hosted preview records the post as read. Slot updates that record the post as read clear the preview. Opening Help and paging through history leave marks alone.

The reader uses the shared `Dialog` `wide-sheet` size, a centered panel up to 720 px or a mobile bottom sheet. It traps focus and registers modal presence so the Electron web guest yields while it is open. Help opens at the newest item once the list and host slot are available. History pages oldest to newest by numeric release and reverses feed order within each post minor. The welcome post, when the feed has it, is always included and always first, ahead of release posts. It includes release posts through the running minor, or all posts for an explicit empty minor. Before the host slot arrives, a successful Help fetch shows **Waiting for the host version…**. The footer offers older and newer buttons, position pips, and a count. Escape closes the reader and the unmodified left and right arrow keys page through it.

## Hosted page contract

The post iframe uses the feed title as its accessible name and loads `{id}/` with `referrerPolicy="no-referrer"` and `sandbox="allow-scripts allow-popups allow-popups-to-escape-sandbox"`. The reader samples the app theme on open and encodes it in the URL fragment as `mode=light|dark` and the `bg`, `fg`, `muted`, `line`, and `accent` tokens. Each color is included when it is a six-digit hex value and encoded lowercase without `#`.

The templates fit a 660 × 420 px viewport and remain usable at 320 px wide. `banner.js` applies valid fragment colors to the `--bn-*` CSS variables. Missing and invalid colors fall back to the stylesheet's system-theme palette. Reduced-motion styles leave the content in its resting state.

The shared script forwards unmodified Escape, Left Arrow, and Right Arrow in a framed page. The reader accepts a `postMessage` from the current iframe's window with exactly the fields `source: "hexokit-whats-new"`, `type: "key"`, and `key: "Escape" | "ArrowLeft" | "ArrowRight"`. These keys invoke the same close and paging actions as the reader controls.

## Design Decisions

### Compiled notices use a separate strip
**Decision**: An undismissed compiled notice renders as an inline strip under the top bar and holds What's-new's automatic preview until it is dismissed. The notice is compiled into the binary; the `shown`/`dismiss` marks and the telemetry gate carry it.
**Why**: A consent-style disclosure is not release news. A strip is the familiar cookie-banner shape, it works on mobile and beside a native web guest where a corner card or overlay cannot sit, and showing one thing at a time keeps the fresh install ordered notice → welcome → newest release. Compiling it in keeps a notice about network requests from depending on a network request.
**Rejected**: Keeping notices in the What's-new reader and corner card, which interrupts with a modal and clutters history, and a bottom strip above the bottom bar. A strip that opens the reader would reintroduce the modal.
*Introduced by*: 261207-qak3-telemetry-notice-strip

### Newest-read-minor bound for automatic posts
**Decision**: The automatic release post is the newest unread post newer than the newest read release post, up to the running minor.
**Why**: It shows one card per upgrade with no chain through older posts, and it derives entirely from the existing `posts_read`. The 64-mark cap keeps the newest marks, so it cannot change the answer.
**Rejected**: Chaining through all earlier minors, which walks a fresh install through the whole archive one card at a time. A last-N-minors window, which adds an arbitrary constant and still chains.
*Introduced by*: 261206-rxi4-whats-new-reach-welcome-post

### First-ever mark arms the welcome post
**Decision**: The daemon sets `welcome_pending_at` in the same locked write as the first mark into a mark-less `announcements.json`, and clears it when the welcome post is read.
**Why**: The flag is durable and server-side, so every browser agrees, and it is written before the mark is acknowledged. On a fresh install the first mark is the telemetry notice's `shown`. Clearing on read makes cap eviction of the `welcome` mark harmless. Installs from before the first compiled notice also have no marks and see the welcome post once, which is accepted.
**Rejected**: Requiring an otherwise empty state home, which misclassifies an install that ran sessions before the UI opened. A browser-side guess from the first slot, which is not durable and disagrees across browsers.
*Introduced by*: 261206-rxi4-whats-new-reach-welcome-post

### Reserved non-numeric post ID
**Decision**: The welcome post uses the literal ID `welcome`, accepted beside the release pattern and defined once per language (`announce.WelcomePostID`, `WELCOME_POST_ID`).
**Why**: It is explicit, it reuses the whole hosted pipeline (authoring, validation, feed, reader, theming) instead of a compiled onboarding surface, and old clients drop it as an invalid ID, so publishing it is safe.
**Rejected**: `0.0-welcome`, which fits the release pattern but still needs chip special-casing and occupies the `0.0` range used by preview templates. Auto-opening the reader for the welcome post, which stacks two dialogs back to back after the telemetry notice.
*Introduced by*: 261206-rxi4-whats-new-reach-welcome-post

### Release-derived liveness over a post status field
**Decision**: A public build publishes the welcome post plus every release post whose `MAJOR.MINOR` is at or below the released version passed to the generator; pages carry no status. The generator rejects a `<meta name="hexokit:status">` element anywhere in a page so the field cannot return through a copied head.
**Why**: The release tag is the version's source of truth, so the build cannot disagree with what shipped, and the folder name already states when a post goes live. The Pages build derives the tag on every build, so a docs-only deploy keeps live posts live.
**Rejected**: A status field flipped after release, which is bookkeeping people forget and can leave a deployed file saying `draft`. A commit flip from `release.sh`, which breaks its tag-only "modifies no tracked files" contract, needs a bot push to `main`, and requires a `gh workflow run` workaround because a `GITHUB_TOKEN` push starts no workflows.
*Introduced by*: 261207-7l0t-whats-new-posts-live-with-release
