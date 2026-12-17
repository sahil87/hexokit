# Plan: Add Worktree (`wt`) Options Pill & 4-Mode Popover to Cmd+T / Cmd+D Launcher

**Change**: 261217-5kyq-cmd-t-wt-options-picker
**Intake**: `intake.md`

## Requirements

### Backend Engine & Validation: Worktree (`wt create`) Flags

#### R1: Pre-Subprocess Git Ref & PR Number Validation
All user-supplied git ref, branch, and PR number inputs MUST be validated before any subprocess invocation (Constitution §I). `validate.ValidateGitRef(ref, label)` SHALL accept valid refs (branch names, remote refs like `origin/main`, tags, short/full SHAs, `HEAD~N`) and reject empty/oversized (>256 chars), leading `-`, whitespace, control/NUL bytes, `..`, `@{`, `\`, `:`, `?`, `*`, `[`, trailing `.` or `/`, and `.lock` suffixes. `validate.ValidatePRNumber(raw)` SHALL accept only positive base-10 digits (`^[1-9][0-9]{0,7}$`).

- **GIVEN** a caller passes `worktreeBase: "--exec=evil"` or `worktreePr: "12;rm -rf /"`
- **WHEN** the HTTP handler validates the request
- **THEN** the request fails with HTTP `400` before `git` or `wt` is ever executed

#### R2: Extend `internal/riff` for Full `wt create` Mode Coverage
`riff.Options`, `riff.EffectiveSpec`, and `buildWtCreateArgs` SHALL support `WorktreePR` (`--pr <n>`), `WorktreeTemp` (`--temp <ref>`), `WorktreeNoInit` (`--no-init`), and `WorktreeInit` (`--init`) alongside existing `WorktreeName`, `WorktreeBase`, `WorktreeFetch`, `WorktreeNoUpstream`, `WorktreeBranch`, and `CheckoutBranch`. In checkout mode (`Where == "checkout"`), all worktree-creation flags SHALL be ignored/blanked.

- **GIVEN** `EffectiveSpec{Where: "worktree", WorktreePR: "1421", WorktreeNoInit: true}`
- **WHEN** `buildWtCreateArgs` runs
- **THEN** it produces `["create", "--pr", "1421", "--no-init", "--json", "--non-interactive", "--open", "skip"]`
- **GIVEN** `EffectiveSpec{Where: "worktree", WorktreeTemp: "v3.26.0", WorktreeInit: true}`
- **WHEN** `buildWtCreateArgs` runs
- **THEN** it produces `["create", "--temp", "v3.26.0", "--init", "--json", "--non-interactive", "--open", "skip"]`

### Backend API: Local Git Targets & Spawn / Fork Extensions

#### R3: Fast Local-Only Git Targets Endpoint (`GET /api/git/wt-targets`)
The server SHALL expose `GET /api/git/wt-targets?server=<srv>&session=<ses>[&windowId=@N]` returning local-only git ref and worktree metadata with bounded subprocess timeouts (≤ 5 s) and zero network `gh` calls. Outside a git repository, it SHALL return `200 {"inGitRepo":false}`. Inside a git repository, it SHALL return `inGitRepo: true`, `repoRoot`, `head` (`{branch, sha, detached, ahead, behind}`), `defaultBase` (from `refs/remotes/origin/HEAD`, or `""` when absent), `branches` (local + remote refs joined against `gitinfo.ListWorktrees` with `worktree: {name, path}` filtered via `resolveWorkingDir`), `tags` (up to 30 recent tags), and `prs` (open PRs matching the repo's origin NWO read strictly from the in-memory `prstatus` cache, or `[]`).

- **GIVEN** a tmux window rooted in a git worktree with `origin/HEAD -> origin/main` and another branch `feat/a` checked out in `calm-badger`
- **WHEN** the client calls `GET /api/git/wt-targets?server=work&session=main&windowId=@2`
- **THEN** the response is `200` with `defaultBase: "origin/main"`, `head` matching the focused checkout, and the `feat/a` branch entry carrying `worktree: {name: "calm-badger", path: "..."}`
- **GIVEN** a tmux window rooted in `/tmp` (non-git)
- **WHEN** the client calls `GET /api/git/wt-targets`
- **THEN** the response is `200 {"inGitRepo":false}`

#### R4: Extend `POST /api/riff` with Worktree Target Options & Verified `cwd` Reuse
`POST /api/riff` SHALL accept optional additive JSON fields `worktreeBase`, `worktreeFetch`, `worktreeBranch`, `checkoutBranch`, `worktreePr`, `worktreeTemp`, `worktreeNoInit`, `worktreeInit`, and `cwd`. All worktree modes SHALL be validated for mutual exclusivity and flag compatibility before any subprocess runs (returning `400` on conflict). Remote `worktreeBase` values SHALL automatically set `WorktreeNoUpstream: true`. `kind: "shell"` SHALL allow all worktree fields. When `where: "checkout"` includes `cwd`, the handler SHALL verify `cwd` via `resolveWorkingDir` AND confirm it matches a live worktree path from `gitinfo.ListWorktrees` for the session's repo before rooting the window there (rejecting non-matching paths with `400`).

- **GIVEN** a `POST /api/riff` request with `where: "worktree"`, `worktreeBase: "origin/main"`, `worktreeFetch: true`, `worktreeBranch: "feat/foo"`
- **WHEN** the handler invokes `riff.Spawn`
- **THEN** `WorktreeBase`, `WorktreeFetch`, `WorktreeBranch`, and `WorktreeNoUpstream: true` are forwarded cleanly
- **GIVEN** a `POST /api/riff` request with both `worktreeBase` and `checkoutBranch` (or `cwd` outside the repo's worktrees)
- **WHEN** the handler validates the body
- **THEN** it returns HTTP `400` and creates nothing

#### R5: Extend `POST /api/windows/{windowId}/fork` with Worktree Overrides & Existing-WT Reuse
`POST /api/windows/{windowId}/fork` SHALL accept optional query parameters `worktreeBase`, `worktreeFetch`, `worktreeBranch`, `checkoutBranch`, `worktreePr`, `worktreeTemp`, `worktreeNoInit`, `worktreeInit`, and `cwd`. When `where=worktree` and NO explicit worktree-target parameter is supplied, the handler SHALL preserve existing behavior by resolving `forkHeadCommit(gitRoot)` as `WorktreeBase` (Decision 1b). When an explicit worktree-target parameter is supplied, it SHALL validate via the shared validator and forward into `riff.Options` (setting `WorktreeNoUpstream: true` for remote `worktreeBase`). When `where=checkout` and `cwd` is supplied, it SHALL validate `cwd` against the source repo's live worktrees and root the fork at that existing worktree path (Decision 2a).

- **GIVEN** a `POST /api/windows/@4/fork?where=worktree` with no extra worktree params
- **WHEN** the handler spawns the worktree fork
- **THEN** `WorktreeBase` equals the source checkout's resolved `HEAD` SHA
- **GIVEN** a `POST /api/windows/@4/fork?where=worktree&worktreePr=1421`
- **WHEN** the handler spawns the worktree fork
- **THEN** `WorktreePR` is `"1421"` and `WorktreeBase` is empty

### Frontend Launcher (`TabLauncherOverlay`): W1 Pill, Smart Auto Default & 4-Tab Popover

#### R6: Pure Worktree Selection Model & Smart Auto Default (1b, 2a)
`app/frontend/src/lib/tab-launcher.ts` SHALL expose a pure worktree selection model (`TabLauncherWtState`, `initialWtState`, `wtPillLabel`, `wtSubtitlePrefix`, `buildWtLaunchPayload`, `sanitizeNewBranchName`, PR `#N` detector). Under Auto (`explicit: false`, Decision 1b): fresh worktrees (`4` `term-wt`, `5` `agent-wt`) SHALL resolve to `targets.defaultBase` with `fetch: true` (falling back to `HEAD` with `fetch: false` when `defaultBase` is absent), while `fork-wt` (`6`) SHALL resolve to default source `HEAD` with no explicit override params. Under an explicit override (`explicit: true`), all Column-2 actions (`4`, `5`, `6`) SHALL use the selected mode. Under `mode === "checkout"` with an already-checked-out worktree (`checkoutExisting`, Decision 2a), `buildWtLaunchPayload` SHALL emit `where: "checkout"` with `cwd: checkoutExisting.path`.

- **GIVEN** `targets.defaultBase === "origin/main"` and `explicit === false`
- **WHEN** `buildWtLaunchPayload` is called for `agent-wt` (`isFork: false`) vs `fork-wt` (`isFork: true`)
- **THEN** `agent-wt` produces `{ where: "worktree", worktreeBase: "origin/main", worktreeFetch: true }` and `fork-wt` produces `{ where: "worktree" }` (leaving `fork.go` to pin source HEAD)
- **GIVEN** `mode === "checkout"` and `checkoutExisting === { name: "calm-badger", path: "/repo.worktrees/calm-badger" }`
- **WHEN** `buildWtLaunchPayload` is called
- **THEN** it produces `{ where: "checkout", cwd: "/repo.worktrees/calm-badger" }`

#### R7: W1 Column-2 Header Pill & 4-Tab Searchable Popover (`W` / `F` / `Esc`)
`TabLauncherOverlay` SHALL implement W1 (0 px extra height at rest): when `inGitRepo` is true, Column 2's header SHALL display `New worktree` (or `Existing WT · <name>` when targeting an existing worktree) beside a clickable pill button (`data-testid="launcher-wt-pill"`, hotkey `W`) displaying the active target (`⎇ origin/main ↻`, `⎇ off HEAD`, `⎇ co <branch>`, `⎇ in <wt>`, `⎇ PR #<n>`, `⎇ temp <ref>`). Opening the pill (`W` or click) SHALL close the preset popover and render a searchable 4-tab popover (`data-testid="launcher-wt-popover"`) with tabs `New off base`, `Checkout`, `PR #`, and `Temp` (Decision 3a):
- Typing `#<digits>` in search SHALL auto-switch to the `PR #` tab and offer a direct `Use PR #<n>` row.
- `New off base` SHALL offer `HEAD (<branch>)`, remote/local branches, tags, an optional new branch name input, `--fetch` toggle (auto-enabled on remote ref pick), and `--no-init` toggle.
- `Checkout` SHALL badge already-checked-out branches with `in <wt-name>` and launch seamlessly inside that worktree (Decision 2a).
- `PR #` SHALL list cached open PRs (disabling fork PRs with a hint), accept arbitrary `#<n>`, and offer `--no-init`.
- `Temp` SHALL list tags/refs/branches and offer `--init` (off by default).
- Popover footer SHALL provide `Reset Auto` (when `explicit === true`) and `Apply ↵`.
- Keyboard loop: bare `1`–`6`, `↑↓←→`, `Tab`, `P`, `W`, `F` (quick-toggle `--fetch` in `base` mode when no popover/input focused), and two-step `Esc` (closes open popover and restores focus to `dialogRef` before dismissing). Typing inside inputs SHALL NEVER fire launcher shortcuts. Dismissing the launcher SHALL reset worktree state to Auto.

- **GIVEN** the user opens `Cmd+T` inside a git feature worktree (`arctic-treefrog`) with `origin/main` as `defaultBase`
- **WHEN** `TabLauncherOverlay` blooms
- **THEN** Column 2's header pill shows `⎇ origin/main ↻ [W]`, cards `4`/`5` show `origin/main ↻`, and card `6` shows `Off HEAD (arctic-treefrog)`
- **WHEN** the user presses `W`, types `#1421`, presses `Enter`, and presses `5`
- **THEN** the popover switches to `PR #`, selects `#1421`, closes back to the matrix, and `5` launches `POST /api/riff` with `worktreePr: "1421"`

### Documentation & Verification

#### R8: Wiki Index, E2E Coverage & Demo Evidence
`docs/specs/index.md` SHALL index `docs/wiki/cmd-t-wt-options-studies.html`. Playwright e2e tests (with `Proves:`/`Steps:` JSDoc comments per Constitution § Test Intent Comments) SHALL verify W1 rendering, `W` popover navigation across all 4 tabs, `#N` PR auto-switch, existing-worktree reuse, and `Reset Auto`. A desktop demo spec at `app/frontend/tests/demo/cmd-t-wt-options.demo.ts` SHALL exercise the real UI flow for `just demo cmd-t-wt-options --desktop-only`.

- **GIVEN** the full test suite and demo spec
- **WHEN** `just lint`, `just test-backend`, `tsc --noEmit`, `just test-frontend`, and Playwright e2e run
- **THEN** all checks pass with zero regressions

### Design Decisions

#### W1 Column-2 Header Pill over Symmetric Strip (W2) or Inline Bar (W3)
**Decision**: Place the `wt` target trigger inline in Column 2's header (`⎇ <target> [W]`) opening an anchored 4-tab searchable popover.
**Why**: Unlike `gig` presets (which affect 4 of 6 cards across both columns), `wt` options affect only Column 2. W1 adds 0 px vertical height at rest, keeps row alignment intact across Columns 1 and 2, and visually scopes the control to Column 2.
**Rejected**: W2 (adds ~36 px vertical chrome and spans across Column 1 despite only affecting Column 2) and W3 (breaks horizontal row alignment between Columns 1 and 2 and squeezes chips into ~236 px).
*Introduced by*: 261217-5kyq-cmd-t-wt-options-picker

#### Smart Auto Default Split (Fresh `origin/<default> ↻` vs Fork `HEAD`)
**Decision**: Under Auto (`explicit: false`), fresh worktrees (`4`/`5`) default to `origin/<default>` with `--fetch` and `WorktreeNoUpstream` (falling back to `HEAD` when no remote default exists), while `fork-wt` (`6`) stays pinned to the source checkout's `HEAD` SHA unless explicitly overridden.
**Why**: Eliminates the hidden footgun where `Cmd+T → 5` inside a feature worktree silently stacks on that feature branch, while keeping forked conversations aligned with the exact commit the chat was discussing.
**Rejected**: Keeping `HEAD` as default for `4`/`5` (preserves accidental stacking off stale/feature branches) or defaulting `fork-wt` to `origin/main` (diverges the forked agent's working tree from the code in its transcript).
*Introduced by*: 261217-5kyq-cmd-t-wt-options-picker

#### Repo-Worktree-Verified `cwd` Reuse for Already-Checked-Out Branches
**Decision**: In the Checkout tab, branches already checked out in a worktree are badged `in <wt-name>` and launch with `where: "checkout"` + `cwd: <wt.path>`, which the backend validates against `gitinfo.ListWorktrees` for the target repo.
**Why**: Git forbids checking out the same branch in two worktrees; reusing the existing worktree turns a dead-end error into a smooth launch while enforcing Constitution §I by rejecting any `cwd` outside the repo's live worktrees.
**Rejected**: Letting `wt create --checkout` fail at launch time, or trusting arbitrary client-supplied `cwd` paths.
*Introduced by*: 261217-5kyq-cmd-t-wt-options-picker

## Tasks

### Phase 1: Backend Foundations (Validation, Engine & Git Collector)

- [x] T001 [P] Add `ValidateGitRef` and `ValidatePRNumber` in `app/backend/internal/validate/validate.go` with table-driven unit tests in `app/backend/internal/validate/validate_test.go` <!-- R1 -->
- [x] T002 [P] Extend `Options`, `EffectiveSpec`, `Spawn`/`SpawnObserved`, and `buildWtCreateArgs` in `app/backend/internal/riff/riff.go` with `WorktreePR`, `WorktreeTemp`, `WorktreeNoInit`, and `WorktreeInit`, plus unit tests in `app/backend/internal/riff/riff_test.go` and `app/backend/internal/riff/wtcreate_test.go` <!-- R2 -->
- [x] T003 [P] Add local-only git target collector (`CollectWtTargets`: HEAD branch/sha/ahead/behind, `origin/HEAD` defaultBase, `git for-each-ref` branches joined with `ListWorktrees`, recent tags, origin NWO) in `app/backend/internal/gitinfo/refs.go` + `refs_test.go`, and a read-only cached-open-PR lookup helper by repo NWO in `app/backend/internal/prstatus/` <!-- R3 -->

### Phase 2: Backend HTTP Endpoints

- [x] T004 Add `GET /api/git/wt-targets` handler in `app/backend/api/wt_targets.go` (wired in `app/backend/api/router.go`) with focused-window/session resolution, `resolveWorkingDir` worktree filtering, cached `prstatus` open PR projection, and unit tests in `app/backend/api/wt_targets_test.go` <!-- R3 -->
- [x] T005 Add shared worktree-option validation/mapping helper and extend `POST /api/riff` (`app/backend/api/riff.go`, `riff_test.go`) and `POST /api/windows/{windowId}/fork` (`app/backend/api/fork.go`, `fork_test.go`) with worktree target params, `WorktreeNoUpstream` for remote bases, and repo-worktree-verified `cwd` reuse <!-- R4, R5 -->

### Phase 3: Frontend Client, Pure Model & W1 Launcher UI

- [x] T006 [P] Extend `app/frontend/src/api/client.ts` (`getWtTargets`, `WtTargetsResponse`, extended `spawnRiff` and `forkWindow`) and `app/frontend/src/hooks/use-fork-window.ts` with unit tests in `client.test.ts` and `use-fork-window.test.tsx` <!-- R3, R4, R5, R6 -->
- [x] T007 [P] Add pure worktree selection state, Smart Auto default (1b), existing-WT reuse payload mapping (2a), pill/subtitle formatters, and `#N` PR detector in `app/frontend/src/lib/tab-launcher.ts` with unit tests in `app/frontend/src/lib/tab-launcher.test.ts` <!-- R6 -->
- [x] T008 Implement W1 Column-2 header pill (`launcher-wt-pill`), 4-tab searchable `W` popover (`launcher-wt-popover`), `F` quick-fetch, `Reset Auto`, two-step `Esc`, and input-safe keyboard gating in `app/frontend/src/components/tab-launcher-overlay.tsx`, wire target fetching & launch payload forwarding in `app/frontend/src/app.tsx`, and add unit tests in `tab-launcher-overlay.test.tsx` and `app.test.tsx` <!-- R7 -->

### Phase 4: E2E, Demo, Index & Verification

- [x] T009 Add Playwright e2e spec in `app/frontend/tests/e2e/tab-launcher-wt.spec.ts` (with `Proves:`/`Steps:` JSDoc comments), add desktop demo spec `app/frontend/tests/demo/cmd-t-wt-options.demo.ts`, and index `docs/wiki/cmd-t-wt-options-studies.html` in `docs/specs/index.md` <!-- R8 -->
- [x] T010 Run verification gates (`just lint`, `just test-backend`, `cd app/frontend && npx tsc --noEmit`, `just test-frontend`, and Playwright e2e for `tab-launcher-wt`) and confirm all pass <!-- R8 -->

## Execution Order

- T001, T002, T003 are independent and can execute first; T004 depends on T003; T005 depends on T001 and T002.
- T006 and T007 are independent of backend implementation details once wire shapes are settled; T008 depends on T006 and T007.
- T009 depends on T004, T005, and T008; T010 runs after all tasks complete.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `ValidateGitRef` and `ValidatePRNumber` reject flag-injection/invalid inputs and accept valid git refs and positive PR numbers, verified by unit tests
- [x] A-002 R2: `internal/riff` supports `WorktreePR`, `WorktreeTemp`, `WorktreeNoInit`, and `WorktreeInit` in `buildWtCreateArgs` and `Spawn`/`SpawnObserved`, blanked in checkout mode
- [x] A-003 R3: `GET /api/git/wt-targets` returns local-only HEAD, `defaultBase`, branches joined with live worktrees, recent tags, and cached open PRs (and `{inGitRepo:false}` outside git repos)
- [x] A-004 R4: `POST /api/riff` accepts, validates, and forwards all worktree target options (including with `kind: "shell"`), sets `WorktreeNoUpstream` for remote bases, and supports repo-worktree-verified `cwd` reuse in checkout mode
- [x] A-005 R5: `POST /api/windows/{windowId}/fork` preserves `HEAD`-pinned default when no worktree override is passed, honors explicit worktree target params when passed, and supports repo-worktree-verified `cwd` reuse
- [x] A-006 R6: Pure model in `tab-launcher.ts` implements Smart Auto default (1b: `origin/<default> ↻` for fresh `4`/`5`, `HEAD` for `fork-wt` `6`) and existing-worktree reuse payload (2a)
- [x] A-007 R7: `TabLauncherOverlay` renders W1 Column-2 header pill (`0 px` extra height at rest) and the 4-tab searchable `W` popover (`New off base`, `Checkout`, `PR #`, `Temp`) with `Reset Auto`, `F` fetch toggle, `#N` auto-switch, and clean dismiss reset

### Behavioral Correctness

- [x] A-008 R6: Launching `4` or `5` under Auto inside a feature worktree sends `worktreeBase: "origin/<default>"` + `worktreeFetch: true` instead of silently branching off the feature branch, while `6` (`fork-wt`) keeps source `HEAD`
- [x] A-009 R7: Selecting an already-checked-out branch in Checkout shows `in <wt-name>`, updates Column 2 header to `Existing WT · <name>`, and launches with `where: "checkout"` + verified `cwd`
- [x] A-010 R7: Opening `W` closes `P` (and vice versa), typing inside search or branch-name inputs never fires `1`–`6`/`P`/`W`/`F`/`Tab`, and pressing `Esc` closes the popover back to `dialogRef` before dismissing the launcher

### Scenario Coverage

- [x] A-011 R8: Playwright e2e (`tab-launcher-wt.spec.ts`) exercises W1 pill, 4-tab switching, `#N` PR entry, existing-worktree reuse, `Reset Auto`, and non-git hiding with `Proves:`/`Steps:` JSDoc comments
- [x] A-012 R8: `docs/specs/index.md` indexes `docs/wiki/cmd-t-wt-options-studies.html`, and `app/frontend/tests/demo/cmd-t-wt-options.demo.ts` exists and passes

### Edge Cases & Error Handling

- [x] A-013 R3: Repositories with no `origin/HEAD` remote default branch gracefully fall back to `HEAD` (fetch off) with zero errors
- [x] A-014 R4: Mutually exclusive worktree flags (e.g., `worktreeBase` + `checkoutBranch`, `worktreeTemp` + `worktreeNoInit`, `worktreeFetch` + `worktreePr`, worktree flags with `where: "checkout"`) return HTTP `400` before any subprocess runs
- [x] A-015 R7: Fork PRs in the `PR #` tab render disabled with a `fork (use checkout)` hint; `GET /api/git/wt-targets` failure degrades silently to `HEAD` without blocking launcher open

### Code Quality

- [x] A-016 Pattern consistency: Go and TypeScript code match surrounding conventions (thin handlers, `exec.CommandContext` with explicit timeouts, discriminated unions/narrowing over `as` casts, no magic strings)
- [x] A-017 No unnecessary duplication: `riff.go` and `fork.go` share worktree-option validation/mapping; `gitinfo.ListWorktrees` and `resolveWorkingDir` are reused
- [x] A-018 Verification gates pass: `just lint`, `just test-backend`, `tsc --noEmit`, `just test-frontend`, and targeted Playwright e2e pass cleanly

### Security

- [x] A-019 R1: No shell-string construction anywhere; every `git` and `wt` subprocess uses `exec.CommandContext` with explicit argument slices and bounded timeouts
- [x] A-020 R4: Client-supplied `cwd` on `POST /api/riff` and `POST /api/windows/{windowId}/fork` is strictly rejected with `400` unless it resolves to a live worktree path of the target repository

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/backend/internal/gitinfo/refs.go:285` (`ParseOriginNWO`) — overlaps with existing origin-URL parsers `ghhooks.ParseOriginURL` (`app/backend/internal/ghhooks/origin.go:13`) and `prstatus.parseOriginRepo` (`app/backend/internal/prstatus/prstatus_branch.go:313`); candidate for consolidation into a single shared helper

## Deferred Findings

- should-fix — `app/backend/internal/gitinfo/refs.go:285-320` — Parsimony (`reuse-existing-utility`): `ParseOriginNWO` duplicates hosted git remote URL parsing already present in `app/backend/internal/ghhooks/origin.go:13` (`ParseOriginURL`) and `app/backend/internal/prstatus/prstatus_branch.go:313` (`parseOriginRepo`), and drops the host so a non-GitHub origin with the same `owner/name` could match a GitHub viewer PR.
- should-fix — `app/frontend/src/components/tab-launcher-overlay.tsx:219-2225` — `TabLauncherOverlay` grew to ~2225 lines in a single component function; extracting the W1 popover UI and `wtPopItems` builder into a dedicated subcomponent/helper aligns with `fab/project/code-quality.md`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Reuse `gitinfo.ListWorktrees` + `resolveWorkingDir` as the allowlist for checkout `cwd` reuse | Enforces Constitution §I without inventing a second path-validation mechanism. | S:90 R:90 A:95 D:95 |
| 2 | Confident | `GET /api/git/wt-targets` uses `git symbolic-ref --quiet --short refs/remotes/origin/HEAD` for `defaultBase` and returns `""` when unset | Standard zero-network git lookup; gracefully degrades to `HEAD` in local-only or bare-remote repos. | S:85 R:90 A:90 D:85 |
| 3 | Confident | `POST /api/windows/{windowId}/fork` receives new worktree target options as query params (matching existing `where`, `detached`, `agent_preset` contract) | Keeps `fork.go`'s no-request-body contract intact and additive. | S:85 R:90 A:90 D:90 |
| 4 | Confident | Remote-base detection for automatic `WorktreeNoUpstream` checks whether `worktreeBase` begins with a known remote name (`<remote>/...`, e.g., `origin/...`) or resolves under `refs/remotes/` | Matches `wt create --fetch`'s own first-segment remote resolution rule. | S:80 R:90 A:85 D:85 |

4 assumptions (1 certain, 3 confident, 0 tentative).
