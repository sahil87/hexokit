# Intake: Adopt the Toolkit PR-Evidence Standard

**Change**: 261205-eq6q-adopt-pr-evidence-standard
**Created**: 2026-12-05

## Origin

One-shot `/fab-new` with a detailed description, followed by two interactive answers.

> Adopt the shll toolkit's new pr-evidence standard in hexokit (read it with `shll standards pr-evidence`; canonical source sahil87/shll docs/site/standards/pr-evidence.md, merged in shll PR #126). It binds hexokit already through the Toolkit Standards article. Three parts. (1) Escape label: rename `No recording: <reason>` to `No evidence: <reason>` everywhere it appears — fab/project/constitution.md § PR Evidence, fab/project/context.md, scripts/demo.sh output, docs/memory, skill and docs prose (grep the repo). The macOS-only escape becomes `No evidence: macOS-only shell behavior not recordable by just demo`. (2) Trim constitution § PR Evidence to the hexokit-specific rules not already in the standard — Playwright verification of the affected workflow; desktop and mobile viewport coverage; the desktop-shell recording lane (`just demo` with a spec under app/desktop/tests/demo/, Electron on a private Xvfb display) and both web and shell recordings for engine-divergent changes; the macOS-only escape; the PR body describing the Playwright checks; screenshots inline and each video reference in its own paragraph — plus one sentence saying the pr-evidence standard governs the shared contract (Before/After from merge base vs PR build, same scenario, bug repro/feature absence, isolated rig, attachments not commits, the escape label, incomplete-evidence disclosure, the `just demo <name> [--before [<ref>]]` interface). Do not restate the standard's rules; repo rules may tighten it, never loosen it. (3) The current constitution exempts 'internal backend/CLI behavior' from evidence. The standard requires a text transcript (each command with its stdout, stderr and exit code) for any change to what a CLI command prints or how it exits, so changes to `rk`/`hexokit` CLI output now need Before/After transcripts. Replace the exemption accordingly and say how to produce them: prefer adding a transcript lane to `just demo` (committed command lists, the same isolated rig — per-run temp HOME/XDG dirs and the private tmux socket family — merge-base build for --before, Markdown transcript block printed for the PR body; reference implementation: /home/sahil/code/sahil87/gig/scripts/demo.sh) with tests; if that turns out large, document hand-made transcripts under the standard's rules and add a backlog item for the lane instead. The constitution edit changes MUST rules: follow the repo's governance versioning.

Decisions from the interactive questions:

- **Rename scope** — user chose "Plans only": rename in `fab/plans/` and all living docs; leave other changes' folders under `fab/changes/` (and `fab/changes/archive/`) untouched — they belong to their own branches and editing them here risks conflicts.
- **Extra hexokit rules** — user chose "Keep all three": the trimmed section keeps (a) all-supported-agents coverage for shared agent delivery plus the PR body listing scenarios/agents exercised, (b) exercising a real external integration where correctness depends on it (mocked browser tests alone don't count; a pasted prompt or API 200 doesn't prove an agent acted), and (c) reaching the rig only through the repo's `just` recipes, never a live `rk serve` or the user's tmux server.

## Why

The shll toolkit published a cross-repo **pr-evidence** standard (`shll standards pr-evidence`). It was lifted out of hexokit's and gig's near-identical constitution rules, and it binds hexokit already via Constitution § Toolkit Standards ("Standards added or revised there bind this repo without further amendment"). Today hexokit's § PR Evidence both duplicates the standard and conflicts with it in two places:

1. **Escape label.** hexokit says `No recording: <reason>`; the standard says `No evidence:` is "the single escape label for every repo … a repo whose own docs name a different escape label switches to `No evidence:` now". The standard's own Conformance section lists hexokit as pending on this.
2. **CLI exemption.** hexokit exempts "internal backend/CLI behavior" from evidence. The standard says "CLI output changes need a transcript in every repo. This includes repos whose main surface is a UI: a change to what any CLI command prints, or how it exits, is evidenced as text." The hexokit exemption therefore loosens the standard, which a repo may never do. The standard's Conformance section lists "transcript evidence for `rk` CLI output changes" as pending for hexokit.

If left alone, agents and lane operators keep following the constitution, `context.md`, and `operator.md` (which all say `No recording:` and exempt CLI changes), so every CLI-output PR violates the toolkit standard and reviewers keep getting prose claims instead of Before/After transcripts. Duplicated rules also drift: when the standard changes, hexokit's restated copy goes stale.

Trimming to hexokit-specific rules plus one pointer sentence (instead of restating) keeps a single source of truth. Building the transcript lane into `just demo` (rather than only documenting hand-made transcripts) follows the standard's shared `just demo <name> [--before [<ref>]]` interface and gig's working reference implementation, so CLI evidence is produced on the same isolated rig and printed as a paste-ready block like the existing recordings.

## What Changes

### 1. Escape label rename: `No recording:` → `No evidence:`

Replace every `No recording:` label (and prose that names it, e.g. "a `No recording:` exemption") with `No evidence:` in:

| File | Line(s) today | Notes |
|---|---|---|
| `fab/project/constitution.md` | § PR Evidence (line ~72) | Rewritten wholesale in part 2 |
| `fab/project/context.md` | line ~79 ("macOS-only shell behavior keeps a `No recording:` exemption") | Also edited in part 3 |
| `fab/project/operator.md` | L2 table, row "has nothing observable in the UI or shell" (line ~26) | Also edited in part 3 |
| `docs/memory/run-kit/architecture/testing.md` | § Demo Recordings, lines ~104, ~106 | Via hydrate |
| `docs/memory/run-kit/desktop-shell.md` | line ~241 | Via hydrate |
| `fab/plans/sahil/*.md` | 10 files: `26-12-05-agent-context.md`, `26-12-05-cron-entry-lock.md`, `26-12-05-slim-xk-onto-gig.md`, `26-12-02-go-type-safety.md`, `26-12-05-conductor-groundwork.md` (3 hits), `26-12-05-hook-handler-preservation.md`, `26-12-02-install-and-autostart-fixes.md` (3 hits), `26-12-02-operator-quiet-runs.md`, `26-11-20-operator-triggers.md`, `26-11-16-operator-autopilot-restructure.md` | Label rename only. Where a plan line uses the label for a **CLI-output** change (e.g. "`No recording: CLI only`", "`No recording: CLI telemetry, no UI behavior`", "`No recording: CLI setup behavior, no UI change`", "`No recording: CLI behavior`", "`No recording: internal CLI/engine behavior`"), do not merely relabel it into a now-wrong escape: change it to say the step needs Before/After CLI transcripts (`just demo <name> --before` with a transcript demo) unless the step's CLI output genuinely does not change, in which case `No evidence: <reason>` stays correct. |

The macOS-only escape becomes exactly: `No evidence: macOS-only shell behavior not recordable by just demo`.

**Out of scope for the rename** (user decision): other changes' folders under `fab/changes/` (`261202-dt2l-…`, `261205-5g9b-…`, `261205-b0nz-…`, `261205-my1f-…`, `261205-s0id-…`) and everything under `fab/changes/archive/`.

`scripts/demo.sh` currently prints no `No recording:` string (its only near-match is `(no recordings produced)`), so the rename has nothing to change there; its stderr warning text "Constitution § PR Evidence requires a shell recording too" stays valid. Re-grep the whole repo (excluding `node_modules`, `.git`, `fab/changes/`) after the edits — zero `No recording` hits must remain outside the excluded folders. Do not touch unrelated "no evidence" phrases in Go code/comments (`check_pane.go`, `mux_panes.go`, `orphan_test.go`, `agent-messaging.md`) — they are runtime semantics, not the PR label.

### 2. Trim Constitution § PR Evidence

Replace the whole current `### PR Evidence` section (five paragraphs under `## Additional Constraints`) with hexokit-only rules plus one pointer sentence. It MUST NOT restate the standard's rules (Before = merge base / After = PR build, same scenario under comparable conditions, bug reproduction / feature absence, Before/After labeling, the medium rule, isolated rig, no secrets, attachments not commits, the escape label semantics, incomplete-evidence disclosure, the `just demo` interface). Repo rules may tighten the standard, never loosen it.

Content the new section MUST carry (proposed wording — the apply agent may polish prose but must keep every rule and the MUST/SHALL strength):

```markdown
### PR Evidence
The toolkit's pr-evidence standard (§ Toolkit Standards; `shll standards pr-evidence`) governs the shared evidence contract — when evidence is required, Before/After from the merge base against the PR build in the same scenario, bug reproduction or feature absence, the medium for each kind of behavior, the isolated rig, attachments rather than commits, the `No evidence: <reason>` escape label, disclosure of incomplete evidence, and the `just demo <name> [--before [<ref>]]` interface. The rules below are hexokit's additions; they only tighten it.

Every change to observable behavior in the web UI or desktop shell MUST be verified with Playwright against the affected user workflow, including backend or CLI changes whose effects are visible in the UI, such as delivery into an agent's terminal. The PR body SHALL briefly describe the Playwright checks and their results alongside the evidence, and MUST list the scenarios and agents exercised, their results, and any unavailable or blocked coverage. Where correctness depends on an external integration, verification MUST exercise that integration; mocked browser tests alone do not establish compatibility, and a pasted prompt or a successful API response alone does not prove an agent received and acted on a submission. Changes to shared agent delivery MUST cover all supported agents.

Evidence is produced with `just demo` on the repository's throwaway rig, reached only through the `just` recipes — never a live `rk serve` instance or the user's tmux server. Web-UI evidence MUST cover both desktop and mobile viewports unless the changed surface does not render on mobile. Desktop-shell changes — a diff touching `app/desktop/src/` or a shell-only SPA code path (the `runkitShell` bridge, the native web-tile engine, popout) — MUST carry a shell recording: `just demo` with a spec under `app/desktop/tests/demo/`, which records the Electron shell on a private Xvfb display. A change that behaves differently across engines (e.g. a web tile, an `<iframe>` in the browser and a native guest in the shell) MUST carry both the web and the shell recordings. Shell recordings have no mobile variant.

Changes to what an `rk`/`hexokit` command prints or how it exits MUST carry Before/After text transcripts, produced by `just demo` with a command list under `app/backend/tests/demo/`. [If the lane is NOT built — fallback, see part 3: "…produced by hand under the standard's rules (same commands, merge-base build against PR build, throwaway HOME/XDG dirs and a private tmux socket); the PR body says the `just demo` transcript lane is not yet available."]

Screenshots SHALL be embedded inline; each video reference MUST stand alone in its own paragraph so it renders as a player. Behavior specific to the macOS shell (⌘ chords, traffic lights, the macOS menu bar) cannot be recorded by `just demo`; such PRs state `No evidence: macOS-only shell behavior not recordable by just demo` and document the verification performed.
```

Rules being **removed** from the constitution because the standard now owns them (do not keep paraphrases): "Before evidence MUST show the base branch…", "For bugs, show the reproduction… for features, show the previous workflow…", "labeled **Before** / **After** with the scenario…identified", "Screenshots are sufficient for static visual changes; interactions… MUST use short recordings", "Verification MUST use a throwaway rig…" (standard's isolated rig — but the hexokit-specific "through `just` recipes, never live `rk serve` / user tmux server" clause stays, per user), "uploaded as GitHub attachments… never committed", "unverified cases MUST NOT be reported as passing", "If a required before/after run cannot be completed…", and the generic exemption sentence (standard's `No evidence:` rule covers documentation, pure refactors, test-only changes).

**Removed exemption**: "internal backend/CLI behavior" is no longer exempt. Purely internal backend behavior with nothing observable (no UI effect, no CLI output/exit change) still takes `No evidence: <reason>` under the standard — the constitution needs no sentence for that.

**Governance versioning**: the edit removes an exemption, redefines the escape label, and removes restated MUST rules — a fundamental modification/removal of MUST rules. Per `fab-setup` amendment rules (Modify-fundamental → MAJOR, Remove → MAJOR; highest severity wins), bump `**Version**: 2.6.0` → `3.0.0` and set `**Last Amended**: 2026-12-05` (Ratified unchanged: 2026-03-02). Precedent: c41c155c (introducing the recording requirement) bumped 1.15.3 → 2.0.0.

### 3. CLI transcript evidence — the `just demo` transcript lane

**Preferred path: build the lane** in `scripts/demo.sh` (Constitution VIII: logic stays in the script; the `just demo *args` recipe stays a one-liner). Reference implementation: `/home/sahil/code/sahil87/gig/scripts/demo.sh` (functions `prepare_rig`, `run_command`, `print_stream`, `transcript`, `print_section`, `print_report`, `resolve_before`, `prepare_before`).

**Inputs.** Committed command lists at `app/backend/tests/demo/<name>.demo` (new directory; parallels `app/frontend/tests/demo/` and `app/desktop/tests/demo/`). Format (gig's): one shell command per line, run with `bash -c`; blank lines and lines starting with `#` (after optional whitespace) are skipped. Commands call `rk` or `hexokit`. Commit at least one real demo (e.g. `app/backend/tests/demo/help.demo` running stable commands such as `rk --help` and an unknown-subcommand error, never `--version`) so the lane has an exercisable input; avoid version strings or timestamps that make Before/After differ spuriously.

**Lane routing** extends the existing by-location rule: `<name>.demo` under `app/backend/tests/demo/` → `cli` lane. A name may exist in several lane directories; all present lanes run in one invocation (order: cli, web, shell — cli first because it is fastest) and the report is one combined Markdown block. The "unknown demo" error lists available demos from all three directories tagged `(cli)`, `(web)`, `(shell)`. `--desktop-only`/`--mobile-only` stay web-lane-only flags (error on a name with no web lane, as today for shell-only); `--mp4` has no effect on transcripts.

**Isolated rig** (per pass, under one `mktemp -d` scratch dir removed on EXIT):

- `rig/home` → `HOME`; `XDG_CONFIG_HOME=rig/home/.config`, `XDG_STATE_HOME=rig/home/.local/state`, `XDG_DATA_HOME=rig/home/.local/share`, `XDG_CACHE_HOME=rig/home/.cache`; `RK_CONFIG_DIR` unset (or pointed under the rig) so no real config is read.
- `TMUX_TMPDIR=rig/tmux` (private socket directory — `-L <name>` resolves inside it) and `TMUX`, `TMUX_PANE` unset, so no command can reach the user's tmux server. Source `scripts/e2e-env.sh` and export `E2E_TMUX_FAMILY` plus a demo server name in the `rk-test-e2e-<token>-` family (e.g. `DEMO_TMUX_SERVER="${E2E_TMUX_FAMILY}demo-$$"`) into the command env, so commands that name a server stay inside the rk-test- umbrella (supervisor resurrection guard, `rk mux reap --prefix rk-test`). EXIT cleanup kills every tmux server whose socket is under `rig/tmux` (`tmux -S <sock> kill-server`), failure included.
- `RK_PORT=21999` (`PORTPOLICY_SENTINEL` from `app/backend/internal/portpolicy/ports.env` — read it from there, never hard-code) and `RK_HOST=127.0.0.1`, so any daemon call fails closed instead of reaching the live daemon (direnv exports a real `RK_PORT` into every shell on this box — the rig must override it).
- `rig/bin` first on `PATH`, then a minimal system PATH (`/usr/bin:/bin`) plus the directories of `tmux` and `git` resolved from the caller's PATH (Homebrew on macOS). `rig/bin` holds the built binary as `hexokit` with an `rk` symlink, plus fake executables for external CLIs rk shells out to (at least `gh`, `gig`, `fab`, `wt`, `code-server`, `claude`, `codex`) that print `fake <name>: <args>` — the standard requires fakes for external CLIs.
- Commands run from `rig/work` via `env -i` with only the variables above plus `TERM=xterm-256color`, `LANG=C.UTF-8`, `NO_COLOR=1`, stdin from `/dev/null`, each under `timeout 10s` (`gtimeout` fallback, none if absent).

**Build.** After: copy `configs/tmux/default.conf` → `app/backend/build/tmux.conf` (what `_ensure-tmux-conf` does — the embed needs it) and `go build -ldflags "-X main.version=<git describe>" -o rig/bin/hexokit ./cmd/rk` from `app/backend`. No frontend build and no `pnpm install` for a cli-only demo (the embed dir carries `.gitkeep`). Before: the same build inside the existing temporary detached worktree at the resolved ref (reuse demo.sh's `resolve_before_ref` and `before_wt`; a cli-only `--before` must not run the web lane's `pnpm install`).

**Transcript format** (exactly gig's / the standard's example shape), one block per pass:

```console
$ rk frobnicate --dry-run
would frobnicate 3 items
[stderr]
warning: 1 item skipped (locked)
[exit 0]
```

stdout first (newline appended if missing), then `[stderr]` + stderr only when stderr is non-empty, then `[exit N]`. A command's non-zero exit is data, not a script failure. Output files: `.demo/<name>[-before|-after]-cli.md` (gitignored `.demo/`, matching the existing `<name>[-before|-after]-<project>` naming; no variant suffix without `--before`).

**Report.** The existing "Recorded:" file list includes the transcript files; the "Markdown for the PR body:" block gets, per pass, `### Before (<short-sha>)` / `### After (working tree)` headings (or the current headings, made to carry the SHA) with the transcript in a ```` ```console ```` fence, followed by that pass's recordings when other lanes ran. Transcripts are pasted text, so they never appear on the `gh pr edit --attach` line; a cli-only run prints `(nothing to attach)`. A base that fails to build or a transcript that cannot be written is reported in the output (e.g. `Before was not produced: the base build failed.`), never silently dropped; the After build failing makes the script exit non-zero. Report on stdout, diagnostics on stderr. Name validation, `--before` ref validation, and the merge-base default (active change's base branch → `origin/main` → `main`) are the existing ones.

**Tests.** Add tests that `just test` runs in CI (no shell-test harness exists today — pick the lightest fit, e.g. a `scripts/demo-test.sh` driven by a one-line `just` recipe that `scripts/test-all.sh` includes, or a Go test that execs `scripts/demo.sh`). Cover: transcript shape (stdout, `[stderr]` only when non-empty, `[exit N]`, missing trailing newline, comment/blank skipping); isolation (a fixture command list printing `HOME`, `XDG_*`, `TMUX_TMPDIR`, `RK_PORT`, and `${TMUX:-unset}` shows only rig paths, the sentinel port, and `unset`); unknown-name listing with lane tags; `--before <ref>` producing both sections; a non-building ref reporting `Before was not produced` while After still runs. No test-only seams in `demo.sh` (Test Integrity: no implementation changes solely to accommodate tests) — fixtures are real `.demo` files (a test may place a temporary one under `app/backend/tests/demo/` and remove it, or the script may accept nothing extra).

**Docs for the lane.** `fab/project/context.md` § Testing: add the cli lane to the `just demo` bullet (line ~75) and a short paragraph next to the web/shell paragraphs (inputs dir, rig env, output files, report shape). `justfile` comment above `demo *args:` mentions the `app/backend/tests/demo/<name>.demo` cli lane. `scripts/demo.sh` header comment and `usage()` describe the lane. `fab/project/operator.md` L2 table gets a row: "changes what an `rk`/`hexokit` command prints or how it exits → `just demo <name> --before` with a command list in `app/backend/tests/demo/` (transcript)", and the "nothing observable" row becomes `No evidence: <reason>`; the L2 bullets' "Never commit recordings" line also covers pasting transcripts as text.

**Fallback if the lane turns out large** (apply's judgment, e.g. the rig cannot isolate rk's CLI without code changes, or tests balloon): do not build it. Instead (a) the constitution sentence uses the hand-made wording shown in part 2's bracket; (b) `context.md`/`operator.md` describe hand-made transcripts under the standard's rules (same commands, merge-base build vs PR build, temp `HOME`/`XDG_*`, private `TMUX_TMPDIR`, `RK_PORT=21999`, the transcript shape above, and the PR body saying `just demo` has no transcript lane yet); (c) append a backlog item to `fab/backlog.md` in its existing format (`- [ ] [xxxx] 2026-12-05: …`) for the `just demo` transcript lane, carrying this intake's lane design (inputs dir, rig env, build, format, report, tests) and the gig reference path. Record the choice and its reason in plan.md.

## Affected Memory

- `run-kit/architecture/testing`: (modify) § Demo Recordings — `No evidence:` label; CLI changes no longer exempt (transcript evidence); the pr-evidence standard owns the shared contract; the new cli transcript lane (inputs, routing, rig, output, report) or, under the fallback, hand-made transcripts.
- `run-kit/desktop-shell`: (modify) the macOS-only escape now reads `No evidence: macOS-only shell behavior not recordable by just demo`.

## Impact

- `fab/project/constitution.md` — § PR Evidence rewritten; Governance version 2.6.0 → 3.0.0.
- `fab/project/context.md`, `fab/project/operator.md` — label, CLI transcript guidance, cli lane docs.
- `scripts/demo.sh` — new cli transcript lane (~150 lines, modeled on gig), header/usage text; `justfile` comment only (recipe stays a one-liner).
- New `app/backend/tests/demo/` with at least one committed `.demo` command list.
- New tests for the lane plus whatever `just`/`scripts/test-all.sh` wiring runs them in CI.
- `fab/plans/sahil/*.md` — 10 files, label rename and CLI-step evidence wording.
- `docs/memory/run-kit/architecture/testing.md`, `docs/memory/run-kit/desktop-shell.md` — via hydrate.
- No change to the rk binary, the web UI, or the desktop shell.
- **This PR's own evidence**: the change alters `just demo` output (a repo tool), so carry a transcript of the new lane, e.g. After = `just demo <committed-cli-demo>` output and Before = the merge-base `demo.sh` rejecting the name as an unknown demo; constitution/doc edits alone would be `No evidence: documentation`.
- Out of scope: updating the standard's Conformance section in sahil87/shll (a follow-up there once this merges); other changes' folders under `fab/changes/`.

## Open Questions

- None blocking. Apply decides between building the lane and the documented fallback, and records why.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Rename `No recording:` → `No evidence:` in constitution, context.md, operator.md, docs/memory, skills/docs prose; macOS escape exact text `No evidence: macOS-only shell behavior not recordable by just demo` | Stated verbatim in the request and required by the standard | S:95 R:90 A:95 D:95 |
| 2 | Certain | Rename also covers `fab/plans/`; other changes' folders under `fab/changes/` and the archive stay untouched | Asked — user chose "Plans only" | S:95 R:85 A:90 D:95 |
| 3 | Certain | Trimmed § PR Evidence keeps agent coverage + scenarios/agents listing, real-integration exercise (mocks/pasted prompt insufficient), and `just`-recipes-only rig (no live `rk serve`/user tmux) | Asked — user chose "Keep all three" | S:95 R:85 A:90 D:95 |
| 4 | Certain | § PR Evidence carries one pointer sentence to the standard and does not restate its rules; it only tightens | Stated in the request; standard says repos may tighten, never loosen | S:95 R:85 A:95 D:90 |
| 5 | Confident | Governance bump 2.6.0 → 3.0.0 (MAJOR), Last Amended 2026-12-05 | fab-setup: fundamental Modify/Remove → MAJOR; precedent c41c155c bumped MAJOR when the evidence rule was introduced; removing an exemption and redefining the label is fundamental | S:70 R:85 A:75 D:60 |
| 6 | Confident | Build the transcript lane in `scripts/demo.sh` (preferred), falling back to documented hand-made transcripts + backlog item only if large | Request states this preference order; gig's ~340-line script shows the lane is ~150 lines of bash | S:85 R:75 A:75 D:80 |
| 7 | Confident | Command lists live at `app/backend/tests/demo/<name>.demo`, routed by location like the web/shell lanes; all present lanes run in one invocation | Mirrors existing `tests/demo/` per-app layout and by-location routing; `.demo` extension matches gig | S:60 R:80 A:70 D:65 |
| 8 | Confident | Rig: temp HOME + XDG_{CONFIG,STATE,DATA,CACHE}_HOME, private `TMUX_TMPDIR`, TMUX/TMUX_PANE unset, rk-test-e2e-<token>- family server name, `RK_PORT=21999` sentinel, fake external CLIs, `env -i`, 10 s per-command timeout | Request names temp HOME/XDG and the private tmux socket family; sentinel port exists in ports.env for fail-closed rigs; standard requires fake external CLIs; gig's rig shape | S:75 R:80 A:75 D:70 |
| 9 | Certain | Transcript shape `$ cmd` / stdout / `[stderr]` (only if non-empty) / `[exit N]`; files `.demo/<name>-{before,after}-cli.md` (no suffix without --before); no attach line for transcripts | Standard's example shape and gig's implementation; existing hexokit naming pattern | S:80 R:85 A:85 D:80 |
| 10 | Confident | Tests run under `just test` in CI via the lightest harness (shell test script + one-line recipe, or Go test execing demo.sh); no test-only seams in demo.sh | No shell-script test harness exists; request says "with tests"; Test Integrity forbids test seams | S:50 R:75 A:55 D:45 |
| 11 | Confident | Plan lines using the label for CLI-output steps are reworded to require transcripts rather than relabeled into a now-invalid escape | Removing the CLI exemption makes "`No evidence: CLI only`" wrong for steps that change CLI output | S:65 R:85 A:75 D:70 |
| 12 | Confident | This PR's evidence is a transcript of the new lane (Before = merge-base demo.sh rejecting the name, After = the transcript block) | The change alters `just demo` output, which the standard treats as observable | S:55 R:90 A:70 D:65 |

12 assumptions (5 certain, 7 confident, 0 tentative, 0 unresolved).
