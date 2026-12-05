# Plan: Settings Panel Shows Where Each Value Is Stored (Treatment C — Margin Marks)

**Change**: 261205-5n1y-settings-scope-margin-marks
**Intake**: [intake.md](intake.md)

## Requirements

### Settings overlay — marks and scope strip

#### R1 — Shared scope vocabulary and margin marks

Settings MUST share a named host/app/local scope type, a parser, surface-specific wording, and a mark component. A host square and solid rail use the host accent with a neutral fallback. The app uses a hexagon and double rail. Local values use a dashed circle and dotted rail. Each mark exposes its scope name to assistive technology.

- **GIVEN** a stored row and a host with the accent set to None
- **WHEN** Settings displays the row
- **THEN** a neutral square and solid rail identify host storage, and the mark exposes the host name.

#### R2 — Scope spotlight

The strip MUST show the host by name and the local scope using the wording in the intake. Compatible shells display the app first. The strip MUST use keyboard-operable pressed buttons. The selected scope dims all other rows, including unmarked rows, while keeping controls operable. Selection persists through tab changes and resets on close. At widths below 480px the strip MUST fit a single row with accessible descriptions, and stacked settings rows keep the 22px gutter. Reduced-motion settings MUST suppress dimming transitions.

- **GIVEN** Settings in a browser at 375px
- **WHEN** the viewer activates This browser with Space and changes tabs
- **THEN** non-local rows are dimmed and the two cells stay in a compact horizontal strip. Activating the same button again restores the rows.

### Settings panels — topics and storage metadata

#### R3 — General and Appearance

General MUST group Identity, Connections, Daemon, Behaviour and Notifications. Appearance MUST group Theme and colour, Titlebar when supported, and Terminal. Both panels MUST identify the stored rows and their keys as assigned in the intake. MCP endpoint and connector status are unmarked. Notifications uses host-specific wording and remains local, as does quake opacity. Terminal font follows the confirmed viewer preference capability.

- **GIVEN** General and Appearance on a compatible shell
- **WHEN** the viewer inspects Notifications, terminal font and quake opacity
- **THEN** Notifications and quake opacity carry local marks, and terminal font carries the app mark and viewer key.

#### R4 — Agents

The existing Use a preset, Presets and Dispatch boxes MUST carry host rails, including their unavailable states. Gig boxes MUST name the gig directory, and Dispatch MUST display the returned fab machine config path abbreviated to the home directory when identifiable. Dispatch row keys stay visible.

- **GIVEN** the host reports its fab system config path
- **WHEN** the viewer opens Agents
- **THEN** the gig and fab boxes identify their respective host-side stores.

#### R5 — Shortcuts

Shortcuts MUST retain its section layout. Rebindable and macro rows MUST carry local marks and keys, tmux rows carry host marks, and shell accelerators remain unmarked. Reset all stays available and the storage footer is removed.

- **GIVEN** rebindable, custom, tmux and shell rows
- **WHEN** the viewer selects the local spotlight
- **THEN** the first two groups stay fully visible, and tmux and shell rows dim.

#### R6 — All settings and live zoom

Each editable registry row MUST carry the host mark. A searchable Kept elsewhere group MUST show read-only sidebar open and width values, their scope and where to change them. The group MUST show overall zoom in the shell. The View menu owns zoom writes; a page can never write zoom.

Live zoom is a capability, and mixed versions MUST behave like the older side:

- **R6a — dedicated event.** The desktop app MUST tell pages about a zoom change through a dedicated event that carries only the zoom level, exposed by the preload bridge as a subscription. It MUST NOT send a `prefs:changed` viewer snapshot for a zoom change: pages built before this change treat every viewer snapshot as a preference edit (a dismissed sidebar drawer reopens), so a host still serving an older page MUST see exactly what it saw on the previous desktop app.
- **R6b — capability-gated number.** The page MUST show the percentage only when the desktop app offers that subscription. It reads the starting level from the prefs snapshot and follows the event afterwards. On a desktop app without the subscription (it may still return `view.zoomLevel` in its snapshot but never announces changes) the line MUST show where zoom is changed and no number, never a value that can go stale.

- **GIVEN** All settings open on a compatible desktop shell
- **WHEN** the viewer changes Overall zoom with a View-menu accelerator
- **THEN** the displayed percentage updates from the broadcast without reopening Settings.

### Verification

#### R7 — User workflow evidence

Verification MUST cover scope wording, scope representation, panel assignments, responsive browser interaction and the live shell workflow using repository recipes. Before and after evidence MUST include browser desktop, browser mobile and desktop shell.

- **GIVEN** the same workflow against the base and implementation
- **WHEN** the demo specs run on the throwaway rigs
- **THEN** the browser and shell results and recording paths are documented here.

### Non-Goals

- Storage migration, additional settings and new Settings surfaces are outside this change.

### Design Decisions

#### Spotlight lives in the scope strip

**Decision**: The transient spotlight is a strip-only toggle with native keyboard interactions and dialog-local state.
**Why**: The user chose the Constitution V exception for a temporary display filter that changes no settings and lasts only while the dialog is open.
**Rejected**: Palette entries for the temporary filter and persisted or URL-addressed selection.
*Introduced by*: 261205-5n1y-settings-scope-margin-marks

## Tasks

### Phase 1 — Shared UI

- [x] T001 Add the vocabulary and parser in `app/frontend/src/lib/settings-scope.ts` and `app/frontend/src/lib/settings-scope.test.ts`, shared marks and gutter in `app/frontend/src/components/settings-scope-mark.tsx`, styling in `app/frontend/src/components/settings-scope.css` and optional scope in `app/frontend/src/components/text-setting-core.tsx`. <!-- R1 -->
- [x] T002 Add the provider and buttons in `app/frontend/src/components/settings-scope-mark.tsx` and wire them into `app/frontend/src/components/settings-dialog.tsx`; cover the strip and lifecycle in its colocated tests. <!-- R2 -->

### Phase 2 — Panel implementation

- [x] T003 Group curated rows and render storage keys in `app/frontend/src/components/settings-dialog.tsx`, `app/frontend/src/components/settings-strip-prefs.tsx`, `app/frontend/src/components/settings-openai-mcp.tsx`, `app/frontend/src/components/settings-autostart-row.tsx`, `app/frontend/src/components/settings-host-color.tsx` and `app/frontend/src/lib/shell-notifications.ts`, with colocated tests. <!-- R3 -->
- [x] T004 Mark the existing boxes and show their paths in `app/frontend/src/components/settings-agents-panel.tsx`, `app/frontend/src/components/settings-agents-shared.tsx` and `app/frontend/src/components/settings-agent-presets.tsx`, with colocated tests. <!-- R4 --> <!-- rework (cycle 1): a failed GET /api/gig/presets (e.g. 502) must render its error inside the host-marked Presets box, like the uninstalled-gig state (settings-agents-panel.tsx:621) -->
- [x] T005 Mark shortcuts and macros and simplify the footer in `app/frontend/src/components/settings-shortcuts-panel.tsx`, with colocated tests. <!-- R5 -->
- [x] T006 Mark registry rows and add live read-only values in `app/frontend/src/components/settings-all-panel.tsx`; carry zoom through `app/frontend/src/lib/viewer-prefs.ts`, `app/frontend/src/lib/viewer-prefs-store.ts`, `app/frontend/src/lib/shell.ts` and `app/desktop/src/main.ts`, with colocated tests. <!-- R6 --> <!-- rework (cycle 1, revised R6): deliver zoom through a dedicated subscribe-only event (R6a) instead of a prefs:changed snapshot; gate the percentage on that capability (R6b) --> <!-- rework (cycle 2): if subscribing to the zoom event fails, the hook must fall back to the no-number line instead of showing an initial value that can go stale (use-shell-zoom-level.ts:15, shell.ts:833) -->

### Phase 3 — Integration and evidence

- [x] T007 Update `app/frontend/tests/e2e/settings-dialog.spec.ts` and `app/frontend/tests/e2e/settings-agents.spec.ts`, add `app/frontend/tests/demo/settings-scope.demo.ts` and `app/desktop/tests/demo/settings-scope.demo.ts`, and record and verify through the repository recipes. <!-- R7 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: One scope vocabulary and one accessible mark component are used across all panels.
- [x] A-002 R2: The scope strip reflects the current surface, host and app capabilities.
- [x] A-003 R3: General and Appearance are grouped by topic with the assigned storage marks and key lines.
- [x] A-004 R4: All three Agents boxes identify host storage and show the appropriate paths. <!-- Review: The HTTP 502 probe saw the alert inside the host-marked Presets box. The box displays ~/.config/gig/. -->
- [x] A-005 R5: Shortcuts distinguishes per-host viewer overrides, host tmux keys and shell accelerators.
- [x] A-006 R6: All settings retains editable registry rows and exposes the read-only sidebar values and, in the desktop app, overall zoom; the zoom percentage appears only when the desktop app offers live zoom updates and never goes stale. <!-- Review: The original throwing-registration fixture kept “View menu” visible without a percentage before and after the stored zoom changed to level 0.5. The 808bc793 shell showed the same fallback. With a working subscription, the current shell updated the row from 100% to 110%. See .fab-dispatch/5n1y/review-cycle2-registration.log, review-cycle2-mixed.log and review-cycle2-matched.log. -->
- [x] A-007 R7: Browser desktop, browser mobile and shell changes have comparable before and after recordings and documented verification. <!-- Review: Verified all six recordings. The recorded base e935b96b and the review merge base 808bc793 have identical application sources. -->

### Behavioral Correctness

- [x] A-008 R2: Keyboard toggling dims nonmatching rows without disabling controls, persists across tabs and resets on dialog close.
- [x] A-009 R3: Settings continue to write to their existing stores and anchors resolve by their existing IDs. <!-- Review: Existing store writes and deep links passed the initial review. The 375px mixed-version probe now keeps Navigation dismissed during View-menu zoom. -->
- [x] A-010 R6: Search filters both registry and read-only rows, and zoom changes reach the page through the dedicated zoom event, not a viewer preference snapshot. <!-- Review: Search passed in the browser Settings suite. The current Electron pairing updated the open zoom row from 100% to 110% through view:zoom-changed. A component test also verified that a late initial reply cannot overwrite a newer event. -->

### Removal Verification

- [x] A-011 R5: The shortcuts storage footer is gone and reset all remains available.

### Scenario Coverage

- [x] A-012 R7: Playwright exercises narrow browser layout and scope spotlight, and shell evidence exercises the View menu update.

### Edge Cases & Error Handling

- [x] A-013 R1: A host without an accent retains a neutral mark and an accessible name.
- [x] A-014 R2: A shell without compatible preference capabilities hides the app cell and retains local fallback.
- [x] A-015 R4: Missing gig or fab leaves the relevant box marked as host scope. <!-- Review: Missing tools retain host rails. A failed gig request now uses the same marked Presets box. -->

### Code Quality

- [x] A-016: Settings pieces use readable functions and the existing component and store patterns.
- [x] A-017: Shared scope behavior is composed across the existing row types without per-panel copies.
- [x] A-018: Preference payloads are narrowed at the data boundary.
- [x] A-019: Writes follow the existing durable owner, zoom updates arrive as events, and a page built before this change behaves on the new desktop app exactly as on the previous one. <!-- Review: Zoom publishes a numeric level after the main process saves it. The bridge exposes a subscription and its disposer, and the preference writer still rejects view.zoomLevel. The 808bc793 page in the new shell kept its dismissed drawer closed. The app-zoom Electron test also confirmed that zoom emits zero viewer preference snapshots. -->
- [x] A-020: Semantic scope names and bounded display constants are used consistently.
- [x] A-021: Settings remains the existing overlay addressed through its existing route search parameter.
- [x] A-022: New comments explain constraints and tests describe user-visible behavior.
- [x] A-023: The UI change has colocated tests, Playwright coverage and repository demo recordings. <!-- Review: Cycle 2 passed just check and all 6,800 frontend tests, including the throwing-listener and missing-disposer cases. Six Playwright checks passed across the registration fault, both mixed-version pairings, both matched-version controls and the gig HTTP 502 response. The previous review also passed 378 desktop unit tests, 63 browser Settings tests and seven desktop zoom and viewer preference tests. -->

## Notes

- General includes the real daemon and connector rows and uses the current service name for Daemon autostart. Agents retains the three existing boxes. A missing gig install displays its instruction in a single host-marked Presets box. Dispatch uses the returned fab system path, shortening standard home prefixes. These are the UI adaptations specified in the intake.
- All settings retains its editable registry list and uses a searchable Kept elsewhere group for the sidebar and shell zoom. The sidebar lines show the current viewer state. Shells without a zoom subscription show where to change zoom. This follows the intake's agreed list layout in place of the study's table.
- During hydrate, record the dialog-local spotlight as the user-approved Constitution V exception in `run-kit/ui/dialogs-and-state`.
- The Control primitive and control gallery were outside the changed surface.

### Verification

- `just lint`, `just test-backend` and `just check` passed.
- `VITEST_MAX_WORKERS=3 just test` passed the backend and frontend phases. Vitest passed all 6,797 tests across 301 files. The browser phase was waiting for the demo and desktop runs to release the worktree rig. Replaced that queued phase with the same browser recipe using more workers.
- `CI=true RK_E2E_WORKERS=2 just test-e2e settings-dialog.spec.ts settings-agents.spec.ts` passed all 62 Settings tests.
- `just test-desktop-unit` passed all 378 Electron unit tests.
- `just test-desktop-e2e` passed all 42 Electron Playwright tests, including Linux host cycling, with `libXtst.so.6` supplied from `.fab-dispatch/ctk1/test-deps/` via `LD_LIBRARY_PATH`.

- `CI=true RK_E2E_WORKERS=4 just test-e2e --reporter=list` finished with 649 passed, 2 flaky, 8 failed, 8 skipped and 18 not run. All Settings checks passed. Seven failures were in `compose-strip.spec.ts`, including the known failure at the toggle assertion, and one was the compose textarea focus-restore case. The code-frame focus-retention and surface zen-toggle cases passed on retry. See `.fab-dispatch/5n1y/browser-e2e.log` for the full list and assertions.
- `just build` passed and produced `dist/rk`.

- A focused two-worker rerun reproduced the compose toggle, on-strip close and compose textarea focus-restore timeouts on the working tree. That harness lane serves the current checkout, even with `RK_E2E_APP_ROOT`. The base comparisons use the single-worker lane.
- The single-worker comparison served base `e935b96b` and reproduced the compose toggle and compose textarea focus-restore timeouts. See `.fab-dispatch/5n1y/compose-focus-base.log`.
- The per-target compose draft case timed out once in an isolated working-tree retry and passed on the second attempt. The same isolated case passed on base `e935b96b`.

### PR evidence

`just demo settings-scope --before e935b96be780f067df4ea586f290f9b5f24b84a0` passed both web viewport projects and the private-Xvfb Electron project on both revisions. The recordings show the host and browser marks, the spotlight across tabs, the app and Only here labels, and the live zoom change from 100% to 110%. The browser recording uses the mobile viewport of 375×812 and the desktop viewport of 1280×800. Electron was recorded at 1280×800.

| Surface | Before (base e935b96b) | After (apply rework, cycle 1) |
|---|---|---|
| Browser desktop | `.demo/settings-scope-before-desktop.webm` | `.demo/settings-scope-after-desktop.webm` |
| Browser mobile | `.demo/settings-scope-before-mobile.webm` | `.demo/settings-scope-after-mobile.webm` |
| Desktop shell | `.demo/settings-scope-before-shell.webm` | `.demo/settings-scope-after-shell.webm` |

```sh
gh pr edit --attach .demo/settings-scope-before-desktop.webm --attach .demo/settings-scope-before-mobile.webm --attach .demo/settings-scope-before-shell.webm --attach .demo/settings-scope-after-desktop.webm --attach .demo/settings-scope-after-mobile.webm --attach .demo/settings-scope-after-shell.webm
```


### Apply rework, cycle 1

- The desktop app publishes saved zoom changes through `view:zoom-changed`. The preload exposes the subscription as `view.onZoomChanged`. All settings reads the initial level only on shells that expose the subscription and gives a newer event precedence over the initial reply. The viewer preference store again handles only viewer preferences.
- A failed gig presets request renders its alert in the host-marked Presets box with `~/.config/gig/`. The duplicate scope and footer assertions were removed from the Shortcuts keycap-platform test.
- `just check` and `just lint` passed.
- `VITEST_MAX_WORKERS=3 just test-frontend` passed all 6,798 tests, including the older-shell fallback, live zoom update and initial-read race.
- `CI=true RK_E2E_WORKERS=2 just test-e2e settings-dialog.spec.ts settings-agents.spec.ts` passed all 63 tests, including the gig 502 scenario.
- `just test-desktop-unit` passed all 378 tests. `just test-desktop-e2e app-zoom.spec.ts viewer-prefs.spec.ts --repeat-each=2` passed all 14 checks, including both runs of the dismissed-drawer regression. The desktop rig used the local `libXtst.so.6` via `LD_LIBRARY_PATH`.
- Re-recorded all six videos with `just demo settings-scope --before e935b96be780f067df4ea586f290f9b5f24b84a0`. Both browser projects and the Electron project passed against both revisions. The revised Electron recording confirms the View menu updates the open Settings line from 100% to 110%. The refreshed files use the paths and attachment command above.


### Apply rework, cycle 2

- The zoom bridge returns a disposer after successful registration. The hook starts the initial read after receiving that disposer and can publish any zoom event received during registration. Failed registration leaves the View menu guidance visible without a percentage. The shared helper still gives its other callers a callable fallback disposer.
- Added two Settings unit cases that reproduced the failure before the fix. A throwing registration exposed 100% from the snapshot, and a registration that emitted a level without returning a disposer exposed 110%. The expected failures are in `.fab-dispatch/5n1y/rework-cycle2-red.log`.
- `just check` passed. `VITEST_MAX_WORKERS=3 just test-frontend` passed all 6,800 tests on the standalone retry after the first verification run was interrupted.
- `just test-desktop-unit` passed all 378 tests. The final `just test-desktop-e2e app-zoom.spec.ts viewer-prefs.spec.ts` run passed all seven tests, including the dismissed-drawer regression. The repeated run also passed 14 tests. The desktop rig used the local `libXtst.so.6` via `LD_LIBRARY_PATH`.
- The cycle 1 recordings cover the successful registration workflow and remain the evidence for that workflow.

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Read-only sidebar rows display the current viewer state and use the existing confirmed-preferences capability as their scope source. | The intake defines app vs local by the same capability as terminal font, and chrome owns the live sidebar state. | S:70 R:85 A:80 D:70 |
| 2 | Confident | A shell without a zoom value displays an unavailable line until the snapshot reports a value. | Current shells supply a value on load. Old shells and a pending snapshot cannot confirm a percentage. | S:60 R:85 A:80 D:75 |

2 assumptions (0 certain, 2 confident, 0 tentative, 0 unresolved).
