# Plan: One tmux socket-folder resolver that honors TMUX_TMPDIR

**Change**: 261202-3s63-tmux-socket-dir-honors-tmux-tmpdir
**Intake**: `intake.md`

## Requirements

### tmux: Socket-folder resolution

#### R1: One resolver owned by `internal/tmux`
`internal/tmux` SHALL export a single socket-folder resolver returning
`filepath.Join(<TMUX_TMPDIR, or "/tmp" when unset or empty>, "tmux-<uid>")`, where `<uid>` is
`os.Getuid()`. The environment MUST be read at call time. The unexported `socketDirPath()` SHALL be
removed, and every former caller (`scanSocketDir`, the reaper's `reapCandidates` call) SHALL use the
exported resolver, so `ScanSocketDir`, `ListServers`, `ListServersStrict` and `rk mux reap` all resolve the
same folder.

- **GIVEN** `TMUX_TMPDIR` is unset **WHEN** the resolver runs **THEN** it returns `/tmp/tmux-<uid>`
- **GIVEN** `TMUX_TMPDIR=""` **WHEN** the resolver runs **THEN** it returns `/tmp/tmux-<uid>`
- **GIVEN** `TMUX_TMPDIR=/tmp` (or `/tmp/`) **WHEN** the resolver runs **THEN** it returns `/tmp/tmux-<uid>`
- **GIVEN** `TMUX_TMPDIR=/some/dir` **WHEN** the resolver runs **THEN** it returns `/some/dir/tmux-<uid>`
- **GIVEN** `TMUX_TMPDIR=/some/dir` and a live server socket in `/some/dir/tmux-<uid>/` **WHEN**
  `ListServers` runs **THEN** that server is listed

#### R2: The tmuxctl supervisor watches the resolver's folder
The supervisor's watch folder SHALL come from the `internal/tmux` resolver (no private rule, no
`Geteuid`). The `watchDirOverride` test seam SHALL remain and still take precedence. A missing folder is
still created with mode `0o700`.

- **GIVEN** `TMUX_TMPDIR=/tmp` and no override **WHEN** `Start` runs **THEN** the watched folder is
  `/tmp/tmux-<uid>`, not `/tmp`
- **GIVEN** `watchDirOverride` is set **WHEN** `Start` runs **THEN** the override is watched

#### R3: The supervisor opens only unix sockets
Only directory entries that are unix-socket files (and pass the existing `isTmuxSocketCandidate` name
rules) SHALL reach `openSocket`, both in `Start`'s initial scan and on fsnotify `Create`. The socket-mode
check SHALL be a single exported predicate in `internal/tmux`, also used by `filterSocketEntries` (whose
`*.lock` admission for the reaper is unchanged and NOT part of the predicate). A stat/`Info()` error
skips the entry. fsnotify `Remove` keeps the name-only filter (`closeSocket` on an unknown name is a
no-op).

- **GIVEN** a watched folder with a real socket `kits`, a regular file `notes.txt` and a regular file
  `kits.lock` **WHEN** `Start` runs **THEN** only `kits` is opened
- **GIVEN** a running supervisor **WHEN** a regular file is created in the folder **THEN** it is not
  opened; **WHEN** a unix socket is created **THEN** it is opened
- **GIVEN** a socket with an open Client **WHEN** its file is removed **THEN** the Client is closed

### Scripts: e2e clean-up path

#### R4: e2e teardown resolves the socket folder with the same rule
`scripts/test-e2e.sh` SHALL build its clean-up socket folder from `${TMUX_TMPDIR:-/tmp}/tmux-$(id -u)`
(both the bare-anchor `rm` and the family glob). `app/frontend/tests/e2e/global-teardown.ts` SHALL use the
same rule (`process.env.TMUX_TMPDIR || "/tmp"` + `tmux-${uid}`) for both its `readdirSync` and its
`rmSync`.

- **GIVEN** `TMUX_TMPDIR=/x` **WHEN** e2e teardown runs **THEN** it scans and removes under
  `/x/tmux-<uid>/`
- **GIVEN** `TMUX_TMPDIR` unset **WHEN** e2e teardown runs **THEN** it uses `/tmp/tmux-<uid>/` as before

### Docs: Comments and help text

#### R5: Comments and help text state the new rule
Every code comment and help string that states the old rule SHALL state `<TMUX_TMPDIR or /tmp>/tmux-<uid>`
instead: `internal/tmuxctl/doc.go`, `internal/tmuxctl/supervisor.go`, `internal/tmux/tmux.go`,
`internal/tmux/reaper.go`, `cmd/rk/reaper.go` (the `rk mux reap` help — a CLI-surface string, checked
against `shll standards`), and `cmd/rk/home_migration_e2e_test.go`'s hermetic-boot comment.

- **GIVEN** the diff **WHEN** grepping changed source for `/tmp/tmux-{uid}` / `/tmp/tmux-<euid>` as a
  statement of the rule **THEN** none remain in the listed files

### Verification: Show it working

#### R6: Before/after evidence on an isolated rig
The change SHALL be shown working on a throwaway rig started through `just` (`just dev`), never a live
`rk serve` and never the user's tmux servers, with a private `XDG_STATE_HOME`. The daemon runs with
`TMUX_TMPDIR=<P>` where `<P>` is a fresh private folder holding regular files plus `<P>/tmux-<uid>/` with
one non-`rk-test-*` tmux server (e.g. `tmux -L h7demo`, started with the same `TMUX_TMPDIR`). Before
(base) vs After (branch):

- **Before**: daemon log has `PTY unavailable, control-mode disabled` lines for the regular files; the
  demo pane's `@rk_pane_pathtail|@rk_pane_git_branch|@rk_pane_git_worktree` read `||` (empty).
- **After**: no such log lines for non-socket files; those options are set; `/api/servers` lists the
  demo server.
- Screenshots of the web terminal's pane border, labeled **Before** / **After**, desktop and mobile
  viewports, saved locally for the ship step to attach with `gh pr edit --attach` (never committed).

## Tasks

### Phase 1: Core Implementation

- [x] T001 Replace `socketDirPath()` with an exported resolver (suggested `SocketDir()`) in `app/backend/internal/tmux/tmux.go`; switch `scanSocketDir` and `app/backend/internal/tmux/reaper.go:173` to it <!-- R1 -->
- [x] T002 Extract the socket-mode check from `filterSocketEntries` (`app/backend/internal/tmux/tmux.go`) into an exported predicate (e.g. `IsSocketMode(fs.FileMode) bool`); `filterSocketEntries` uses it, `.lock` branch unchanged <!-- R3 -->
- [x] T003 In `app/backend/internal/tmuxctl/supervisor.go`, replace `resolveWatchDir()`'s private rule with the `internal/tmux` resolver (keep `watchDirOverride` precedence) <!-- R2 -->
- [x] T004 In `app/backend/internal/tmuxctl/supervisor.go`, gate `Start`'s scan (`e.Info()`) and the fsnotify `Create` path (`os.Lstat(ev.Name)`) on the T002 predicate; `Remove` stays name-only <!-- R3 -->

### Phase 2: Tests

- [x] T005 [P] Table test for the resolver (unset, empty, `/tmp`, `/tmp/`, other folder) in `app/backend/internal/tmux/` using `t.Setenv` and `os.Getuid()`; plus a test for the T002 predicate (socket vs regular file) <!-- R1 -->
- [x] T006 In `app/backend/internal/tmuxctl/supervisor_test.go`: add a helper that creates a real unix socket (`net.Listen("unix", …)`, closed via `t.Cleanup`) in a short `os.MkdirTemp("", "rk")` folder (sun_path limit — not `t.TempDir()`); convert every existing test that fakes sockets with `os.WriteFile` to the helper (`.lock` files stay regular files); add tests that a regular file and a `.lock` beside a real socket are ignored at start-up scan AND on fsnotify Create, and that `resolveWatchDir`/Start honors `TMUX_TMPDIR` via the resolver when no override is set <!-- R3 -->

### Phase 3: Integration

- [x] T007 [P] `scripts/test-e2e.sh` (~lines 196–212) and `app/frontend/tests/e2e/global-teardown.ts` (~lines 50–80): derive the socket folder from `TMUX_TMPDIR` per R4; update the adjacent comments <!-- R4 -->
- [x] T008 [P] Rewrite old-rule comments/help: `internal/tmuxctl/doc.go:16–17`; `internal/tmuxctl/supervisor.go` (~17–18, ~60–61, resolver doc); `internal/tmux/tmux.go` (resolver doc, `ScanSocketDir` ~3710, `filterSocketEntries` ~3741, `ListServers` ~3908); `internal/tmux/reaper.go:117`; `cmd/rk/reaper.go:33` (help text — check `shll standards` for the help-output standard); `cmd/rk/home_migration_e2e_test.go:48–56` <!-- R5 -->
- [x] T009 Run gates: `just lint`; scoped `go test` for `./internal/tmux/ ./internal/tmuxctl/ ./cmd/rk/` (run `go test` in `app/backend` scoped to these packages first, then `just test-backend`); `cd app/frontend && npx tsc --noEmit` <!-- R1 -->

### Phase 4: Evidence

- [x] T010 Produce R6 evidence on the isolated rig: build the scenario folder `<P>` (regular files + `<P>/tmux-<uid>/` with a `h7demo` server whose pane sits in a git repo), run base (a temporary worktree at the merge-base, removed afterwards) and branch through `just dev` with `TMUX_TMPDIR=<P>` and a temp `XDG_STATE_HOME`; capture the daemon-log grep, `tmux -L h7demo display -p '#{@rk_pane_pathtail}|#{@rk_pane_git_branch}|#{@rk_pane_git_worktree}'`, `/api/servers`, and Playwright screenshots of the pane border (desktop 1280×800 and mobile 375×812) into `.demo/h7-{before,after}-{desktop,mobile}.png`; record exact commands and results under `## Notes` for the PR body; kill `h7demo` and remove `<P>` afterwards <!-- R6 -->

## Execution Order

- T001 and T002 block T003/T004; T004 blocks T006
- T009 runs after T001–T008; T010 runs last

## Acceptance

### Functional Completeness

- [x] A-001 R1: `internal/tmux` exports one resolver returning `<TMUX_TMPDIR or /tmp>/tmux-<os.Getuid()>`; `socketDirPath` is gone and `scanSocketDir` and the reaper use the resolver
- [x] A-002 R2: the supervisor's watch folder comes from the `internal/tmux` resolver; no `Geteuid` and no bare-`TMUX_TMPDIR` rule remains; `watchDirOverride` still wins
- [x] A-003 R3: `Start`'s scan and the fsnotify `Create` path both reject non-socket entries before `openSocket`, via one exported predicate that `filterSocketEntries` also uses
- [x] A-004 R4: `scripts/test-e2e.sh` and `global-teardown.ts` derive the socket folder from `TMUX_TMPDIR` with a `/tmp` fallback
- [x] A-005 R5: the listed comments and the `rk mux reap` help text state the new rule

### Behavioral Correctness

- [x] A-006 R2: with `TMUX_TMPDIR=/tmp` the supervisor watches `/tmp/tmux-<uid>`, not `/tmp`
- [x] A-007 R1: with `TMUX_TMPDIR=/other`, `ListServers`/`ScanSocketDir` read `/other/tmux-<uid>`

### Scenario Coverage

- [x] A-008 R1: a resolver test covers unset, empty, `/tmp`, trailing-slash and another folder
- [x] A-009 R3: supervisor tests prove a regular file and a `.lock` beside a real socket are ignored at start-up and on Create, and existing tests use real unix sockets
- [x] A-010 R6: before/after evidence exists (log grep, pane options, `/api/servers`, screenshots) and Notes record commands and results, including any blocked coverage

### Edge Cases & Error Handling

- [x] A-011 R3: an entry whose `Info()`/`Lstat` fails is skipped, not opened; `Remove` of a never-opened name is harmless
- [x] A-012 R1: an empty `TMUX_TMPDIR` behaves as unset in Go and in both teardown scripts

### Code Quality

- [x] A-013 Pattern consistency: new code follows naming and structure of `internal/tmux` / `internal/tmuxctl`
- [x] A-014 No unnecessary duplication: one resolver and one socket-mode predicate; no second copy of either rule
- [x] A-015 Comments state constraints, never narrate history or cite change IDs (code-quality anti-pattern)
- [x] A-016 Tests: changed behavior is covered by Go tests; `just lint` and the affected Go packages pass
- [x] A-017 Test Integrity: supervisor tests were updated to the new spec (real sockets) — the implementation was not bent to fit regular-file fixtures

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`
- Evidence results (T010) are recorded here by apply, for the PR body.

### Apply notes (T009 full backend suite vs clean base)

- `cd app/backend && env -u TMUX -u TMUX_PANE go test ./... -count=1` on the branch: `internal/tmux`, `internal/tmuxctl` pass; failures in `rk/api`, `rk/cmd/rk`, `internal/{autopilot,daemon,desktop,gigsettings,gui,homemigrate,operatorloop}` (159 tests).
- The same nine packages on a clean checkout of the merge-base (`a014b499`) fail 160 tests; the failure sets are identical except three flakes (`TestDuplicate_copiesThenPutsOnlyWhenTheDescriptionDiffers`, `TestGigPresets_putSendsTheWholePresetAndReturnsTheFreshList` fail only on base; `TestCodeCommandsSorted` failed only in the branch's full run but fails on base too when run alone). Causes are host-environmental on macOS (unix socket path > `sun_path` from `t.TempDir()`: `bind: invalid argument`; `/var` vs `/private/var` symlink). **Not a pass of `just test-backend` on this host** — those packages are failing before and after this change; Linux CI is the authority for them.

### Apply notes (T010 evidence)

Rig: `just dev` per worktree (base = temporary `git worktree add --detach` at merge-base `a014b499`, removed afterwards; branch = this worktree), launched in its own process group by `scratchpad/rig.sh` with `env -u TMUX -u TMUX_PANE TMUX_TMPDIR=<P> XDG_STATE_HOME=<P>/state RK_CONFIG_DIR=<P>/cfg RK_PORT=<port> RK_CODE_SERVER_PORT=<port+2> just dev` (code-server is not installed here; presetting `RK_CODE_SERVER_PORT` makes dev.sh treat it as externally managed). Ports from `scripts/e2e-env.sh`: base 21297, branch 21129. `just dev` passes `TMUX_TMPDIR` through to the daemon unchanged (confirmed: base watches `<P>` itself, branch watches `<P>/tmux-501`).

Scenario `<P>` (fresh `/tmp/h7p.XXXXXX` per run, short path for `sun_path`): regular files `alpha beta gamma notes.txt` (+ `dev.log`, the rig's own log), `repo/` (git repo, branch `h7-demo-branch`), and `<P>/tmux-501/h7demo` from `tmux -L h7demo -f configs/tmux/default.conf new-session -d -s demo -c <P>/repo` (all tmux calls `env -u TMUX -u TMUX_PANE TMUX_TMPDIR=<P> tmux …`).

| | Before (base) | After (branch) |
|---|---|---|
| `grep -c "PTY unavailable, control-mode disabled"` daemon log | 5 (`alpha beta dev.log gamma notes.txt`) | 0 |
| `tmux -L h7demo display -p '#{@rk_pane_pathtail}\|#{@rk_pane_git_branch}\|#{@rk_pane_git_worktree}'` | `\|\|` (empty) | `h7p.HXmkt2/repo\|h7-demo-branch\|` |
| `curl /api/servers` | `[]` | `[{"name":"h7demo","sessionCount":1,"windowCount":1,…}]` |
| `tmuxctl: socket opened` | none | `socket=h7demo` |

Screenshots (Playwright chromium, `.demo/`, gitignored — attach with `gh pr edit --attach`): `h7-before-desktop.png` (1280×800), `h7-before-mobile.png` (375×812) at `/h7demo/1` on base show "Workspace not found — No workspace named h7demo"; `h7-after-desktop.png`, `h7-after-mobile.png` at `/h7demo/0` show the terminal with the pane border `h7p.HXmkt2/repo ⎇ h7-demo-branch zsh`.

Limitations / blocked coverage (not reported as passing):
- **`TMUX_TMPDIR=/tmp` pane-border Before screenshot: blocked.** Base `ListServers` always reads `/tmp/tmux-<uid>`, so a base server under a private `<P>` is invisible to the UI ("Workspace not found" instead of an empty border). Showing the border-only symptom needs a daemon with `TMUX_TMPDIR=/tmp` over the user's live `/tmp/tmux-501`, which the rules forbid. Evidence for that mechanism is the daemon-log lines and the `||` pane options (base opens control-mode clients against regular files in the watched folder and never against `h7demo`). The Before screenshots therefore show the `TMUX_TMPDIR=<other>` symptom, not the `/tmp` one.
- `@rk_pane_git_worktree` is empty in After because the demo pane is in a primary checkout, not a linked worktree; `@rk_pane_pathtail` and `@rk_pane_git_branch` are set.
- Before screenshots use `/h7demo/1`, After `/h7demo/0` (window addressing differs once the server resolves); both show the same workspace.
- Cleanup done: base daemon + branch daemon stopped (rig ports free), `h7demo` killed, both `<P>` folders removed, both temporary base worktrees removed; the user's `/tmp/tmux-501` was never written to.

### Apply notes (T009 gates)

- `just lint` → `0 issues.` `cd app/frontend && pnpm install --frozen-lockfile && npx tsc --noEmit` → clean.
- `go test ./internal/tmux/ ./internal/tmuxctl/ -count=1` → ok; `go test ./internal/tmuxctl/ -race -count=5 -run 'Supervisor|IsUnix'` → ok.
- New/changed tests: `internal/tmux/socketdir_test.go` (`TestSocketDir` unset/empty/`/tmp`/`/tmp/`/other, `TestScanSocketDir_HonorsTmuxTmpdir`, `TestIsSocketMode`); `internal/tmuxctl/supervisor_test.go` (real unix sockets in short `os.MkdirTemp("", "rk")` folders via `newSocketDir`/`makeSocket`; new `TestSupervisor_IgnoresNonSocketEntries`, `_WatchDirHonorsTmuxTmpdir`, `_CloseSocket`, `TestIsUnixSocket`).
- **macOS fsnotify caveat (found while converting fixtures to real sockets).** fsnotify's kqueue backend (macOS) never watches unix-socket files (`backend_kqueue.go`: "Don't watch sockets or named pipes"), so on macOS it (a) re-announces every existing socket as `Create` on any directory change — `openSocket` close-then-reopens each live Client — and (b) never delivers `Remove` for a socket. Linux inotify is unaffected. The regular-file fixtures had hidden this. Test consequences: event-driven assertions compare name *sets* (`distinct`), and `TestSupervisor_RemoveEvent` / `_OnSocketRemovedCallback` call `skipIfNoSocketRemoveEvents` (skip on darwin, run on Linux/CI); the platform-neutral `TestSupervisor_CloseSocket` covers the name-only close path directly. The production macOS behavior is pre-existing and unchanged by this change; flagged as a possible follow-up (not in H7 scope).

## Deletion Candidates

- `app/backend/internal/tmuxctl/supervisor.go:35` (`.lock` suffix branch of `isTmuxSocketCandidate`) — on both open paths the new `tmux.IsSocketMode` gate already rejects tmux's `.lock` files (they are regular files), so the name rule is now defense in depth only; keep or drop is a human call

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Evidence runs use a private `TMUX_TMPDIR=<P>` containing regular files + `<P>/tmux-<uid>/` instead of the brief's literal `TMUX_TMPDIR=/tmp` | On this host `/tmp/tmux-<uid>` holds the user's live servers; a daemon with `TMUX_TMPDIR=/tmp` would attach control-mode clients and stamp `@rk_pane_*` on them, violating Constitution § PR Evidence (never the user's tmux server) and plan Rule 4. `<P>` reproduces the identical mechanism (watching the base instead of `base/tmux-<uid>`) in isolation | S:70 R:80 A:75 D:60 |
| 2 | Confident | The demo server is a non-`rk-test-*` name (`h7demo`) under `<P>` | `isTmuxSocketCandidate` skips `rk-test-*`, and git-info stamping runs only for supervisor-opened servers, so the e2e rig's own `rk-test-e2e-*` server can never show `@rk_pane_pathtail` | S:75 R:85 A:85 D:75 |
| 3 | Confident | Use `just dev` (no `RK_SERVER_ALLOWLIST`) with a temp `XDG_STATE_HOME` for the rig | `just test-e2e` sets an allowlist scoped to its family, which would hide `h7demo` from `/api/servers`; a temp state home keeps snapshots out of the real state home | S:65 R:85 A:70 D:65 |
| 4 | Confident | Screenshots (not recordings) for the pane border | Constitution allows screenshots for static visual changes; the border is static | S:70 R:90 A:80 D:75 |
| 5 | Confident | Predicate shape `IsSocketMode(fs.FileMode) bool` (name may differ) | Works for both `DirEntry.Info()` and `os.Lstat`; keeps the `.lock` rule out | S:60 R:90 A:80 D:70 |

5 assumptions (0 certain, 5 confident, 0 tentative).
