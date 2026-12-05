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

One Go implementation MUST validate real posts, drafts, and templates, reuse the existing Go ID parser, and reject invalid metadata, over-budget folders, forbidden media, and local resource references that are missing, external, or outside the allowed directories. Backend CI MUST validate the real source tree.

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

- [x] T002 Implement and test the source walker, metadata parser and resource rules in `app/backend/internal/announce/posts.go`, `app/backend/internal/announce/post_html.go` and `app/backend/internal/announce/posts_test.go`. <!-- R2 -->
- [x] T003 Generate the static tree in `app/backend/internal/announce/post_site.go` and `app/backend/cmd/whats-new/main.go`, and verify it in `app/backend/internal/announce/post_site_test.go` against `app/backend/internal/announce/testdata/posts.golden.json` and `app/frontend/src/lib/whats-new.contract.test.ts`. <!-- R3 -->

### Phase 3 — Integration

- [x] T004 Add and validate `.github/workflows/pages.yml`. <!-- R4 -->
- [x] T005 Add the check to `scripts/release.sh` and exercise the release command with a fake git in an isolated directory. <!-- R5 -->
- [x] T006 Serve a local draft-inclusive tree through `scripts/whats-new-preview.sh`, `justfile` and `app/backend/cmd/whats-new/main.go`. <!-- R6 -->

### Phase 4 — Verification

- [x] T007 Verify the templates and archive, record the preview with a local Playwright demo using `just demo`, and run the repo verification gates. <!-- R7 -->

## Acceptance

### Functional Completeness

- [ ] A-001 R1: All three draft templates use the shared assets and render at the required sizes.
- [ ] A-002 R2: The shared validator covers metadata, IDs, resource references, media, and size in CI for the real tree.
- [ ] A-003 R3: Both generated files and the copied assets match the published or preview mode, and both tests share a golden feed.
- [ ] A-004 R4: Pages builds in Go, uploads the generated tree, and deploys on the defined triggers.
- [ ] A-005 R5: Minor and major releases get a nonblocking reminder for absent or draft content.
- [ ] A-006 R6: Help opens the local CORS-enabled preview list and its valid page URLs.
- [ ] A-007 R7: The local output and evidence are verified and the live checks are identified.

### Behavioral Correctness

- [ ] A-008 R1: Valid hash colors override defaults, invalid ones use the system theme, and only the three specified keys are forwarded when framed.
- [ ] A-009 R3: Version ordering is numeric and the feed has an array even when empty.
- [ ] A-010 R5: Patch releases do not trigger the reminder.

### Scenario Coverage

- [ ] A-011 R2: Fixtures cover every failure class with paths and reasons.
- [ ] A-012 R6: Desktop and mobile recordings exercise the real generated content in the reader.
- [ ] A-013 R7: All three pages have light, dark and phone captures and the archive has light and dark captures.

### Edge Cases & Error Handling

- [ ] A-014 R2: Drafts and templates can fail validation and hidden entries never become posts.
- [ ] A-015 R3: An empty publish has a readable archive and excludes drafts, templates and hidden entries.

### Code Quality

- [ ] A-016: Names and tests follow neighboring Go, shell and frontend patterns.
- [ ] A-017: ID and metadata rules have one implementation on the publishing side.
- [ ] A-018: New Go closed sets are typed and parsed and subprocesses, if any, use explicit arguments and bounded contexts.
- [ ] A-019: The frontend test uses the existing validator and fixtures without introducing assertions to bypass types.
- [ ] A-020: Just recipes delegate to scripts and build/test coverage runs through repository gates.

### Security

- [ ] A-021 R2: Resource checks reject off-site loads, path escapes, and symlinks, and validate outside anchors' sandbox attributes.

## Notes

- Template and archive screenshots are in `.demo/z23y/`. Reader recordings are in `.demo/z23y-preview-{before,after}-{desktop,mobile}.webm`.
- The local Pages output contains an empty schema 1 feed, the archive, and the shared assets. The preview displays all three templates in the reader.
- The full smoke run stopped at `TestMCPEndToEnd`, which passed on focused retry. The announcement Playwright spec passed separately. The compose-strip check reproduced the reported failure at line 213. The Electron host-cycle check reached the missing `libXtst.so.6` dependency.
- After merge, verify the Pages deployment, the empty public feed and its CORS header, the HTTPS archive, and Enforce HTTPS.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Preview templates use synthetic version-shaped IDs in the 0.0 minor and root-level output paths | The existing app validator and URL builder are fixed. Preview-only aliases keep the same relative paths as copied posts. | S:65 R:90 A:85 D:65 |
| 2 | Confident | The size cap is 1,000,000 bytes | The intake specifies decimal MB. | S:70 R:90 A:80 D:70 |
| 3 | Confident | Preview binds loopback and defaults to an available port | This supports simultaneous worktrees and avoids conflicts with the app's dev rig. | S:55 R:90 A:85 D:70 |
| 4 | Confident | A private temporary demo spec drives the repository recording rig | The recording is required evidence and the frontend change is limited to one contract test. | S:75 R:95 A:80 D:65 |

4 assumptions (0 certain, 4 confident, 0 tentative).
