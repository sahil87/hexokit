# Intake: Fix Three Flaky Backend Tests

**Change**: 261207-4w54-fix-three-flaky-backend-tests
**Created**: 2026-12-07

## Origin

> Fix three intermittently failing backend tests in the HexoKit repo (Go backend in `app/backend/`). They fail PRs at random on CI's `Backend (go test)` job, which runs the suite under `-race` (`just test-backend-race`). Deliver one PR that makes them reliable. Never change implementation code just to satisfy a test; if the product has a real race or bug, fix it; if the test's own synchronization is wrong, fix the test. If one turns out to need a product decision, fix the others and explain.

One-shot request with a pre-investigation in the same session. Every root cause below was reproduced locally before this intake was written; the numbers are recorded so apply/review can re-verify them.

Failing tests and their CI evidence:

1. `TestSSEManagedStaleSocketWaitsForMembershipInterval` (`rk/api`, `api/sse_membership_test.go`) — `race detected during execution of test` (job 146460376400, run 47768847316 attempt 1).
2. `TestMCPRestoreProcedureE2E` (`rk/cmd/rk`, `cmd/rk/mcp_restore_e2e_test.go:185`) — `send = {"reason":"composer_changed",...}, want submit_unverified for the uninstrumented shell` (run 47768935662 on `main`, docs-only commit `f15bc315`).
3. `TestKindSeenWhileOnlyTheOptOutMarkerRemainsIsDropped` (`rk/internal/telemetry`, `internal/telemetry/sender_test.go:560`) — `collector received no ping` (job 146463661245, run 47768847316 attempt 2).

## Why

CI's `Backend (go test)` job fails PRs that did not cause the failure, forcing reruns and eroding trust in red builds. Two of the three are real product defects (a data race in the SSE hub; a lock helper that can skip its documented single attempt), and one is a test that depends on the runner's hostname and temp-path length. Leaving them means random red PRs and, for the two product bugs, a racy map access in the daemon's poll loop and telemetry pings silently skipped on a loaded machine.

Approach per failure follows the Test Integrity rule: product bugs are fixed in product code (1 and 3); the test-only nondeterminism (2) is fixed in the test, and the underlying scanner heuristic is left alone because changing it is a product decision about shared agent delivery.

## What Changes

### 1. SSE hub: data race on `retiredPRNudgeServers` (product fix, `app/backend/api/sse.go`)

Root cause (`api/sse.go:2018-2041` in `sseHub.poll`):

```go
h.mu.Lock()
retiredServers, observed := h.foldPollResults()
retiredPRNudgeServers := h.retiredPRNudgeServers
if len(retiredPRNudgeServers) != 0 {
    h.retiredPRNudgeServers = make(map[string]bool)
}
h.mu.Unlock()
...
if tracker := h.getPRNudge(); tracker != nil {
    tracker.retain(liveWindows, polledServers)
    if len(retiredPRNudgeServers) != 0 {          // line 2039: reads live map outside h.mu
        tracker.retain(nil, retiredPRNudgeServers)
    }
}
```

When the map is empty, the local aliases the live `h.retiredPRNudgeServers`. The poll goroutine then reads it (`len`, and `tracker.retain` iterating it) after unlocking, while the managed-socket watcher writes it under `h.mu` in `reapServerLocked` (`api/sse.go:2231-2232`, reached via `updateManagedServers` → `reapDepartedServerLocked`, `api/sse_membership.go:161`). `h.retiredPRNudgeServers` is guarded by `h.mu` (struct comment at `api/sse.go:403-405`).

Fix: take the map only when it was swapped out, so the local is either nil or a map no other goroutine can reach:

```go
var retiredPRNudgeServers map[string]bool
if len(h.retiredPRNudgeServers) != 0 {
    retiredPRNudgeServers = h.retiredPRNudgeServers
    h.retiredPRNudgeServers = make(map[string]bool)
}
```

Every other access (`reapServerLocked`, construction at `api/sse.go:590`) already holds `h.mu`.

Test: `TestSSEManagedStaleSocketWaitsForMembershipInterval` already catches the race under `-race` (it drives watcher reaps concurrently with the poll loop). Add a focused regression test in `api/` that runs the poll loop while a goroutine repeatedly reaps a departed managed server under `h.mu` (calling the real `updateManagedServers` / `reapServerLocked` path with a PR-nudge tracker installed so line 2039 is reached), so `-race` flags any future aliasing deterministically rather than ~5% of the time. If the existing test is judged sufficient during apply, record why instead of adding a duplicate.

Repro before: compiled `-race` test binary, 100 single runs of `^TestSSEManagedStaleSocketWaitsForMembershipInterval$` → 5/100 race-detected failures.

### 2. MCP restore e2e: prompt-length-dependent wrap (test fix, `app/backend/cmd/rk/mcp_restore_e2e_test.go`)

Root cause: the restored pane runs a login `bash` (tmux default-shell from `SHELL=<bash>`). With the hermetic temp `HOME` there is no `~/.bash_profile`, so Ubuntu's `/etc/profile` → `/etc/bash.bashrc` sets `PS1='${debian_chroot:+($debian_chroot)}\u@\h:\w\$ '`, which embeds the runner's user, hostname and the random-length `t.TempDir()` cwd. The pane is a detached 80-column default, so the echoed command `printf ok > resumed` soft-wraps at a position that varies per run. When the wrap puts `> resumed` (or ` > resumed`) at the start of the cursor row, `promptscan.ScanComposerAtCursor`'s bare-`>` rule (`internal/promptscan/composer.go`, the `glyph == '>' && !sideBorders` branch; `composerRow.prompt()` accepts a glyph that is the row's first non-padding cell followed by a space) identifies an agent composer holding `resumed`. `inject.verifyStagedComposer` (`internal/inject/inject.go`) then sees a composer that does not match the sent text and returns `ComposerChanged`, so `send` reports `composer_changed` instead of `submit_unverified`.

Repro before: sweep `TMPDIR` length 0..79 (one run each, varying the prompt length across all 80 wrap offsets) → exactly 2/80 fail (offsets 31 and 32 on this host), both with the CI error text. That matches the ~2.5% CI rate.

Fix (test only): make the restored shell's prompt deterministic and short so the command never wraps and never depends on the runner. Write `$HOME/.bash_profile` in the hermetic home (login bash reads it after `/etc/profile`) setting a fixed prompt, e.g.:

```sh
PS1='$ '
```

Verify during apply that `$` is not an installed composer glyph that would change the uninstrumented-shell path (the assertion must still observe `submit_unverified`); if it is, choose another fixed prompt with no composer glyph (e.g. `PS1='rk-test% '`). Update the test's header comment, which currently says "bash with no rc files as the restored shell", to state the pinned prompt and why (a host-dependent prompt makes the wrap position, and so the composer read, nondeterministic). Also check `skill_restore_e2e_test.go` (`TestSkillRestoreProcedureE2E`, which shares the helpers) for the same exposure and apply the same pin if it sends text through the engine.

Not changed (product decision, recorded in PR): the composer scanner cannot tell a soft-wrapped shell continuation row from a prompt row because `capture-pane` without `-J` carries no wrap flag; for an uninstrumented shell this fails closed (Enter withheld). Changing it touches shared agent delivery for every supported agent and needs its own decision and Playwright coverage.

### 3. Telemetry: zero-wait switch lock can skip its single attempt (product fix, `app/backend/internal/settings/telemetry.go` + `app/backend/internal/filelock/filelock.go`)

Root cause: `Sender.send` (`internal/telemetry/sender.go:288`) calls `settings.LockTelemetrySwitch(0)`, documented as "A zero wait tries once. A busy lock returns context.DeadlineExceeded." The implementation builds `context.WithTimeout(ctx, max(wait, tryLockWait))` with `tryLockWait = time.Millisecond`, then calls `filelock.Exclusive`, whose loop checks `ctx.Err()` *before* its first `flock(LOCK_EX|LOCK_NB)`. On a loaded runner (CI `-race`, many packages in parallel) more than 1 ms can pass between the context's creation and that check, so `Exclusive` returns `DeadlineExceeded` without ever trying the free lock. `send` logs at debug and returns with `sendAt` already cleared, so the deliver sequence produces no ping. In production the next tick re-arms the debounce, so a ping is delayed a minute or more; in the test the collector sees nothing.

Repro before: compiled `-race` binary, 400 runs of `^TestKindSeenWhileOnlyTheOptOutMarkerRemainsIsDropped$` with 48 in parallel on 8 cores (oversubscribed like CI) → 3/400 fail (`sender_test.go:560` ×2, `sender_test.go:538` ×1 — the same skip on the first deliver). 300 sequential unloaded runs → 0 failures.

Fix: make the zero-wait path a real single attempt that no clock can preempt.

- `internal/filelock`: add a one-shot non-blocking attempt, e.g.

  ```go
  // ErrBusy reports that another holder has the lock.
  var ErrBusy = errors.New("lock is held elsewhere")

  // TryExclusive makes one non-blocking attempt to lock f until it is closed.
  func TryExclusive(f *os.File) error
  ```

  `Exclusive` keeps its current semantics for every other caller (announce, cron, operator stores, apphome state lock, conductor) and may reuse `TryExclusive` internally.
- `settings.LockTelemetrySwitch(wait)`: try once with `TryExclusive`; on `ErrBusy` with `wait > 0`, fall back to `filelock.Exclusive` under `context.WithTimeout(wait)`; a busy lock still returns `context.DeadlineExceeded` (existing contract, asserted by `internal/settings/write_test.go:225-236`). Remove `tryLockWait`.
- Tests: unit test for `TryExclusive` (free lock → nil; held by another open file description → `ErrBusy`), and a settings test that `LockTelemetrySwitch(0)` acquires a free lock regardless of elapsed time. The telemetry test itself needs no change: its synchronous `take()` is correct once the sender's attempt is guaranteed.

## Affected Memory

- `run-kit/telemetry`: (modify) note that the sender's switch-lock take is a single non-blocking attempt (busy → this step sends nothing, the next step re-arms), in the switch-guarantee requirement.

## Impact

- `app/backend/api/sse.go` (poll loop; one block) + new/updated test in `app/backend/api/`.
- `app/backend/cmd/rk/mcp_restore_e2e_test.go` (and possibly `skill_restore_e2e_test.go`) — test-only.
- `app/backend/internal/filelock/filelock.go` (+ test), `app/backend/internal/settings/telemetry.go` (+ test).
- No API, CLI output, UI, or config change; no PR-evidence recording needed beyond the test loops (`No evidence:` label for UI/CLI evidence — behavior is internal).
- Verification: targeted `-race -count=N` loops (N ≥ 50) before/after per test, then `just test-backend-race` and `just lint`. Out of scope: `internal/tmux` `TestLaunchConductorWindow*` (fail locally only with the `rk` tmux shim first on PATH).

## Open Questions

- None blocking. The soft-wrap composer misread for uninstrumented shells is deliberately deferred as a product decision (see § 2).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Fix the SSE race in product code by taking `retiredPRNudgeServers` only when swapped out | Reproduced 5/100 under -race; the field is documented as guarded by h.mu and the aliased read happens after Unlock | S:95 R:90 A:95 D:95 |
| 2 | Certain | Fix the MCP e2e failure in the test by pinning a short deterministic prompt in the hermetic HOME | Sweep shows a deterministic 2/80 failure tied to host-dependent PS1 wrap; the test already claims hermeticity and documents an rc-free shell | S:90 R:90 A:85 D:85 |
| 3 | Confident | Leave the composer scanner's soft-wrap heuristic unchanged and flag it as a product decision | Fixing needs wrap metadata from tmux and touches shared delivery for all agents (Playwright coverage per constitution); fail-closed outcome is safe | S:80 R:80 A:75 D:70 |
| 4 | Certain | Fix the telemetry flake in product code: zero-wait LockTelemetrySwitch makes a real single attempt via a new filelock.TryExclusive | The documented "zero wait tries once" contract is violated when >1ms passes before the first flock; reproduced 3/400 under CPU oversubscription | S:90 R:85 A:90 D:85 |
| 5 | Confident | Keep filelock.Exclusive semantics unchanged for its other callers | Changing it to attempt after cancellation would let canceled requests take locks across five unrelated stores; the fix stays contained | S:80 R:85 A:80 D:80 |
| 6 | Confident | Add a focused -race regression test for the SSE aliasing alongside the existing test | Task asks to add or keep a test that catches the race; a dedicated test makes detection deterministic rather than ~5% | S:75 R:85 A:75 D:70 |

6 assumptions (3 certain, 3 confident, 0 tentative, 0 unresolved).
