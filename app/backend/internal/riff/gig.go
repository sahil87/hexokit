package riff

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"time"

	"rk/internal/shellq"
	"rk/internal/validate"
)

// gig is the only owner of which agent CLI, model and effort a role gets and of
// how it starts. rk asks it through its CLI and --json envelope; nothing here
// reads gig's files.
const (
	gigBinary  = "gig"
	GigTimeout = 5 * time.Second
	// gigSchema is the envelope version this code reads.
	gigSchema = 1
	// DefaultRole is the gig role a spawned agent tab, the operator chat and the
	// autopilot skill prefix resolve.
	DefaultRole = "session"
	// RoleQuick is the role of unattended and small runs (the operator's
	// headless runs, the tutorial tour agent).
	RoleQuick = "quick"
	// GigHookName and GigHookArgv are the context hook `rk agent setup`
	// registers: gig runs it in a pane to learn that pane's preset.
	GigHookName = "hexokit"
	// reservedPresetNone is the spawn dialog's "no preset, even the machine
	// default" pick; gig has no such preset, so it asks for its built-in default.
	reservedPresetNone = "none"
	// GigBuiltinPreset is gig's own default preset, the stand-in for `none`.
	GigBuiltinPreset = "claude"
)

// GigHookArgv returns a fresh copy of the context hook's argv.
func GigHookArgv() []string { return []string{"xk", "gig-context"} }

// ErrGigMissing reports that gig is not on PATH.
var ErrGigMissing = errors.New("gig not installed")

var (
	gigEnvNameRe  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	gigEnvValueRe = regexp.MustCompile(`^\$[A-Za-z_][A-Za-z0-9_]*$`)
	gigFlagRe     = regexp.MustCompile(`^--?[A-Za-z0-9][A-Za-z0-9-]*$`)
)

const promptStdin, promptArgument, promptFlagPrefix = "stdin", "argument", "flag:"

// gigResult is the `result` of `gig who --json` the launcher needs.
type gigResult struct {
	Command struct {
		Start  []string `json:"start"`
		Run    []string `json:"run"`
		Prompt string   `json:"prompt"`
	} `json:"command"`
	Env map[string]string `json:"env"`
	Can struct {
		Run bool `json:"run"`
	} `json:"can"`
	SkillPrefix string `json:"skill_prefix"`
}

// gigEnv is the environment gig runs under: the caller's, minus the tmux
// pointers. With them set, gig would run the hexokit context hook and answer
// with the CALLER's tab, group or workspace preset instead of the spawn
// target's, which rk computes itself and passes as --preset.
func gigEnv() []string {
	env := os.Environ()
	out := env[:0:0]
	for _, kv := range env {
		if strings.HasPrefix(kv, "TMUX=") || strings.HasPrefix(kv, "TMUX_PANE=") {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// runGig runs one gig argv under GigTimeout with Dir=dir (when non-empty) and
// returns stdout only, so stderr warnings never pollute the JSON. A failing exit
// carries gig's stderr in the error.
func runGig(parent context.Context, dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, GigTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, gigBinary, args...)
	cmd.Dir = dir
	cmd.Env = gigEnv()
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err == nil {
		return out, nil
	}
	if ctx.Err() != nil {
		return nil, fmt.Errorf("gig %s: %w", strings.Join(args[:min(len(args), 2)], " "), ctx.Err())
	}
	if errors.Is(err, exec.ErrNotFound) {
		return nil, ErrGigMissing
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if msg := strings.TrimSpace(string(exitErr.Stderr)); msg != "" {
			return out, fmt.Errorf("gig %s: %s (%w)", strings.Join(args[:min(len(args), 2)], " "), msg, err)
		}
	}
	return out, err
}

func normalizeRole(role string) string {
	if role == "" {
		return DefaultRole
	}
	return role
}

func whoArgs(role, preset string) []string {
	args := []string{"who", normalizeRole(role)}
	if preset != "" {
		args = append(args, "--preset", preset)
	}
	return append(args, "--json")
}

// parseGigWho is the pure post-processing seam for `gig who --json`: it returns
// ok only for a successful exit, schema 1, a result and a non-empty start
// command whose env entries are `NAME` / `$REF` pairs (they reach a shell
// string, so anything else is refused).
func parseGigWho(stdout []byte, err error) (gigResult, bool) {
	if err != nil {
		return gigResult{}, false
	}
	var doc struct {
		Schema int        `json:"schema"`
		Result *gigResult `json:"result"`
	}
	if json.Unmarshal(stdout, &doc) != nil || doc.Schema != gigSchema || doc.Result == nil {
		return gigResult{}, false
	}
	if len(doc.Result.Command.Start) == 0 {
		return gigResult{}, false
	}
	for name, value := range doc.Result.Env {
		if !gigEnvNameRe.MatchString(name) || !gigEnvValueRe.MatchString(value) {
			return gigResult{}, false
		}
	}
	return *doc.Result, true
}

// whoPreset is the preset argument for an explicit ladder name.
func whoPreset(preset string) string {
	if preset == reservedPresetNone {
		return GigBuiltinPreset
	}
	return preset
}

// resolveGig asks `gig who <role> [--preset P] --json`. A preset gig refuses
// (exit 1: stale or unknown) is retried once without it, so gig's own chain
// decides and a stale name still spawns. Any other failure ends resolution.
func resolveGig(parent context.Context, repoRoot, role, preset string) (gigResult, bool) {
	if preset = whoPreset(preset); preset != "" {
		out, err := runGig(parent, repoRoot, whoArgs(role, preset)...)
		if res, ok := parseGigWho(out, err); ok {
			return res, true
		}
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			return gigResult{}, false
		}
		slog.Warn("gig refused the agent preset; resolving without it", "preset", preset, "role", role)
	}
	out, err := runGig(parent, repoRoot, whoArgs(role, "")...)
	return parseGigWho(out, err)
}

// launcherWithEnv renders argv as a shell string led by one `NAME="$REF"`
// assignment per env entry (names sorted, so the output is deterministic): the
// reference resolves in the pane's shell, never in the daemon's environment.
func launcherWithEnv(argv []string, env map[string]string) string {
	names := make([]string, 0, len(env))
	for name := range env {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, name := range names {
		// %q is safe here only because parseGigWho admits just `$NAME` values
		// (gigEnvValueRe), which quote to themselves.
		fmt.Fprintf(&b, "%s=%q ", name, env[name])
	}
	b.WriteString(shellq.QuoteArgvBare(argv))
	return b.String()
}

// headlessLauncher builds the non-interactive launcher from command.run: the
// prompt arrives on stdin, so `argument` and `flag:<name>` modes read it back
// with "$(cat)". ok is false when the CLI cannot run headless.
func headlessLauncher(res gigResult) (string, bool) {
	if !res.Can.Run || len(res.Command.Run) == 0 {
		return "", false
	}
	base := launcherWithEnv(res.Command.Run, res.Env)
	switch prompt := res.Command.Prompt; {
	case prompt == "" || prompt == promptStdin:
		return base, true
	case prompt == promptArgument:
		return base + ` "$(cat)"`, true
	case strings.HasPrefix(prompt, promptFlagPrefix):
		flag := strings.TrimPrefix(prompt, promptFlagPrefix)
		if !gigFlagRe.MatchString(flag) {
			return "", false
		}
		return base + " " + flag + ` "$(cat)"`, true
	}
	return "", false
}

// ResolvedAgent is gig's answer for a role: the launcher shell command plus the
// provider's skill-invocation prefix (`/` for claude-syntax providers, `$` for
// codex).
type ResolvedAgent struct {
	Launcher    string
	SkillPrefix string
}

// defaultResolvedAgent is the never-errors floor: the claude default launcher
// with the claude-syntax prefix.
var defaultResolvedAgent = ResolvedAgent{Launcher: DefaultLauncher, SkillPrefix: "/"}

// ResolveLauncher is ResolveAgent's launcher alone.
func ResolveLauncher(parent context.Context, repoRoot, role, preset string) string {
	return ResolveAgent(parent, repoRoot, role, preset).Launcher
}

// ResolveAgent resolves the interactive launcher and skill prefix for a gig role
// by running `gig who <role> [--preset P] --json` in repoRoot (gig derives the
// agent's session name from its working directory). An empty role is `session`.
// Best-effort and never errors: gig missing, failing, timing out or answering
// malformed yields the Claude default launcher with the `/` prefix.
func ResolveAgent(parent context.Context, repoRoot, role, preset string) ResolvedAgent {
	res, ok := resolveGig(parent, repoRoot, role, preset)
	if !ok {
		return defaultResolvedAgent
	}
	agent := ResolvedAgent{Launcher: launcherWithEnv(res.Command.Start, res.Env), SkillPrefix: res.SkillPrefix}
	if agent.SkillPrefix == "" {
		agent.SkillPrefix = "/"
	}
	return agent
}

// ResolveHeadlessAgent resolves the non-interactive launcher for a gig role,
// meant to run as `sh -c '<launcher>'` with the prompt on stdin. Best-effort and
// never errors: gig unavailable, or a CLI that cannot run headless, returns
// DefaultHeadlessLauncher.
func ResolveHeadlessAgent(parent context.Context, repoRoot, role, preset string) string {
	res, ok := resolveGig(parent, repoRoot, role, preset)
	if !ok {
		return DefaultHeadlessLauncher
	}
	launcher, ok := headlessLauncher(res)
	if !ok {
		slog.Warn("gig role has no headless launcher; using the default", "role", normalizeRole(role))
		return DefaultHeadlessLauncher
	}
	return launcher
}

// ListRoles returns the role names `gig role ls --json` lists, in gig's order
// (shipped roles first). Best-effort: gig missing, failing or answering
// malformed returns an empty, non-nil slice.
func ListRoles(parent context.Context, repoRoot string) []string {
	roles := []string{}
	out, err := runGig(parent, repoRoot, "role", "ls", "--json")
	if err != nil {
		return roles
	}
	var doc struct {
		Schema int `json:"schema"`
		Result []struct {
			Name string `json:"name"`
		} `json:"result"`
	}
	if json.Unmarshal(out, &doc) != nil || doc.Schema != gigSchema {
		return roles
	}
	for _, r := range doc.Result {
		if validate.ValidateRole(r.Name) == "" {
			roles = append(roles, r.Name)
		}
	}
	return roles
}

// GigHook is one registered context hook as `gig hook ls --json` reports it.
type GigHook struct {
	Name string   `json:"name"`
	Argv []string `json:"argv"`
	Path string   `json:"path"`
}

// GigInstalled reports whether gig is on PATH.
func GigInstalled() bool {
	_, err := exec.LookPath(gigBinary)
	return err == nil
}

// GigHooks lists gig's registered context hooks. ErrGigMissing when gig is not
// installed; any other error carries gig's message.
func GigHooks(parent context.Context) ([]GigHook, error) {
	out, err := runGig(parent, "", "hook", "ls", "--json")
	if err != nil {
		return nil, err
	}
	var doc struct {
		Schema int       `json:"schema"`
		Result []GigHook `json:"result"`
	}
	if jerr := json.Unmarshal(out, &doc); jerr != nil {
		return nil, fmt.Errorf("gig hook ls: unreadable output: %w", jerr)
	}
	if doc.Schema != gigSchema {
		return nil, fmt.Errorf("gig hook ls: unsupported schema %d", doc.Schema)
	}
	return doc.Result, nil
}

// GigHookAdd registers (or replaces) the hexokit context hook.
func GigHookAdd(parent context.Context) error {
	_, err := runGig(parent, "", append([]string{"hook", "add", GigHookName, "--"}, GigHookArgv()...)...)
	return err
}

// GigHookRemove removes the hexokit context hook.
func GigHookRemove(parent context.Context) error {
	_, err := runGig(parent, "", "hook", "rm", GigHookName)
	return err
}

// GigPreset is one preset as the spawn dialog and the membership checks see it
// (`gig preset ls --json` rows, trimmed to the fields they use).
type GigPreset struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Source      string `json:"source"`
}

// ListPresets returns the presets `gig preset ls --json` lists, in gig's order.
// ErrGigMissing when gig is not installed; any other error carries gig's
// message or the decode failure.
func ListPresets(parent context.Context, dir string) ([]GigPreset, error) {
	out, err := runGig(parent, dir, "preset", "ls", "--json")
	if err != nil {
		return nil, err
	}
	var doc struct {
		Schema int         `json:"schema"`
		Result []GigPreset `json:"result"`
	}
	if jerr := json.Unmarshal(out, &doc); jerr != nil {
		return nil, fmt.Errorf("gig preset ls: unreadable output: %w", jerr)
	}
	if doc.Schema != gigSchema {
		return nil, fmt.Errorf("gig preset ls: unsupported schema %d", doc.Schema)
	}
	return doc.Result, nil
}

// CheckPresetMember accepts a name gig lists, or the reserved `none`.
func CheckPresetMember(name string, presets []GigPreset) error {
	if name == reservedPresetNone {
		return nil
	}
	names := make([]string, 0, len(presets))
	for _, p := range presets {
		if p.Name == name {
			return nil
		}
		names = append(names, p.Name)
	}
	return fmt.Errorf("unknown agent preset %q (available: %s)", name, strings.Join(names, ", "))
}

// CheckPickedPreset is the explicit-pick membership check shared by the spawn
// dialog's API and `rk riff --agent-preset`: it lists gig's presets in dir and
// rejects a name gig does not know. When gig is missing or cannot list, the
// check is skipped (nil) — the stale-preset retry in ResolveAgent covers the
// spawn.
func CheckPickedPreset(parent context.Context, name, dir string) error {
	presets, err := ListPresets(parent, dir)
	if err != nil {
		slog.Debug("agent preset membership check skipped", "preset", name, "err", err)
		return nil
	}
	return CheckPresetMember(name, presets)
}
