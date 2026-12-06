package tmux

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestListWindowsStrict(t *testing.T) {
	server, session := withRealSessionTmux(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	windows, err := ListWindowsStrict(ctx, session, server)
	if err != nil || len(windows) != 2 {
		t.Fatalf("windows=%v err=%v", windows, err)
	}
	for _, w := range windows {
		if len(w.Panes) != 1 {
			t.Fatalf("missing panes: %+v", w)
		}
	}
	if _, err := ListWindowsStrict(ctx, "missing", server); err == nil {
		t.Fatal("strict read hid a disappeared session")
	}
	if _, err := ListWindows(ctx, "missing", server); err != nil {
		t.Fatalf("dashboard tolerance changed: %v", err)
	}
}

// Both window projections read the option pair, including a JSON stamp with
// delimiters of its own. Malformed option text cannot split a window line.
func TestListPRNudgeWindowOptions(t *testing.T) {
	server, session := withRealSessionTmux(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	windows, err := ListWindowsStrict(ctx, session, server)
	if err != nil || len(windows) == 0 {
		t.Fatalf("list windows: %+v, %v", windows, err)
	}
	id := windows[0].WindowID
	if err := SetWindowOption(ctx, id, server, PRNudgeOption, "off"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		raw, want string
	}{
		{`{"pr":"https://github.com/example/repo/pull/7","ci":{"head":"abcd","rounds":1}}`, `{"pr":"https://github.com/example/repo/pull/7","ci":{"head":"abcd","rounds":1}}`},
		{"broken\tstamp\nwith another line", "invalid"},
	} {
		if err := SetWindowOption(ctx, id, server, PRNudgeStateOption, tc.raw); err != nil {
			t.Fatal(err)
		}
		windows, err := ListWindowsStrict(ctx, session, server)
		if err != nil || len(windows) != 2 || windows[0].PRNudge != "off" || windows[0].PRNudgeState != tc.want {
			t.Fatalf("window options: %+v, %v", windows, err)
		}
		layout, ok, err := ListLayoutWindow(ctx, server, id)
		if err != nil || !ok || layout.PRNudge != "off" || layout.PRNudgeState != tc.want {
			t.Fatalf("layout options: %+v, %v", layout, err)
		}
		if tc.raw == tc.want {
			opts, err := ShowWindowOptions(ctx, id, server)
			got := opts[PRNudgeStateOption]
			if unquoted, err := strconv.Unquote(got); err == nil {
				got = unquoted
			}
			if err != nil || got != tc.raw {
				t.Fatalf("tab show options: %+v, %v", opts, err)
			}
		}
	}
}

// The compare and write use the inventory representation, including values
// that end in a newline, and preserve an option replaced by another client.
func TestComparePRNudgeState(t *testing.T) {
	server, session := withRealSessionTmux(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	windows, err := ListWindowsStrict(ctx, session, server)
	if err != nil || len(windows) == 0 {
		t.Fatalf("list windows: %+v, %v", windows, err)
	}
	id := windows[0].WindowID
	const stamp = `{"pr":"https://example.test/has,comma/#x/}","kinds":{"ci":{"head":"aaa","rounds":1}}}`
	for _, tc := range []struct {
		raw, observed string
	}{
		{"", ""},
		{stamp, stamp},
		{"broken\n", "invalid"},
		{"broken ", "broken "},
		{"{\"pr\":\"incomplete\"}", "{\"pr\":\"incomplete\"}"},
		{strings.Repeat("x", MaxPRNudgeStampSize+1), "invalid"},
	} {
		if err := SetWindowOption(ctx, id, server, PRNudgeStateOption, tc.raw); err != nil {
			t.Fatal(err)
		}
		got, err := ListWindowsStrict(ctx, session, server)
		if err != nil || len(got) == 0 || got[0].PRNudgeState != tc.observed {
			t.Fatalf("inventory value: got %+v, want %q: %v", got, tc.observed, err)
		}
		if replaced, err := ComparePRNudgeState(ctx, id, server, tc.observed+"stale", stamp); err != nil || replaced {
			t.Fatalf("stale compare: replaced=%v, err=%v", replaced, err)
		}
		if replaced, err := ComparePRNudgeState(ctx, id, server, tc.observed, stamp); err != nil || !replaced {
			t.Fatalf("replace observed %q: replaced=%v, err=%v", tc.observed, replaced, err)
		}
		if got, err := GetWindowOption(ctx, id, server, PRNudgeStateOption); err != nil || got != stamp {
			t.Fatalf("stamp = %q, err=%v", got, err)
		}
		if cleared, err := ComparePRNudgeState(ctx, id, server, stamp, ""); err != nil || !cleared {
			t.Fatalf("clear: cleared=%v, err=%v", cleared, err)
		}
	}
	if err := SetWindowOption(ctx, id, server, PRNudgeStateOption, "malformed\n"); err != nil {
		t.Fatal(err)
	}
	if cleared, err := ComparePRNudgeState(ctx, id, server, "invalid", ""); err != nil || !cleared {
		t.Fatalf("clear malformed stamp: cleared=%v, err=%v", cleared, err)
	}
}

func TestListWindowsStrictPaneFailure(t *testing.T) {
	// The fake executable lets list-windows succeed but denies list-panes:
	// the dashboard reader tolerates this, while inventory must report it.
	dir := t.TempDir()
	script := "#!/bin/sh\ncase \"$*\" in\n *list-windows*) printf '@1\\t0\\twork\\t/tmp\\t0\\t1\\tzsh\\n';;\n *list-panes*) echo 'pane query denied' >&2; exit 1;;\n *) exit 1;;\nesac\n"
	if err := os.WriteFile(filepath.Join(dir, "tmux"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := ListWindowsStrict(ctx, "work", "rk-test-inventory"); err == nil || !strings.Contains(err.Error(), "pane query denied") {
		t.Fatalf("pane error: %v", err)
	}
	if _, err := ListWindows(ctx, "work", "rk-test-inventory"); err != nil {
		t.Fatalf("dashboard tolerance: %v", err)
	}
}

func TestListServersStrictCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ListServersStrict(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled discovery: %v", err)
	}
}

func TestListServersStrictMissingTmux(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, err := ListServersStrict(context.Background()); err == nil || !strings.Contains(err.Error(), "tmux") {
		t.Fatalf("missing tmux: %v", err)
	}
}
