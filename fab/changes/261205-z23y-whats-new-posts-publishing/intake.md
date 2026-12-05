# Intake: What's-new posts publishing

**Change**: 261205-z23y-whats-new-posts-publishing
**Created**: 2026-12-05

## Origin

Conversational, from the same `/fab-discuss` session on 2026-12-05 that produced
`261205-w11i-version-announcement-banners`. That session designed in-app announcement banners with
two lanes: must-see notices compiled into the app, and a what's-new post per minor release, hosted
outside the binary. The user's decisions that bind this change:

- Posts are simple HTML pages designed by hand ("Can banners be just a simple html page we design").
- Posts are hosted, because "What if we include videos / images etc. The binary size keeps
  increasing."
- They are hosted from this repo with GitHub Pages ("What if... we keep the release notes on a github
  page from the hexokit repo itself?"), at `releases.hexokit.com` ("lets do it right now -
  releases.hexokit.com"). The user then created the DNS record and the Pages settings.
- One post per **minor** release, never per patch.
- Copy is funny and self-deprecating, summarises changes (sometimes across the whole toolkit), is
  reviewed by hand, and is often written ahead of time.
- "Make it two changes - first app side, then publish side." This change is the publish side.
- Asked on 2026-12-05, the user chose a 1 MB limit per post and posts at the root of the subdomain,
  and confirmed the remaining proposed details as a group (see Assumptions).

| Change | Depends on | Ships |
|---|---|---|
| `261205-w11i-version-announcement-banners` | nothing | the in-app mechanism: notice registry, read marks, corner card, large banner, Help entry |
| `261205-z23y-whats-new-posts-publishing` (this) | w11i built (stacked on its branch) | the posts folder, shared styles, three templates, post checks, the list generator, the Pages workflow, the release reminder, the draft preview |

**Build this stacked on w11i's branch**, without waiting for that pull request to merge (the user:
"stack the branches - so you dont have to wait for me"). This change's branch starts from the tip of
`261205-w11i-version-announcement-banners`, records that branch as its base, and its pull request
targets it. Start only after w11i's own pipeline has finished, so the code it depends on is settled.
If w11i is squash-merged first, rebase this branch onto `main` and retarget the pull request. It uses
three things w11i adds: the post-id function in
`app/backend/internal/announce`, the frontend's list validator, and the `VITE_WHATS_NEW_BASE`
build-time override of the app's base address. w11i's intake is the authority for the app's
behaviour; this intake repeats only what the pages and the generator must match.

The visual reference is `docs/wiki/announcement-banner-content.html`, a self-contained page with seven
working example banners. Examples 2, 4 and 6 are the three templates this change ports.

## Why

The app-side change can show a post, but there is nowhere for a post to come from. Without this
change `https://releases.hexokit.com/index.json` does not exist and the app shows nothing.

Hosting posts from this repo, rather than from the separate site repo, was chosen for three reasons
this change has to deliver on:

1. **The post is reviewed in the same repo as the feature**, and the format is checked by tests here,
   not described in a document in another repo.
2. **Something reminds the author.** With the release script in the same repo, a minor release can
   warn when its post is missing.
3. **A draft can be previewed inside the app** before it is published.

The cost, accepted by the user: media is committed to the product repo and is checked out in every
worktree (20 today, about 41 MB each). The 1 MB limit per post keeps posts mostly drawn with HTML,
CSS and SVG, which cost a few kilobytes; the seven study examples are under 1 KB of markup each.

Publishing is separate from releasing on purpose. A wording fix should be live minutes after merge,
with no HexoKit release.

## What Changes

### 1. The posts folder and what a post must contain

```
docs/whats-new/
  _shared/
    banner.css        # colour variables, the reusable parts, reduced-motion rules
    banner.js         # theme from the URL hash, key forwarding to the app
  _templates/
    live-miniature/index.html
    toolkit-map/index.html
    compiler-warnings/index.html
  3.26/               # one folder per post; the folder name is the post id
    index.html
    thumb.webp        # optional
```

- **Post id** = the folder name. It must match `^[0-9]{1,3}\.[0-9]{1,4}(-[a-z0-9]{1,16})?$`: a minor
  version, optionally with a short suffix (`3.26`, `3.26-b`). The **minor** is the part before any
  suffix. The pattern and the Go function that parses it (`internal/announce`) come from the app-side
  change; the checks in § 2 use that function and do not redefine the pattern.
- A folder whose name starts with `_` is never a post.
- **This change ships no post folder.** Real posts arrive later as small content pull requests.
- The folder is outside `docs/site/`, so the site's sync and the toolkit standards for `docs/site/`
  do not apply to it.

A post page:

```html
<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>There is a drop-down terminal. We told no one.</title>
  <meta name="description" content="Press ⌘J. It has been there since September.">
  <meta name="hexokit:status" content="published">
  <meta name="robots" content="noindex">
  <link rel="stylesheet" href="../_shared/banner.css">
  <script src="../_shared/banner.js" defer></script>
</head>
```

| Element | Required | Meaning |
|---|---|---|
| `<title>` | yes | the post's title in the app; 80 characters at most |
| `<meta name="description">` | yes | the teaser on the corner card; 160 characters at most |
| `<meta name="hexokit:status">` | yes | `draft` or `published` |
| `<meta name="robots" content="noindex">` | yes | a post is an embed-sized page; the archive page is the one search engines should find |

Rules for the page:

- **Size.** The app shows it in an iframe 420 px tall and up to about 696 px wide on desktop, and in
  a bottom sheet on a phone. The page must fit 660 × 420 with no scrolling, and stay usable at 320 px
  wide (vertical scrolling is acceptable there).
- **Self-contained.** Everything it loads is in its own folder or in `_shared`. No script, stylesheet,
  image, video, font or frame from an absolute URL, and no analytics. An ordinary `<a href>` to
  another site is fine and must carry `target="_blank" rel="noopener"`, because the app's iframe is
  sandboxed and only allows pop-ups.
- **Theme.** The app appends its current colours to the address as a hash:
  `#mode=dark&bg=0f1115&fg=d7dae0&muted=7d8490&line=2a2e37&accent=5fd38d` (hex without `#`).
  `banner.js` reads them, checks each against `^[0-9a-f]{6}$`, and sets CSS variables (`--bn-bg`,
  `--bn-fg`, `--bn-muted`, `--bn-line`, `--bn-accent`) on `:root`. With no hash, or a bad value,
  `banner.css` falls back to defaults chosen by `prefers-color-scheme`, so the page is correct in
  light and dark when opened directly.
- **Motion.** Under `prefers-reduced-motion: reduce` every animation is off and the page shows its
  end state. A `<video>` is `muted playsinline loop`, has a `poster`, and does not autoplay under
  reduced motion.
- **Keys.** When the page is framed (`window.parent !== window`), `banner.js` forwards `Escape`,
  `ArrowLeft` and `ArrowRight` key presses as
  `window.parent.postMessage({ source: "hexokit-whats-new", type: "key", key }, "*")`. Nothing else is
  sent to the parent; the app ignores anything else. `banner.js` makes no network request.
- **Media.** Images are `.webp` or `.svg` with alt text; video is `.webm`. **A post folder totals at
  most 1 MB.** The limit is deliberately tight: these files are checked out in every worktree and stay
  in history for good.

**Drafts.** A page with `hexokit:status` = `draft` is checked like any other but left out of the list
and the archive. Changing `draft` to `published` is the approval, and it is a one-line diff. This is
the manual review step the user asked for.

**Templates.** Port three example banners from `docs/wiki/announcement-banner-content.html` as
complete pages with `hexokit:status` = `draft`:

| Template | Study example | What it shows |
|---|---|---|
| `_templates/live-miniature/` | 2 · Live miniature | a miniature of the app (top bar, sidebar, terminal drawn as blocks) beside two keycaps; the keys press, a drawer drops, the keys press, it leaves |
| `_templates/toolkit-map/` | 4 · Toolkit map | eight hexagons, one per tool (hexokit, fab-kit, gig, wt, idea, tu, hop, shll); the tools that changed light up in turn, with one line of text per changed tool below |
| `_templates/compiler-warnings/` | 6 · Compiler warnings | release notes written as coloured compiler output, lines appearing one at a time |

Each has, top to bottom: the graphic area (about 230 px tall), a headline, one or two sentences, and
optional item rows with a tool tag. The parts they need (miniature app, keycap, hexagon map, compiler
line, tool tag, headline and item typography) live in `banner.css`, so a new post is mostly new copy.
The study's markup and CSS are the starting point; rename its `--a*` colour variables to the `--bn-*`
names above. The fourth chosen style, the plain notice, is the app's own native notice body and has no
template. The study's other three examples (numbers, before and after, typed terminal) are not ported.

### 2. Checks, the list, and publishing

**One Go implementation of the post rules**, in or beside `internal/announce`: walk a posts folder,
read each page's head fields with a small parser (no new dependency), and report every violation of
§ 1 with the folder and the reason: a bad folder name, a missing `index.html`, a missing or over-long
title or description, a missing or unknown status, a resource loaded from an absolute URL, a folder
over 1 MB. Drafts and templates are checked too, so they cannot rot.

- **A Go test walks the real `docs/whats-new/`** and fails on any violation. It runs in `just
  test-backend` and CI, so an invalid post cannot merge.
- **A small generator** (a separate `main` package under `app/backend/cmd/`, not an `rk` verb, so the
  CLI surface and its toolkit standards are untouched) writes the publishable tree to an output
  directory: a copy of `docs/whats-new/`, plus `index.json` (format below; published posts only, newest first,
  comparing major then minor numerically, a suffixed id after the bare id of the same minor), plus
  `index.html`, a plain archive page listing published posts with version, title and teaser, correct
  in light and dark. A `--drafts` flag also lists drafts and templates, for preview only.
- **A contract test** ties the two halves together: the generator's output for a fixture folder is
  committed as a golden file, and a frontend unit test runs that file through the app's list validator
  (added by the app-side change). A change to either side that breaks the other fails a test in this repo.

**Publishing.** A new workflow, `.github/workflows/pages.yml`, runs on a push to `main` that touches
`docs/whats-new/**` or the generator, and on manual dispatch. It runs the generator into
`_site/`, uploads it as the Pages artifact and deploys it. It is independent of
`release.yml`, so a wording fix is live a few minutes after merge with no HexoKit release.

**The address is already set up.** The owner did both manual steps on 2026-12-05, and they were
checked the same day: `releases.hexokit.com` is a `CNAME` to `sahil87.github.io` (Cloudflare, DNS
only), and the repository's Pages source is "GitHub Actions" with `releases.hexokit.com` as the
custom domain. The site answers with a 404 until this workflow has run once. "Enforce HTTPS" was
still unticked while the certificate was being issued; the pull request should note whether it is on.

The list the generator writes, `index.json`, newest first, with no addresses (the app derives every
address from its base, `https://releases.hexokit.com/`):

```json
{
  "schema": 1,
  "generated_at": "2026-12-20T10:00:00Z",
  "posts": [
    { "id": "3.26", "title": "Three tools changed. One of them on purpose.", "teaser": "A roundup across hexokit, fab-kit and gig.", "thumb": true }
  ]
}
```

`thumb` is `true` when `thumb.webp` exists in the post folder. With no published post the list is
`{"schema":1,"generated_at":"…","posts":[]}`, and that is what this change publishes.

Per `fab/project/constitution.md` VIII, any `just` recipe added is a one-liner delegating to a script
in `scripts/`.

### 3. Release reminder and local preview

**Reminder.** `scripts/release.sh` computes the next version before it tags. When the bump is `minor`
or `major`, it checks `docs/whats-new/<MAJOR.MINOR>/index.html` and prints a warning when the folder
is missing or the post is still a draft, for example:

```
warning: no published what's-new post for 3.26 (docs/whats-new/3.26/). Releasing anyway.
```

It never blocks the release. A post can be published after the release; installs pick it up on their
next daily check.

**Preview.** A recipe, `just whats-new-preview`, runs the generator with `--drafts` into a temporary
directory and serves it on a local port. A dev build started with `VITE_WHATS_NEW_BASE` (the build-time
override of the app's base address, added by the app-side change) pointing at that server shows every listed post, drafts and templates included, inside the real large banner
through Help → What's new. This is how a post is reviewed in the app before it is published. A page
can also be opened by itself in a browser, or with `rk present`.

### 4. Tests and evidence

- **Go**: each post rule in § 1 against fixture folders (bad folder name, missing page, missing or
  over-long title or description, missing or unknown status, absolute-URL resource, over 1 MB); list
  order including a suffixed id; draft and `_` exclusion; `thumb` detection; the empty list; the
  `--drafts` flag; the walk over the real `docs/whats-new/`, which must pass with the three templates
  as drafts.
- **Frontend unit:** the golden-file contract test.
- **`scripts/release.sh`:** the warning appears for a minor and a major bump with a missing or draft
  post, not for a patch bump, and never changes the exit status. Exercise it without tagging.
- **Workflow:** after merge, the Pages workflow run is green, `https://releases.hexokit.com/index.json`
  returns the empty list with `access-control-allow-origin: *`, and the archive page loads over HTTPS.
  Record the result in the pull request; it cannot be checked before merge.
- **PR evidence** (Constitution § PR Evidence): screenshots of the three templates at 660 × 420 in dark
  and light and at 375 wide, and of the archive page in dark and light. A recording of one template
  inside the app's large banner through the preview recipe, on desktop and mobile; "before" is the
  absence of any way to show a post.
- Run the gates in `fab/project/code-quality.md` § Verification.

### Out of scope

- Everything inside the app: the list reader, corner card, large banner, read marks, setting
  (`261205-w11i-version-announcement-banners`).
- Any real post. The first one is a later content pull request.
- The telemetry notice; it is compiled into the app, not a post.
- The study's other four examples (numbers, before and after, typed terminal, plain notice).
- Checking that commands named in a post's copy exist; the reviewer does that by hand.
- Generating posts from changelogs, a feed, analytics.

## Affected Memory

- `run-kit/announcements`: (modify) the posts folder and page rules, drafts, the post checks and generator, the templates, and the contract test
- `run-kit/build-and-release`: (modify) the Pages workflow, the published address, the release script's missing-post warning, and the preview recipe
- `run-kit/architecture/backend-packages`: (modify) the generator command and the post-rules code

## Impact

- **Content**: new `docs/whats-new/` with `_shared/banner.css`, `_shared/banner.js` and three template
  pages. It is outside `docs/site/`, so the site's sync and the `docs/site/` standards do not apply.
- **Backend**: post-rules code in or beside `app/backend/internal/announce/`; a generator `main` under
  `app/backend/cmd/`; a golden fixture.
- **Frontend**: one contract test.
- **CI and scripts**: new `.github/workflows/pages.yml`; `scripts/release.sh` (the warning); a preview
  script under `scripts/` and a one-line `justfile` recipe (Constitution VIII).
- **Repo size**: post media is committed here; the 1 MB limit bounds it.
- **No new dependency. No `rk` CLI change. No change to `release.yml`.**

## Open Questions

- Is "Enforce HTTPS" ticked on the Pages settings by the time this is built? The certificate was
  still being issued on 2026-12-05.
- Should the checks later verify that a command named in a post exists?

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Posts are published with GitHub Pages from this repo at the root of `https://releases.hexokit.com/` | Clarified — user confirmed on 2026-12-05 — user proposed hosting from this repo, named the subdomain, set up DNS and Pages, and chose the root over a `/whats-new/` path | S:95 R:60 A:90 D:95 |
| 2 | Certain | Posts live in a folder on `main`, `docs/whats-new/`, and a post totals at most 1 MB | Clarified — user confirmed on 2026-12-05 — chose "1 MB"; the folder on `main` was recommended over a separate branch and accepted; the folder name was not discussed | S:90 R:70 A:85 D:90 |
| 3 | Certain | A post is one self-contained HTML page designed by hand, one per minor release | Discussed — user asked "can banners be just a simple html page we design" and tied banners to minor releases | S:90 R:70 A:85 D:85 |
| 4 | Certain | Three templates ship: live miniature, toolkit map, compiler warnings | Discussed — the user accepted these starting styles; the fourth, the plain notice, is drawn by the app | S:80 R:85 A:80 D:80 |
| 5 | Certain | Title and teaser come from the page's `<title>` and description tag; a `hexokit:status` tag marks draft or published; the folder name is the id | Clarified — user confirmed on 2026-12-05 | S:90 R:80 A:85 D:90 |
| 6 | Certain | The page takes its theme from the address hash and forwards only Escape and the arrow keys to the app | Clarified — user confirmed on 2026-12-05 | S:90 R:75 A:85 D:90 |
| 7 | Certain | `scripts/release.sh` warns, without blocking, when a minor or major release has no published post | Clarified — user confirmed on 2026-12-05 | S:90 R:90 A:85 D:90 |
| 8 | Certain | A `just whats-new-preview` recipe shows drafts inside a dev build | Clarified — user confirmed on 2026-12-05 | S:90 R:85 A:85 D:90 |
| 9 | Confident | One Go implementation of the post rules: a CI test over the real folder, a generator command that is not an `rk` verb, and a golden-file test against the app's list validator | Keeps both sides of the format in one repo and tested together, which was the stated reason for hosting here; the mechanism was not put to the user | S:45 R:80 A:80 D:65 |
| 10 | Confident | A separate Pages workflow publishes on pushes to `main` that touch the posts or the generator, independent of `release.yml` | Keeps "edit without a release", which the user asked for; the trigger was not discussed | S:55 R:80 A:80 D:75 |
| 11 | Confident | The generator also writes a plain archive page, `index.html`, listing published posts | The app links to the base address when it cannot load the list, and the user wanted posts readable on demand; the page itself was not discussed | S:40 R:90 A:70 D:60 |
| 12 | Confident | Media is `.webp`, `.svg` or `.webm`, and a page loads nothing from an absolute URL, both enforced by the checks | "No outside requests" was stated to the user and not objected to; the file types were not discussed | S:45 R:80 A:80 D:70 |
| 13 | Confident | No real post ships in this change; the list publishes empty | Keeps the mechanism separate from content, which the user writes and reviews by hand | S:55 R:90 A:75 D:70 |

13 assumptions (8 certain, 5 confident, 0 tentative, 0 unresolved).
