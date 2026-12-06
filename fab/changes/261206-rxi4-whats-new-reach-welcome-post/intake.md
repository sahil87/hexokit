# Intake: What's-new reach for new installs and skipped minors, plus a welcome post

**Change**: 261206-rxi4-whats-new-reach-welcome-post
**Created**: 2026-12-06

## Origin

> rxi4 (backlog id in fab/backlog.md). Extra instruction from the user: once the welcome post is authored, show the user the sample Welcome post (render/present it) and wait for their approval before finishing.

Backlog item `[rxi4]` (2026-12-06, from the banner-planning discussion):

> What's-new reach for new installs and skipped minors, plus a welcome post. Today pickAnnouncement (app/frontend/src/lib/announcements.ts) shows a hosted post only when its minor equals the running minor, so a fresh install or an upgrade that skips minors (e.g. 3.27 → 3.37) sees nothing automatic except undismissed compiled notices; older posts sit in Help → What's new history only. (1) Fallback: when the running minor has no post (or its post is read), surface the newest UNREAD post from an earlier minor in the corner card. Decide the look-back window (all earlier minors vs the last N), how the per-minor read suppression applies (today any read mark for a minor silences that minor), whether reading a fallback post counts for its own minor only, and the 64-post cap on read marks in announcements.json. (2) Welcome post for fresh installs: a one-time hosted post shown after the must-see telemetry notice, covering the basics (workspaces/groups/tabs, the ⌘K palette, the ⌘J operator drawer, starting an agent) and ending with `rk tutorial`. Needs: an ID outside the release-minor ID pattern (MAJOR.MINOR with an optional -suffix) (generator, Go validator, frontend whats-new.ts filter and history ordering all key on it) or a reserved suffix; a fresh-install signal that existing upgraders do not trip (e.g. no announcements.json marks at first slot, or telemetry-notice first_shown_at set this session — decide and persist); its place in Help history. Author the welcome post itself in docs/whats-new/ in the same change (house voice, 660×420 page, theme-aware graphic). Update docs/whats-new/_README.md and docs/memory/run-kit/announcements.md. From the 2026-12-06 banner-planning discussion.

Interaction: conversational `/fab-new`. During intake the agent drafted the welcome post, rendered it at 660 × 420 in light and dark and at 320 px wide (headless screenshots, plus a live preview via `rk present` showing all three frames in reader-style iframes with fragment theme tokens), and the user **approved it as is**. The user then answered four decision questions, choosing the recommended option each time:

1. **Welcome post**: approved as is (HTML reproduced verbatim below; ship it with `hexokit:status` = `published`).
2. **Fallback rule**: "Newer than last read". Show the newest unread release post that is newer than the newest read release post, up to the running minor. One card per upgrade, with no chain walking back through older posts.
3. **Fresh-install signal**: "First-ever mark". When the daemon writes the first mark into an `announcements.json` that holds none, it also persists a welcome-pending flag. The user accepted the caveat that an upgrader from before 3.26.4 (no marks yet) also gets the welcome post.
4. **Placement and ID**: "Corner card, ID `welcome`". A reserved non-numeric post ID `welcome`, shown through the ordinary corner card or ticker after the telemetry notice is dismissed, ranked above release posts. It is first (oldest) in Help history, with a "Welcome" chip instead of a version.

Rejected alternatives (from the questions): chaining through all earlier minors (a fresh install would walk the whole archive one card at a time); a last-N-minors window; requiring an otherwise empty state home for the fresh-install signal (fragile, because an install that ran sessions before the UI opened looks like an upgrader); auto-opening the reader for the welcome post (two dialogs back to back); the ID `0.0-welcome` (fits the regex but still needs chip special-casing and squats on the `0.0` range used by preview templates).

## Why

1. **Problem.** `pickAnnouncement` only offers a hosted post whose minor equals the running minor (`postMinor(item.id) === slot.minor`). An install that upgrades across several minors (3.27 → 3.37) sees a post only if 3.37 itself has one, and a brand-new install sees nothing but the compiled telemetry notice. Everything else sits in Help → What's new, which new users don't know exists. New users also get no orientation at all: nothing tells them what a workspace, group or tab is, that ⌘K is the complete action registry, that ⌘J opens the operator drawer, or that `rk tutorial` exists.
2. **Consequence of not fixing.** The hosted what's-new pipeline (authoring, validator, Pages feed, reader) reaches only users who upgrade minor by minor. First-run users bounce off a dense UI with no pointer to the guided tour.
3. **Why this approach.** "Newer than the newest read post" yields at most one automatic card per upgrade and needs no new durable state, because it derives from the existing `posts_read` list. It also makes the 64-mark cap harmless, since only the newest read mark matters and the cap keeps the newest marks by read time. The welcome post reuses the whole hosted pipeline (authoring, validation, feed, reader, iframe theming) instead of adding a compiled onboarding surface, which fits Constitution IV (Minimal Surface Area). A persisted daemon-side flag keeps the fresh-install decision durable before it is acknowledged (Constitution II), instead of a browser-side guess that a second browser or a reload could get wrong.

## What Changes

### 1. Fallback selection in `pickAnnouncement` (frontend)

File: `app/frontend/src/lib/announcements.ts`.

Selection order becomes:

1. **Newest undismissed compiled notice** (unchanged: `firstUnreadNotice(slot)`).
2. **Welcome post**, when `slot.whats_new && slot.welcome` and the ambient feed contains a post with ID `welcome` (see § 2).
3. **Release post (new rule):** requires `slot.whats_new` and a nonempty `slot.minor`, as today. Let
   - `release(id)` = the ID is a release post ID (not `welcome`), and `postMinor(id)` is its `MAJOR.MINOR`;
   - `newestRead` = the highest `postMinor` (by `compareVersions`, numeric major/minor) among `slot.posts_read` entries that are release IDs, or none if there are none;
   - candidate = the **first post in feed order** (the feed is already newest first, with the bare ID before suffixed IDs within a minor) such that `release(post.id)`, `compareVersions(postMinor(post.id), slot.minor) <= 0`, and (`newestRead` is none OR `compareVersions(postMinor(post.id), newestRead) > 0`).
   - Return it as `{ type: "post", post }`, or `null`.

This keeps today's behavior as a special case. If the running minor has an unread post and nothing newer than it has been read, that post is the first candidate in feed order. Any read mark for the running minor, suffixed or not, makes `newestRead >= running`, so it suppresses everything, as today. New behavior:

| Situation | Today | After |
|---|---|---|
| Upgrade 3.27 → 3.37, read 3.27's post, posts exist for 3.30 and 3.36, none for 3.37 | nothing | 3.36's post. After reading it, nothing (newestRead = 3.36). |
| Same, but 3.37 has a post | 3.37's post | 3.37's post. After reading it, nothing. |
| Fresh install on 3.37 with no reads (after the welcome post is read) | 3.37's post only if it exists | the newest release post ≤ 3.37 |
| Read 3.36, running 3.37, which has two posts `3.37` and `3.37-b` | `3.37` once, then silenced | `3.37` (bare first). After reading it, silenced (unchanged). |
| Dev build (`minor === ""`) | nothing | nothing (unchanged) |

Read marks: reading a fallback post records its own ID only (the existing `POST /api/announcements/posts/{id}/read`). The "counts for its own minor" question disappears, because the rule compares against the newest read minor. The 64-mark cap (`newestPostMarks`, keeping the newest by read time) needs no change. Help paging still leaves marks alone, so browsing old posts in Help doesn't move `newestRead`.

`announcement-preview.tsx` and the provider (`app/frontend/src/contexts/announcements-context.tsx`) keep their existing behavior for whatever `pickAnnouncement` returns: Read or dismiss on a hosted preview records the post as read.

### 2. Reserved welcome post ID `welcome`

A single reserved ID, exactly `welcome`, accepted alongside the release pattern `^[0-9]{1,3}\.[0-9]{1,4}(?:-[a-z0-9]{1,16})?$`. Define it once per language as a named constant (Go: e.g. `announce.WelcomePostID = "welcome"`; TS: e.g. `WELCOME_POST_ID` in `lib/whats-new.ts`).

**Go (`app/backend/internal/announce/`)**
- `registry.go`: `ParsePostID(id)` keeps returning `(minor, ok)` for release IDs. Add a separate predicate (e.g. `ValidPostID(id) bool` = release ID OR `id == WelcomePostID`). Callers that validate shape (the post read route in `app/backend/api/announcements.go`, the source-tree validator in `posts.go`, the generator in `post_site.go`) accept `welcome`. Code that needs a minor treats `welcome` explicitly instead of passing it through `ParsePostID`.
- `post_site.go` `comparePosts`: `welcome` sorts **after every release post** (last in the newest-first `index.json`, i.e. oldest). The archive `index.html` lists it last, labelled `Welcome` where release entries show their version.
- `posts.go` validator: `docs/whats-new/welcome/` is a valid post directory, under all the same rules (head fields, shared assets, budget, resource checks). Preview template IDs (`0.0-templateN`) are unaffected.
- `TestPostSiteGolden` / `posts.golden.json` gain a `welcome` fixture entry (the frontend's `whats-new.contract.test.ts` consumes the same golden file).

**Frontend**
- `lib/whats-new.ts`: `isPostID` accepts `welcome`. The feed parser keeps it, and history and selection treat it specially.
- `lib/announcements.ts`:
  - `postMinor` is only meaningful for release IDs. Add an `isReleasePostID`-style helper so `welcome` never enters minor comparisons.
  - `announcementVersion(item)` returns `"Welcome"` for the welcome post, so the preview's version chip reads **Welcome**.
  - `announcementHistory`: the welcome post is **always included** (it is not subject to the `<= running minor` filter) and is placed **first** (oldest), before all release posts and notices.
- Old clients drop the `welcome` feed entry as an invalid ID ("drops invalid entries"), so publishing it to `releases.hexokit.com` is safe for installs that predate this change.

### 3. Fresh-install signal, persisted by the daemon

File: `app/backend/internal/announce/store.go` (schema stays `1`; the change is additive).

- `state` gains an optional top-level field `welcome_pending_at` (`*time.Time`, `json:"welcome_pending_at,omitempty"`).
- **Trigger ("first-ever mark")**: inside the existing locked `update` (fresh load → mutate → atomic write), when a `shown`, `dismiss` or `read` mutation runs against a loaded state with **zero `entries` and zero `posts`** and no `welcome_pending_at`, the same write also sets `welcome_pending_at = now` (UTC). For a fresh install that first mark is the telemetry notice's `shown`, because the notice auto-opens the reader on the first slot. An install that has ever recorded any mark never trips it. A missing, malformed or unknown-schema file loads as empty marks today, so it counts as "no marks" (deleting the file re-arms the welcome post, which is acceptable).
- **Clear**: `MarkRead("welcome")` records the post mark as usual **and removes `welcome_pending_at` in the same write**, so later eviction of the `welcome` read mark by the 64-mark cap can't resurrect the post.
- **Slot**: the host-global `announcements` slot on `/ws/state` gains `welcome: bool` = `welcome_pending_at` present. The frontend `parseAnnouncementSlot` reads it as an optional boolean that defaults to `false` when absent, so an older daemon means no welcome post.
- Durable before acknowledged (Constitution II): the flag is written in the same atomic write as the mark that triggers it, before the route returns `200`.
- The welcome post stays subject to `announcements.whats_new`. With the setting off, it isn't fetched or shown, and the flag persists until the setting is turned on or the post is read.

Resulting first-run sequence: the first slot arrives → the telemetry notice auto-opens in the reader → `shown` (first-ever mark sets `welcome_pending_at`, slot broadcasts `welcome: true`) → the user closes the reader → `dismiss` → `pickAnnouncement` returns the welcome post as the corner card (or ticker on mobile and native-guest layouts) with a **Welcome** chip → Read opens it in the reader, or dismiss marks it read; either clears the flag → later ambient loads fall through to the release-post rule.

### 4. The welcome post page (approved by the user)

Create `docs/whats-new/welcome/index.html` with **exactly** the HTML below (user-approved in the intake conversation; the only change from the reviewed draft is `hexokit:status` `draft` → `published`). It uses only the two shared asset declarations plus an inline `<style>` block (allowed by the validator, whose resource checks also apply to `<style>`), and no images or external resources. It fits the 660 × 420 reader viewport in light and dark, stays usable at 320 px (the step list hides below 440 px), and under `prefers-reduced-motion` rests with the palette hidden, the drawer up, the agent tab visible and every step label lit. Feed title: `Welcome. Here is where everything is.` (37 code points ≤ 80). Teaser: 130 code points ≤ 160.

Facts the copy relies on (verified during intake): workspace = tmux server, group = tmux session, tab = tmux window (`docs/memory/run-kit/rk-riff.md` § Agent Presets; the sidebar session card reads `Group <name>`); ⌘K is the complete action registry (Constitution V); ⌘J toggles the operator quake drawer (`docs/memory/run-kit/ui/quake-terminal.md`); the palette action label `Agent: Spawn` exists (`app/frontend/src/app.tsx`, id `agent-spawn`, registered when a session is current); `rk tutorial` opens the agent-run guided tour (`app/backend/cmd/rk/tutorial.go`). If any label changes before merge, update the copy to match.

```html
<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Welcome. Here is where everything is.</title>
  <meta name="description" content="Tabs live in groups, groups live in workspaces, and ⌘K finds the rest. Four things to know, then rk tutorial for the long version.">
  <meta name="hexokit:status" content="published">
  <meta name="robots" content="noindex">
  <link rel="stylesheet" href="../_shared/banner.css">
  <script src="../_shared/banner.js" defer></script>
  <style>
    .welcome .stage { min-height: 0; padding: 10px; gap: 26px; }
    .welcome .wm { width: min(290px, 60%); aspect-ratio: 16 / 9; }
    .welcome .wm .mini-side { flex-basis: 34%; gap: 3px; padding: 6px 5px; }
    .welcome .wm .mini-side i { display: none; }
    .wm-row {
      display: block;
      padding: 0 3px;
      border-radius: 2px;
      color: var(--bn-muted);
      font: 9px / 1.45 ui-monospace, monospace;
      white-space: nowrap;
      overflow: hidden;
    }
    .wm-row.ws { color: var(--bn-fg); font-weight: 600; }
    .welcome .items { margin-bottom: 6px; }
    .wm-row.grp { padding-left: 7px; }
    .wm-row.tab { padding-left: 13px; }
    .wm-row.agent { color: var(--bn-accent); animation: wm-agent 12s ease-in-out infinite; }
    .wm-tree { animation: wm-tree 12s ease-in-out infinite; border-radius: 3px; }
    .wm-palette {
      position: absolute;
      top: 14%;
      left: 50%;
      width: 64%;
      translate: -50% 0;
      display: grid;
      gap: 3px;
      padding: 5px;
      border: 1px solid var(--bn-accent);
      border-radius: 4px;
      background: var(--bn-bg);
      box-shadow: 0 4px 14px color-mix(in srgb, var(--bn-fg) 18%, transparent);
      font: 9px / 1.4 ui-monospace, monospace;
      opacity: 0;
      animation: wm-palette 12s ease-in-out infinite;
    }
    .wm-palette b { color: var(--bn-fg); font-weight: 400; border-bottom: 1px solid var(--bn-line); padding-bottom: 2px; }
    .wm-palette span { color: var(--bn-muted); }
    .wm-palette span:nth-of-type(1) { color: var(--bn-fg); background: color-mix(in srgb, var(--bn-accent) 16%, transparent); }
    .welcome .wm .mini-drawer { left: 34%; animation-name: wm-drawer; animation-duration: 12s; }
    .wm-steps { display: grid; flex: none; gap: 6px; margin: 0; padding: 0; list-style: none; }
    .wm-steps li {
      display: flex;
      align-items: center;
      gap: 8px;
      color: var(--bn-muted);
      font-size: 11px;
      animation: wm-step 12s ease-in-out infinite;
      animation-delay: calc(var(--step) * 3s);
    }
    .wm-steps .key { width: 30px; height: 30px; font-size: 12px; animation: none; border-bottom-width: 3px; }

    @keyframes wm-step {
      0%, 25%, 100% { color: var(--bn-muted); }
      3%, 22% { color: var(--bn-fg); }
    }
    @keyframes wm-tree {
      0%, 25%, 100% { box-shadow: none; }
      3%, 22% { box-shadow: inset 0 0 0 1px var(--bn-accent); }
    }
    @keyframes wm-palette {
      0%, 26%, 50%, 100% { opacity: 0; transform: translateY(-3px); }
      29%, 47% { opacity: 1; transform: none; }
    }
    @keyframes wm-drawer {
      0%, 51%, 75%, 100% { transform: translateY(-105%); }
      55%, 71% { transform: translateY(0); }
    }
    @keyframes wm-agent {
      0%, 76% { opacity: 0; }
      80%, 98% { opacity: 1; }
      100% { opacity: 0; }
    }

    @media (max-width: 440px) {
      .welcome .stage { min-height: 150px; }
      .wm-steps { display: none; }
      .welcome .wm { width: min(260px, 88%); }
    }
    @media (prefers-reduced-motion: reduce) {
      .wm-row.agent { opacity: 1; }
      .wm-palette { opacity: 0; }
      .welcome .wm .mini-drawer { transform: translateY(-105%); }
      .wm-steps li { color: var(--bn-fg); }
    }
  </style>
</head>
<body>
  <main class="banner welcome">
    <div class="stage" role="img" aria-label="A miniature HexoKit window. The sidebar lists a workspace, its groups and their tabs. The command palette opens with Command K, the operator drawer drops with Command J, and a new agent tab appears.">
      <div class="mini wm">
        <div class="mini-top"></div>
        <div class="mini-body">
          <div class="mini-side">
            <div class="wm-tree">
              <span class="wm-row ws">workspace</span>
              <span class="wm-row grp">▾ api</span>
              <span class="wm-row tab">zsh</span>
              <span class="wm-row tab">tests</span>
              <span class="wm-row grp">▾ web</span>
              <span class="wm-row tab">dev</span>
              <span class="wm-row tab agent">✦ claude</span>
            </div>
          </div>
          <div class="mini-terminal">
            <i style="width:60%"></i><i style="width:82%"></i><i style="width:45%"></i>
            <i style="width:70%"></i><i style="width:30%"></i><i style="width:52%"></i>
          </div>
          <div class="mini-drawer"><i style="width:35%"></i><i style="width:55%"></i><i style="width:25%"></i></div>
          <div class="wm-palette" aria-hidden="true">
            <b>› agent</b>
            <span>Agent: Spawn</span>
            <span>Agent: Next waiting</span>
          </div>
        </div>
      </div>
      <ol class="wm-steps" aria-hidden="true">
        <li style="--step:0"><kbd class="key">▾</kbd>the tree</li>
        <li style="--step:1"><kbd class="key">⌘K</kbd>everything</li>
        <li style="--step:2"><kbd class="key">⌘J</kbd>the operator</li>
        <li style="--step:3"><kbd class="key">✦</kbd>an agent</li>
      </ol>
    </div>
    <h1>Welcome. Here is where everything is.</h1>
    <p>Agents run in tmux and outlive this browser tab. Four things, then the tour.</p>
    <ul class="items">
      <li><span class="tooltag">tree</span><span>A workspace is a tmux server. Its groups are sessions, its tabs windows.</span></li>
      <li><span class="tooltag">⌘K</span><span>Every action is in the palette. If one is missing, that is our bug.</span></li>
      <li><span class="tooltag">⌘J</span><span>The operator drawer: the agent that keeps an eye on the other agents.</span></li>
      <li><span class="tooltag">agent</span><span><b>Agent: Spawn</b> in the palette starts one in a new tab.</span></li>
    </ul>
    <p class="wm-end">For the long version, run <code>rk tutorial</code> in any tab. An agent gives the tour.</p>
  </main>
</body>
</html>
```

### 5. Authoring guide `docs/whats-new/_README.md` (new)

There is no `docs/whats-new/_README.md` today. Create one (the leading `_` keeps it reserved, so it is neither validated as a post nor published). Keep it short. It covers:

- **Folder = post ID.** A release post uses `MAJOR.MINOR` (for example `3.38/`), or `MAJOR.MINOR-suffix` for a second post in the same minor. `welcome/` is the one reserved non-release ID: the fresh-install welcome post, shown once after the telemetry notice and first in Help history. Don't create other non-numeric folders.
- **Required head fields**: `<title>` (≤ 80 code points), `<meta name="description">` (≤ 160), `<meta name="hexokit:status">` `draft|published`, `<meta name="robots" content="noindex">`, plus exactly one `../_shared/banner.css` link and one `../_shared/banner.js` deferred script (the exact forms from `docs/memory/run-kit/announcements.md` § Hosted post authoring).
- **Page shape**: fits 660 × 420 and stays usable at 320 px wide. Theme through the `--bn-*` variables (the reader passes `mode`, `bg`, `fg`, `muted`, `line`, `accent` in the fragment). Reduced motion must leave a meaningful resting state. Graphics should be HTML, CSS or SVG. Media is WebP or SVG images with alt text, or WebM with poster, `muted`, `playsinline`, `loop`. Budget 1,000,000 bytes per post directory. No external resources. Outside links use `target="_blank" rel="noopener"`.
- **Who sees what**: a post reaches the corner card when it is the newest unread release post newer than the reader's newest read post, up to their running minor (§ 1). Everything published stays in Help → What's new.
- **Voice**: short, dry, specific. A title that is a joke or a plain statement, one or two sentences of teaser, a few item rows with `tooltag` labels. See `_templates/` and `welcome/`.
- **Workflow**: start from a `_templates/` draft, preview with `just whats-new-preview` (it prints the `just dev` command with `VITE_WHATS_NEW_BASE`, then use Help → What's new), keep `draft` until reviewed, flip to `published` to ship on the next Pages deploy from `main`. `TestWhatsNewSourceTree` validates the tree in the backend suite.

### 6. Tests

- `app/frontend/src/lib/announcements.test.ts`: cover the table in § 1, welcome priority (notice > welcome > release), welcome ignored when `slot.welcome` is false or the feed lacks it, `announcementVersion` → `"Welcome"`, history placing welcome first and always included, and `parseAnnouncementSlot` defaulting `welcome` to `false`.
- `lib/whats-new` tests and contract test: `welcome` is a valid ID, and the golden includes it last.
- `app/backend/internal/announce/store_test.go`: first-ever mark sets `welcome_pending_at`; a store with existing marks does not; `MarkRead("welcome")` clears it in the same write; the 64-cap eviction of the welcome mark does not re-arm it; the snapshot or slot reports `welcome`.
- `app/backend/api/announcements_test.go`: `POST /api/announcements/posts/welcome/read` returns `200`, and other non-release IDs still return `400`.
- `posts_test.go` / `post_site_test.go`: `welcome/` validates, and the feed and archive put it last with the `Welcome` label.
- Playwright `app/frontend/tests/e2e/announcements.spec.ts` (with intent comments per the constitution): the fresh-install flow (telemetry notice → close → Welcome corner card → Read) and the skipped-minor fallback card. Evidence per the constitution's PR Evidence section uses `just demo` (an `announcements.demo.ts` already exists under `app/frontend/tests/demo/`), desktop and mobile viewports, Before/After.

## Affected Memory

- `run-kit/announcements`: (modify) the new selection order (notice → welcome → newest unread release post newer than the newest read post, up to the running minor), the reserved `welcome` post ID and its feed, archive and history placement, the `welcome_pending_at` store field with its first-ever-mark trigger and clear-on-read, the slot's `welcome` flag, and the `docs/whats-new/_README.md` authoring guide.
- `run-kit/api-and-sockets`: (modify) the host-global `announcements` slot shape gains `welcome`, and the post read route accepts the reserved `welcome` ID.
- `run-kit/architecture/backend-packages`: (modify) only if its `internal/announce` summary enumerates store fields or post-ID rules. Otherwise leave it alone.

## Impact

- **Backend**: `app/backend/internal/announce/{registry.go,store.go,posts.go,post_site.go}` and tests, plus golden `testdata`; `app/backend/api/announcements.go` (+ test); the slot publisher that builds `{minor, whats_new, entries, posts_read}` (it gains `welcome`).
- **Frontend**: `app/frontend/src/lib/{announcements.ts,whats-new.ts}` + tests, `components/announcement-preview.tsx` (the chip goes through `announcementVersion`), `contexts/announcements-context.tsx` (only if candidate handling needs it), and the e2e spec, fixture `_announcements.ts` and demo.
- **Content**: `docs/whats-new/welcome/index.html` (new, published) and `docs/whats-new/_README.md` (new). The Pages workflow redeploys on merge to `main` because `docs/whats-new/` changed.
- **Compatibility**: old clients ignore the `welcome` feed entry (invalid ID → dropped). Old daemons ignore and, on rewrite, drop `welcome_pending_at` (downgrade only loses the pending flag). The schema number is unchanged.
- **No new routes, settings or surfaces** (Constitution IV, IX).

## Open Questions

- None blocking. The four design questions from the backlog were answered in the intake conversation (see Origin).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Welcome post HTML is the user-approved draft reproduced verbatim in § 4, shipped with `hexokit:status` = `published` | Asked — user chose "Approve as is" after viewing the live light/dark/320 px preview | S:95 R:85 A:95 D:95 |
| 2 | Certain | Fallback rule: newest unread release post newer than the newest read release post, up to the running minor; one card per upgrade | Asked — user chose "Newer than last read (Recommended)" over chaining or last-N | S:95 R:80 A:90 D:95 |
| 3 | Certain | Fresh-install signal: daemon sets `welcome_pending_at` in the same locked write as the first-ever mark into a mark-less `announcements.json`; pre-3.26.4 upgraders also see the post | Asked — user chose "First-ever mark (Recommended)" and accepted the caveat | S:95 R:75 A:90 D:90 |
| 4 | Certain | Reserved post ID `welcome`, ordinary corner card/ticker after the telemetry notice is dismissed, ranked above release posts, first in Help history with a "Welcome" chip | Asked — user chose "Corner card, ID `welcome` (Recommended)" | S:95 R:80 A:90 D:95 |
| 5 | Certain | 64-mark cap stays unchanged | Follows from #2 (only the newest read minor matters and the cap keeps the newest marks) and from clearing `welcome_pending_at` on read | S:85 R:90 A:90 D:90 |
| 6 | Confident | Store schema stays `1` with an additive optional `welcome_pending_at`; the slot gains an optional `welcome` bool defaulting to false client-side | Additive fields keep old and new daemons and clients interoperable; a schema bump would wipe marks on downgrade | S:70 R:75 A:80 D:75 |
| 7 | Confident | `welcome` is clamped by `announcements.whats_new` like any hosted post; with the setting off the flag persists unshown | It is a hosted post fetched from the Pages feed, and the setting governs ambient hosted fetches | S:65 R:85 A:80 D:75 |
| 8 | Confident | Feed and archive order `welcome` last (oldest); the archive labels it "Welcome" | Mirrors the Help-history placement the user chose; old clients drop it as an invalid ID | S:70 R:90 A:80 D:80 |
| 9 | Confident | Create a new `docs/whats-new/_README.md` (it doesn't exist yet) as a short authoring guide | The backlog asks to "update" it; there is nothing to update, so this creates it, and the `_` prefix keeps it out of validation and publishing | S:75 R:95 A:80 D:80 |
| 10 | Confident | Welcome copy relies on the `Agent: Spawn` palette label, ⌘K, ⌘J and `rk tutorial` as verified in code and memory today | Verified during intake (`app.tsx` agent-spawn, `quake-terminal.md`, `tutorial.go`); apply must keep the copy in sync if labels move | S:80 R:90 A:85 D:85 |

10 assumptions (5 certain, 5 confident, 0 tentative, 0 unresolved).
