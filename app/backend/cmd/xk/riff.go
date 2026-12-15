package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"hexokit/internal/config"
	"hexokit/internal/daemon"
	"hexokit/internal/riff"
	"hexokit/internal/settings"
	"hexokit/internal/tmux"
	"hexokit/internal/validate"

	"github.com/spf13/cobra"
)

// The spawn engine lives in internal/riff (extracted by 260713-sbk1). This file
// is the CLI FRONTEND: it parses flags, checks CLI-only preconditions ($TMUX
// set, wt on PATH, inside a git repo), derives the repo root from --repo or the
// process cwd, resolves the effective spec + launcher via the engine's exported
// helpers, and hands off to riff.Run with an EMPTY server label (target the
// user's current tmux server via the restored $TMUX). The engine owns the
// wt+tmux spawn mechanics, fan-out, and rollback.

var (
	// riffPaneSpecs is the shared ordered list of pane specs accumulated from
	// argv-order occurrences of --skill and --cmd. Both flags append into this
	// same slice via the paneFlag.target binding, so interleaved uses produce
	// the correct pane order.
	riffPaneSpecs []riff.PaneSpec

	riffLayoutFlag          string
	riffCountFlag           int
	riffRiffPresetFlag      string
	riffAgentPresetFlag     string
	riffListRiffPresetsFlag bool
	riffServerFlag          string
	riffSessionFlag         string
	riffRepoFlag            string
	riffJSONFlag            bool

	// Deprecated spellings (--preset, --list-presets) bind their own variables
	// so a conflict with the new flag is detectable; mergeLegacyRiffPresetFlags
	// folds them into the variables above right after the flag parse.
	riffLegacyPresetFlag      string
	riffLegacyListPresetsFlag bool
)

// riffWindowReceipt is one spawned window in the --json receipt — the engine's
// SpawnReceipt rendered with the receipt's key names (id/panes/worktree).
type riffWindowReceipt struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Server   string   `json:"server"`
	Panes    []string `json:"panes"`
	Worktree string   `json:"worktree"`
	Branch   string   `json:"branch"`
	URL      string   `json:"url"`
}

var riffCmd = &cobra.Command{
	Use:   "riff [riff-preset] [--skill <skill>...] [--cmd <cmd>...] [--layout <name>] [--count <N>] [--riff-preset <name>] [--agent-preset <name>] [--list-riff-presets] [-- <wt-flags>...]",
	Short: "Create a worktree, tmux window, and Claude Code session",
	Long: `Create a git worktree via wt, open a new tmux window in it, and launch
a Claude Code session with a skill or slash-command. Supports multi-pane
windows via repeatable --skill and --cmd flags, named layouts, riff presets
from HexoKit's riff_presets, and parallel spawning across N worktrees via --count.

Prerequisites:
  - You must be inside a tmux session ($TMUX set).
  - You must be inside a git repository (or pass --repo <path>).
  - 'wt' must be on your PATH (https://github.com/sahil87/wt).
  - 'gig' on PATH is required for panes that launch an agent (--skill panes
    and riff presets): it resolves the launcher, and when it is missing the
    command stops with an install hint before anything is created. There is
    no built-in fallback launcher. A command-only riff (--cmd panes only)
    launches shell commands and works without gig.

Flags before -- are parsed by HexoKit; flags after -- are forwarded verbatim to
wt create (e.g., --name, --base, --reuse). Run 'wt create --help' to
see the available passthrough flags.

Pane array model:
  --skill and --cmd are repeatable. Each occurrence adds one pane; argv order
  (left to right) becomes pane order (pane 0, 1, 2, …). Both flags may be
  interleaved. Bare --skill (no value) launches a blank Claude session; bare
  --cmd drops into $SHELL (fallback /bin/sh).

Launcher resolution:
  The launcher is resolved by running 'gig who session --json', which names
  the agent CLI, model and effort gig assigns the session role (command,
  skill prefix and opening-prompt form). gig is required: a missing or
  unreadable answer stops the command with its message before any pane is
  created — there is no built-in fallback launcher.

Agent presets:
  --agent-preset <name> picks the gig preset (or 'none' for gig's built-in
  default) the new window's agent resolves under, and records it on the new
  tab as its own preset (@rk_win_agent_preset), so a later 'gig' lookup in
  that tab follows it. Without the flag the current session's
  @rk_ses_agent_preset applies, then the server's @rk_srv_agent_preset, then
  gig's own configuration; an inherited name is not recorded on the tab. An
  unknown name exits 2 before anything is created.

Riff presets:
  Named invocations like 'xk riff incognito' or 'xk riff
  --riff-preset incognito' resolve against HexoKit's riff_presets: three
  built-ins ship with the binary (discuss → /fab-discuss, incognito →
  /fab-incognito, blank → a bare agent), and user entries under riff_presets in
  ~/.config/hexokit/config.yaml add to them — a name matching a built-in
  overrides it. Each riff preset is exactly one skill pane. CLI --skill/--cmd
  flags replace the riff preset's pane entirely. Run 'xk riff
  --list-riff-presets' to see the merged list.

Count:
  --count N (short -N) creates N worktree/window pairs in parallel, each with
  the same pane shape. Worktree names come from wt's random adjective-noun
  generator. On any failure, successful worktrees and windows are rolled back
  before returning a non-zero exit.

Examples:
  xk riff                                           # default: 1 pane, /fab-discuss
  xk riff --skill /review                           # single-pane with specific skill
  xk riff --skill /fab-fff --cmd "just dev"         # 2 panes (even-horizontal by default)
  xk riff --cmd --skill /fab --cmd htop --skill     # 4 interleaved panes (auto-tiled)
  xk riff --skill /a --cmd x --cmd y --layout main-vertical
  xk riff incognito                                 # invoke the 'incognito' built-in riff preset
  xk riff --riff-preset blank                       # named-flag riff preset
  xk riff discuss --count 3                         # 3 parallel discuss workspaces (also: -N 3)
  xk riff -- --name pacing-canyon                   # name the worktree

Exit codes:
  0  success
  1  precondition failure ($TMUX unset, wt not found, not in a git repository)
  2  validation/usage error (unknown layout, invalid --count, unknown/conflicting riff preset, bad flag)
  3  subprocess failure (wt or tmux non-zero, output parse failure, timeout)`,
	// Interspersed=false so the "--" separator terminates cobra's flag parsing
	// and the remainder lands in args[] for passthrough to `wt create`.
	//
	// DisableFlagParsing=true lets us pre-process argv (rewriting `--skill V`
	// to `--skill=V` so pflag's NoOptDefVal + Set path handles both bare
	// and with-value forms uniformly) before handing the cleaned argv to
	// pflag.Parse. See pane_spec.go for the motivation.
	DisableFlagParsing: true,
	RunE:               runRiffWithExitCode,
}

// skillPaneFlag / cmdPaneFlag are the two pflag.Value instances bound to
// --skill and --cmd. Both append into the shared riffPaneSpecs slice so
// argv-order is preserved across interleaved occurrences.
var (
	skillPaneFlag = &paneFlag{kind: riff.PaneKindSkill, target: &riffPaneSpecs}
	cmdPaneFlag   = &paneFlag{kind: riff.PaneKindCmd, target: &riffPaneSpecs}
)

func init() {
	// Interspersed=true (pflag default) so flags may appear before OR after
	// the positional preset token (e.g., `rk riff discuss --count 3`). The
	// `--` separator still terminates parsing so wt passthrough works.
	riffCmd.Flags().SetInterspersed(true)

	// --skill and --cmd are repeatable pane flags. NoOptDefVal is set to the
	// bare sentinel so pflag accepts bare usage; space-form with a value is
	// handled by rewritePaneSpaceForm which rewrites argv to equals-form.
	riffCmd.Flags().Var(skillPaneFlag, "skill", "Claude Code skill/slash-command for a pane (repeatable; bare form launches a blank Claude session)")
	riffCmd.Flags().Lookup("skill").NoOptDefVal = paneBareSentinel
	riffCmd.Flags().Var(cmdPaneFlag, "cmd", "Shell command for a pane (repeatable; bare form drops into $SHELL)")
	riffCmd.Flags().Lookup("cmd").NoOptDefVal = paneBareSentinel

	riffCmd.Flags().StringVar(&riffLayoutFlag, "layout", "auto", layoutFlagUsage())
	riffCmd.Flags().IntVarP(&riffCountFlag, "count", "N", 1, "Spawn N worktree/window pairs in parallel (N >= 1)")
	riffCmd.Flags().StringVar(&riffRiffPresetFlag, "riff-preset", "", "Named riff preset from HexoKit's riff_presets (built-ins: discuss, incognito, blank)")
	riffCmd.Flags().StringVar(&riffAgentPresetFlag, "agent-preset", "", "Agent preset for this spawn (a gig preset name, or 'none'); recorded on the new tab; default: the session's, then the server's agent preset")
	riffCmd.Flags().BoolVar(&riffListRiffPresetsFlag, "list-riff-presets", false, "List defined riff presets and exit")
	riffCmd.Flags().StringVar(&riffLegacyPresetFlag, "preset", "", "Deprecated spelling of --riff-preset")
	riffCmd.Flags().BoolVar(&riffLegacyListPresetsFlag, "list-presets", false, "Deprecated spelling of --list-riff-presets")
	// MarkDeprecated also hides the flag from help; pflag prints the notice to
	// the flag set's output, which runRiffWithExitCode points at stderr.
	_ = riffCmd.Flags().MarkDeprecated("preset", "use --riff-preset")
	_ = riffCmd.Flags().MarkDeprecated("list-presets", "use --list-riff-presets")
	riffCmd.Flags().StringVarP(&riffServerFlag, "server", "L", "", "Address the named tmux server (no $TMUX required; with --session unset and no $TMUX the window lands in the server's current session)")
	riffCmd.Flags().StringVar(&riffSessionFlag, "session", "", "Session the window is created in (=S exact form, e.g. --session =work)")
	riffCmd.Flags().StringVar(&riffRepoFlag, "repo", "", "Repo to spawn from (absolute or cwd-relative; must be the git toplevel; default: the process cwd's repo)")
	riffCmd.Flags().BoolVar(&riffJSONFlag, "json", false, "Emit the machine-readable envelope (exactly one JSON document on stdout)")

	riffCmd.Args = cobra.ArbitraryArgs
	cobra.OnInitialize() // no-op but retains ordering explicitly
}

// runRiffWithExitCode is the cobra RunE. Because the command sets
// DisableFlagParsing=true (so we can pre-process --skill/--cmd space-form),
// we manually call Flags().Parse on the rewritten argv. --help / -h are
// handled explicitly since cobra's own help path is bypassed.
//
// A manual flag-parse failure is returned as a usageError (CLI-local
// *exitCodeError, exit 2) so cobra's own error path prints `Error: <msg>` and
// the central execute() seam owns the exit code. On a successful parse it
// delegates to runRiff and inspects the returned error: a *riff.ExitCodeError is
// printed to stderr and os.Exited with its Code (the riff engine's own 1/2/3
// classes); any other error is returned to main.execute() as a generic exit-1
// error.
func runRiffWithExitCode(cmd *cobra.Command, args []string) error {
	// Reset accumulator + flag vars so repeated cobra.Execute() calls (tests)
	// start fresh.
	riffPaneSpecs = nil
	riffLayoutFlag = "auto"
	riffCountFlag = 1
	riffRiffPresetFlag = ""
	riffAgentPresetFlag = ""
	riffListRiffPresetsFlag = false
	riffLegacyPresetFlag = ""
	riffLegacyListPresetsFlag = false
	riffServerFlag = ""
	riffSessionFlag = ""
	riffRepoFlag = ""
	riffJSONFlag = false

	rewritten := rewritePaneSpaceForm(args)

	// pflag's Parse drops the "--" separator from Args(), so the boundary must
	// be captured here: only the head is flag-parsed and preset-resolved; the
	// tail forwards to `wt create` verbatim — a preset-named token after "--"
	// (`rk riff -- discuss`) is a wt argument, never the positional preset.
	riffArgv, wtArgv := splitAtSeparator(rewritten)

	for _, tok := range rewritten {
		if tok == "-h" || tok == "--help" {
			return cmd.Help()
		}
		if tok == "--" {
			break
		}
	}

	// A manual flag-parse failure (e.g. `riff --nope`) is a usage error.
	// DisableFlagParsing means the root SetFlagErrorFunc never sees this parse
	// error, so we tag it usage-class locally with usageError (the CLI-local
	// *exitCodeError, exit 2) and RETURN it — this lets cobra's own error path
	// print `Error: unknown flag: --nope` exactly as the pre-DisableFlagParsing
	// binary did (usageError preserves the message verbatim), and the central
	// execute() seam classifies the carried code to exit 2. A riff-engine error
	// (*riff.ExitCodeError, from runRiff) is still printed here and os.Exited with
	// its own class code (1/2/3) — that path owns its bare-message stderr and is
	// unchanged.
	cmd.Flags().SetOutput(cmd.ErrOrStderr())
	cmd.InheritedFlags()
	if parseErr := cmd.Flags().Parse(riffArgv); parseErr != nil {
		return usageError(parseErr)
	}
	if cmd.Flags().Changed(hostFlagName) {
		return dispatchHost(cmd, cmd.Flags().Args())
	}
	if mergeErr := mergeLegacyRiffPresetFlags(); mergeErr != nil {
		return usageError(mergeErr)
	}
	err := runRiff(cmd, cmd.Flags().Args(), wtArgv)
	if err == nil {
		return nil
	}
	var ece *riff.ExitCodeError
	if errors.As(err, &ece) {
		// Under --json the error envelope is written first — no outer wrapper
		// runs after an os.Exit (usage ⇔ ExitValidation, else operational).
		if riffJSONFlag {
			code := envelopeCodeOperational
			if ece.Code == riff.ExitValidation {
				code = envelopeCodeUsage
			}
			newSink(cmd).JSONError(envelopeError{Code: code, Message: ece.Msg})
		}
		fmt.Fprintln(cmd.ErrOrStderr(), ece.Msg)
		exitRecorded(err, ece.Code)
	}
	return err
}

// mergeLegacyRiffPresetFlags folds the deprecated --preset / --list-presets
// values into the --riff-preset / --list-riff-presets variables. Two different
// non-empty values are a usage error; equal values are accepted.
func mergeLegacyRiffPresetFlags() error {
	if riffLegacyPresetFlag != "" {
		if riffRiffPresetFlag != "" && riffRiffPresetFlag != riffLegacyPresetFlag {
			return fmt.Errorf("--preset %q and --riff-preset %q disagree (--preset is deprecated; use --riff-preset)", riffLegacyPresetFlag, riffRiffPresetFlag)
		}
		riffRiffPresetFlag = riffLegacyPresetFlag
	}
	riffListRiffPresetsFlag = riffListRiffPresetsFlag || riffLegacyListPresetsFlag
	return nil
}

// runRiff orchestrates the CLI flow:
//  0. Targeting flags (-L/--session/--repo) — pure validation, no subprocess
//  1. --list-riff-presets short-circuit (before any other work — never side-effects)
//  2. Preconditions ($TMUX set unless -L names the server, wt on PATH, repo root resolved)
//  3. Signal wrap on root context
//  4. Layout / count / riff-preset-conflict validation (fail-fast, no subprocess)
//  5. Riff-preset resolution (positional or --riff-preset; args are pre-"--" only)
//  6. Effective spec assembly (engine helper; wtArgs forward to wt create)
//  7. Agent resolution (only when the spec launches an agent — a command-only
//     riff works without gig) + gig facts for delivery
//  8. Dispatch to riff.Run (engine owns count==1 direct spawn + count≥2 fan-out)
func runRiff(cmd *cobra.Command, args, wtArgs []string) error {
	// Step 0: targeting flags. --repo must name a git toplevel (it replaces the
	// process-cwd derivation for wt create and launcher resolution — the MCP
	// executor's cwd is not the repo); --session takes the =S exact form; -L is
	// a validated server name.
	repoRoot, err := riffRepoRoot()
	if err != nil {
		return err
	}
	if riffServerFlag != "" {
		if msg := validate.ValidateServerName(riffServerFlag); msg != "" {
			return usageError(fmt.Errorf("invalid --server value: %s", msg))
		}
	}
	session := ""
	if riffSessionFlag != "" {
		if !strings.HasPrefix(riffSessionFlag, "=") {
			return usageError(fmt.Errorf("--session takes the =S exact form (got %q)", riffSessionFlag))
		}
		name := riffSessionFlag[1:]
		if msg := validate.ValidateName(name, "Session name"); msg != "" {
			return usageError(fmt.Errorf("--session: %s", msg))
		}
		session = name
	}

	if riffAgentPresetFlag != "" {
		if msg := validate.ValidateAgentPresetName(riffAgentPresetFlag); msg != "" {
			return usageError(fmt.Errorf("--agent-preset: %s", msg))
		}
	}

	// Step 1: --list-riff-presets is a pure read + print. Must short-circuit
	// BEFORE preconditions — a user outside tmux should still be able to list
	// riff presets.
	if riffListRiffPresetsFlag {
		return printRiffPresets(settings.LoadRiffPresets(), cmd.OutOrStdout())
	}

	// Refuse targeting rk-daemon before checking preconditions or touching
	// tmux/worktrees (covers both -L rk-daemon and implicit $TMUX).
	targetServer := riffServerFlag
	if targetServer == "" && tmux.OriginalTMUX != "" {
		targetServer = cliServerLabel(tmux.OriginalTMUX)
	}
	if targetServer == daemon.ServerSocket {
		return &riff.ExitCodeError{
			Code: riff.ExitPrecondition,
			Msg:  fmt.Sprintf("xk riff: %s is the system workspace — create or switch to a regular workspace", daemon.ServerSocket),
		}
	}

	// Step 2: preconditions (fast-fail order: $TMUX, wt, git repo). An explicit
	// -L waives the $TMUX check (the daemon-invocable form — every tmux call is
	// addressed with -L <name>).
	if err := checkPreconditions(riffServerFlag, repoRoot); err != nil {
		return err
	}

	// Step 3: signal wrap — Ctrl-C / SIGTERM cancel every subprocess below via
	// exec.CommandContext propagation.
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// With -L and no $TMUX there is no caller session to inherit: default to
	// the server's current session (the tab new rule) so the window lands
	// somewhere defined.
	if session == "" && riffServerFlag != "" && tmux.OriginalTMUX == "" {
		s, err := riffCurrentSessionFn(ctx, riffServerFlag)
		if err != nil {
			return fmt.Errorf("xk riff: resolve the current session of server %s: %w", riffServerFlag, err)
		}
		session = s
	}

	// Step 4a: count validation — must be ≥ 1.
	if riffCountFlag < 1 {
		return &riff.ExitCodeError{Code: riff.ExitValidation, Msg: fmt.Sprintf("xk riff: --count requires a positive integer (got %d)", riffCountFlag)}
	}

	// Step 4b: layout validation — resolve to canonical or error with full list.
	canonicalLayout, err := riff.ResolveLayout(riffLayoutFlag)
	if err != nil {
		return &riff.ExitCodeError{Code: riff.ExitValidation, Msg: err.Error()}
	}

	// Step 4c: an explicit --agent-preset must name a preset gig lists in this
	// repo (or "none") — checked before anything is created.
	if err := checkRiffAgentPreset(ctx, repoRoot); err != nil {
		return err
	}

	// Step 5: riff-preset resolution against run-kit's riff_presets (built-ins +
	// user) — not repo-scoped. Pure: no gig yet.
	available := settings.RiffPresetMap(settings.LoadRiffPresets())
	positional := ""
	if len(args) > 0 {
		positional = args[0]
	}
	preset, remaining, err := riff.ResolveActiveRiffPreset(args, positional, riffRiffPresetFlag, available)
	if err != nil {
		return &riff.ExitCodeError{Code: riff.ExitValidation, Msg: err.Error()}
	}

	// Step 6: effective spec (engine helper). cobra's Changed() tells us whether
	// --layout was explicitly set. The wt passthrough is the positionals left
	// after preset consumption plus the verbatim post-"--" tokens.
	layoutExplicit := cmd.Flags().Changed("layout")
	spec, err := riff.ResolveEffectiveSpec(riffPaneSpecs, layoutExplicit, canonicalLayout, riffCountFlag, preset, append(remaining, wtArgs...))
	if err != nil {
		return err
	}
	spec.AgentPreset = riffAgentPresetFlag
	// Empty server label → target the user's current tmux server via the
	// restored $TMUX (captured before internal/tmux's init() stripped it); an
	// explicit -L targets that server with the -L argv prefix.
	spec.Server = riffServerFlag
	spec.Session = session
	spec.RepoRoot = repoRoot
	spec.OriginalTMUX = tmux.OriginalTMUX

	// Step 7: agent metadata resolution — only a spawn that launches an agent
	// (a command-only riff, --cmd panes only, runs shell commands and works
	// without gig). The role is `session` — the per-role picker is a web-UI
	// affordance. The agent preset is resolved once — explicit pick, else the
	// current session's option, else the server's — and reaches gig as
	// --preset. gig is required: a missing gig or an unreadable answer fails
	// the spawn with its message before anything is created.
	if specLaunchesAgent(spec) {
		agentPreset := riffResolveAgentPresetFn(ctx, riffAgentPresetFlag, riffServerFlag, session, tmux.OriginalTMUX)
		agent, err := riff.ResolveAgent(ctx, repoRoot, riff.DefaultRole, agentPreset)
		if err != nil {
			return err
		}
		spec.Launcher = agent.Launcher
		spec.Provider = agent.Provider
		spec.StartPrompt = agent.StartPrompt
		// Render skill-pane values for the resolved provider exactly once,
		// here at the CLI's spec-finalization seam (the Spawn daemon path does
		// the same) — covers the /fab-discuss default-pane fallback and
		// --skill values.
		spec.SkillPrefix = agent.SkillPrefix
		spec = riff.ApplySkillPrefix(spec)
		// Delivery's chip and composer recognition needs gig's facts too.
		if err := loadGigFacts(ctx, "xk riff"); err != nil {
			return err
		}
	}

	// Step 8: dispatch to the engine; under --json print the receipts.
	receipts, err := riff.Run(ctx, spec)
	if err != nil {
		return err
	}
	if riffJSONFlag {
		printRiffReceipts(cmd, receipts)
	}
	return nil
}

// riffResolveAgentPresetFn is the tmux ladder seam behind --agent-preset (tests
// stub it).
var riffResolveAgentPresetFn = riff.ResolveAgentPreset

// specLaunchesAgent reports whether any pane in the resolved spec boots an
// agent (a skill pane). Command-only spawns perform no agent delivery and do
// not need gig's facts.
func specLaunchesAgent(spec riff.EffectiveSpec) bool {
	for _, pane := range spec.Panes {
		if pane.Kind == riff.PaneKindSkill {
			return true
		}
	}
	return false
}

// checkRiffAgentPreset validates an explicit --agent-preset against the preset
// list gig resolves in repoRoot (the reserved "none" is always accepted). With
// gig missing or unable to list, the check is skipped; an unknown name is
// exit 2.
func checkRiffAgentPreset(ctx context.Context, repoRoot string) error {
	if riffAgentPresetFlag == "" {
		return nil
	}
	if err := riff.CheckPickedPreset(ctx, riffAgentPresetFlag, repoRoot); err != nil {
		return &riff.ExitCodeError{Code: riff.ExitValidation, Msg: "xk riff: " + err.Error()}
	}
	return nil
}

// printRiffReceipts renders the --json success document: one window entry per
// spawned window, in spawn order. The server label is the -L value, else the
// caller's socket basename.
func printRiffReceipts(cmd *cobra.Command, receipts []riff.SpawnReceipt) {
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	origin := resolveCanonicalOrigin(ctx)
	windows := make([]riffWindowReceipt, 0, len(receipts))
	for _, r := range receipts {
		server := r.Server
		if server == "" {
			server = cliServerLabel(tmux.OriginalTMUX)
		}
		panes := r.PaneIDs
		if panes == nil {
			panes = []string{}
		}
		windows = append(windows, riffWindowReceipt{
			ID:       r.WindowID,
			Name:     r.WindowName,
			Server:   server,
			Panes:    panes,
			Worktree: r.WorktreePath,
			Branch:   r.Branch,
			URL:      formatLocalTabURL(origin, server, r.WindowID),
		})
	}
	newSink(cmd).JSONResult(struct {
		Windows []riffWindowReceipt `json:"windows"`
	}{Windows: windows})
}

// riffRepoRoot resolves the repo root: --repo (a cwd-relative or absolute path
// that MUST be the git toplevel — a nested directory is a usage error) wins;
// else the process-cwd derivation. An empty result (cwd outside any repo) is
// returned without error so --list-riff-presets still works there; checkPreconditions
// rejects it before any subprocess runs.
func riffRepoRoot() (string, error) {
	if riffRepoFlag == "" {
		repoRoot := ""
		if cwd, cwdErr := os.Getwd(); cwdErr == nil {
			repoRoot = config.FindGitRoot(cwd)
		}
		return repoRoot, nil
	}
	abs, err := filepath.Abs(riffRepoFlag)
	if err != nil {
		return "", usageError(fmt.Errorf("invalid --repo value %q: %v", riffRepoFlag, err))
	}
	if root := config.FindGitRoot(abs); root != abs {
		return "", usageError(fmt.Errorf("--repo %q is not a git toplevel (resolved root: %q)", riffRepoFlag, root))
	}
	return abs, nil
}

// riffCurrentSessionFn resolves a server's current session name for the -L
// default (no $TMUX): `display-message -p '#{session_name}'` addressed at the
// server. Package-level so tests stub it (the ownTabRunOutputFn pattern).
var riffCurrentSessionFn = func(ctx context.Context, server string) (string, error) {
	args := []string{"display-message", "-p", "#{session_name}"}
	if server != "default" {
		args = append([]string{"-L", server}, args...)
	}
	sessCtx, cancel := context.WithTimeout(ctx, tabCmdTimeout)
	defer cancel()
	out, err := ownTabRunOutputFn(sessCtx, args)
	if err != nil {
		return "", err
	}
	session := strings.TrimSpace(string(out))
	if session == "" {
		return "", fmt.Errorf("empty response from tmux")
	}
	return session, nil
}

// checkPreconditions validates the CLI-only preconditions: inside tmux (waived
// when -L names the server explicitly), wt on PATH, and a resolved repo root
// (wt create fails outside a git repo with an opaque exit 3) — in that order,
// fast-fail on the first miss. internal/tmux's init() strips $TMUX; we read the
// original via tmux.OriginalTMUX (captured pre-init).
func checkPreconditions(server, repoRoot string) error {
	if server == "" && tmux.OriginalTMUX == "" {
		return &riff.ExitCodeError{Code: riff.ExitPrecondition, Msg: "xk riff: not inside a tmux session ($TMUX unset) — start tmux first (or pass -L <server> to address a server by name)"}
	}
	if _, err := exec.LookPath("wt"); err != nil {
		return &riff.ExitCodeError{Code: riff.ExitPrecondition, Msg: "xk riff: wt not found on PATH (required companion tool — see https://github.com/sahil87/wt)"}
	}
	if repoRoot == "" {
		return &riff.ExitCodeError{Code: riff.ExitPrecondition, Msg: "xk riff: not inside a git repository — cd into a repo or pass --repo <path>"}
	}
	return nil
}

// printRiffPresets writes the merged riff-preset list (built-ins + user, in
// RiffPresets order) to out as indented plain text: one `name:` block per preset — suffixed
// ` (built-in)`, or ` (built-in, overridden)` when the user's value replaced the
// built-in's — with its single skill pane (`""` for the bare launcher). The
// list is never empty (the built-ins always exist). Returns nil on all paths.
func printRiffPresets(presets []settings.RiffPreset, out io.Writer) error {
	for i, p := range presets {
		if i > 0 {
			fmt.Fprintln(out)
		}
		marker := ""
		if p.BuiltIn {
			marker = " (built-in)"
			if skill, ok := builtinRiffPresetSkill(p.Name); ok && skill != p.Skill {
				marker = " (built-in, overridden)"
			}
		}
		fmt.Fprintf(out, "%s:%s\n", p.Name, marker)
		fmt.Fprintln(out, "  panes:")
		fmt.Fprintf(out, "    - skill: %s\n", quoteIfEmpty(p.Skill))
	}
	return nil
}

// builtinRiffPresetSkill returns the code-default skill for a built-in preset
// name (ok=false for user-added names) — the reference an override is detected
// against in printRiffPresets.
func builtinRiffPresetSkill(name string) (string, bool) {
	for _, b := range settings.BuiltinRiffPresets {
		if b.Name == name {
			return b.Skill, true
		}
	}
	return "", false
}

// quoteIfEmpty renders an empty string as the literal "" so bare skill/cmd
// entries are visually distinguishable from a missing line.
func quoteIfEmpty(s string) string {
	if s == "" {
		return `""`
	}
	return s
}
