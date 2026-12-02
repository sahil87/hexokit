package tmux

import (
	"context"
	"fmt"
	"strings"
)

// PanePresetFacts is what one pane's tmux context says about agent presets:
// the preset options at each scope (raw, unvalidated) and the names that label
// them. All of it is read in a single tmux exec.
type PanePresetFacts struct {
	Tab, Group, Workspace string
	WindowName            string
	SessionName           string
}

// panePresetFormat reads the three preset options through the pane's own
// format context — tmux resolves `#{@opt}` pane → window → session → server —
// so one `display-message` answers every scope. The window name is last so a
// tab inside it can never shift the option columns. The pane id leads so a
// target tmux could not resolve (it can fall back to the current pane) is
// detected rather than answered for.
var panePresetFormat = strings.Join([]string{
	"#{pane_id}",
	"#{" + WindowAgentPresetOption + "}",
	"#{" + SessionAgentPresetOption + "}",
	"#{" + ServerAgentPresetOption + "}",
	"#{session_name}",
	"#{window_name}",
}, listDelim)

// ReadPanePresetFacts reads one pane's preset facts. socketArgs addresses the
// server (`-S <socket>`; empty targets the default server) and paneID is the
// pane's %N id, validated before it reaches argv. The caller bounds ctx.
func ReadPanePresetFacts(ctx context.Context, socketArgs []string, paneID string) (PanePresetFacts, error) {
	if !ValidPaneID(paneID) {
		return PanePresetFacts{}, fmt.Errorf("invalid pane id %q", paneID)
	}
	args := append(append([]string(nil), socketArgs...), "display-message", "-p", "-t", paneID, panePresetFormat)
	out, err := RunOutput(ctx, args, RunOpts{})
	if err != nil {
		return PanePresetFacts{}, err
	}
	parts := strings.SplitN(strings.TrimRight(string(out), "\r\n"), listDelim, 6)
	if len(parts) != 6 {
		return PanePresetFacts{}, fmt.Errorf("display-message returned %d fields, want 6", len(parts))
	}
	if parts[0] != paneID {
		return PanePresetFacts{}, fmt.Errorf("pane %s not found", paneID)
	}
	return PanePresetFacts{
		Tab:         strings.TrimSpace(parts[1]),
		Group:       strings.TrimSpace(parts[2]),
		Workspace:   strings.TrimSpace(parts[3]),
		SessionName: parts[4],
		WindowName:  parts[5],
	}, nil
}
