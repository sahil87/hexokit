package tmux

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"hexokit/internal/validate"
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

const windowBirthFormat = "#{pid}" + listDelim + "#{session_name}" + listDelim + "#{window_id}" + listDelim + "#{pane_id}"
const conductorRoleFormat = "#{==:#{" + RoleOption + "}," + string(validate.RoleConductor) + "}"

type conductorLaunchWindow struct {
	id, session string
	index       int
	hasRole     bool
	serverPID   int
}

// LaunchConductorWindow creates a detached, role-stamped window. If supplied,
// requiredSession must still exist when tmux runs the creation batch.
func LaunchConductorWindow(ctx context.Context, server, cwd, shellCmd, requiredSession string) (WindowBirth, error) {
	ctx, cancel := context.WithTimeout(ctx, TmuxTimeout)
	defer cancel()
	windows, err := listConductorLaunchWindows(ctx, server)
	if err != nil {
		return WindowBirth{}, fmt.Errorf("inspect conductor session: %w", err)
	}
	before := make(map[string]bool, len(windows))
	for _, window := range windows {
		before[window.id] = true
	}

	var args []string
	if requiredSession != "" {
		args = []string{"has-session", "-t", "=" + requiredSession, ";"}
	}
	args = append(args, buildConductorWindowArgs(conductorBirthTarget(windows), cwd, shellCmd)...)
	out, runErr := runConductorTmux(ctx, server, args...)
	birth, serverPID, birthErr := parseConductorBirth(string(out))
	err = errors.Join(runErr, birthErr)
	if err == nil {
		err = verifyConductorBirth(ctx, server, birth.WindowID, serverPID)
	}
	if err == nil {
		return birth, nil
	}

	// Before a receipt arrives, the pre-launch snapshot is the only evidence
	// of which server owns the windows that rollback may change.
	if serverPID == 0 && len(windows) != 0 {
		serverPID = windows[0].serverPID
	}
	cleanupErr := cleanupConductorWindow(ctx, server, birth.WindowID, serverPID, before)
	return WindowBirth{}, fmt.Errorf("create conductor window: %w", errors.Join(err, cleanupErr))
}

var conductorLaunchWindowsFormat = strings.Join([]string{
	"#{pid}", "#{window_id}", "#{window_index}", conductorRoleFormat, "#{session_name}",
}, listDelim)

func listConductorLaunchWindows(ctx context.Context, server string) ([]conductorLaunchWindow, error) {
	out, err := runConductorTmux(ctx, server, "list-windows", "-a", "-F", conductorLaunchWindowsFormat)
	if err != nil {
		return nil, err
	}
	var windows []conductorLaunchWindow
	for _, line := range strings.Split(string(out), "\n") {
		if line == "" {
			continue
		}
		fields := strings.SplitN(line, listDelim, 5)
		if len(fields) != 5 || !ValidWindowID(fields[1]) {
			return nil, fmt.Errorf("invalid tmux window row %q", line)
		}
		serverPID, err := strconv.Atoi(fields[0])
		if err != nil || serverPID <= 0 {
			return nil, fmt.Errorf("invalid tmux server pid %q", fields[0])
		}
		index, err := strconv.Atoi(fields[2])
		if err != nil || index < 0 {
			return nil, fmt.Errorf("invalid tmux window index %q", fields[2])
		}
		windows = append(windows, conductorLaunchWindow{
			serverPID: serverPID, id: fields[1], index: index, hasRole: fields[3] == "1", session: fields[4],
		})
	}
	return windows, nil
}

// The socket-directory lock serializes allocation of a window index.
func conductorBirthTarget(windows []conductorLaunchWindow) string {
	occupied := make(map[int]bool)
	for _, window := range windows {
		if window.session == ConductorSessionName {
			occupied[window.index] = true
		}
	}
	if len(occupied) == 0 {
		return ""
	}
	index := 0
	for occupied[index] {
		index++
	}
	return exactWindowInSession(ConductorSessionName, strconv.Itoa(index))
}

func buildConductorWindowArgs(target, cwd, shellCmd string) []string {
	args := []string{"new-window", "-d", "-P", "-F", windowBirthFormat, "-t", target}
	if target == "" {
		args = []string{"new-session", "-d", "-P", "-F", windowBirthFormat, "-s", ConductorSessionName}
		target = ExactSessionTarget(ConductorSessionName)
	}
	args = append(args, "-n", conductorWindowName, "-c", cwd)
	if shellCmd != "" {
		args = append(args, shellCmd)
	}
	return appendOptionOps(args, target, []WindowOptionOp{RoleOp(validate.RoleConductor)})
}

func parseConductorBirth(out string) (WindowBirth, int, error) {
	for _, line := range strings.Split(out, "\n") {
		pidText, row, _ := strings.Cut(line, listDelim)
		serverPID, pidErr := strconv.Atoi(pidText)
		birth, err := parseWindowBirth(row)
		if err == nil && birth.Session == ConductorSessionName &&
			ValidWindowID(birth.WindowID) && ValidPaneID(birth.PaneID) && pidErr == nil && serverPID > 0 {
			return birth, serverPID, nil
		}
	}
	return WindowBirth{}, 0, fmt.Errorf("tmux creation returned no valid window receipt")
}

func verifyConductorBirth(ctx context.Context, server, windowID string, serverPID int) error {
	format := "#{pid}" + listDelim + "#{window_id}" + listDelim + "#{session_name}" + listDelim + conductorRoleFormat
	// A grouped or linked window has the same ID in each session.
	target := exactWindowInSession(ConductorSessionName, windowID)
	out, err := runConductorTmux(ctx, server, "display-message", "-p", "-t", target, format)
	if err != nil {
		return fmt.Errorf("verify conductor window %s in %s: %w", windowID, ConductorSessionName, err)
	}
	fields := strings.Split(strings.TrimSpace(string(out)), listDelim)
	if len(fields) != 4 || fields[1] != windowID || fields[2] != ConductorSessionName {
		return fmt.Errorf("tmux did not return conductor window %s in %s", windowID, ConductorSessionName)
	}
	if fields[0] != strconv.Itoa(serverPID) {
		return fmt.Errorf("tmux server changed before verification of conductor window %s", windowID)
	}
	if fields[3] != "1" {
		return fmt.Errorf("conductor role missing from window %s", windowID)
	}
	return nil
}

func cleanupConductorWindow(ctx context.Context, server, windowID string, serverPID int, before map[string]bool) error {
	if serverPID <= 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), TmuxTimeout)
	defer cancel()
	windows, listErr := listConductorLaunchWindows(ctx, server)
	var cleanupErr error
	matchPID := fmt.Sprintf("#{==:#{pid},%d}", serverPID)
	for _, args := range conductorCleanupActions(windows, windowID, before) {
		// tmux evaluates the PID and executes the command in one request.
		// The inner argv contains only validated IDs and fixed option names.
		if _, err := runConductorTmux(ctx, server, "if-shell", "-F", matchPID, strings.Join(args, " ")); err != nil && !IsServerGone(err) {
			cleanupErr = errors.Join(cleanupErr, err)
		}
	}
	if listErr != nil && !IsServerGone(listErr) {
		cleanupErr = errors.Join(cleanupErr, listErr)
	}
	if cleanupErr != nil {
		return fmt.Errorf("clean up conductor launch: %w", cleanupErr)
	}
	return nil
}

func conductorCleanupActions(windows []conductorLaunchWindow, receiptID string, before map[string]bool) [][]string {
	var actions [][]string
	handled := make(map[string]bool)
	if receiptID != "" && !before[receiptID] {
		actions = append(actions, []string{"kill-window", "-t", receiptID})
		handled[receiptID] = true
	}
	for _, window := range windows {
		if !window.hasRole || handled[window.id] {
			continue
		}
		handled[window.id] = true
		// A role-carrying window absent from the snapshot is the best
		// ownership evidence when the client never received a birth ID.
		if receiptID == "" && !before[window.id] {
			actions = append(actions, []string{"kill-window", "-t", window.id})
		} else {
			actions = append(actions, appendOptionOps(nil, window.id, []WindowOptionOp{RoleOp(validate.RoleNone)}))
		}
	}
	return actions
}

// Retain stdout on failure. Tmux writes the birth receipt before running hooks
// and later commands in the batch.
func runConductorTmux(ctx context.Context, server string, args ...string) ([]byte, error) {
	prefix := append([]string{"-N"}, serverArgs(server)...)
	return runOutput(ctx, append(prefix, args...), RunOpts{})
}
