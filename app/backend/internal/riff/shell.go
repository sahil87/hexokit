package riff

import (
	"fmt"
	"regexp"
	"strings"

	"hexokit/internal/shellq"
	"hexokit/internal/tmux"
)

// buildSkillShellString composes the shell string for a skill-type pane in
// three layers:
//  1. launcher-with-cmd-arg: `<launcher> '<escaped-cmdArg>'`, with the start
//     command's prompt FLAG ahead of the argument when it takes one
//     (`<launcher> <flag> '<escaped-cmdArg>'` — the launcher ends with gig's
//     `--`, so both reach the agent), or just `<launcher>` when cmdArg is
//     empty (bare launcher: no positional).
//  2. interactive wrap (shellq.Interactive): `${SHELL:-/bin/sh} -i -c
//     '<escaped-layer-1><newline>exit'` so .zshrc/.bashrc aliases and exports reach the
//     launcher.
//  3. shellq.WithShellFallback suffix: `; exec "${SHELL:-/bin/sh}"` so the pane
//     stays interactive.
//
// Callers deciding BETWEEN positional and post-boot typed delivery go through
// taskPaneShellString; this function is the positional composition itself.
// A non-flag StartPrompt (none or argument) composes plain positional here —
// the none-vs-argument distinction belongs to taskDeliveryMode.
func buildSkillShellString(launcher string, sp StartPrompt, cmdArg string) string {
	var layer1 string
	switch {
	case cmdArg == "":
		layer1 = launcher
	case sp.IsFlag():
		layer1 = fmt.Sprintf("%s %s %s", launcher, string(sp), shellq.Quote(cmdArg))
	default:
		layer1 = fmt.Sprintf("%s %s", launcher, shellq.Quote(cmdArg))
	}
	return shellq.WithShellFallback(shellq.Interactive(layer1))
}

// SkillPaneCommand exposes the skill-pane shell composition to cmd/xk (rk
// tutorial launches its kickoff prompt through the same task-injection seam).
// Pure delegate of buildSkillShellString — byte-identical output, so the
// composition has exactly one implementation.
func SkillPaneCommand(launcher string, sp StartPrompt, prompt string) string {
	return buildSkillShellString(launcher, sp, prompt)
}

// skillRefRe matches a slash-led skill invocation: `/` + a skill-name head +
// an optional argument tail (everything after the first space, verbatim).
// Anything else — free prose, an already-`$`-prefixed invocation, a path like
// `/tmp/x` (the second `/` is outside the name charset and is not a space) —
// is free text, not an invocation. The argument tail may span lines (a
// prompt with a trailing instruction is still one invocation).
var skillRefRe = regexp.MustCompile(`(?s)^/[a-z0-9][a-z0-9_-]*( .*)?$`)

// RenderSkillRef re-renders a skill invocation for the receiving provider: a
// value matching the skill-invocation shape gets its leading "/" swapped for
// prefix (arguments preserved verbatim); any other value passes through
// unchanged. An empty prefix behaves as "/" — the identity for slash values,
// so a spec that never set SkillPrefix renders byte-identical. Constants and
// preset/flag values stay written in canonical slash form; this renderer owns
// the translation. Pure.
func RenderSkillRef(prefix, value string) string {
	if prefix == "" {
		prefix = "/"
	}
	if !skillRefRe.MatchString(value) {
		return value
	}
	return prefix + value[1:]
}

// buildCmdShellString composes the shell string for a cmd-type pane. cmd panes
// get NO interactive `sh -i -c` wrap (the user's command is self-sufficient and
// wrapping would alter argv semantics). shellq.WithShellFallback appends the
// `; exec $SHELL` tail. Empty value → the bare-shell path (just
// `exec "${SHELL:-/bin/sh}"`).
func buildCmdShellString(value string) string {
	return shellq.WithShellFallback(value)
}

// paneShellString dispatches between skill and cmd composition by pane kind.
// A skill pane's value composes positionally, carrying the start command's
// prompt FLAG when it has one (agy, opencode, copilot), so every skill pane
// launches the way its CLI takes an opening prompt — not just pane 0. The
// typed-vs-positional decision is pane 0's (taskDeliveryMode).
func paneShellString(spec EffectiveSpec, pane PaneSpec) string {
	if pane.Kind == PaneKindSkill {
		return buildSkillShellString(spec.Launcher, spec.StartPrompt, pane.Value)
	}
	return buildCmdShellString(pane.Value)
}

// taskPaneShellString composes pane 0 — the task pane. A start command that
// takes an opening prompt keeps the positional composition (instant,
// race-free; the argument form is byte-identical to the plain pane composition
// and the flag form adds the prompt flag ahead of the task); a start command
// that takes none composes BARE — the value is the task, typed into the booted
// agent after the window spawns (deliver.go).
func taskPaneShellString(spec EffectiveSpec, pane PaneSpec) string {
	if pane.Kind != PaneKindSkill {
		return buildCmdShellString(pane.Value)
	}
	if taskDeliveryMode(spec.StartPrompt, pane.Value) == deliveryTyped {
		return buildSkillShellString(spec.Launcher, spec.StartPrompt, "")
	}
	return buildSkillShellString(spec.Launcher, spec.StartPrompt, pane.Value)
}

// sessionTarget returns the `new-window -t` target that creates the window IN
// spec.Session — the exact-match session form `=<session>:` (tmux.
// ExactSessionTarget) — or "" when Session is empty (CLI path — unscoped, so
// the ambient/attached session is used, byte-identical to pre-session
// behavior). The exact form is required because new-window's -t is a *window*
// target: a bare session name is matched against the attached session's window
// names first, so a window named like the target session would hijack the
// spawn into the wrong session (the same collision internal/tmux guards its
// own CreateWindow against).
func sessionTarget(spec EffectiveSpec) string {
	if spec.Session == "" {
		return ""
	}
	return tmux.ExactSessionTarget(spec.Session)
}

// windowTarget returns the tmux target for a NAMED window inside spec.Session:
// `=<session>:<name>` on the daemon path (exact-match session part, so
// split-window/select-layout operate on the correct session's window) or just
// `<name>` on the CLI path (empty Session → unscoped, byte-identical to
// pre-session behavior).
func windowTarget(spec EffectiveSpec, name string) string {
	if spec.Session == "" {
		return name
	}
	return tmux.ExactSessionTarget(spec.Session) + name
}

// buildSpawnArgvs returns the ordered tmux argvs (server prefix NOT included —
// tmuxArgv adds it at exec time) for a (worktreePath, resolvedName, spec) triple:
//
//	[0]: new-window (creates the window with pane 0 — the task pane, so its
//	     composition goes through taskPaneShellString)
//	[1..N-1]: split-window (one per additional pane)
//	[-1]: select-layout (skipped when spec.Layout == "")
//
// On the daemon path (spec.Session != "") new-window carries `-t =<session>:`
// (exact-match session form) so the window lands in the requested session, and
// split-window/select-layout target `=<session>:<name>`; on the CLI path
// (empty Session) all targets are unscoped (byte-identical to pre-session
// behavior).
//
// The trailing select-pane step is NOT in this slice — the pane id is a runtime
// value; the caller constructs that argv from the captured pane id. Pure.
func buildSpawnArgvs(worktreePath, resolvedName string, spec EffectiveSpec) [][]string {
	argvs := make([][]string, 0, len(spec.Panes)+1)
	if len(spec.Panes) == 0 {
		return argvs
	}
	newWindow := []string{"new-window"}
	if spec.Detached {
		newWindow = append(newWindow, "-d")
	}
	if t := sessionTarget(spec); t != "" {
		newWindow = append(newWindow, "-t", t)
	}
	newWindow = append(newWindow, "-n", resolvedName, "-c", worktreePath)
	newWindow = append(newWindow, taskPaneShellString(spec, spec.Panes[0]))
	argvs = append(argvs, newWindow)
	for _, pane := range spec.Panes[1:] {
		split := []string{
			"split-window",
			"-h",
			"-t", windowTarget(spec, resolvedName),
			"-c", worktreePath,
		}
		argvs = append(argvs, append(split, paneShellString(spec, pane)))
	}
	if spec.Layout != "" {
		argvs = append(argvs, []string{"select-layout", "-t", windowTarget(spec, resolvedName), spec.Layout})
	}
	return argvs
}

// buildNewWindowCaptureArgs returns the argv for
// `tmux new-window -P -F '#{pane_id}' …` for the first pane. The `-P -F` capture
// prints the new pane id (e.g. `%87`) so the caller can target the final
// select-pane by pane id rather than a hardcoded `.0` index. On the daemon path
// it carries `-t =<session>:` (exact-match session form) so the window is
// created in the requested session; on the CLI path (empty Session) the target
// is unscoped. Pure.
func buildNewWindowCaptureArgs(worktreePath, resolvedName string, spec EffectiveSpec) []string {
	argv := []string{
		"new-window",
		"-P",
		"-F", "#{pane_id}",
	}
	if spec.Detached {
		argv = append(argv, "-d")
	}
	if t := sessionTarget(spec); t != "" {
		argv = append(argv, "-t", t)
	}
	argv = append(argv, "-n", resolvedName, "-c", worktreePath)
	return append(argv, taskPaneShellString(spec, spec.Panes[0]))
}

// parsePaneID parses the stdout of `tmux new-window -P -F '#{pane_id}'` (a single
// line with the new pane id). Returns the trimmed id or an error on
// empty/whitespace-only input. Pure.
func parsePaneID(stdout string) (string, error) {
	id := strings.TrimSpace(stdout)
	if id == "" {
		return "", fmt.Errorf("empty pane id from tmux new-window -P")
	}
	return id, nil
}
