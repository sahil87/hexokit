## nilaway survey

- **Tool**: `go.uber.org/nilaway v0.0.0-20261202182446-ebc0be1f5d12` (built with go1.27.4), installed with `GOBIN=<scratch> go install go.uber.org/nilaway/cmd/nilaway@latest`. It is not a `go.mod` dependency.
- **Command** (in `app/backend`): `nilaway -include-pkgs=rk -test=false -pretty-print=false ./...` (exit 3 = diagnostics reported)
- **Tree**: `f27bca3461d1e8b9d9e228925b0912a169c766f6`, which includes the C2 typed-closed-sets cherry-pick
- **Reports**: **39** total. The plan's baseline on 774182dc was 62 non-test reports.

| Class | Count |
|---|---|
| Real (fixed) | 0 |
| Latent (contract holds today) | 1 |
| False positive | 38 |

**No code changes.** Every report was read at its source and dereference site. None is a nil path that real input can reach, so there's nothing to fix. This matches the plan's call that nilaway stays advisory (no gate): about 97% of its reports here are false positives.

### Real: fixed

None.

### Latent

| Site | Implicit contract |
|---|---|
| `internal/tmuxctl/client.go:318` (`ptmx.Close()` where `ptmx` is `initialPty` from `openWith`'s `dial`). nilaway reports this line twice: this flow is latent, and the `ptmx = nil` flow is a false positive (below) | `dialFn` returns a non-nil PTY whenever its error is nil. `productionDial` holds to this: every success path returns `writeGuardedPTY{rwc: ptmx}`, and every failure returns `nil, nil, err`. A `dialFn` that broke this would already panic one step earlier, at `bufio.NewScanner(ptmx).Scan()` |

### False positives by category

| Category | Count | Sites |
|---|---|---|
| `err == nil && v.Method()`: the short-circuit guards the value | 7 | `internal/apphome/apphome.go:208`, `internal/settings/settings.go:293`, `internal/daemon/autostart/systemd.go:186`, `:191`, `api/operator_activity.go:259`, `api/operator_start.go:120`, `internal/homemigrate/homemigrate.go:347` |
| Indexing a possibly-nil slice only under a `len` bound or guard (a nil slice has len 0, so the index is never reached) | 11 | `internal/cron/log.go:136` and `:147` (×3 flows: via `sessions/operatorstate.go`, `api/cron.go`, `cmd/rk/cron_list.go`), `internal/operator/adopt.go:499`, `internal/snapshot/closed.go:193`, `api/cron.go:204`, `internal/promptscan/scan.go:123`, `internal/tmux/operator_run.go:110` (×2: preceded by the `len(lines) == 0` error), `internal/tmux/tmux.go:2752` (`srcPos`/`endPos` are positions found in `indices`) |
| The index comes from the slice itself: an append position (`i = len(out)` then append), an index map built alongside it, or same-length parallel slices | 11 | `internal/tmux/operator_run.go:62`, `internal/operatorloop/runner.go:254`, `cmd/rk/operator_brief.go:83`, `internal/operatorloop/judgment.go:66` (`pos` ↔ `out`), `internal/tmux/away.go:88` (`byID` over `windows`), `internal/operator/brief.go:182` (`indexOf` ≥ 0), `internal/codebridge/resolve.go:173` (×2: `best` comes from `range hosts`), `internal/layoutspec/layoutspec.go:659` (`LeafIDs` is `make([]string, len(leafNodes()))`), `internal/promptscan/composer.go:61` (`plain`/`attrs` are appended together), `internal/sessions/sessions.go:888` (zero-length re-slice of nil is legal; counts come from the same data) |
| A companion flag or value already guarantees non-nil | 8 | `internal/tmux/reaper.go:225` (map made under the same `ephemeralEnabled` check), `cmd/rk/gui_supervise.go:386` (`wmOK` ⇒ non-empty `WMArgv`), `internal/autopilot/step.go:198` (every `repoOrder` key has ≥ 1 appended position), `internal/tmuxctl/client.go:318`, the second report at this line (`ptmx = nil` always comes with `cmd = nil`, which forces a redial before the next use), `cmd/rk/exit_code.go:63` (×4: `usageError` is reached only after `errors.As(err, &inv)` succeeds, so `err` is non-nil) |
| The callee always returns a non-empty slice; the `nil` argument is only the optional extra-ops list | 1 | `internal/tmux/operator_run.go:139` (`buildCreateWindowWithCommandArgs` always starts with `new-window …`) |

No suppression annotations were added, and no false-positive or latent site was changed (no gate exists to keep green). The raw output isn't committed. Re-run the command above if a nil-panic bug ever ships.

No recording: there are no code changes. This PR records a static-analysis survey only, with nothing observable in the UI or shell. Validation: every one of the 39 reports was traced at its source and dereference site, and `just lint` and `just test-backend` pass on the tree.
