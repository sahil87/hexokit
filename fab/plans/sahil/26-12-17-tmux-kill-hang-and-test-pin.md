# Safe `tmux` Server Teardown (`[6n6g]`) & Pinned `sahil87/tmux` Test Lanes (`[c5bx]`)

> Plan doc, written 2026-12-17 from a `/fab-discuss` session in `hexokit` (HEAD `40aff3670`).
> Spans **`hexokit`** (`/home/sahil/code/sahil87/hexokit`) and **`shll`**
> (`/home/sahil/code/sahil87/shll`), gated between waves on the next **`sahil87/tmux`** release.
> Covers `fab/backlog.md` items **`[6n6g]`** (safe server teardown) and **`[c5bx]`** (pinned test tmux).
>
> **Status (2026-12-17).** Wave 1 (`H1`, `S1`, `H2`) is ready for operator execution immediately.
> Wave 2 (`H3`) is **blocked** on Gate `G1` (the next `sahil87/tmux` release tag + checksums).

---

## Problem

1. **`[6n6g]` Killing a `tmux` server while the HexoKit daemon is attached can hang server exit.**
   Observed 2026-12-17 on Ubuntu 24.04 (daemon `v4.0.2`, client `tmux 3.8a-hk1`, `home` server on
   stock `3.4`): `tmux -L home kill-server` returned, yet the server stayed alive 3 s later with
   the daemon's `tmux -CC attach-session -t =home -f ignore-size` client still attached. Every
   subsequent `tmux -L home new-session` failed with `server exited unexpectedly`, and
   `xk mux snapshot restore home` failed with the opaque `no sessions could be recreated` until
   `xk daemon stop` freed the socket.
   - **Code root cause (`app/backend/internal/tmuxctl/`):** `parser.go` parses `%exit [reason]` as
     `IgnoredEvent{}`, assuming the read loop will see EOF. When the attached `-CC` client does
     not exit cleanly on its own (e.g. PTY-attached cross-version teardown), `scanner.Scan()` never
     returns EOF, `readLoop` never kills/reaps `cmd.Process`, and the dying tmux server waits
     indefinitely for that control client to disconnect (so the socket never unlinks and
     `Supervisor`'s fsnotify watcher never fires).
   - **Compounding hazard in `shll` (`src/cmd/shll/cycle_tmux.go`):** `_cycle-tmux` currently runs
     `tmux -L <s> kill-server` on every non-daemon server *before* `hexokit daemon stop` — the
     exact kill order that triggers the hang (and old running daemons upgrading via
     `shll update --allow-major` will still be running unpatched `tmuxctl` until stopped).
   - **Why urgent:** Users will restart tmux servers during the upcoming `sahil87/tmux` cutover.

2. **`[c5bx]` Every test & CI lane runs whatever stock `tmux` happens to be on `PATH`.**
   - `.github/workflows/ci.yml` installs stock `tmux` via `apt-get` (`3.4` on Ubuntu 24.04 —
     below HexoKit's `3.8` floor and not the custom `sahil87/tmux` build `shll` ships).
   - `TestIntegration_TmuxCustomCapabilities_OptionChangedLatency` (`internal/tmuxctl`) auto-skips
     on stock `tmux`, so CI never exercises `option-notify`, `no-target`, or `no-pty`.
   - `scripts/demo.sh`'s `cli_rig_path` lists `$CLI_SYSTEM_PATH` (`/usr/bin`) *before*
     `${cli_tmux%/*}`, silently selecting stock `/usr/bin/tmux` even when a custom build is on
     `PATH`.
   - `TestListAllWindowsAndPanes_Equivalence` (`internal/tmux/cmdpipe_test.go`) is already flaky
     on `3.8a-hk1` and will turn CI red once pinned unless fixed first.

---

## Goal

1. **Before the next `sahil87/tmux` cutover (Wave 1):** Eliminate the `kill-server` hang from both
   sides (`hexokit`'s control client + `shll`'s `_cycle-tmux` order), give `mux snapshot restore`
   and `xk doctor` clear hung-server diagnostics / safe restart instructions, and deflake
   `TestListAllWindowsAndPanes_Equivalence` on `sahil87/tmux`.
2. **After the next `sahil87/tmux` cutover (Wave 2):** Pin every HexoKit test, e2e, and CLI-demo
   lane (local + CI) to the exact `sahil87/tmux` release HexoKit ships — via `PATH` prepending
   (keeping all ~48 fake-tmux unit tests working) — enforce custom-capability tests in CI, and keep
   one dedicated small stock-tmux lane for pre-restart server compatibility.

---

## Decisions Already Taken (Do Not Reopen at Intake)

| Decision | Choice | Why |
|---|---|---|
| Handling `%exit` in `tmuxctl` | Promote `%exit` from `IgnoredEvent` to typed `ExitEvent{Reason}` in `parser.go`; on `ExitEvent`, immediately break `readLoop`, close PTY/pipes, and kill/reap `cmd.Process` | Releases a dying tmux server immediately instead of waiting for PTY EOF that may never arrive across versions |
| `_cycle-tmux` teardown order (`shll`) | Stop `hexokit daemon stop` **before** killing non-daemon `< 3.8` tmux servers, then poll briefly (bounded) for sockets to exit before starting the new daemon | Old daemons being upgraded don't have the `tmuxctl` fix yet; `snapshotHexokitBeforeCycle` + graceful `daemon stop` already capture recovery state cleanly on disk before any server is killed |
| Pinned `tmux` lookup mechanism | **Prepend the cached pinned `tmux` bin dir to `PATH`** (never hardcode a binary path in Go tests or scripts) | ~48 unit tests put a fake `tmux` on `PATH` and 200+ call sites + e2e scripts call `tmux` by name |
| Pin manifest format | Single repo file (`configs/tmux/pinned-version.env`) holding `TMUX_VERSION` + 4 platform SHA256s (`linux-amd64`, `linux-arm64`, `darwin-amd64`, `darwin-arm64`), consumed by one idempotent script (`scripts/ensure-pinned-tmux.sh`) | Single source of truth shared by `just setup`, all test/e2e/demo recipes, and `.github/workflows/ci.yml`; fail-closed SHA256 verification |
| Custom-capabilities gate in CI | Fail (do not skip) `TestIntegration_TmuxCustomCapabilities_OptionChangedLatency` when `CI=true` unless `RK_TEST_STOCK_TMUX=1` | Guarantees CI exercises `option-notify`/`no-target`/`no-pty` and catches any regression back to stock `tmux` |
| Stock-tmux compatibility coverage | Keep **one** focused CI job (`backend-stock-tmux`, `RK_TEST_STOCK_TMUX=1`) using `apt-get tmux` over `./internal/tmux/... ./internal/tmuxctl/... ./internal/sessions/...` | An upgraded daemon still attaches to older stock tmux servers until the user restarts them |

---

## Execution Plan, Dependencies & Parallelism

### Master Table

| ID | Repo | Backlog | Summary | Depends On | Size | Gate / Notes |
|---|---|---|---|---|---|---|
| **H1** | `hexokit` | `[6n6g]` | Handle `%exit` immediately in `internal/tmuxctl` (both `-CC` PTY & `-C` pipe) + bounded teardown on disconnect; add hung-server detection in `internal/snapshot/restore.go`; update `xk doctor` restart note; add kill-server-while-attached integration tests | — | M | **Wave 1 (parallel)** |
| **S1** | `shll` | `[6n6g]` | Reorder `_cycle-tmux` (`src/cmd/shll/cycle_tmux.go`) to run `hexokit daemon stop` before `tmux -L <s> kill-server`, wait (bounded) for sockets to exit before restart, update `cycle_tmux_test.go`, cut `shll` patch release | — | S | **Wave 1 (parallel)** |
| **H2** | `hexokit` | `[c5bx]` *(prep)* | Diagnose & deflake `TestListAllWindowsAndPanes_Equivalence` (`internal/tmux/cmdpipe_test.go`) on `sahil87/tmux` `3.8a-hk1` so pinning CI won't introduce flakes | — | S | **Wave 1 (parallel with `H1`, `S1`)** |
| **G1** | `sahil87/tmux` *(external gate)* | `[c5bx]` blocker | Cutover to the next `sahil87/tmux` release (4-platform tarballs + `checksums.txt` live on GitHub Releases) | `H1` + `S1` shipped first | — | **Cutover gate** (human/release milestone) |
| **H3** | `hexokit` | `[c5bx]` | Add `configs/tmux/pinned-version.env` + `scripts/ensure-pinned-tmux.sh`, wire into `just setup`, `just test*`/`e2e`/`demo`/`pw` (fixing `demo.sh`'s `cli_rig_path` order), replace the 4 `apt-get tmux` steps in `ci.yml` + add `backend-stock-tmux` lane, and enforce custom-capability test in CI | `G1` + `H2` merged | M | **Wave 2** |

### Dependency Graph

```
Wave 1 (ALL 3 in parallel — unblocked NOW)        Cutover Gate                          Wave 2
──────────────────────────────────────────        ────────────                          ──────
[H1: hexokit tmuxctl %exit + restore + doctor] ─┐
[S1: shll _cycle-tmux stop-daemon-first]       ─┼▶ [G1: next sahil87/tmux release] ──▶ [H3: hexokit pin test/CI/demo
[H2: hexokit deflake cmdpipe equivalence test] ─┴────────────────────────────────────▶  lanes to pinned sahil87/tmux]
```

### Operator Execution Rules

1. **Autonomy**: All design decisions are locked above. Execute `H1`, `S1`, `H2`, and (after `G1`) `H3` through `/fab-fff` in their target repos.
2. **Wave 1 starts immediately**: Dispatch `H1`, `S1`, and `H2` in parallel (`H1` and `H2` are separate changes in `hexokit` touching disjoint packages `internal/tmuxctl`+`internal/snapshot`+`cmd/xk/doctor.go` vs `internal/tmux/cmdpipe_test.go`, or serialize `H1`→`H2` if preferred).
3. **Pause at `G1`**: Do **not** start `H3` until the next `sahil87/tmux` release tag and its `checksums.txt` are live on GitHub Releases (per `[c5bx]`'s explicit `BLOCKED` gate so the pin starts on the new version, not `3.8a-hk1`).
4. **Backlog hygiene**: Mark `[6n6g]` done in `fab/backlog.md` once both `H1` and `S1` are merged; mark `[c5bx]` done when `H3` merges.

---

## Step Specifications (Operator-Ready)

### H1 — `hexokit`: Prompt `tmuxctl` Control-Client Exit, Hung-Server Detection & Safe `doctor` Note (`[6n6g]`)

**Target repo:** `/home/sahil/code/sahil87/hexokit` (Wave 1)
**Proposed change slug:** `tmuxctl-kill-server-exit-and-recovery`

1. **Promote `%exit` and tear down control client promptly (`app/backend/internal/tmuxctl/`):**
   - In `parser.go`: change `case "exit":` from returning `IgnoredEvent{}` to returning a new typed `ExitEvent{Reason string}` (preserving any trailing reason text). Add parser unit tests in `parser_test.go`.
   - In `client.go` (`readLoop`): when `ExitEvent` is received, immediately `break` out of the `scanner.Scan()` loop so the teardown path closes `ptmx` (PTY or pipe), terminates `cmd.Process` (`Kill` + bounded `Wait` so a hung child can never block `readLoop` or `Close()`), and releases the dying tmux server at once.
   - Verify whether cross-version (stock `3.4` server + `3.8a-hk1` client) and same-version (`3.8a-hk1` ↔ `3.8a-hk1`) `kill-server` also hang when no `%exit` is emitted (e.g. abrupt signal / HUP): ensure PTY/pipe EOF/HUP and `Close()` both bound `cmd.Wait()` and kill the subprocess promptly, and ensure reconnect dial probes (`SetExitEmptyOff`, `list-sessions`) remain strictly context-timed and never resurrect a dead socket (`errServerDead`).
   - Add integration tests in `app/backend/internal/tmuxctl/integration_test.go`:
     - Exercise `tmux -L <sock> kill-server` while `tmuxctl.Client` is attached under **both** the `-CC` PTY path (stock-feature seam) and the `-C` pipe path (custom features, when available).
     - Assert: (a) `OnConnectionLost` fires and the control-client subprocess exits promptly (< 1 s), (b) the tmux server exits and the socket vanishes (< 2 s), and (c) an immediate `tmux -L <sock> new-session -d` on the same socket name succeeds cleanly.
2. **Detect hung-exiting server in `mux snapshot restore` (`app/backend/internal/snapshot/restore.go`):**
   - When `ops.listSessions` reports no sessions (dead), check whether the socket file still exists on disk and/or whether `createSession` fails with `server exited unexpectedly` (or connection error on an existing socket).
   - Surface a clear, actionable error (instead of the opaque `restore: no sessions could be recreated on "<server>"`) explaining that a tmux server on `<server>` appears hung on exit (often held by a control client), and pointing the user to stop the daemon (`xk daemon stop`), wait for the server PID to exit, retry `xk mux snapshot restore <server>`, and restart the daemon (`xk daemon start`).
   - Add unit tests in `app/backend/internal/snapshot/restore_test.go`.
3. **Give a safe restart procedure in `xk doctor` (`app/backend/cmd/xk/doctor.go`):**
   - Update the version-mismatch note at `doctor.go:673` (`tmux %s installed but running server %q is %s — ...`) to provide a safe, copyable restart sequence (`xk mux snapshot save`, `xk daemon stop`, `tmux -L <server> kill-server`, `xk mux snapshot restore <server> --resume`, `xk daemon start`) rather than telling the user to blindly kill a server while the daemon is attached.
   - Update matching assertions in `app/backend/cmd/xk/doctor_test.go`.
4. **Verify:** `just lint`, `just test-backend-race`, `just test-demo`, and `just demo` (if `xk doctor` CLI output changes — Constitution § PR Evidence requires a CLI demo transcript for changed `xk` output).

---

### S1 — `shll`: Stop Daemon Before Killing User Servers in `_cycle-tmux` (`[6n6g]`)

**Target repo:** `/home/sahil/code/sahil87/shll` (Wave 1, parallel with `H1`)
**Proposed change slug:** `cycle-tmux-stop-daemon-first`

1. **Reorder `runCycleTmux` in `src/cmd/shll/cycle_tmux.go`:**
   - Currently `runCycleTmux` kills all `nonDaemon` servers first while the HexoKit daemon is still running, then stops the daemon (`hexokit daemon stop`) and kills `rk-daemon`.
   - Change the sequence to:
     1. If `opts.restartDaemon || hasRkDaemon` and `opts.hexokit != ""`, run `hexokit daemon stop` **first** (note: `snapshotHexokitBeforeCycle` has already saved the pre-cycle snapshot synchronously before `_cycle-tmux` was spawned, and `daemon stop` cleanly detaches all `tmuxctl` control clients and writes its shutdown cohort).
     2. Kill each `nonDaemon` server (`tmux -L <s> kill-server`) and (if `hasRkDaemon`) `tmux -L rk-daemon kill-server`.
     3. Wait (bounded, e.g. polling every 100 ms up to 5 s) for the killed sockets under `${TMUX_TMPDIR:-/tmp}/tmux-<uid>/` to disappear (so a slow-exiting server never collides with the fresh daemon startup).
     4. Start the daemon (`hexokit daemon start --if-not-running`) and run `hexokit update --post-swap` as today.
2. **Update tests (`src/cmd/shll/cycle_tmux_test.go`):**
   - Assert `daemon stop` precedes every `kill-server` call and verify the bounded socket-exit wait behavior.
3. **Verify:** `just test` / `go test -race ./...`, merge, and cut a `shll` patch release before `G1`.

---

### H2 — `hexokit`: Deflake `TestListAllWindowsAndPanes_Equivalence` on `sahil87/tmux` (`[c5bx]` Prep)

**Target repo:** `/home/sahil/code/sahil87/hexokit` (Wave 1, parallel with `H1`/`S1`)
**Proposed change slug:** `deflake-cmdpipe-allwin-equivalence`

1. Reproduce the flake locally against `3.8a-hk1` using `go test -race -count=50 -run TestListAllWindowsAndPanes_Equivalence ./internal/tmux` (inside `app/backend`, with `env -u TMUX -u TMUX_PANE`).
2. Identify root cause (e.g. timing/state drift between baseline `ListWindows` and `ListAllWindowsAndPanes` across subprocess vs `cmdpipe`, non-deterministic field like `PaneCommand`/shell startup/window flags/activity, or a real `cmdpipe` parsing/framing race under `3.8a-hk1`) and fix the underlying bug or test race cleanly per Constitution § Test Integrity.
3. Verify 50 consecutive `-race` runs pass with zero failures on `sahil87/tmux`.

---

### G1 — Cutover Gate: Next `sahil87/tmux` Release

*(External / human release milestone)*

1. Confirm `H1` (`hexokit`) and `S1` (`shll`) are released so upgrading hosts cycle tmux servers cleanly without hanging.
2. Cut the next `sahil87/tmux` release (e.g. `v3.8a-hk2`) with all 4 platform tarballs (`tmux-<ver>-{linux,darwin}-{amd64,arm64}.tar.gz`) and `checksums.txt` published on GitHub Releases.
3. Record the release version and 4 SHA256 checksums for `H3`.

---

### H3 — `hexokit`: Pin Every Test, E2E & CLI-Demo Lane to `sahil87/tmux` (`[c5bx]`)

**Target repo:** `/home/sahil/code/sahil87/hexokit` (Wave 2 — after `G1` & `H2`)
**Proposed change slug:** `pin-test-lanes-to-sahil87-tmux`

1. **Pin manifest (`configs/tmux/pinned-version.env`):**
   - Single repo file containing `TMUX_VERSION=<version>` (from `G1`) and per-platform SHA256 checksums (`SHA256_LINUX_AMD64`, `SHA256_LINUX_ARM64`, `SHA256_DARWIN_AMD64`, `SHA256_DARWIN_ARM64`) copied from `sahil87/tmux`'s release `checksums.txt`.
2. **Download / verify / cache script (`scripts/ensure-pinned-tmux.sh`):**
   - Reads `configs/tmux/pinned-version.env`, detects OS (`linux`/`darwin`) and arch (`amd64`/`arm64`), and checks `${RK_TMUX_CACHE_DIR:-${XDG_CACHE_HOME:-$HOME/.cache}/hexokit/tmux}/${TMUX_VERSION}/bin/tmux`.
   - If absent (or `tmux -V` does not match), downloads `https://github.com/sahil87/tmux/releases/download/v${TMUX_VERSION}/tmux-${TMUX_VERSION}-${os}-${arch}.tar.gz` into a temp dir, verifies SHA256 **fail-closed** (`sha256sum` / `shasum -a 256`) against the committed checksum, extracts atomically, and prints the cached `bin` directory path on stdout (suitable for `PATH="$(scripts/ensure-pinned-tmux.sh):$PATH"`).
   - Add a unit/smoke test (e.g. checksum-mismatch fails closed, cached hit skips network).
3. **Wire pinned `tmux` first on `PATH` across local recipes, scripts, and CI (NEVER hardcode binary path — keep `PATH` lookup intact for the ~48 fake-tmux tests):**
   - `justfile` (`setup`, `test-backend`, `test-backend-race`, `pw`) and scripts (`scripts/test-all.sh`, `scripts/test-e2e.sh`, `scripts/test-desktop-e2e.sh`, `scripts/pw.sh`, `scripts/demo.sh`, `scripts/test-demo.sh`): invoke `scripts/ensure-pinned-tmux.sh` and prepend its bin dir to `PATH`.
   - **Fix `scripts/demo.sh:405` (`cli_rig_path`)**: put `${cli_tmux%/*}` **before** `$CLI_SYSTEM_PATH` (`$1/bin:${cli_tmux%/*}:$CLI_SYSTEM_PATH:${cli_git%/*}`) so `/usr/bin/tmux` cannot shadow the pinned build!
   - **`.github/workflows/ci.yml`**:
     - Replace all four `sudo apt-get install -y tmux` steps (`backend-test`, `cli-demo-test`, `e2e`, `desktop-e2e`) with `actions/cache` keyed on `configs/tmux/pinned-version.env` + `scripts/ensure-pinned-tmux.sh`, prepending the returned bin dir to `$GITHUB_PATH`.
     - Add one lightweight **`backend-stock-tmux`** job installing stock `apt-get tmux` with `RK_TEST_STOCK_TMUX=1` running `go test -race ./internal/tmux/... ./internal/tmuxctl/... ./internal/sessions/...` to preserve compatibility coverage for un-restarted stock servers.
4. **Enforce custom-capability tests in CI (`app/backend/internal/tmuxctl/integration_test.go`):**
   - In `TestIntegration_TmuxCustomCapabilities_OptionChangedLatency`: when `!feats.OptionNotify || !feats.NoTarget || !feats.NoPTY`, call `t.Fatalf(...)` if `os.Getenv("CI") == "true" && os.Getenv("RK_TEST_STOCK_TMUX") != "1"`; keep `t.Skipf(...)` only for non-CI local runs on stock tmux and the explicit stock-tmux CI lane.
5. **Update docs & backlog:**
   - Update `docs/memory/hexokit/build-and-release.md` (and `fab/project/context.md` if needed) to document the pinned tmux test binary and how to bump `configs/tmux/pinned-version.env`.
   - Mark `[c5bx]` done in `fab/backlog.md`.
6. **Verify:** `just lint`, `just test`, `just test-demo`, `just build`, and confirm CI green with `TestIntegration_TmuxCustomCapabilities_OptionChangedLatency` **PASS** (not SKIP) on the main lanes and `backend-stock-tmux` green alongside it.

---

## End-to-End Verification Checklist

- [ ] **H1 (`hexokit`):** `kill-server` with an attached `tmuxctl` client (both `-CC` PTY and `-C` pipe) exits cleanly within 2 s and an immediate `new-session` on the same socket succeeds; `mux snapshot restore` reports a clear hung-server diagnostic instead of `no sessions could be recreated`; `xk doctor` gives a safe restart sequence.
- [ ] **S1 (`shll`):** `_cycle-tmux` stops the HexoKit daemon *before* killing user tmux servers and waits (bounded) for sockets to exit before restarting the daemon.
- [ ] **H2 (`hexokit`):** `go test -race -count=50 -run TestListAllWindowsAndPanes_Equivalence ./internal/tmux` passes 50/50 on `sahil87/tmux`.
- [ ] **H3 (`hexokit`, after `G1`):** `just setup` downloads & verifies pinned `sahil87/tmux`; all 4 CI lanes run on the pinned build with `TestIntegration_TmuxCustomCapabilities_OptionChangedLatency` passing (not skipped); CLI demo rig resolves pinned `tmux` ahead of `/usr/bin/tmux`; dedicated `backend-stock-tmux` CI lane passes.
