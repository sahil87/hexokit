# Intake: What's-new Posts Go Live With Their Release

**Change**: 261207-7l0t-whats-new-posts-live-with-release
**Created**: 2026-12-07

## Origin

> if we release a version say "a.b.c". If there any release notofiction that's still a draft with version <= "a.b.c", it shoudl automatically get "undrafted". There should be a script to do this mechanically. ANd this should be a part of the release process.

Conversational. The session began by hand-publishing the 3.29 post after v3.29.0 shipped (PR #1316, a one-line `hexokit:status` flip). The user asked for this to happen automatically on release. Two designs were compared:

1. **Commit flip in `release.sh`**: a Go command rewrites `draft` → `published` for posts whose minor is ≤ the new version, `release.sh` commits it, tags that commit, and pushes with `git push --atomic`. This needs an extra `gh workflow run pages.yml` step in `release.yml`, because a push made with `GITHUB_TOKEN` does not start other workflows.
2. **Build-time rule (chosen)**: no commit. The Pages build reads the latest release tag and publishes every release post whose minor is ≤ that version.

The user chose the build-time rule. They then added: "it would also make sense not to call the folder containing the notification 'drafts' — as that is not what they any longer represent." The agreed answer is to drop the `hexokit:status` field entirely, so release posts have no status at all. The folder name (`3.30/`) already says when a post goes live.

A sibling change (telemetry notice as a strip under the top bar, separate from What's new) was split out on purpose. It touches the frontend `pickAnnouncement` path, and this change does not.

## Why

**Problem**: a release post becomes visible only when someone remembers to flip `<meta name="hexokit:status" content="draft">` to `published` and merge that to `main` after the release ships. 3.28 shipped without a post. 3.29 needed a manual follow-up PR (#1316) the day after release. The README already defines the rule ("Keep posts as drafts until their minor ships"), so the flip is pure bookkeeping, and people forget it.

**Consequence if not fixed**: release posts keep going live late or not at all. The app hides posts newer than the running minor, so a late flip means users who already upgraded get no card for that release until the next feed refresh after the flip lands.

**Why this approach**:
- The tag is already the version's source of truth. `scripts/release.sh` is documented as tag-driven and "does NOT modify any tracked files". The build-time rule keeps it that way.
- No commits from scripts to `main`, and no bot pushes.
- The Pages workflow can be chained after the Release workflow with one `workflow_run` trigger. That trigger fires for both release paths (local `just release` tag push and the manual "Release" workflow), because the Release run itself is started by a person, not by `GITHUB_TOKEN`.
- Posts go live after the binaries and the GitHub Release exist, not at the moment the tag is pushed.
- Dropping the status field removes a value that would otherwise be wrong: with a build-time rule, a file saying `draft` could be live.

**Rejected**: commit flip in `release.sh`. It breaks the tag-only design of `release.sh`, needs a `gh workflow run` workaround for the manual release path, and adds a direct push to `main` from a script. Its one advantage, repo files matching what's live, is achieved here by having no status in the files at all. Also rejected: renaming the status values (e.g. `upcoming`/`live`), which only repeats what the folder name says, and an "upcoming" folder, which would need a script to move files at release (a commit again).

## What Changes

### 1. Liveness rule (Go, `app/backend/internal/announce/`)

A post is **live** in a public build when:

- it is a release post (`MAJOR.MINOR` or `MAJOR.MINOR-suffix`, via `ParsePostID`) and its minor is ≤ the released version's `MAJOR.MINOR` (numeric major/minor compare; reuse `releaseParts` from `registry.go`), **or**
- it is the welcome post (`WelcomePostID`, always live).

Templates under `_templates/` are never live. They appear only in preview builds, as today.

Patch versions count: `--released-through 3.30.1` makes `3.30` and `3.30-foo` live. A post whose minor is above the released version is "upcoming" and is left out of the feed, the archive `index.html` and the copied page tree.

Sketch of the filter replacing `case !includeDrafts && post.meta.status != PostPublished:` in `buildPostSite` (`post_site.go`):

```go
// live reports whether a post belongs in a public build for the released version.
func live(post postSource, released [3]int) bool {
    if post.id == WelcomePostID {
        return true
    }
    return post.minor != "" && minorAtOrBelow(post.minor, released)
}
```

`WritePostSite` / `buildPostSite` take the released version instead of relying on per-post status. The `includeDrafts` boolean becomes an "upcoming" preview mode. The exact signature is the planner's call: one option is a small options struct, `{Released string; Upcoming bool}`. A public build (not upcoming) with an empty or unparseable released version is an error, never "publish nothing" or "publish everything".

### 2. Drop `hexokit:status`

- Remove `PostStatus`, `PostDraft`, `PostPublished` and `ParsePostStatus` (`posts.go`), and the `hexokit:status` field read in `post_html.go` (~line 124).
- **Validator**: a post or template that still declares `<meta name="hexokit:status">` fails validation with a clear message, e.g. `3.30: hexokit:status is no longer used; a release post goes live when its minor is released`. This stops the old idea from coming back through copied heads.
- Remove the template rule "templates must keep hexokit:status draft" (`posts.go` ~line 131).
- Remove the `<meta name="hexokit:status" ...>` line from every page under `docs/whats-new/`: `3.28`, `3.29`, `3.30`, `welcome`, and each `_templates/*/index.html`.
- `PublishedPost(source, id)` becomes an existence check. Rename it to `PostExists`, or similar, returning whether `{id}/index.html` exists for an exact release minor.

### 3. `cmd/whats-new` flags (`app/backend/cmd/whats-new/main.go`)

| Before | After | Meaning |
|---|---|---|
| `--output DIR` | `--output DIR --released-through X.Y.Z` | Public build: release posts with minor ≤ `X.Y` plus welcome. `--released-through` is required unless `--upcoming` is set. A leading `v` is accepted (`v3.29.0`). |
| `--drafts` | `--upcoming` | Preview build: every release post regardless of version, plus templates (`0.0-templateN` IDs), plus welcome. Does not need `--released-through`. |
| `--check-published MINOR` (prints `published`/`unpublished`) | `--check-post MINOR` (prints `present`/`missing`) | Used by `release.sh` to warn when a minor or major release has no post folder. |

`--drafts` and `--check-published` are removed, not aliased. Their only callers are in this repo: `scripts/whats-new-preview.sh` and `scripts/release.sh`.

### 4. Pages workflow (`.github/workflows/pages.yml`)

```yaml
on:
  push:
    branches: [main]
    paths: [...]                 # unchanged list
  workflow_run:
    workflows: [Release]         # name: Release in release.yml
    types: [completed]
  workflow_dispatch:
```

- Job guard: keep `github.ref == 'refs/heads/main'` for push/dispatch, and for `workflow_run` require `github.event.workflow_run.conclusion == 'success'`. A `workflow_run` job runs against the default branch (`main`), which is the branch posts deploy from.
- Checkout with `fetch-depth: 0` (tags needed).
- Build step:

```yaml
- name: Generate archive and feed
  working-directory: app/backend
  run: |
    latest="$(git tag -l 'v*' --sort=-v:refname | head -n1)"
    [ -n "$latest" ] || { echo "no release tag found" >&2; exit 1; }
    go run ./cmd/whats-new --output ../../_site --released-through "$latest"
```

  **Every** build, including ordinary doc-edit pushes to `main`, derives the latest tag. Otherwise a doc-only deploy would take down posts that went live through a release. No tag → fail the build (fail closed).
- The `git tag --sort=-v:refname` lookup matches `release.sh`'s own "current version" lookup. Pre-release tags (`v3.30.0-rc1`) are not part of the current release scheme. If the planner finds any, it should exclude them, e.g. `grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$'`.
- If the shell logic grows past a few lines, move it into a `scripts/` file (Constitution VIII is about the justfile, but the same "logic in scripts" spirit applies).

### 5. `release.sh` warning

The current minor/major-bump check (`scripts/release.sh` ~lines 97–115) calls `--check-published` and warns `no published what's-new post for X.Y`. It becomes `--check-post`, and the warning text becomes:

```
warning: no what's-new post for 3.31 (docs/whats-new/3.31/). Releasing anyway.
```

The checker-failure warning stays (`could not check for a what's-new post ...`). Patch bumps still skip the check. `release.sh` still never modifies tracked files. Update `scripts/test-release.sh`: fixtures write posts without a status, the "draft" case becomes "folder missing", and the expected warning strings change.

### 6. Preview

`scripts/whats-new-preview.sh` passes `--upcoming` instead of `--drafts`. `just whats-new-preview` is unchanged for the user.

### 7. Authoring guide (`docs/whats-new/_README.md`)

- Required head fields table: remove the `hexokit:status` row, and add a line saying the field is rejected.
- `_templates/` description: "starting points", not "drafts". They are never published.
- Planning rule 3 ("Keep posts as drafts until their minor ships") becomes: **a release post goes live automatically when its minor is released.** The Pages build runs after every successful Release and publishes every post whose minor is ≤ the latest release tag. Merge a post whenever it's ready. To hold one back, don't merge it yet, or move it to a later minor's folder.
- "Who sees what": the "A post can take up to a day to appear" bullet stays. Add that the public archive lists a post once its release ships.
- Workflow section: step 1 copies a template (no status to keep). Step 2 is the preview (which shows upcoming posts). Step 3 "flip the status to published" is replaced by "merge it; it goes live with its release".
- The Graphics section mentions `3.28`–`3.30` as examples. Leave it.

### 8. Tests

- `posts_test.go` / `post_site_test.go`:
  - liveness at, below and above the released minor, including a suffixed post and a patch version (`3.30.1`)
  - welcome always live
  - templates only in `--upcoming`
  - a `hexokit:status` field is rejected in a post and in a template
  - a public build with no or invalid released version errors
  - `PostExists`/`--check-post` for a missing folder, a present folder, and a non-minor ID
- `TestWhatsNewSourceTree` keeps validating the real tree, now with no status fields.
- `posts.golden.json` / `TestPostSiteGolden`: regenerate if fixtures change. The feed JSON shape (`schema`, `generated_at`, `posts[{id,title,teaser,thumb}]`) is unchanged, and `whats-new.contract.test.ts` on the frontend consumes it.
- `scripts/test-release.sh` per § 5.
- No frontend behavior changes. The app keeps hiding posts newer than the running minor.

## Affected Memory

- `run-kit/announcements`: (modify) Hosted post authoring: no `hexokit:status`, the field is rejected, templates are starting points. Hosted feed: a public build lists release posts with minor ≤ the released version, plus welcome. `--upcoming` preview. Add a Design Decision: release-derived liveness over a status field or a commit flip.
- `run-kit/build-and-release`: (modify) What's new publishing: the `workflow_run` trigger after Release, the latest-tag derivation on every build, fail closed with no tag, the `--released-through` flag. Release post reminder: `--check-post`, the "no what's-new post" wording. Preview: `--upcoming`.

## Impact

- **Go**: `app/backend/internal/announce/{posts.go,post_html.go,post_site.go}` and their tests, `testdata/posts.golden.json` (if fixtures change), `app/backend/cmd/whats-new/main.go`.
- **CI**: `.github/workflows/pages.yml` (trigger, checkout depth, build step).
- **Scripts**: `scripts/release.sh`, `scripts/test-release.sh`, `scripts/whats-new-preview.sh`.
- **Content**: every `docs/whats-new/*/index.html` and `docs/whats-new/_templates/*/index.html` loses its status meta line. `docs/whats-new/_README.md` is rewritten as in § 7.
- **No frontend change**, no API or socket change, no daemon behavior change. The published site's content for today's tag set is unchanged: v3.29.0 is latest, so 3.28, 3.29 and welcome are live and 3.30 is not.
- **PR evidence**: no UI change, so evidence is `No evidence: ...` for UI. If the plan wants to show the change, include a local generator run showing which posts a `--released-through v3.29.0` build lists.
- **Open PR #1316** (flips 3.29 to `published`) touches the same meta line in `docs/whats-new/3.29/index.html`. Whichever merges second removes or resolves that line. If #1316 has merged, this change just deletes the line.

## Open Questions

- None blocking. Exact Go signatures and the shape of the `WritePostSite` options are left to the plan.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Build-time rule: the Pages build publishes release posts whose minor ≤ the latest release tag; no commit from release tooling | Discussed — user chose this over the commit-flip design | S:95 R:80 A:90 D:95 |
| 2 | Certain | Drop `hexokit:status` entirely; no "draft" concept for posts | Discussed — user: not "drafts" any longer; agreed answer was removing the field | S:90 R:75 A:85 D:90 |
| 3 | Confident | Validator rejects a leftover `hexokit:status` field rather than ignoring it | Proposed in discussion so the old idea can't come back through copied heads; user didn't object | S:75 R:85 A:80 D:70 |
| 4 | Certain | `pages.yml` gains `workflow_run` on Release (success only), and every build derives the latest tag with `fetch-depth: 0`, failing closed without one | Discussed — the trigger is what makes both release paths deploy; deriving on every build prevents doc-only deploys from taking posts down | S:90 R:85 A:90 D:90 |
| 5 | Certain | Flag renames: `--drafts`→`--upcoming`, `--check-published`→`--check-post` (prints present/missing); no aliases | Discussed — proposed in the design and accepted; callers are only in-repo scripts | S:85 R:90 A:85 D:85 |
| 6 | Certain | Welcome post is always live; templates only in `--upcoming` builds | Welcome has no minor and is currently published; templates are never public today | S:90 R:90 A:95 D:90 |
| 7 | Confident | Patch versions count (`3.30.1` makes `3.30` live); comparison is by major/minor only | Follows the agreed "minor ≤ released version" rule; README says patch releases get no post of their own | S:80 R:90 A:85 D:85 |
| 8 | Confident | `release.sh` stays tag-only; its reminder warns only when the post folder is missing | Follows from no status; keeps the documented "does not modify tracked files" contract | S:80 R:90 A:85 D:85 |
| 9 | Confident | Holding back an unfinished post = don't merge it, or move it to a later minor | Discussed as the escape hatch; no third status added | S:75 R:90 A:80 D:80 |
| 10 | Confident | Exclude pre-release-looking tags from the latest-tag lookup only if they exist | Current scheme has only `vX.Y.Z` tags; defensive filter is cheap | S:70 R:90 A:80 D:75 |

10 assumptions (5 certain, 5 confident, 0 tentative, 0 unresolved).
