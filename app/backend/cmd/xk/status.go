package main

import (
	"context"
	"fmt"

	"hexokit/internal/tmux"

	"github.com/spf13/cobra"
)

// statusSession is one entry in the --json document. The shape is a stable,
// versionless contract for callers: session name plus its window count. New
// fields, if ever added, are added as optional so consumers never break.
type statusSession struct {
	Name         string                          `json:"name"`
	Windows      int                             `json:"windows"`
	ContextUsage map[string]*tmux.CLIContextUsage `json:"context_usage,omitempty"`
}

var statusWindowsFn = func(ctx context.Context, session, server string) ([]tmux.WindowInfo, error) {
	return tmux.ListWindows(ctx, session, server)
}

func newStatusCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show tmux session summary",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmdContext(cmd)
			server := "runkit"
			sessions, err := tmux.ListSessions(ctx, server)
			if err != nil {
				return fmt.Errorf("listing sessions: %w", err)
			}

			if asJSON {
				return writeSessionStatusJSON(ctx, cmd, server, sessions)
			}

			if len(sessions) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No tmux sessions found")
				return nil
			}

			for _, s := range sessions {
				windows, err := tmux.ListWindows(ctx, s.Name, server)
				if err != nil {
					fmt.Fprintf(cmd.OutOrStdout(), "  %s (error listing windows)\n", s.Name)
					continue
				}
				fmt.Fprintf(cmd.OutOrStdout(), "  %s (%d windows)\n", s.Name, len(windows))
			}

			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Emit the session summary as JSON to stdout, wrapped in the {\"ok\",\"result\"} envelope")
	return cmd
}

// writeSessionStatusJSON emits the session summary array as the result of the
// standard --json envelope on stdout. Unlike
// the human path (which prints a per-session error line and continues), a
// window-listing failure here fails the whole command with a non-zero exit and
// a stderr error — a machine consumer must never receive a partial document it
// would parse as complete.
func writeSessionStatusJSON(ctx context.Context, cmd *cobra.Command, server string, sessions []tmux.SessionInfo) error {
	out := make([]statusSession, 0, len(sessions))
	for _, s := range sessions {
		windows, err := statusWindowsFn(ctx, s.Name, server)
		if err != nil {
			return fmt.Errorf("listing windows for session %q: %w", s.Name, err)
		}
		var ctxMap map[string]*tmux.CLIContextUsage
		for _, w := range windows {
			for _, p := range w.Panes {
				if p.ContextUsage != nil && p.PaneID != "" {
					if ctxMap == nil {
						ctxMap = make(map[string]*tmux.CLIContextUsage)
					}
					ctxMap[p.PaneID] = p.ContextUsage.ToCLI()
				}
			}
		}
		out = append(out, statusSession{Name: s.Name, Windows: len(windows), ContextUsage: ctxMap})
	}

	if err := newSink(cmd).Envelope(out, nil); err != nil {
		return fmt.Errorf("encoding status JSON: %w", err)
	}
	return nil
}
