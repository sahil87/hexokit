# Intake: Renaming the Group You Are Viewing Bounces You to the Workspace Overview

**Change**: 261205-rt4v-viewed-group-rename-redirect
**Created**: 2026-12-05

## Origin

Conversational. The user shared a screen recording of the desktop app (v3.25.7, 2026-12-05), the bug was diagnosed in a discussion session against the code, and the user answered "yes, start the fixes" to both proposed fixes. This intake was then created by a `/fab-proceed` promptless dispatch from the synthesized description below — no questions were asked while writing it.

> Renaming the group you are viewing bounces you to the Workspace overview. The user created a group from the workspace card flyout ("New group"), which produced a group named `hexokit-2`; opened its tab; ran `hop tu`; then renamed the group inline in the sidebar from `hexokit-2` to `tu`. About 8.6 seconds later, with no click, two things happened in the same frame: the route flipped from the Terminal page (`/$server/$window`) to the Workspace overview (`/$server`, i.e. `/shll`), and the `tu` group row jumped from its old sorted slot to the bottom of the sidebar list. The user had to click the tab again to get back. The tab and group were both alive the whole time.

Decisions carried over from the discussion:

1. **Frontend fix (the actual bug).** The "window gone" redirect must not fire on the one stale render that follows a group rename (or any other session-name change) while the tab is still alive. Suggested direction: decide "is the URL's tab gone" from the raw SSE snapshot rather than from the merged list, or otherwise make the redirect immune to the store-sync lag. The exact mechanism was left to the intake/plan.
2. **Backend fix (why the rename took ~8.6 s to land).** Handle tmux's `%session-renamed` control-mode notification so the generation counter bumps and the SSE snapshot rebuilds immediately instead of waiting out the 12 s safety poll.
3. **Both ship together.** The backend fix alone only makes the bounce happen sooner; the frontend fix is the one that removes it.

Alternatives considered and rejected in the discussion:

- **Backend fix only** — rejected: it shortens the delay before the bounce, it does not remove the bounce.
- **Reverting PR #1243's `lastSeenWindowRef` logic wholesale** — not proposed: that rewrite fixed a real gap (see Why).

## Why

**The pain.** Renaming a group is a cosmetic action on something the user is looking at. Seconds later, with no input, the app throws them out of their terminal onto the Workspace overview, and they have to find and click the tab again. Nothing died — the tab and the group were alive throughout. It reads as the app losing their place, and it happens on every rename of the group being viewed.

**It is a regression.** PR #1243 (commit `ccc9b137c`, 2026-12-03, first released in v3.25.3; tags v3.25.3–v3.25.7 contain it) rewrote the kill-redirect effect in `app/frontend/src/app.tsx`. Before it, the effect passed the live `sessionName` (`currentSession?.name`) to `computeKillRedirect`, which returns `null` on a missing session name. After it, the effect passes a sticky `lastSeenWindowRef.sessionName`. The rewrite was made for a real reason: once a window dies, the owning session can no longer be derived from the window, so the old code could not redirect on an external close at all. That capability must stay.

**Root cause 1 — frontend store-sync lag (verified in code).**

- `useMergedSessions` (`app/frontend/src/contexts/optimistic-context.tsx`, ~lines 209–259) builds each merged session's `windows` only from Zustand window-store entries where `entry.session === s.name` — the REAL session name from the snapshot.
- The window store (`app/frontend/src/store/window-store.ts`, `setWindowsForSession`, ~line 212) is keyed by `(server, session name)` and is filled from SSE data inside a `useEffect` — after render — at `app/frontend/src/app.tsx` ~lines 2481–2485, with a second per-server copy in `app/frontend/src/components/sidebar/index.tsx` ~lines 2689–2693.
- So when a snapshot arrives in which a session's name changed, there is exactly one render where the renamed session exists but its windows are still filed under the old name. The merged session has `windows: []`, and `AppShell`'s `currentSession` / `currentWindow` (app.tsx ~lines 978–985, derived by locating the URL's window id inside `sessions[].windows[]`) are both `null`.
- In that render the kill-redirect effect (app.tsx ~lines 2629–2655) runs with:
  - `lastSeen.sessionName === "tu"` (the optimistic rename overlay from `markRenamed` had already painted the new name onto the merged session, so the ref had recorded it),
  - `sessions.find((s) => s.name === "tu")` → the renamed session with zero windows,
  - `currentWindowExists: false`,
  - and `computeKillRedirect` (`app/frontend/src/lib/navigation.ts`) returns `{ to: "dashboard" }` → `navigate({ to: "/$server", ..., replace: true })`.
- Effects of one commit all see that render's values, so the store sync that runs in the same commit (child `Sidebar` effect first, then `AppShell`'s) cannot rescue the redirect effect — the corrected render comes one commit too late.

The same mechanism applies to any session-name change of the viewed tab's group, not just a UI rename:

- **External `tmux rename-session`**: `lastSeen.sessionName` is the OLD name, no merged session matches, `computeKillRedirect` takes its "session gone entirely" branch → dashboard.
- **The viewed tab moving to another group by an external writer** (`tmux move-window`, a CLI) or by the multi-select batch move (`executeSelectionMove`, `app/frontend/src/lib/palette/selection.ts`): the window is absent from both groups' merged lists for one render → redirect to the old group's first surviving tab, or to the dashboard. This case was reasoned from code only — NOT observed, NOT reproduced.

**Root cause 2 — backend drops `%session-renamed` (verified in code and on a throwaway tmux 3.8 socket).**

- tmux control mode announces a session rename with `%session-renamed $<id> <name>` and does NOT emit `%sessions-changed` for it. Re-verified while writing this intake on an isolated scratch socket (tmux 3.8, `-f /dev/null`): renaming a NON-attached session produced only `%session-renamed $1 renamed`, and renaming the attached session produced only `%session-renamed $0 anchor2`. The control client therefore sees the event for every session on the server, not just the one it is attached to.
- `app/backend/internal/tmuxctl/parser.go` has no `session-renamed` case (`sessions-changed` is at ~line 211). The line falls to the `default` branch → `logUnknownOnce(name)` + `UnknownEvent{Raw: line}`.
- `Client.dispatch` (`app/backend/internal/tmuxctl/client.go`, ~lines 340–369) returns early for `UnknownEvent, MalformedEvent` — before `c.bumpGeneration()`.
- So the SSE hub never learns of the rename from control mode; the new name arrives only with the safety poll (`safetyPollInterval = 12 * time.Second`, `app/backend/api/sse.go` ~line 83). The rename HTTP handler (`handleSessionRename`, `app/backend/api/sessions.go` ~lines 64–93) calls `s.tmux.RenameSession(...)` and returns; it does not wake the hub.
- Side effect found while reading the code: the active-window tracker's `$sid`→group map (`ActiveWindowTracker.sidGroup`, `app/backend/internal/tmuxctl/active_window.go`) is refreshed only on `%sessions-changed` and on connect. For an ungrouped session the group key IS the session name (`parseSessionGroups` → `baseGroupName`, `app/backend/internal/tmux/tmux.go` ~lines 2211–2234). After a rename the map still points `$sid` at the old name, so later `%session-window-changed` events for that session are recorded under a name the snapshot no longer asks for, and the renamed session silently falls back to the Tier-2 base pointer until the next `%sessions-changed` or reconnect.

**Why the row sat still, then jumped.** While the real data was outstanding, the sidebar showed the optimistic rename overlay (`markRenamed`) painted over the old row, so the group kept its old position. When the safety poll finally delivered the snapshot, the row re-sorted under its real name in the same frame the redirect fired.

**If we do nothing.** Every rename of the viewed group — from the sidebar, the palette, or an external `tmux rename-session` — ejects the user from their terminal up to 12 seconds later, with no cause visible on screen.

**Why both fixes, and why this shape.** The frontend fix removes the bug for every source of a session-name change, including ones the daemon cannot speed up. The backend fix closes an independent gap: a rename made anywhere (this UI, another browser, a shell) should reach every viewer in well under a second, like window adds/closes/renames already do, and the active-window tracker should not be left pointing at a dead name.

## What Changes

### 1. Frontend — the "window gone" redirect ignores the store-sync lag

**Requirement.** While the URL's tab is alive, a change of its owning group's name — a UI rename, an external `tmux rename-session`, or the tab moving to another group by an external writer — MUST NOT navigate the user anywhere. The route stays `/$server/$window` on the same window id; the breadcrumb/heading re-derive the group name from the snapshot as they do today.

**Must keep working (the genuine kill cases PR #1243 covered, plus the optimistic ones):**

| Case | Behavior today — must be unchanged |
|------|-----------------------------------|
| Viewed window killed externally, siblings remain | Redirect to the first surviving window of the last-seen group (`/$server/$window`, `replace: true`, Settings address + hash preserved via `validateAppLayoutSearch` / `hash: true`) |
| Viewed window killed, no siblings remain | Redirect to `/$server` |
| Whole group killed externally | Redirect to `/$server` |
| Window killed from this UI (optimistic: window-store entry `killed: true`) | Redirect fires immediately on the optimistic mark, not after the SSE round-trip |
| Group killed from this UI (optimistic: `markKilled("session", ...)` overlay filters the merged session out) | Redirect fires immediately on the optimistic mark |
| Freshly navigated URL not yet seen in SSE data | No redirect (the `lastSeenWindowRef` gate — only a window previously seen on this route can trigger one) |
| Popout posture (`popoutPosture`) | No redirect |
| Disconnected (`isConnected === false`) | No redirect |

**Chosen direction (mechanism is the plan's to finalize).** Gate the redirect on raw-snapshot liveness: when the RAW SSE snapshot for the current server still contains the URL's window id, and no optimistic kill covers that window, the merged list's lack of it is the one-render sync lag — not a kill — and the effect returns without navigating.

- `AppShell` already has the raw source: `rawSessions = ctx.sessionsByServer.get(server)` (app.tsx ~line 946) and the memo `rawWindowIds` (app.tsx ~lines 1086–1089), which exists for exactly this reason. Its comment reads: "Liveness reads the RAW snapshot for the same reason: the merged `windowsById` takes its windows from the window store, which the SSE-sync effect fills one render after the snapshot lands, so it reads a live window as absent for that render." The kill-redirect is a second liveness consumer that should follow the same rule.
- "No optimistic kill covers it" needs both overlays, because a raw-only check would make UI-initiated kills wait for SSE before redirecting (a responsiveness regression):
  - window level — the window-store entry for `(server, windowId)` has `killed: true` (`killWindow` in `window-store.ts` ~line 340);
  - group level — the raw session that owns the window is in the `killed` overlay of `OptimisticContext` for this server.
- Keep the decision in a pure, unit-testable helper rather than inline in the effect — either an added input to `computeKillRedirect` or a small sibling in `app/frontend/src/lib/navigation.ts` (colocated `navigation.test.ts` already covers the function). `computeKillRedirect`'s existing `currentWindowEverSeen?: boolean` parameter is no longer passed by `app.tsx` since #1243 (the caller gates on `lastSeenWindowRef` being non-null instead); the plan may remove or repurpose it, but must keep the function's documented kill semantics.
- `lastSeenWindowRef` stays. Its `sessionName` goes stale on an external rename (it holds the old name); that is harmless once the liveness gate suppresses the redirect, and the ref re-records the new name on the next render in which `currentSession` resolves. The plan should confirm the ref cannot stay stale across a rename followed by a genuine kill — i.e. after a rename settles, an external kill of the renamed group still redirects.

**Alternative the plan may weigh, with its hazards.** Fix the lag at the root in `useMergedSessions`: take window membership from the raw `s.windows` and apply store overlays (`pendingName`, `killed`, `index`) only from entries filed under the same session, so no render ever shows a live window as absent. This would also heal other consumers of the merged list for that render (breadcrumb, `sessionName`), but it changes when a brand-new window first appears relative to ghost-window claiming (`setWindowsForSession` claims ghosts when a new window id arrives — a real row could render one commit before its ghost is removed) and touches every merged-list consumer. It is a wider change than the bug needs; choose it only if the narrow gate proves insufficient. Not acceptable: syncing the store during render, or reverting #1243's `lastSeenWindowRef` logic.

**The move case.** No special handling. The same gate covers it: an externally moved tab is still in the raw snapshot, so the user stays on it and the heading re-derives the new group. That is also what happened before #1243 (the stale render had no `sessionName`, so no redirect). Cover it with a unit test, because it was reasoned from code and never observed. The two UI single-tab move paths navigate away on purpose and are NOT changed:

- sidebar drag to another group — `onOptimistic` in `executeMoveToSession` (`sidebar/index.tsx` ~lines 728–736) calls `navigate({ to: "/$server", ... })`;
- palette `Tab: Move to <group>` (app.tsx ~lines 3851–3866) navigates to `/$server` after the move resolves.

### 2. Backend — handle `%session-renamed` in tmuxctl

**Requirement.** A session rename on any tmux server the daemon observes bumps that server's control-mode generation, so the SSE hub rebuilds and broadcasts the snapshot promptly (subject only to the existing `sseEventDebounce` coalescing) instead of waiting for the safety poll; and the active-window tracker's `$sid`→group map is refreshed so it follows the new name.

- **Parser** (`app/backend/internal/tmuxctl/parser.go`): add a `case "session-renamed":` beside `sessions-changed`. Wire format: `%session-renamed $<sid> <name>` — the name may contain spaces, so split on the first space only (the existing `splitTwo` helper, as `window-renamed` does). Return a handled, typed event — a new `SessionRenamedEvent{SessionID, Name string}` with its `isEvent()` marker alongside the others — and `MalformedEvent{Raw: line}` when the payload cannot be split, matching `window-renamed`. Do not confuse it with the existing `session-changed` case (`%session-changed $sid name`, the client attaching to a session), which stays an `IgnoredEvent`.
- **Dispatch** (`app/backend/internal/tmuxctl/client.go`, `Client.dispatch`): add a case for the new event that calls `c.sink.OnSessionsChanged()` and falls through to the shared `c.bumpGeneration()`. `hubSink.OnSessionsChanged` (`app/backend/api/tmuxctl_bridge.go` ~line 148) already does exactly what a rename needs — `go h.refreshSidGroups()` — so no new `EventSink` method is added and `NoOpSink`, `hubSink` and the test `recordingSink` keep their shape. The stale `byGroup[<old name>]` entry needs no cleanup: `applyActiveWindow` (`app/backend/internal/sessions/sessions.go` ~line 332) already falls back to Tier 2 when a tracked `@wid` matches no live window of the session.
- **Not changed**: `handleSessionRename` does not gain a hub wake. The control-mode event covers a rename from this UI and from any external writer alike, which is the point (Constitution II, "External writes win"); a second wake path would be redundant.
- **No new subprocess calls.** The only tmux query involved is the existing context-bounded `listSessionGroups` inside `refreshSidGroups`, already offloaded to a goroutine so the read loop never blocks. Constitution I and § Process Execution are untouched.

### 3. Tests (Constitution § Test Integrity; code-quality: bug fixes MUST include tests)

Run only through `just` recipes (`just test-backend`, `just test-frontend`, `just test-e2e` / `just pw test <name>`), after `just setup` in this worktree.

- **Go — `app/backend/internal/tmuxctl/parser_test.go`**: `%session-renamed $3 my new name` parses to the typed event with `SessionID == "$3"` and `Name == "my new name"`; a payload with no name (`%session-renamed $3`) is `MalformedEvent`; `%session-changed $1 name` is still ignored. `TestParseLine_UnknownLoggedOnce` must not depend on `session-renamed` being unknown.
- **Go — `app/backend/internal/tmuxctl/client_test.go`**: a stream of `%begin …` then `%session-renamed $1 beta` advances `Generation()` and increments the recording sink's `sessionsChanged` count — modeled on `TestClient_UnlinkedWindowBumpsGeneration` / `TestClient_DispatchAndGenerationBump`.
- **Vitest — pure helper** (`app/frontend/src/lib/navigation.test.ts`): the liveness rule — window in the raw snapshot and not optimistically killed → no redirect, whatever the merged list says; window absent from raw → the existing redirect targets; optimistically killed window or group → redirect even though raw still lists it.
- **Vitest — `AppShell` regression** (`app/frontend/src/app.test.tsx`): the harness there already publishes a new `sessionsSnapshot` and notifies listeners (see "preserves the Settings address when an external close redirects to a surviving window", ~line 2651), and it uses the real `OptimisticProvider` and window store, so it reproduces the stale render. Add:
  - renaming the viewed tab's session in the snapshot leaves the path at the same `/srv/<id>`;
  - moving the viewed window into another session in the snapshot leaves the path unchanged;
  - after a rename has settled, removing the renamed session from the snapshot still redirects to `/srv` (the rename must not disarm the genuine-kill redirect);
  - the existing external-close test keeps passing unmodified.
- **Playwright e2e** (`app/frontend/tests/e2e/`, new spec with the file-header and per-test **Proves:** / **Steps:** intent comments the constitution requires): on the rig's isolated tmux server, open a tab, rename its group, wait until the sidebar shows the new name as real data, and assert the URL still names the same window and the terminal is still mounted. Cover the external `tmux rename-session` path (via the `_tmux.ts` helper) and the in-app rename. Because the backend fix makes the snapshot land promptly, the test should not need a 12 s wait; a rename that only lands after the safety poll is itself a failure of fix 2.

### 4. PR evidence (Constitution § PR Evidence)

This is an observable web-UI behavior fix, so the PR needs Playwright verification on the throwaway rig and before/after recordings made with `just demo` — never a live `rk serve` or the user's tmux server.

- A demo spec under `app/frontend/tests/demo/<name>.demo.ts` that views a tab, renames its group, and holds long enough to show the outcome; record with `just demo <name> --before` to get the `-before-` / `-after-` pairs on BOTH the desktop (1280×800) and mobile (375×812) projects.
- The **Before** recording must show the bounce on the base branch. There the rename only lands with the 12 s safety poll, so the demo has to hold for longer than that after the rename; the **After** recording shows the name landing promptly and the route staying put.
- The bug was observed in the desktop app, but the fix lives in SPA code shared by browser and shell (`app.tsx`, `lib/navigation.ts`) and in the Go backend. It touches neither `app/desktop/src/` nor a shell-only SPA path (the `runkitShell` bridge, the native web-tile engine, popout), so the web lane is the required evidence and no shell recording is needed. If the implementation does end up touching a shell-only path, the shell lane becomes required.
- Attach with `gh pr create --attach` / `gh pr edit --attach`; label **Before** / **After** with scenario and viewport; list the scenarios exercised and their results; report nothing unverified as passing (the move case in particular: say whether it was exercised in a browser or only by unit test).

### Out of scope

- The create-group flow ergonomics seen in the same recording: "New group" copying the current tab's name/folder, not navigating to the new group, and the ghost row appearing at the bottom then jumping. The user asked only for the redirect and its cause.
- Changing the optimistic rename overlay so the row re-sorts before real data arrives. With fix 2 the real snapshot lands promptly, so the overlay is short-lived.
- The deliberate `navigate({ to: "/$server" })` in the two UI single-tab move paths.
- Restructuring the window store's sync timing or its `(server, session name)` keying.

## Affected Memory

- `run-kit/ui/routes-and-shell`: (modify) § Kill-redirect gate and the matching Design Decision — state the present rule: only a window previously seen on this route can trigger the redirect (`lastSeenWindowRef`), and a window still present in the raw SSE snapshot with no optimistic kill is never treated as gone, so a group rename or an external move keeps the user on the tab. The section currently still describes the `currentWindowEverSeenRef` + `lastObservedUrlKeyRef` shape that #1243 replaced.
- `run-kit/daemon-lifecycle`: (modify) the `ParseLine` notification list (add `%session-renamed`; the line also still says `%unlinked-window-*` are silently dropped, which the code no longer does) and the `hubSink` / Active-Window Event Derivation text — the `$sid`→group map refreshes on `%session-renamed` as well as `%sessions-changed`.
- `run-kit/tmux-sessions`: (modify) only if its active-window-highlight paragraph enumerates the events that refresh the `$sid`→group map; add the rename there.

## Impact

**Frontend**

- `app/frontend/src/app.tsx` — the kill-redirect effect (~lines 2619–2655); reuses `rawSessions` (~line 946) / `rawWindowIds` (~line 1086).
- `app/frontend/src/lib/navigation.ts` + `navigation.test.ts` — the pure redirect decision.
- `app/frontend/src/app.test.tsx` — `AppShell` regression tests.
- Possibly read-only use of `app/frontend/src/store/window-store.ts` (`killed` flag) and `app/frontend/src/contexts/optimistic-context.tsx` (`killed` overlay) to detect optimistic kills; `useMergedSessions` itself is not expected to change under the chosen direction.
- New e2e spec under `app/frontend/tests/e2e/`, new demo spec under `app/frontend/tests/demo/`.

**Backend**

- `app/backend/internal/tmuxctl/parser.go` (+ `parser_test.go`) — new event type and parser case.
- `app/backend/internal/tmuxctl/client.go` (+ `client_test.go`) — dispatch case.
- No API, route, payload-shape, config, or dependency changes. `EventSink` is unchanged. No new `exec` calls.

**Gates** (code-quality § Verification): `just lint` (the dispatch `switch` is a type switch with a `default`, so `exhaustive` is not expected to bite — confirm), `just test-backend`, frontend type check, `just test`, `just build`.

**Behavioral blast radius.** A session rename now triggers one extra snapshot rebuild per observed server client — the same cost a window add/close already pays, coalesced by `sseEventDebounce`. The redirect change is confined to the single stale render; every genuine-kill path keeps its current target.

## Open Questions

- In the stale render `sessionName` is briefly empty, and `docs/memory/run-kit/ui/terminal.md` documents that a resolved → `""` transition is the terminal's loss-of-identity signal (it bumps a probe reconnect). Does a group rename therefore also cost one terminal reconnect? Not observed as a user-visible problem in the recording. The chosen redirect gate would not change it; note what verification shows and fix it here only if it falls out naturally.
- `@rk_srv_session_order` stores group order as a JSON array of session NAMES, `RenameSession` only runs `tmux rename-session`, and the sidebar sorts names missing from the stored order last (`orderedSessions`, `sidebar/index.tsx` ~line 2730). On a server with a stored custom order, a rename may therefore drop the group out of its slot. Read from code, not reproduced, and not what the user asked for — a candidate follow-up, not part of this change.
- Mobile evidence: which rename affordance the mobile demo drives (drawer row vs. palette `Group: Rename`) is for the plan to pick; the external `tmux rename-session` path works on both viewports regardless.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Both fixes ship in this one change: the frontend redirect fix and the backend `%session-renamed` handling | Discussed — user said "yes, start the fixes" to both; backend-only was rejected because it only makes the bounce sooner | S:95 R:80 A:90 D:95 |
| 2 | Certain | While the URL's tab is alive, a change of its group's name (UI rename or external `tmux rename-session`) never navigates the user away | Discussed — this is the stated requirement; the route carries only the window id, which a rename does not change | S:95 R:85 A:90 D:90 |
| 3 | Certain | Every genuine-kill redirect keeps its current behavior and target, including the immediate redirect on optimistic UI kills (window `killed` flag, `markKilled` group overlay) | Discussed — #1243's kill coverage must survive; the optimistic paths were verified in `window-store.ts`, `use-dialog-state.ts` and `sidebar/index.tsx` | S:85 R:80 A:90 D:85 |
| 4 | Confident | Mechanism: gate the redirect on raw-snapshot liveness (window id still in `rawSessions` and no optimistic kill covers it), decided in a pure helper in `lib/navigation.ts`; `lastSeenWindowRef` stays | Discussion suggested the raw snapshot; `AppShell` already keeps `rawWindowIds` for the identical lag in popout liveness. The plan may refine the exact shape | S:70 R:85 A:75 D:55 |
| 5 | Confident | The store-sync timing and `useMergedSessions` are not restructured; the root-cause rewrite is recorded as an alternative only | Narrowest change that removes the bug; the rewrite shifts ghost-window claiming and touches every merged-list consumer | S:50 R:75 A:65 D:55 |
| 6 | Confident | The tab-moves-to-another-group case is covered by the same gate and a unit test; an externally moved tab keeps the user on it; the two UI single-tab move paths keep their explicit navigate to `/$server` | Same mechanism, and staying put is what happened before #1243. Reasoned from code, never observed — hence the required test and honest PR reporting | S:55 R:80 A:70 D:60 |
| 7 | Confident | Backend: parse `%session-renamed $<sid> <name>` into a new typed `SessionRenamedEvent`; dispatch calls the existing `sink.OnSessionsChanged()` and bumps generation; no new `EventSink` method | Discussion fixed the outcome (generation bumps); `OnSessionsChanged` already refreshes the `$sid`→group map a rename invalidates, and reusing it avoids widening the sink interface | S:70 R:90 A:80 D:60 |
| 8 | Confident | `handleSessionRename` gains no hub wake | The control-mode event covers UI and external renames alike (verified on tmux 3.8 for attached and non-attached sessions); a second wake path would be redundant | S:60 R:90 A:75 D:70 |
| 9 | Certain | Tests: Go parser + dispatch unit tests, Vitest for the pure helper and an `AppShell` regression, and a Playwright e2e spec with intent comments — all run via `just` recipes | Constitution § Test Integrity and § Test Intent Comments; code-quality "bug fixes MUST include tests"; `context.md` forbids direct test invocations | S:80 R:90 A:90 D:80 |
| 10 | Certain | PR evidence is the web lane: `just demo <name> --before` on desktop and mobile viewports; no shell recording | Constitution § PR Evidence — a shell recording is required only when the diff touches `app/desktop/src/` or a shell-only SPA path, which this fix does not, although the bug was seen in the desktop app | S:75 R:90 A:85 D:75 |
| 11 | Certain | Create-group flow ergonomics from the recording are out of scope | Discussed — the user asked only to fix the redirect and its cause | S:90 R:90 A:85 D:90 |
| 12 | Confident | The optimistic rename overlay is left as is; the row re-sorting when real data lands is accepted because fix 2 makes that prompt | Not requested; the late jump was a symptom of the 12 s wait, not a defect of the overlay itself | S:60 R:85 A:60 D:60 |
| 13 | Certain | Change type is `fix` | A regression from #1243 plus an unhandled tmux notification; no new capability | S:90 R:95 A:90 D:95 |

13 assumptions (7 certain, 6 confident, 0 tentative, 0 unresolved).
