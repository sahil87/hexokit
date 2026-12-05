# Intake: serialize cron entry-file writes

**Change**: 261205-b0nz-serialize-cron-entry-writes
**Created**: 2026-12-05

## Origin

> Execute steps L1 to L3 of the plan at fab/plans/sahil/26-12-05-cron-entry-lock.md (repo-relative; on main since 04f6be4a). Read the whole plan first: its 'Base' and 'Fix before landing' sections bind you. Then do L1-L3 as one new PR from main: take the listed files from PR #1260's head, apply fixes 1-4, run the L2 checks, and open the PR as L3 describes. Keep Ashish as the commit author of the lifted code. Do not do L4: asking Ashish to rebase #1260 is a user action after merge.

One-shot `/fab-new` invocation from a cold session. The design comes from the plan document, which was
written from a `/fab-discuss` session that evaluated PRs #1257–#1261. The plan is binding: read
`fab/plans/sahil/26-12-05-cron-entry-lock.md` in full before planning. Everything the plan leaves open
(the sentinel's name, the tick-path wait) is decided below from a read of the code on main and of
#1260's head.

Scope boundary set by the user: steps **L1, L2 and L3 only**. **L4 is out of scope**: do not comment
on #1260, do not message Ashish, do not touch the #1260 branch.

## Why

On main, every cron entry-file writer loads a server's entry file, changes it in memory and writes it
back atomically, with no lock around the three steps: `cron.Add`, `Remove`, `Update`, the flag setters
(`SetMuted`, `SetMuteLease`, `SetPinned`, all through `setFlag`), `SeedOperatorLoop` and
`SweepLegacyOperatorTicks`. Two writers that overlap (two `rk cron add` calls, or a CLI write during
the daemon tick's seed step) both load the same entries, and the second write drops the first one's
change. Only `rk cron edit` holds a lock, and that is the tick lock (`cron/.lock`), which the other
verbs never take.

If this is not fixed, an entry can silently disappear or a mute/pin can silently revert whenever two
writers overlap. The write is acknowledged to both callers, so nobody is told.

The fix already exists inside PR #1260 (`261204-j9h0-coordinator-runtime`, opened by GitHub user
`ashish-kumar-noon`). #1260 is +3,416 lines, of which the lock is about 190, spread over three of its
four commits and mixed with coordinator code in each. Basing on #1260 would mean deleting nearly all
of it, so this change lifts the lock files out into a new PR from main, and fixes four gaps before it
lands.

## What Changes

### 1. Lift the lock from #1260's head (plan § Base)

Source commit: `3db1fe617cf1d1291c52db2e6a2b1e1b8f69f2a8` (the head of PR #1260 when this intake was
written; locally also `refs/pr/1260`). **Pin to that SHA**, not to the moving ref. If the object is
missing locally: `git fetch origin pull/1260/head`.

Base: `origin/main` at `04f6be4a`. The local `main` branch in this worktree is stale (`d816b4e8`); the
working branch was created from `04f6be4a`, so do not rebase onto local `main`.

Verified while writing this intake: main has not touched any of the six code files since the merge
base (`2abbdde8`), so each is taken whole. Within `app/backend/internal/{cron,operator,filelock}` these
six files are the only ones #1260 changes, so the lift compiles on its own.

| File | Take from `3db1fe61` |
|---|---|
| `app/backend/internal/filelock/filelock.go` | Whole file (new package) |
| `app/backend/internal/cron/store.go` | Whole file |
| `app/backend/internal/cron/seed.go` | Whole file |
| `app/backend/internal/cron/edit.go` | Whole file (one comment line changes) |
| `app/backend/internal/cron/store_test.go` | Whole file (adds `TestConcurrentEntryUpdateAndAdd`) |
| `app/backend/internal/operator/store.go` | Whole file |
| `docs/memory/run-kit/cron.md` | Two hunks only, see below |

What the lifted code does:

- `internal/filelock.Exclusive(ctx, f)` polls `syscall.Flock(LOCK_EX|LOCK_NB)` every 25 ms until it
  gets the lock or `ctx` ends, and returns `ctx.Err()` on the deadline. The lock lasts until `f` is
  closed.
- `cron/store.go` adds `entryTransaction{lock *os.File; path, slug string; entries []Entry}` and
  `openEntries(dir, slug)`: validate the slug, `EnsureDir`, `os.Open(dir)`, take the exclusive flock
  on the **cron directory** with a 2 s deadline, then `loadForMutate`. `Add`, `Remove`, `Update` and
  `setFlag` open a transaction and `defer tx.lock.Close()`. `Add`'s body moves to
  `(*entryTransaction).add`.
- `cron/seed.go`: `SeedOperatorLoop` and `SweepLegacyOperatorTicks` open the same transaction.
  `SeedOperatorLoop` now appends through `tx.add(seeded)` instead of its own cap/ID/validate copy.
- `operator/store.go`: `acquireLock` replaces its hand-rolled poll loop with `filelock.Exclusive`
  under a `lockTimeout` context. Behavior is unchanged: 25 ms poll, `ErrBusy` after `lockTimeout`.
- Lock order: the tick lock (`cron/.lock`) may enclose an entry transaction (tick, `Edit`). An entry
  transaction never takes the tick lock.

**Memory hunks to lift** from `3db1fe61:docs/memory/run-kit/cron.md` (main changed one unrelated line
of this file since the merge base, so apply the hunks by hand, do not check the file out):

1. The new section, inserted directly before `## In-Place Edit`. Take the first paragraph only. **Drop
   the second paragraph** (it starts "The coordinator's deadline reminder is an ordinary role-targeted
   entry…"); it documents #1260's coordinator and has no place here.

   ```markdown
   ## Entry file transactions

   All entry-file writers take the same exclusive flock on the cron directory inode before loading the entries. They retain it through validation and atomic file replacement. This includes CLI and API changes, operator seeding and legacy sweeping. A writer waits up to two seconds for the entry transaction. The tick and edit paths take their separate `cron/.lock` first when needed. An entry transaction never acquires the tick lock. (j9h0)
   ```

2. In the `**The flock**` bullet of `## In-Place Edit`, the last sentence changes from
   "`add`/`rm`/`mute`/`pin` stay lock-free (entry writes are atomic and touch no log)." to
   "The entry transaction is nested inside the tick lock. Ordinary add, remove, mute and pin use only the entry transaction."

**The lift is one commit, authored by Ashish, made before any fix edit**, so the history shows exactly
what came from #1260:

```sh
git checkout 3db1fe617cf1d1291c52db2e6a2b1e1b8f69f2a8 -- \
  app/backend/internal/filelock/filelock.go \
  app/backend/internal/cron/store.go \
  app/backend/internal/cron/seed.go \
  app/backend/internal/cron/edit.go \
  app/backend/internal/cron/store_test.go \
  app/backend/internal/operator/store.go
# then hand-apply the two memory hunks above to docs/memory/run-kit/cron.md
git add <the seven paths>
git commit --author="ashish kumar <ashish.kumar@noon.design>" -m "fix: serialize cron entry-file writes" -m "<body>"
```

- Author identity: `ashish kumar <ashish.kumar@noon.design>`. The commits on #1260 are authored by a
  placeholder (`builder-a <builder-a@example.invalid>`), which credits nobody. The identity above is
  the one the merged PRs of `ashish-kumar-noon` carry on main (#963, #976, #1044, #1047).
- Commit body: say the files are lifted unchanged from PR #1260 at `3db1fe61`, and list them.
- Check after committing: `git diff 3db1fe61 HEAD -- <the six code paths>` prints nothing.
- Never amend or rewrite this commit afterwards. If lint or a test objects to lifted code, correct it
  in a later commit.
- The shell here is zsh, which does not word-split unquoted variables: pass paths as separate
  arguments or as an array.

The fab pipeline normally writes memory at hydrate. Here the two lifted hunks land with the lift
commit because the plan lists them as lifted material; hydrate then **extends** that section (§ 4
below) and does not recreate it.

### 2. Fix 1 — a sentinel for the entry-lock timeout, mapped to HTTP 409 and CLI exit 1

Today in the lifted code `openEntries` returns `fmt.Errorf("cron entries lock: %w", err)` for a timed
out wait. The surfaces handle that badly:

| Surface | Code on main | A lock timeout would surface as |
|---|---|---|
| `POST /api/cron/create` (`handleCronCreate`, `api/cron.go`) | every `cron.Add` error ⇒ 400 | 400 |
| `POST /api/cron/delete` (`handleCronDelete`) | `cron.Remove` error ⇒ 500 | 500 |
| `POST /api/cron/mute` (`handleCronMute`) | `SetMuted`/`SetMuteLease` error ⇒ 500 | 500 |
| `POST /api/cron/pin` (`handleCronPin`) | `SetPinned` error ⇒ 500 | 500 |
| `POST /api/cron/edit` (`handleCronEdit`) | `ErrEditContention` ⇒ 409, else 500 | 500 (from the nested `Update`) |

Decision: add a **new sentinel** in `internal/cron/store.go`, beside `openEntries`:

```go
// ErrEntriesBusy is returned when another writer holds the entry-file lock
// past the wait. Callers map it to HTTP 409 / CLI exit 1.
var ErrEntriesBusy = errors.New("cron entries busy — retry")
```

- `openEntries` returns `ErrEntriesBusy` (so `errors.Is` matches) when `filelock.Exclusive` fails with
  `context.DeadlineExceeded`. Any other lock error keeps the `cron entries lock: %w` wrap.
- A new sentinel, not `ErrEditContention`: that one's text is "cron tick in progress — retry", which
  would be false for a writer blocked by another CLI call. The plan allows either.
- API: all five handlers above answer **409** with the sentinel's message when
  `errors.Is(err, cron.ErrEntriesBusy)`. Prefer one small shared helper in `api/cron.go` over five
  copies of the check. All other statuses stay as they are (create's 400 for validation, 404 for an
  unknown id, `ErrEditContention` ⇒ 409).
- CLI: `rk cron add`, `rm`, `mute` (including `--for` and `--off`), `pin` (including `--off`) and `edit` return store errors as plain
  errors, which already exit 1 (usage errors exit 2 through `usageError`). Confirm that for each verb
  and add a test for at least one; no CLI code change is expected.
- The 2 s wait is a bare `2*time.Second` in the lifted `openEntries`. Name it (for example
  `entryLockWait`), and make it shrinkable by tests the way `operator.lockTimeout` is ("a var so tests
  can shrink it").

Tests: with the directory flock held from a second open file description (flock is per open file
description, so a second `os.Open(dir)` in the same test process blocks the writer), `Add`, `Remove`,
`Update`, `SetMuted`, `SetMuteLease` and `SetPinned` each return `ErrEntriesBusy` and leave the file
untouched. In `api`, test the status mapping. The API tests cannot shrink an unexported wait, so test
the mapping helper directly with the sentinel, plus at most one handler test under a real held lock.

### 3. Fix 2 — the tick waits briefly and skips the step

The tick holds the tick lock and then writes entries in three places, each of which now waits behind
a CLI writer:

- `seedLoop` → `SeedOperatorLoop` (`internal/cron/seed.go`)
- `seedLoop` → `SweepLegacyOperatorTicks`
- orphan GC → `Remove(dir, slug, e.ID)` (`internal/cron/tick.go`, about line 565). The plan names seed
  and sweep only; this third writer is on the same path and gets the same treatment.

The tick budget is `tickTimeout = 60 * time.Second` (`internal/cron/ticker.go`; `rk cron tick` uses the
same 60 s). Its comment says the bound "must also fit a respawn, the tick's longest legitimate work",
about 25 s of readiness wait plus the send. A 2 s wait does not fit in the worst case: a stalled
writer costs seed + sweep = 4 s per server, so ten servers plus one respawn already exceed 60 s. An
entry transaction is normally held for milliseconds, so the tick loses nothing by giving up early.

Decision: **the tick path waits 250 ms and skips the step for that tick.**

- `openEntries` takes the wait as a parameter. Two named waits: `entryLockWait = 2s` for the CLI/API
  writers, `tickEntryLockWait = 250ms` for the tick path.
- `SeedOperatorLoop` and `SweepLegacyOperatorTicks` are called only from `seedLoop` (and tests), so
  they use the tick wait. The orphan GC needs an unexported remove that takes the wait; the exported
  `Remove` keeps its signature and the 2 s wait.
- On `ErrEntriesBusy` the step is skipped quietly: no write, **no `Diagnostic`**, one `slog.Debug`.
  Seed, sweep and orphan expiry are idempotent and run again on the next tick 30 s later
  (`DefaultTickInterval`). The rest of the tick (load, evaluate, deliver, log) carries on. This matches
  how the tick treats a held tick lock (`ErrTickHeld`: a clean, quiet no-op).
- Any other error keeps today's diagnostics (`loop-seed-failed`, `legacy-sweep-failed`,
  `orphan-expire-failed`).

Tests: with the directory lock held, `seedLoop` returns no diagnostics and writes nothing, and it does
so in well under the 2 s CLI wait; after release the next call seeds. Same for the orphan GC skip.

### 4. Fix 3 — say in memory that one lock covers every server

The flock is on the cron directory, so a write for one server briefly blocks writes for every other
server. That is acceptable at current volumes (a transaction is a load plus one atomic replace; writers
are a few CLI/API calls and one tick every 30 s). Say so in `docs/memory/run-kit/cron.md`
§ Entry file transactions, and give the reason the lock is on the directory: its inode is stable across
the atomic entry-file replacements, which a lock on the entry file itself would not survive.

Hydrate also brings the lifted paragraph up to date with fixes 1 and 2, in present-truth style:

- the two waits (2 s for CLI/API writers, 250 ms for the tick's seed, sweep and orphan expiry, which
  skip the step for that tick);
- `ErrEntriesBusy` ("cron entries busy — retry") ⇒ HTTP 409 / CLI exit 1, on create, delete, mute, pin
  and edit;
- `internal/filelock` as the shared wait loop, also used by `internal/operator`'s state-file lock;
- replace the lifted `(j9h0)` citation with this change's `(b0nz)`;
- the API route table / status notes in the same file wherever they list the mutation routes' error
  statuses.

### 5. Fix 4 — a test for `internal/filelock`

`app/backend/internal/filelock/filelock_test.go` (new). The package ships from #1260 without a test.
Required: the **context-deadline path** — hold the flock through one open file description, call
`Exclusive` on a second one with a short deadline, and expect `context.DeadlineExceeded` after about
the deadline and not before. Also worth covering: an already-cancelled context returns its error
without taking the lock; a waiter gets the lock once the holder closes its file.

### 6. L2 checks and L3 PR

L2, all three must pass, always through `just` (never `go test` directly):

- `just lint`
- `just test-backend`
- `just test-backend-race` (the new concurrency tests are the reason)

L3 PR, **one new PR from main**:

- Title: `fix: serialize cron entry-file writes`
- Base: `main`.
- Body includes the line `No recording: internal backend locking, no UI behavior`, followed by the
  validation that was run (the three L2 commands and what the new tests prove), per Constitution
  § PR Evidence.
- Body states that the first commit is lifted unchanged from #1260 at `3db1fe61` and is authored by
  Ashish, and that the later commits are fixes 1–4 from the plan.
- Do **not** do L4.

## Affected Memory

- `run-kit/cron`: (modify) new § Entry file transactions (lifted paragraph, then extended with the two waits, `ErrEntriesBusy` ⇒ 409 / exit 1, the one-lock-for-all-servers note and `internal/filelock`); the § In-Place Edit flock bullet no longer says add/rm/mute/pin are lock-free; mutation routes gain the 409 status.

`run-kit/operator-state` describes the state-file lock as "polled non-blocking every 25ms for at most
5s, then fails with `ErrBusy`". That stays true, so it needs no change.

## Impact

- **Backend, new**: `app/backend/internal/filelock/` (`filelock.go`, `filelock_test.go`).
- **Backend, changed**: `app/backend/internal/cron/{store.go,seed.go,edit.go,tick.go,store_test.go}`
  plus tests for the sentinel and the tick skip; `app/backend/internal/operator/store.go`;
  `app/backend/api/cron.go` and its test; possibly a CLI test under `app/backend/cmd/rk/`.
- **API contract**: `POST /api/cron/create`, `/api/cron/delete`, `/api/cron/mute`, `/api/cron/pin` and
  `/api/cron/edit` can now answer **409** with `cron entries busy — retry`. No route, verb or body
  changes (Constitution IX holds: all POST).
- **CLI contract**: the cron mutation verbs can exit 1 with `cron entries busy — retry` after a 2 s
  wait. No flag or output changes.
- **Daemon**: a tick skips its seed, sweep or orphan-expiry step for a server when the entry lock is
  held past 250 ms, and retries on the next tick.
- **Frontend, desktop**: none. A 409 reaches the cron console through its existing error path.
- **No new dependencies**. `syscall.Flock` is already used by `internal/cron/lock.go` and
  `internal/operator/store.go`.
- **Constitution II (durable before acknowledged)**: strengthened; a write is no longer acknowledged
  and then overwritten by a concurrent writer.
- **PR #1260**: untouched. After this merges its lock hunks become redundant; rebasing it is L4, a user
  action.

## Open Questions

None blocking. The decisions the plan left open are recorded as assumptions below.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | New PR from `origin/main` (`04f6be4a`), not based on #1260; six code files taken whole from #1260's head, two memory hunks taken by hand | Plan § Base says so; verified main has not touched the six code files since the merge base | S:95 R:80 A:95 D:95 |
| 2 | Certain | Scope is L1–L3; L4 (asking Ashish to rebase #1260) is not done | User said so in the request | S:100 R:90 A:100 D:100 |
| 3 | Certain | Pin the lift to SHA `3db1fe61`, not the moving `refs/pr/1260` | That is #1260's head now; a pin keeps the lift reproducible if #1260 is pushed again | S:80 R:90 A:90 D:90 |
| 4 | Confident | The lift is one separate commit authored `ashish kumar <ashish.kumar@noon.design>`, made before any fix edit and never amended | User: "Keep Ashish as the commit author of the lifted code". #1260's commits carry a placeholder identity (`builder-a@example.invalid`); this is the identity on his merged PRs. Easy to re-author before merge | S:70 R:80 A:75 D:65 |
| 5 | Confident | The two lifted memory hunks go in the lift commit; hydrate extends the section | Plan lists `cron.md` in the take-table. Departs from memory-at-hydrate only for lifted text | S:65 R:85 A:70 D:60 |
| 6 | Certain | Fix 1 uses a new sentinel `ErrEntriesBusy` ("cron entries busy — retry"), not `ErrEditContention` | Plan allows either; `ErrEditContention`'s text ("cron tick in progress") would be wrong for writer-vs-writer contention | S:75 R:85 A:85 D:70 |
| 7 | Certain | 409 on all five mutation routes (create, delete, mute, pin, edit) through one shared helper; CLI needs no code change because plain errors already exit 1 | Plan: "map it to 409 and CLI exit 1, matching `rk cron edit`"; read of `api/cron.go` and `cmd/rk/cron_*.go` | S:85 R:85 A:85 D:80 |
| 8 | Confident | Fix 2: tick path waits 250 ms and skips the step quietly (debug log, no diagnostic), instead of keeping 2 s | Plan offers both; 2 s does not fit the 60 s tick budget in the worst case (4 s per server plus a ~25 s respawn). Steps are idempotent and rerun in 30 s | S:70 R:80 A:80 D:65 |
| 9 | Confident | The tick's orphan-GC `Remove` gets the same short wait and skip as seed and sweep | Plan names seed and sweep only, but the GC remove is the same tick-path wait | S:55 R:85 A:80 D:75 |
| 10 | Confident | The 250 ms value for the tick wait | Ten 25 ms polls; far above a normal transaction (milliseconds) and small against the tick budget. One constant to change | S:45 R:90 A:65 D:55 |
| 11 | Certain | Fix 3 is a memory note only; the lock stays on the cron directory | Plan: "Acceptable at current volumes; say so in the memory file" | S:95 R:85 A:90 D:95 |
| 12 | Certain | Fix 4: `filelock_test.go` covers the context-deadline path | Plan fix 4 | S:95 R:95 A:95 D:90 |
| 13 | Certain | PR title `fix: serialize cron entry-file writes`, body line `No recording: internal backend locking, no UI behavior`, checks `just lint` / `just test-backend` / `just test-backend-race` | Plan steps L2 and L3 verbatim | S:100 R:90 A:95 D:100 |

13 assumptions (8 certain, 5 confident, 0 tentative, 0 unresolved).
