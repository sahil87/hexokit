package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"hexokit/internal/cron"
	"hexokit/internal/tmux"

	"github.com/spf13/cobra"
)

// rk cron add <prompt> — record one cron entry in the resolved server's
// intent file. Exactly one schedule flag is required: --every <dur>,
// --idle-every <dur> (sugar for a flat backoff ladder, min = max), bare
// --backoff (a ladder keyed on the target pane's idle epoch, min/max
// refinable), --cron "<expr>" (a 5-field expression in the daemon's local
// time, validated at add time; --catch-up once fires once late after a gap),
// or the one-shot pair --in <dur> / --at <RFC 3339 time> (fires once; the
// entry is then removed). --in is resolved to an absolute time here, so a
// daemon restart never moves it.
// Inside a tmux pane the creator is auto-captured ($TMUX_PANE + now, plus the
// pane's agent-session ref when one is stamped) and the target defaults down
// the ladder: the caller window's role when it carries any @rk_win_role, else
// the caller pane's agent session, else the caller's own pane; explicit
// --role/--session/--pane (mutually exclusive) override. Outside tmux an
// explicit target flag is required — a typed command must not guess a target.
// The write goes through cron.Add only (atomic read-modify-write, id
// generation, per-entry validation — a corrupt file refuses to mutate).

// cronAddNameMaxRunes caps the derived --name default (a prompt prefix).
const cronAddNameMaxRunes = 40

var (
	cronAddEvery        time.Duration
	cronAddIdleEvery    time.Duration
	cronAddBackoff      bool
	cronAddCronExpr     string
	cronAddCatchUp      string
	cronAddIn           time.Duration
	cronAddAt           string
	cronAddOnce         bool
	cronAddGroup        string
	cronAddMin          time.Duration
	cronAddMax          time.Duration
	cronAddName         string
	cronAddDeliver      string
	cronAddIfAbsent     string
	cronAddRespawn      []string
	cronAddFreshAfter   time.Duration
	cronAddPinned       bool
	cronAddRole         string
	cronAddPane         string
	cronAddSession      string
	cronAddTargetServer string
	cronAddJSON         bool
	cronAddWakeOn       string
	cronAddWakeScope    string
	cronAddWakeDebounce time.Duration
)

// cronAddReceipt is the --json success document: exactly the four fields the
// human line prints, as the same strings (schedule/target via the summary
// helpers).
type cronAddReceipt struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Schedule string `json:"schedule"`
	Target   string `json:"target"`
}

var cronAddCmd = &cobra.Command{
	Use:   `add <prompt> --every <dur> | --idle-every <dur> | --backoff | --cron "<expr>" | --in <dur> | --at <time> | --once --wake-on plan-done --group <name>`,
	Short: "Add a cron entry to the server's intent file",
	Long: "Add a cron entry delivering <prompt> on a schedule. The prompt is text for an " +
		"agent, not a command: at fire time rk types it into the target agent's chat through the " +
		"injection engine and presses Enter, exactly as if a person had typed it; " +
		"it is never run as a command — to run a command, ask the agent to run it. " +
		"Exactly one schedule flag is required: --every <dur> (a positive Go " +
		"duration like 1h or 90s), --idle-every <dur> (fire every <dur> of agent " +
		"quiet — a flat backoff ladder, min = max; unlike --every, the count " +
		"restarts on genuine activity and the clock's own deliveries never " +
		"restart it), --backoff (a backoff ladder keyed on the target " +
		"pane's idle epoch — resets on genuine activity, continues otherwise; " +
		"60s→30m by default, refine with --min/--max), --cron \"<expr>\" (a " +
		"5-field expression in the daemon's local time, validated at add time; " +
		"--catch-up once fires once late after a gap), or a one-shot: --in <dur> " +
		"(once, that long from now) or --at <time> (once, at an RFC 3339 time " +
		"such as 2026-12-06T09:25:00+05:30, which must be in the future), or --once --wake-on plan-done --group <name>. " +
		"plan-done means every item of the group finished its pipeline (PRs ready for review, not merged). " +
		"A one-shot fires one time and its entry is then removed; the delivery " +
		"log keeps the record. If no tick ran when its time passed, it fires " +
		"late on the next tick. The first final outcome consumes it, including a " +
		"failed send, a skip-if-busy drop and a skipped absent target. A pending " +
		"respawn receipt keeps the one-shot due for delivery to the revived agent. " +
		"Run inside a tmux " +
		"pane, the creator is auto-captured from $TMUX_PANE and the target defaults " +
		"to your window's role when it carries any @rk_win_role, else your " +
		"pane's agent session, else your own pane; --role <role>, --session <ref>, " +
		"or --pane %N override (mutually exclusive). Outside tmux, --role, " +
		"--session, or --pane is required. With an explicit target, --target-server " +
		"names the tmux server on the same machine where the target lives. " +
		"--name defaults to a prompt prefix; " +
		"--deliver (immediate | when-idle | skip-if-busy) and --if-absent are " +
		"validated at add time and enforced at fire time. --deliver defaults " +
		"to immediate, and to when-idle for a one-shot, which is then held " +
		"until the agent is idle with no time limit. Timed one-shots do not take --wake-on. " +
		"--wake-on agent-state-change adds the reactive channel: the entry also fires " +
		"when an agent in scope goes waiting/idle or vanishes, in addition to " +
		"the schedule; --wake-scope sets the fingerprint scope (server) and " +
		"--wake-debounce holds the fire after the entry's own newest delivery " +
		"(default 60s), so a burst coalesces into one fire. " +
		"With --if-absent respawn, repeat --respawn <arg> to give " +
		"the command that brings the target back (one argv element per " +
		"occurrence; the exact text {server} in any element is replaced with the " +
		"tmux server the target lives on at fire time, the entry's own unless " +
		"--target-server names another) — required for role and " +
		"pane targets, optional for session targets (which default to resuming " +
		"the closed session).",
	Example: `  xk cron add "check PRs" --every 1h
  xk cron add "wake up" --idle-every 3m
  xk cron add "tick" --backoff --min 2m --max 30m
  xk cron add "nightly" --cron "0 3 * * *" --role operator
  xk cron add "morning digest" --cron "0 9 * * *" --deliver skip-if-busy
  xk cron add "re-check the deploy and report" --in 20m --role operator
  xk cron add "standup in five" --at 2026-12-06T09:25:00+05:30
  xk cron add "Review the auth plan PRs" --once --wake-on plan-done --group auth --role operator
  xk cron add "Review the auth plan PRs" --in 20m --role conductor --target-server home -L work
  xk cron add "The auth plan finished." --once --wake-on plan-done --group auth --role conductor --target-server rk-daemon --if-absent respawn --respawn rk --respawn conductor --fresh-after 1h -L work
  xk cron add "anything waiting on me? one line" --backoff --min 3m --max 24m --wake-on agent-state-change --deliver skip-if-busy --session 4fe2abc-1c3b-4f7e-9a2d-8b5c4e1f0a37 --if-absent respawn
  xk cron add "follow up" --every 2h --session 4fe2abc-1c3b-4f7e-9a2d-8b5c4e1f0a37`,
	Args: usageArgs(cobra.ExactArgs(1)),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runCronAdd(cmd, args[0])
	},
}

func init() {
	f := cronAddCmd.Flags()
	f.DurationVar(&cronAddEvery, "every", 0, "Fire on a fixed interval (Go duration, e.g. 1h, 90s)")
	f.DurationVar(&cronAddIdleEvery, "idle-every", 0, "Fire every <dur> of agent quiet: <dur> after the target pane last went idle for a reason other than the clock, then every <dur> while it stays idle (a flat backoff ladder, min = max)")
	f.BoolVar(&cronAddBackoff, "backoff", false, "Fire on a backoff ladder keyed on the target pane's idle epoch — resets on genuine activity, continues otherwise (60s→30m by default; refine with --min/--max)")
	f.StringVar(&cronAddCronExpr, "cron", "", "Fire on a 5-field cron expression (daemon local time, validated at add time)")
	f.StringVar(&cronAddCatchUp, "catch-up", "", "With --cron: fire once late after a gap (only: once)")
	f.DurationVar(&cronAddIn, "in", 0, "Fire once, this long from now (Go duration, e.g. 20m); the entry is then removed")
	f.StringVar(&cronAddAt, "at", "", "Fire once at this RFC 3339 time (e.g. 2026-12-06T09:25:00+05:30); the entry is then removed")
	f.BoolVar(&cronAddOnce, "once", false, "Fire once on --wake-on plan-done for --group <name>")
	f.StringVar(&cronAddGroup, "group", "", "Autopilot queue group (required with --wake-on plan-done)")
	f.DurationVar(&cronAddMin, "min", time.Minute, "Backoff ladder minimum gap (with --backoff)")
	f.DurationVar(&cronAddMax, "max", 30*time.Minute, "Backoff ladder maximum gap (with --backoff)")
	f.StringVar(&cronAddName, "name", "", "Display name (default: a prompt prefix)")
	f.StringVar(&cronAddDeliver, "deliver", "", "Delivery policy: immediate|when-idle|skip-if-busy (default immediate; when-idle for a one-shot)")
	f.StringVar(&cronAddIfAbsent, "if-absent", cron.IfAbsentSkip, "Absent-target policy: skip|notify|respawn")
	f.StringArrayVar(&cronAddRespawn, "respawn", nil, "With --if-absent respawn: one argv element per occurrence (repeatable). {server} is the target's tmux server, the entry's own unless --target-server names another")
	f.DurationVar(&cronAddFreshAfter, "fresh-after", 0, "Restart the target first when it has been idle at least this long (one-shot, role target, --if-absent respawn); 1h matches Claude Code's prompt-cache lifetime")
	f.BoolVar(&cronAddPinned, "pinned", false, "Pin the entry (exempt from orphan expiry)")
	f.StringVar(&cronAddRole, "role", "", "Target a server role (the @rk_win_role value, e.g. operator)")
	f.StringVar(&cronAddPane, "pane", "", "Target a pane id (%N)")
	f.StringVar(&cronAddSession, "session", "", "Target an agent session ref (e.g. 4fe2abc-…)")
	f.StringVar(&cronAddTargetServer, "target-server", "", "Resolve and deliver an explicit target on this tmux server (same machine)")
	f.BoolVar(&cronAddJSON, "json", false, "Emit the machine-readable envelope (exactly one JSON document on stdout)")
	f.StringVar(&cronAddWakeOn, "wake-on", "", "agent-state-change: also fire on an actionable agent-state edge. plan-done: every item of --group finished its pipeline (PRs ready for review, not merged)")
	f.StringVar(&cronAddWakeScope, "wake-scope", cron.WakeScopeServer, "Fingerprint scope for --wake-on (only: server)")
	f.DurationVar(&cronAddWakeDebounce, "wake-debounce", cronWakeDebounceDefault, "Hold a --wake-on fire this long after the entry's own newest delivery")
}

// Seams so runCronAdd is testable without a live tmux server: the clock, the
// caller's pane, the caller-window role read, and the caller-pane session read.
var (
	cronNowFn      = time.Now
	cronTmuxPaneFn = func() string { return os.Getenv("TMUX_PANE") }
	// cronWindowRoleFn resolves the pane's window and reads its role option.
	// Any failure degrades the add down the capture ladder — the caller IS
	// the pane, so that fallback never guesses.
	cronWindowRoleFn = func(ctx context.Context, paneID, server string) (string, error) {
		windowID, err := tmux.WindowIDForPane(ctx, paneID, server)
		if err != nil {
			return "", err
		}
		return tmux.GetWindowOption(ctx, windowID, server, tmux.RoleOption)
	}
	// cronPaneSessionFn reads the pane's agent-session option and returns the
	// parsed ref half ("" when unset or unparseable — tolerance, not error).
	// A read failure degrades session capture the same way the role read
	// degrades role capture: a note, then the next rung.
	cronPaneSessionFn = func(ctx context.Context, paneID, server string) (string, error) {
		raw, err := tmux.GetPaneOption(ctx, paneID, server, tmux.AgentSessionOption)
		if err != nil {
			return "", err
		}
		_, ref := tmux.ParseAgentSessionRef(raw)
		return ref, nil
	}
)

// cronAddTimeout bounds the auto-capture option reads (the only subprocesses
// the verb spawns; the write itself is local disk).
const cronAddTimeout = 5 * time.Second

func runCronAdd(cmd *cobra.Command, payload string) error {
	schedule, err := cronAddSchedule(cmd)
	if err != nil {
		return err
	}
	if cmd.Flags().Changed("target-server") {
		if !cron.ValidSlug(cronAddTargetServer) {
			return usageError(fmt.Errorf("invalid --target-server value %q: use letters, digits, underscores, or hyphens", cronAddTargetServer))
		}
		if cronAddRole == "" && cronAddSession == "" && cronAddPane == "" {
			return usageError(fmt.Errorf("--target-server requires an explicit --role, --session, or --pane"))
		}
	}
	deliver, err := cronAddDeliverPolicy(cmd, schedule)
	if err != nil {
		return err
	}
	if err := cronAddValidateEnum("--if-absent", cronAddIfAbsent, cron.IfAbsentSkip, cron.IfAbsentNotify, cron.IfAbsentRespawn); err != nil {
		return err
	}
	if cmd.Flags().Changed("fresh-after") && cronAddFreshAfter <= 0 {
		return usageError(fmt.Errorf("--fresh-after must be a positive duration"))
	}
	wakeOn, err := cronAddWakeFromFlags(cmd, schedule)
	if err != nil {
		return err
	}

	parent := cmd.Context()
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, cronAddTimeout)
	defer cancel()

	slug, err := cronSlug()
	if err != nil {
		return err
	}
	sink := newSink(cmd)
	target, createdBy, err := cronAddTarget(ctx, slug, sink)
	if err != nil {
		return err
	}
	target.Server = cronAddTargetServer

	name := cronAddName
	if name == "" {
		name = truncateRunes(payload, cronAddNameMaxRunes)
	}

	// An empty --respawn set is the unset case — the entry file omits the key.
	respawn := cronAddRespawn
	if len(respawn) == 0 {
		respawn = nil
	}
	intent := cron.Entry{
		Name:       name,
		Schedule:   schedule,
		Target:     target,
		Payload:    payload,
		Deliver:    deliver,
		IfAbsent:   cronAddIfAbsent,
		Respawn:    respawn,
		FreshAfter: cron.Duration{Duration: cronAddFreshAfter},
		Pinned:     cronAddPinned,
		WakeOn:     wakeOn,
		CreatedBy:  createdBy,
	}
	if err := cron.ValidateFreshIntent(intent); err != nil {
		return usageError(err)
	}
	if len(respawn) > 0 && intent.IfAbsent != cron.IfAbsentRespawn {
		return usageError(fmt.Errorf("--respawn only applies with --if-absent respawn"))
	}
	if err := cron.ValidateRespawnIntent(intent); err != nil {
		return usageError(fmt.Errorf("%w — pass repeatable --respawn <arg>", err))
	}
	dir, err := cronDir()
	if err != nil {
		return err
	}
	entry, err := cron.Add(dir, slug, intent)
	if err != nil {
		return err
	}
	if cronAddJSON {
		sink.JSONResult(cronAddReceipt{
			ID:       entry.ID,
			Name:     entry.Name,
			Schedule: cronScheduleSummary(entry),
			Target:   cronTargetSummary(entry.Target, slug),
		})
		return nil
	}
	sink.Dataf("%s %s [%s -> %s]\n", entry.ID, entry.Name, cronScheduleSummary(entry), cronTargetSummary(entry.Target, slug))
	return nil
}

// cronAddDeliverPolicy resolves the entry's deliver policy: an explicit
// --deliver is validated and kept; unset, a repeating entry stores immediate
// and a one-shot passes the empty policy, which cron.Add stores as when-idle
// (the one place that default lives, so the HTTP API agrees).
func cronAddDeliverPolicy(cmd *cobra.Command, schedule cron.Schedule) (string, error) {
	if cmd.Flags().Changed("deliver") {
		if err := cronAddValidateEnum("--deliver", cronAddDeliver, cron.DeliverImmediate, cron.DeliverWhenIdle, cron.DeliverSkipIfBusy); err != nil {
			return "", err
		}
		return cronAddDeliver, nil
	}
	if schedule.Kind == cron.ScheduleOnce {
		return "", nil
	}
	return cron.DeliverImmediate, nil
}

// cronOnceWakeOnUsage gives timed one-shots the same guidance in add and edit.
func cronOnceWakeOnUsage(schedule cron.Schedule, hasWake bool) error {
	if schedule.Kind == cron.ScheduleOnce && schedule.At > 0 && hasWake {
		return usageError(fmt.Errorf("--wake-on does not apply with --in/--at: a one-shot fires at its time only"))
	}
	return nil
}

// cronScheduleFlagNames is the mutually exclusive schedule-flag set shared by
// `add` (which requires exactly one) and `edit` (which rejects more than one;
// zero means "keep the stored schedule").
var cronScheduleFlagNames = []string{"every", "idle-every", "backoff", "cron", "in", "at", "once"}

const (
	cronEditScheduleExactlyOne = "exactly one schedule flag is required: --every, --idle-every, --backoff, --cron, --in, or --at"
	cronScheduleExactlyOne     = "exactly one schedule flag is required: --every, --idle-every, --backoff, --cron, --in, --at, or --once"
)

// cronAtExample is the --at form shown in usage errors.
const cronAtExample = "2026-12-06T09:25:00+05:30"

// cronScheduleFlags carries the raw schedule-flag values of one verb (`add`
// and `edit` bind their own flag vars); the Changed bits are read off the
// command by cronScheduleFromFlags.
type cronScheduleFlags struct {
	every     time.Duration
	idleEvery time.Duration
	min       time.Duration
	max       time.Duration
	cronExpr  string
	catchUp   string
	in        time.Duration
	at        string
	once      bool
}

// cronAddSchedule is the add-side wrapper over the shared parser: exactly one
// schedule flag is required.
func cronAddSchedule(cmd *cobra.Command) (cron.Schedule, error) {
	schedule, set, err := cronScheduleFromFlags(cmd, cronScheduleFlags{
		every:     cronAddEvery,
		idleEvery: cronAddIdleEvery,
		min:       cronAddMin,
		max:       cronAddMax,
		cronExpr:  cronAddCronExpr,
		catchUp:   cronAddCatchUp,
		in:        cronAddIn,
		at:        cronAddAt,
		once:      cronAddOnce,
	})
	if err != nil {
		return cron.Schedule{}, err
	}
	if !set {
		if cronAddWakeOn == cron.WakePlanDone {
			return cron.Schedule{}, usageError(fmt.Errorf("--wake-on plan-done requires --once"))
		}
		return cron.Schedule{}, usageError(fmt.Errorf("%s", cronScheduleExactlyOne))
	}
	return schedule, nil
}

// cronScheduleFromFlags validates the schedule flag set and builds the
// schedule, returning set=false when no schedule flag was given (edit's
// "keep the schedule" case). At most one of cronScheduleFlagNames may be
// set; --min/--max and --catch-up are legal only alongside --backoff and
// --cron respectively. --idle-every d is sugar for a flat backoff ladder
// {backoff, d, d}. The 5-field count is a friendlier usage-error pre-check;
// validate() (ParseStandard) stays the authority on what parses. --in and
// --at both build a one-shot whose absolute time is fixed here, against
// cronNowFn.
func cronScheduleFromFlags(cmd *cobra.Command, f cronScheduleFlags) (cron.Schedule, bool, error) {
	set := 0
	for _, name := range cronScheduleFlagNames {
		if cmd.Flags().Changed(name) {
			set++
		}
	}
	if set > 1 {
		message := cronScheduleExactlyOne
		if cmd.Flags().Lookup("once") == nil {
			message = cronEditScheduleExactlyOne
		}
		return cron.Schedule{}, false, usageError(fmt.Errorf("%s", message))
	}
	if cmd.Flags().Changed("min") || cmd.Flags().Changed("max") {
		if !cmd.Flags().Changed("backoff") {
			return cron.Schedule{}, false, usageError(fmt.Errorf("--min/--max only apply with --backoff"))
		}
	}
	if cmd.Flags().Changed("catch-up") {
		if !cmd.Flags().Changed("cron") {
			return cron.Schedule{}, false, usageError(fmt.Errorf("--catch-up only applies with --cron"))
		}
		if f.catchUp != cron.CatchUpOnce {
			return cron.Schedule{}, false, usageError(fmt.Errorf("invalid --catch-up value %q: want %q", f.catchUp, cron.CatchUpOnce))
		}
	}
	switch {
	case cmd.Flags().Changed("once"):
		if !f.once {
			return cron.Schedule{}, false, usageError(fmt.Errorf("--once must be true when supplied"))
		}
		return cron.Schedule{Kind: cron.ScheduleOnce}, true, nil
	case cmd.Flags().Changed("every"):
		if f.every <= 0 {
			return cron.Schedule{}, false, usageError(fmt.Errorf("--every must be a positive duration, got %s", f.every))
		}
		return cron.Schedule{Kind: cron.ScheduleEvery, Interval: cron.Duration{Duration: f.every}}, true, nil
	case cmd.Flags().Changed("idle-every"):
		if f.idleEvery <= 0 {
			return cron.Schedule{}, false, usageError(fmt.Errorf("--idle-every must be a positive duration, got %s", f.idleEvery))
		}
		return cron.Schedule{
			Kind: cron.ScheduleBackoff,
			Min:  cron.Duration{Duration: f.idleEvery},
			Max:  cron.Duration{Duration: f.idleEvery},
		}, true, nil
	case cmd.Flags().Changed("backoff"):
		return cron.Schedule{
			Kind: cron.ScheduleBackoff,
			Min:  cron.Duration{Duration: f.min},
			Max:  cron.Duration{Duration: f.max},
		}, true, nil
	case cmd.Flags().Changed("cron"):
		if len(strings.Fields(f.cronExpr)) != 5 {
			return cron.Schedule{}, false, usageError(fmt.Errorf("--cron must be a 5-field cron expression, got %q", f.cronExpr))
		}
		return cron.Schedule{Kind: cron.ScheduleCron, Expr: f.cronExpr, CatchUp: f.catchUp}, true, nil
	case cmd.Flags().Changed("in"):
		if f.in <= 0 {
			return cron.Schedule{}, false, usageError(fmt.Errorf("--in must be a positive duration, got %s", f.in))
		}
		return cron.Schedule{Kind: cron.ScheduleOnce, At: cronNowFn().Add(f.in).Unix()}, true, nil
	case cmd.Flags().Changed("at"):
		at, err := cron.ParseOnceTime(f.at)
		if err != nil {
			return cron.Schedule{}, false, usageError(fmt.Errorf("invalid --at value %q: want an RFC 3339 time like %s", f.at, cronAtExample))
		}
		if err := cron.ValidateOnceTime(at, cronNowFn()); err != nil {
			return cron.Schedule{}, false, usageError(fmt.Errorf("--at: %w", err))
		}
		return cron.Schedule{Kind: cron.ScheduleOnce, At: at}, true, nil
	}
	return cron.Schedule{}, false, nil
}

// cronAddValidateEnum gates a flag value against the schema's closed set at
// parse time, so a bad value is a usage error (exit 2) before any write;
// Entry.validate() enforces the same sets on the store/API path.
func cronAddValidateEnum(flag, value string, valid ...string) error {
	for _, v := range valid {
		if value == v {
			return nil
		}
	}
	return usageError(fmt.Errorf("invalid %s value %q: want one of %v", flag, value, valid))
}

// The edit-only clear spellings for --wake-on; add validates against the
// event enum only (there is nothing to clear on a fresh entry).
const (
	cronWakeClearNone = "none"
	cronWakeClearOff  = "off"
	// cronWakeDebounceDefault is the --wake-debounce default shared by add and
	// edit; the two verbs bind separate flag vars and must agree.
	cronWakeDebounceDefault = 60 * time.Second
)

func cronAddWakeFromFlags(cmd *cobra.Command, schedule cron.Schedule) (*cron.WakeOn, error) {
	flags := cmd.Flags()
	if err := cronOnceWakeOnUsage(schedule, flags.Changed("wake-on")); err != nil {
		return nil, err
	}
	if cronAddWakeOn == cron.WakePlanDone {
		switch {
		case schedule.Kind != cron.ScheduleOnce:
			return nil, usageError(fmt.Errorf("--wake-on plan-done requires --once"))
		case cronAddGroup == "":
			return nil, usageError(fmt.Errorf("--wake-on plan-done requires --group <name>"))
		case flags.Changed("wake-scope") || flags.Changed("wake-debounce"):
			return nil, usageError(fmt.Errorf("drop --wake-scope/--wake-debounce with --wake-on plan-done"))
		}
		if msg := tmux.ValidateGroupName(cronAddGroup); msg != "" {
			return nil, usageError(fmt.Errorf("invalid --group %q: %s", cronAddGroup, msg))
		}
		return &cron.WakeOn{Event: cron.WakePlanDone, Group: cronAddGroup}, nil
	}
	if schedule.Kind == cron.ScheduleOnce && schedule.At == 0 {
		return nil, usageError(fmt.Errorf("--once needs --wake-on plan-done --group <name>"))
	}
	if flags.Changed("group") {
		return nil, usageError(fmt.Errorf("--group only applies with --wake-on plan-done"))
	}
	return cronWakeOnFromFlags(cmd, cronAddWakeOn, cronAddWakeScope, cronAddWakeDebounce, false)
}

// cronWakeOnFromFlags validates the wake flag set and builds the wake_on
// block, returning w=nil when --wake-on was not given (the entry file omits
// the key). --wake-scope/--wake-debounce refine the block and are a usage
// error without --wake-on (the --min/--max rule), detected via Changed so an
// explicit default-value knob still errors. When allowClear (edit), the
// none/off spellings also return nil — the caller nils the stored block
// under Changed("wake-on") — and combining them with a knob is a usage error. Shared by add and
// edit, which bind their own flag vars.
func cronWakeOnFromFlags(cmd *cobra.Command, on, scope string, debounce time.Duration, allowClear bool) (*cron.WakeOn, error) {
	flags := cmd.Flags()
	if !flags.Changed("wake-on") {
		if flags.Changed("wake-scope") || flags.Changed("wake-debounce") {
			return nil, usageError(fmt.Errorf("--wake-scope/--wake-debounce only apply with --wake-on"))
		}
		return nil, nil
	}
	if allowClear && (on == cronWakeClearNone || on == cronWakeClearOff) {
		if flags.Changed("wake-scope") || flags.Changed("wake-debounce") {
			return nil, usageError(fmt.Errorf("--wake-scope/--wake-debounce do not apply with --wake-on none"))
		}
		return nil, nil
	}
	if allowClear && on == cron.WakePlanDone {
		return nil, usageError(fmt.Errorf("create a plan-done subscription with xk cron add --once --wake-on plan-done --group <name>"))
	}
	if err := cronAddValidateEnum("--wake-on", on, cron.WakeAgentStateChange); err != nil {
		return nil, err
	}
	if err := cronAddValidateEnum("--wake-scope", scope, cron.WakeScopeServer); err != nil {
		return nil, err
	}
	if debounce < 0 {
		return nil, usageError(fmt.Errorf("--wake-debounce must not be negative, got %s", debounce))
	}
	return &cron.WakeOn{
		Event:    on,
		Scope:    scope,
		Debounce: cron.Duration{Duration: debounce},
	}, nil
}

// cronAddTarget resolves the entry's target and creator provenance. Explicit
// flags win; else inside a pane the target defaults down the ladder — the
// caller window's role when it carries any @rk_win_role, else the caller
// pane's agent session, else the caller's pane; outside tmux an explicit flag
// is required (a typed command must not guess). created_by.at is always "now"
// — it anchors `every` schedules pre-first-delivery, so a zero value would
// anchor at the Unix epoch and fire at once.
// created_by.session is the caller pane's parsed agent-session ref whenever
// one is stamped, regardless of the target kind chosen.
func cronAddTarget(ctx context.Context, slug string, sink outputSink) (cron.Target, cron.CreatedBy, error) {
	var set []string
	for _, f := range []struct {
		name, value string
	}{
		{"--role", cronAddRole},
		{"--pane", cronAddPane},
		{"--session", cronAddSession},
	} {
		if f.value != "" {
			set = append(set, f.name)
		}
	}
	if len(set) > 1 {
		return cron.Target{}, cron.CreatedBy{}, usageError(fmt.Errorf("%s are mutually exclusive", strings.Join(set, " and ")))
	}
	// A role value is a tmux option discriminator other verbs read back — the
	// same name-shape rule session refs already pass through.
	if cronAddRole != "" && strings.IndexFunc(cronAddRole, unicode.IsSpace) >= 0 {
		return cron.Target{}, cron.CreatedBy{}, usageError(fmt.Errorf("invalid --role value %q: want a non-empty, whitespace-free role (the @rk_win_role value)", cronAddRole))
	}
	if cronAddPane != "" && !tmux.ValidPaneID(cronAddPane) {
		return cron.Target{}, cron.CreatedBy{}, usageError(fmt.Errorf("invalid --pane value %q: want a %%N pane id", cronAddPane))
	}
	if cronAddSession != "" && !tmux.ValidAgentSessionRef(cronAddSession) {
		return cron.Target{}, cron.CreatedBy{}, usageError(fmt.Errorf("invalid --session value %q: want a session ref (non-empty, no whitespace)", cronAddSession))
	}

	createdBy := cron.CreatedBy{At: cronNowFn().Unix()}
	callerPane := cronTmuxPaneFn()
	callerRef := ""
	if callerPane != "" {
		if !tmux.ValidPaneID(callerPane) {
			return cron.Target{}, cron.CreatedBy{}, fmt.Errorf("malformed $TMUX_PANE %q (want a %%N pane id)", callerPane)
		}
		createdBy.Pane = callerPane
		ref, err := cronPaneSessionFn(ctx, callerPane, slug)
		if err != nil {
			sink.Notef("pane agent session unreadable (%v) — session capture skipped\n", err)
		} else if ref != "" {
			callerRef = ref
			createdBy.Session = ref
		}
	}

	switch {
	case cronAddRole != "":
		return cron.Target{Kind: cron.TargetRole, Role: cronAddRole}, createdBy, nil
	case cronAddPane != "":
		return cron.Target{Kind: cron.TargetPane, Pane: cronAddPane}, createdBy, nil
	case cronAddSession != "":
		return cron.Target{Kind: cron.TargetSession, Session: cronAddSession}, createdBy, nil
	case callerPane == "":
		return cron.Target{}, cron.CreatedBy{}, usageError(fmt.Errorf("not inside a tmux pane ($TMUX_PANE is unset) — pass --role, --pane, or --session to name a target"))
	}

	role, err := cronWindowRoleFn(ctx, callerPane, slug)
	if err == nil && role != "" {
		return cron.Target{Kind: cron.TargetRole, Role: role}, createdBy, nil
	}
	if err != nil {
		sink.Notef("window role unreadable (%v) — target capture degrades down the ladder\n", err)
	}
	if callerRef != "" {
		return cron.Target{Kind: cron.TargetSession, Session: callerRef}, createdBy, nil
	}
	return cron.Target{Kind: cron.TargetPane, Pane: callerPane}, createdBy, nil
}

// truncateRunes returns s cut to at most n runes.
func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
