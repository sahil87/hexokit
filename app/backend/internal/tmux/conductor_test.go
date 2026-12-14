package tmux

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"hexokit/internal/validate"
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
	format := strings.Join([]string{"#{pid}", "#{session_name}", "#{window_id}", "#{pane_id}"}, listDelim)
	const shell = "agent; exec sh"
	for _, tc := range []struct {
		name, target, stampTarget string
		start                     []string
	}{
		{"new session", "", "=_rk-conductor:", []string{"new-session", "-d", "-P", "-F", format, "-s", "_rk-conductor"}},
		{"existing session", "=_rk-conductor:8", "=_rk-conductor:8", []string{"new-window", "-d", "-P", "-F", format, "-t", "=_rk-conductor:8"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := buildConductorWindowArgs(tc.target, "/a b", shell)
			want := append(tc.start, "-n", "conductor", "-c", "/a b", shell,
				";", "set-option", "-w", "-t", tc.stampTarget, RoleOption, validate.RoleConductor.String())
			if !slices.Equal(got, want) {
				t.Errorf("argv = %q, want %q", got, want)
			}
		})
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

	birth, err := LaunchConductorWindow(ctx, server, t.TempDir(), "sleep 30", "boot")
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
	first, err := LaunchConductorWindow(ctx, server, dir, "sleep 30", "boot")
	if err != nil {
		t.Fatal(err)
	}
	if err := SetWindowOptions(ctx, first.WindowID, server, []WindowOptionOp{RoleOp(validate.RoleNone)}); err != nil {
		t.Fatal(err)
	}
	second, err := LaunchConductorWindow(ctx, server, dir, "sleep 30", "boot")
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
			t.Errorf("window %s has name %q", window.WindowID, window.Name)
		}
	}
}

func TestLaunchConductorWindowInSessionGroup(t *testing.T) {
	server := withSessionOrderTmux(t)
	ctx, cancel := context.WithTimeout(t.Context(), TmuxTimeout)
	defer cancel()
	const peer = "00-peer"
	if _, err := runConductorTmux(ctx, server,
		"new-session", "-d", "-s", ConductorSessionName, "-n", "notes", ";",
		"new-session", "-d", "-s", peer, "-t", ConductorSessionName,
	); err != nil {
		t.Fatal(err)
	}
	birth, err := LaunchConductorWindow(ctx, server, t.TempDir(), "sleep 30", "boot")
	if err != nil {
		t.Fatal(err)
	}
	if birth.Session != ConductorSessionName {
		t.Fatalf("birth session = %q, want %q", birth.Session, ConductorSessionName)
	}
	for _, session := range []string{ConductorSessionName, peer} {
		windows, err := ListWindows(ctx, session, server)
		if err != nil || len(windows) != 2 {
			t.Fatalf("windows in %q = %+v, error %v, want notes and Conductor", session, windows, err)
		}
		notes := slices.ContainsFunc(windows, func(w WindowInfo) bool {
			return w.Name == "notes" && w.Role == validate.RoleNone
		})
		conductor := slices.ContainsFunc(windows, func(w WindowInfo) bool {
			return w.WindowID == birth.WindowID && w.Role == validate.RoleConductor
		})
		if !notes || !conductor {
			t.Errorf("windows in %q = %+v, want unmarked notes and role-stamped %s", session, windows, birth.WindowID)
		}
	}
}

func TestLaunchConductorWindowMissingServer(t *testing.T) {
	server := testSocketName("conductor-absent")
	ctx := t.Context()
	if birth, err := LaunchConductorWindow(ctx, server, t.TempDir(), "sleep 30", ""); err == nil {
		t.Fatalf("launched on a missing server: %+v", birth)
	}
	if _, err := os.Lstat(filepath.Join(SocketDir(), server)); !os.IsNotExist(err) {
		t.Fatalf("socket exists after failed launch: %v", err)
	}
}

func TestConductorCleanupActions(t *testing.T) {
	before := map[string]bool{"@1": true, "@2": true}
	windows := []conductorLaunchWindow{
		{id: "@1"},
		{id: "@2", hasRole: true, session: ConductorSessionName},
		{id: "@2", hasRole: true, session: "00-peer"},
		{id: "@3", hasRole: true},
		{id: "@3", hasRole: true}, // linked into another session
		{id: "@4"},
	}
	clearOld := []string{"set-option", "-w", "-u", "-t", "@2", RoleOption}
	tests := []struct {
		receipt string
		want    [][]string
	}{
		{"", [][]string{clearOld, {"kill-window", "-t", "@3"}}},
		{"@4", [][]string{{"kill-window", "-t", "@4"}, clearOld, {"set-option", "-w", "-u", "-t", "@3", RoleOption}}},
		{"@2", [][]string{clearOld, {"set-option", "-w", "-u", "-t", "@3", RoleOption}}},
	}
	for _, tc := range tests {
		if got := conductorCleanupActions(windows, tc.receipt, before); !slices.EqualFunc(got, tc.want, slices.Equal[[]string]) {
			t.Errorf("cleanup with receipt %q = %q, want %q", tc.receipt, got, tc.want)
		}
	}
}

func TestLaunchConductorWindowTimeoutBeforeBirthPreservesNotes(t *testing.T) {
	server := withSessionOrderTmux(t)
	ctx, cancel := context.WithTimeout(t.Context(), TmuxTimeout)
	defer cancel()
	const peer = "00-peer"
	if _, err := runConductorTmux(ctx, server,
		"new-session", "-d", "-s", ConductorSessionName, "-n", "notes", ";",
		"new-session", "-d", "-s", peer, "-t", ConductorSessionName,
	); err != nil {
		t.Fatal(err)
	}
	realTmux := Binary()
	if realTmux == "tmux" {
		if _, err := exec.LookPath("tmux"); err != nil {
			t.Fatal(err)
		}
	}
	bin := t.TempDir()
	shim := "#!/bin/sh\nif [ \"$4\" = has-session ]; then exec sleep 5; fi\nexec \"$RK_TEST_CONDUCTOR_TMUX\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "tmux"), []byte(shim), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RK_TEST_CONDUCTOR_TMUX", realTmux)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	launchCtx, cancelLaunch := context.WithTimeout(t.Context(), time.Second)
	defer cancelLaunch()
	if _, err := LaunchConductorWindow(launchCtx, server, t.TempDir(), "sleep 30", "boot"); err == nil || launchCtx.Err() == nil {
		t.Fatalf("launch error = %v, context error = %v, want a timeout", err, launchCtx.Err())
	}
	for _, session := range []string{ConductorSessionName, peer} {
		windows, err := ListWindows(t.Context(), session, server)
		if err != nil || len(windows) != 1 || windows[0].Name != "notes" || windows[0].Role != validate.RoleNone {
			t.Fatalf("notes window in %q was changed after pre-birth timeout: %+v, error %v", session, windows, err)
		}
	}
}

func TestLaunchConductorWindowRejectsHookMisdirectedRole(t *testing.T) {
	server := withSessionOrderTmux(t)
	ctx, cancel := context.WithTimeout(t.Context(), TmuxTimeout)
	defer cancel()
	hook := "new-window -t =_rk-conductor: -n notes 'sleep 30'"
	if _, err := runConductorTmux(ctx, server, "set-hook", "-g", "after-new-session", hook); err != nil {
		t.Fatal(err)
	}
	if _, err := LaunchConductorWindow(ctx, server, t.TempDir(), "sleep 30", "boot"); err == nil ||
		!strings.Contains(err.Error(), "conductor role missing from window") {
		t.Fatalf("launch error = %v, want a role verification failure", err)
	}
	windows, err := ListWindows(ctx, ConductorSessionName, server)
	if err != nil || len(windows) != 1 || windows[0].Name != "notes" || windows[0].Role != validate.RoleNone {
		t.Fatalf("expected only the cleared notes window after rollback: %+v, error %v", windows, err)
	}
}

func TestLaunchConductorWindowWithMaximumIndexOccupied(t *testing.T) {
	server := withSessionOrderTmux(t)
	ctx, cancel := context.WithTimeout(t.Context(), TmuxTimeout)
	defer cancel()
	if _, err := runConductorTmux(ctx, server, "new-session", "-d", "-s", ConductorSessionName, "-n", "notes"); err != nil {
		t.Fatal(err)
	}
	maximum := exactWindowInSession(ConductorSessionName, "2147483647")
	if _, err := runConductorTmux(ctx, server, "move-window", "-s", ExactSessionTarget(ConductorSessionName), "-t", maximum); err != nil {
		t.Fatal(err)
	}
	birth, err := LaunchConductorWindow(ctx, server, t.TempDir(), "sleep 30", "boot")
	if err != nil {
		t.Fatal(err)
	}
	windows, err := listConductorLaunchWindows(ctx, server)
	if err != nil {
		t.Fatal(err)
	}
	for _, window := range windows {
		if window.id == birth.WindowID && window.index == 0 && window.hasRole {
			return
		}
	}
	t.Fatalf("receipt window %s missing from the lowest free index: %+v", birth.WindowID, windows)
}

func TestLaunchConductorWindowCleansUpAfterRenameAndTimeout(t *testing.T) {
	server := withSessionOrderTmux(t)
	setupCtx, cancelSetup := context.WithTimeout(t.Context(), TmuxTimeout)
	defer cancelSetup()
	// Move and rename the stamped window before holding the tmux client
	// open. Only the birth receipt can locate it in this case.
	hook := "set-option -w -t =_rk-conductor: @rk_win_role conductor ; move-window -s =_rk-conductor: -t =boot:8 ; rename-window -t =boot:8 renamed ; run-shell 'sleep 3'"
	if _, err := runConductorTmux(setupCtx, server, "set-hook", "-g", "after-new-session", hook); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if _, err := LaunchConductorWindow(ctx, server, t.TempDir(), "sleep 30", "boot"); err == nil || ctx.Err() == nil {
		t.Fatalf("launch error = %v, context error = %v, want a timeout", err, ctx.Err())
	}
	windows, err := ListWindows(t.Context(), ConductorSessionName, server)
	if err != nil || len(windows) != 0 {
		t.Fatalf("failed launch left windows: %+v, err %v", windows, err)
	}
	if window, _, err := FindConductorWindow(t.Context(), server); err != nil || window != "" {
		t.Fatalf("failed launch left a role-stamped window %q: %v", window, err)
	}
	if _, err := runConductorTmux(setupCtx, server, "set-hook", "-gu", "after-new-session"); err != nil {
		t.Fatal(err)
	}
	birth, err := LaunchConductorWindow(t.Context(), server, t.TempDir(), "sleep 30", "boot")
	if err != nil {
		t.Fatal(err)
	}
	windows, err = ListWindows(t.Context(), ConductorSessionName, server)
	if err != nil || len(windows) != 1 || windows[0].WindowID != birth.WindowID || windows[0].Role != validate.RoleConductor {
		t.Fatalf("retry did not leave a single Conductor: %+v, err %v", windows, err)
	}
}

func TestLaunchConductorWindowLeavesReplacementServerAlone(t *testing.T) {
	isolatedSocketDir(t)
	original := withSessionOrderTmux(t)
	replacement := withSessionOrderTmux(t)
	ctx, cancel := context.WithTimeout(t.Context(), TmuxTimeout)
	defer cancel()
	role := validate.RoleConductor.String()
	// The replacement reuses @1 and otherwise matches the receipt. Mark @0
	// as well so rollback would try both a kill and a role unset.
	if _, err := runConductorTmux(ctx, replacement,
		"new-session", "-d", "-s", ConductorSessionName, "-n", "notes", "sleep 30", ";",
		"set-option", "-w", "-t", "@1", RoleOption, role, ";",
		"set-option", "-w", "-t", "@0", RoleOption, role,
	); err != nil {
		t.Fatal(err)
	}

	realTmux := Binary()
	if realTmux == "tmux" {
		if _, err := exec.LookPath("tmux"); err != nil {
			t.Fatal(err)
		}
	}
	bin := t.TempDir()
	// Redirect the original socket name after emitting the real birth receipt.
	shim := `#!/bin/sh
if [ "$1" = -N ] && [ "$2" = -L ] && [ "$3" = "$RK_TEST_CONDUCTOR_ORIGINAL" ]; then
  if [ "$4" = has-session ]; then
    "$RK_TEST_CONDUCTOR_TMUX" "$@" || exit
    : > "$RK_TEST_CONDUCTOR_SWITCH"
    exit
  fi
  if [ -f "$RK_TEST_CONDUCTOR_SWITCH" ]; then
    shift 3
    set -- -N -L "$RK_TEST_CONDUCTOR_REPLACEMENT" "$@"
  fi
fi
exec "$RK_TEST_CONDUCTOR_TMUX" "$@"
`
	if err := os.WriteFile(filepath.Join(bin, "tmux"), []byte(shim), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RK_TEST_CONDUCTOR_TMUX", realTmux)
	t.Setenv("RK_TEST_CONDUCTOR_ORIGINAL", original)
	t.Setenv("RK_TEST_CONDUCTOR_REPLACEMENT", replacement)
	t.Setenv("RK_TEST_CONDUCTOR_SWITCH", filepath.Join(bin, "switched"))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	if _, err := LaunchConductorWindow(ctx, original, t.TempDir(), "sleep 30", "boot"); err == nil ||
		!strings.Contains(err.Error(), "tmux server changed before verification of conductor window @1") {
		t.Fatalf("launch error = %v, want rejection of the replacement server", err)
	}
	windows, err := listConductorLaunchWindows(ctx, replacement)
	if err != nil || len(windows) != 2 {
		t.Fatalf("replacement windows after rollback = %+v, error %v", windows, err)
	}
	for _, window := range windows {
		if !window.hasRole {
			t.Errorf("rollback cleared the replacement server's role on window %s", window.id)
		}
	}
}

func TestLaunchConductorWindowRejectsMovedReceiptWindow(t *testing.T) {
	server := withSessionOrderTmux(t)
	ctx, cancel := context.WithTimeout(t.Context(), TmuxTimeout)
	defer cancel()
	hook := "move-window -s =_rk-conductor: -t =boot:9"
	if _, err := runConductorTmux(ctx, server, "set-hook", "-g", "after-set-option", hook); err != nil {
		t.Fatal(err)
	}
	if _, err := LaunchConductorWindow(ctx, server, t.TempDir(), "sleep 30", "boot"); err == nil ||
		!strings.Contains(err.Error(), "in "+ConductorSessionName) {
		t.Fatalf("launch error = %v, want rejection of the moved window", err)
	}
	windows, err := ListWindows(ctx, "boot", server)
	if err != nil || len(windows) != 1 {
		t.Fatalf("rollback should leave only the original boot window: %+v, error %v", windows, err)
	}
	if window, _, err := FindConductorWindow(ctx, server); err != nil || window != "" {
		t.Fatalf("moved Conductor was not cleaned up: window %q, error %v", window, err)
	}
}
