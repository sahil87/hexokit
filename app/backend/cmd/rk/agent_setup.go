package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"rk/internal/fsatomic"
	"rk/internal/gigfacts"
	"rk/internal/gigsettings"
	"rk/internal/selfpath"
	"rk/internal/tmux"

	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// rk agent setup — install the tmux substrate's agent instrumentation: agent
// lifecycle hooks (delegated to `gig events install --by hexokit`), the
// user-global tmux guard shim (shim file + PATH block — see applyTmuxShim
// below and tmux_guard.go for the guard itself), the user-global gui display
// block (a marker-owned shell-startup block that evals `rk gui env` inside tmux
// panes — see applyGuiDisplayBlocks below), the gig context hook, and the
// /operator pointer skill (agent_setup_operator_skill.go — a pointer to
// `rk skill operator`, never the skill's content, so nothing placed can go
// stale).
//
// The hook step is gig's now: gig owns which agent CLIs exist and where each
// keeps its hook config, so hexokit asks it to place one hook line per CLI.
// agent_setup_legacy.go alone still knows the older run-kit entries, and only
// to remove them for one release.

// resolveRkPath returns the absolute path to embed in the installed hook. It
// prefers exec.LookPath("run-kit") — a long alias the formula installs — then
// exec.LookPath("rk") (the permanent short alias); on a Homebrew machine either
// yields the STABLE symlink (/home/linuxbrew/.linuxbrew/bin/run-kit or
// /opt/homebrew/bin/run-kit, and likewise for rk), NOT the version-pinned Cellar
// path. Both stable symlinks resolve to the same binary, so the order is a
// canonical-identity preference, not a correctness one. It falls back to
// os.Executable() WITHOUT resolving symlinks. Symlink resolution is deliberately
// avoided: it would pin the Cellar version and re-freeze the hook (the exact
// failure this change removes). On total resolution failure it returns "" so
// validateHookPath fails the install fast with a clear error: a bare-name
// fallback would reintroduce the PATH dependency the absolute path exists to
// eliminate, and writing a PATH-dependent hook that silently no-ops when the
// binary is off PATH at fire time is worse than a loud install-time failure the
// (interactive) user can act on.
func resolveRkPath() string {
	for _, name := range []string{"run-kit", "rk"} {
		if p, err := exec.LookPath(name); err == nil {
			if abs, err := filepath.Abs(p); err == nil {
				return abs
			}
			return p
		}
	}
	if p, err := os.Executable(); err == nil {
		// Intentionally NOT filepath.EvalSymlinks(p): that would pin the Cellar path.
		return p
	}
	return ""
}

// hookUnsafePathChars are the characters that must not appear in the rk path
// embedded in the hook command: the path sits inside a double-quoted region of a
// single-quoted `sh -c` string, so a single quote terminates the outer string
// and " $ ` \ are shell-active inside the double quotes.
const hookUnsafePathChars = "'\"$`\\"

// validateHookPath rejects a resolved rk path that cannot be embedded verbatim
// in the hook command as a STABLE, PATH-independent absolute path. It rejects
// three classes: (1) empty — resolveRkPath returning "" means total resolution
// failure, so there is no path to embed; (2) non-absolute (including a bare "rk")
// — the stable-hook design embeds an absolute path precisely to avoid the PATH
// dependency at hook-fire time, so a relative path defeats the whole change; and
// (3) shell-unsafe characters — the path sits inside a double-quoted region of a
// single-quoted sh -c string, so any of ' " $ ` \ would break the quoting.
// Rejection (a clear install-time error) is chosen over escaping or a silent
// fallback: escaping would have to survive three nested quoting layers
// (shell-in-shell-in-JSON — fragile to get right and to review), and such paths
// do not occur under Homebrew or any conventional install layout. rk agent setup
// is interactive, so the user is present to see the error and act on it.
func validateHookPath(path string) error {
	if path == "" {
		return fmt.Errorf("could not resolve the run-kit binary path; install run-kit on PATH (or at a conventional Homebrew location) and re-run")
	}
	if !filepath.IsAbs(path) {
		return fmt.Errorf("resolved run-kit path %q is not absolute; the hook must embed an absolute path to be PATH-independent at fire time — install run-kit at a conventional path and re-run", path)
	}
	if strings.ContainsAny(path, hookUnsafePathChars) {
		return fmt.Errorf("resolved run-kit path %q contains a shell-unsafe character (one of %s) and cannot be embedded in the hook command; install run-kit at a conventional path and re-run", path, hookUnsafePathChars)
	}
	// Control characters (newline, tab, DEL, …) are legal in a Unix path but
	// break the generated OpenCode JS string and Kimi TOML basic string, so the
	// install would succeed and leave an unparsable hook file behind.
	for _, r := range path {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("resolved run-kit path %q contains a control character and cannot be embedded in the hook command; install run-kit at a conventional path and re-run", path)
		}
	}
	return nil
}

// claudeSettingsRelPath is the user-global Claude Code settings file, relative
// to the home dir. The legacy remover still reads it; gig owns the path for
// installs.
var claudeSettingsRelPath = filepath.Join(".claude", "settings.json")

// consent captures how a write should be authorized for a single agent setup
// run, reconciling Principle 1 (a warranted confirmation MUST be satisfiable by
// a flag, and a non-TTY invocation MUST refuse — never hang on a prompt no one
// will answer) with Principle 5 (destructive writes MUST support --dry-run):
//   - dryRun: show the diff, write nothing, need no consent (--dry-run wins if
//     both are passed — a preview must never mutate).
//   - yes: skip the interactive prompt and write (non-interactive consent).
//   - neither, stdin is a TTY: fall back to the interactive [y/N] prompt.
//   - neither, stdin is NOT a TTY: refuse with an error naming --yes (a
//     success-looking silent no-op is the agent trap Principle 1 targets;
//     reference impl: shll uninstall).
//
// stdinIsTTY records whether the invocation's stdin is an interactive terminal.
// The zero value is false, so a default consent{} is "no flags, no TTY" — which
// refuses. Production sets it by inspecting the real stdin (see runAgentSetup);
// tests simulating an interactive session set it explicitly.
type consent struct {
	yes        bool
	dryRun     bool
	stdinIsTTY bool
}

// errNonInteractiveConsent is returned when a write is pending, neither --yes
// nor --dry-run was passed, and stdin is not a TTY — the Principle 1 non-TTY
// refusal. It names --yes so the caller (agent) knows how to proceed, and its
// presence guarantees nothing was written.
var errNonInteractiveConsent = errors.New("refusing to write without confirmation: stdin is not a TTY — pass --yes to consent non-interactively, or --dry-run to preview without writing")

// diffWriter selects the channel a pending write's diff renders to, given this
// consent mode (R5). On the --yes path the write is already authorized, so the
// diff is narration → the chatter channel (quiet-gated: `--yes --quiet` is
// silent on success). On the interactive and --dry-run paths the diff is either
// the context for the [y/N] prompt or the explicitly-requested dry-run output →
// the data channel (never gated). --dry-run wins over --yes (a preview is data),
// matching authorizeWrite's precedence.
func (c consent) diffWriter(sink outputSink) io.Writer {
	if c.yes && !c.dryRun {
		return sink.chatter
	}
	return sink.data
}

// authorizeWrite decides whether a pending write proceeds. On --dry-run it
// reports the preview to out and returns (false, nil) (no write); on --yes it
// returns (true, nil) without prompting; on a TTY with neither flag it prints
// promptSuffix and defers to the interactive prompt; with neither flag on a
// non-TTY stdin it refuses, returning (false, errNonInteractiveConsent) so
// nothing is written (Principle 1).
//
// promptSuffix (e.g. "Write these changes? [y/N] ") is emitted ONLY on the
// interactive path — the auto-answered --yes/--dry-run paths never read the
// prompt, so printing "[y/N] " there reads as a hang in an agent's transcript.
func (c consent) authorizeWrite(out io.Writer, reader *bufio.Reader, dryRunNote, promptSuffix string) (bool, error) {
	if c.dryRun {
		fmt.Fprintf(out, "%s\n", dryRunNote)
		return false, nil
	}
	if c.yes {
		return true, nil
	}
	if !c.stdinIsTTY {
		return false, errNonInteractiveConsent
	}
	fmt.Fprint(out, promptSuffix)
	return confirm(reader), nil
}

// newAgentSetupCmd builds one instance of the setup command. A cobra command
// object cannot have two parents, so the family member (`rk agent setup`) and
// the hidden root alias (`rk agent-setup`) are two instances sharing the
// runAgentSetup core; the flag variables bind per-instance so the two never
// share state. Args is pre-wrapped with usageArgs for both instances: root's
// init loop (root.go) only wraps DIRECT children's validators, and the family
// member's unwrapped NoArgs violation would exit 1 instead of usage-class 2
// (the alias's wrap is then applied twice — harmless: message and code survive).
// deprecated marks the root alias: hidden from help, and cobra prints the
// pointer (to OutOrStderr — stderr in production) before still running the
// command with identical flags and exit codes.
func newAgentSetupCmd(use string, deprecated bool) *cobra.Command {
	var uninstall, yes, dryRun bool
	c := &cobra.Command{
		Use:          use,
		Short:        "Install agent-harness hooks that report agent state to run-kit",
		Long:         agentSetupLong,
		Args:         usageArgs(cobra.NoArgs),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			in := cmd.InOrStdin()
			return runAgentSetup(newSink(cmd), in, uninstall, consent{yes: yes, dryRun: dryRun, stdinIsTTY: isTerminal(in)})
		},
	}
	c.Flags().BoolVar(&uninstall, "uninstall", false, "Remove the rk-owned hook entries instead of installing them")
	c.Flags().BoolVarP(&yes, "yes", "y", false, "Write without prompting (non-interactive consent)")
	c.Flags().BoolVar(&dryRun, "dry-run", false, "Show the diff and write nothing (wins over --yes)")
	if deprecated {
		c.Hidden = true
		c.Deprecated = "use `rk agent setup` instead"
	}
	return c
}

// agentSetupLong is the setup command's Long help. It delegates hook placement
// to gig and names the other artifacts setup manages.
const agentSetupLong = "Install (or --uninstall) the hooks that write the " + tmux.AgentStateOption + " tmux " +
	"pane option so run-kit can show any agent's active/waiting/idle state and its " +
	"session identity. Hook placement is delegated to `gig events install --by hexokit`: " +
	"gig knows every supported agent CLI, its config format and its lifecycle events, " +
	"so a new CLI or vendor event needs no hexokit release. Installs preserve existing " +
	"configuration, re-running is idempotent, and a summary is shown for confirmation " +
	"before anything is written. Codex skips new hooks until they are trusted — after " +
	"installing, run `codex` and review them via /hooks. Also " +
	"installs the tmux guard shim (~/.local/share/rk/shims/tmux plus a marker-owned " +
	"PATH block in the shell startup files) so `tmux kill-server` without an " +
	"explicit -L/-S socket is blocked via `rk mux guard`. The same startup block sets " +
	"BROWSER=rk-browser and installs rk-browser plus xdg-open on Linux to route links " +
	"through `rk browse`. Also installs the /operator " +
	"skill at ~/.agents/skills/operator/SKILL.md, plus a per-CLI copy wherever an " +
	"installed CLI's skill directories (`gig skills dirs`) do not already include " +
	"~/.agents/skills — a pointer to `rk skill operator` that `rk operator` " +
	"types into the operator agent. When gig is installed it also registers the " +
	"hexokit context hook (`gig hook add hexokit -- xk gig-context`), so a `gig` " +
	"lookup inside any hexokit pane follows that tab's, group's or workspace's " +
	"agent preset; --uninstall removes it (`gig hook rm hexokit`). Use --yes to write " +
	"without prompting (non-interactive), or --dry-run to preview the changes and " +
	"write nothing."

var (
	// agentSetupFamilyCmd is the `rk agent setup` family member.
	agentSetupFamilyCmd = newAgentSetupCmd("setup", false)
	// agentSetupAliasCmd is the hidden deprecation alias kept at the root so the
	// old human-typed form keeps working while pointing at the new one.
	agentSetupAliasCmd = newAgentSetupCmd("agent-setup", true)
)

// runAgentSetup applies the install/uninstall to every agent in the registry,
// showing a diff and prompting for confirmation before each write. It is split
// from the cobra RunE with an explicit outputSink/io.Reader so it is testable
// without a TTY.
//
// Output convention (Toolkit Principle 9): informational status lines go to the
// sink's chatter channel (dropped by --quiet); the settings diff and the
// interactive consent prompt go to the data channel (never gated — a consent
// prompt without the diff it asks about would be a dark pattern, and a dry-run's
// diff is the requested data). The non-TTY refusal is an error and always
// surfaces regardless of --quiet.
func runAgentSetup(sink outputSink, in io.Reader, uninstall bool, cons consent) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("could not determine home directory: %w", err)
	}

	// Installing needs gig: one version floor, one clear error before anything
	// is written, no fallback to a private installer (Rule 3). Uninstall must
	// still run without gig — the legacy removal is file-only — and reports
	// what gig would have removed.
	if !uninstall {
		if err := requireGigVersion(context.Background(), "rk agent setup"); err != nil {
			return err
		}
	}

	// Resolve the absolute rk path ONCE per invocation — it is install-host-stable
	// within a single run, and resolving once keeps every installed hook entry
	// consistent. Only the install path needs it; uninstall passes "". The path is
	// validated before any merge: a shell-unsafe path must fail the install with a
	// clear error, never be embedded (see validateHookPath). The launcher path (the
	// rk-owned symlink the hooks exec FIRST) is home-derived and validated the same
	// way — both paths sit inside the wrapper's quoting.
	rkPath := ""
	launcherPath := ""
	if !uninstall {
		rkPath = resolveRkPath()
		if err := validateHookPath(rkPath); err != nil {
			return err
		}
		launcherPath = selfpath.LauncherFor(home)
		if err := validateHookPath(launcherPath); err != nil {
			return err
		}
	}

	reader := bufio.NewReader(in)

	// The launcher pointer is a hooks-family artifact — the installed hook line
	// execs it — so it is written AHEAD of the hook install, the shim, and the
	// gui display block (artifact before the things that exec it, the tmux-shim
	// ordering precedent). Its target is the RESOLVED Cellar binary
	// (EvalSymlinks of the validated PATH-found stable path): the launcher's whole
	// purpose is to stay live while brew's stable symlink dangles mid-upgrade, so
	// it must not itself point at that symlink. The running setup binary's own
	// location is deliberately not trusted (a dev-worktree `bin/rk agent setup`
	// must still point the launcher at the installed Homebrew binary). A declined
	// or foreign pointer never blocks the hooks — the line then carries the
	// stable path alone. On uninstall the pointer comes off after the hooks and
	// the gui block that reference it (only the operator skill, which does not,
	// follows).
	pointerState := guiPointerDeclined
	if !uninstall {
		target := rkPath
		if resolved, err := filepath.EvalSymlinks(rkPath); err == nil {
			target = resolved
		}
		var err error
		pointerState, err = installLauncherPointer(sink, reader, home, target, cons)
		if err != nil {
			return err
		}
		// A foreign regular file at the launcher path is never exec'd: the hook
		// line then carries the stable path, and the pointer note above already
		// says how to reclaim the path.
		if pointerState == guiPointerForeign {
			launcherPath = ""
		}
	}
	// The hook line gig installs is a single command (gig's argv runs as one
	// command, so the old launcher||stable shell fallback is gone): exec the
	// rk-owned launcher when the pointer step reports it in place, else the
	// stable path. Both were validated above.
	hookBin := rkPath
	if pointerState == guiPointerInPlace {
		hookBin = launcherPath
	}
	// A hooks-step failure (a CLI gig could not write, or gig needed for a
	// removal) is reported but never stops the other setup steps. The step's
	// outcome gates the launcher pointer's removal below: the installed hook
	// line may exec the launcher, so the pointer comes off only when gig's
	// entries are confirmed gone.
	hooks, hooksErr := agentHooksStep(sink, reader, home, hookBin, uninstall, cons)
	// The opener and tmux shims share a user-global startup block, not
	// per-agent — applied once after the agent loop. $ZDOTDIR is read here at
	// the call boundary (like home above) so everything below stays pure over
	// injected paths. A later step's error is joined with the hooks step's, so a
	// refusal there never hides diagnostics the hooks step already gathered.
	if err := applyTmuxShim(sink, reader, home, os.Getenv("ZDOTDIR"), rkPath, uninstall, cons); err != nil {
		return errors.Join(hooksErr, err)
	}
	// The gui display block is likewise user-global and runs after the shim.
	// It does NOT depend on the shim being in place: it reaches rk through the
	// launcher pointer written above and gates on that step's verdict instead.
	// The pointer's own removal is gated on the hooks step's outcome.
	if err := applyGuiDisplayBlocks(sink, reader, home, os.Getenv("ZDOTDIR"), pointerState, uninstall, cons, hooks); err != nil {
		return errors.Join(hooksErr, err)
	}
	// The gig context hook is user-global as well and independent of everything
	// above; a gig failure is reported and never aborts the steps around it.
	if err := applyGigContextHook(sink, reader, uninstall, cons); err != nil {
		return errors.Join(hooksErr, err)
	}
	// The operator pointer skill is user-global too and depends on nothing
	// above: it only tells the agent to run `rk skill operator`.
	if err := applyOperatorSkill(sink, reader, home, uninstall, cons); err != nil {
		return errors.Join(hooksErr, err)
	}
	return hooksErr
}

// legacyReadLimit caps a legacy config read, mirroring gig's 4 MiB cap: a
// settings file beyond it is a per-file problem, never a silent truncation or
// an unbounded allocation.
const legacyReadLimit = 4 << 20

// errNotRegularFile and errFileTooLarge mark a legacy target that is not a
// readable regular file within the cap. They are sentinels so the repair
// advice can tell a structural target problem from a content problem.
var (
	errNotRegularFile = errors.New("not a regular file")
	errFileTooLarge   = errors.New("exceeds the read limit")
)

// readBoundedFile reads one regular file without ever blocking: the open
// itself is non-blocking, so a FIFO or device with no writer cannot hang the
// read (the legacy scan runs outside gig's timeout), and the descriptor is
// re-checked after the open so a raced-in non-regular file is refused too —
// a FIFO, device or directory at a legacy path is a per-file problem, never
// a hang or a silent miss. A missing file's fs.ErrNotExist passes through for
// the caller to distinguish.
func readBoundedFile(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: %w", path, errNotRegularFile)
	}
	if info.Size() > legacyReadLimit {
		return nil, fmt.Errorf("%s: %w (%d bytes)", path, errFileTooLarge, legacyReadLimit)
	}
	data, err := io.ReadAll(io.LimitReader(f, legacyReadLimit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > legacyReadLimit {
		return nil, fmt.Errorf("%s: %w (%d bytes)", path, errFileTooLarge, legacyReadLimit)
	}
	return data, nil
}

// readSkill loads a whole file, treating absence as empty content. Startup
// files and the legacy marker block use it: a machine without the file is a
// normal no-op, while any other read error — including a non-regular file at
// the path — surfaces so nothing acts on a file it failed to read.
func readSkill(path string) (string, error) {
	data, err := readBoundedFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	return string(data), nil
}

// readFileIfExists loads a file, distinguishing ABSENCE from EMPTINESS: it
// returns (content, exists, err). readSkill's tolerant absent→"" collapse is
// wrong for ownership decisions — a zero-byte user file at a managed path is
// still a user file, and conflating it with "no file" would let rk overwrite
// it (the marker-less protection must key on existence, not on content).
func readFileIfExists(path string) (string, bool, error) {
	data, err := readBoundedFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", false, nil
		}
		return "", false, err
	}
	return string(data), true, nil
}

// renderArtifactDiff prints the shared "will <action> … / --- current / +++
// proposed" block for the managed artifacts' --dry-run previews.
//
// `current` and `proposed` are the already-formatted body strings; this helper
// adds no further trimming. The header carries no trailing
// newline — this function appends the blank line that separates it from the diff.
// The "Write these changes? [y/N] " prompt suffix is NOT emitted here — it is
// printed by authorizeWrite only on the interactive path, so the auto-answered
// --yes/--dry-run paths never dangle an unanswered prompt.
func renderArtifactDiff(out io.Writer, header, current, proposed string) {
	fmt.Fprintf(out, "%s\n\n", header)
	fmt.Fprintln(out, "--- current")
	fmt.Fprintln(out, current)
	fmt.Fprintln(out, "+++ proposed")
	fmt.Fprintln(out, proposed)
}

// isTerminal reports whether r is an interactive terminal, used to decide
// between the interactive [y/N] prompt and the Principle 1 non-TTY refusal. It
// uses term.IsTerminal (a TCGETS/TIOCGETA ioctl), NOT a bare os.ModeCharDevice
// check: a char-device test alone treats /dev/null (`rk agent setup </dev/null`,
// the exact non-interactive shape an agent uses) as a terminal, which would make
// the refusal silently not fire. A non-*os.File reader (e.g. a test's
// strings.Reader or a pipe) is not a TTY, so tests default to the
// non-interactive path unless they say otherwise.
func isTerminal(r io.Reader) bool {
	f, ok := r.(*os.File)
	if !ok {
		return false
	}
	return term.IsTerminal(int(f.Fd()))
}

// confirm reads a single line and returns true only for an explicit yes
// (y/yes, case-insensitive). Default (empty / anything else) is No — the
// conventional destructive-write default.
func confirm(reader *bufio.Reader) bool {
	line, _ := reader.ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true
	default:
		return false
	}
}

// readSettings loads a JSON settings file into a generic map. A missing, empty,
// or all-whitespace file is treated tolerantly as an empty object (never an
// error) — install must work on a fresh machine with no settings.json yet. A
// genuinely malformed (non-empty, non-JSON) file IS surfaced as an error so we
// never silently clobber a file we failed to understand.
func readSettings(path string) (map[string]any, error) {
	data, err := readBoundedFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]any{}, nil
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return map[string]any{}, nil
	}
	m, err := decodeJSONObject(data)
	if err != nil {
		return nil, fmt.Errorf("existing settings is not valid JSON: %w", err)
	}
	if m == nil {
		m = map[string]any{}
	}
	return m, nil
}

// decodeJSONObject parses one JSON object, keeping every number as written
// (json.Number). Setup rewrites the whole settings file, and decoding through
// float64 would alter integers beyond 2^53 in settings that are not rk's.
func decodeJSONObject(data []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("unexpected data after the top-level JSON value")
	}
	return m, nil
}

// writeSettings writes the settings map as indented JSON, creating the parent
// directory if needed. Mode 0600 matches the sensitivity of user agent config.
func writeSettings(path string, m map[string]any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("creating config directory: %w", err)
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o600)
}

// --- tmux guard shim (second managed artifact) ----------------------------------

// The tmux guard shim puts `rk mux guard` (tmux_guard.go) in front of every
// PATH-resolved tmux invocation: a shim script at ~/.local/share/rk/shims/tmux
// plus a marker-owned PATH block in the user's shell startup files. Both pieces
// follow the same managed-artifact contract as the hooks merge: idempotent
// replace-in-place, diff + consent before writing, exact removal on
// --uninstall, and rk never touches a file (or file region) it does not own.

// tmuxGuardBlockBegin/End delimit the marker-owned PATH block. The lines are
// the ownership markers: re-install replaces exactly the region between them
// (inclusive), and --uninstall removes exactly that region.
const (
	tmuxGuardBlockBegin = "# >>> rk tmux guard >>>"
	tmuxGuardBlockEnd   = "# <<< rk tmux guard <<<"
)

// tmuxGuardPathBlock is the full marker-owned block appended to shell startup
// files. It prepends the rk shims dir to PATH so the shim shadows the real
// tmux. Nothing in it is user-interpolated ($HOME is expanded by the shell at
// source time, deliberately — the block is home-relocatable).
const tmuxGuardPathBlock = tmuxGuardBlockBegin + "\n" +
	`export PATH="$HOME/.local/share/rk/shims:$PATH"` + "\n" +
	"export BROWSER=" + browserShimName + "\n" +
	tmuxGuardBlockEnd + "\n"

// tmuxShimPath is the installed shim location for a given home.
func tmuxShimPath(home string) string {
	return filepath.Join(rkShimsDir(home), "tmux")
}

// tmuxGuardStartupFiles returns the shell startup files the PATH block is
// managed in: .zshenv (read by every zsh, including the non-interactive
// shells agent Bash tools spawn) and ~/.bashrc always — both safe to create —
// plus ~/.bash_profile only when it already exists. Creating a NEW
// .bash_profile would make login bash skip ~/.profile (bash reads only the
// first of .bash_profile/.bash_login/.profile), silently breaking a user's
// existing setup; appending to one the user already has is side-effect-free.
//
// zdotdir is the caller's $ZDOTDIR (threaded as a parameter so tests stay
// hermetic over temp dirs, mirroring the injected home). When it is non-empty,
// zsh reads $ZDOTDIR/.zshenv and NEVER ~/.zshenv — writing the home copy there
// would report success while the zsh half of the install stays inert. Empty
// zdotdir falls back to the home dir (zsh's own default).
func tmuxGuardStartupFiles(home, zdotdir string) []string {
	zshenvDir := home
	if zdotdir != "" {
		zshenvDir = zdotdir
	}
	files := []string{
		filepath.Join(zshenvDir, ".zshenv"),
		filepath.Join(home, ".bashrc"),
	}
	bashProfile := filepath.Join(home, ".bash_profile")
	if _, err := os.Stat(bashProfile); err == nil {
		files = append(files, bashProfile)
	}
	return files
}

// markerBlockBounds locates the marker-owned region in lines: the begin line
// through the first end line below it, inclusive, matched whitespace-trimmed.
// found reports whether a begin marker exists. Two shapes are MALFORMED — the
// region's extent is unknowable, so callers MUST refuse to modify the file
// rather than assume ownership of user lines:
//   - a begin marker with no end marker below it (claiming begin→EOF would
//     destroy every user line after the marker), and
//   - a second begin marker before the end marker (a stray/duplicated begin
//     line — claiming first-begin→end would destroy every user line between
//     the two begins).
func markerBlockBounds(lines []string, begin, end string) (start, stop int, found bool, err error) {
	for i, line := range lines {
		if strings.TrimSpace(line) != begin {
			continue
		}
		for j := i + 1; j < len(lines); j++ {
			switch strings.TrimSpace(lines[j]) {
			case end:
				return i, j, true, nil
			case begin:
				return 0, 0, false, fmt.Errorf("marker block %q begins again before its end marker %q — the block is malformed", begin, end)
			}
		}
		return 0, 0, false, fmt.Errorf("marker block %q has no end marker %q — the block is malformed", begin, end)
	}
	return 0, 0, false, nil
}

// removeMarkerBlock returns content with the marker-owned region (the begin
// line through the end line, inclusive) removed. Marker lines are matched
// whitespace-trimmed. Content without the begin marker is returned unchanged;
// a malformed block (begin without end, or a second begin before the end) is
// an error — rk never claims a region whose extent it cannot know.
func removeMarkerBlock(content, begin, end string) (string, error) {
	lines := strings.Split(content, "\n")
	start, stop, found, err := markerBlockBounds(lines, begin, end)
	if err != nil {
		return "", err
	}
	if !found {
		return content, nil
	}
	out := append(append(make([]string, 0, len(lines)), lines[:start]...), lines[stop+1:]...)
	return strings.Join(out, "\n"), nil
}

// upsertMarkerBlock returns content carrying the marker-owned block exactly
// once. An existing block is replaced IN POSITION (never moved to EOF — a
// re-install must not hop the block past later user lines, which would change
// PATH precedence); otherwise the block is appended. The append mirrors the
// file's trailing-newline state (a file lacking a final newline gets the block
// without one) so an install → uninstall round trip is byte-exact. Re-running
// on already-current content is byte-idempotent. A malformed existing block
// (unterminated, or a duplicated begin) is an error, mirroring
// removeMarkerBlock.
func upsertMarkerBlock(content, begin, end, block string) (string, error) {
	blockLines := strings.Split(strings.TrimSuffix(block, "\n"), "\n")
	lines := strings.Split(content, "\n")
	start, stop, found, err := markerBlockBounds(lines, begin, end)
	if err != nil {
		return "", err
	}
	if found {
		out := append(make([]string, 0, len(lines)+len(blockLines)), lines[:start]...)
		out = append(out, blockLines...)
		out = append(out, lines[stop+1:]...)
		return strings.Join(out, "\n"), nil
	}
	// Append. strings.Split leaves a final "" element when content ends with a
	// newline (or is empty) — inserting the block before it keeps that trailing
	// newline; a file without one gets the block appended newline-free at the
	// end, so removal restores the original bytes exactly.
	if lines[len(lines)-1] == "" {
		out := append(make([]string, 0, len(lines)+len(blockLines)), lines[:len(lines)-1]...)
		out = append(out, blockLines...)
		out = append(out, "")
		return strings.Join(out, "\n"), nil
	}
	return strings.Join(append(lines, blockLines...), "\n"), nil
}

// hooksStepResult is what later setup steps need from the hooks step: whether
// gig-installed hook entries are confirmed gone. The launcher pointer is
// removed only when they are — the installed line may exec the launcher, so a
// declined, failed or unverifiable removal keeps it, with the reason why.
type hooksStepResult struct {
	gigEntriesGone bool
	keepWhy        string
}

// agentHooksStep is the hooks family: `gig events install --by hexokit` (or
// `gig events rm --by hexokit`) plus the one-release removal of entries an
// older xk wrote. It keeps setup's consent model — one preview, one prompt —
// because a single logical action spans gig and the legacy files.
//
// The install order is gig FIRST, then the legacy removal. The real call is
// restricted with --cli to exactly the CLIs approved at consent, and an old
// run-kit entry is removed from a file only when every CLI whose legacy target
// resolves to that file (one identity rule: resolved path plus os.SameFile, so
// symlinks and hard links group together) was accepted by gig. A refused,
// skipped or failed CLI — or a call that failed outright — therefore leaves
// every legacy file it maps to untouched, and no snapshot/restore is needed.
// During the hand-over window the old and gig entries both fire; both write the
// same idempotent state.
//
// Uninstall keeps the halves independent: the legacy removal runs on consent
// and a gig rm failure is reported without undoing it. The returned result
// says whether gig's entries are confirmed gone (a successful rm, or a preview
// that found none and no record): the launcher pointer outlives every other
// outcome, because the entries may still exec it.
func agentHooksStep(sink outputSink, reader *bufio.Reader, home, hookBin string, uninstall bool, cons consent) (hooksStepResult, error) {
	action := "install"
	if uninstall {
		action = "remove"
	}
	var failures []string
	// On install nothing removes the launcher, and a dry run writes nothing
	// (the pointer step's own dry-run guard applies); only a real uninstall can
	// leave entries behind.
	outcome := hooksStepResult{gigEntriesGone: !uninstall || cons.dryRun}

	eventsCtx := func() (context.Context, context.CancelFunc) {
		return context.WithTimeout(context.Background(), gigfacts.EventsTimeout)
	}

	// Preview: gig's own dry run. Nothing has been written yet — not even the
	// seed cache.
	var preview gigfacts.EventsResult
	var err error
	ctx, cancel := eventsCtx()
	if uninstall {
		preview, err = gigfacts.EventsRemove(ctx, true)
	} else {
		preview, err = gigfacts.EventsInstall(ctx, hookBin, true, nil)
	}
	cancel()
	if err != nil {
		// An uninstall never loses the independently identifiable run-kit
		// removal because gig is missing or its preview failed: that half is
		// file-only and runs on consent, with gig's error returned alongside.
		if uninstall {
			outcome = hooksStepResult{
				keepWhy: "the hooks gig installed may still exec it — " + reasonGigCannotRemove(err),
			}
			legacy, problems := scanLegacy(home)
			return outcome, removeLegacyWhenGigCannot(sink, reader, legacy, problems, cons, err)
		}
		return outcome, fmt.Errorf("agent hooks: ask gig to %s them: %w", action, err)
	}

	removals, problems := scanLegacy(home)
	files := groupLegacyFiles(home, removals)

	// The registration counts as a pending change too. On install, entries can
	// be exactly current while the events.d record behind them is missing or
	// stale (gig compares the config, not the record). On uninstall, the rm
	// preview names the record path; a leftover record must be removed even
	// when every config entry is already absent.
	registrationPending := false
	if uninstall {
		// Lstat, not Stat: a dangling symlink is still a record, and an
		// inspection error other than not-exist is surfaced rather than read as
		// absence.
		registrationPending, err = eventsRecordPresent(preview.Record)
		if err != nil {
			failures = append(failures, fmt.Sprintf("could not inspect gig's registration at %s: %v", preview.Record, err))
			registrationPending = true
		}
	} else if registrationPending, err = eventsRegistrationPending(); err != nil {
		sink.Notef("agent hooks: could not read gig's registration (%v); re-running repairs it.\n", err)
		registrationPending = true
	}

	// The CLIs this run may hand over: gig's preview says it would write them
	// (or they are current) and the legacy scan understood their config file.
	approved := approvedInstallCLIs(preview, home, problems)

	// Whether a file's entries may be handed over, decided before consent so the
	// preview shows exactly what the write executes.
	keepReason := func(f legacyFile) string {
		return installKeepReason(f, preview, problems, approved)
	}

	if hooksNothingToDo(preview, files, problems, registrationPending, uninstall, keepReason) {
		if uninstall {
			sink.Notef("agent hooks already removed — nothing to do.\n")
		} else {
			sink.Notef("agent hooks already installed — nothing to do.\n")
			for _, f := range files {
				if reason := keepReason(f); reason != "" {
					sink.Notef("%s: kept the run-kit entries (%s).\n", f.path, reason)
				}
			}
			// A current-hooks rerun still repairs a KA-era v1 seed cache. Only a
			// path the person authorized writes it: --yes, or an interactive
			// prompt answered yes. --dry-run wins and writes nothing, and a
			// prompt not answered yes writes nothing.
			repairFactsCacheOnConsent(sink, reader, cons, &failures)
		}
		// Nothing-to-do on uninstall means gig found no entries and no record:
		// the entries are confirmed gone.
		if uninstall {
			outcome.gigEntriesGone = true
		}
		return outcome, hooksFailure(failures, nil)
	}

	out := cons.diffWriter(sink)
	fmt.Fprintf(out, "agent hooks: will %s through gig (`%s`):\n", action, gigEventsCommandLine(uninstall))
	for _, row := range preview.CLIs {
		if !uninstall {
			if reason := installHoldReason(row.CLI, home, problems); reason != "" && row.Action.Approved() {
				fmt.Fprintf(out, "  - %s: held back — %s\n", row.CLI, reason)
				continue
			}
		}
		fmt.Fprintf(out, "  - %s\n", summarizeEventRow(row))
	}
	for _, f := range files {
		if f.entries == 0 {
			continue
		}
		if uninstall {
			fmt.Fprintf(out, "  - removes %d run-kit entries from %s\n", f.entries, f.path)
			continue
		}
		if reason := keepReason(f); reason != "" {
			fmt.Fprintf(out, "  - keeps the run-kit entries at %s — %s\n", f.path, reason)
			continue
		}
		fmt.Fprintf(out, "  - removes %d run-kit entries from %s after gig accepts %s\n", f.entries, f.path, f.providers())
	}
	for _, p := range problems {
		fmt.Fprintf(out, "  ! %s: %v — the run-kit entries stay; %s\n", p.path, p.err, legacyProblemAdvice(p))
	}

	ok, err := cons.authorizeWrite(sink.data, reader, "agent hooks: dry run — no changes written.", "\nWrite these changes? [y/N] ")
	// The preview's failures are diagnostics already obtained; they travel with
	// a consent refusal (the non-TTY error, for one), never dropped.
	failures = append(failures, eventRowFailures(preview)...)
	if err != nil {
		if uninstall {
			outcome.keepWhy = "hook removal was not confirmed — the entries gig installed may still exec it"
		}
		if joined := hooksFailure(failures, problems); joined != nil {
			return outcome, fmt.Errorf("%w; %v", err, joined)
		}
		return outcome, err
	}
	// A CLI gig refused stays refused: its file keeps the working run-kit hook,
	// and the run reports the refusal even though gig is never asked about that
	// file again.
	if !ok {
		if !cons.dryRun {
			sink.Notef("agent hooks: skipped (no changes written).\n")
			if uninstall {
				outcome.keepWhy = "hook removal was declined — the entries gig installed may still exec it"
			}
		}
		return outcome, hooksFailure(failures, problems)
	}

	var res gigfacts.EventsResult
	if uninstall {
		// The legacy removal is independent of gig: it runs on consent, and a gig
		// rm failure below is reported without restoring what was removed.
		for _, f := range files {
			if f.entries == 0 {
				continue
			}
			if err := removeLegacyFile(sink, f); err != nil {
				failures = append(failures, err.Error())
			}
		}
		ctx, cancel = eventsCtx()
		res, err = gigfacts.EventsRemove(ctx, false)
		cancel()
	} else {
		// The real install runs FIRST, restricted to the approved CLIs: a CLI
		// that appears on the PATH after consent is not in the list, so gig never
		// rediscovers it, and a protected file is never written. The seed cache is
		// refreshed on this consented path, current hooks included.
		refreshFactsCache(sink, &failures)
		if len(approved) == 0 {
			sink.Notef("agent hooks: no CLI for gig to install; nothing written through gig.\n")
		} else {
			ctx, cancel = eventsCtx()
			res, err = gigfacts.EventsInstall(ctx, hookBin, false, approved)
			cancel()
		}
	}
	for _, row := range res.CLIs {
		reportEventRow(sink, row)
	}
	failures = append(failures, eventRowFailures(res)...)
	// A registration failure already rides in eventRowFailures with its rows;
	// only a transport failure (no rows at all) adds the call error itself.
	if err != nil && len(res.CLIs) == 0 {
		failures = append(failures, err.Error())
	}

	if !uninstall {
		// Only a file whose every CLI gig accepted loses its old entries. A
		// refused, skipped or failed CLI — or a call that failed outright —
		// leaves every legacy file it maps to byte-identical.
		accepted := map[string]bool{}
		for _, row := range res.CLIs {
			if row.Action.Accepted() {
				accepted[row.CLI] = true
			}
		}
		for _, f := range files {
			if f.entries == 0 || !fileAccepted(f, accepted) {
				continue
			}
			if err := removeLegacyFile(sink, f); err != nil {
				failures = append(failures, err.Error())
			}
		}
	} else {
		// The entries are gone only when the rm itself says so: a failed row or
		// a call that failed outright leaves that CLI's entries in place, and
		// with them the launcher they may exec.
		outcome.gigEntriesGone = true
		for _, row := range res.CLIs {
			if row.Action.Failed() {
				outcome.gigEntriesGone = false
			}
		}
		if err != nil && len(res.CLIs) == 0 {
			outcome.gigEntriesGone = false
		}
		if !outcome.gigEntriesGone {
			outcome.keepWhy = "gig could not remove every hook entry — the entries may still exec it"
		}
	}
	return outcome, hooksFailure(failures, problems)
}

// approvedInstallCLIs is the exact --cli list the real install may name: every
// preview row gig would write or finds current, minus any CLI whose own config
// file the legacy scan could not understand.
func approvedInstallCLIs(preview gigfacts.EventsResult, home string, problems []legacyProblem) []string {
	var clis []string
	for _, row := range preview.CLIs {
		if !row.Action.Approved() {
			continue
		}
		if _, held := legacyProblemForCLI(home, problems, row.CLI); held {
			continue
		}
		clis = append(clis, row.CLI)
	}
	return clis
}

// installKeepReason reports why a file's run-kit entries must stay through the
// hand-over, or "" when every CLI sharing it is approved. A malformed file, a
// CLI gig refused or skipped, and a CLI gig does not visit all keep it.
func installKeepReason(f legacyFile, preview gigfacts.EventsResult, problems []legacyProblem, approved []string) string {
	if f.entries == 0 {
		return ""
	}
	ok := make(map[string]bool, len(approved))
	for _, cli := range approved {
		ok[cli] = true
	}
	for _, t := range f.targets {
		if p, held := legacyProblemAt(problems, t.path()); held {
			return "the run-kit block there is malformed (" + p.err.Error() + ")"
		}
		if !ok[t.provider] {
			return describeHeldCLI(t.provider, preview)
		}
	}
	return ""
}

// installHoldReason reports a malformed legacy file that keeps an otherwise
// writable CLI out of gig's call, or "".
func installHoldReason(cli, home string, problems []legacyProblem) string {
	p, held := legacyProblemForCLI(home, problems, cli)
	if !held {
		return ""
	}
	return "the run-kit entries in " + p.path + " are malformed"
}

// describeHeldCLI says why gig will not accept a CLI.
func describeHeldCLI(cli string, preview gigfacts.EventsResult) string {
	for _, row := range preview.CLIs {
		if row.CLI != cli {
			continue
		}
		switch {
		case row.Action.Failed():
			return "gig refused that file (" + firstString(row.Error, row.Reason) + ")"
		case row.Action == gigfacts.EventSkipped:
			return "gig skipped " + cli + " (" + firstString(row.Reason, "not installed") + ")"
		}
	}
	return "gig would not write " + cli
}

// fileAccepted reports whether every CLI whose legacy target resolves to the
// file was accepted by gig's real run.
func fileAccepted(f legacyFile, accepted map[string]bool) bool {
	if len(f.targets) == 0 {
		return false
	}
	for _, t := range f.targets {
		if !accepted[t.provider] {
			return false
		}
	}
	return true
}

// legacyProblemForCLI reports the scan problem on the CLI's own legacy file.
func legacyProblemForCLI(home string, problems []legacyProblem, cli string) (legacyProblem, bool) {
	path, ok := legacyTargetPath(home, cli)
	if !ok {
		return legacyProblem{}, false
	}
	return legacyProblemAt(problems, path)
}

// legacyTargetPath is the file a CLI's older xk installer wrote to.
func legacyTargetPath(home, provider string) (string, bool) {
	for _, t := range legacyTargets(home) {
		if t.provider == provider {
			return t.path(), true
		}
	}
	return "", false
}

// legacyProblemAt reports the scan problem on path, if any.
func legacyProblemAt(problems []legacyProblem, path string) (legacyProblem, bool) {
	for _, p := range problems {
		if sameConfigFile(path, p.path) {
			return p, true
		}
	}
	return legacyProblem{}, false
}

// hooksNothingToDo reports whether the preview, the per-file decisions, the
// scan problems and the registration leave nothing to write.
func hooksNothingToDo(preview gigfacts.EventsResult, files []legacyFile, problems []legacyProblem, registrationPending, uninstall bool, keepReason func(legacyFile) string) bool {
	if registrationPending || len(problems) > 0 {
		return false
	}
	for _, f := range files {
		if f.entries == 0 {
			continue
		}
		if !uninstall && keepReason(f) != "" {
			continue
		}
		return false
	}
	for _, row := range preview.CLIs {
		if !row.Action.NothingToDo() {
			return false
		}
	}
	return true
}

// repairFactsCacheOnConsent repairs the seed cache on the already-current
// path, but only with affirmative consent: --yes, or an interactive prompt
// answered yes. --dry-run always wins and writes nothing, a non-TTY run
// without --yes writes nothing, and a prompt not answered yes writes nothing. A
// usable cache needs no repair, so it is not even mentioned.
func repairFactsCacheOnConsent(sink outputSink, reader *bufio.Reader, cons consent, failures *[]string) {
	if _, err := gigfacts.LoadCache(); err == nil {
		return
	}
	if cons.dryRun {
		sink.Notef("agent hooks: the gig facts cache needs a refresh so older hook lines can read their facts — a dry run writes nothing.\n")
		return
	}
	if !cons.yes {
		if !cons.stdinIsTTY {
			sink.Notef("agent hooks: the gig facts cache needs a refresh so older hook lines can read their facts — re-run with --yes to repair it.\n")
			return
		}
		out := cons.diffWriter(sink)
		fmt.Fprintf(out, "agent hooks: the gig facts cache needs a refresh so hook lines an older xk installed can read their per-CLI facts:\n")
		ok, err := cons.authorizeWrite(sink.data, reader, "agent hooks: dry run — no changes written.", "\nRefresh the cache? [y/N] ")
		if err != nil || !ok {
			if err == nil && !cons.dryRun {
				sink.Notef("agent hooks: cache refresh skipped (nothing written).\n")
			}
			return
		}
	}
	refreshFactsCache(sink, failures)
}

// refreshFactsCache rewrites the gig facts seed on a consented run so a hook
// line an older xk installed can read its per-CLI payload facts. Called only
// after consent: a refused, declined or dry run must write no file.
//
// Load treats a failed cache write as best-effort, which is right for callers
// that only need the facts; here the seed itself is the point, so the read the
// hook writer would do is re-checked — a cache that still cannot be read (a
// directory occupying gig-facts.json, a full disk) fails the run instead of
// exiting 0 with an unusable seed.
func refreshFactsCache(sink outputSink, failures *[]string) {
	if _, err := gigFactsLoadFn(context.Background()); err != nil {
		sink.Notef("agent hooks: could not refresh the gig facts cache (%v).\n", err)
		*failures = append(*failures, "could not refresh the gig facts cache: "+err.Error())
		return
	}
	if _, err := gigFactsCacheFn(); err != nil {
		sink.Notef("agent hooks: the gig facts cache is still unusable after the refresh (%v).\n", err)
		*failures = append(*failures, "could not refresh the gig facts cache: "+err.Error())
	}
}

func firstString(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// removeLegacyWhenGigCannot handles an uninstall whose gig half is unavailable
// — gig is missing, or its removal preview failed. The independently
// identifiable run-kit entries are still previewed and, on consent, removed;
// the gig problem is returned alongside, never swallowed, because the hooks gig
// installed still need gig. Every returned error also carries the scan
// problems already collected — an unterminated marker block must reach stderr
// alongside gig's own reason, never be dropped for it.
func removeLegacyWhenGigCannot(sink outputSink, reader *bufio.Reader, legacy []legacyRemoval, problems []legacyProblem, cons consent, gigErr error) error {
	reason := reasonGigCannotRemove(gigErr)
	gigErrOut := func(err error) error {
		if len(problems) == 0 {
			return err
		}
		return fmt.Errorf("%w; %s", err, strings.Join(hooksProblemMsgs(problems), "; "))
	}
	if len(legacy) == 0 && len(problems) == 0 {
		return errors.New("agent hooks: " + reason)
	}
	out := cons.diffWriter(sink)
	fmt.Fprintf(out, "agent hooks: %s; removing only the older run-kit entries:\n", reason)
	for _, p := range legacy {
		fmt.Fprintf(out, "  - removes %d run-kit entries from %s\n", p.count, p.target.path())
	}
	for _, p := range problems {
		fmt.Fprintf(out, "  ! %s: %v — the run-kit entries stay; %s\n", p.path, p.err, legacyProblemAdvice(p))
	}
	ok, err := cons.authorizeWrite(sink.data, reader, "agent hooks: dry run — no changes written.", "\nRemove these entries? [y/N] ")
	if err != nil {
		return gigErrOut(fmt.Errorf("%w; agent hooks: %s", err, reason))
	}
	if !ok {
		if !cons.dryRun {
			sink.Notef("agent hooks: skipped (no changes written).\n")
		}
		return gigErrOut(errors.New("agent hooks: " + reason))
	}
	if err := removeLegacyPlan(sink, legacy); err != nil {
		return gigErrOut(fmt.Errorf("%w; agent hooks: %s", err, reason))
	}
	return gigErrOut(errors.New("agent hooks: " + reason))
}

// reasonGigCannotRemove names why the gig half was skipped: the install hint
// for a missing gig, otherwise gig's own error.
func reasonGigCannotRemove(gigErr error) string {
	if errors.Is(gigErr, gigsettings.ErrNotInstalled) {
		return installHint("removing the hooks gig installed")
	}
	return "ask gig to remove the hooks: " + gigErr.Error()
}

// eventsRegistrationPending reports whether the events.d registration needs a
// run on install: entries can be exactly current while the record behind them
// is missing or stale (gig compares the config, not the record).
func eventsRegistrationPending() (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gigsettings.Timeout)
	defer cancel()
	rows, err := gigfacts.EventsStatus(ctx)
	if err != nil {
		return true, err
	}
	for _, row := range rows {
		if row.Tool != gigfacts.ToolName {
			continue
		}
		if row.Present && (!row.Current || (row.Runnable != nil && !*row.Runnable)) {
			return true, nil
		}
	}
	return false, nil
}

// eventsRecordPresent reports whether gig's events.d record at path exists. It
// inspects the directory entry itself (Lstat), so a dangling symlink is still a
// record, and an inspection error other than not-exist is returned — never read
// as absence.
func eventsRecordPresent(path string) (bool, error) {
	if path == "" {
		return false, nil
	}
	if _, err := os.Lstat(path); err == nil {
		return true, nil
	} else if os.IsNotExist(err) {
		return false, nil
	} else {
		return false, err
	}
}

// eventRowFailures lists the failed rows and the registration failure.
func eventRowFailures(res gigfacts.EventsResult) []string {
	var failures []string
	for _, row := range res.CLIs {
		if !row.Action.Failed() {
			continue
		}
		reason := row.Error
		if reason == "" {
			reason = row.Reason
		}
		failures = append(failures, fmt.Sprintf("%s: %s", row.CLI, reason))
	}
	if err := res.RegistrationErr(); err != nil {
		failures = append(failures, err.Error())
	}
	return failures
}

// hooksProblemMsgs renders the legacy scan problems as failure messages — one
// "<path>: <reason>" per file — shared by the hooks step's error and the
// gig-unavailable fallback.
func hooksProblemMsgs(problems []legacyProblem) []string {
	msgs := make([]string, 0, len(problems))
	for _, p := range problems {
		msgs = append(msgs, fmt.Sprintf("%s: %v", p.path, p.err))
	}
	return msgs
}

// hooksFailure joins the run's failures into the error setup returns after the
// remaining steps have run; nil when everything succeeded. The error is what
// reaches stderr, so every reason — CLI refusals and the registration alike —
// travels in it.
func hooksFailure(failures []string, problems []legacyProblem) error {
	var msgs []string
	msgs = append(msgs, failures...)
	msgs = append(msgs, hooksProblemMsgs(problems)...)
	if len(msgs) == 0 {
		return nil
	}
	return fmt.Errorf("agent hooks: %s", strings.Join(msgs, "; "))
}

// reportEventRow prints one CLI's real-run outcome; a written CLI carries
// gig's activation note.
func reportEventRow(sink outputSink, row gigfacts.EventCLIAction) {
	switch {
	case row.Action == gigfacts.EventWritten || row.Action == gigfacts.EventRemoved:
		sink.Notef("%s: %s %s.\n", row.CLI, row.Action, row.Path)
		if row.Note != "" {
			sink.Notef("%s: %s\n", row.CLI, row.Note)
		}
	case row.Action == gigfacts.EventUnchanged:
		sink.Notef("%s: unchanged.\n", row.CLI)
	case row.Action == gigfacts.EventSkipped:
		sink.Notef("%s: skipped (%s).\n", row.CLI, row.Reason)
	}
}

// summarizeEventRow is one preview line: the CLI, gig's action, the path and
// the moments it writes.
func summarizeEventRow(row gigfacts.EventCLIAction) string {
	switch {
	case row.Action == gigfacts.EventSkipped:
		return fmt.Sprintf("%s: skipped (%s)", row.CLI, row.Reason)
	case row.Action.Failed():
		reason := row.Error
		if reason == "" {
			reason = row.Reason
		}
		return fmt.Sprintf("%s: gig reports a failure (%s)", row.CLI, reason)
	}
	var moments []string
	seen := map[string]bool{}
	for _, e := range row.Entries {
		if !seen[e.Moment] {
			seen[e.Moment] = true
			moments = append(moments, e.Moment)
		}
	}
	return fmt.Sprintf("%s: %s at %s (%s)", row.CLI, row.Action, row.Path, strings.Join(moments, ", "))
}

// gigEventsCommandLine is the command the summary names.
func gigEventsCommandLine(uninstall bool) string {
	if uninstall {
		return "gig events rm --by " + gigfacts.ToolName
	}
	return "gig events install --by " + gigfacts.ToolName
}

// applyTmuxShim installs (or --uninstall removes) the tmux guard shim: the
// shim file and the PATH block. home and zdotdir parameterize every path so
// tests run against temp dirs (zdotdir is the caller's $ZDOTDIR — see
// tmuxGuardStartupFiles).
//
// The two pieces are NOT independent on install: the PATH block is written
// only when the shim is in place (freshly written, already rk-owned, or a
// dry-run preview of that write). Wiring PATH after a declined shim write — or
// in front of a foreign marker-less file at the shim path — would put a
// non-rk executable (or nothing at all) in front of every tmux invocation.
// Uninstall keeps the pieces independent: stripping the PATH block is safe and
// wanted even when the shim file's removal was declined or skipped —
// including when the shim path could not be read (removeManagedShim skips
// per-file, it never aborts the uninstall).
func applyTmuxShim(sink outputSink, reader *bufio.Reader, home, zdotdir, rkPath string, uninstall bool, cons consent) error {
	return applyManagedShims(sink, reader, home, zdotdir, rkPath, uninstall, cons, runtime.GOOS)
}

// installManagedShim writes an owned shim script with mode 0755. A pre-existing marker-less file — INCLUDING a
// zero-byte one, hence the existence-aware read — is left untouched (rk only
// overwrites files it owns); an already-current shim is a reported no-op,
// except that a lost exec bit is repaired (chmod 0755) — content parity alone
// would leave a non-executable shim fronting PATH; otherwise the change is
// shown as a diff and written on consent. rkPath has
// already been validated by validateHookPath in runAgentSetup — the same
// shell-unsafe-char set applies here, since the path is embedded double-quoted
// in the script.
//
// The returned bool reports whether the shim is IN PLACE for PATH-wiring
// purposes (freshly written, already current, or a dry-run previewing the
// write); false means a foreign file or a declined write — the caller must
// not install the PATH block in front of either.
func installManagedShim(sink outputSink, reader *bufio.Reader, shimPath, marker, label, name, desired string, cons consent) (bool, error) {
	current, info, err := readShimEntry(shimPath)
	if err != nil {
		return false, fmt.Errorf("%s: read %s: %w", label, shimPath, err)
	}
	exists := info != nil
	if exists && !hasShimOwnership(current, marker) {
		// Chatter — rk only overwrites files it owns.
		sink.Notef("%s: %s exists without the %q marker — leaving it untouched (rk only overwrites files it owns).\n", label, shimPath, marker)
		return false, nil
	}
	if current == desired {
		// Content being current does not prove the MODE is: an rk-owned shim
		// that lost its exec bit (a stray chmod 0644) still fronts every PATH
		// resolution, and each tmux call dies "Permission denied". Repair the
		// bit on rk's own artifact before reporting the shim in place.
		if info.Mode().Perm()&0o111 == 0 {
			if cons.dryRun {
				sink.Notef("%s: dry run — %s lost its exec bit (would chmod 0755).\n", label, shimPath)
				return true, nil
			}
			if err := os.Chmod(shimPath, 0o755); err != nil {
				return false, fmt.Errorf("%s: chmod %s: %w", label, shimPath, err)
			}
			sink.Notef("%s: shim already installed at %s — restored its lost exec bit (chmod 0755).\n", label, shimPath)
			return true, nil
		}
		sink.Notef("%s: shim already installed at %s — nothing to do.\n", label, shimPath)
		return true, nil
	}

	// The full script body renders only under --dry-run (the requested preview
	// data). Elsewhere one summary line suffices: marker-less foreign files were
	// skipped above, so this diff is only ever fresh-install or rk-owned→rk-owned
	// — the full-body dump (~135 lines) protects nothing and buries the prompt.
	if cons.dryRun {
		header := fmt.Sprintf("%s: will install the %s shim at %s", label, name, shimPath)
		renderArtifactDiff(cons.diffWriter(sink), header, strings.TrimSuffix(current, "\n"), strings.TrimSuffix(desired, "\n"))
	} else if exists {
		fmt.Fprintf(cons.diffWriter(sink), "%s: will update the rk-owned %s shim at %s.\n", label, name, shimPath)
	} else {
		fmt.Fprintf(cons.diffWriter(sink), "%s: will install the %s shim at %s (rk-owned script, %d lines).\n", label, name, shimPath, strings.Count(desired, "\n"))
	}
	ok, err := cons.authorizeWrite(sink.data, reader, label+": dry run — no shim written.", "\nWrite the "+name+" shim? [y/N] ")
	if err != nil {
		return false, err
	}
	if !ok {
		if cons.dryRun {
			// Nothing was written, but the dry run previews the full install —
			// report "in place" so the PATH-block preview follows, matching
			// what a consented run would do.
			return true, nil
		}
		sink.Notef("%s: skipped (no shim written).\n", label)
		return false, nil
	}

	if err := os.MkdirAll(filepath.Dir(shimPath), 0o755); err != nil {
		return false, fmt.Errorf("%s: create %s: %w", label, filepath.Dir(shimPath), err)
	}
	if err := fsatomic.WriteFile(shimPath, []byte(desired), 0o755); err != nil {
		return false, fmt.Errorf("%s: write %s: %w", label, shimPath, err)
	}
	// The shim's mode is part of the install contract, even under a restrictive umask.
	if err := os.Chmod(shimPath, 0o755); err != nil {
		return false, fmt.Errorf("%s: chmod %s: %w", label, shimPath, err)
	}
	sink.Notef("%s: wrote %s.\n", label, shimPath)
	return true, nil
}

// removeManagedShim removes a marker-owned shim on --uninstall. An absent
// shim is silent (a machine that never installed it must see zero output); a
// marker-less file is left untouched with a skip note; a file that cannot be
// read is likewise skipped
// with a note rather than aborting — ownership is unknowable, and hard-failing
// here would leave the PATH blocks in place, wiring PATH at a file rk cannot
// vouch for; a marker-owned shim is removed on consent. The shims dir is
// pruned afterwards if empty (best effort).
func removeManagedShim(sink outputSink, reader *bufio.Reader, shimPath, marker, label, name string, cons consent) error {
	current, info, err := readShimEntry(shimPath)
	if err != nil {
		sink.Notef("%s: %s: cannot read (%v) — leaving it untouched and continuing with the PATH blocks (repair or remove it by hand, then re-run).\n", label, shimPath, err)
		return nil
	}
	if info == nil {
		return nil
	}
	// A marker-less file — including a zero-byte one (existence, not content,
	// is what makes it the user's) — is never removed.
	if !hasShimOwnership(current, marker) {
		sink.Notef("%s: %s has no %q ownership header — leaving it untouched (rk only removes files it owns).\n", label, shimPath, marker)
		return nil
	}

	sink.Notef("%s: found the %s shim at %s.\n\n", label, name, shimPath)
	promptSuffix := fmt.Sprintf("Remove %s? [y/N] ", shimPath)
	ok, err := cons.authorizeWrite(sink.data, reader, label+": dry run — shim left in place (nothing removed).", promptSuffix)
	if err != nil {
		return err
	}
	if !ok {
		if !cons.dryRun {
			sink.Notef("%s: shim left in place (nothing removed).\n", label)
		}
		return nil
	}

	if err := os.Remove(shimPath); err != nil {
		return fmt.Errorf("%s: remove %s: %w", label, shimPath, err)
	}
	// Prune the now-possibly-empty shims dir; os.Remove refuses non-empty
	// directories, so this can never delete anything else (best effort).
	_ = os.Remove(filepath.Dir(shimPath))
	sink.Notef("%s: removed %s.\n", label, shimPath)
	return nil
}

// applyTmuxGuardPathBlocks upserts (install) or strips (uninstall) the
// marker-owned PATH block in each startup file, one diff + consent per file.
// A file already in the desired state is a no-op: silently skipped on
// uninstall (absence needs no narration), reported on install. A file whose
// marker block is malformed (begin without end) — or that cannot be READ at
// all (unreadable, or a directory occupying its path) — is refused with a
// skip note: rk cannot know what it would be modifying, so it touches nothing
// there and moves on to the other files (an unreadable ~/.zshenv must not
// stop ~/.bashrc from being processed). New files are created 0644; existing
// files keep their content around the block and their mode.
func applyTmuxGuardPathBlocks(sink outputSink, reader *bufio.Reader, home, zdotdir string, uninstall bool, cons consent) error {
	for _, path := range tmuxGuardStartupFiles(home, zdotdir) {
		current, err := readSkill(path)
		if err != nil {
			sink.Notef("tmux guard: %s: cannot read (%v) — leaving the file untouched and continuing with the other startup files.\n", path, err)
			continue
		}
		var next string
		var blockErr error
		if uninstall {
			next, blockErr = removeMarkerBlock(current, tmuxGuardBlockBegin, tmuxGuardBlockEnd)
		} else {
			next, blockErr = upsertMarkerBlock(current, tmuxGuardBlockBegin, tmuxGuardBlockEnd, tmuxGuardPathBlock)
		}
		if blockErr != nil {
			sink.Notef("tmux guard: %s: %v — leaving the file untouched (repair or remove the block by hand, then re-run).\n", path, blockErr)
			continue
		}
		if next == current {
			if !uninstall {
				sink.Notef("tmux guard: PATH block already present in %s — nothing to do.\n", path)
			}
			continue
		}

		// The whole-file current+next render survives only under --dry-run —
		// startup files are USER-authored, and echoing their full content back
		// for the short owned block is the worst of the three dumps. The honest
		// unit of change is exactly the marker-owned block (upsertMarkerBlock
		// replaces in position or appends; removeMarkerBlock strips exactly it),
		// so the summary shows that block and where it lands.
		if cons.dryRun {
			action := "add"
			if uninstall {
				action = "remove"
			}
			header := fmt.Sprintf("tmux guard: will %s the rk tmux guard PATH block in %s", action, path)
			renderArtifactDiff(cons.diffWriter(sink), header, current, next)
		} else if uninstall {
			fmt.Fprintf(cons.diffWriter(sink), "tmux guard: will remove the %d-line rk tmux guard PATH block from %s.\n", strings.Count(tmuxGuardPathBlock, "\n"), path)
		} else {
			// Placement uses the SAME detection upsertMarkerBlock acts on
			// (markerBlockBounds' trimmed-line match), so the wording can never
			// disagree with what the write does; a substring-based check could
			// (e.g. the marker appearing inside a non-marker line). The error
			// case is unreachable — a malformed block already hit blockErr above.
			placement := "appended at end"
			if _, _, found, _ := markerBlockBounds(strings.Split(current, "\n"), tmuxGuardBlockBegin, tmuxGuardBlockEnd); found {
				placement = "replaced in position"
			}
			out := cons.diffWriter(sink)
			fmt.Fprintf(out, "tmux guard: will add the rk tmux guard PATH block in %s (%s):\n", path, placement)
			for _, line := range strings.Split(strings.TrimSuffix(tmuxGuardPathBlock, "\n"), "\n") {
				fmt.Fprintf(out, "  %s\n", line)
			}
		}
		dryRunNote := fmt.Sprintf("tmux guard: dry run — %s not modified.", path)
		ok, err := cons.authorizeWrite(sink.data, reader, dryRunNote, "\nWrite these changes? [y/N] ")
		if err != nil {
			return err
		}
		if !ok {
			if !cons.dryRun {
				sink.Notef("tmux guard: skipped %s (no changes written).\n", path)
			}
			continue
		}

		mode := os.FileMode(0o644)
		if info, statErr := os.Stat(path); statErr == nil {
			mode = info.Mode().Perm()
		}
		// $ZDOTDIR may name a directory that does not exist yet (a common
		// dotfiles setup) — create it so the write cannot ENOENT-abort the
		// run. Deliberately after consent: dry-run and declined prompts must
		// leave the filesystem untouched.
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return fmt.Errorf("tmux guard: create %s: %w", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, []byte(next), mode); err != nil {
			return fmt.Errorf("tmux guard: write %s: %w", path, err)
		}
		sink.Notef("tmux guard: wrote %s.\n", path)
	}
	return nil
}

// --- gui display block (third managed artifact) --------------------------------

// The gui display block puts DISPLAY (and RK_GUI_SOCKET) into shells started
// inside tmux panes by eval'ing `rk gui env` at shell start. That is read-time
// derivation, never a push (Constitution §X): the display is the supervisor's
// @rk_gui_display stamp, already served by `rk gui env`, so nothing is stored
// in the file and turning the GUI on later needs no re-setup — the block is
// inert while off (`rk gui env` prints nothing and exits 1, so eval "" is a
// no-op). It lives in the SAME startup files as the guard PATH block
// (tmuxGuardStartupFiles) and reuses the PATH block's entire flow.
//
// The artifact is split in two, exactly like the tmux guard's PATH block and
// shim: a HOST-INDEPENDENT block in the startup files, and a PER-MACHINE
// pointer under ~/.local/share/rk/ that carries the absolute rk path. Startup
// files are commonly dotfile-synced across hosts whose Homebrew prefixes
// differ (/opt/homebrew vs /home/linuxbrew/.linuxbrew), so a block embedding
// the host path can never converge — every re-run on either host rewrote the
// other's block. A synced file may carry only relocatable content.

// guiDisplayBlockBegin/End delimit the marker-owned gui display block — the
// ownership contract of the other marker blocks: re-install replaces exactly
// the region between them, --uninstall removes exactly it, and a malformed
// region is refused. The marker TEXT is frozen — it matches blocks already
// installed on user machines, which is how the old absolute-path body is
// found and replaced in position.
const (
	guiDisplayBlockBegin = "# >>> rk gui display >>>"
	guiDisplayBlockEnd   = "# <<< rk gui display <<<"
)

// guiPointerShellPath is the pointer's path as the BLOCK spells it: $HOME is
// expanded by the shell at source time (deliberately — the block is
// home-relocatable), and the relative tail is the same constant the Go side
// resolves through guiPointerPath, so the two can never disagree.
const guiPointerShellPath = `"$HOME/` + rkBinRelDir + `/run-kit"`

// guiDisplayBlock is the full marker-owned block. Nothing in it is
// interpolated — it is byte-identical on every host, so a dotfile-synced
// startup file converges and re-runs are the "already present" no-op. The
// guards are load-bearing: $TMUX_PANE scopes the eval to tmux panes (the same
// gate the installed agent hooks use); ${DISPLAY-} keeps a real X session's
// DISPLAY (desktop Linux, SSH X-forwarding) untouched and skips the exec in
// nested shells; -x on the pointer keeps a missing or dangling pointer silent
// by construction (one stat per shell start) rather than by relying on the
// redirection to swallow the shell's exec-failure message; stderr is
// discarded so an off/unreachable GUI stays silent.
const guiDisplayBlock = guiDisplayBlockBegin + "\n" +
	`[ -n "$TMUX_PANE" ] && [ -z "${DISPLAY-}" ] && [ -x ` + guiPointerShellPath + ` ] && eval "$(` + guiPointerShellPath + ` gui env 2>/dev/null)"` + "\n" +
	guiDisplayBlockEnd + "\n"

// guiPointerPath is the per-machine pointer: a symlink at
// ~/.local/share/rk/bin/run-kit whose target is the
// resolveRkPath/validateHookPath-validated absolute rk path. The bin dir is a
// sibling of the shims dir and MUST stay off PATH: resolveRkPath prefers
// exec.LookPath("run-kit"), so a pointer on PATH would resolve to itself on
// the next re-run and the link would loop. rk only ever writes a symlink
// here, so "is a symlink" is the ownership test — a regular file or directory
// at this path is the user's and is never touched.
func guiPointerPath(home string) string {
	return selfpath.LauncherFor(home)
}

// applyGuiDisplayBlocks installs (the gated block upsert, gated on the launcher
// step's verdict) or uninstalls (block strip, then pointer removal) the gui
// display artifact.
// Install gating mirrors the PATH block ↔ shim rule, for the same reason: a
// block that execs the pointer path in front of a foreign file would run a
// non-rk executable from every pane shell's startup, and in front of nothing
// it would be silently inert — so the block is written only when the pointer
// is in place (freshly linked, already current, or a dry-run previewing the
// link). The gate must hold on RE-install too: a foreign non-symlink at the
// pointer path is untrusted, so any block a previous install left behind is
// stripped (the block's own -x check would pass on the foreign file). A
// declined write is different — the pointer there is still an rk-owned
// symlink, stale or dangling, so an existing block stays. The block is
// independent of the tmux SHIM's outcome. Uninstall keeps the pieces
// independent: a declined pointer removal never skips the block strip and
// vice versa. The strip runs first so a shell starting mid-uninstall never
// execs a vanished target (the -x guard covers the window anyway).
//
// The pointer's removal is additionally gated on the hooks step's outcome: the
// hook line gig installed may exec the launcher, so the pointer comes off only
// when those entries are confirmed gone — a declined, failed or unverifiable
// gig removal keeps it, with the reason.
func applyGuiDisplayBlocks(sink outputSink, reader *bufio.Reader, home, zdotdir string, pointerState guiPointerState, uninstall bool, cons consent, hooks hooksStepResult) error {
	if uninstall {
		if err := applyGuiDisplayStartupBlocks(sink, reader, home, zdotdir, true, cons); err != nil {
			return err
		}
		if !hooks.gigEntriesGone {
			sink.Notef("launcher: keeping the pointer at %s — %s.\n", guiPointerPath(home), hooks.keepWhy)
			return nil
		}
		return removeLauncherPointer(sink, reader, home, cons)
	}
	//exhaustive:enforce
	switch pointerState {
	case guiPointerInPlace:
		return applyGuiDisplayStartupBlocks(sink, reader, home, zdotdir, false, cons)
	case guiPointerForeign:
		sink.Notef("gui display: skipping the startup-file block (the pointer is not in place).\n")
		return applyGuiDisplayStartupBlocks(sink, reader, home, zdotdir, true, cons)
	case guiPointerDeclined:
		sink.Notef("gui display: skipping the startup-file block (the pointer is not in place).\n")
	}
	return nil
}

// guiPointerState is installLauncherPointer's verdict on the pointer path,
// for block-writing purposes.
type guiPointerState int

const (
	// guiPointerDeclined: the user declined the link/relink (or an rk-owned
	// symlink could not be written). Whatever is at the path is still rk's.
	guiPointerDeclined guiPointerState = iota
	// guiPointerInPlace: freshly linked, already current, or a dry-run
	// previewing the link — safe to write the block.
	guiPointerInPlace
	// guiPointerForeign: a non-symlink occupies the path; rk never touches
	// it and a block must not exec it.
	guiPointerForeign
)

// installLauncherPointer links the launcher path → target (the resolved Cellar
// binary — EvalSymlinks of the validated stable path, so the launcher stays
// live while brew's stable symlink dangles mid-upgrade). An already-current
// symlink is a reported no-op; a symlink with any other target (a moved
// install, a dangling brew-rename leftover, an older rk install's stable-path
// target) is relinked on consent; a
// non-symlink at the path is foreign and left untouched. The link is replaced
// atomically (temp symlink in the same dir + rename) so a shell starting
// mid-update never sees a missing pointer, and the bin dir is created only
// AFTER consent so dry-run and declined prompts leave the filesystem
// untouched. target has already been validated by validateHookPath.
//
// The returned state tells the caller whether a block may be written
// (guiPointerInPlace), must be withheld but an existing one left alone
// (guiPointerDeclined), or must be withheld AND an existing one stripped
// (guiPointerForeign).
func installLauncherPointer(sink outputSink, reader *bufio.Reader, home, target string, cons consent) (guiPointerState, error) {
	linkPath := guiPointerPath(home)
	current, exists, foreign, err := guiPointerProbe(linkPath)
	if err != nil {
		return guiPointerDeclined, err
	}
	if foreign {
		sink.Notef("launcher: %s exists and is not a symlink — leaving it untouched (rk only replaces pointers it owns).\n", linkPath)
		return guiPointerForeign, nil
	}
	if exists && current == target {
		sink.Notef("launcher: pointer already links %s -> %s — nothing to do.\n", linkPath, target)
		return guiPointerInPlace, nil
	}

	out := cons.diffWriter(sink)
	if exists {
		fmt.Fprintf(out, "launcher: will relink %s -> %s (currently -> %s).\n", linkPath, target, current)
	} else {
		fmt.Fprintf(out, "launcher: will link %s -> %s.\n", linkPath, target)
	}
	dryRunNote := fmt.Sprintf("launcher: dry run — %s not written.", linkPath)
	ok, err := cons.authorizeWrite(sink.data, reader, dryRunNote, "\nWrite the pointer? [y/N] ")
	if err != nil {
		return guiPointerDeclined, err
	}
	if !ok {
		if cons.dryRun {
			// Nothing was written, but the dry run previews the full install —
			// report "in place" so the block preview follows, matching what a
			// consented run would do (the shim's dry-run posture).
			return guiPointerInPlace, nil
		}
		sink.Notef("launcher: skipped (no pointer written).\n")
		return guiPointerDeclined, nil
	}

	// Re-probe right before the write: the prompt above may have been pending
	// for a while, and rename would clobber whatever now sits at the path. A
	// non-symlink that appeared meanwhile is the user's — refuse, never replace.
	// A symlink whose state moved meanwhile (a concurrent rk re-pointing the
	// launcher mid-upgrade) wins too: committing the stale target captured
	// before the prompt could re-pin an old or already-deleted keg.
	freshCurrent, freshExists, foreign, err := guiPointerProbe(linkPath)
	if err != nil {
		return guiPointerDeclined, err
	}
	switch {
	case foreign:
		sink.Notef("launcher: %s changed to a non-symlink while the prompt was pending — leaving it untouched (rk only replaces pointers it owns).\n", linkPath)
		return guiPointerForeign, nil
	case !freshExists && exists:
		sink.Notef("launcher: %s was removed while the prompt was pending — leaving it absent.\n", linkPath)
		return guiPointerDeclined, nil
	case freshExists && freshCurrent == target:
		sink.Notef("launcher: pointer already links %s -> %s — nothing to do.\n", linkPath, target)
		return guiPointerInPlace, nil
	case freshExists && freshCurrent != current:
		sink.Notef("launcher: %s was re-pointed while the prompt was pending (now -> %s) — leaving the newer pointer untouched.\n", linkPath, freshCurrent)
		return guiPointerInPlace, nil
	}
	if err := os.MkdirAll(filepath.Dir(linkPath), 0o755); err != nil {
		return guiPointerDeclined, fmt.Errorf("launcher: create %s: %w", filepath.Dir(linkPath), err)
	}
	if err := selfpath.ReplaceSymlink(target, linkPath); err != nil {
		return guiPointerDeclined, fmt.Errorf("launcher: link %s: %w", linkPath, err)
	}
	sink.Notef("launcher: linked %s -> %s.\n", linkPath, target)
	return guiPointerInPlace, nil
}

// guiPointerProbe classifies what sits at the pointer path: absent
// (exists=false), an rk-owned symlink (exists=true, target in current), or a
// foreign non-symlink (foreign=true). Lstat, never Stat — a dangling symlink
// is still rk's.
func guiPointerProbe(linkPath string) (current string, exists, foreign bool, err error) {
	info, err := os.Lstat(linkPath)
	if err != nil {
		if os.IsNotExist(err) {
			return "", false, false, nil
		}
		return "", false, false, fmt.Errorf("launcher: stat %s: %w", linkPath, err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return "", true, true, nil
	}
	current, err = os.Readlink(linkPath)
	if err != nil {
		return "", true, false, fmt.Errorf("launcher: readlink %s: %w", linkPath, err)
	}
	return current, true, false, nil
}

// removeLauncherPointer removes an rk-owned pointer on --uninstall. An
// absent pointer is silent (a machine that never installed it must see zero
// output); a non-symlink at the path is left untouched with a note; a symlink
// is removed on consent, and the bin dir is pruned afterwards if empty (best
// effort — os.Remove refuses non-empty directories, and the prune runs only
// when the parent is a REAL directory: a user's symlink named bin/ would
// otherwise be removed as an ordinary entry).
func removeLauncherPointer(sink outputSink, reader *bufio.Reader, home string, cons consent) error {
	linkPath := guiPointerPath(home)
	info, err := os.Lstat(linkPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		sink.Notef("launcher: %s: cannot stat (%v) — leaving it untouched (repair or remove it by hand, then re-run).\n", linkPath, err)
		return nil
	}
	if info.Mode()&os.ModeSymlink == 0 {
		sink.Notef("launcher: %s is not a symlink — leaving it untouched (rk only removes pointers it owns).\n", linkPath)
		return nil
	}

	sink.Notef("launcher: found the rk pointer at %s.\n\n", linkPath)
	promptSuffix := fmt.Sprintf("Remove %s? [y/N] ", linkPath)
	ok, err := cons.authorizeWrite(sink.data, reader, "launcher: dry run — pointer left in place (nothing removed).", promptSuffix)
	if err != nil {
		return err
	}
	if !ok {
		if !cons.dryRun {
			sink.Notef("launcher: pointer left in place (nothing removed).\n")
		}
		return nil
	}
	if err := os.Remove(linkPath); err != nil {
		return fmt.Errorf("launcher: remove %s: %w", linkPath, err)
	}
	if fi, err := os.Lstat(filepath.Dir(linkPath)); err == nil && fi.IsDir() {
		_ = os.Remove(filepath.Dir(linkPath))
	}
	sink.Notef("launcher: removed %s.\n", linkPath)
	return nil
}

// applyGuiDisplayStartupBlocks upserts (install) or strips (uninstall) the
// marker-owned gui display block in each startup file, one diff + consent per
// file — the applyTmuxGuardPathBlocks flow verbatim: per-file tolerant read,
// malformed-block refusal with a skip note, "already present" no-op note on
// install, silence on uninstall when absent, full diff on --dry-run (a
// one-line summary plus the block lines otherwise), consent through
// authorizeWrite, and a mode-preserving write with the parent MkdirAll'd only
// after consent.
func applyGuiDisplayStartupBlocks(sink outputSink, reader *bufio.Reader, home, zdotdir string, uninstall bool, cons consent) error {
	block := guiDisplayBlock
	for _, path := range tmuxGuardStartupFiles(home, zdotdir) {
		current, err := readSkill(path)
		if err != nil {
			sink.Notef("gui display: %s: cannot read (%v) — leaving the file untouched and continuing with the other startup files.\n", path, err)
			continue
		}
		var next string
		var blockErr error
		if uninstall {
			next, blockErr = removeMarkerBlock(current, guiDisplayBlockBegin, guiDisplayBlockEnd)
		} else {
			next, blockErr = upsertMarkerBlock(current, guiDisplayBlockBegin, guiDisplayBlockEnd, block)
		}
		if blockErr != nil {
			sink.Notef("gui display: %s: %v — leaving the file untouched (repair or remove the block by hand, then re-run).\n", path, blockErr)
			continue
		}
		if next == current {
			if !uninstall {
				sink.Notef("gui display: block already present in %s — nothing to do.\n", path)
			}
			continue
		}

		// The honest unit of change is exactly the marker-owned block: the full
		// file bodies render only under --dry-run (the requested preview);
		// elsewhere the summary shows the block and where it lands.
		if cons.dryRun {
			action := "add"
			if uninstall {
				action = "remove"
			}
			header := fmt.Sprintf("gui display: will %s the rk gui display block in %s", action, path)
			renderArtifactDiff(cons.diffWriter(sink), header, current, next)
		} else if uninstall {
			fmt.Fprintf(cons.diffWriter(sink), "gui display: will remove the %d-line rk gui display block from %s.\n", strings.Count(block, "\n"), path)
		} else {
			// Placement uses the SAME detection upsertMarkerBlock acts on (see
			// the PATH block's wording note); the error case is unreachable — a
			// malformed block already hit blockErr above.
			placement := "appended at end"
			if _, _, found, _ := markerBlockBounds(strings.Split(current, "\n"), guiDisplayBlockBegin, guiDisplayBlockEnd); found {
				placement = "replaced in position"
			}
			out := cons.diffWriter(sink)
			fmt.Fprintf(out, "gui display: will add the rk gui display block in %s (%s):\n", path, placement)
			for _, line := range strings.Split(strings.TrimSuffix(block, "\n"), "\n") {
				fmt.Fprintf(out, "  %s\n", line)
			}
		}
		dryRunNote := fmt.Sprintf("gui display: dry run — %s not modified.", path)
		ok, err := cons.authorizeWrite(sink.data, reader, dryRunNote, "\nWrite these changes? [y/N] ")
		if err != nil {
			return err
		}
		if !ok {
			if !cons.dryRun {
				sink.Notef("gui display: skipped %s (no changes written).\n", path)
			}
			continue
		}

		mode := os.FileMode(0o644)
		if info, statErr := os.Stat(path); statErr == nil {
			mode = info.Mode().Perm()
		}
		// $ZDOTDIR may name a directory that does not exist yet — created after
		// consent so dry-run and declined prompts leave the filesystem untouched.
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return fmt.Errorf("gui display: create %s: %w", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, []byte(next), mode); err != nil {
			return fmt.Errorf("gui display: write %s: %w", path, err)
		}
		sink.Notef("gui display: wrote %s.\n", path)
	}
	return nil
}

// --- generic JSON helpers -------------------------------------------------------

// asMap returns v as a map[string]any, or nil if it is not one.
func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

// asSlice returns v as a []any, or nil if it is not one.
func asSlice(v any) []any {
	s, _ := v.([]any)
	return s
}

// cloneJSONMap deep-copies a JSON-shaped map (objects/arrays/scalars) via a
// marshal round-trip, so mutating the clone never touches the original (used to
// compute the "proposed" side of the diff without disturbing "current").
func cloneJSONMap(m map[string]any) map[string]any {
	data, err := json.Marshal(m)
	if err != nil {
		return map[string]any{}
	}
	out, err := decodeJSONObject(data)
	if err != nil || out == nil {
		return map[string]any{}
	}
	return out
}

// mustMarshalIndent renders a settings map as stable, indented JSON for the diff
// (map keys are sorted by encoding/json, so output is deterministic).
func mustMarshalIndent(m map[string]any) string {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Sprintf("<unmarshalable: %v>", err)
	}
	return string(data)
}
