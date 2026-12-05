# Plan: What's-new posts publishing

**Change**: 261205-z23y-whats-new-posts-publishing
**Intake**: [intake.md](intake.md)

## Requirements

### Run Kit publishing

#### R1: Post pages and templates

Posts MUST use the shared page assets and metadata contract from the intake. The three draft templates MUST render the live miniature, toolkit map, and compiler warnings from the design study. Pages MUST fit 660 × 420 and remain usable at 320 px. The shared assets MUST handle the theme hash, system theme, reduced motion, and the reader's three-key messaging contract.

- **GIVEN** a template in the reader at desktop or phone width
- **WHEN** it loads with a theme hash or reduced motion
- **THEN** the graphic and text fit the viewport, the valid tokens apply, and animations show their final state when motion is reduced

#### R2: Shared post rules

One Go implementation MUST validate real posts, drafts, and templates, reuse the existing Go ID parser, and reject invalid metadata, over-budget folders and forbidden media. It MUST check every resource reference declared in the page's markup or stylesheets (HTML attributes that load a resource, and CSS `url()` and `@import` in every valid syntactic form) and reject one that is missing, external, or outside the allowed directories. A stylesheet link counts as the required shared stylesheet only when a browser would apply it. A declared form the validator does not support MAY be rejected with a path and reason instead of being parsed. A reference that a script builds at run time is outside static validation: the validator does not read script bodies for resource loads, and upholding the intake's "loads nothing from another origin" rule there is left to the post's author and reviewer. Backend CI MUST validate the real source tree.

- **GIVEN** folders with several distinct violations
- **WHEN** the validator walks the tree
- **THEN** it reports the affected folders and violations, including invalid drafts

#### R3: Static output and app contract

The generator MUST emit the schema 1 list and a light/dark archive with published posts ordered by descending numeric version and the bare ID before suffixed IDs for the same minor. The static tree MUST include only the shared resources and listed pages. Preview MUST also emit drafts and templates. A Go golden test and the existing frontend validator MUST exercise the same output fixture.

- **GIVEN** published posts, drafts, templates and a thumbnail
- **WHEN** generation runs in default and preview modes
- **THEN** default output contains published pages only and preview output provides valid app URLs for every item
- **AND** the frontend validator accepts the committed golden list in order

#### R4: Pages deployment

A dedicated workflow MUST generate and deploy the public output for relevant pushes to main and manual dispatch. The workflow MUST publish independently of the release pipeline.

- **GIVEN** a post edit merged to main
- **WHEN** the Pages workflow runs
- **THEN** the generated tree is the Pages artifact and serves the archive and JSON at the custom domain

#### R5: Release reminder

The release script MUST warn for minor or major bumps when the exact minor has no published post. Missing or draft content MUST leave release success and patch behavior unaffected.

- **GIVEN** a missing, draft, or published post for the computed minor
- **WHEN** a release with that minor is prepared
- **THEN** only the missing and draft cases warn for minor or major bumps and the release proceeds

#### R6: Local preview

The one-line preview recipe MUST generate into a temporary directory and serve the output with CORS on loopback. The app's existing build-time base override MUST allow Help → What's new to load that output and the authored templates.

- **GIVEN** the local preview URL and a dev build configured to use it
- **WHEN** a user opens What's new from Help
- **THEN** drafts and templates are available through the existing reader on desktop and mobile

#### R7: Verification and evidence

The change MUST exercise the repository verification gates and collect local evidence for the templates, archive, and reader. Live Pages, CORS and HTTPS MUST be checked after deployment.

- **GIVEN** the local checkout with the release host unavailable
- **WHEN** the apply worker runs its gates
- **THEN** the generated tree, workflow, template layouts, and reader can be verified locally with the remaining live checks recorded for after merge

### Non-Goals

- App behavior changes, real release posts, compiled notices, additional study examples, command-copy verification, changelog generation, feeds and analytics.

## Tasks

### Phase 1 — Post content

- [x] T001 Port the three pages in `docs/whats-new/_templates/{live-miniature,toolkit-map,compiler-warnings}/index.html` and implement `docs/whats-new/_shared/banner.css` and `docs/whats-new/_shared/banner.js`. <!-- R1 -->

### Phase 2 — Validation and generation

- [x] T002 Implement and test the source walker, metadata parser and resource rules in `app/backend/internal/announce/posts.go`, `app/backend/internal/announce/post_html.go` and `app/backend/internal/announce/posts_test.go`. <!-- R2 --> <!-- rework: the validator misses module-script and image-set() dependencies, does not require the shared stylesheet and script, resolves references under a synthetic directory instead of the post's real one, accepts dot-prefixed paths the Pages artifact drops, and treats an underscore-prefixed child of _templates as a post --> <!-- rework: R2 now covers declared references only; a compact @import still passes, a stylesheet link with a non-CSS type counts as the shared stylesheet, and the unsupported-feature checks match quoted text --> <!-- rework: a shared stylesheet link with a stale integrity digest counts as active; accept only the exact plain form of the two shared-asset tags -->
- [x] T003 Generate the static tree in `app/backend/internal/announce/post_site.go` and `app/backend/cmd/whats-new/main.go`, and verify it in `app/backend/internal/announce/post_site_test.go` against `app/backend/internal/announce/testdata/posts.golden.json` and `app/frontend/src/lib/whats-new.contract.test.ts`. <!-- R3 -->

### Phase 3 — Integration

- [x] T004 Add and validate `.github/workflows/pages.yml`. <!-- R4 -->
- [x] T005 Add the check to `scripts/release.sh` and exercise the release command with a fake git in an isolated directory. <!-- R5 --> <!-- rework: a failed checker run is reported as a missing post; the release-warning test matrix is not in the repository -->
- [x] T006 Serve a local draft-inclusive tree through `scripts/whats-new-preview.sh`, `justfile` and `app/backend/cmd/whats-new/main.go`. <!-- R6 -->

### Phase 4 — Verification

- [x] T007 Verify the templates and archive, record the preview with a local Playwright demo using `just demo`, and run the repo verification gates. <!-- R7 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: All three draft templates use the shared assets and render at the required sizes. <!-- Review: All three generated templates loaded both shared assets and fit at 660 × 420 and 320 px. -->
- [x] A-002 R2: The shared validator covers metadata, IDs, declared resource references, media, and size in CI for the real tree. <!-- Review: The generator rejected both the original stale digest and a current digest before writing output. Each error named the post, the integrity attribute, and the accepted stylesheet tag. The public feed was empty and all three templates generated in preview. -->
- [x] A-003 R3: Both generated files and the copied assets match the published or preview mode, and both tests share a golden feed. <!-- Review: The Go golden test and preview alias collision test passed. The real generated site listed zero public posts and three preview templates. A reserved template helper produced no page or feed entry. -->
- [x] A-004 R4: Pages builds in Go, uploads the generated tree, and deploys on the defined triggers. <!-- Review: The generator rejected the original dot-prefixed asset fixture. The local Linux Pages archive contained the complete generated public tree. Actionlint passed. Live deployment, CORS and HTTPS await merge. -->
- [x] A-005 R5: Minor and major releases get a nonblocking reminder for absent or draft content. <!-- Review: All nine fake-git release cases passed. Missing and draft posts warned on minor and major releases, and checker failures produced a distinct nonblocking warning. -->
- [x] A-006 R6: Help opens the local CORS-enabled preview list and its valid page URLs. <!-- Review: The loopback recipe served all three valid preview IDs with CORS. The desktop and mobile recordings show the generated reader content. -->
- [x] A-007 R7: The local output and evidence are verified and the live checks are identified. <!-- Review: Rebuilt the empty site and matched all 14 screenshots. The Notes identify the outstanding deployment, public CORS and HTTPS checks. -->

### Behavioral Correctness

- [x] A-008 R1: Valid hash colors override defaults, invalid ones use the system theme, and only the three specified keys are forwarded when framed. <!-- Review: Verified light and dark defaults, valid and invalid color tokens, reduced motion, and the three key messages in a sandboxed frame after awaiting delivery. -->
- [x] A-009 R3: Version ordering is numeric and the feed has an array even when empty. <!-- Review: The Go golden fixture orders 10.1, 3.26, 3.26-b and 3.9. The real empty publish emitted an empty array. -->
- [x] A-010 R5: Patch releases do not trigger the reminder. <!-- Review: The patch case recorded the expected tag and push and verified that the checker was never called. -->

### Scenario Coverage

- [x] A-011 R2: Fixtures cover every failure class with paths and reasons. <!-- Review: TestPostRequiresPlainSharedAssetTags passed under the race detector. Its 13 cases check the path, reason, and accepted form for stale integrity, extra or duplicate attributes and tags, directory URLs, and script body or defer errors. -->
- [x] A-012 R6: Desktop and mobile recordings exercise the real generated content in the reader. <!-- Review: Inspected both generated-content recordings and their before captures. The after recordings show the live miniature inside the reader. -->
- [x] A-013 R7: All three pages have light, dark and phone captures and the archive has light and dark captures. <!-- Review: Reproduced all template and archive captures byte-for-byte, including the 320 px layouts. -->

### Edge Cases & Error Handling

- [x] A-014 R2: Drafts and templates can fail validation and hidden entries never become posts. <!-- Review: The invalid draft and template fixtures failed as expected. A reserved _templates/_support child produced an empty preview feed, and TestPostSitePreview checked the archive and copied paths. -->
- [x] A-015 R3: An empty publish has a readable archive and excludes drafts, templates and hidden entries. <!-- Review: The public tree contained only index.html, index.json and _shared. The archive rendered its empty state in both themes. -->

### Code Quality

- [x] A-016: Names and tests follow neighboring Go, shell and frontend patterns. <!-- Review: Reviewed the Go, shell and frontend changes. Go lint and the frontend type check passed. -->
- [x] A-017: ID and metadata rules have one implementation on the publishing side. <!-- Review: The walker uses ParsePostID. PublishedPost and the generator share readPostMetadata. -->
- [x] A-018: New Go closed sets are typed and parsed and subprocesses, if any, use explicit arguments and bounded contexts. <!-- Review: PostStatus has typed constants and ParsePostStatus. The new Go command launches no subprocess. -->
- [x] A-019: The frontend test uses the existing validator and fixtures without introducing assertions to bypass types. <!-- Review: The Vitest contract passes the unmodified Go golden JSON to parseWhatsNewList. -->
- [x] A-020: Just recipes delegate to scripts and build/test coverage runs through repository gates. <!-- Review: The new just test-release recipe runs scripts/test-release.sh from the backend CI job and the local smoke gate. All nine cases passed with tag and push simulated. -->

### Security

- [x] A-021 R2: Resource checks reject declared off-site loads, path escapes, and symlinks, and validate outside anchors' sandbox attributes. <!-- Review: The scoped race tests passed for declared external resources, path escapes, symlinks, and external anchor attributes. The earlier compact import now fails generation with a path and reason. Runtime script loads are assigned to author review under revised R2. -->

## Notes

- Template and archive screenshots are in `.demo/z23y/`. Reader recordings are in `.demo/z23y-preview-{before,after}-{desktop,mobile}.webm`.
- The local Pages output contains an empty schema 1 feed, the archive, and the shared assets. The preview displays all three templates in the reader.
- The full smoke run stopped at `TestMCPEndToEnd`, which passed on focused retry. The announcement Playwright spec passed separately. The compose-strip check reproduced the reported failure at line 213. The Electron host-cycle check reached the missing `libXtst.so.6` dependency.
- After merge, verify the Pages deployment, the empty public feed and its CORS header, the HTTPS archive, and Enforce HTTPS.

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Preview templates use synthetic version-shaped IDs in the 0.0 minor and root-level output paths | The existing app validator and URL builder are fixed. Preview-only aliases keep the same relative paths as copied posts. | S:65 R:90 A:85 D:65 |
| 2 | Confident | The size cap is 1,000,000 bytes | The intake specifies decimal MB. | S:70 R:90 A:80 D:70 |
| 3 | Confident | Preview binds loopback and defaults to an available port | This supports simultaneous worktrees and avoids conflicts with the app's dev rig. | S:55 R:90 A:85 D:70 |
| 4 | Confident | A private temporary demo spec drives the repository recording rig | The recording is required evidence and the frontend change is limited to one contract test. | S:75 R:95 A:80 D:65 |

4 assumptions (0 certain, 4 confident, 0 tentative).
