package tmux

import (
	"context"
	"slices"
	"strings"
	"testing"

	"rk/internal/validate"
)

func TestParseConductorPanes(t *testing.T) {
	row := func(window, role, pane, index string) string {
		return strings.Join([]string{window, role, pane, index}, listDelim)
	}
	role := validate.RoleConductor.String()
	plain := row("@0", "", "%0", "0")
	tests := []struct {
		name         string
		lines        []string
		window, pane string
	}{
		{"empty", nil, "", ""},
		{"no role carrier", []string{plain, row("@1", "operator", "%1", "0")}, "", ""},
		{"malformed rows", []string{role, row("@1", role, "%1", "x"), row("bad", role, "%2", "0")}, "", ""},
		{
			"first role carrier with its lowest-index pane",
			[]string{plain, row("@4", role, "%6", "9"), row("@5", role, "%7", "0"), row("@4", role, "%8", "2")},
			"@4", "%8",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			window, pane := parseConductorPanes(tt.lines)
			if window != tt.window || pane != tt.pane {
				t.Errorf("got window %q, pane %q, want %q, %q", window, pane, tt.window, tt.pane)
			}
		})
	}
}

func TestBuildConductorWindowArgs(t *testing.T) {
	const shell = "agent; exec sh"
	got := buildConductorWindowArgs(conductorWindowName, "/a b", shell)
	want := []string{
		"new-window", "-d", "-P", "-F", strings.Join([]string{"#{session_name}", "#{window_id}", "#{pane_id}"}, listDelim),
		"-a", "-t", "=_rk-conductor:", "-n", "conductor", "-c", "/a b", shell,
		";", "set-option", "-w", "-t", "=_rk-conductor:=conductor", RoleOption, validate.RoleConductor.String(),
	}
	if !slices.Equal(got, want) {
		t.Errorf("argv = %q, want %q", got, want)
	}
}

func TestLaunchConductorWindow(t *testing.T) {
	server := withSessionOrderTmux(t)
	ctx := context.Background()
	// A same-named tab without the role must never satisfy the singleton probe.
	if _, err := CreateWindowWithOptionsID("boot", conductorWindowName, t.TempDir(), server, nil); err != nil {
		t.Fatal(err)
	}
	if window, pane, err := FindConductorWindow(ctx, server); err != nil || window != "" || pane != "" {
		t.Fatalf("find before launch = (%q, %q, %v), want a miss", window, pane, err)
	}

	birth, err := LaunchConductorWindow(ctx, server, t.TempDir(), "sleep 30")
	if err != nil {
		t.Fatal(err)
	}
	if birth.Session != ConductorSessionName || !ValidWindowID(birth.WindowID) || !ValidPaneID(birth.PaneID) {
		t.Fatalf("unexpected window birth: %+v", birth)
	}
	windows, err := ListWindows(ctx, ConductorSessionName, server)
	if err != nil || len(windows) != 1 {
		t.Fatalf("conductor session windows = %+v, err %v, want one window", windows, err)
	}
	w := windows[0]
	if w.WindowID != birth.WindowID || w.Name != conductorWindowName || w.Role != validate.RoleConductor {
		t.Fatalf("unexpected conductor window: %+v", w)
	}
	if window, pane, err := FindConductorWindow(ctx, server); err != nil || window != birth.WindowID || pane != birth.PaneID {
		t.Errorf("find after launch = (%q, %q, %v), want %+v", window, pane, err, birth)
	}
}

func TestLaunchConductorWindowAfterRoleClear(t *testing.T) {
	server := withSessionOrderTmux(t)
	ctx := context.Background()
	dir := t.TempDir()
	first, err := LaunchConductorWindow(ctx, server, dir, "sleep 30")
	if err != nil {
		t.Fatal(err)
	}
	if err := SetWindowOptions(ctx, first.WindowID, server, []WindowOptionOp{RoleOp(validate.RoleNone)}); err != nil {
		t.Fatal(err)
	}
	second, err := LaunchConductorWindow(ctx, server, dir, "sleep 30")
	if err != nil {
		t.Fatal(err)
	}
	if second.WindowID == first.WindowID {
		t.Fatalf("relaunch returned the cleared window %s", first.WindowID)
	}
	if window, pane, err := FindConductorWindow(ctx, server); err != nil || window != second.WindowID || pane != second.PaneID {
		t.Errorf("find after relaunch = (%q, %q, %v), want %+v", window, pane, err, second)
	}
	windows, err := ListWindows(ctx, ConductorSessionName, server)
	if err != nil || len(windows) != 2 {
		t.Fatalf("conductor session windows = %+v, err %v, want original and replacement windows", windows, err)
	}
	for _, window := range windows {
		if window.Name != conductorWindowName {
			t.Errorf("window %s retained a temporary name %q", window.WindowID, window.Name)
		}
	}
}
