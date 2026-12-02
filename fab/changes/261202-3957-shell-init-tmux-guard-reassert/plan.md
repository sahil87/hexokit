# Plan: rk shell-init re-asserts the tmux-guard shim at the front of PATH

**Change**: 261202-3957-shell-init-tmux-guard-reassert
**Intake**: `intake.md`

## Requirements

### CLI: `rk shell-init` shim re-assert

#### R1: zsh/bash output re-asserts the shims dir at the front of PATH
`rk shell-init zsh` and `rk shell-init bash` SHALL emit, in addition to the completion script, a POSIX
shell block that — only when `$HOME/.local/share/rk/shims` is a directory at eval time — removes every
occurrence of that directory from `PATH` and prepends it exactly once. The block MUST reference the
directory as `$HOME/.local/share/rk/shims` (shell-expanded, matching the `rk agent setup` PATH block), MUST
use only `_rk_`-prefixed temporaries and unset them, and MUST be safe under `set -eu`.

- **GIVEN** `$HOME/.local/share/rk/shims` exists and `PATH=/x/bin:<shims>:/usr/bin:<shims>`
- **WHEN** the `rk shell-init bash` (or zsh) output is eval'd twice
- **THEN** the shell exits 0 and `PATH` is `<shims>:/x/bin:/usr/bin`
- **AND** no `_rk_*` shell variable remains set

- **GIVEN** `$HOME/.local/share/rk/shims` does not exist
- **WHEN** the output is eval'd
- **THEN** `PATH` is unchanged

#### R2: fish and powershell output is unchanged
`rk shell-init fish` and `rk shell-init powershell` SHALL NOT emit the re-assert block.

- **GIVEN** any environment
- **WHEN** `rk shell-init fish` or `rk shell-init powershell` runs
- **THEN** the output contains no reference to `.local/share/rk/shims`

#### R3: Help and banner text describe the re-assert
The shell-init banner, `Short`, and `Long` text SHALL no longer describe the zsh/bash output as
completion-only and SHALL mention the tmux guard PATH re-assert. The existing banner anchors
(`# hexokit(1) <shell> completion`, the `eval "$(rk shell-init <shell>)"` hint, "intended for `eval`")
MUST remain. The command stays `Hidden: true`.

- **GIVEN** `rk shell-init zsh`
- **WHEN** the banner is printed
- **THEN** it contains no "completion-only" claim and mentions the tmux guard shim

### Docs: dotfiles ordering note

#### R4: customizing-tmux documents rc-file ordering for the guard
`docs/site/customizing-tmux.md` SHALL gain a section explaining that `rk agent setup` puts the shim first
in `.zshenv`/`.bashrc`, that `rk shell-init` (and `shll shell-init` once it wires hexokit) re-asserts it
later, that a `brew shellenv` (or other PATH prepend) placed **after** the shell-init line still wins, that
the shll installer writes `brew shellenv` first, and that `rk doctor`'s `tmux-guard shim` row is the check.
`README.md` § Shell completion SHOULD note that the hand-wired `rk shell-init` block also keeps the guard
shim first on PATH.

- **GIVEN** a user whose dotfiles run `brew shellenv` after `eval "$(shll shell-init zsh)"`
- **WHEN** they read customizing-tmux.md
- **THEN** they learn to move brew's line first and how to verify with `rk doctor`

### Non-Goals

- Changing `rk agent setup`'s PATH block or startup-file matrix — the Brief keeps it as is.
- Changing `rk doctor`'s tmux-guard check — it already detects mis-ordering.
- Wiring `rk shell-init` into shll's roster — plan step X3, separate repo.
- Normalizing trailing-slash or `~`-literal variants of the shims dir.

### Design Decisions

#### Second assertion in shell-init, eval-time existence check
**Decision**: `rk shell-init` emits a `[ -d "$HOME/.local/share/rk/shims" ]`-guarded block that dedups and
prepends the shims dir; the `rk agent setup` block in `.zshenv`/`.bashrc` stays the first assertion.
**Why**: shell-init is eval'd from `.zshrc`/`.bashrc`, after `.zprofile`'s `brew shellenv`, so it wins in
interactive shells; `.zshenv` stays the only assertion non-interactive agent zsh shells read. Checking at
eval time keeps the emitted text deterministic and correct even if a composer caches it.
**Rejected**: moving the agent-setup block to a later file (non-interactive zsh would lose it); checking
existence in Go at generation time (stale when cached; non-deterministic output).
*Introduced by*: 261202-3957-shell-init-tmux-guard-reassert

## Tasks

### Phase 2: Core Implementation

- [x] T001 Add the `shimPathReassert` constant to `app/backend/cmd/rk/shell_init.go` and write it to stdout for zsh and bash (error-wrapped like the other writes); update `shellInitBanner`, `Short`, `Long` and the doc comments so they no longer say completion-only <!-- R1 -->
- [x] T002 Add tests in `app/backend/cmd/rk/shell_init_test.go`: block present for zsh/bash and absent for fish/powershell; snippet path matches `rkShimsRelDir`; banner no longer says completion-only; subshell eval (bash, and zsh when on PATH) twice with a temp HOME asserting the dedup'd PATH, absent-dir no-op, and no leftover `_rk_` vars <!-- R1 -->

### Phase 4: Polish

- [x] T003 [P] Add the "tmux guard and your dotfiles" section to `docs/site/customizing-tmux.md` and one clause to `README.md` § Shell completion <!-- R4 -->
- [x] T004 Run `go vet ./cmd/rk/` and `go test ./cmd/rk/` (scoped to shell-init and help-dump tests first, then the package) from `app/backend` <!-- R1 --> <!-- go vet clean; ShellInit+HelpDump pass; full package: 82 failures, all identical on base HEAD (env-dependent gui/clip/socket tests), none new -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: zsh and bash `rk shell-init` output contains the guarded dedup-and-prepend block
- [x] A-002 R2: fish and powershell output contains no shims reference
- [x] A-003 R3: banner/Short/Long no longer claim completion-only; existing anchors kept; command still Hidden
- [x] A-004 R4: customizing-tmux.md has the dotfiles ordering section; README clause added

### Scenario Coverage

- [x] A-005 R1: a Go test evals the bash (and zsh when available) output twice in a subshell and asserts exit 0 and `PATH == <shims>:/x/bin:/usr/bin`
- [x] A-006 R1: a Go test asserts the absent-dir case leaves PATH unchanged

### Edge Cases & Error Handling

- [x] A-007 R1: the block runs cleanly under `set -eu`, with an empty PATH, and with PATH already shim-first; no `_rk_*` variable survives
- [x] A-008 R1: a write failure of the block returns an error (non-zero exit), never partial output with exit 0

### Code Quality

- [x] A-009 Pattern consistency: new constant and writes mirror the existing `zshCompinitShim`/`zshAliasCompdef` style in shell_init.go
- [x] A-010 No unnecessary duplication: the shims location is tied to `rkShimsRelDir` via a test rather than a second independent definition drifting silently
- [x] A-011: Subprocess calls in tests use `exec.CommandContext` with a timeout; tests use `t.TempDir()` and never the real `$HOME` or a live tmux server
- [x] A-012: Comments state constraints only (no narration, no change IDs)

### Security

- [x] A-013 R1: no user-controlled value is interpolated into the emitted shell source; the shims path is matched literally (quoted in patterns)

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

None — this change adds new functionality without making existing code redundant.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Snippet text is a Go string constant, not built from `rkShimsRelDir` at runtime; a test pins the two together | Keeps the emitted source a fixed, reviewable literal (like the agent-setup block) while preventing drift | S:60 R:90 A:80 D:70 |
| 2 | Confident | The block is emitted after the completion output for zsh/bash | Placement isn't semantically significant; keeps the completion section contiguous | S:55 R:95 A:80 D:75 |
| 3 | Confident | zsh subshell test skips when `zsh` is not on PATH (Linux CI) | bash is always present; zsh coverage is opportunistic | S:60 R:95 A:85 D:75 |

3 assumptions (0 certain, 3 confident, 0 tentative).
