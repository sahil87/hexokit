package tmux

import (
	"context"
	"crypto/rand"
	"fmt"
	"strconv"
	"strings"

	"rk/internal/validate"
)

const conductorWindowName = "conductor"

const conductorPanesFormat = "#{window_id}" + listDelim + "#{" + RoleOption + "}" +
	listDelim + "#{pane_id}" + listDelim + "#{pane_index}"

// FindConductorWindow returns the first window carrying the conductor role
// and its lowest-index pane. Empty ids indicate a miss.
func FindConductorWindow(ctx context.Context, server string) (windowID, paneID string, err error) {
	ctx, cancel := context.WithTimeout(ctx, TmuxTimeout)
	defer cancel()
	lines, err := tmuxExecServer(ctx, server, "list-panes", "-a", "-F", conductorPanesFormat)
	if err != nil {
		return "", "", err
	}
	if err := checkDelimited(lines); err != nil {
		return "", "", err
	}
	windowID, paneID = parseConductorPanes(lines)
	return windowID, paneID, nil
}

func parseConductorPanes(lines []string) (windowID, paneID string) {
	var lowestIndex int
	for _, line := range lines {
		fields := strings.Split(line, listDelim)
		if len(fields) != 4 || fields[1] != validate.RoleConductor.String() {
			continue
		}
		window, pane := fields[0], fields[2]
		if (windowID != "" && window != windowID) || !ValidWindowID(window) || !ValidPaneID(pane) {
			continue
		}
		index, err := strconv.Atoi(fields[3])
		if err != nil || index < 0 {
			continue
		}
		if windowID == "" || index < lowestIndex {
			windowID, paneID, lowestIndex = window, pane, index
		}
	}
	return windowID, paneID
}

// LaunchConductorWindow creates a detached, role-stamped Conductor window in
// its own session and removes the placeholder of a newly created session.
func LaunchConductorWindow(ctx context.Context, server, cwd, shellCmd string) (WindowBirth, error) {
	placeholder, err := EnsureSessionOnServer(ctx, server, ConductorSessionName)
	if err != nil {
		return WindowBirth{}, fmt.Errorf("ensure %s session: %w", ConductorSessionName, err)
	}
	name := conductorWindowName
	if placeholder == "" {
		// An existing session may contain a same-named window whose role was cleared.
		// Give the new window a unique target until its role is stamped.
		name += "-" + rand.Text()
	}
	target := conductorWindowTarget(name)
	args := buildConductorWindowArgs(name, cwd, shellCmd)
	if ValidWindowID(placeholder) {
		args = append(args, ";", "kill-window", "-t", placeholder)
	}
	createCtx, cancel := context.WithTimeout(ctx, TmuxTimeout)
	defer cancel()
	lines, err := tmuxExecServer(createCtx, server, args...)
	if err == nil && len(lines) == 0 {
		err = fmt.Errorf("new-window -P returned no output, want session, window id, pane id")
	}
	var birth WindowBirth
	if err == nil {
		birth, err = parseWindowBirth(lines[0])
	}
	if err != nil {
		// A timed-out client can leave the create running on the server.
		killCtx, killCancel := context.WithTimeout(context.WithoutCancel(ctx), TmuxTimeout)
		defer killCancel()
		_, _ = tmuxExecServer(killCtx, server, "kill-window", "-t", target)
		if ValidWindowID(placeholder) {
			_, _ = tmuxExecServer(killCtx, server, "kill-window", "-t", placeholder)
		}
		return WindowBirth{}, fmt.Errorf("create conductor window: %w", err)
	}
	return birth, nil
}

func conductorWindowTarget(name string) string {
	return exactWindowInSession(ConductorSessionName, "="+name)
}

func buildConductorWindowArgs(name, cwd, shellCmd string) []string {
	args := buildCreateWindowWithCommandArgs(ConductorSessionName, name, cwd, shellCmd, nil)
	args = append([]string{args[0], "-d"}, args[1:]...)
	target := conductorWindowTarget(name)
	args = appendOptionOps(args, target, []WindowOptionOp{RoleOp(validate.RoleConductor)})
	if name != conductorWindowName {
		args = append(args, ";", "rename-window", "-t", target, conductorWindowName)
	}
	return args
}
