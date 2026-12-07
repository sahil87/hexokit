package gigfacts

import (
	"context"
	"errors"
	"time"

	"rk/internal/gigsettings"
)

// Lifecycle events are gig's second caller-facing surface: `gig events
// install|rm|status` places a tool's own command into each agent CLI's config.
// HexoKit installs `hexokit`'s hook line through these calls and reads the
// status; the argv is built here so no other package builds a gig argv.

// ToolName is the name hexokit installs events under. gig marks every entry
// `gig-events:<ToolName>` and records the argv in events.d/<ToolName>.yaml.
const ToolName = "hexokit"

// EventsTimeout bounds install and rm, which rewrite up to seven config files.
// It is deliberately longer than the ordinary settings timeout.
const EventsTimeout = 30 * time.Second

// EventAction is one CLI's install or rm outcome. The set is closed; a new
// value gig reports is treated as neither success nor failure by callers that
// switch on it.
type EventAction string

const (
	EventWritten    EventAction = "written"
	EventUnchanged  EventAction = "unchanged"
	EventWouldWrite EventAction = "would-write"
	EventSkipped    EventAction = "skipped"
	EventFailed     EventAction = "failed"
	EventRemoved    EventAction = "removed"
	EventAbsent     EventAction = "absent"
	EventWouldRm    EventAction = "would-remove"
)

// Failed reports whether the row is a per-CLI failure.
func (a EventAction) Failed() bool { return a == EventFailed }

// NothingToDo reports whether the row means the CLI needs no change: install
// reported it already current, or rm reported nothing of the tool's present.
func (a EventAction) NothingToDo() bool { return a == EventUnchanged || a == EventAbsent }

// EventEntry is one entry gig would write for a CLI: the moment, the native
// event and matcher, and the full installed command.
type EventEntry struct {
	Moment  string `json:"moment"`
	Event   string `json:"event"`
	Matcher string `json:"matcher,omitempty"`
	Command string `json:"command,omitempty"`
}

// EventCLIAction is one CLI's row of an install or rm reply.
type EventCLIAction struct {
	CLI     string       `json:"cli"`
	Path    string       `json:"path,omitempty"`
	Action  EventAction  `json:"action"`
	Entries []EventEntry `json:"entries,omitempty"`
	Removed int          `json:"removed,omitempty"`
	Note    string       `json:"note,omitempty"`
	Reason  string       `json:"reason,omitempty"`
	Error   string       `json:"error,omitempty"`
}

// EventsResult is the `gig events install|rm --json` result.
type EventsResult struct {
	By     string           `json:"by"`
	Argv   []string         `json:"argv"`
	DryRun bool             `json:"dry_run"`
	Record string           `json:"record"`
	CLIs   []EventCLIAction `json:"clis"`
}

// EventsStatusRow is one `(cli, tool)` row of `gig events status --json`. A
// nil Runnable means there is no events.d record to check.
type EventsStatusRow struct {
	CLI      string `json:"cli"`
	Tool     string `json:"tool"`
	Path     string `json:"path,omitempty"`
	Present  bool   `json:"present"`
	Current  bool   `json:"current"`
	Runnable *bool  `json:"runnable"`
	Detail   string `json:"detail"`
}

// HookArgv is the command gig installs, with gig's placeholders left verbatim.
// gig substitutes them per CLI and moment at install time; the `--flag={…}`
// form keeps an empty value attached to its flag instead of leaving a dangling
// positional.
func HookArgv(rk string) []string {
	return []string{
		rk,
		"agent", "hook",
		"--agent", "{cli}",
		"--chat-field={chat_field}",
		"--mid-turn-sources={mid_turn_sources}",
		"--idle-field={idle_field}",
		"{moment}",
	}
}

// EventsInstall asks gig to install hexokit's hook line into every installed
// CLI (or the named ones). A dry run writes neither configs nor the record.
func EventsInstall(ctx context.Context, rk string, dryRun bool) (EventsResult, error) {
	args := []string{"events", "install", "--by", ToolName, "--json"}
	if dryRun {
		args = append(args, "--dry-run")
	}
	args = append(append(args, "--"), HookArgv(rk)...)
	return readEventsResult(ctx, args)
}

// EventsRemove asks gig to remove only hexokit's entries.
func EventsRemove(ctx context.Context, dryRun bool) (EventsResult, error) {
	args := []string{"events", "rm", "--by", ToolName, "--json"}
	if dryRun {
		args = append(args, "--dry-run")
	}
	return readEventsResult(ctx, args)
}

// EventsStatus reads which hexokit entries are installed, current and
// runnable. gig exits 1 when a row is stale or dangling while still printing
// the rows, so a non-zero exit is data here.
func EventsStatus(ctx context.Context) ([]EventsStatusRow, error) {
	args := []string{"events", "status", "--json"}
	env, err := readEventsEnvelope(ctx, gigsettings.Timeout, args)
	if err != nil {
		return nil, err
	}
	var rows *[]EventsStatusRow
	if err := gigsettings.DecodeResult(env, args, &rows); err != nil {
		return nil, err
	}
	if rows == nil {
		return nil, &gigsettings.UnavailableError{Msg: "gig events status --json: null result"}
	}
	return *rows, nil
}

func readEventsResult(ctx context.Context, args []string) (EventsResult, error) {
	env, err := readEventsEnvelope(ctx, EventsTimeout, args)
	if err != nil {
		return EventsResult{}, err
	}
	var res *EventsResult
	if err := gigsettings.DecodeResult(env, args, &res); err != nil {
		return EventsResult{}, err
	}
	if res == nil {
		return EventsResult{}, &gigsettings.UnavailableError{Msg: "gig " + args[0] + " " + args[1] + ": null result"}
	}
	return *res, nil
}

// readEventsEnvelope runs one events command through the shared runner. A
// non-zero exit carrying a valid schema-1 envelope is data — status and
// install both exit 1 while printing a usable result — while an error envelope
// is gig's refusal. Any other failure is the runner's error unchanged.
func readEventsEnvelope(ctx context.Context, timeout time.Duration, args []string) (gigsettings.Envelope, error) {
	out, err := gigsettings.Exec(ctx, gigsettings.Call{Timeout: timeout, Args: args})
	if err != nil {
		var exitErr *gigsettings.ExitError
		if !errors.As(err, &exitErr) {
			return gigsettings.Envelope{}, err
		}
		env, decodeErr := gigsettings.DecodeEnvelope(exitErr.Stdout, args)
		if decodeErr != nil {
			return gigsettings.Envelope{}, err
		}
		if env.Error != nil {
			return gigsettings.Envelope{}, &gigsettings.RefusedError{Message: env.Error.Message, Field: env.Error.Field}
		}
		return env, nil
	}
	return gigsettings.DecodeEnvelope(out.Stdout, args)
}
