# Authoring what's-new posts

Each folder here is one hosted post, published to `releases.hexokit.com` and shown in the app's corner card and Help → What's new. Names starting with `_` are reserved and never treated as posts. Two of them have roles of their own:

- `_shared/` holds the common stylesheet and script. Its files are validated and published with every site build.
- `_templates/` holds drafts to start from. They are validated like posts, must stay `draft`, and appear only in the local preview.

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
| `<meta name="hexokit:status">` | `draft` or `published`. |
| `<meta name="robots">` | `noindex`. |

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

The corner card shows the newest unread release post that is newer than the reader's newest read post, up to the minor they are running. That is at most one card per upgrade. Every published post stays in Help → What's new.

## Voice

Short, dry and specific. The title is a joke or a plain statement, the teaser is one or two sentences, and a few item rows carry `tooltag` labels. See `_templates/` and `welcome/`.

## Workflow

1. Copy a `_templates/` draft into the new post folder and keep `hexokit:status` at `draft`.
2. Run `just whats-new-preview`. It serves the drafts and prints the `just dev` command with `VITE_WHATS_NEW_BASE` set; start the app with it and open Help → What's new.
3. After review, flip the status to `published`. The post ships on the next Pages deploy from `main`.

`TestWhatsNewSourceTree` validates this whole tree as part of the backend test suite.
