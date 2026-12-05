# Cron entry lock — stop concurrent entry writes losing each other

> Plan doc, written 2026-12-05 from a `/fab-discuss` session (branch `cosmic-serval`, base d816b4e8)
> that evaluated PRs #1257–#1261. The fix already exists inside **#1260**
> (`261204-j9h0-coordinator-runtime`, by ashish-kumar-noon). This plan lifts it out so it can land
> without the coordinator.

**Problem.** On main, `cron.Add`, `Remove`, `Update`, the mute/pin flag setters, `SeedOperatorLoop`
and `SweepLegacyOperatorTicks` each load a server's entry file, change it in memory and write it back
atomically, with no lock around the three steps. Two writers that overlap (two `rk cron add` calls,
or a CLI write during the daemon's seed step) both load the same entries and the second write drops
the first one's change. Only `rk cron edit` holds a lock, and that is the tick lock.

**The fix in #1260.** Every entry-file writer takes an exclusive `flock` on the cron directory before
loading and holds it through the atomic replace (`openEntries` in `internal/cron/store.go`). A writer
waits up to 2 s. The tick lock (`cron/.lock`) stays separate and may enclose an entry transaction; an
entry transaction never takes the tick lock. A new `internal/filelock` package holds the wait loop,
and `internal/operator/store.go` switches to it.

---

## Base: a new PR from main, not #1260

#1260 is +3,416 lines. The lock is about 190 of them, spread over three of its four commits and mixed
with coordinator code in each, so basing on #1260 means deleting nearly all of it. main has not
touched any of the files below since the stack's merge base, so they can be taken from #1260's head
as they are.

| File | Take from `refs/pr/1260` |
|---|---|
| `app/backend/internal/filelock/filelock.go` | Whole file (new) |
| `app/backend/internal/cron/store.go` | Whole file |
| `app/backend/internal/cron/seed.go` | Whole file |
| `app/backend/internal/cron/edit.go` | Whole file (comment only) |
| `app/backend/internal/cron/store_test.go` | Whole file (adds `TestConcurrentEntryUpdateAndAdd`) |
| `app/backend/internal/operator/store.go` | Whole file |
| `docs/memory/run-kit/cron.md` | The "Entry file transactions" paragraph and the edited flock bullet only; drop the coordinator reminder paragraph |

Keep Ashish as the commit author.

---

## Fix before landing

1. **Lock timeout has no sentinel.** `openEntries` returns `fmt.Errorf("cron entries lock: %w", err)`.
   `api/cron.go` maps only `cron.ErrEditContention` to HTTP 409, so a timed-out add, remove, mute or
   pin would surface as a generic error. Add a sentinel (or reuse `ErrEditContention`) and map it to
   409 and CLI exit 1, matching `rk cron edit`.
2. **Daemon wait.** The tick's seed and sweep steps now wait up to 2 s behind a CLI writer. Confirm
   that fits the tick budget, or give the tick path a shorter wait and skip the step for that tick.
3. **One lock for all servers.** The lock is on the cron directory, so a write for one server briefly
   blocks writes for every other. Acceptable at current volumes; say so in the memory file.
4. **`filelock` test.** The package ships without its own test; add one for the context-deadline path.

## Steps

| # | Step |
|---|---|
| L1 | Branch from main, take the files above, apply fixes 1–4 |
| L2 | `just lint`, `just test-backend`, and `just test-backend-race` for the new concurrency test |
| L3 | PR: `fix: serialize cron entry-file writes`. Include Before/After CLI transcripts via `just demo <name> --before` with a command list in `app/backend/tests/demo/` for the lock-timeout exit and error. |
| L4 | After merge, ask Ashish to rebase #1260 so the lock hunks drop out of it |
