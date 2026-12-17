package tmux

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestQuoteTmuxArg(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", `""`},
		{"simple", `"simple"`},
		{"a b", `"a b"`},
		{`say "hi"`, `"say \"hi\""`},
		{`back\slash`, `"back\\slash"`},
		{"$HOME", `"\$HOME"`},
		{"${FOO}", `"\${FOO}"`},
		{"#{session_name}\t#{window_id}", `"#{session_name}\t#{window_id}"`},
		{"a;b #c ~d 'e'", `"a;b #c ~d 'e'"`},
	}
	for _, tc := range cases {
		if got := quoteTmuxArg(tc.in); got != tc.want {
			t.Errorf("quoteTmuxArg(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestFormatTmuxCommand(t *testing.T) {
	t.Run("eligible single command", func(t *testing.T) {
		line, count, ok := formatTmuxCommand([]string{"list-sessions", "-F", "#{session_id}\t#{session_name}"})
		if !ok || count != 1 {
			t.Fatalf("formatTmuxCommand() = (%q, %d, %v), want ok=true count=1", line, count, ok)
		}
		want := `"list-sessions" "-F" "#{session_id}\t#{session_name}"`
		if line != want {
			t.Errorf("line = %q, want %q", line, want)
		}
	})

	t.Run("eligible chained command with bare semicolons", func(t *testing.T) {
		args := []string{
			"set-option", "-w", "-t", "@1", "@rk_win_role", "agent",
			";",
			"set-option", "-w", "-t", "@1", "@rk_win_note", "a;b",
		}
		line, count, ok := formatTmuxCommand(args)
		if !ok || count != 2 {
			t.Fatalf("formatTmuxCommand() = (%q, %d, %v), want ok=true count=2", line, count, ok)
		}
		want := `"set-option" "-w" "-t" "@1" "@rk_win_role" "agent" ; "set-option" "-w" "-t" "@1" "@rk_win_note" "a;b"`
		if line != want {
			t.Errorf("line = %q, want %q", line, want)
		}
	})

	rejectCases := []struct {
		name string
		args []string
	}{
		{"empty", nil},
		{"leading semicolon", []string{";", "list-sessions"}},
		{"trailing semicolon", []string{"list-sessions", ";"}},
		{"consecutive semicolons", []string{"list-sessions", ";", ";", "list-clients"}},
		{"newline in arg", []string{"set-option", "-s", "@x", "line1\nline2"}},
		{"carriage return in arg", []string{"set-option", "-s", "@x", "a\rb"}},
		{"nul in arg", []string{"set-option", "-s", "@x", "a\x00b"}},
		{"control char in arg", []string{"set-option", "-s", "@x", "a\x1bb"}},
		{"kill-server", []string{"kill-server"}},
		{"new-session", []string{"new-session", "-d", "-s", "foo"}},
		{"start-server", []string{"start-server"}},
		{"source-file", []string{"source-file", "/tmp/tmux.conf"}},
		{"attach-session", []string{"attach-session", "-t", "foo"}},
		{"detach-client", []string{"detach-client"}},
		{"refresh-client", []string{"refresh-client"}},
		{"load-buffer", []string{"load-buffer", "-"}},
		{"save-buffer", []string{"save-buffer", "-"}},
		{"wait-for", []string{"wait-for", "sig"}},
		{"if-shell", []string{"if-shell", "-F", "1", "display-message -p ok"}},
		{"if alias", []string{"if", "-F", "1", "display-message -p ok"}},
		{"run-shell", []string{"run-shell", "true"}},
		{"run alias", []string{"run", "true"}},
		{"confirm-before", []string{"confirm-before", "kill-pane"}},
		{"confirm alias", []string{"confirm", "kill-pane"}},
		{"leading client flag -f", []string{"-f", "/tmp/tmux.conf", "source-file", "/tmp/tmux.conf"}},
		{"ineligible second segment in chain", []string{"list-sessions", ";", "kill-server"}},
	}
	for _, tc := range rejectCases {
		t.Run("reject "+tc.name, func(t *testing.T) {
			if line, count, ok := formatTmuxCommand(tc.args); ok {
				t.Errorf("formatTmuxCommand(%v) = (%q, %d, true), want ok=false", tc.args, line, count)
			}
		})
	}
}

func TestReadControlBlock(t *testing.T) {
	t.Run("skips async notifications and collects multi-line payload", func(t *testing.T) {
		stream := strings.Join([]string{
			"%output %1 hello world",
			"%window-renamed @1 work",
			"%session-changed $0 main",
			"%layout-change @1 abcd",
			"%begin 1700000000 42 1",
			"line one",
			"%end 1700000000 99 1", // non-matching token inside payload must NOT close block
			"line two",
			"%end 1700000000 42 1",
			"",
		}, "\n")
		got, err := readControlBlock(bufio.NewReader(strings.NewReader(stream)), controlFlagsStdin)
		if err != nil {
			t.Fatalf("readControlBlock() error = %v", err)
		}
		want := "line one\n%end 1700000000 99 1\nline two\n"
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("skips interleaved flags=0 async hook blocks (both %end and %error) when reading flags=1", func(t *testing.T) {
		stream := strings.Join([]string{
			"%begin 1700000000 10 0",
			"hook-output-1",
			"%end 1700000000 10 0",
			"%begin 1700000000 11 0",
			"hook-error-ignored",
			"%error 1700000000 11 0",
			"%begin 1700000000 12 1",
			"real-reply",
			"%end 1700000000 12 1",
			"",
		}, "\n")
		got, err := readControlBlock(bufio.NewReader(strings.NewReader(stream)), controlFlagsStdin)
		if err != nil {
			t.Fatalf("readControlBlock() error = %v", err)
		}
		if got != "real-reply\n" {
			t.Errorf("got %q, want %q", got, "real-reply\n")
		}
	})

	t.Run("empty block returns empty string", func(t *testing.T) {
		stream := "%begin 1700000000 1 1\n%end 1700000000 1 1\n"
		got, err := readControlBlock(bufio.NewReader(strings.NewReader(stream)), controlFlagsStdin)
		if err != nil {
			t.Fatalf("readControlBlock() error = %v", err)
		}
		if got != "" {
			t.Errorf("got %q, want empty", got)
		}
	})

	t.Run("single empty line preserves trailing newline", func(t *testing.T) {
		stream := "%begin 1700000000 2 1\n\n%end 1700000000 2 1\n"
		got, err := readControlBlock(bufio.NewReader(strings.NewReader(stream)), controlFlagsStdin)
		if err != nil {
			t.Fatalf("readControlBlock() error = %v", err)
		}
		if got != "\n" {
			t.Errorf("got %q, want %q", got, "\n")
		}
	})

	t.Run("error block returns cmdPipeError with diagnostic text", func(t *testing.T) {
		stream := "%begin 1700000000 3 1\ninvalid option: @nope\n%error 1700000000 3 1\n"
		_, err := readControlBlock(bufio.NewReader(strings.NewReader(stream)), controlFlagsStdin)
		var ctrlErr *cmdPipeError
		if !errors.As(err, &ctrlErr) {
			t.Fatalf("err = %T (%v), want *cmdPipeError", err, err)
		}
		if !strings.Contains(err.Error(), "invalid option: @nope") {
			t.Errorf("err = %q, want diagnostic text", err.Error())
		}
	})

	t.Run("large payload over 128 KiB", func(t *testing.T) {
		bigLine := strings.Repeat("x", 160*1024)
		stream := "%begin 1700000000 4 1\n" + bigLine + "\n%end 1700000000 4 1\n"
		got, err := readControlBlock(bufio.NewReaderSize(strings.NewReader(stream), 4096), controlFlagsStdin)
		if err != nil {
			t.Fatalf("readControlBlock() error = %v", err)
		}
		if got != bigLine+"\n" {
			t.Errorf("got len=%d, want %d", len(got), len(bigLine)+1)
		}
	})

	t.Run("exit before begin returns errPipeClosedBeforeBegin", func(t *testing.T) {
		stream := "%output %1 bye\n%exit\n"
		_, err := readControlBlock(bufio.NewReader(strings.NewReader(stream)), controlFlagsStdin)
		if !errors.Is(err, errPipeClosedBeforeBegin) {
			t.Fatalf("err = %v, want errPipeClosedBeforeBegin", err)
		}
	})

	t.Run("EOF mid-block returns transport error (not closedBeforeBegin)", func(t *testing.T) {
		stream := "%begin 1700000000 5 1\npartial line\n"
		_, err := readControlBlock(bufio.NewReader(strings.NewReader(stream)), controlFlagsStdin)
		if err == nil {
			t.Fatal("expected error on truncated block")
		}
		if errors.Is(err, errPipeClosedBeforeBegin) {
			t.Errorf("mid-block EOF must not be errPipeClosedBeforeBegin: %v", err)
		}
	})
}

func TestParsePanesBySession_NoLinkedWindowDuplication(t *testing.T) {
	// Simulate `list-panes -a` when window @1 is linked into both "alpha" and "_rk-pin-1".
	paneRow := strings.Join([]string{
		"@1", "%1", "0", "/tmp", "zsh", "1", "", "0", "", "", "", "0", "", "0", "", "", "",
	}, listDelim)
	lines := []string{
		"alpha" + listDelim + paneRow,
		"_rk-pin-1" + listDelim + paneRow,
	}
	got := parsePanesBySession(lines)
	if len(got) != 2 {
		t.Fatalf("sessions = %d, want 2", len(got))
	}
	if len(got["alpha"]["@1"]) != 1 {
		t.Errorf("alpha @1 panes = %d, want 1", len(got["alpha"]["@1"]))
	}
	if len(got["_rk-pin-1"]["@1"]) != 1 {
		t.Errorf("_rk-pin-1 @1 panes = %d, want 1", len(got["_rk-pin-1"]["@1"]))
	}
}

// startIsolatedCmdPipeServer starts a throwaway rk-test-* tmux server with
// `-f /dev/null` and a silent `sleep 60` pane (avoiding ambient ~/.tmux.conf
// and interactive $SHELL startup noise) and registers t.Cleanup teardown.
// Skips when tmux is not installed.
func startIsolatedCmdPipeServer(t *testing.T, role string) string {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not on PATH")
	}
	sock := testSocketName(role)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := Run(ctx, append(serverArgs(sock), "-f", "/dev/null", "new-session", "-d", "-s", "alpha", "-n", "win0", "sleep", "60"), RunOpts{}); err != nil {
		t.Fatalf("new-session on %s: %v", sock, err)
	}
	t.Cleanup(func() {
		_ = KillServer(sock)
	})
	return sock
}

// waitForPanesCommand polls until all expected sessions, windows, and panes
// report cmd so the post-fork / pre-exec "tmux" -> cmd transition cannot race
// baseline capture against subsequent queries.
func waitForPanesCommand(t *testing.T, ctx context.Context, sock string, wantWinCounts map[string]int, linkedWindowName string, wantLinkedPanes int, cmd string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	var last map[string][]WindowInfo
	var lastErr error
	for {
		last, lastErr = ListAllWindowsAndPanes(ctx, sock)
		if lastErr == nil && panesCommandSettled(last, wantWinCounts, linkedWindowName, wantLinkedPanes, cmd) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("panes did not settle to %q within deadline (err=%v, last=%+v)", cmd, lastErr, last)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("context canceled waiting for panes to settle to %q: %v (last=%+v)", cmd, ctx.Err(), last)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func panesCommandSettled(all map[string][]WindowInfo, wantWinCounts map[string]int, linkedWindowName string, wantLinkedPanes int, cmd string) bool {
	for sess, wantWins := range wantWinCounts {
		ws := all[sess]
		if len(ws) != wantWins {
			return false
		}
		for _, w := range ws {
			if w.PaneCommand != cmd || len(w.Panes) == 0 {
				return false
			}
			if w.Name == linkedWindowName && len(w.Panes) != wantLinkedPanes {
				return false
			}
			for _, p := range w.Panes {
				if p.Command != cmd {
					return false
				}
			}
		}
	}
	return true
}

func TestListAllWindowsAndPanes_Equivalence(t *testing.T) {
	sock := startIsolatedCmdPipeServer(t, "allwin")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Create additional windows, split panes, options, a second session, and a
	// linked window across sessions to exercise linked-window pane deduplication.
	// Use explicit `sleep 60` panes so shell rc startup never churns
	// pane_current_command, advances window_activity, or stalls tmux 3.8's
	// FORMAT_TIME_LIMIT during /proc/<pgrp>/cmdline reads.
	cmds := [][]string{
		{"new-window", "-d", "-t", "=alpha:", "-n", "win1", "sleep", "60"},
		{"split-window", "-d", "-t", "=alpha:=win0", "sleep", "60"},
		{"new-session", "-d", "-s", "beta", "-n", "b0", "sleep", "60"},
		{"new-window", "-d", "-t", "=beta:", "-n", "b1", "sleep", "60"},
		{"new-session", "-d", "-s", "_rk-pin-test", "-n", "pin-placeholder", "sleep", "60"},
		{"link-window", "-s", "=alpha:=win0", "-t", "=_rk-pin-test:"},
	}
	for _, c := range cmds {
		if _, err := tmuxExecServer(ctx, sock, c...); err != nil {
			t.Fatalf("setup %v: %v", c, err)
		}
	}

	waitForPanesCommand(t, ctx, sock, map[string]int{
		"alpha":        2,
		"beta":         2,
		"_rk-pin-test": 2,
	}, "win0", 2, "sleep")

	// Set a window option on alpha:win0 so option parsing is covered too.
	alphaWins, err := ListWindows(ctx, "alpha", sock)
	if err != nil || len(alphaWins) < 2 {
		t.Fatalf("ListWindows(alpha) = %+v, %v", alphaWins, err)
	}
	if err := SetWindowOptions(ctx, alphaWins[0].WindowID, sock, []WindowOptionOp{
		{Key: ColorOption, Value: strPtr("4")},
		{Key: NoteOption, Value: strPtr("1700000000:hello world")},
	}); err != nil {
		t.Fatalf("SetWindowOptions: %v", err)
	}

	// Collect per-session baseline via ListWindows.
	sessions := []string{"alpha", "beta", "_rk-pin-test"}
	want := make(map[string][]WindowInfo, len(sessions))
	for _, s := range sessions {
		ws, err := ListWindows(ctx, s, sock)
		if err != nil {
			t.Fatalf("ListWindows(%s): %v", s, err)
		}
		want[s] = ws
	}

	// Compare both subprocess and cmdpipe execution paths against baseline.
	for _, usePipe := range []bool{false, true} {
		name := "subprocess"
		if usePipe {
			name = "cmdpipe"
		}
		t.Run(name, func(t *testing.T) {
			if usePipe {
				EnableCommandPipe()
				t.Cleanup(DisableCommandPipe)
			} else {
				DisableCommandPipe()
			}
			got, err := ListAllWindowsAndPanes(ctx, sock)
			if err != nil {
				t.Fatalf("ListAllWindowsAndPanes: %v", err)
			}
			for _, s := range sessions {
				if len(got[s]) != len(want[s]) {
					t.Fatalf("session %s: len(got)=%d want=%d", s, len(got[s]), len(want[s]))
				}
				for i := range want[s] {
					// Zero wall-clock-derived Activity string in case second boundary ticked.
					g, w := got[s][i], want[s][i]
					g.Activity, w.Activity = "", ""
					if !reflect.DeepEqual(g, w) {
						t.Errorf("session %s window[%d] mismatch:\n got: %+v\nwant: %+v", s, i, g, w)
					}
				}
			}
			// Linked window alpha:win0 in _rk-pin-test must have exactly 2 panes (never 4).
			var linkedWin *WindowInfo
			for i := range got["_rk-pin-test"] {
				if got["_rk-pin-test"][i].WindowID == alphaWins[0].WindowID {
					linkedWin = &got["_rk-pin-test"][i]
					break
				}
			}
			if linkedWin == nil || len(linkedWin.Panes) != 2 {
				t.Fatalf("linked window panes = %+v, want 2 panes", linkedWin)
			}
		})
	}
}

func TestCmdPipe_RoundTripSpecialCharsChainsAndFallback(t *testing.T) {
	sock := startIsolatedCmdPipeServer(t, "cmdpipe-rt")
	EnableCommandPipe()
	t.Cleanup(DisableCommandPipe)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// 1. Special characters round-trip verbatim without expansion.
	specials := []string{
		`a b "quotes" \backslash $HOME ${USER} ; #hash ~tilde 'single'`,
		"tab\tseparated\tvalue",
		"#{session_name}",
		"",
	}
	for i, val := range specials {
		opt := fmt.Sprintf("@rk_test_sp_%d", i)
		if _, err := tmuxExecRawServer(ctx, sock, "set-option", "-s", opt, val); err != nil {
			t.Fatalf("set-option %s: %v", opt, err)
		}
		got, err := tmuxExecRawServer(ctx, sock, "show-option", "-sv", opt)
		if err != nil {
			t.Fatalf("show-option %s: %v", opt, err)
		}
		got = strings.TrimSuffix(got, "\n")
		if got != val {
			t.Errorf("case %d: got %q, want %q", i, got, val)
		}
	}

	// 2. Chained SetWindowOptions (bare `;`) runs cleanly over the pipe.
	wins, err := ListWindows(ctx, "alpha", sock)
	if err != nil || len(wins) == 0 {
		t.Fatalf("ListWindows: %v", err)
	}
	wid := wins[0].WindowID
	if err := SetWindowOptions(ctx, wid, sock, []WindowOptionOp{
		{Key: ColorOption, Value: strPtr("2")},
		{Key: NoteOption, Value: strPtr("1700000001:semi;colon $var")},
	}); err != nil {
		t.Fatalf("SetWindowOptions over pipe: %v", err)
	}
	gotColor, err := GetWindowOption(ctx, wid, sock, ColorOption)
	if err != nil || gotColor != "2" {
		t.Fatalf("GetWindowOption(color) = %q, %v; want \"2\"", gotColor, err)
	}
	gotNote, err := GetWindowOption(ctx, wid, sock, NoteOption)
	if err != nil || gotNote != "1700000001:semi;colon $var" {
		t.Fatalf("GetWindowOption(note) = %q, %v", gotNote, err)
	}

	// 3. Failing chained command returns error AND leaves pipe healthy for next call.
	_, chainErr := tmuxExecServer(ctx, sock,
		"set-option", "-w", "-t", "@999999", "@rk_bad", "1",
		";",
		"set-option", "-s", "@rk_after_fail", "should_not_set",
	)
	if chainErr == nil {
		t.Fatal("expected error from invalid target in chain")
	}
	if _, err := tmuxExecRawServer(ctx, sock, "show-option", "-sv", "@rk_after_fail"); err == nil {
		t.Error("@rk_after_fail should not have been set after earlier chain error")
	}
	// Verify pipe is still synchronized after %error.
	if sessLines, err := tmuxExecServer(ctx, sock, "list-sessions", "-F", "#{session_name}"); err != nil || len(sessLines) == 0 || sessLines[0] != "alpha" {
		t.Fatalf("pipe desync after chain error: lines=%v err=%v", sessLines, err)
	}

	// 4. Newline argument falls back transparently to RunOutput.
	if _, err := tmuxExecRawServer(ctx, sock, "set-option", "-s", "@rk_nl", "line1\nline2"); err != nil {
		t.Fatalf("newline fallback set-option: %v", err)
	}
	gotNL, err := tmuxExecRawServer(ctx, sock, "show-option", "-sv", "@rk_nl")
	if err != nil {
		t.Fatalf("show-option @rk_nl: %v", err)
	}
	if strings.TrimSuffix(gotNL, "\n") != "line1\nline2" {
		t.Errorf("got %q, want %q", gotNL, "line1\nline2")
	}

	// 5. Ineligible command (new-session) falls back transparently.
	if _, err := tmuxExecServer(ctx, sock, "new-session", "-d", "-s", "second"); err != nil {
		t.Fatalf("new-session fallback: %v", err)
	}
	if !HasSession(ctx, sock, "second") {
		t.Error("HasSession(second) = false after fallback new-session")
	}
}

func TestCmdPipe_IfShellFallbackAndHooksStaySynchronized(t *testing.T) {
	sock := startIsolatedCmdPipeServer(t, "cmdpipe-hooks")
	EnableCommandPipe()
	t.Cleanup(DisableCommandPipe)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Warm the command pipe.
	if _, err := tmuxExecServer(ctx, sock, "list-sessions", "-F", "#{session_name}"); err != nil {
		t.Fatalf("warm list-sessions: %v", err)
	}

	// 1. Install a live tmux hook that emits a flags=0 %begin/%end block after
	// every set-option; verify subsequent pipe reads stay 100% synchronized.
	if _, err := tmuxExecServer(ctx, sock, "set-hook", "-g", "after-set-option", `display-message -p "hook-fired"`); err != nil {
		t.Fatalf("set-hook: %v", err)
	}
	for i := 0; i < 5; i++ {
		want := fmt.Sprintf("val-%d", i)
		if _, err := tmuxExecServer(ctx, sock, "set-option", "-s", "@rk_hook_test", want); err != nil {
			t.Fatalf("iter %d set-option: %v", i, err)
		}
		got, err := tmuxExecRawServer(ctx, sock, "show-option", "-sv", "@rk_hook_test")
		if err != nil {
			t.Fatalf("iter %d show-option: %v", i, err)
		}
		if strings.TrimSpace(got) != want {
			t.Fatalf("iter %d: show-option = %q, want %q (pipe desynchronized by flags=0 hook block)", i, got, want)
		}
	}
	if _, err := tmuxExecServer(ctx, sock, "set-hook", "-gu", "after-set-option"); err != nil {
		t.Fatalf("unset hook: %v", err)
	}

	// 2. Exercise if-shell callers (SetWindowPRNudge and KillWindowCtx) with
	// command pipe active — must fall back to RunOutput and leave pipe healthy.
	if _, err := tmuxExecServer(ctx, sock, "new-window", "-d", "-t", "=alpha:", "-n", "multi"); err != nil {
		t.Fatalf("new-window: %v", err)
	}
	if _, err := tmuxExecServer(ctx, sock, "split-window", "-d", "-t", "=alpha:=multi"); err != nil {
		t.Fatalf("split-window: %v", err)
	}
	wins, err := ListWindows(ctx, "alpha", sock)
	if err != nil || len(wins) < 2 {
		t.Fatalf("ListWindows: %+v, %v", wins, err)
	}
	var multiID string
	for _, w := range wins {
		if w.Name == "multi" {
			multiID = w.WindowID
			break
		}
	}
	if multiID == "" {
		t.Fatal("could not locate multi window")
	}

	// ComparePRNudgeState uses if-shell internally.
	applied, err := ComparePRNudgeState(ctx, multiID, sock, "", "nudged-v1")
	if err != nil || !applied {
		t.Fatalf("ComparePRNudgeState over active cmdpipe = (%v, %v), want (true, nil)", applied, err)
	}
	applied, err = ComparePRNudgeState(ctx, multiID, sock, "wrong-expected", "nudged-v2")
	if err != nil || applied {
		t.Fatalf("ComparePRNudgeState(mismatch) = (%v, %v), want (false, nil)", applied, err)
	}

	// KillWindowCtx uses if-shell to refuse killing a multi-pane window.
	if err := KillWindowCtx(ctx, multiID, sock); err == nil || !strings.Contains(err.Error(), "has other panes") {
		t.Fatalf("KillWindowCtx on 2-pane window = %v, want 'has other panes' error", err)
	}

	// Verify the command pipe is still 100% synchronized after if-shell fallbacks.
	sessLines, err := tmuxExecServer(ctx, sock, "list-sessions", "-F", "#{session_name}")
	if err != nil || len(sessLines) != 1 || sessLines[0] != "alpha" {
		t.Fatalf("list-sessions after if-shell = %v, %v; want [alpha]", sessLines, err)
	}
}

func TestListAllWindowsAndPanes_DelimiterAndPaneDegradation(t *testing.T) {
	// Drive ListAllWindowsAndPanes through a fake in-memory pipe installed on
	// defaultCmdPipePool so we test its exact ErrNoFieldDelimiter propagation
	// and transient list-panes failure degradation deterministically.
	origPool := defaultCmdPipePool
	t.Cleanup(func() { defaultCmdPipePool = origPool })

	makeFakePool := func(responses []string) *cmdPipePool {
		pool := newCmdPipePool()
		pool.enable()
		pool.probeFn = func(context.Context, string) (string, error) { return "boot", nil }
		pool.spawnFn = func(_, _ string, _ Features) (*cmdPipe, error) {
			inR, inW, err := os.Pipe()
			if err != nil {
				return nil, err
			}
			outR, outW, err := os.Pipe()
			if err != nil {
				_ = inR.Close()
				_ = inW.Close()
				return nil, err
			}
			exited := make(chan struct{})
			go func() {
				defer close(exited)
				defer func() {
					_ = inR.Close()
					_ = outW.Close()
				}()
				// Emit initial attach block.
				_, _ = io.WriteString(outW, "%begin 1 1 0\n%end 1 1 0\n")
				scanner := bufio.NewScanner(inR)
				for _, resp := range responses {
					if !scanner.Scan() {
						return
					}
					_, _ = io.WriteString(outW, resp)
				}
			}()
			return &cmdPipe{
				stdinW:  inW,
				stdoutR: outR,
				reader:  bufio.NewReaderSize(outR, 4096),
				cancel:  func() { _ = inW.Close() },
				exited:  exited,
			}, nil
		}
		return pool
	}

	t.Run("ErrNoFieldDelimiter propagates from list-windows -a", func(t *testing.T) {
		defaultCmdPipePool = makeFakePool([]string{
			"%begin 1 2 1\nalpha_sanitized_no_tabs_at_all\n%end 1 2 1\n",
		})
		t.Cleanup(func() { _ = defaultCmdPipePool.closeAll(true) })

		_, err := ListAllWindowsAndPanes(context.Background(), "fake-srv")
		if !errors.Is(err, ErrNoFieldDelimiter) {
			t.Fatalf("ListAllWindowsAndPanes() err = %v, want ErrNoFieldDelimiter", err)
		}
	})

	t.Run("transient list-panes -a failure returns windows with empty Panes", func(t *testing.T) {
		// Minimal valid window line matching parseWindows's >= 8 fields after session prefix.
		winLine := strings.Join([]string{
			"alpha", "@1", "0", "main", "/tmp", "1700000000", "1", "zsh", "",
		}, listDelim)
		defaultCmdPipePool = makeFakePool([]string{
			"%begin 1 2 1\n" + winLine + "\n%end 1 2 1\n",
			"%begin 1 3 1\ncan't find panes\n%error 1 3 1\n",
		})
		t.Cleanup(func() { _ = defaultCmdPipePool.closeAll(true) })

		got, err := ListAllWindowsAndPanes(context.Background(), "fake-srv")
		if err != nil {
			t.Fatalf("ListAllWindowsAndPanes() err = %v, want nil on non-fatal pane failure", err)
		}
		if len(got["alpha"]) != 1 || got["alpha"][0].WindowID != "@1" || len(got["alpha"][0].Panes) != 0 {
			t.Fatalf("got = %+v, want 1 window @1 with empty Panes", got)
		}
	})
}

func TestCmdPipe_DeadServerNoResurrect(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not on PATH")
	}
	deadSock := testSocketName("cmdpipe-dead")
	EnableCommandPipe()
	t.Cleanup(DisableCommandPipe)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := tmuxExecServer(ctx, deadSock, "list-sessions", "-F", "#{session_name}")
	if err == nil {
		t.Fatal("expected error querying dead socket")
	}
	if ServerAlive(ctx, deadSock) == nil {
		t.Fatalf("dead socket %s was unexpectedly resurrected", deadSock)
	}
}

func TestCmdPipe_ConcurrentRaceAndSinglePipe(t *testing.T) {
	sock := startIsolatedCmdPipeServer(t, "cmdpipe-race")

	pool := newCmdPipePool()
	pool.enable()
	t.Cleanup(func() { _ = pool.closeAll(true) })

	var spawns atomic.Int32
	origSpawn := pool.spawnFn
	pool.spawnFn = func(server, bootstrap string, feats Features) (*cmdPipe, error) {
		spawns.Add(1)
		return origSpawn(server, bootstrap, feats)
	}

	const workers = 16
	const iters = 10
	var wg sync.WaitGroup
	errCh := make(chan error, workers*iters)

	for g := 0; g < workers; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			for i := 0; i < iters; i++ {
				out, handled, err := pool.exec(ctx, sock, []string{"list-sessions", "-F", "#{session_name}"})
				if err != nil || !handled || strings.TrimSpace(out) != "alpha" {
					errCh <- fmt.Errorf("g=%d i=%d: out=%q handled=%v err=%v", id, i, out, handled, err)
					return
				}
			}
		}(g)
	}
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Error(err)
	}
	if got := spawns.Load(); got != 1 {
		t.Errorf("spawn count = %d, want 1 persistent pipe for all %d concurrent calls", got, workers*iters)
	}
}

func TestCmdPipe_TimeoutKillsAndRecovers(t *testing.T) {
	sock := startIsolatedCmdPipeServer(t, "cmdpipe-timeout")

	pool := newCmdPipePool()
	pool.enable()
	t.Cleanup(func() { _ = pool.closeAll(true) })

	var wedgedPID atomic.Int32
	var callNum atomic.Int32
	pool.spawnFn = func(server, bootstrap string, feats Features) (*cmdPipe, error) {
		if callNum.Add(1) == 1 {
			// Spawn a direct `sleep` child (no shell) with a pre-filled initial
			// attach block ahead of stdoutR so attach drains immediately and the
			// subsequent command read blocks until ctx times out and kills sleep.
			stdinR, stdinW, err := os.Pipe()
			if err != nil {
				return nil, err
			}
			stdoutR, stdoutW, err := os.Pipe()
			if err != nil {
				_ = stdinR.Close()
				_ = stdinW.Close()
				return nil, err
			}
			pipeCtx, cancel := context.WithCancel(context.Background())
			cmd := exec.CommandContext(pipeCtx, "sleep", "30")
			cmd.Stdin = stdinR
			cmd.Stdout = stdoutW
			cmd.Stderr = io.Discard
			if err := cmd.Start(); err != nil {
				cancel()
				return nil, err
			}
			_ = stdinR.Close()
			_ = stdoutW.Close()
			wedgedPID.Store(int32(cmd.Process.Pid))
			exited := make(chan struct{})
			go func() {
				_ = cmd.Wait()
				close(exited)
			}()
			return &cmdPipe{
				stdinW:  stdinW,
				stdoutR: stdoutR,
				reader:  bufio.NewReaderSize(io.MultiReader(strings.NewReader("%begin 1 1 0\n%end 1 1 0\n"), stdoutR), 4096),
				cancel:  cancel,
				cmd:     cmd,
				exited:  exited,
			}, nil
		}
		return spawnCmdPipe(server, bootstrap, feats)
	}

	// Call 1: hits wedged pipe and times out.
	shortCtx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	_, handled, err := pool.exec(shortCtx, sock, []string{"list-sessions", "-F", "#{session_name}"})
	if !handled || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("call 1: handled=%v err=%v, want handled=true DeadlineExceeded", handled, err)
	}
	if pid := int(wedgedPID.Load()); pid > 0 && testPIDAlive(pid) {
		t.Errorf("wedged pipe process %d still alive after timeout kill", pid)
	}

	// Call 2: opens a fresh real pipe and succeeds.
	ctx, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel2()
	out, handled, err := pool.exec(ctx, sock, []string{"list-sessions", "-F", "#{session_name}"})
	if !handled || err != nil || strings.TrimSpace(out) != "alpha" {
		t.Fatalf("call 2 recovery: out=%q handled=%v err=%v, want alpha", out, handled, err)
	}
}

func TestCmdPipe_KillServerAndEvictCleanup(t *testing.T) {
	t.Run("EvictCommandPipe kills child process", func(t *testing.T) {
		sock := startIsolatedCmdPipeServer(t, "cmdpipe-evict")
		EnableCommandPipe()
		t.Cleanup(DisableCommandPipe)

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := tmuxExecServer(ctx, sock, "list-sessions", "-F", "#{session_name}"); err != nil {
			t.Fatalf("list-sessions: %v", err)
		}

		slot := defaultCmdPipePool.getOrCreateSlot(sock)
		pipe := slot.getPipe()
		if pipe == nil || pipe.cmd == nil || pipe.cmd.Process == nil {
			t.Fatal("expected active pipe after list-sessions")
		}
		pid := pipe.cmd.Process.Pid

		EvictCommandPipe(sock)
		if testPIDAlive(pid) {
			t.Errorf("pipe child pid %d still alive after EvictCommandPipe", pid)
		}
	})

	t.Run("KillServer evicts pipe and kills child process", func(t *testing.T) {
		sock := startIsolatedCmdPipeServer(t, "cmdpipe-kill")
		EnableCommandPipe()
		t.Cleanup(DisableCommandPipe)

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := tmuxExecServer(ctx, sock, "list-sessions", "-F", "#{session_name}"); err != nil {
			t.Fatalf("list-sessions: %v", err)
		}

		slot := defaultCmdPipePool.getOrCreateSlot(sock)
		pipe := slot.getPipe()
		if pipe == nil || pipe.cmd == nil || pipe.cmd.Process == nil {
			t.Fatal("expected active pipe after list-sessions")
		}
		pid := pipe.cmd.Process.Pid

		if err := KillServer(sock); err != nil {
			t.Fatalf("KillServer: %v", err)
		}
		if testPIDAlive(pid) {
			t.Errorf("pipe child pid %d still alive after KillServer", pid)
		}
	})
}

func BenchmarkFetchSessions_SubprocessVsGlobalCmdPipe(b *testing.B) {
	if _, err := exec.LookPath("tmux"); err != nil {
		b.Skip("tmux not on PATH")
	}
	sock := testSocketName("bench-fetch")
	ctx := context.Background()
	const numSessions = 8
	for i := 0; i < numSessions; i++ {
		sName := fmt.Sprintf("s%02d", i)
		if err := Run(ctx, append(serverArgs(sock), "new-session", "-d", "-s", sName, "-n", "w0"), RunOpts{}); err != nil {
			b.Fatalf("new-session %s: %v", sName, err)
		}
		if err := Run(ctx, append(serverArgs(sock), "new-window", "-d", "-t", "="+sName+":", "-n", "w1"), RunOpts{}); err != nil {
			b.Fatalf("new-window %s: %v", sName, err)
		}
	}
	b.Cleanup(func() {
		DisableCommandPipe()
		_ = KillServer(sock)
	})

	b.Run("Before_PerSessionSubprocess", func(b *testing.B) {
		DisableCommandPipe()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			sess, err := ListSessionsStrict(ctx, sock)
			if err != nil {
				b.Fatal(err)
			}
			_, _ = ListClients(ctx, sock)
			for _, s := range sess {
				if _, err := ListWindows(ctx, s.Name, sock); err != nil {
					b.Fatal(err)
				}
			}
		}
	})

	b.Run("After_GlobalSubprocess", func(b *testing.B) {
		DisableCommandPipe()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if _, err := ListSessionsStrict(ctx, sock); err != nil {
				b.Fatal(err)
			}
			_, _ = ListClients(ctx, sock)
			if _, err := ListAllWindowsAndPanes(ctx, sock); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("After_GlobalCmdPipe", func(b *testing.B) {
		EnableCommandPipe()
		b.Cleanup(DisableCommandPipe)
		// Warm the single persistent pipe once (steady-state daemon).
		if _, err := ListSessionsStrict(ctx, sock); err != nil {
			b.Fatal(err)
		}
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if _, err := ListSessionsStrict(ctx, sock); err != nil {
				b.Fatal(err)
			}
			_, _ = ListClients(ctx, sock)
			if _, err := ListAllWindowsAndPanes(ctx, sock); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func TestCmdPipe_NoTargetFlagsAndZeroSessionAttach(t *testing.T) {
	if got := cmdPipeClientFlags(Features{}); got != "ignore-size,no-output" {
		t.Errorf("stock flags = %q, want ignore-size,no-output", got)
	}
	if got := cmdPipeClientFlags(Features{NoTarget: true}); got != "ignore-size,no-target,no-output" {
		t.Errorf("no-target flags = %q, want ignore-size,no-target,no-output", got)
	}

	gotStock := cmdPipeAttachArgs("runkit", "main", Features{})
	wantStock := []string{"-L", "runkit", "-C", "attach-session", "-t", "=main", "-f", "ignore-size,no-output"}
	if !reflect.DeepEqual(gotStock, wantStock) {
		t.Errorf("stock attach args = %v, want %v", gotStock, wantStock)
	}

	gotZero := cmdPipeAttachArgs("runkit", "", Features{NoTarget: true})
	wantZero := []string{"-L", "runkit", "-C", "attach-session", "-f", "ignore-size,no-target,no-output"}
	if !reflect.DeepEqual(gotZero, wantZero) {
		t.Errorf("zero-session no-target attach args = %v, want %v", gotZero, wantZero)
	}

	// Stock tmux declines errNoSessions (falls back to subprocess).
	stockPool := newCmdPipePool()
	stockPool.enable()
	stockPool.serverFeaturesFn = func(context.Context, string) Features { return Features{} }
	stockPool.probeFn = func(context.Context, string) (string, error) { return "", errNoSessions }
	spawned := false
	stockPool.spawnFn = func(_, _ string, _ Features) (*cmdPipe, error) {
		spawned = true
		return nil, errors.New("should not spawn")
	}
	if _, handled, err := stockPool.exec(context.Background(), "srv", []string{"list-sessions"}); handled || err != nil {
		t.Fatalf("stock zero-session exec = (handled=%v, err=%v), want (false, nil)", handled, err)
	}
	if spawned {
		t.Fatal("stock pool attempted spawn on zero-session server")
	}

	// With NoTarget, errNoSessions proceeds to spawn with empty bootstrap.
	customPool := newCmdPipePool()
	customPool.enable()
	customPool.serverFeaturesFn = func(context.Context, string) Features { return Features{NoTarget: true} }
	customPool.probeFn = func(context.Context, string) (string, error) { return "", errNoSessions }
	var gotBootstrap string
	var gotFeats Features
	customPool.spawnFn = func(_ string, bootstrap string, feats Features) (*cmdPipe, error) {
		spawned = true
		gotBootstrap = bootstrap
		gotFeats = feats
		return nil, errors.New("fake spawn stop")
	}
	_, _, _ = customPool.exec(context.Background(), "srv", []string{"list-sessions"})
	if !spawned {
		t.Fatal("no-target pool did not attempt zero-session spawn")
	}
	if gotBootstrap != "" || !gotFeats.NoTarget {
		t.Errorf("spawn args = (bootstrap=%q, feats=%+v), want (\"\", NoTarget=true)", gotBootstrap, gotFeats)
	}
}
