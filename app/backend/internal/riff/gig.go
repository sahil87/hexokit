package riff

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"path"
	"regexp"
	"sort"
	"strings"

	"hexokit/internal/gigfacts"
	"hexokit/internal/gigsettings"
	"hexokit/internal/shellq"
	"hexokit/internal/validate"
)

// gig is the only owner of which agent CLI, model and effort a role gets and of
// how it starts. rk asks it through its CLI and --json envelope; nothing here
// reads gig's files.
const (
	gigBinary  = "gig"
	GigTimeout = gigsettings.Timeout
	// GigSwitchTimeout bounds `gig switch --prepare --json`, which exports and
	// imports a chat (matching gigfacts.ChatExport's 15s timeout).
	GigSwitchTimeout = gigsettings.RefreshTimeout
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
	// StartPrompt is the raw start_prompt fact ("" when the start command
	// takes no opening prompt).
	StartPrompt string `json:"start_prompt"`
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
// decides and a stale name still spawns. Any other failure ends resolution
// with an error naming the role. usedPreset is the --preset value of the
// call that answered ("" after the retry), so a launch through gig repeats
// exactly the lookup that succeeded.
func resolveGig(parent context.Context, repoRoot, role, preset, cli string) (res gigResult, usedPreset string, err error) {
	if preset = whoPreset(parent, repoRoot, preset); preset != "" {
		out, gerr := runGig(parent, repoRoot, whoArgs(role, preset, cli)...)
		if res, ok := parseGigWho(out, gerr); ok {
			return res, preset, nil
		}
		// Only gig REFUSING the preset (exit 1) earns the retry; a usage
		// error (exit 2) or any other failure is gig rejecting our argv, and
		// retrying would silently drop the requested preset.
		var exitErr *gigsettings.ExitError
		if !errors.As(gerr, &exitErr) || exitErr.Code != 1 {
			return gigResult{}, "", resolutionError(role, gerr)
		}
		slog.Warn("gig refused the agent preset; resolving without it", "preset", preset, "role", role)
	}
	out, gerr := runGig(parent, repoRoot, whoArgs(role, "", cli)...)
	res, ok := parseGigWho(out, gerr)
	if !ok {
		return gigResult{}, "", resolutionError(role, gerr)
	}
	return res, "", nil
}

// resolutionError renders a launcher-resolution failure: the role, and what
// gig said (or that its answer was unreadable). A missing gig is the shared
// gig-required error instead — the install hint, never a fallback launcher.
func resolutionError(role string, err error) error {
	if errors.Is(err, ErrGigMissing) {
		return gigMissingErr()
	}
	if err == nil {
		return fmt.Errorf("resolve the %s agent: unreadable answer", normalizeRole(role))
	}
	return fmt.Errorf("resolve the %s agent: %w", normalizeRole(role), err)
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

// ChatMode selects what a chat spawn reopens: continue the same conversation
// id, branch it into a fresh one, or switch/transfer it to a target preset or
// CLI via `gig switch --prepare --json`.
type ChatMode string

// The chat modes.
const (
	ChatResume ChatMode = "resume"
	ChatFork   ChatMode = "fork"
	ChatSwitch ChatMode = "switch"
)

// ParseChatMode decodes a chat-mode value (the API and cron wiring pass
// strings); anything outside the closed set is an error naming them.
func ParseChatMode(raw string) (ChatMode, error) {
	//exhaustive:enforce
	switch ChatMode(raw) {
	case ChatResume, ChatFork, ChatSwitch:
		return ChatMode(raw), nil
	}
	return "", fmt.Errorf("unknown chat mode %q (known: %s, %s, %s)", raw, ChatResume, ChatFork, ChatSwitch)
}

// flag is the gig who/start spelling of the mode (resume/fork only).
func (m ChatMode) flag() string { return "--" + string(m) }

// TransferMode identifies how a forked or switched conversation was carried to
// the target agent.
type TransferMode string

// TransferMode values.
const (
	TransferModeFork      TransferMode = "fork"
	TransferModeNative    TransferMode = "native"
	TransferModeCanonical TransferMode = "canonical"
	TransferModePrompt    TransferMode = "prompt"
)

// ParseTransferMode decodes a transfer-mode string; anything outside the closed
// set is an error naming the valid values.
func ParseTransferMode(raw string) (TransferMode, error) {
	//exhaustive:enforce
	switch TransferMode(raw) {
	case TransferModeFork, TransferModeNative, TransferModeCanonical, TransferModePrompt:
		return TransferMode(raw), nil
	}
	return "", fmt.Errorf("unknown transfer mode %q (known: %s, %s, %s, %s)", raw, TransferModeFork, TransferModeNative, TransferModeCanonical, TransferModePrompt)
}

// PreparedChatSwitch holds the decoded schema-1 result of
// `gig switch <ref> (--preset <p> | --cli <c>) --cwd <dir> --prepare --json`.
type PreparedChatSwitch struct {
	Mode        TransferMode      // native | canonical | prompt
	ExportID    string            // stored export id (e.g. 261215-k8m2p4)
	CLI         string            // resolved target CLI name
	Model       string            // resolved target model
	Effort      string            // resolved target effort
	Chat        string            // target <cli>:<uuid> in native/canonical modes; "" in prompt mode
	Path        string            // target session file or transcript.md path
	Cwd         string            // resolved target working directory
	Argv        []string          // launch argv built by gig switch --prepare
	Env         map[string]string // extra environment entries for the target launch
	StartPrompt StartPrompt       // parsed via ParseStartPrompt
	Prompt      string            // handoff prompt text in prompt mode ("" otherwise)
}

var switchEnvKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// PrepareChatSwitch validates inputs, invokes `gig switch <chatRef> --prepare --json`
// in repoRoot with GigSwitchTimeout (TMUX/TMUX_PANE stripped), and returns the
// decoded launch plan.
func PrepareChatSwitch(ctx context.Context, repoRoot, chatRef, agentPreset, fallbackCLI, targetDir string) (*PreparedChatSwitch, error) {
	if !gigfacts.ValidChatRef(chatRef) {
		return nil, ValidationErr("xk riff: malformed chat reference %q", chatRef)
	}
	if strings.TrimSpace(targetDir) == "" {
		return nil, ValidationErr("xk riff: target directory is empty")
	}
	var resolvedPreset string
	if agentPreset != "" {
		if msg := validate.ValidateAgentPresetName(agentPreset); msg != "" {
			return nil, ValidationErr("xk riff: %s", msg)
		}
		resolvedPreset = whoPreset(ctx, repoRoot, agentPreset)
	}
	if resolvedPreset == "" {
		if fallbackCLI == "" {
			return nil, ValidationErr("xk riff: switch requires an agent preset or target CLI")
		}
		if msg := validate.ValidateIdentifier(fallbackCLI, "CLI name"); msg != "" {
			return nil, ValidationErr("xk riff: %s", msg)
		}
	}

	args := []string{"switch", chatRef}
	if resolvedPreset != "" {
		args = append(args, "--preset", resolvedPreset)
	} else {
		args = append(args, "--cli", fallbackCLI)
	}
	args = append(args, "--cwd", targetDir, "--prepare", "--json")

	out, err := gigsettings.Exec(ctx, gigsettings.Call{
		Dir:     repoRoot,
		Timeout: GigSwitchTimeout,
		Args:    args,
	})
	if err != nil {
		if errors.Is(err, ErrGigMissing) {
			return nil, gigMissingErr()
		}
		var exitErr *gigsettings.ExitError
		if errors.As(err, &exitErr) {
			if msg, ok := switchEnvelopeError(exitErr.Stdout); ok && (exitErr.Code == 1 || exitErr.Code == 2) {
				return nil, ValidationErr("xk riff: gig switch refused: %s", msg)
			}
			if exitErr.Code == 2 {
				return nil, ValidationErr("xk riff: gig switch refused: %v", exitErr)
			}
		}
		return nil, SubprocessErr("xk riff: gig switch failed: %v", err)
	}

	var doc struct {
		Schema int                        `json:"schema"`
		Error  *gigsettings.EnvelopeError `json:"error"`
		Result *struct {
			Mode        string            `json:"mode"`
			ExportID    string            `json:"export_id"`
			CLI         string            `json:"cli"`
			Model       string            `json:"model"`
			Effort      string            `json:"effort"`
			Chat        string            `json:"chat"`
			Path        string            `json:"path"`
			Cwd         string            `json:"cwd"`
			Argv        []string          `json:"argv"`
			Env         map[string]string `json:"env"`
			StartPrompt string            `json:"start_prompt"`
			Prompt      string            `json:"prompt"`
		} `json:"result"`
	}
	if jerr := json.Unmarshal(out.Stdout, &doc); jerr != nil {
		return nil, SubprocessErr("xk riff: gig switch: unreadable output: %v", jerr)
	}
	if doc.Schema != gigSchema {
		return nil, SubprocessErr("xk riff: gig switch: unsupported schema %d", doc.Schema)
	}
	if doc.Error != nil {
		return nil, ValidationErr("xk riff: gig switch refused: %s", doc.Error.Message)
	}
	if doc.Result == nil {
		return nil, SubprocessErr("xk riff: gig switch: missing result")
	}
	mode, merr := ParseTransferMode(doc.Result.Mode)
	if merr != nil || mode == TransferModeFork {
		return nil, SubprocessErr("xk riff: gig switch: invalid transfer mode %q", doc.Result.Mode)
	}
	if len(doc.Result.Argv) == 0 {
		return nil, SubprocessErr("xk riff: gig switch: empty argv")
	}
	for k := range doc.Result.Env {
		if !switchEnvKeyRe.MatchString(k) {
			return nil, SubprocessErr("xk riff: gig switch: invalid env key %q", k)
		}
	}
	return &PreparedChatSwitch{
		Mode:        mode,
		ExportID:    doc.Result.ExportID,
		CLI:         doc.Result.CLI,
		Model:       doc.Result.Model,
		Effort:      doc.Result.Effort,
		Chat:        doc.Result.Chat,
		Path:        doc.Result.Path,
		Cwd:         doc.Result.Cwd,
		Argv:        doc.Result.Argv,
		Env:         doc.Result.Env,
		StartPrompt: ParseStartPrompt(doc.Result.StartPrompt),
		Prompt:      doc.Result.Prompt,
	}, nil
}

// switchEnvelopeError extracts error.message from a schema-1 gig error envelope.
func switchEnvelopeError(stdout []byte) (string, bool) {
	var env gigsettings.Envelope
	if json.Unmarshal(stdout, &env) != nil || env.Schema != gigSchema || env.Error == nil || env.Error.Message == "" {
		return "", false
	}
	return env.Error.Message, true
}

// switchLauncher composes a safe POSIX shell command for a prepared switch
// argv and optional environment map using shellq.QuoteArgv (Constitution I).
func switchLauncher(argv []string, env map[string]string) (string, error) {
	if len(argv) == 0 {
		return "", SubprocessErr("xk riff: empty switch argv")
	}
	for k := range env {
		if !switchEnvKeyRe.MatchString(k) {
			return "", SubprocessErr("xk riff: invalid env key %q", k)
		}
	}
	if len(env) == 0 {
		return shellq.QuoteArgv(argv), nil
	}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	cmdArgv := make([]string, 0, 1+len(keys)+len(argv))
	cmdArgv = append(cmdArgv, "env")
	for _, k := range keys {
		cmdArgv = append(cmdArgv, k+"="+env[k])
	}
	cmdArgv = append(cmdArgv, argv...)
	return shellq.QuoteArgv(cmdArgv), nil
}

// StartPrompt is how a start command takes an opening prompt, from gig's
// start_prompt fact: the empty value StartPromptNone (no prompt — the task is
// typed post-boot), StartPromptArgument (a positional), or a flag value
// carrying the flag itself (e.g. "--prompt-interactive", gig's
// "flag:<name>"). Values enter through ParseStartPrompt; the composition
// treats the flag spelling as its own form.
type StartPrompt string

const (
	// StartPromptNone is a start command that takes no opening prompt.
	StartPromptNone StartPrompt = ""
	// StartPromptArgument is a start command that takes the opening prompt as
	// a positional argument.
	StartPromptArgument StartPrompt = "argument"
)

// startPromptFlagRe bounds a flag name gig may report — anything else parses
// as none, so no unvalidated fragment reaches a composed shell string.
var startPromptFlagRe = regexp.MustCompile(`^--?[A-Za-z0-9][A-Za-z0-9-]*$`)

// ParseStartPrompt decodes gig's start_prompt fact: "" is none, "argument"
// the positional form, "flag:<name>" the flag form (a name failing the flag
// grammar parses as none). Any other value — a newer gig spelling — also
// parses as none, the conservative delivery.
func ParseStartPrompt(raw string) StartPrompt {
	switch raw {
	case string(StartPromptNone), string(StartPromptArgument):
		return StartPrompt(raw)
	}
	if name, ok := strings.CutPrefix(raw, "flag:"); ok && startPromptFlagRe.MatchString(name) {
		return StartPrompt(name)
	}
	return StartPromptNone
}

// IsFlag reports whether the start command takes the opening prompt behind a
// flag (the value IS the flag spelling).
func (p StartPrompt) IsFlag() bool { return strings.HasPrefix(string(p), "-") }

// TakesOpeningPrompt reports whether a start command accepts an opening
// prompt at all — a positional, or one behind a flag. It is the form the
// launch argv can carry, so the task-delivery mode and rk tutorial's kickoff
// share it.
func (p StartPrompt) TakesOpeningPrompt() bool {
	return p == StartPromptArgument || p.IsFlag()
}

// gigRequiredError is the one error every gig-missing path returns: the
// install hint as the message (gigfacts owns the sentence), wrapping
// ErrGigMissing so callers can errors.Is. The CLI prints it and exits 1
// (execute()'s generic class); the API maps it to a 500 through
// riffStatusForError — never a silent fallback launcher.
type gigRequiredError struct{}

func (*gigRequiredError) Error() string { return gigfacts.InstallHint("starting an agent") }
func (*gigRequiredError) Unwrap() error { return ErrGigMissing }

// gigMissingErr returns the shared gig-required error.
func gigMissingErr() error { return &gigRequiredError{} }

// whoChatArgs is the chat preflight: `gig who session --resume|--fork <chat>
// --json`. No preset is passed — the chat's CLI selects the agent (gig's
// contract: a role that resolves to another CLI still resumes the chat's
// CLI), so a preset-ladder answer could disagree with the conversation.
func whoChatArgs(mode ChatMode, chat string) []string {
	return []string{"who", normalizeRole(DefaultRole), mode.flag(), chat, "--json"}
}

// gigStartChatArgv is the chat launch through gig: `gig start session
// --resume|--fork <chat> --`. The reference is bare-safe after the floor
// (gigfacts.ValidChatRef — the composition never quotes it), and the trailing
// `--` keeps the task/skill positional working.
func gigStartChatArgv(mode ChatMode, chat string) []string {
	return []string{gigBinary, "start", normalizeRole(DefaultRole), mode.flag(), chat, "--"}
}

// resolveChatAgent resolves a chat spawn's agent: one `gig who` answer for
// the chat itself, carrying the skill prefix, the provider (command.start's
// basename) and gig's CLI name, with the launcher set to the matching
// `gig start` form. gig refusing the reference — exit 1 (the CLI lacks the
// capability) or exit 2 (a bad id, an unknown CLI) — is a ValidationErr
// carrying gig's message, before anything is created; a missing gig is the
// gig-required error; anything else is a subprocess failure.
func resolveChatAgent(ctx context.Context, repoRoot, chat string, mode ChatMode) (ResolvedAgent, error) {
	out, err := runGig(ctx, repoRoot, whoChatArgs(mode, chat)...)
	if err != nil {
		var exitErr *gigsettings.ExitError
		if errors.As(err, &exitErr) && (exitErr.Code == 1 || exitErr.Code == 2) {
			return ResolvedAgent{}, ValidationErr("xk riff: gig refused the chat: %v", exitErr)
		}
		if errors.Is(err, ErrGigMissing) {
			return ResolvedAgent{}, gigMissingErr()
		}
		return ResolvedAgent{}, SubprocessErr("xk riff: resolve the chat: %v", err)
	}
	res, ok := parseGigWho(out, nil)
	if !ok {
		return ResolvedAgent{}, SubprocessErr("xk riff: gig who %s %s: unreadable answer", mode.flag(), chat)
	}
	return agentFromAnswer(res, gigStartChatArgv(mode, chat)), nil
}

// ResolvedAgent is gig's answer for a role: the launcher shell command, the
// provider's skill-invocation prefix, the provider executable's basename, and
// how the start command takes an opening prompt.
type ResolvedAgent struct {
	Launcher    string
	SkillPrefix string
	// StartPrompt is the start command's opening-prompt form (gig's
	// start_prompt fact) — the task-delivery mode's input.
	StartPrompt StartPrompt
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

// ResolveLauncher is ResolveAgent's launcher alone.
func ResolveLauncher(parent context.Context, repoRoot, role, preset string) (string, error) {
	agent, err := ResolveAgent(parent, repoRoot, role, preset)
	if err != nil {
		return "", err
	}
	return agent.Launcher, nil
}

func resolveAgent(parent context.Context, repoRoot, role, preset, cli string) (ResolvedAgent, error) {
	res, usedPreset, err := resolveGig(parent, repoRoot, role, preset, cli)
	if err != nil {
		return ResolvedAgent{}, err
	}
	return interactiveAgent(res, role, usedPreset, cli), nil
}

func interactiveAgent(res gigResult, role, preset, cli string) ResolvedAgent {
	return agentFromAnswer(res, gigStartArgv(role, preset, cli))
}

// agentFromAnswer is the ONE conversion of a `gig who` answer into a
// ResolvedAgent — the launcher composed from argv, the prefix (defaulting
// "/"), the parsed start prompt, the provider executable's basename and gig's
// CLI name. Role launches and chat launches differ only in the argv.
func agentFromAnswer(res gigResult, argv []string) ResolvedAgent {
	agent := ResolvedAgent{
		Launcher:    shellq.QuoteArgvBare(argv),
		SkillPrefix: res.SkillPrefix,
		StartPrompt: ParseStartPrompt(res.StartPrompt),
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
// `session`. gig is required: a missing gig (the install hint wrapping
// ErrGigMissing), a failed, timed-out or unreadable answer is an error —
// never a silent fallback launcher.
func ResolveAgent(parent context.Context, repoRoot, role, preset string) (ResolvedAgent, error) {
	return resolveAgent(parent, repoRoot, role, preset, "")
}

// ResolveAgentOr resolves role, or fallback when gig reports the first role
// as unregistered. Older gig releases resolve an unknown role as a worker.
// The error taxonomy is ResolveAgent's.
func ResolveAgentOr(parent context.Context, repoRoot, role, fallback, preset string) (ResolvedAgent, error) {
	res, usedPreset, err := resolveGig(parent, repoRoot, role, preset, "")
	if err != nil {
		return ResolvedAgent{}, err
	}
	if !res.Registered {
		slog.Warn("gig does not know the agent role; run gig update", "role", normalizeRole(role), "fallback", normalizeRole(fallback))
		return ResolveAgent(parent, repoRoot, fallback, usedPreset)
	}
	return interactiveAgent(res, role, usedPreset, ""), nil
}

// ResolveHeadlessAgent resolves the non-interactive launcher for a gig role,
// meant to run as `sh -c '<launcher>'` with the prompt on stdin. When `gig who`
// answers with a headless form it is `gig run <role> [--preset P]`, carrying
// the preset that lookup accepted. A CLI with no headless form (can.run false
// or no command.run) is an error naming the role — no default launcher floor.
func ResolveHeadlessAgent(parent context.Context, repoRoot, role, preset string) (string, error) {
	res, usedPreset, err := resolveGig(parent, repoRoot, role, preset, "")
	if err != nil {
		return "", err
	}
	if !res.Can.Run || len(res.Command.Run) == 0 {
		return "", fmt.Errorf("the %s role's CLI has no headless form", normalizeRole(role))
	}
	return shellq.QuoteArgvBare(gigRunArgv(role, usedPreset)), nil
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
