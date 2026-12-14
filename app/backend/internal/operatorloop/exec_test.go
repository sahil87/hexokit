package operatorloop

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"hexokit/internal/cron"
	"hexokit/internal/operator"
)

// execRig stores a launched-run record + brief and returns the run's paths.
func execRig(t *testing.T, r *rig, changed ...string) (recPath, logPath string) {
	t.Helper()
	for _, id := range changed {
		if id != "gone" {
			r.addNoteItem(id)
		}
	}
	recPath = r.writeRun(Record{ID: runA, Server: testServer, Entry: "lp01", FiredAt: "2026-11-12T10:15:00Z",
		Changed: changed, Window: "run-aaaa"})
	dir := r.runsDir()
	briefPath, _ := BriefPath(dir, runA)
	if err := os.WriteFile(briefPath, []byte("the brief\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	logPath, _ = LogPath(dir, runA)
	return recPath, logPath
}

func doExec(t *testing.T, argv ...string) (ExecResult, string, string, []string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	var pushed []string
	res, err := Exec(context.Background(), ExecOptions{
		Server: testServer, RunID: runA, Argv: argv, Stdout: &stdout, Stderr: &stderr,
		Notify: func(_ context.Context, title, body string) { pushed = append(pushed, title+"|"+body) },
	})
	if err != nil {
		t.Fatal(err)
	}
	return res, stdout.String(), stderr.String(), pushed
}

func itemNotes(t *testing.T, r *rig, id string) []operator.Note {
	t.Helper()
	st, err := operator.Load(r.statePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range st.Tracked {
		if it.ID == id {
			return it.Notes
		}
	}
	t.Fatalf("no item %s", id)
	return nil
}

// TestExecSuccessRecordsOutcomeAndNoNote: a launcher that reads the brief on
// stdin, prints the exit-contract line and exits 0 ends the run cleanly.
func TestExecSuccessRecordsOutcomeAndNoNote(t *testing.T) {
	r := newRig(t)
	recPath, logPath := execRig(t, r, "pr-41")

	res, stdout, _, pushed := doExec(t, "sh", "-c", `cat; echo working; echo "outcome: first"; echo "• outcome: stub acted"`)
	if res.Failed || res.ExitCode != 0 || res.Outcome != "stub acted" {
		t.Fatalf("result = %+v", res)
	}
	if !strings.Contains(stdout, "the brief") || !strings.Contains(stdout, "outcome: stub acted") {
		t.Errorf("window stdout = %q (the brief must reach the launcher's stdin, output tee'd to the window)", stdout)
	}
	log, _ := os.ReadFile(logPath)
	if !strings.Contains(string(log), "working") || !strings.Contains(string(log), "the brief") {
		t.Errorf("run log = %q", log)
	}
	if st, _ := os.Stat(logPath); st.Mode().Perm() != 0o600 {
		t.Errorf("log perm = %v", st.Mode().Perm())
	}
	rec, _ := ReadRecord(recPath)
	if rec.ExitCode == nil || *rec.ExitCode != 0 || rec.Outcome != "stub acted" || !rec.Ended() || rec.StartedAt == "" || rec.Logged {
		t.Fatalf("record = %+v", rec)
	}
	if notes := itemNotes(t, r, "pr-41"); len(notes) != 1 {
		t.Errorf("a clean run must write no failure note: %+v", notes)
	}
	if len(pushed) != 0 {
		t.Errorf("clean run pushed: %v", pushed)
	}
}

// TestExecNonZeroWithoutOutcomeNotesChangedItems: exit 1 with no outcome line leaves a `by: run` note on every
// changed item still present, records exit 1 and pushes once.
func TestExecNonZeroWithoutOutcomeNotesChangedItems(t *testing.T) {
	r := newRig(t)
	recPath, _ := execRig(t, r, "pr-41", "gone", "pr-42")
	// "gone" was in the check's changed list but has since been removed.

	res, _, stderr, pushed := doExec(t, "sh", "-c", `echo "401 unauthorized" >&2; exit 1`)
	if !res.Failed || res.ExitCode != 1 || res.Outcome != "" {
		t.Fatalf("result = %+v", res)
	}
	if !strings.Contains(stderr, "401 unauthorized") {
		t.Errorf("stderr must reach the window: %q", stderr)
	}
	for _, id := range []string{"pr-41", "pr-42"} {
		notes := itemNotes(t, r, id)
		last := notes[len(notes)-1]
		if last.By != "run" || !strings.HasPrefix(last.Text, "run failed: exit 1 — ") || !strings.Contains(last.Text, "401 unauthorized") {
			t.Errorf("%s note = %+v", id, last)
		}
	}
	rec, _ := ReadRecord(recPath)
	if rec.ExitCode == nil || *rec.ExitCode != 1 || !rec.Ended() {
		t.Fatalf("record = %+v", rec)
	}
	if len(pushed) != 1 || !strings.Contains(pushed[0], "run failed: exit 1") {
		t.Errorf("pushed = %v", pushed)
	}
}

func TestExecExitZeroWithoutOutcomeIsFailure(t *testing.T) {
	r := newRig(t)
	execRig(t, r, "pr-41")
	res, _, _, _ := doExec(t, "sh", "-c", `echo done`)
	if !res.Failed || res.ExitCode != 0 {
		t.Fatalf("result = %+v", res)
	}
	notes := itemNotes(t, r, "pr-41")
	if !strings.HasPrefix(notes[len(notes)-1].Text, "run failed: exit 0 — ") {
		t.Errorf("notes = %+v", notes)
	}
}

func TestExecTailIsBoundedSingleLine(t *testing.T) {
	r := newRig(t)
	_, logPath := execRig(t, r, "pr-41")
	doExec(t, "sh", "-c", `i=0; while [ $i -lt 300 ]; do echo "line $i é"; i=$((i+1)); done; exit 3`)
	notes := itemNotes(t, r, "pr-41")
	text := notes[len(notes)-1].Text
	tail := strings.TrimPrefix(text, "run failed: exit 3 — ")
	if len(tail) > failureTailBytes || strings.ContainsAny(tail, "\n\r") || !strings.Contains(tail, "line 299") {
		t.Errorf("tail = %q", tail)
	}
	if got := logTail(logPath + ".missing"); got != "no output" {
		t.Errorf("missing log tail = %q", got)
	}
}

func TestExecTailStripsHeaderAndKeepsStartupError(t *testing.T) {
	t.Run("silent exit reports no output", func(t *testing.T) {
		r := newRig(t)
		execRig(t, r, "pr-41")
		doExec(t, "sh", "-c", `exit 1`)
		notes := itemNotes(t, r, "pr-41")
		if got := notes[len(notes)-1].Text; got != "run failed: exit 1 — no output" {
			t.Errorf("note = %q, want %q", got, "run failed: exit 1 — no output")
		}
	})
	t.Run("multiline auth error keeps opening line", func(t *testing.T) {
		r := newRig(t)
		execRig(t, r, "pr-41")
		const errOut = "No API key found for google-vertex.\n\n" +
			"Use /login to log into a provider via OAuth or API key. See:\n" +
			"  /home/linuxbrew/.linuxbrew/Cellar/pi-coding-agent/1.9.0/libexec/lib/node_modules/@earendil-works/pi-coding-agent/docs/providers.md\n" +
			"  /home/linuxbrew/.linuxbrew/Cellar/pi-coding-agent/1.9.0/libexec/lib/node_modules/@earendil-works/pi-coding-agent/docs/models.md\n"
		doExec(t, "sh", "-c", `printf %s "$1" >&2; exit 1`, "_", errOut)
		notes := itemNotes(t, r, "pr-41")
		got := notes[len(notes)-1].Text
		if !strings.HasPrefix(got, "run failed: exit 1 — No API key found for google-vertex.") {
			t.Errorf("note = %q, want opening error line preserved without run-exec header", got)
		}
	})
}

func TestExecCeilingKillsHungLauncher(t *testing.T) {
	r := newRig(t)
	recPath, _ := execRig(t, r, "pr-41")
	var stdout, stderr bytes.Buffer
	start := time.Now()
	res, err := Exec(context.Background(), ExecOptions{Server: testServer, RunID: runA, Ceiling: 300 * time.Millisecond,
		Argv: []string{"sh", "-c", "sleep 30"}, Stdout: &stdout, Stderr: &stderr})
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 10*time.Second || res.ExitCode != exitTimedOut || !res.Failed {
		t.Fatalf("result = %+v after %v", res, time.Since(start))
	}
	if rec, _ := ReadRecord(recPath); rec.ExitCode == nil || *rec.ExitCode != exitTimedOut {
		t.Fatalf("record = %+v", rec)
	}
}

func TestExecMissingLauncherBinary(t *testing.T) {
	r := newRig(t)
	execRig(t, r, "pr-41")
	res, _, stderr, _ := doExec(t, "/no/such/launcher")
	if res.ExitCode != exitStartFailed || !strings.Contains(stderr, "starting launcher") {
		t.Fatalf("result = %+v stderr = %q", res, stderr)
	}
}

func TestExecRejectsBadInputs(t *testing.T) {
	r := newRig(t)
	execRig(t, r, "pr-41")
	var buf bytes.Buffer
	for name, opts := range map[string]ExecOptions{
		"no argv":    {Server: testServer, RunID: runA, Stdout: &buf, Stderr: &buf},
		"bad run id": {Server: testServer, RunID: "../../x", Argv: []string{"true"}, Stdout: &buf, Stderr: &buf},
		"bad server": {Server: "a/b", RunID: runA, Argv: []string{"true"}, Stdout: &buf, Stderr: &buf},
		"no record":  {Server: testServer, RunID: runB, Argv: []string{"true"}, Stdout: &buf, Stderr: &buf},
	} {
		if _, err := Exec(context.Background(), opts); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestOutcomeCaptureAcrossWrites(t *testing.T) {
	c := &outcomeCapture{}
	for _, chunk := range []string{"noise\nout", "come: spl", "it\r\nmore\nout", "come: last, no newline"} {
		if _, err := c.Write([]byte(chunk)); err != nil {
			t.Fatal(err)
		}
	}
	if got := c.Outcome(); got != "last, no newline" {
		t.Errorf("outcome = %q", got)
	}
	d := &outcomeCapture{}
	d.Write([]byte("  outcome: indented\nxoutcome: no\n"))
	if got := d.Outcome(); got != "indented" {
		t.Errorf("outcome = %q, want indented", got)
	}
}

func TestOutcomeCaptureDecoration(t *testing.T) {
	for _, tc := range []struct {
		name, stdout, want string
	}{
		{"plain", "outcome: stub acted", "stub acted"},
		{"incident bullet", "• outcome: verified GA/GB/GC merged and RG released; …", "verified GA/GB/GC merged and RG released; …"},
		{"incident split", "…Ensure nothing after.• out\n\ncome: verified all seven failed items and recorded retry notes; …", "verified all seven failed items and recorded retry notes; …"},
		{"indented", "  outcome: indented", "indented"},
		{"dash", "- outcome: dash bullet", "dash bullet"},
		{"star", "* outcome: star bullet", "star bullet"},
		{"quote", "> outcome: quoted", "quoted"},
		{"nested", "  > - * • **outcome:** nested", "nested"},
		{"bold label", "**outcome:** bold label", "bold label"},
		{"bold line", "**outcome: bold all**", "bold all"},
		{"underscore label", "__outcome:__ bold label", "bold label"},
		{"underscore line", "__outcome: bold all__", "bold all"},
		{"backticks", "`outcome: in backticks`", "in backticks"},
		{"split wrapped", "> **out\n \t\r\n  come:** recovered\r\n", "recovered"},
		{"split interrupted", "• out\nnoise\ncome: ignored", ""},
		{"plain wins", "• outcome: earlier\noutcome: last", "last"},
		{"decorated wins", "outcome: earlier\n• outcome: last", "last"},
		{"split wins", "outcome: earlier\n• out\n\ncome: last", "last"},
		{"payload bullet", "outcome: printed • outcome: sample", "printed • outcome: sample"},
		{"midline bullet", "said so.• outcome: acted", "acted"},
		{"midline prose", "the expected outcome: X", ""},
		{"midline markers", "prose - outcome: X\nprose * outcome: Y\nprose > outcome: Z", ""},
		{"prefix word", "xoutcome: no", ""},
		{"empty", "outcome:", ""},
		{"empty decorated", "outcome: earlier\n  > **outcome: **", "earlier"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			capture := &outcomeCapture{}
			for i := 0; i < len(tc.stdout); i++ {
				if _, err := capture.Write([]byte(tc.stdout[i : i+1])); err != nil {
					t.Fatal(err)
				}
			}
			if got := capture.Outcome(); got != tc.want {
				t.Errorf("outcome = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestOutcomeCaptureSkipsOversizedLine(t *testing.T) {
	capture := &outcomeCapture{}
	_, _ = capture.Write([]byte("outcome: earlier\noutcome: "))
	_, _ = capture.Write([]byte(strings.Repeat("x", 2*maxOutcomeLineBytes)))
	if len(capture.partial) > maxOutcomeLineBytes {
		t.Fatalf("buffer retained %d bytes", len(capture.partial))
	}
	_, _ = capture.Write([]byte("outcome: still oversized\nout\ncome: last"))
	if got := capture.Outcome(); got != "last" {
		t.Errorf("outcome = %q, want last", got)
	}
}

func stubTMUX(t *testing.T, value string) {
	t.Helper()
	prev := originalTMUXFn
	originalTMUXFn = func() string { return value }
	t.Cleanup(func() { originalTMUXFn = prev })
}

// TestExecLauncherEnvRestoresTMUX: the launcher gets the wrapper's original
// TMUX and the run-log path, because internal/tmux stripped TMUX from the
// wrapper's own environment.
func TestExecLauncherEnvRestoresTMUX(t *testing.T) {
	const script = `echo "TMUX=${TMUX-unset}"; echo "LOG=${RK_OPERATOR_RUN_LOG-unset}"; echo "outcome: ok"`
	t.Run("set", func(t *testing.T) {
		r := newRig(t)
		_, logPath := execRig(t, r, "pr-41")
		stubTMUX(t, "/tmp/tmux-1000/loom,123,0")
		_, stdout, _, _ := doExec(t, "sh", "-c", script)
		for _, want := range []string{"TMUX=/tmp/tmux-1000/loom,123,0\n", "LOG=" + logPath + "\n"} {
			if !strings.Contains(stdout, want) {
				t.Errorf("launcher stdout missing %q in %q", want, stdout)
			}
		}
	})
	t.Run("unset", func(t *testing.T) {
		r := newRig(t)
		_, logPath := execRig(t, r, "pr-41")
		stubTMUX(t, "")
		t.Setenv("TMUX", "")
		if err := os.Unsetenv("TMUX"); err != nil {
			t.Fatal(err)
		}
		_, stdout, _, _ := doExec(t, "sh", "-c", script)
		for _, want := range []string{"TMUX=unset\n", "LOG=" + logPath + "\n"} {
			if !strings.Contains(stdout, want) {
				t.Errorf("launcher stdout missing %q in %q", want, stdout)
			}
		}
	})
}

func TestExecHeader(t *testing.T) {
	opts := ExecOptions{Server: "loom", RunID: "20261114T111009-e2mv", Argv: []string{"sh", "-c", "claude -p"}}
	cases := []struct {
		name, tmuxEnv, want string
	}{
		{"matching socket", "/tmp/tmux-1000/loom,1,0",
			"run-exec: server=loom run=20261114T111009-e2mv tmux=/tmp/tmux-1000/loom cwd=/work launcher='sh' '-c' 'claude -p'\n"},
		{"foreign socket", "/tmp/tmux-1000/hexokit,1,0",
			"run-exec: server=loom run=20261114T111009-e2mv tmux=/tmp/tmux-1000/hexokit cwd=/work launcher='sh' '-c' 'claude -p' WARNING: TMUX socket does not match --server\n"},
		{"no TMUX", "",
			"run-exec: server=loom run=20261114T111009-e2mv tmux=unset cwd=/work launcher='sh' '-c' 'claude -p'\n"},
	}
	for _, c := range cases {
		if got := execHeader(opts, c.tmuxEnv, "/work"); got != c.want {
			t.Errorf("%s: header = %q, want %q", c.name, got, c.want)
		}
	}

	opts.Server = "default"
	if got := execHeader(opts, "/tmp/tmux-1000/default,1,0", "/work"); strings.Contains(got, "WARNING") {
		t.Errorf("default socket against server default warned: %q", got)
	}
	opts.Server = ""
	got := execHeader(opts, "/tmp/tmux-1000/default,1,0", "/work")
	if strings.Contains(got, "WARNING") {
		t.Errorf("default socket against an empty server warned: %q", got)
	}
	if !strings.HasPrefix(got, "run-exec: server=default run=") {
		t.Errorf("an empty server must read server=default: %q", got)
	}
}

// TestExecWritesHeaderAndKeepsOutcomeCapture: the header leads the run log and
// the window, and never counts as the outcome line or hides a missing one.
func TestExecWritesHeaderAndKeepsOutcomeCapture(t *testing.T) {
	r := newRig(t)
	_, logPath := execRig(t, r, "pr-41")
	stubTMUX(t, "/tmp/tmux-1000/other,1,0")

	res, stdout, _, _ := doExec(t, "sh", "-c", `echo "outcome: acted"`)
	if res.Failed || res.Outcome != "acted" {
		t.Fatalf("result = %+v", res)
	}
	log, _ := os.ReadFile(logPath)
	head := firstLine(string(log))
	if !strings.HasPrefix(head, "run-exec: server="+testServer+" run="+runA+" tmux=/tmp/tmux-1000/other ") ||
		!strings.HasSuffix(head, "WARNING: TMUX socket does not match --server") {
		t.Errorf("log header = %q", head)
	}
	if firstLine(stdout) != head {
		t.Errorf("window header = %q, want %q", firstLine(stdout), head)
	}

	r2 := newRig(t)
	execRig(t, r2, "pr-41")
	res, _, _, _ = doExec(t, "sh", "-c", `echo done`)
	if !res.Failed || res.Outcome != "" {
		t.Errorf("a run with no outcome line must still fail: %+v", res)
	}
}

// failingExec runs a failing launcher and returns what was pushed.
func failingExec(t *testing.T, r *rig) []string {
	t.Helper()
	execRig(t, r, "pr-41")
	_, _, _, pushed := doExec(t, "sh", "-c", `echo boom >&2; exit 1`)
	return pushed
}

// TestExecPushesOncePerFailureStreak: the note is written on every failure, the
// push only when the loop entry's previous own line is not itself a failure.
func TestExecPushesOncePerFailureStreak(t *testing.T) {
	cases := []struct {
		name     string
		previous string
		have     bool
		wantPush bool
	}{
		{"first failure with no history", "", false, true},
		{"after a finished run", cron.OutcomeRan("ok", time.Minute), true, true},
		{"after a no change", cron.OutcomeNoChange, true, true},
		{"after a run-failed", cron.OutcomeRunFailed(1, time.Second), true, false},
		{"after a run-lost", cron.OutcomeRunLost("window gone"), true, false},
		{"after a check-failed", cron.OutcomeCheckFailed("boom"), true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			lastLoopOutcomeFn = func(server, entry string) (string, bool) {
				if server != testServer || entry != "lp01" {
					t.Errorf("lookup for %q/%q, want %q/lp01", server, entry, testServer)
				}
				return tc.previous, tc.have
			}
			pushed := failingExec(t, r)
			if got := len(pushed) == 1; got != tc.wantPush || len(pushed) > 1 {
				t.Errorf("pushed = %v, want push=%v", pushed, tc.wantPush)
			}
			notes := itemNotes(t, r, "pr-41")
			if last := notes[len(notes)-1]; last.By != "run" || !strings.HasPrefix(last.Text, "run failed: exit 1") {
				t.Errorf("note = %+v, want the failure note written regardless of the push", last)
			}
		})
	}
}

// TestLastLoopOutcomeReadsCronLog: the production lookup reads the newest own
// line of the entry from the server's cron log; absent or unreadable logs and
// other entries' lines are no history.
func TestLastLoopOutcomeReadsCronLog(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	dir, err := cron.DefaultDir()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := lastLoopOutcome(testServer, "lp01"); ok {
		t.Fatal("an absent log must read as no history")
	}
	if err := cron.EnsureDir(dir); err != nil {
		t.Fatal(err)
	}
	logPath, _ := cron.LogPath(dir, testServer)
	for _, l := range []cron.LogLine{
		{TS: 1, Entry: "lp01", Outcome: cron.OutcomeRan("ok", time.Minute)},
		{TS: 2, Entry: "lp01", Outcome: cron.OutcomeRunFailed(1, time.Second)},
		{TS: 3, Entry: "other", Outcome: cron.OutcomeNoChange},
	} {
		if err := cron.AppendLog(logPath, l); err != nil {
			t.Fatal(err)
		}
	}
	got, ok := lastLoopOutcome(testServer, "lp01")
	if !ok || !cron.IsLoopFailureOutcome(got) {
		t.Fatalf("lookup = %q, %v, want the newest own line (a run-failed)", got, ok)
	}
	if _, ok := lastLoopOutcome(testServer, "nobody"); ok {
		t.Error("an entry with no lines must read as no history")
	}
	if _, ok := lastLoopOutcome("../x", "lp01"); ok {
		t.Error("an invalid server slug must read as no history")
	}
}
