# Plan: Migrate HexoKit Org References to `shllai/*` (H1)

**Change**: 261218-6xt7-shllai-org-migration
**Intake**: `intake.md`

## Requirements

### Runtime & Infrastructure: GitHub Org Migration

#### R1: Desktop installer, pinned tmux, VAPID subscriber, and desktop package metadata target `shllai/*`
`internal/desktop.DefaultRepo` MUST be `"shllai/hexokit"`. `scripts/ensure-pinned-tmux.sh` MUST default `RK_TMUX_DOWNLOAD_BASE_URL` to `"https://github.com/shllai/tmux/releases/download"`. `internal/push`'s `vapidSubscriber` MUST be `"https://github.com/shllai/hexokit"`. `app/desktop/package.json`'s `homepage` MUST be `"https://github.com/shllai/hexokit"`. Pinned-tmux comments in `configs/tmux/pinned-version.env`, `scripts/ensure-pinned-tmux.sh`, `justfile`, `scripts/test-backend.sh`, `scripts/test-backend-race.sh`, `scripts/test-demo.sh`, and `app/backend/tests/demo/retire-tmux-shim.demo` MUST reference `shllai/tmux`.

- **GIVEN** a caller invoking `desktop.New().ResolveRelease(ctx, "")` or `ResolveRelease(ctx, "3.13.0")`
- **WHEN** the GitHub Releases API request is issued
- **THEN** the request path is `/repos/shllai/hexokit/releases/latest` (or `/repos/shllai/hexokit/releases/tags/v3.13.0`)
- **AND** `scripts/ensure-pinned-tmux.sh` downloads from `https://github.com/shllai/tmux/releases/download` when `RK_TMUX_DOWNLOAD_BASE_URL` is unset

### CLI Surface: Install Hints & Help Copy

#### R2: Retire deprecated `brew install sahil87/tap/gig` hints and migrate CLI repo links
All missing-`gig` CLI error and doctor hint strings (`app/backend/cmd/xk/doctor_gig.go`, `app/backend/internal/gigfacts/events.go`, `app/backend/internal/gigfacts/hint.go`) MUST replace `(brew install sahil87/tap/gig)` with `shll install gig (https://shll.ai/install)`. `app/backend/cmd/xk/riff.go` help and missing-`wt` error copy MUST reference `https://github.com/shllai/wt`. `app/backend/cmd/xk/operator_hooks.go` example copy MUST reference `--repo shllai/hexokit`. Matching Go unit tests MUST assert the updated strings.

- **GIVEN** a host without `gig` or `wt` on `PATH`
- **WHEN** a user runs `xk doctor`, `xk mux process`, `xk agent setup`, or `xk riff`
- **THEN** the missing-`gig` diagnostic recommends `shll install gig (https://shll.ai/install)` (with zero `brew install sahil87/tap/gig` text)
- **AND** the missing-`wt` diagnostic and `xk riff --help` point to `https://github.com/shllai/wt`

### UI & What's New: In-App Help Links & Archive

#### R3: In-app docs URLs and What's New pages use `shllai/hexokit` and `https://shll.ai/link`
`NOTIFICATIONS_HELP_URL` in `app/frontend/src/components/global-chrome.tsx` MUST be `"https://github.com/shllai/hexokit/blob/main/docs/site/notifications.md"`. `STATUS_DOT_DOCS_URL` in `app/frontend/src/components/sidebar/row-flyout-card.tsx` MUST be `"https://github.com/shllai/hexokit/blob/main/docs/site/status-dot.md"`, and `app/frontend/tests/e2e/row-flyout.spec.ts` MUST assert that URL. `app/backend/internal/announce/archive.html` footer MUST link to `https://github.com/shllai/hexokit`. `docs/whats-new/4.0/index.html` MUST reference `https://shll.ai/link` instead of `https://hexokit.com/link`.

- **GIVEN** a user viewing the Notifications settings help link, a sidebar window flyout card docs link, the What's New archive footer, or the 4.0 What's New page
- **WHEN** those links render
- **THEN** GitHub links point to `https://github.com/shllai/hexokit/...`
- **AND** the 4.0 What's New host-linking command uses `https://shll.ai/link`

### Documentation & Project Metadata

#### R4: Published docs and project metadata point to `shllai/*` and direct `shll` installs
`README.md`, `docs/site/{gui,notifications,cron-schedule-kinds,status-dot,workflows,agent-hooks,telemetry,install}.md`, `fab/project/constitution.md`, and `fab/project/context.md` MUST migrate `sahil87/{hexokit,wt,gig,fab-kit,tmux}` to `shllai/{hexokit,wt,gig,fab-kit,tmux}` and `sahil87/shll` to `shllai/shll-cli`. Stale "via Homebrew" / `brew install sahil87/tap/hexokit` new-install or upgrade prose in `README.md` and `docs/site/install.md` MUST be updated to `shll` direct-release prose (`https://shll.ai/install`), while preserving historical `sahil87/tap/{rk,run-kit,hexokit}` keg names in the legacy formula migration callout (`docs/site/install.md`).

- **GIVEN** a reader following `README.md` or any `docs/site/*.md` guide
- **WHEN** they follow repo links, badge links, raw image URLs, or install/upgrade instructions
- **THEN** every toolkit repository link resolves under `github.com/shllai/*` (with `shllai/shll-cli` for `shll`)
- **AND** no new-install instruction directs users to `brew install sahil87/tap/...` or `https://hexokit.com/{install,link}`

### Guardrails & Verification

#### R5: Preserve binding non-changes and verify via tests and CLI demo
`selfpath.BrewFormula` (`app/backend/internal/selfpath/selfpath.go:45`) MUST remain `"sahil87/tap/hexokit"`. Go `module` paths and `github.com/sahil87/shll/src/telemetry v0.2.1` imports in `app/backend/go.mod`, `app/backend/go.sum`, and Go imports MUST remain untouched. `appId: ai.shll.run-kit` in `app/desktop/electron-builder.yml` and all files under `app/desktop/src/` MUST remain untouched. A CLI demo at `app/backend/tests/demo/shllai-org-migration.demo` MUST exercise the changed `xk` CLI help/hint output for Before/After PR evidence.

- **GIVEN** the completed H1 diff
- **WHEN** `just lint`, `just test-backend-race`, `just test-pinned-tmux`, `just test-frontend`, `just build`, and `just demo shllai-org-migration --before` run
- **THEN** all checks pass
- **AND** `selfpath.BrewFormula`, Go `telemetry` imports, `electron-builder.yml` `appId`, and `app/desktop/src/` are unchanged

### Non-Goals

- Migrating Go module paths or `github.com/sahil87/shll/src/telemetry v0.2.1` imports — explicitly deferred to a coordinated cross-repo phase.
- Moving `sahil87/homebrew-tap` or renaming `selfpath.BrewFormula` — the tap is deprecated/frozen under `sahil87` and legacy Cellar detection must keep recognizing `sahil87/tap/hexokit`.
- Churning unrelated synthetic test fixtures (`prstatus_test.go`, `status-bar.test.tsx`, `workspace-launcher.spec.ts`, etc.) or `app/desktop/src/` comments.

## Tasks

### Phase 2: Core Implementation

- [x] T001 [P] Migrate runtime & script org references: `app/backend/internal/desktop/desktop.go` (`DefaultRepo = "shllai/hexokit"`), `app/backend/internal/desktop/release_test.go`, `app/backend/internal/push/send.go` (`vapidSubscriber`), `scripts/ensure-pinned-tmux.sh`, `configs/tmux/pinned-version.env`, `app/desktop/package.json` (`homepage`), and pinned-tmux comments in `justfile`, `scripts/test-backend.sh`, `scripts/test-backend-race.sh`, `scripts/test-demo.sh`, `app/backend/tests/demo/retire-tmux-shim.demo` <!-- R1 -->
- [x] T002 [P] Retire deprecated `brew install sahil87/tap/gig` hints and update CLI help/examples: `app/backend/cmd/xk/doctor_gig.go`, `app/backend/internal/gigfacts/events.go`, `app/backend/internal/gigfacts/hint.go`, `app/backend/cmd/xk/riff.go`, `app/backend/cmd/xk/operator_hooks.go`, plus matching tests `app/backend/cmd/xk/doctor_test.go`, `app/backend/cmd/xk/gig_facts_test.go`, `app/backend/internal/gigfacts/gigfacts_test.go` <!-- R2 -->
- [x] T003 [P] Migrate in-app UI & What's New archive links: `app/frontend/src/components/global-chrome.tsx` (`NOTIFICATIONS_HELP_URL`), `app/frontend/src/components/sidebar/row-flyout-card.tsx` (`STATUS_DOT_DOCS_URL`), `app/frontend/tests/e2e/row-flyout.spec.ts`, `app/backend/internal/announce/archive.html`, and `docs/whats-new/4.0/index.html` (`https://shll.ai/link`) <!-- R3 -->

### Phase 4: Polish

- [x] T004 [P] Update published docs and project metadata to `shllai/*` and direct `shll` prose: `README.md`, `docs/site/{gui,notifications,cron-schedule-kinds,status-dot,workflows,agent-hooks,telemetry,install}.md`, `fab/project/constitution.md`, and `fab/project/context.md` <!-- R4 -->

### Phase 3: Integration & Edge Cases

- [x] T005 Add CLI demo `app/backend/tests/demo/shllai-org-migration.demo`, verify all binding non-change guardrails, and run `just lint`, `just test-backend-race`, `just test-pinned-tmux`, `just test-frontend`, `just build`, and `just demo shllai-org-migration --before` <!-- R5 -->

## Acceptance

### Functional Completeness

- [ ] A-001 R1: `desktop.DefaultRepo` is `"shllai/hexokit"`, `push.vapidSubscriber` is `"https://github.com/shllai/hexokit"`, `scripts/ensure-pinned-tmux.sh` defaults `RK_TMUX_DOWNLOAD_BASE_URL` to `"https://github.com/shllai/tmux/releases/download"`, `app/desktop/package.json` `homepage` is `"https://github.com/shllai/hexokit"`, and pinned-tmux comments reference `shllai/tmux`
- [ ] A-002 R2: `doctor_gig.go`, `gigfacts/events.go`, and `gigfacts/hint.go` emit `shll install gig (https://shll.ai/install)` with no `brew install sahil87/tap/gig` string; `riff.go` references `https://github.com/shllai/wt`; `operator_hooks.go` references `--repo shllai/hexokit`
- [ ] A-003 R3: `NOTIFICATIONS_HELP_URL`, `STATUS_DOT_DOCS_URL`, `row-flyout.spec.ts`, and `archive.html` point to `https://github.com/shllai/hexokit/...`; `docs/whats-new/4.0/index.html` uses `https://shll.ai/link`
- [ ] A-004 R4: `README.md`, `docs/site/*.md`, `fab/project/constitution.md`, and `fab/project/context.md` use `shllai/*` (`shllai/shll-cli` for `shll`, `shllai/tmux` for `tmux`) and direct `shll` / `https://shll.ai/install` prose without directing new installs to `brew install sahil87/tap/...`

### Behavioral Correctness

- [ ] A-005 R1: `desktop` release unit tests verify `/repos/shllai/hexokit/releases/latest` and `/repos/shllai/hexokit/releases/tags/v3.13.0`; `just test-pinned-tmux` passes
- [ ] A-006 R2: `doctor_test.go`, `gig_facts_test.go`, `gigfacts_test.go`, and `events_test.go` pass against the updated `shll install gig (https://shll.ai/install)` hint format
- [ ] A-007 R5: `selfpath.BrewFormula` remains `"sahil87/tap/hexokit"`, `go.mod`/`go.sum`/Go imports keep `github.com/sahil87/shll/src/telemetry v0.2.1`, `electron-builder.yml` keeps `appId: ai.shll.run-kit`, and `app/desktop/src/` is untouched

### Scenario Coverage

- [ ] A-008 R5: `just lint`, `just test-backend-race`, `just test-pinned-tmux`, `just test-frontend`, and `just build` all succeed
- [ ] A-009 R5: `app/backend/tests/demo/shllai-org-migration.demo` runs cleanly under `just demo shllai-org-migration --before` showing Before (`sahil87/*`, `brew install sahil87/tap/gig`) vs After (`shllai/*`, `shll install gig (https://shll.ai/install)`)

### Edge Cases & Error Handling

- [ ] A-010 R4: Legacy formula migration note in `docs/site/install.md` retains historical `sahil87/tap/{rk,run-kit,hexokit}` keg identifiers (not falsely renamed to `shllai/tap/*`) while pointing reinstalls to `https://shll.ai/install`

### Code Quality

- [ ] A-011 Pattern consistency: All edits follow existing file formatting, Go/TS/shell style, and concise comment conventions without comment narration
- [ ] A-012 No unnecessary duplication: No new helper abstractions or unrelated fixture churn introduced

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Execute in LIGHT lane (5 tasks ≤ 5) per `_pipeline.md` § Step 1 | H1 is a focused, well-specified org migration with 5 logical tasks; apply and hydrate run inline, review runs in a separate subagent | S:95 R:95 A:95 D:95 |
| 2 | Confident | CLI demo tests `xk riff --help`, missing-`wt` `xk riff` error, and missing-`gig` `xk mux process` error using the isolated CLI rig | Exercises the exact user-visible CLI output changed in R2 deterministically without needing network access or live daemons | S:75 R:95 A:85 D:75 |

2 assumptions (1 certain, 1 confident, 0 tentative).
