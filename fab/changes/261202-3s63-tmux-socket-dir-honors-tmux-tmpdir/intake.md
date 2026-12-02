# Intake: One tmux socket-folder resolver that honors TMUX_TMPDIR

**Change**: 261202-3s63-tmux-socket-dir-honors-tmux-tmpdir
**Created**: 2026-12-03

## Origin

> Execute step H7 (One tmux socket-folder resolver that honors TMUX_TMPDIR) of the plan at
> fab/plans/sahil/26-12-02-install-preflight-and-socket-dir.md. Read the whole plan first (Decisions and
> Rules bind you), then implement only the H7 Brief.

One-shot `/fab-new` from an operator executing a written plan (on `main` since a014b499). The plan's
**Decisions already taken** table binds this change and is not reopened here:

| Decision | Choice |
|---|---|
| tmux socket folder | One resolver, `<TMUX_TMPDIR or /tmp>/tmux-<uid>`, used by every reader in the daemon |

Plan rules that bind this change: verification of hexokit behavior uses the throwaway rig through `just`
recipes, never a live `rk serve` (Rule 5); never change anything on the host or a fleet machine (Rule 4);
the change updates the memory and spec files it touches, in the same change (Rule 7); merge mode is
confirmed with the user, not set by the plan (Rule 8). Only H7 is in scope — X2, X3, T1, R1, Z1 belong to
other agents/repos.

The H7 Brief, verbatim:

> - Make `internal/tmux` the single owner: `filepath.Join(<TMUX_TMPDIR or "/tmp">, "tmux-<uid>")`, using
>   `os.Getuid()` as tmux does. `socketDirPath()` becomes that resolver (exported under whatever name fits),
>   and `tmuxctl`'s `resolveWatchDir()` calls it. The supervisor's `watchDirOverride` test seam stays.
> - The supervisor treats only unix-socket files as servers, in both the start-up scan and the fsnotify
>   loop, reusing the mode check `filterSocketEntries` already has. A regular file in the watched folder
>   must never reach `openSocket`.
> - `scripts/test-e2e.sh`: build the clean-up path from `${TMUX_TMPDIR:-/tmp}/tmux-$(id -u)`.
> - Fix the comments that state the old rule (`tmuxctl/doc.go`, `supervisor.go`, `tmux.go`, `reaper.go`,
>   `cmd/rk/reaper.go`) and the memory files that describe the socket folder (start with
>   `docs/memory/run-kit/tmux-sessions.md` and `daemon-lifecycle.md`).
> - Tests: the resolver with `TMUX_TMPDIR` unset, `/tmp`, and another folder; the supervisor ignoring a
>   regular file and a `.lock` file beside a real socket.
> - **Show it working:** on the rig with `TMUX_TMPDIR=/tmp` in the daemon's environment, a new pane's
>   `@rk_pane_pathtail`, `@rk_pane_git_branch` and `@rk_pane_git_worktree` are set, and the daemon log has
>   no `PTY unavailable, control-mode disabled` lines for non-socket files. Also run once with
>   `TMUX_TMPDIR` pointing at a fresh temp folder and confirm the server list is not empty. Pane borders
>   are visible in the web terminal, so the PR needs before/after evidence per the constitution; base and
>   PR must both run with `TMUX_TMPDIR=/tmp`.

## Why

**The bug (todo item 14).** tmux places its socket folder at `$TMUX_TMPDIR/tmux-<uid>/` (or
`/tmp/tmux-<uid>/` when `TMUX_TMPDIR` is unset or empty). The daemon has two readers that disagree with
tmux and with each other:

1. `internal/tmuxctl/supervisor.go:347` `resolveWatchDir()` returns **`$TMUX_TMPDIR` itself** when set
   (missing the `tmux-<uid>` component), else `/tmp/tmux-<euid>` (effective uid, where tmux uses the real
   uid).
2. `internal/tmux/tmux.go:3698` `socketDirPath()` always returns `/tmp/tmux-<uid>` and **never reads
   `TMUX_TMPDIR`**. Its callers are `scanSocketDir` (so `ScanSocketDir`, `ListServers`,
   `ListServersStrict`) and the reaper (`internal/tmux/reaper.go:173`, `rk mux reap`).

**On a live machine.** ws-01 (Debian 12, hexokit v3.24.5) has `TMUX_TMPDIR=/tmp` in its login shell, so
the daemon inherits it. The supervisor therefore watches `/tmp` itself (~3,300 entries) instead of
`/tmp/tmux-<uid>/` where the real sockets live. Because the supervisor's start-up scan and fsnotify loop
filter by **name only** (`isTmuxSocketCandidate`), every regular file in `/tmp` is offered to
`openSocket` → `Open` → a tmux control-mode attach, which fails and logs
`tmuxctl: PTY unavailable, control-mode disabled` per file. The real servers never get a control-mode
Client, so the event-driven pane metadata the Client drives is never written: in a pane on ws-01,
`tmux display -p '#{@rk_pane_pathtail}|#{@rk_pane_git_branch}|#{@rk_pane_git_worktree}'` prints `||`
and pane borders show no path/branch. ws-02 and ws-03 are configured the same way; the Mac mini has no
`TMUX_TMPDIR` and is fine.

**If not fixed.** Every machine whose login profile sets `TMUX_TMPDIR` (which `docs/site/install.md`
explicitly tells users is allowed) loses pane borders' path/branch, gets log spam, and — when
`TMUX_TMPDIR` is anything other than `/tmp` — `ListServers` and `rk mux reap` look in `/tmp/tmux-<uid>`
and see no servers at all. Opening a control-mode client against a non-socket name is also hazardous in
its own right (the `.lock` comment in `supervisor.go` documents that attaching to a non-server name can
make tmux **create** a fresh server under that name).

**Why this approach.** One resolver owned by `internal/tmux` (the package that already owns the
socket-folder convention and `filterSocketEntries`) removes the divergence by construction; a socket-mode
check in the supervisor is defense in depth so a misconfigured watch folder can never again reach
`openSocket` with a regular file. Alternatives (patching `resolveWatchDir` alone, or only adding the mode
filter) each leave one of the two failure modes in place.

## What Changes

### 1. The resolver — `internal/tmux` becomes the single owner

Replace the unexported `socketDirPath()` in `app/backend/internal/tmux/tmux.go` (~line 3695) with an
exported resolver that mirrors tmux:

```go
// SocketDir returns the tmux socket folder for the current user, resolved the
// way tmux resolves it: <TMUX_TMPDIR>/tmux-<uid> when TMUX_TMPDIR is set and
// non-empty, else /tmp/tmux-<uid>. uid is the REAL uid (os.Getuid), as tmux uses.
// Single owner of the socket-folder rule: ListServers/ScanSocketDir, the reaper,
// and the tmuxctl supervisor all resolve through it.
func SocketDir() string {
	base := os.Getenv("TMUX_TMPDIR")
	if base == "" {
		base = "/tmp"
	}
	return filepath.Join(base, fmt.Sprintf("tmux-%d", os.Getuid()))
}
```

- Name: `SocketDir` is the suggested export (apply may pick another name that fits the package's existing
  `ScanSocketDir` / `LockSocketSuffix` vocabulary). Every internal caller of `socketDirPath()` switches to
  it: `scanSocketDir` (tmux.go ~3724) and `reapCandidates(ctx, socketDirPath(), …)` (reaper.go:173).
- `filepath.Join` cleans the path, so `TMUX_TMPDIR=/tmp/` and `TMUX_TMPDIR=/tmp` both give
  `/tmp/tmux-<uid>`.
- Env is read at call time (not cached at init), so tests can `t.Setenv("TMUX_TMPDIR", …)`.

### 2. The supervisor calls the resolver

`app/backend/internal/tmuxctl/supervisor.go`:

- `resolveWatchDir()` (line 346–352) becomes a call to `tmux.SocketDir()` (or is deleted and `Start` calls
  `tmux.SocketDir()` directly). The `Geteuid` variant disappears — one rule, real uid.
- `watchDirOverride` (line 81–83, consumed at 119–123) **stays** as the test seam, unchanged.
- `ensureWatchDir` keeps creating the folder with `0o700` when missing (now `<base>/tmux-<uid>`, matching
  tmux's own mode for that folder).

### 3. The supervisor opens only unix sockets

Today both paths filter by name only:

- Start-up scan (supervisor.go ~141–153): `os.ReadDir` → skip dirs → `isTmuxSocketCandidate(name)` →
  `openSocket`.
- fsnotify loop (`run`, ~212–228): `isTmuxSocketCandidate(filepath.Base(ev.Name))` → on `Create`,
  `openSocket`; on `Remove`, `closeSocket`.

Change: a regular file (or anything that is not a unix socket) must never reach `openSocket`.

- Extract the mode check out of `filterSocketEntries` (tmux.go ~3742: `info.Mode()&os.ModeSocket == 0 →
  skip`) into an exported predicate in `internal/tmux` (e.g. `IsSocketMode(fs.FileMode) bool` or
  `IsUnixSocket(fs.FileInfo) bool` — apply names it), and have `filterSocketEntries` use it so the check
  lives in one place. Note `filterSocketEntries` deliberately also admits `*.lock` regular files for the
  reaper; that `.lock` branch stays in `filterSocketEntries` and is NOT part of the shared predicate.
- Start-up scan: after the name filter, require the entry to be a unix socket (`e.Info()` → predicate;
  an `Info()` error skips the entry).
- fsnotify `Create`: `os.Lstat(ev.Name)` and require a unix socket before `openSocket`; an Lstat error
  (file already gone) skips. tmux creates its socket with `bind()`, so the inode is a socket from the
  moment the Create event fires.
- fsnotify `Remove`: keep the name-only filter — the file is gone, so there is nothing to stat, and
  `closeSocket` on a name with no Client is already a no-op path (verify during apply).
- `isTmuxSocketCandidate`'s name rules (`.lock` suffix, `rk-test-*` via `tmux.IsTestServerName`) stay as
  they are; the mode check is an additional gate, not a replacement.

### 4. `scripts/test-e2e.sh` clean-up path

Lines ~206 and ~209 hard-code `/tmp/tmux-$(id -u)`. Build it once from the same rule:

```sh
sock_dir="${TMUX_TMPDIR:-/tmp}/tmux-$(id -u)"
…
rm -f "$sock_dir/$E2E_TMUX_SERVER" 2>/dev/null || true
…
for sock in "$sock_dir/${E2E_TMUX_FAMILY}"*; do
```

`${TMUX_TMPDIR:-/tmp}` (with `:-`) treats an empty value as unset, matching the Go resolver. Update the
adjacent comment that names `/tmp/tmux-<uid>/`.

`app/frontend/tests/e2e/global-teardown.ts` (lines ~53 and ~75) hard-codes `` `/tmp/tmux-${uid}` `` for the
same sweep; apply the same rule there (`process.env.TMUX_TMPDIR || "/tmp"` joined with `tmux-${uid}`) so
the two halves of the e2e teardown stay in step.
<!-- assumed: global-teardown.ts is in scope — it is the TypeScript twin of the test-e2e.sh sweep the brief names, with the identical bug -->

### 5. Comments that state the old rule

Rewrite to the new rule (`<TMUX_TMPDIR or /tmp>/tmux-<uid>`):

- `app/backend/internal/tmuxctl/doc.go:16–17` ("under $TMUX_TMPDIR (or the default /tmp/tmux-<euid>/)")
- `app/backend/internal/tmuxctl/supervisor.go`: line 17–18 (`isTmuxSocketCandidate` doc "live in
  $TMUX_TMPDIR"), 60–61 (`Supervisor` doc), 346 (`resolveWatchDir` doc)
- `app/backend/internal/tmux/tmux.go`: 3695–3697 (`socketDirPath` doc), 3710 (`ScanSocketDir` doc),
  3741 (`filterSocketEntries` doc "hardcoded /tmp/tmux-{uid} path"), 3908 (`ListServers` doc)
- `app/backend/internal/tmux/reaper.go:117`
- `app/backend/cmd/rk/reaper.go:33` — this one is in the `rk mux reap` **help text**, so it is a CLI-surface
  string; check it against `shll standards` (constitution § Toolkit Standards) when rewording.
- `app/backend/cmd/rk/home_migration_e2e_test.go:48–56` — the hermetic-boot comment says the supervisor's
  watch dir "resolves from" `TMUX_TMPDIR` and that "ScanSocketDir still reads the real /tmp/tmux-<uid>";
  after this change ScanSocketDir also reads `<sockBase>/tmux-<uid>`. Update the comment; the test's
  behavior should still hold (verify it passes).

Not touched: `cmd/rk/tmux_guard.go` (describes tmux's own `-L/-S > $TMUX > TMUX_TMPDIR` precedence —
correct as is), `internal/daemon/autostart/*` (profile hints — correct), `internal/cron/dir.go:105` and
the many `_test.go` fixtures that use `/tmp/tmux-1000/...` as literal `$TMUX` example strings.

### 6. Tests

- `internal/tmux`: table test for the resolver — `TMUX_TMPDIR` unset → `/tmp/tmux-<uid>`; `TMUX_TMPDIR=/tmp`
  → `/tmp/tmux-<uid>`; `TMUX_TMPDIR=<other folder>` → `<other>/tmux-<uid>`; plus empty string →
  `/tmp/tmux-<uid>`. Use `t.Setenv` and `os.Getuid()` for the expected uid.
- `internal/tmuxctl/supervisor_test.go`: new test(s) proving the supervisor ignores a **regular file** and
  a **`.lock` file** placed beside a **real unix socket** — at start-up scan AND on fsnotify Create — and
  opens only the socket.
- **Existing supervisor tests use regular files as fake sockets** (`os.WriteFile(filepath.Join(dir, name),
  nil, 0o600)` in `TestSupervisor_StartEnumerates`, `_SkipsLockFiles`, `_SkipsGoTestSockets`,
  `_CreateEvent`, `_RemoveEvent`, `_SocketsAndGeneration`, `_OnSocketRemovedCallback`,
  `_StopClosesAllClients`; the comment at ~line 75 even says "fsnotify and our enum don't care about file
  type"). With the mode gate these will stop opening anything. They must be updated to create real unix
  sockets (e.g. a small test helper that `net.Listen("unix", path)` and keeps the listener open, or
  `syscall.Socket`+`Bind`). This is updating tests to the new spec, not bending the implementation
  (constitution § Test Integrity). **Path-length trap**: a unix socket path must fit `sun_path` (~104
  bytes on macOS); `t.TempDir()` on macOS embeds the test name under `/var/folders/…` and can overrun it.
  `docs/memory/run-kit/test-sockets.md` § Injectable socket dir documents the existing remedy —
  `os.MkdirTemp("", "rk")` instead of `t.TempDir()` (with `t.Cleanup` removal).
- `.lock` files stay regular files in the tests (that is what tmux writes).
- Run scoped first: `go test ./internal/tmux/ ./internal/tmuxctl/ ./cmd/rk/ -run '…'`, then the affected
  packages fully.

### 7. Show it working (PR evidence)

Per the brief and constitution § PR Evidence (pane borders render in the web terminal, so this is a
UI-observable fix):

- On the throwaway rig via `just` recipes (never a live `rk serve`, never the user's tmux server), with
  `TMUX_TMPDIR=/tmp` in the daemon's environment: open a new pane and confirm `@rk_pane_pathtail`,
  `@rk_pane_git_branch` and `@rk_pane_git_worktree` are set (`tmux display -p` against the rig's server),
  and the daemon log has no `PTY unavailable, control-mode disabled` lines for non-socket files.
- One run with `TMUX_TMPDIR` pointing at a fresh temp folder: the server list (`/api/servers`) is not
  empty.
- **Before/After**: base branch and PR branch both run with `TMUX_TMPDIR=/tmp`; screenshots of the pane
  border (desktop + mobile viewports unless the border doesn't render on mobile), labeled **Before** /
  **After**, uploaded with `gh pr create --attach` / `gh pr edit --attach`. The PR body lists scenarios
  and results and any blocked coverage.
- Rig note: whichever `just` recipe stands up the rig must pass `TMUX_TMPDIR` through to the daemon
  process; if it scrubs the environment, the PR documents how `TMUX_TMPDIR=/tmp` was injected.
  <!-- assumed: the existing just rig recipes can carry TMUX_TMPDIR to the daemon; apply must confirm and document the mechanism -->

## Affected Memory

- `run-kit/tmux-sessions.md`: (modify) socket-folder rule — `socketDirPath()` row (line ~27) becomes the
  exported resolver with the `<TMUX_TMPDIR or /tmp>/tmux-<uid>` rule; `ListServers` description (line ~21)
  and the "convention lives in exactly one place" sentence (line ~23) gain the supervisor as a consumer;
  the e2e teardown bullet (line ~627) gets the `${TMUX_TMPDIR:-/tmp}` path.
- `run-kit/daemon-lifecycle.md`: (modify) `Supervisor` bullet (line ~99) — watch dir now resolves through
  the `internal/tmux` resolver (not `TMUX_TMPDIR` itself / `euid`), and only unix-socket entries open a
  Client at start-up and on Create.
- `run-kit/test-sockets.md`: (modify) the `scripts/test-e2e.sh` / `global-teardown.ts` socket-path
  mentions (lines ~30, ~58, ~63) and the supervisor-enumeration note (line ~180: add the socket-mode
  gate).
- `run-kit/architecture/cli.md`: (modify) `mux reap` row says it scans `/tmp/tmux-{uid}/`.
- `run-kit/architecture/overview.md`: (modify) "Server discovery scans `/tmp/tmux-{uid}/`".

## Impact

- **Go backend**: `internal/tmux/tmux.go`, `internal/tmux/reaper.go`, `internal/tmuxctl/supervisor.go`,
  `internal/tmuxctl/doc.go`, `cmd/rk/reaper.go` (help text), `cmd/rk/home_migration_e2e_test.go`
  (comment); tests in `internal/tmux/*_test.go` and `internal/tmuxctl/supervisor_test.go`.
- **Scripts / e2e**: `scripts/test-e2e.sh`, `app/frontend/tests/e2e/global-teardown.ts`.
- **Runtime behavior**: on machines with `TMUX_TMPDIR` unset — no change (same folder; `euid`→`uid` only
  differs under setuid, which the daemon never runs as). On `TMUX_TMPDIR=/tmp` — supervisor now watches
  the correct folder; pane metadata and borders work. On `TMUX_TMPDIR=<other>` — `ListServers`,
  `/api/servers`, board enumeration and `rk mux reap` now see the real servers.
- **No API, config or UI surface change.** `rk mux reap --help` text changes (comment-level).
- **Release**: ships in the hexokit release cut by the plan's R1 (user gate) — not part of this change.

## Open Questions

- Does the rig `just` recipe pass `TMUX_TMPDIR` through to the daemon? (Apply verifies; see assumption 11.)

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Socket folder rule is `<TMUX_TMPDIR or /tmp>/tmux-<uid>`, one resolver in `internal/tmux`, used by every daemon reader | Plan § Decisions already taken — binding, not reopened | S:95 R:80 A:95 D:95 |
| 2 | Certain | Use `os.Getuid()` (real uid), not `Geteuid` | H7 Brief: "using `os.Getuid()` as tmux does" | S:95 R:90 A:90 D:95 |
| 3 | Certain | Empty `TMUX_TMPDIR` is treated as unset | Matches tmux (`*s != '\0'` check) and the brief's `${TMUX_TMPDIR:-/tmp}` form | S:80 R:90 A:85 D:90 |
| 4 | Certain | `watchDirOverride` test seam stays unchanged | H7 Brief states it explicitly | S:95 R:90 A:95 D:95 |
| 5 | Confident | Exported name `SocketDir()` (apply may choose another fitting name) | Brief: "exported under whatever name fits"; fits `ScanSocketDir` vocabulary | S:70 R:90 A:80 D:70 |
| 6 | Certain | Extract the socket-mode check from `filterSocketEntries` into a shared exported predicate; `.lock` admission stays reaper-only | Brief: "reusing the mode check `filterSocketEntries` already has"; the `.lock` branch is reaper semantics the supervisor must not inherit | S:80 R:85 A:80 D:75 |
| 7 | Confident | Mode gate applies to start-up scan and fsnotify Create; Remove stays name-only | A removed file cannot be stat'ed; closing an unknown name is a no-op | S:70 R:85 A:80 D:75 |
| 8 | Certain | Existing supervisor tests switch from regular files to real unix sockets in short `os.MkdirTemp` paths | Required by the new spec (Test Integrity); `sun_path` limit documented in test-sockets.md | S:65 R:85 A:85 D:80 |
| 9 | Confident | `app/frontend/tests/e2e/global-teardown.ts` gets the same `TMUX_TMPDIR` rule as `test-e2e.sh` | Not named in the brief, but it is the TS twin of the named shell sweep with the identical bug; small, reversible | S:45 R:85 A:60 D:55 |
| 10 | Confident | The seven per-package `TestMain` dead-PID sweeps (`sweepDeadTestSockets`, hard-coded `/tmp/tmux-<uid>`) stay out of scope | Brief scopes "every reader in the daemon"; test-sockets.md records a deliberate decision to keep the wrapper byte-identical. Left as a possible follow-up | S:40 R:85 A:55 D:50 |
| 11 | Confident | The existing `just` rig recipes can carry `TMUX_TMPDIR=/tmp` into the daemon's environment for the evidence runs | Not verified at intake; apply confirms and documents the mechanism in the PR | S:50 R:80 A:45 D:60 |
| 12 | Confident | No fallback to `/tmp` when `$TMUX_TMPDIR/tmux-<uid>` can't be created (newer tmux may try `TMUX_TMPDIR` then `/tmp`; unverified) | The plan's decided rule has no fallback; the supervisor already creates the folder with `0o700` | S:45 R:80 A:45 D:55 |

12 assumptions (6 certain, 6 confident, 0 tentative, 0 unresolved).
