package riff

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"path"
	"strings"

	"rk/internal/gigsettings"
	"rk/internal/shellq"
	"rk/internal/validate"
)

// gig is the only owner of which agent CLI, model and effort a role gets and of
// how it starts. rk asks it through its CLI and --json envelope; nothing here
// reads gig's files.
const (
	gigBinary  = "gig"
	GigTimeout = gigsettings.Timeout
	// gigSchema is the envelope version this code reads.
	gigSchema = gigsettings.Schema
	// DefaultRole is the gig role a spawned agent tab and the autopilot skill
	// prefix resolve.
	DefaultRole = "session"
	// RoleOrchestrator is the role of the operator chat: a conversation that
	// coordinates other agents. gig resolves it on the session's CLI with a
	// lighter model.
	RoleOrchestrator = "orchestrator"
	// RoleFast is the role of unattended and small runs (the operator's
	// headless runs, the tutorial tour agent).
	RoleFast = "fast"
	// GigHookName and GigHookArgv are the context hook `rk agent setup`
	// registers: gig runs it in a pane to learn that pane's preset.
	GigHookName = "hexokit"
	// reservedPresetNone is the spawn dialog's "no preset, even the machine
	// default" pick; gig has no such preset, so it asks for its built-in default.
	reservedPresetNone = "none"
)

// GigHookArgv returns a fresh copy of the context hook's argv.
func GigHookArgv() []string { return []string{"xk", "gig-context"} }

// ErrGigMissing reports that gig is not on PATH.
var ErrGigMissing = gigsettings.ErrNotInstalled

// gigResult is the `result` of `gig who --json` the launcher needs.
type gigResult struct {
	CLI     string `json:"cli"`
	Command struct {
		Start []string `json:"start"`
		Run   []string `json:"run"`
	} `json:"command"`
	Can struct {
		Run bool `json:"run"`
	} `json:"can"`
	SkillPrefix string `json:"skill_prefix"`
	Registered  bool   `json:"registered"`
}

// runGig runs one gig argv under GigTimeout with Dir=dir (when non-empty)
// through the shared runner and returns stdout only, so stderr warnings never
// pollute the JSON. A failing exit carries gig's stderr in the error, which
// unwraps to *gigsettings.ExitError.
func runGig(parent context.Context, dir string, args ...string) ([]byte, error) {
	out, err := gigsettings.Exec(parent, gigsettings.Call{Dir: dir, Timeout: GigTimeout, Args: args})
	if err == nil {
		return out.Stdout, nil
	}
	var exitErr *gigsettings.ExitError
	if errors.As(err, &exitErr) {
		return out.Stdout, fmt.Errorf("%w", exitErr)
	}
	return nil, err
}

func normalizeRole(role string) string {
	if role == "" {
		return DefaultRole
	}
	return role
}

func whoArgs(role, preset, cli string) []string {
	args := []string{"who", normalizeRole(role)}
	if preset != "" {
		args = append(args, "--preset", preset)
	}
	if cli != "" {
		args = append(args, "--cli", cli)
	}
	return append(args, "--json")
}

// parseGigWho is the pure post-processing seam for `gig who --json`: it returns
// ok only for a successful exit, schema 1, a result and a non-empty start
// command.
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
	return *doc.Result, true
}

// whoPreset resolves a ladder pick to the name passed to gig.
func whoPreset(ctx context.Context, repoRoot, preset string) string {
	if preset != reservedPresetNone {
		return preset
	}
	presets, err := ListPresets(ctx, repoRoot)
	if err != nil {
		slog.Warn("could not read gig's built-in preset", "repo_root", repoRoot, "err", err)
		return ""
	}
	for _, row := range presets {
		if row.Builtin && row.Name != "" && validate.ValidateAgentPresetName(row.Name) == "" {
			return row.Name
		}
	}
	slog.Warn("gig did not mark a usable built-in preset", "repo_root", repoRoot)
	return ""
}

// resolveGig asks `gig who <role> [--preset P] [--cli C] --json`. A preset gig refuses
// (exit 1: stale or unknown) is retried once without it, so gig's own chain
// decides and a stale name still spawns. Any other failure ends resolution.
// usedPreset is the --preset value of the call that answered ("" after the
// retry), so a launch through gig repeats exactly the lookup that succeeded.
func resolveGig(parent context.Context, repoRoot, role, preset, cli string) (res gigResult, usedPreset string, ok bool) {
	if preset = whoPreset(parent, repoRoot, preset); preset != "" {
		out, err := runGig(parent, repoRoot, whoArgs(role, preset, cli)...)
		if res, ok := parseGigWho(out, err); ok {
			return res, preset, true
		}
		var exitErr *gigsettings.ExitError
		if !errors.As(err, &exitErr) {
			return gigResult{}, "", false
		}
		slog.Warn("gig refused the agent preset; resolving without it", "preset", preset, "role", role)
	}
	out, err := runGig(parent, repoRoot, whoArgs(role, "", cli)...)
	res, ok = parseGigWho(out, err)
	return res, "", ok
}

// gigRunArgv is the headless launch through gig: `gig run <role> [--preset P]`.
// gig reads the prompt from stdin and owns everything between it and the
// agent — env references, prompt delivery, signal forwarding, exit status.
func gigRunArgv(role, preset string) []string {
	argv := []string{gigBinary, "run", normalizeRole(role)}
	if preset != "" {
		argv = append(argv, "--preset", preset)
	}
	return argv
}

// gigStartArgv is the interactive launch through gig. Arguments appended after
// the separator reach the agent unchanged.
func gigStartArgv(role, preset, cli string) []string {
	argv := []string{gigBinary, "start", normalizeRole(role)}
	if preset != "" {
		argv = append(argv, "--preset", preset)
	}
	if cli != "" {
		argv = append(argv, "--cli", cli)
	}
	return append(argv, "--")
}

// ResolvedAgent is gig's answer for a role: the launcher shell command, the
// provider's skill-invocation prefix, and the provider executable's basename.
type ResolvedAgent struct {
	Launcher    string
	SkillPrefix string
	// Provider is the basename of the launcher's first argv element; a custom
	// definition may launch a shipped binary under its own name.
	Provider string
	// CLI is gig's resolved definition name (the `cli` field of `gig who
	// --json`). It is the identity for per-CLI facts such as skill directories.
	CLI string
}

// CLIName is gig's resolved CLI name, falling back to the provider basename for
// callers that construct a ResolvedAgent without a gig answer.
func (a ResolvedAgent) CLIName() string {
	if a.CLI != "" {
		return a.CLI
	}
	return a.Provider
}

// defaultResolvedAgent is the never-errors floor: the claude default launcher
// with the claude-syntax prefix.
var defaultResolvedAgent = ResolvedAgent{Launcher: DefaultLauncher, SkillPrefix: "/", Provider: "claude"}

// DefaultResolvedAgent returns the fallback launcher, skill prefix and provider.
func DefaultResolvedAgent() ResolvedAgent { return defaultResolvedAgent }

// ResolveLauncher is ResolveAgent's launcher alone.
func ResolveLauncher(parent context.Context, repoRoot, role, preset string) string {
	return ResolveAgent(parent, repoRoot, role, preset).Launcher
}

func resolveAgent(parent context.Context, repoRoot, role, preset, cli string) (ResolvedAgent, bool) {
	res, usedPreset, ok := resolveGig(parent, repoRoot, role, preset, cli)
	if !ok {
		return ResolvedAgent{}, false
	}
	return interactiveAgent(res, role, usedPreset, cli), true
}

func interactiveAgent(res gigResult, role, preset, cli string) ResolvedAgent {
	agent := ResolvedAgent{
		Launcher:    shellq.QuoteArgvBare(gigStartArgv(role, preset, cli)),
		SkillPrefix: res.SkillPrefix,
		Provider:    path.Base(res.Command.Start[0]),
		CLI:         res.CLI,
	}
	if agent.SkillPrefix == "" {
		agent.SkillPrefix = "/"
	}
	return agent
}

// ResolveAgent resolves the interactive launcher, provider and skill prefix for
// a gig role by running `gig who <role> [--preset P] --json` in repoRoot. The
// returned `gig start` command runs in the spawned pane, so gig derives the
// agent's session name from that pane's working directory. An empty role is
// `session`.
// Best-effort and never errors: gig missing, failing, timing out or answering
// malformed yields the Claude default launcher with the `/` prefix.
func ResolveAgent(parent context.Context, repoRoot, role, preset string) ResolvedAgent {
	agent, ok := resolveAgent(parent, repoRoot, role, preset, "")
	if !ok {
		return defaultResolvedAgent
	}
	return agent
}

// ResolveAgentOr resolves role, or fallback when gig reports the first role
// as unregistered. Older gig releases resolve an unknown role as a worker.
func ResolveAgentOr(parent context.Context, repoRoot, role, fallback, preset string) ResolvedAgent {
	res, usedPreset, ok := resolveGig(parent, repoRoot, role, preset, "")
	if !ok {
		return defaultResolvedAgent
	}
	if !res.Registered {
		slog.Warn("gig does not know the agent role; run gig update", "role", normalizeRole(role), "fallback", normalizeRole(fallback))
		return ResolveAgent(parent, repoRoot, fallback, usedPreset)
	}
	return interactiveAgent(res, role, usedPreset, "")
}

// ResolveHeadlessAgent resolves the non-interactive launcher for a gig role,
// meant to run as `sh -c '<launcher>'` with the prompt on stdin. When `gig who`
// answers with a headless form it is `gig run <role> [--preset P]`, carrying
// the preset that lookup accepted. Best-effort and never errors: gig
// unavailable, or a CLI that cannot run headless, returns
// DefaultHeadlessLauncher.
func ResolveHeadlessAgent(parent context.Context, repoRoot, role, preset string) string {
	res, usedPreset, ok := resolveGig(parent, repoRoot, role, preset, "")
	if !ok {
		return DefaultHeadlessLauncher
	}
	if !res.Can.Run || len(res.Command.Run) == 0 {
		slog.Warn("gig role has no headless launcher; using the default", "role", normalizeRole(role))
		return DefaultHeadlessLauncher
	}
	return shellq.QuoteArgvBare(gigRunArgv(role, usedPreset))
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

// GigPreset is a `gig preset ls --json` row used when picking an agent preset.
type GigPreset struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Source      string `json:"source"`
	Builtin     bool   `json:"builtin"`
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
