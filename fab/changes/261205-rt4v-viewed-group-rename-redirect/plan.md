# Plan: Renaming the Group You Are Viewing Bounces You to the Workspace Overview

**Change**: 261205-rt4v-viewed-group-rename-redirect
**Intake**: `intake.md`

## Requirements

### Tmux control mode and snapshot freshness

#### R1: Session rename notifications
The daemon MUST parse `%session-renamed $<sid> <name>` as a typed event, refresh the active-window session-to-group map through the existing sessions-changed sink callback, and advance the server's generation for the normal debounced SSE rebuild. Names with spaces MUST parse intact. An incomplete payload MUST produce a malformed event, and `%session-changed` MUST stay ignored.

- **GIVEN** a control client is subscribed to a tmux server
- **WHEN** a session rename notification reaches its read loop
- **THEN** the sink schedules a group-map refresh and the generation advances without waiting for the 12-second safety poll.

### Terminal navigation

#### R2: Viewed tab liveness
A live tab MUST NOT be treated as closed when its group is renamed in-app or externally, or when an external writer moves the tab to another group: the kill redirect MUST NOT fire while the viewed window ID is still in the raw snapshot and no optimistic kill covers it. After a rename the terminal MUST stay on the same URL. After an external move the kill redirect stays silent and the URL follows tmux's active window in the tab's new group, as it does for every tab — the existing URL writeback contract, which this change does not alter: the viewer stays on the moved tab when it is the destination group's active window and follows the destination's active tab otherwise. The redirect MUST use raw session data for liveness. An optimistic kill covers the viewed tab only when the tab itself is marked killed or the group the viewer last saw it in is marked killed; a kill mark on a different group that also links the same window MUST NOT move the viewer. The terminal heading MUST reflect the new group once the snapshot settles.

- **GIVEN** the viewed window ID is still in the raw snapshot and no optimistic kill covers it
- **WHEN** a rename briefly leaves the merged group without the window
- **THEN** the terminal stays on the same URL and the heading resolves the updated group.
- **GIVEN** the viewed tab is moved by an external writer into another group
- **WHEN** the snapshot settles
- **THEN** no kill redirect has fired, and the URL names the destination group's active window: the moved tab when the move selected it, the destination's existing active tab when it did not.
- **GIVEN** the viewed window is linked into two groups and the viewer is in one of them
- **WHEN** the other group is marked killed locally
- **THEN** the viewer stays on the tab.

#### R3: Genuine kill redirects
The redirect MUST still select the first surviving tab of the last-seen group, or the workspace overview if the group or all its tabs are gone. Optimistic kills MUST redirect immediately. Surviving-tab navigation MUST replace history and preserve the Settings address and hash. A window never seen on this route, a popout, and a disconnected view MUST suppress kill redirects.

- **GIVEN** the viewed tab has been seen on the current route and the client is connected
- **WHEN** the tab is closed externally or marked killed locally
- **THEN** the route changes to the first surviving tab in its last-seen group, or to the workspace overview if none remain.
- **GIVEN** the renamed group has settled on screen
- **WHEN** the group is killed externally
- **THEN** the route changes to the workspace overview.

### Verification and evidence

#### R4: Regression verification
The change MUST exercise both rename sources on the isolated Playwright rig on desktop and mobile. The test MUST wait for the renamed group in real state with a timeout shorter than the 12-second safety poll and verify that the URL and terminal survive. Backend and frontend unit coverage, Go lint, frontend type checking, the full smoke suite, and the production build MUST be run through the repository recipes.

- **GIVEN** the isolated rig is serving an open terminal
- **WHEN** each rename source is exercised
- **THEN** the renamed group appears from real state within the bounded wait and the terminal stays on its tab.

#### R5: Comparative recordings
There MUST be desktop and mobile recordings of the before and after behavior. The before run MUST hold beyond the base branch's 12-second safety poll and show the bounce. The after run MUST show the rename landing and the viewed terminal remaining visible.

- **GIVEN** the same in-app rename workflow runs against the base branch and the working tree
- **WHEN** the recording remains on screen while the rename settles
- **THEN** the two versions show the workspace bounce and continued terminal view respectively, in each viewport.

### Non-Goals

- Create-group workflow and optimistic sidebar sort order.
- Intentional navigation from the two single-tab UI move actions.
- Window-store keying, synchronization timing, and merged-session structure.

## Tasks

### Phase 1: Core Implementation

- [x] T001 Implement typed parsing and sink dispatch in `app/backend/internal/tmuxctl/parser.go` and `app/backend/internal/tmuxctl/client.go`. Add parser and read-loop regression tests in `app/backend/internal/tmuxctl/parser_test.go` and `app/backend/internal/tmuxctl/client_test.go`. Run `just lint` and `just test-backend`. <!-- R1 -->
- [x] T002 Implement raw window liveness in `app/frontend/src/app.tsx` and `app/frontend/src/lib/navigation.ts`, with tests in `app/frontend/src/lib/navigation.test.ts` and `app/frontend/src/app.test.tsx` for renamed and moved tabs, optimistic and genuine kills, and a group killed after rename. Run `just check` and `just test-frontend` through `justfile`. <!-- R2 --> <!-- rework: R2 was corrected for the move case — the existing move test gives the destination only the moved tab; add an `AppShell` test for a detached external move into a group whose active tab is a different window, asserting that no kill redirect fires and the URL follows the destination's active window (the unchanged writeback contract). Do not change the URL writeback effect. -->
- [x] T003 Preserve last-seen routing and redirect targets, checking the kill and route guards in `app/frontend/src/app.tsx`, `app/frontend/src/lib/navigation.test.ts`, and `app/frontend/src/app.test.tsx`. <!-- R3 --> <!-- rework: optimistic group-kill attribution is wrong for a window linked into two groups — `rawSessions.find` at app.tsx ~2635 takes the FIRST raw group containing the window, which can differ from the group the viewer is in. Attribute a group kill mark to the group the viewer last saw the tab in, never to another group that also links the window. Add `AppShell` tests for both linked cases: viewed group marked killed → immediate redirect to the workspace overview; the other group marked killed → the viewer stays on the tab. Both must match merge-base behavior. --> <!-- rework: cycle 2 — the group-kill check at app.tsx ~2636 compares kill marks with `lastSeen.sessionName`, which holds the OPTIMISTIC display name during an in-app rename. Kill marks are keyed by the real (raw) group name and are never cleared after a successful kill, so renaming the viewed group to the name of a group closed earlier matches the stale mark and opens the workspace overview before the rename request completes. Attribute a group kill by the real name of the group the tab is shown under (for example the window-store entry's `session` for the viewed window), never the optimistic display name. Add the `AppShell` test "renaming to the name of a different, already closed group keeps the route". -->

### Phase 2: Integration and Verification

- [x] T004 Add real-tmux rename scenarios in `app/frontend/tests/e2e/viewed-group-rename.spec.ts` using `app/frontend/tests/e2e/_tmux.ts`. Run the focused e2e spec, `just test`, and `just build` through `justfile`. <!-- R4 -->
- [x] T005 Record the in-app group rename with `app/frontend/tests/demo/viewed-group-rename.demo.ts` using `just demo viewed-group-rename --before`. Verify the four `.demo/` recordings and report the paths in `.fab-dispatch/rt4v/apply-result.yaml`. <!-- R5 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: The typed rename event preserves the session ID and full name, refreshes the group map through the existing sink, and bumps generation.
- [x] A-002 R2: A live tab stays on its URL when a group rename temporarily omits it from the merged list, and an external tab move fires no kill redirect — the URL then follows the destination group's active window under the unchanged writeback contract. <!-- Cycle 2 re-review: The reused-name case kept the viewed URL throughout the pending POST. The comparison after the confirmed snapshot is recorded under Verification and Deferred Findings. -->
- [x] A-003 R3: Genuine kills use the prior redirect targets and retain immediate optimistic behavior, including for a window linked into two groups. <!-- Re-review: The two linked-window cases now match the merge base. Marking the displayed group killed opens the overview immediately. Marking the other group killed keeps the current route. -->
- [x] A-004 R4: Both rename paths pass isolated browser tests on desktop and mobile and the verification commands and observed results are recorded.
- [x] A-005 R5: Both viewports have base and working-tree recordings that show the respective outcomes.

### Behavioral Correctness

- [x] A-006 R2: The new group name is visible when the rename or move settles.
- [x] A-007 R3: A surviving-tab redirect replaces history and preserves Settings and the hash.

### Scenario Coverage

- [x] A-008 R2: Tests cover external rename, in-app rename, a tab moved to a different group where it becomes the active tab, and a detached move into a group with a different active tab. <!-- Re-review: The two move fixtures cover both destination active-window states. The detached-move history contains only /srv/0 and /srv/3. -->
- [x] A-009 R3: Tests cover an external close with surviving tabs, optimistic tab and group kills (including both kill directions for a window linked into two groups), and a renamed group killed after the rename settles. <!-- Re-review: The affected AppShell tests cover external closes, optimistic tab and group kills, both linked-group kill directions, and a kill after a rename settles. -->

### Edge Cases & Error Handling

- [x] A-010 R1: A missing rename name is malformed and the similarly named attach notification remains ignored.
- [x] A-011 R3: Fresh routes, disconnected views, and popouts suppress kill redirects.

### Code Quality

- [x] A-012: The code follows the surrounding patterns, favors readable functions and type narrowing, and reuses the parser helper, sink callback, and scoped store key.
- [x] A-013: The daemon derives rename state from tmux and uses the existing bounded refresh, with no new subprocess or client polling.
- [x] A-014: Tests follow the colocated unit-test strategy and declare Playwright intent. UI evidence is captured on the isolated rig.
- [x] A-015: Comments explain constraints and timing that the implementation cannot express directly.

## Verification

- `just setup`, `just lint`, and `just check` passed.
- The full backend suite passed through the `just test-backend` phase of `just test` inside a private mount namespace. The first standalone run failed in the shared terminal test and an Xtigervnc probe. A focused rerun via `just test-backend` with `GOFLAGS=-run=Test(ParseLine|Client_SessionRenameBumpsGeneration)` passed.
- `VITEST_MAX_WORKERS=4 just test-frontend` passed all 6,814 tests after two timeouts in the first run.
- `just test-e2e viewed-group-rename` passed all four cases in a private tmux directory. The tab-move regression is covered by Vitest.
- `just test` exited 1. The backend and frontend phases passed. The full browser phase reported 669 passed, 13 failed, 6 flaky, and 2 skipped. All four viewed-group rename cases passed. Failures covered the control gallery screenshots, Xvnc reachability, a Settings deep link, surface focus and layout, top-bar behavior, touch focus, and switch latency. See `/tmp/hexokit-rt4v-smoke-isolated.log`.
- The unchanged base revision reproduced both 56-pixel control gallery diffs byte for byte and all three Xvnc reachability failures. The Settings deep-link case passed three consecutive runs on the base and three on the working tree after the earlier timeout. A diagnostic run with the changed frontend and base backend also passed both Settings checks. The smoke gate remains failed.
- Sequencer follow-up on the seven failures the worker had not compared (surface focus and layout, top bar, touch focus, switch latency), run while the host load average was 20–58 on 16 cores from other sessions' test suites:
  - `top-bar-overflow` and `window-switch-transition`, one worker, alternating: base revision at load 53 failed 4 of 11; working tree at load 39 failed 3 of 11; base at load 24 passed 11 of 11; working tree at load 20 passed 11 of 11. The failures were 10-second timeouts waiting for the `Connected` indicator and the switch-latency bound.
  - `surface-layout`, `surface-focus-chords`, `top-bar-persistence` and `touch-focus-gate` on the working tree: 24 passed, 1 failed (`top-bar-persistence.spec.ts:238`, the Host-page tile switch).
  - That one test repeated 8 times with no retries: base revision failed 7 of 8 twice; working tree failed 8 of 8 and 7 of 8. It fails at the same rate without this change.
  - Result: T004's work is complete and no smoke failure is attributable to this change. `just test` has still not exited 0 on this host; CI on the PR is the reference for the full suite.
- `just build` passed and produced `dist/rk` and the packaged code bridge.
- `just demo viewed-group-rename --before` passed both before and both after scenarios. The before pass held 14 seconds after submitting the rename. Review of the final frames confirmed the workspace overview before and the open terminal after.
  - `.demo/viewed-group-rename-before-desktop.webm`
  - `.demo/viewed-group-rename-before-mobile.webm`
  - `.demo/viewed-group-rename-after-desktop.webm`
  - `.demo/viewed-group-rename-after-mobile.webm`

- The two comparisons below used the same private fixtures on the working tree and merge base `04f6be4a`. On the working tree, the committed tmuxctl parser and rename-dispatch tests passed through `just test-backend`. All 130 tests in `app.test.tsx` and `navigation.test.ts` passed through `just test-frontend`, and all four committed desktop and mobile rename cases passed through `just test-e2e viewed-group-rename`. The four recording end frames show the workspace overview before and the viewed terminal after.
- **External move (R2).** On the isolated browser rig, with tab `@1` open, `tmux move-window -d` moved it into a group where `@3` was active. The state socket showed both windows in the destination, with `@3` still active. The URL changed from `/1` to `/3` on both revisions. The raw liveness check suppresses the kill redirect, but the active-window effect at `app/frontend/src/app.tsx:3187` then navigates away. The committed move fixture at `app/frontend/src/app.test.tsx:2703` has only the moved tab in the destination.
- **Linked-window group kills (R3).** An AppShell comparison linked `@0` to visible groups `alpha` and `zeta`, with `zeta` displayed. Two private cases ran through `just test-frontend` before any new server snapshot. Marking `zeta` killed left the working tree on `/srv/0` (base reached `/srv`). Marking `alpha` killed took the working tree to `/srv/3` (base kept `/srv/0`). The first raw match at `app/frontend/src/app.tsx:2635` is `alpha` in both cases.
- The hydration targets in the intake still apply. `docs/memory/run-kit/ui/routes-and-shell.md:349` describes the former redirect guard, and `docs/memory/run-kit/daemon-lifecycle.md:101` omits the rename notification.


- **Rework cycle 1.** The detached-move regression records a direct transition from `/srv/0` to the destination active tab `/srv/3`. The linked-window regressions cover both optimistic kill targets before any new snapshot. The rename regression checks external and in-app renames, including the optimistic display name before the in-app rename's real snapshot arrives.
- `just check` and all four cases in `just test-e2e viewed-group-rename` passed. The desktop and mobile rename recordings from the original apply still cover the same workflow.
- The first frontend attempt was terminated after the existing exhaustive layout test timed out. The three-worker `just test-frontend` rerun passed 6,816 of 6,818 tests, including the rework cases. The existing exhaustive layout test timed out again and the CronLog sort test reported `aria-sort="none"` after the click.
- The final `VITEST_MAX_WORKERS=4 just test-frontend` run passed all 6,818 tests across 302 files.

- **Independent re-review.** `just check`, all 134 AppShell and navigation tests under `just test-frontend`, and all four desktop and mobile cases under `just test-e2e viewed-group-rename` passed. The detached move went directly to the active destination tab as revised R2 requires. Both linked-group kill directions now match the merge base.
- **Reused group name (R2, A-002).** On the isolated browser rig, kill `review_beta` through the sidebar, wait for the state socket to confirm its disappearance, and rename the viewed `review_alpha` group to `review_beta`. With the rename request briefly held, the browser left tab `@1` for the workspace overview. The request then succeeded (HTTP 200) and tmux still listed `@1` in the renamed group. Under the same browser sequence on the merge base, the URL still named `@1` during the held request. At `app/frontend/src/app.tsx:2636` the optimistic display name matches the old group's outstanding kill mark. The focused AppShell check for the pending request failed on the rework snapshot (`/srv`, expected `/srv/0`) and passed with the same fixture and `just test-frontend` command on both the previous review snapshot (`c4f07890`) and merge base (`04f6be4a`).

- **Rework cycle 2.** The kill redirect checks the real group name recorded by the window store. AppShell coverage exercises a rename to the name of a closed group while the rename is pending, and an optimistic group kill whose store entries are cleared before the next snapshot.
- `just check` passed. The isolated `just test-e2e viewed-group-rename cycle2-reuse.spec.ts` run passed all four desktop and mobile rename cases and the name-reuse comparison. The same comparison on merge base `04f6be4a` passed. Both kept tab `@1` open during the pending POST, then opened the workspace overview once the state socket confirmed the reused name with the stale kill mark in place. Tmux still listed `@1` in the renamed group on both builds. See `/tmp/hexokit-rt4v-rework2-e2e-working.log` and `/tmp/hexokit-rt4v-rework2-e2e-base.log`.
- `VITEST_MAX_WORKERS=4 just test-frontend` passed all 6,820 tests across 302 files.
- The existing four recordings still cover the ordinary rename workflow verified by the desktop and mobile cases.

- **Independent cycle 2 re-review.** The original failing AppShell case now passes. At `app/frontend/src/app.tsx:2642` the redirect checks the group name from the window store and retains its last observed value if the entry is cleared. `just check`, all 136 affected AppShell and navigation tests through `just test-frontend`, and all four desktop and mobile rename cases through `just test-e2e viewed-group-rename` passed.
- On a separate isolated browser run, the previously killed group's name was reused for tab `@1`. The URL still named `@1` while the rename POST was held. After HTTP 200 and the confirmed snapshot, the workspace overview opened while tmux still listed `@1` in the renamed group. The recorded merge-base run showed the same pending and confirmed outcomes.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Use raw window membership and the scoped optimistic overlays as inputs to the existing pure redirect decision. | The raw window IDs already cover the same store-sync gap, and the last-seen group still supplies the fallback target. | S:76 R:85 A:82 D:68 |
| 2 | Confident | Use the Group: Rename palette action in both demo viewports. | It exercises the in-app rename and gives both recordings the same interaction. | S:62 R:90 A:85 D:63 |
| 3 | Confident | Require a real state update within four seconds in the browser. | This leaves headroom for the isolated rig while remaining well inside the safety poll interval. | S:74 R:93 A:82 D:55 |
| 4 | Confident | An externally moved tab is covered only as far as the kill redirect: it no longer fires, and the URL then follows tmux's active window in the destination group. The URL writeback effect is not changed. | Review found that a detached move into a group with a different active tab takes the viewer to that tab, on the merge base as well as on this change. Keeping the viewer on the moved tab would mean overriding "the URL projects tmux's active window", a contract every viewer shares and that the intake did not ask to change. The intake's "stays on it" prediction holds when the move selects the tab. | S:55 R:80 A:70 D:55 |

4 assumptions (0 certain, 4 confident, 0 tentative, 0 unresolved).

## Deletion Candidates

- `app/frontend/src/lib/navigation.ts:3` — The window redirect target's `session` field is asserted in tests, but its sole production caller navigates by server and window ID. Removing that field would also remove the helper's `sessionName` parameter. AppShell still needs the last-seen session name to find surviving tabs.

## Deferred Findings

- scope — `app/frontend/src/contexts/optimistic-context.tsx:196` — Retire the optimistic kill mark once the server confirms the original group is gone. Reusing its name currently hides the new group after snapshot confirmation and opens the workspace overview. This also occurs on the merge base.
