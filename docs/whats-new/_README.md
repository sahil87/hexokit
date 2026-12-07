# Authoring what's-new posts

Each folder here is one hosted post, published to `releases.hexokit.com` and shown in the app's corner card and Help → What's new. Names starting with `_` are reserved and never treated as posts. Two of them have roles of their own:

- `_shared/` holds the common stylesheet and script. Its files are validated and published with every site build.
- `_templates/` holds starting points. They are validated like posts and appear only in the local preview; they are never published.

Any other `_`-prefixed entry, such as this file, is ignored: it is neither validated nor published.

## Folder = post ID

- A release post is named `MAJOR.MINOR` (for example `3.38/`). A second post in the same minor uses `MAJOR.MINOR-suffix` (lowercase letters and digits, up to 16).
- `welcome/` is the one reserved non-release ID: the fresh-install welcome post, shown once after the telemetry notice and listed first (oldest) in Help history with a **Welcome** chip.
- Don't create other non-numeric folders. The validator rejects them.

## Required head fields

| Field | Contract |
|---|---|
| `<title>` | Feed title, up to 80 code points. |
| `<meta name="description">` | Feed teaser, up to 160 code points. |
| `<meta name="robots">` | `noindex`. |

There is no status field. `<meta name="hexokit:status">` is no longer used and is rejected by the validator; a release post goes live when its minor is released.

Each page also declares exactly one of each shared asset, in exactly this form:

```html
<link rel="stylesheet" href="../_shared/banner.css">
<script src="../_shared/banner.js" defer></script>
```

## Page shape

- Fit the 660 × 420 reader viewport and stay usable at 320 px wide.
- Theme through the `--bn-*` variables. The reader passes `mode`, `bg`, `fg`, `muted`, `line` and `accent` in the URL fragment, so check light and dark.
- Under `prefers-reduced-motion`, leave a meaningful resting state, not a blank or half-animated frame.
- Prefer graphics in HTML, CSS or SVG. Images are WebP or SVG with alt text. Video is WebM with a poster, `muted`, `playsinline` and `loop`.
- The whole post folder stays under 1,000,000 bytes.
- No external resources. Outside links use `target="_blank" rel="noopener"`.

## Who sees what

The corner card shows the newest unread release post that is newer than the reader's newest read post, up to the minor they are running. That is at most one card per upgrade. Every post past its release stays in Help → What's new.

What follows from that:

- **Skipped posts stay in Help.** Someone who upgrades from 3.27 to 3.37 gets one card, the newest post. The posts in between are only in Help history, and nothing points to them.
- **A fresh install sees the telemetry notice, then `welcome/`, then the newest release post.** The release posts before that are only in Help.
- **Patch releases get no post.** A feature that ships in a patch is announced in that minor's post or a later one.
- **Must-see compiled notices come first, but not in What's new.** An undismissed notice in `internal/announce/registry.go` shows as a strip under the top bar with its own Details, Turn off, and Got it controls. It never opens the reader or appears in Help history, and the corner card waits until it is dismissed.
- **A post can take up to a day to appear.** Each browser checks the feed at most once every 24 hours.
- **The public archive lists a post once its release ships.** The folder name (`3.38/`) is when the post goes live; merge it whenever it is ready. Every Pages build — a docs push, a manual run, or the run after a Release — publishes through the newest tag, so a post can go live while its Release workflow is still building or after it failed.

## Planning posts

1. **Each post stands alone.** Assume the reader saw no earlier post. Never write "part 2" or "as we said last time".
2. **Repeat the best features.** Every few minors, publish a round-up of the features a new user should know about, so they don't stay buried in Help history. Keep `welcome/` current too.
3. **A release post goes live automatically when its minor is released.** The Pages build runs after every successful Release and publishes every post whose minor is at or below the latest release tag. Merge a post whenever it is ready. To hold one back, don't merge it yet, or move it to a later minor's folder.
4. **Lead with what is invisible.** Features that are on by default with no UI need a post most, so people are not surprised by them.
5. **Only claim what was measured.** Quote measured numbers with their basis, and leave out estimates or whole-system claims that a study did not show.

## Voice

- Easygoing and light, not too serious. A playful title, a friendly lede, items written like a colleague's tip ("Polite: it waits until the agent is idle").
- Name the actor. HexoKit, fab or the operator does things, never an unexplained "we". The reader is never the joke.
- The facts stay exact under the playful tone. A reader who skips the jokes still learns what changed and how to use it.
- The teaser is one or two sentences, and up to four item rows carry `tooltag` labels (`hexokit`, `fab-kit`, `gig`, `wt`, `idea`, `tu`, `hop`, `shll`). A post about another tool notes the version it needs, such as "fab-kit 2.32.4+".
- End with a key to press or a command to type.
- No emoji, no "excited to announce". An occasional "?!" is fine, a row of exclamation marks is not.

## Graphics

- **Sketches** (`3.28`–`3.30`): hand-drawn stick figures in round-capped SVG strokes, wobbled by an inline `feTurbulence` + `feDisplacementMap` filter. HexoKit, and HexoKit features such as the operator, get a hexagon head. Keep text outside the filtered group so it stays crisp. Leave room in speech bubbles for the monospace fallback, which is wider than a comic font. Check that direction and objects read at a glance: who is chasing whom, and what the object is.
- **Diagrams** (`_templates/agent-terminal`, `chart-vs-dots`, `pane-lanes`, `live-miniature`, `toolkit-map`, `compiler-warnings`): app-like cards, charts and terminals, for posts that need data or UI.
- In both styles, write the CSS so the resting state is the finished picture and animations only move into it. Reduced motion turns animations off, so the reader then sees that resting state. A typical page is a stage of about 200–230 px, a title, a short paragraph and up to four items.

## Workflow

1. Copy a `_templates/` starting point into the new post folder.
2. Run `just whats-new-preview`. It serves every post, upcoming ones included, and prints the `just dev` command with `VITE_WHATS_NEW_BASE` set; start the app with it and open Help → What's new.
3. Merge it. It goes live with its release; the next Pages deploy publishes it once that minor has shipped.

`TestWhatsNewSourceTree` validates this whole tree as part of the backend test suite.
