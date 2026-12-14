package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"hexokit/internal/snapshot"
	"hexokit/internal/tmux"
	"hexokit/internal/validate"

	"github.com/spf13/cobra"
)

// snapshotListCap is the default per-list display cap (Toolkit Principle 9),
// mirroring reaperListCap. Display-only: it bounds rendered rows, never what
// exists in the store; --all restores the full list.
const snapshotListCap = 10

// snapshotNow is the clock used for age rendering — a seam so unit tests can
// pin it.
var snapshotNow = time.Now

// newSnapshotStore resolves the production store. A var seam so command tests
// can point it at a temp directory.
var newSnapshotStore = func() (*snapshot.Store, error) {
	dir, err := snapshot.DefaultDir()
	if err != nil {
		return nil, err
	}
	snapshot.MigrateLegacyDir(dir)
	return snapshot.NewStore(dir), nil
}

// snapshotRestoreFn is the restore engine seam (production:
// snapshot.RestoreWithOptions) so the command layer is testable without a live
// tmux server.
var snapshotRestoreFn = snapshot.RestoreWithOptions

// snapshotListServersFn enumerates live tmux server sockets (production:
// tmux.ListServers) so `offers` and `restore --all` are unit-testable without
// touching live sockets.
var snapshotListServersFn = tmux.ListServers

// installSnapshotResumableFromCache populates snapshot's resumable CLI and
// command predicates from the gigfacts seed cache (falling back to Load if no
// seed exists yet). Failures degrade silently — missing gig simply leaves no
// CLI marked resumable.
func installSnapshotResumableFromCache(ctx context.Context) {
	facts, err := gigFactsCacheFn()
	if err != nil || len(facts.CLIs) == 0 {
		if loaded, lerr := gigFactsLoadFn(ctx); lerr == nil && len(loaded.CLIs) > 0 {
			facts = loaded
		}
	}
	if len(facts.CLIs) == 0 {
		return
	}
	snapshot.SetResumableCommand(facts.ResumableComm)
	snapshot.SetResumableCLI(facts.CanResume)
}

// newSnapshotCmd builds one instance of the snapshot parent and its children.
// A cobra command object cannot have two parents, so the family member
// (`rk mux snapshot`) and the hidden root alias (`rk snapshot`) are two full
// subtrees; the flag variables bind per-instance so the two never share state.
// Args validators are pre-wrapped with usageArgs because root's init loop
// (root.go) wraps only DIRECT children's validators — an unwrapped violation
// at this depth would exit 1 instead of usage-class 2.
//
// When deprecated, the children carry the same Deprecated pointer as the
// parent: cobra fires it only on the EXECUTED command, so a parent-only notice
// would never print for `rk snapshot <sub>`. Hidden on the parent alone
// suffices — it drops the whole subtree from help and the help-dump.
func newSnapshotCmd(deprecated bool) *cobra.Command {
	var listAll, listJSON, offersJSON bool
	var showAt, restoreAt int64
	var restoreResume, restoreAll, restoreJSON bool

	parent := &cobra.Command{
		Use:   "snapshot",
		Short: "Inspect and restore tmux server layout snapshots",
		Long: `The HexoKit daemon periodically snapshots the layout of every tmux server it
covers — sessions, windows, pane working directories, and HexoKit presentation
options — into ` + "`~/.local/state/hexokit/snapshots/`" + ` (recovery backups; live state is
still derived from tmux — the /api/recovery endpoints serve them read-only). When a server dies, its last snapshot
is kept as a ` + "`{server}.died-{ts}.json`" + ` tombstone.

Subcommands:
  list     show available snapshots (live + died) with ages and counts
           (--json emits the machine form — every row, no cap)
  offers   list the pre-shutdown active workspaces eligible for recovery
  show     print a stored layout without touching tmux
  restore  recreate a dead server's layout (fresh shells by default; pass
           --resume to relaunch captured agent conversations idle at composer)`,
	}

	list := &cobra.Command{
		Use:   "list [<server>] [--json]",
		Short: "List available layout snapshots (live + died)",
		Args:  usageArgs(cobra.MaximumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := muxRejectInheritedServerFlag(cmd); err != nil {
				return err
			}
			filter := ""
			if len(args) == 1 {
				if msg := validate.ValidateServerName(args[0]); msg != "" {
					return usageError(fmt.Errorf("invalid server name: %s", msg))
				}
				filter = args[0]
			}
			store, err := newSnapshotStore()
			if err != nil {
				return err
			}
			rows, err := store.List(filter)
			if err != nil {
				return err
			}
			// --json carries every row: snapshotListCap and --all bound only the
			// rendered table.
			if listJSON {
				return newSink(cmd).Envelope(snapshotListJSONRows(rows), nil)
			}
			renderSnapshotList(cmd.OutOrStdout(), rows, listAll)
			return nil
		},
	}

	offers := &cobra.Command{
		Use:   "offers [--json]",
		Short: "List pre-shutdown workspaces eligible for recovery",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := muxRejectInheritedServerFlag(cmd); err != nil {
				return err
			}
			installSnapshotResumableFromCache(cmd.Context())
			store, err := newSnapshotStore()
			if err != nil {
				return err
			}
			live, err := snapshotListServersFn(cmd.Context())
			if err != nil {
				return err
			}
			rows, err := store.RestorableOffers(live)
			if err != nil {
				return err
			}
			if offersJSON {
				return newSink(cmd).Envelope(snapshotOffersJSONRows(rows), nil)
			}
			renderSnapshotOffers(cmd.OutOrStdout(), rows)
			return nil
		},
	}

	show := &cobra.Command{
		Use:   "show <server>",
		Short: "Print a stored layout (sessions → windows → pane cwds) without acting",
		Args:  usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := muxRejectInheritedServerFlag(cmd); err != nil {
				return err
			}
			snap, err := resolveSnapshotArg(args[0], showAt)
			if err != nil {
				return err
			}
			renderSnapshotShow(cmd.OutOrStdout(), snap)
			return nil
		},
	}

	restore := &cobra.Command{
		Use:   "restore [<server>] [--at <ts>] [--resume] [--all] [--json]",
		Short: "Recreate a dead server's layout from its snapshot",
		Long: `Recreate a dead tmux server from its stored snapshot: sessions and windows
with their original names and indexes, panes at the recorded working
directories, split layouts where possible, and run-kit options (server rank,
session order, colors, markers).

By default, panes open as FRESH SHELLS and former commands are printed in the
report. Pass --resume to relaunch captured agent conversations idle at their
composer (never sends a prompt); non-agent commands are never relaunched. Pass
--all to restore every workspace in the pre-shutdown cohort. Refuses to run
when the target server is alive with sessions.`,
		Args: usageArgs(cobra.MaximumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := muxRejectInheritedServerFlag(cmd); err != nil {
				return err
			}
			if restoreAll {
				if len(args) > 0 {
					return usageError(errors.New("--all cannot be combined with a <server> argument"))
				}
				if restoreAt != 0 {
					return usageError(errors.New("--all cannot be combined with --at"))
				}
			} else {
				if len(args) == 0 {
					return usageError(errors.New("accepts 1 arg(s), received 0 (or pass --all)"))
				}
				if msg := validate.ValidateServerName(args[0]); msg != "" {
					return usageError(fmt.Errorf("invalid server name: %s", msg))
				}
				if restoreAt < 0 {
					return usageError(errors.New("--at must be a non-negative unix timestamp"))
				}
			}

			if restoreResume || restoreAll {
				installSnapshotResumableFromCache(cmd.Context())
			}

			store, err := newSnapshotStore()
			if err != nil {
				return err
			}

			if restoreAll {
				live, err := snapshotListServersFn(cmd.Context())
				if err != nil {
					return err
				}
				cohort, err := store.RestorableOffers(live)
				if err != nil {
					return err
				}
				if len(cohort) == 0 {
					if restoreJSON {
						return newSink(cmd).Envelope([]snapshotRestoreJSONReport{}, nil)
					}
					fmt.Fprintln(cmd.OutOrStdout(), "No pre-shutdown workspaces to restore.")
					return nil
				}
				jsonReports := make([]snapshotRestoreJSONReport, 0, len(cohort))
				var errs []string
				for _, offer := range cohort {
					snap, lerr := store.LoadLatest(offer.Server)
					if lerr != nil {
						errs = append(errs, fmt.Sprintf("%s: %v", offer.Server, lerr))
						continue
					}
					if snap == nil {
						errs = append(errs, fmt.Sprintf("%s: no latest snapshot", offer.Server))
						continue
					}
					report, rerr := snapshotRestoreFn(cmd.Context(), offer.Server, snap, snapshot.RestoreOptions{
						ResumeAgents: restoreResume,
					})
					if rerr != nil {
						errs = append(errs, fmt.Sprintf("%s: %v", offer.Server, rerr))
						continue
					}
					_ = store.RemoveFromShutdownCohort(offer.Server)
					if restoreJSON {
						jsonReports = append(jsonReports, toRestoreJSONReport(report))
					} else {
						renderRestoreReport(cmd.OutOrStdout(), snap, report)
					}
				}
				if len(errs) > 0 {
					return errors.New(strings.Join(errs, "; "))
				}
				if restoreJSON {
					return newSink(cmd).Envelope(jsonReports, nil)
				}
				return nil
			}

			snap, err := store.Resolve(args[0], restoreAt)
			if err != nil {
				return err
			}
			// The validated CLI argument — not the JSON-embedded server field — is
			// the operative restore target; the engine rejects a snapshot whose
			// own Server field disagrees.
			report, err := snapshotRestoreFn(cmd.Context(), args[0], snap, snapshot.RestoreOptions{
				ResumeAgents: restoreResume,
			})
			if err != nil {
				return err
			}
			_ = store.RemoveFromShutdownCohort(args[0])
			if restoreJSON {
				return newSink(cmd).Envelope(toRestoreJSONReport(report), nil)
			}
			// The report is the record of a destructive mutation — data channel,
			// unaffected by --quiet (mirrors the reaper's stance).
			renderRestoreReport(cmd.OutOrStdout(), snap, report)
			return nil
		},
	}

	list.Flags().BoolVar(&listAll, "all", false,
		"print the full list instead of the default 10-row cap (display-only)")
	list.Flags().BoolVar(&listJSON, "json", false,
		"emit the snapshot list as a JSON envelope (every row; the cap and --all are display-only)")
	offers.Flags().BoolVar(&offersJSON, "json", false,
		"emit the pre-shutdown recovery cohort as a JSON envelope")
	show.Flags().Int64Var(&showAt, "at", 0,
		"select a history/tombstone entry by its unix timestamp (default: latest)")
	restore.Flags().Int64Var(&restoreAt, "at", 0,
		"restore a history/tombstone entry by its unix timestamp (default: latest)")
	restore.Flags().BoolVar(&restoreResume, "resume", false,
		"relaunch captured resumable agent conversations idle at the composer (no prompt sent)")
	restore.Flags().BoolVar(&restoreAll, "all", false,
		"restore every workspace in the pre-shutdown recovery cohort")
	restore.Flags().BoolVar(&restoreJSON, "json", false,
		"emit the restore report as a JSON envelope")
	parent.AddCommand(list)
	parent.AddCommand(offers)
	parent.AddCommand(show)
	parent.AddCommand(restore)
	if deprecated {
		parent.Hidden = true
		parent.Deprecated = "use `xk mux snapshot` instead"
		for _, sub := range parent.Commands() {
			sub.Deprecated = parent.Deprecated
		}
	}
	return parent
}

var (
	// snapshotFamilyCmd is the `rk mux snapshot` family member.
	snapshotFamilyCmd = newSnapshotCmd(false)
	// snapshotAliasCmd is the hidden deprecation alias kept at the root so the
	// old human-typed form keeps working while pointing at the new one.
	snapshotAliasCmd = newSnapshotCmd(true)
)

// resolveSnapshotArg validates the server argument and the --at value, then
// resolves the snapshot to act on. Validation runs BEFORE any filesystem use —
// the server name feeds path construction and, on restore, tmux targets (§I).
func resolveSnapshotArg(server string, at int64) (*snapshot.Snapshot, error) {
	if msg := validate.ValidateServerName(server); msg != "" {
		return nil, usageError(fmt.Errorf("invalid server name: %s", msg))
	}
	if at < 0 {
		return nil, usageError(fmt.Errorf("--at must be a non-negative unix timestamp"))
	}
	store, err := newSnapshotStore()
	if err != nil {
		return nil, err
	}
	return store.Resolve(server, at)
}

// formatSnapshotAge renders a duration since t compactly ("42s", "5m", "3h",
// "2d"). Future or zero timestamps render as "-".
func formatSnapshotAge(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	d := snapshotNow().Sub(t)
	switch {
	case d < 0:
		return "-"
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

// snapshotListJSONRow is one `list --json` row: a snapshot.Entry with
// snake_case keys and RFC 3339 UTC timestamps; died_at is null exactly when
// the server is live.
type snapshotListJSONRow struct {
	Server       string  `json:"server"`
	TakenAt      string  `json:"taken_at"`
	DiedAt       *string `json:"died_at"`
	AuditedKill  bool    `json:"audited_kill"`
	Sessions     int     `json:"sessions"`
	Windows      int     `json:"windows"`
	HistoryCount int     `json:"history_count"`
}

// snapshotListJSONRows maps Store.List's newest-first entries to --json rows.
// The result is never nil, so an empty store emits "result": [] — never null.
func snapshotListJSONRows(entries []snapshot.Entry) []snapshotListJSONRow {
	rows := make([]snapshotListJSONRow, 0, len(entries))
	for _, e := range entries {
		row := snapshotListJSONRow{
			Server:       e.Server,
			TakenAt:      e.TakenAt.UTC().Format(time.RFC3339),
			AuditedKill:  e.AuditedKill,
			Sessions:     e.Sessions,
			Windows:      e.Windows,
			HistoryCount: e.HistoryCount,
		}
		if e.DiedAt != nil {
			died := e.DiedAt.UTC().Format(time.RFC3339)
			row.DiedAt = &died
		}
		rows = append(rows, row)
	}
	return rows
}

type snapshotOfferJSONRow struct {
	Server          string                 `json:"server"`
	TakenAt         string                 `json:"taken_at"`
	ShutdownAt      *string                `json:"shutdown_at"`
	Sessions        int                    `json:"sessions"`
	Windows         int                    `json:"windows"`
	ResumableAgents int                    `json:"resumable_agents"`
	Layout          []snapshot.OfferSession `json:"layout"`
}

func snapshotOffersJSONRows(offers []snapshot.Offer) []snapshotOfferJSONRow {
	rows := make([]snapshotOfferJSONRow, 0, len(offers))
	for _, o := range offers {
		row := snapshotOfferJSONRow{
			Server:          o.Server,
			TakenAt:         o.TakenAt.UTC().Format(time.RFC3339),
			Sessions:        o.SessionCount,
			Windows:         o.WindowCount,
			ResumableAgents: o.ResumableCount,
			Layout:          o.Sessions,
		}
		if row.Layout == nil {
			row.Layout = []snapshot.OfferSession{}
		}
		if o.ShutdownAt != nil {
			s := o.ShutdownAt.UTC().Format(time.RFC3339)
			row.ShutdownAt = &s
		}
		rows = append(rows, row)
	}
	return rows
}

type snapshotRestoreJSONReport struct {
	Server        string                     `json:"server"`
	Sessions      []snapshot.RestoredSession `json:"sessions"`
	ResumedAgents []string                   `json:"resumed_agents"`
	Skipped       []string                   `json:"skipped"`
	Notes         []string                   `json:"notes"`
}

func toRestoreJSONReport(report *snapshot.Report) snapshotRestoreJSONReport {
	resumed := []string{}
	sessions := report.Sessions
	if sessions == nil {
		sessions = []snapshot.RestoredSession{}
	}
	for _, sess := range sessions {
		for _, w := range sess.Windows {
			resumed = append(resumed, w.ResumedAgents...)
		}
	}
	skipped := report.Skipped
	if skipped == nil {
		skipped = []string{}
	}
	notes := report.Notes
	if notes == nil {
		notes = []string{}
	}
	return snapshotRestoreJSONReport{
		Server:        report.Server,
		Sessions:      sessions,
		ResumedAgents: resumed,
		Skipped:       skipped,
		Notes:         notes,
	}
}

// renderSnapshotList prints one row per snapshot entry, capped at
// snapshotListCap unless all is set (header count stays exact).
func renderSnapshotList(w io.Writer, rows []snapshot.Entry, all bool) {
	if len(rows) == 0 {
		fmt.Fprintln(w, "No snapshots found.")
		return
	}
	fmt.Fprintf(w, "%d snapshot(s):\n", len(rows))
	shown := rows
	if !all && len(rows) > snapshotListCap {
		shown = rows[:snapshotListCap]
	}
	fmt.Fprintf(w, "  %-20s %-22s %-6s %8s %8s %8s\n", "SERVER", "STATE", "AGE", "SESSIONS", "WINDOWS", "HISTORY")
	for _, r := range shown {
		state := "live"
		if r.DiedAt != nil {
			state = "died " + formatSnapshotAge(*r.DiedAt) + " ago"
			if r.AuditedKill {
				state += " (audited)"
			}
		}
		fmt.Fprintf(w, "  %-20s %-22s %-6s %8d %8d %8d\n",
			r.Server, state, formatSnapshotAge(r.TakenAt), r.Sessions, r.Windows, r.HistoryCount)
	}
	renderTruncationNotice(w, "  ", len(rows), len(shown))
}

func renderSnapshotOffers(w io.Writer, offers []snapshot.Offer) {
	if len(offers) == 0 {
		fmt.Fprintln(w, "No pre-shutdown recovery offers.")
		return
	}
	fmt.Fprintf(w, "%d restorable workspace(s):\n", len(offers))
	fmt.Fprintf(w, "  %-20s %-14s %8s %8s %8s\n", "SERVER", "SHUTDOWN", "GROUPS", "TABS", "AGENTS")
	for _, o := range offers {
		refTime := o.TakenAt
		if o.ShutdownAt != nil {
			refTime = *o.ShutdownAt
		}
		age := formatSnapshotAge(refTime)
		if age != "-" {
			age += " ago"
		}
		fmt.Fprintf(w, "  %-20s %-14s %8d %8d %8d\n",
			o.Server, age, o.SessionCount, o.WindowCount, o.ResumableCount)
	}
	fmt.Fprintln(w, "Restore all with: xk mux snapshot restore --all --resume")
}

// renderSnapshotShow prints a snapshot's layout tree: sessions → windows →
// panes with cwds, former commands, and captured agent sessions.
func renderSnapshotShow(w io.Writer, snap *snapshot.Snapshot) {
	fmt.Fprintf(w, "Snapshot of server %q taken %s (%s ago)\n",
		snap.Server, snap.TakenAt.Format(time.RFC3339), formatSnapshotAge(snap.TakenAt))
	if snap.DiedAt != nil {
		audited := ""
		if snap.AuditedKill {
			audited = ", audited kill"
		}
		fmt.Fprintf(w, "Server DIED %s (%s ago%s)\n",
			snap.DiedAt.Format(time.RFC3339), formatSnapshotAge(*snap.DiedAt), audited)
	}
	if snap.ServerRank != nil {
		fmt.Fprintf(w, "Server rank: %d\n", *snap.ServerRank)
	}
	if len(snap.SessionOrder) > 0 {
		fmt.Fprintf(w, "Session order: %s\n", strings.Join(snap.SessionOrder, ", "))
	}
	for _, sess := range snap.Sessions {
		color := ""
		if sess.Color != "" {
			color = fmt.Sprintf(", color %s", sess.Color)
		}
		fmt.Fprintf(w, "session %s (created %s%s)\n",
			sess.Name, time.Unix(sess.CreatedAt, 0).UTC().Format(time.RFC3339), color)
		for _, win := range sess.Windows {
			active := ""
			if win.Active {
				active = "  (active)"
			}
			fmt.Fprintf(w, "  window %d: %s%s\n", win.Index, win.Name, active)
			for _, p := range win.Panes {
				cmd := p.Command
				if cmd == "" {
					cmd = "-"
				}
				if p.AgentSession != "" {
					fmt.Fprintf(w, "    pane %d: %s  [%s · %s]\n", p.Index, p.Cwd, cmd, p.AgentSession)
				} else {
					fmt.Fprintf(w, "    pane %d: %s  [%s]\n", p.Index, p.Cwd, cmd)
				}
			}
		}
	}
}

// renderRestoreReport prints what the restore recreated, what agents were
// resumed idle at the composer, what it skipped, and each window's former
// command.
func renderRestoreReport(w io.Writer, snap *snapshot.Snapshot, report *snapshot.Report) {
	fmt.Fprintf(w, "Restored server %q from snapshot taken %s:\n",
		report.Server, snap.TakenAt.Format(time.RFC3339))
	totalResumed := 0
	for _, sess := range report.Sessions {
		fmt.Fprintf(w, "  session %s (%d window(s)):\n", sess.Name, len(sess.Windows))
		for _, win := range sess.Windows {
			totalResumed += len(win.ResumedAgents)
			former := ""
			if len(win.FormerCommands) > 0 {
				former = "  was running: " + strings.Join(win.FormerCommands, ", ")
			}
			fmt.Fprintf(w, "    window %d: %s — %d pane(s)%s\n", win.Index, win.Name, win.Panes, former)
			if len(win.ResumedAgents) > 0 {
				fmt.Fprintf(w, "      resumed: %s (idle at composer)\n", strings.Join(win.ResumedAgents, ", "))
			}
			if len(win.NotResumed) > 0 {
				fmt.Fprintf(w, "      not resumed: %s\n", strings.Join(win.NotResumed, ", "))
			}
			for _, note := range win.Notes {
				fmt.Fprintf(w, "      note: %s\n", note)
			}
		}
	}
	if len(report.Skipped) > 0 {
		fmt.Fprintln(w, "Skipped:")
		for _, sk := range report.Skipped {
			fmt.Fprintf(w, "  %s\n", sk)
		}
	}
	for _, note := range report.Notes {
		fmt.Fprintf(w, "note: %s\n", note)
	}
	if totalResumed > 0 {
		fmt.Fprintf(w, "Resumed %d agent(s) idle at the composer. Attach with: tmux -L %s attach\n", totalResumed, report.Server)
	} else {
		fmt.Fprintf(w, "Panes are fresh shells — nothing was relaunched. Attach with: tmux -L %s attach\n", report.Server)
	}
}
