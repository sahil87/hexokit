package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"hexokit/internal/cron"
	"hexokit/internal/mcp"
	"hexokit/internal/tmux"

	"github.com/spf13/cobra"
)

// rk cron — the scheduling-substrate command family (docs/specs/cron.md):
// durable per-server cron entries plus the invoker verb. The entry-file-scoped
// verbs (add, edit, list, rm, mute, pin) resolve one tmux server — the entry
// file's
// slug — via the family's persistent -L/--server flag; `tick` is the exception:
// cron.Tick sweeps every live server by design, so it rejects an explicitly-set
// -L rather than silently ignoring it (the muxRejectInheritedServerFlag
// posture). Server resolution order mirrors `rk mux`: -L wins, else the
// caller's own server derived from the original $TMUX socket basename, else the
// default server. The resolved name MUST pass cron.ValidSlug before any entry
// path is built — slugs are tmux socket names, and the closed alphabet is what
// keeps a crafted socket name from traversing the state dir.

func newCronCmd() *cobra.Command {
	var serverFlag string
	cmd := &cobra.Command{
		Use:   "cron",
		Short: "Scheduled agent prompts (add, edit, list, rm, mute, pin, tick)",
		Long: "Durable, server-scoped cron entries for agent panes: `add` records an " +
			"entry (a prompt plus a schedule — `--every`, `--idle-every`, `--backoff`, " +
			"`--cron`, or a one-shot with `--in`, `--at`, or `--once --wake-on plan-done --group <name>`, which fires once and is then removed) " +
			"in the resolved server's intent file, auto-capturing the caller's pane " +
			"as creator and default target. With an explicit target, --target-server " +
			"can name another tmux server on the same machine. In respawn argv, {server} " +
			"is the tmux server the target lives on, the entry's own unless --target-server names another. " +
			"--fresh-after lets a one-shot with a role target and a respawn command restart an idle agent before delivery. " +
			"This is not a system cron. The prompt is text for an agent — at fire time " +
			"rk types it into the target agent's chat through the injection engine " +
			"and presses Enter, exactly as if a person had typed it; it is never run " +
			"as a command — to run a command, ask the agent to run it. `list` prints " +
			"the entries and their last " +
			"delivery, derived from disk only (no tmux probes); `edit` changes one " +
			"entry's schedule or policies in place (target and creator are " +
			"immutable); `rm`, `mute`, and " +
			"`pin` mutate one entry by id; `tick` runs one evaluation sweep across " +
			"every live server — flock-guarded, idempotent, safe to invoke " +
			"repeatedly. Entry files live under $XDG_STATE_HOME/hexokit/cron/, keyed " +
			"by tmux server name: -L wins, else your own server (from $TMUX), else " +
			"the default server. Agent briefing: `xk skill cron`.",
	}
	cmd.PersistentFlags().StringVarP(&serverFlag, "server", "L", "",
		"tmux server name (entry-file-scoped verbs: add/edit/list/rm/mute/pin; default: the caller's own server from $TMUX, else the default server)")
	cmd.AddCommand(
		newCronAddCmd(),
		newCronEditCmd(),
		newCronListCmd(),
		newCronRmCmd(),
		newCronMuteCmd(),
		newCronPinCmd(),
		newCronTickCmd(),
	)
	return cmd
}

func cronServerFlagValue(cmd *cobra.Command) string {
	if cmd == nil {
		return ""
	}
	v, _ := cmd.Flags().GetString("server")
	return v
}

// cronRejectInheritedServerFlag refuses an explicitly-set inherited -L/--server
// on `tick`: the sweep is all-live-servers by design, so silently ignoring the
// flag would read as a server-scoped run while operating globally. Keyed on
// the flag's Changed state so an unset flag never fires.
func cronRejectInheritedServerFlag(cmd *cobra.Command) error {
	f := cmd.InheritedFlags().Lookup("server")
	if f == nil || !f.Changed {
		return nil
	}
	return usageError(fmt.Errorf("--server (-L) does not apply to %q — tick sweeps every live server", cmd.CommandPath()))
}

// cronOriginalTMUXFn is the $TMUX seam (the mux.go pattern): internal/tmux's
// init() strips $TMUX from the process, so the captured OriginalTMUX is fixed
// at package-init time and cannot be varied with t.Setenv.
var cronOriginalTMUXFn = func() string { return tmux.OriginalTMUX }

// cronDirFn is the cron-state-dir seam; tests redirect it to a temp dir.
var cronDirFn = cron.DefaultDir

// cronServer resolves the tmux server whose entry file the verb targets: -L
// wins; else the caller's own server derived from the original $TMUX socket
// basename; else the default server.
func cronServer(cmd *cobra.Command) string {
	if s := cronServerFlagValue(cmd); s != "" {
		return s
	}
	if mcp.IsToolChild(cmdContext(cmd)) {
		return "default"
	}
	tmuxEnv := cronOriginalTMUXFn()
	if tmuxEnv == "" {
		return "default"
	}
	socket := tmuxEnv
	if i := strings.IndexByte(socket, ','); i >= 0 {
		socket = socket[:i]
	}
	if socket == "" {
		return "default"
	}
	return filepath.Base(socket)
}

// cronSlug resolves the server and validates it as a cron file slug before any
// path is built (a validated slug can never traverse the state dir).
func cronSlug(cmd *cobra.Command) (string, error) {
	slug := cronServer(cmd)
	if !cron.ValidSlug(slug) {
		return "", fmt.Errorf("invalid server slug %q (slugs match ^[A-Za-z0-9_-]+$; pass -L with a tmux socket name)", slug)
	}
	return slug, nil
}

// cronDir resolves the cron state root through the seam.
func cronDir() (string, error) {
	return cronDirFn()
}

// cronScheduleSummary renders a schedule for the list table and add
// confirmation ("every 1h" / "backoff 1m→30m" / "cron <expr> (catch-up once)" /
// "once <RFC 3339 local time>").
func cronScheduleSummary(entry cron.Entry) string {
	if entry.IsPlanSubscription() {
		return "once on plan-done " + entry.WakeOn.Group
	}
	s := entry.Schedule
	switch s.Kind {
	case cron.ScheduleEvery:
		return "every " + cronDurationShort(s.Interval.Duration)
	case cron.ScheduleBackoff:
		return fmt.Sprintf("backoff %s→%s", cronDurationShort(s.Min.Duration), cronDurationShort(s.Max.Duration))
	case cron.ScheduleCron:
		if s.CatchUp == cron.CatchUpOnce {
			return "cron " + s.Expr + " (catch-up once)"
		}
		return "cron " + s.Expr
	case cron.ScheduleOnce:
		return "once " + time.Unix(s.At, 0).Format(time.RFC3339)
	}
	return s.Kind
}

// cronDurationShort renders a duration compactly (1h, 30m, 1m30s, 90s); the
// shared formatter lives in internal/cron beside the log outcomes that use it.
func cronDurationShort(d time.Duration) string { return cron.DurationShort(d) }

// cronLoopTargetLabel is the target column of a target-less loop entry.
const cronLoopTargetLabel = "operator loop"

// cronEntryTargetSummary renders an entry's target column: the loop entry has
// no target, so it reads as its kind.
func cronEntryTargetSummary(e cron.Entry, slug string) string {
	if e.IsLoop() {
		return cronLoopTargetLabel
	}
	return cronTargetSummary(e.Target, slug)
}

// cronTargetSummary renders a target for the list table and add confirmation
// ("role:operator" / "pane:%12" / "session:<id>").
func cronTargetSummary(t cron.Target, slug string) string {
	var summary string
	switch t.Kind {
	case cron.TargetRole:
		summary = "role:" + t.Role
	case cron.TargetSession:
		summary = "session:" + t.Session
	case cron.TargetPane:
		summary = "pane:" + t.Pane
	default:
		return t.Kind
	}
	if server := t.ForeignServer(slug); server != "" {
		summary += "@" + server
	}
	return summary
}
