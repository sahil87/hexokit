# Plan: What's-new Posts Go Live With Their Release

**Change**: 261207-7l0t-whats-new-posts-live-with-release
**Intake**: `intake.md`

## Requirements

### announce: Release-derived liveness

#### R1: Public builds publish by released version
A public post-site build SHALL include the welcome post always, and SHALL include a release post only when its `MAJOR.MINOR` is numerically at or below the released version's `MAJOR.MINOR`. Templates SHALL appear only in an upcoming (preview) build. A public build SHALL fail when the released version is empty or unparseable.

- **GIVEN** posts `3.29/`, `3.30/`, `3.30-foo/`, and `welcome/` with no status field
- **WHEN** a public build runs with `--released-through v3.29.0`
- **THEN** the feed lists `3.29` and `welcome`, and omits `3.30` and `3.30-foo`
- **AND** the archive page and copied page tree contain exactly the same set

#### R2: The `hexokit:status` field is removed and rejected
The generator SHALL NOT read or honor `hexokit:status`, and SHALL reject a post or template that still declares it, with a message naming the field and the new rule. The post metadata SHALL carry only title and teaser.

- **GIVEN** a post whose head still contains `<meta name="hexokit:status" content="draft">`
- **WHEN** the tree is validated
- **THEN** validation fails with `hexokit:status is no longer used; a release post goes live when its minor is released`
- **AND** the same page with the meta line removed validates

#### R3: The `whats-new` CLI expresses the two build modes and the presence check
The command SHALL accept `--released-through X.Y.Z` (leading `v` allowed) for a public build, `--upcoming` for a preview build of every release post plus templates, and `--check-post MINOR` printing `present` or `missing`. `--drafts` and `--check-published` SHALL be removed without aliases. `--released-through` SHALL be required unless `--upcoming` is set.

- **GIVEN** the generator binary
- **WHEN** it runs with `--output DIR` and no `--released-through` and no `--upcoming`
- **THEN** it exits non-zero and names the missing released version
- **AND** `--check-post 3.26` prints `present` for an existing folder and `missing` for an absent one

### CI: Pages deploy follows the release

#### R4: Pages deploys after every successful Release and on ordinary pushes
The Pages workflow SHALL trigger on pushes to `main` (existing path filter), on `workflow_run` completion of the `Release` workflow (success conclusion only), and on manual dispatch. Every build SHALL check out full history and derive the newest `vX.Y.Z` tag, passing it as `--released-through`. The build SHALL fail closed when no such tag exists.

- **GIVEN** a successful Release run
- **WHEN** the Pages workflow starts through `workflow_run`
- **THEN** its build job runs against `main` with tags fetched, derives the latest release tag, and publishes every post at or below that minor
- **AND** a doc-only push to `main` derives the same tag, so already-live posts stay published

### Release tooling: Post reminder

#### R5: The release reminder checks for a post folder
`scripts/release.sh` SHALL, for minor and major bumps, invoke `--check-post` and warn `no what's-new post for X.Y (docs/whats-new/X.Y/). Releasing anyway.` when the folder is absent. A checker failure SHALL warn that the check could not be performed. Patch bumps SHALL skip the check and the script SHALL keep modifying no tracked files.

- **GIVEN** a minor bump to `3.31` and no `docs/whats-new/3.31/index.html`
- **WHEN** `release.sh minor` runs
- **THEN** it emits the no-post warning and still tags and pushes `v3.31.0`

### Docs and content

#### R6: Authored pages and the authoring guide match the release-derived rule
Every page and template under `docs/whats-new/` SHALL drop its `hexokit:status` meta line. `docs/whats-new/_README.md` SHALL remove the field from its required-head table (noting it is rejected), call `_templates/` starting points rather than drafts, state that a release post goes live automatically when its minor is released, and replace the publish-flip workflow step with merging.

- **GIVEN** the repository tree after this change
- **WHEN** `TestWhatsNewSourceTree` validates `docs/whats-new/`
- **THEN** no page declares `hexokit:status` and validation passes
- **AND** the README describes merging, not a status flip

### Design Decisions

#### Release-derived liveness over a status field
**Decision**: A public build publishes release posts whose minor is at or below the released version plus the welcome post; there is no per-post status.
**Why**: The release tag is already the version's source of truth. A file-side status could disagree with what is live (a file saying `draft` could be deployed), and the folder name already says when the post goes live.
**Rejected**: A `hexokit:status` flip committed by `release.sh` (breaks the tag-only release contract, needs bot pushes), renaming status values (repeats the folder name).
*Introduced by*: 261207-7l0t-whats-new-posts-live-with-release

## Tasks

### Phase 1: Core Implementation

- [x] T001 In `app/backend/internal/announce/posts.go`, delete `PostStatus`, `PostDraft`, `PostPublished`, `ParsePostStatus`, the `postMetadata.status` field, and the template "must keep status draft" rule; rename `PublishedPost` to `PostExists(source fs.FS, id string) (bool, error)` returning whether `{id}/index.html` exists for an exact release minor (`ParsePostID` exact-part check, `fs.Stat`, `fs.ErrNotExist` → false). <!-- R2 -->
- [x] T002 In `app/backend/internal/announce/post_html.go`, replace the `hexokit:status` read in `readPostMetadata` with a rejection when the field is declared: `hexokit:status is no longer used; a release post goes live when its minor is released`; drop the field assignment. <!-- R2 --> <!-- rework: reject a hexokit:status meta anywhere in the entry page (head or body), not only in the head; add a test for a body-placed tag -->
- [x] T003 In `app/backend/internal/announce/post_site.go`, replace the `includeDrafts` boolean with a `PostSiteOptions{Released string; Upcoming bool}` parameter on `WritePostSite`/`buildPostSite`; validate a public build's released version up front (empty/unparseable → error, nothing staged); add `live(post, released)` and `minorAtOrBelow` reusing `releaseParts`; include welcome always, release posts by liveness, templates only when `Upcoming`. <!-- R1 --> <!-- rework: remove the unreachable welcome branch in live() (welcome is split off before live is called) — call minorAtOrBelow directly or move the liveness check before the welcome split -->
- [x] T004 In `app/backend/cmd/whats-new/main.go`, replace `--drafts` with `--upcoming`, add `--released-through`, and replace `--check-published` with `--check-post` (prints `present`/`missing` via `announce.PostExists`); build `announce.PostSiteOptions` from the flags. <!-- R3 --> <!-- rework: add a committed test that drives public and upcoming builds through the CLI flags (--released-through, --upcoming, --check-post), e.g. a cmd/whats-new test --> <!-- rework cycle 2: CLI usage errors must keep their pre-change behavior — unknown flag and unexpected positional argument exit 2, print the flag diagnostic once, and print usage for the positional case (flag.Usage + os.Exit(2), not log.Fatal); cover both at the executable boundary (build/run the binary in the test and assert exit code + stderr) -->

### Phase 2: Integration & Edge Cases

- [x] T005 In `.github/workflows/pages.yml`, add the `workflow_run` trigger for `Release` (`types: [completed]`), keep the main-branch guard and add the success-conclusion guard for `workflow_run`, check out with `fetch-depth: 0`, and derive the newest strict `vX.Y.Z` tag before `go run ./cmd/whats-new --output ../../_site --released-through "$latest"`; fail with `no release tag found` when absent. <!-- R4 --> <!-- rework: move the strict-tag selection + no-tag failure out of the inline workflow shell into a scripts/ file called by pages.yml, and add a committed test (e.g. in scripts/test-release.sh or a sibling test script run by just) covering strict vX.Y.Z selection, version sort (v3.29.10 > v3.29.1), prerelease exclusion, and the no-tag failure --> <!-- rework cycle 2: (a) test-release recipe back to a single line delegating to one script that runs both suites, keeping the tag lookup outside the reminder test's fake-git env; (b) add scripts/latest-release-tag.sh to pages.yml push paths filter (accepted scope — intake § 4) -->
- [x] T006 In `scripts/release.sh`, switch the minor/major-bump check to `--check-post` and the warning to `warning: no what's-new post for X.Y (docs/whats-new/X.Y/). Releasing anyway.` with a missing folder reported directly and the checker-failure warning retained. In `scripts/test-release.sh`, write fixtures without a status, drop the draft/invalid-status cases, and assert the new warning strings. <!-- R5 -->
- [x] T007 In `scripts/whats-new-preview.sh`, pass `--upcoming` instead of `--drafts`. <!-- R3 -->
- [x] T008 Remove the `<meta name="hexokit:status" ...>` line from `docs/whats-new/3.28/index.html`, `3.29/index.html`, `3.30/index.html`, `welcome/index.html`, and every `docs/whats-new/_templates/*/index.html`. <!-- R6 -->

### Phase 3: Tests

- [x] T009 Update `app/backend/internal/announce/posts_test.go`: drop the status line from `goodPost`, replace the status-related validation cases with rejection cases for a post and a template, drop status-based draft conversions, and reduce `TestWhatsNewSourceTree` to the welcome-post existence check. <!-- R2 -->
- [x] T010 Update `app/backend/internal/announce/post_site_test.go`: rework `fixturePosts` without a draft concept, keep `posts.golden.json` valid via `PostSiteOptions{Released: "10.1.0"}`, switch the preview test to `Upcoming`, and add liveness coverage (above/at/below the released minor, suffixed post, patch version, welcome always), templates-only-in-upcoming, missing/invalid released version errors, and `PostExists` for a missing folder, a present folder, and a non-minor ID. <!-- R1 -->

### Phase 4: Polish

- [x] T011 Rewrite the affected sections of `docs/whats-new/_README.md` per intake §7: remove the status row and state the field is rejected, describe `_templates/` as starting points, replace planning rule 3 and the workflow's flip step with merge-and-release, and note the archive lists a post once its release ships. <!-- R6 --> <!-- rework (should-fix): clarify in _README.md that any Pages build (a docs push or manual run) uses the newest tag, so a post can go live while its Release workflow is still building or after it failed -->

## Execution Order

- T001-T003 share `app/backend/internal/announce/` and must land together before T004 compiles.
- T009 and T010 depend on T001-T003.
- T005-T008 and T011 are independent of the Go work.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `WritePostSite` takes a `PostSiteOptions{Released, Upcoming}` and a public build lists welcome plus release posts with minor ≤ the released minor.
- [x] A-002 R1: Templates are copied and listed only when `Upcoming` is set.
- [x] A-003 R2: `PostStatus`, `PostDraft`, `PostPublished`, `ParsePostStatus`, and the `postMetadata.status` field are gone, with no remaining references.
- [x] A-004 R2: A post or template declaring `hexokit:status` fails validation with the no-longer-used message.
- [x] A-005 R3: `--released-through`, `--upcoming`, and `--check-post` exist; `--drafts` and `--check-published` are gone.
- [x] A-006 R4: `pages.yml` triggers on `workflow_run` for `Release`, checks out full history, derives the latest strict `vX.Y.Z` tag, and fails closed without one.
- [x] A-007 R5: `release.sh` warns `no what's-new post for X.Y (...)` for a missing folder and still tags and pushes.
- [x] A-008 R6: Every page and template under `docs/whats-new/` has no `hexokit:status` meta line.
- [x] A-009 R6: `_README.md` documents release-derived liveness, rejected status, starting-point templates, and the merge workflow.

### Behavioral Correctness

- [x] A-010 R1: A suffixed post (`3.30-foo`) and a patch released version (`3.30.1`) follow the minor comparison.
- [x] A-011 R1: The welcome post is live in every mode, including a released version below all release posts.

### Removal Verification

- [x] A-012 R2: No `.html` under `docs/whats-new/` still contains `hexokit:status`.
- [x] A-013 R3: No script or workflow invokes `--drafts` or `--check-published`.

### Scenario Coverage

- [x] A-014 R1: Tests cover at, below, and above the released minor, the suffixed post, the patch version, and welcome-always.
- [x] A-015 R3: Tests cover `PostExists` for a missing folder, a present folder, and a non-minor ID.
- [x] A-016 R5: `just test-release` passes with the new warnings and fixtures.

### Edge Cases & Error Handling

- [x] A-017 R1: A public build with an empty or unparseable released version returns an error and creates no output.
- [x] A-018 R5: An unavailable checker still produces the could-not-check warning.

### Code Quality

- [x] A-019 Pattern consistency: New code follows the package's naming and error-wrapping patterns (`releaseParts`, `ParsePostID`, aggregated `errors.Join`).
- [x] A-020 No unnecessary duplication: Minor comparison reuses `releaseParts`; the CLI reuses `announce` rather than re-implementing checks.
- [x] A-021 Tests accompany every changed behavior (`*_test.go` alongside the package; `scripts/test-release.sh` for the shell path).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | `WritePostSite` takes `PostSiteOptions{Released string; Upcoming bool}` | Intake leaves the shape to the plan and names this option explicitly | S:85 R:85 A:90 D:85 |
| 2 | Certain | `releaseParts(minor + ".0")` supplies the minor triple for comparison | Intake directs reusing `releaseParts`; `ParsePostID` already yields `MAJOR.MINOR` | S:85 R:90 A:95 D:90 |
| 3 | Confident | `release.sh` keeps its `index.html` existence guard, reports a missing folder directly, and only invokes Go for a present post | Preserves the existing minimal-diff shape and keeps the missing-folder warning working without Go | S:70 R:85 A:85 D:80 |
| 4 | Certain | `--check-post` is a pure existence check, not a metadata validation | Intake makes `PostExists` an existence check and scopes it to the folder | S:85 R:85 A:90 D:85 |
| 5 | Confident | The golden fixture keeps `posts.golden.json` unchanged by building with `Released: "10.1.0"` | That released version includes exactly the previously published fixture set in the same order | S:65 R:90 A:85 D:80 |
| 6 | Confident | The latest-tag lookup filters to strict `vX.Y.Z` before taking the newest | Intake proposes the filter defensively; the current scheme has no pre-release tags | S:80 R:90 A:90 D:85 |
| 7 | Certain | `TestWhatsNewSourceTree` keeps only the welcome-post existence check | The tree-level status assertion has no meaning once the field is rejected by validation | S:85 R:90 A:95 D:90 |
| 8 | Certain | Preview keeps its serve behaviour; only the flag changes | Intake §6 states `just whats-new-preview` is unchanged for the user | S:85 R:90 A:95 D:90 |

8 assumptions (4 certain, 4 confident, 0 tentative).

## Deletion Candidates

- `scripts/test-release.sh:10` (`_shared` fixture copy) and `write_post`'s HTML fixture — the release checker now uses only the existence of the minor's index file. An empty index file exercises the same reminder.

## Deferred Findings

- should-fix — `app/backend/cmd/whats-new/main_test.go:139` and line 154 — Give both CLI invocations an explicit timeout. The test currently bounds only the build.
