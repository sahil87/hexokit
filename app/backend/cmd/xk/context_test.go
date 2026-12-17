package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/creack/pty"
	"github.com/spf13/cobra"

	"hexokit/internal/agentcontext"
	"hexokit/internal/apphome"
	"hexokit/internal/homemigrate"
)

func newContextTestRoot(in io.Reader, out, stderr io.Writer, args ...string) *cobra.Command {
	root := &cobra.Command{Use: "rk", SilenceUsage: true}
	root.PersistentFlags().Bool("quiet", false, "")
	root.SetFlagErrorFunc(newRootCmd().FlagErrorFunc())
	root.AddCommand(newContextCmd())
	root.SetOut(out)
	root.SetErr(stderr)
	root.SetIn(in)
	root.SetArgs(append([]string{"context"}, args...))
	return root
}

func runContextTest(t *testing.T, in io.Reader, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, chatter bytes.Buffer
	root := newContextTestRoot(in, &out, &chatter, args...)
	cmd, err := root.ExecuteC()
	if err != nil && out.Len() == 0 {
		jsonErrorEnvelope(cmd, err)
	}
	return out.String(), chatter.String(), exitCode(err)
}

func isolateContextHome(t *testing.T) string {
	t.Helper()
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("TMUX_PANE", "")
	return filepath.Join(state, "hexokit", "contexts")
}

func TestContextCLISaveAndLoad(t *testing.T) {
	dir := isolateContextHome(t)
	body := "# Continue\n\nRun the tests."
	out, stderr, code := runContextTest(t, strings.NewReader(body), "save", "--name", "handoff")
	id := strings.TrimSuffix(out, "\n")
	if code != 0 || !agentcontext.ValidID(id) || out != id+"\n" {
		t.Fatalf("save stdout = %q, stderr = %q, exit %d", out, stderr, code)
	}
	path := filepath.Join(dir, id+".md")
	if stderr != "saved context to "+path+"\n" {
		t.Errorf("save stderr = %q", stderr)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasSuffix(data, []byte(body+"\n")) {
		t.Fatalf("saved file = %q", data)
	}
	for _, key := range []string{"\nagent:", "\nagent_session:", "\ntranscript:", "\ntab_url:"} {
		if bytes.Contains(data, []byte(key)) {
			t.Errorf("unexpected identity key %q in %s", key, data)
		}
	}
	for _, selector := range []string{id, "handoff"} {
		out, stderr, code = runContextTest(t, nil, "load", selector)
		if code != 0 || out != string(data) || stderr != "loaded "+id+"\n" {
			t.Errorf("load %s stdout = %q, stderr = %q, exit %d", selector, out, stderr, code)
		}
	}
	out, stderr, code = runContextTest(t, nil, "load", id, "--quiet")
	if code != 0 || out != string(data) || stderr != "" {
		t.Errorf("quiet load stdout = %q, stderr = %q, exit %d", out, stderr, code)
	}
	out, stderr, code = runContextTest(t, strings.NewReader(body), "save", "--quiet")
	if code != 0 || !agentcontext.ValidID(strings.TrimSpace(out)) || stderr != "" {
		t.Errorf("quiet save stdout = %q, stderr = %q, exit %d", out, stderr, code)
	}
}

func TestContextCLISaveJSONWithFailedFacts(t *testing.T) {
	dir := isolateContextHome(t)
	t.Chdir(t.TempDir())
	t.Setenv("TMUX_PANE", "%5")
	t.Setenv("PATH", t.TempDir())
	setContextPaneReader(t, func(context.Context, string, string) (string, string, error) {
		return "", "", errors.New("pane disappeared")
	})
	out, stderr, code := runContextTest(t, strings.NewReader("Take over"), "save", "--json")
	var envelope struct {
		OK     bool
		Result map[string]json.RawMessage
	}
	if err := json.Unmarshal([]byte(out), &envelope); err != nil || !envelope.OK || code != 0 {
		t.Fatalf("save JSON = %q, err = %v, exit %d", out, err, code)
	}
	if len(envelope.Result) != 4 || string(envelope.Result["name"]) != `""` || string(envelope.Result["bytes"]) != "9" {
		t.Fatalf("receipt keys/values = %v", envelope.Result)
	}
	var id, path string
	if err := json.Unmarshal(envelope.Result["id"], &id); err != nil || !agentcontext.ValidID(id) {
		t.Fatalf("receipt id = %q, %v", id, err)
	}
	if err := json.Unmarshal(envelope.Result["path"], &path); err != nil || path != filepath.Join(dir, id+".md") {
		t.Fatalf("receipt path = %q, %v", path, err)
	}
	if !strings.Contains(stderr, "pane disappeared") || !strings.Contains(stderr, "git revision capture skipped") {
		t.Errorf("save stderr = %q", stderr)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("save lost the note after probe failures: %v", err)
	}
}

func TestContextCLIRefusals(t *testing.T) {
	dir := isolateContextHome(t)
	for _, tc := range []struct {
		args     []string
		code     int
		contains string
	}{
		{[]string{"unknown-verb"}, 2, "unknown command"},
		{[]string{"load"}, 2, "accepts 1 arg"},
		{[]string{"load", "../x"}, 2, "context name"},
		{[]string{"load", "unknown"}, 1, "no context named"},
		{[]string{"load", "261205-miss"}, 1, "no context with id"},
		{[]string{"load", "unknown", "--json"}, 2, "unknown flag"},
		{[]string{"save", "extra", "--json"}, 2, "unknown command"},
		{[]string{"save", "--name="}, 2, "context name"},
		{[]string{"save"}, 2, "context body is blank"},
		{[]string{"list", "--name=261205-aaaa"}, 2, "looks like a generated id"},
	} {
		out, stderr, code := runContextTest(t, strings.NewReader(""), tc.args...)
		if code != tc.code || !strings.Contains(stderr, tc.contains) || out != "" {
			t.Errorf("%v stdout = %q, stderr = %q, exit %d", tc.args, out, stderr, code)
		}
	}
	out, _, code := runContextTest(t, strings.NewReader(""), "save", "--json")
	if code != 2 || !strings.Contains(out, `"code": "usage"`) || !strings.Contains(out, `"ok": false`) {
		t.Errorf("JSON usage failure stdout = %q, exit %d", out, code)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("refused save created notes directory: %v", err)
	}

	master, stdin, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	defer stdin.Close()
	out, stderr, code := runContextTest(t, stdin, "save")
	if code != 2 || out != "" || !strings.Contains(stderr, "xk context save < note.md") {
		t.Errorf("TTY refusal stdout = %q, stderr = %q, exit %d", out, stderr, code)
	}
}

func TestContextCLIBareGroupHelp(t *testing.T) {
	out, stderr, code := runContextTest(t, nil)
	if code != 0 || stderr != "" || !strings.Contains(out, "Available Commands:") {
		t.Fatalf("bare group stdout = %q, stderr = %q, exit %d", out, stderr, code)
	}
}

func TestContextCLISaveDuringMigration(t *testing.T) {
	dir := isolateContextHome(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("RK_CONFIG_DIR", "")
	t.Setenv("TMUX_PANE", "%5")
	legacyState, err := apphome.LegacyStateDir()
	if err != nil {
		t.Fatal(err)
	}
	legacyNotes := filepath.Join(legacyState, apphome.ContextsLeaf)
	if _, err := agentcontext.Save(legacyNotes, "older", []byte("existing note"), agentcontext.Facts{}); err != nil {
		t.Fatal(err)
	}
	setContextPaneReader(t, func(context.Context, string, string) (string, string, error) {
		homemigrate.Migrate(slog.New(slog.DiscardHandler))
		return "", "", nil
	})
	out, stderr, code := runContextTest(t, strings.NewReader("# New handoff"), "save", "--name", "new")
	id := strings.TrimSpace(out)
	if code != 0 || !agentcontext.ValidID(id) || !strings.Contains(stderr, filepath.Join(dir, id+".md")) {
		t.Fatalf("save during migration stdout = %q, stderr = %q, exit %d", out, stderr, code)
	}
	out, stderr, code = runContextTest(t, nil, "load", id)
	if code != 0 || !strings.HasSuffix(out, "# New handoff\n") {
		t.Fatalf("immediate load stdout = %q, stderr = %q, exit %d", out, stderr, code)
	}
	if _, err := os.Stat(filepath.Join(legacyNotes, id+".md")); !os.IsNotExist(err) {
		t.Fatalf("new note was written to the legacy store: %v", err)
	}
}

type failedContextWriter struct {
	noticeOnly bool
}

func (w failedContextWriter) Write(data []byte) (int, error) {
	if w.noticeOnly && !bytes.HasPrefix(data, []byte("… and")) {
		return len(data), nil
	}
	return 0, io.ErrClosedPipe
}

func TestContextCLIStdoutFailures(t *testing.T) {
	for _, args := range [][]string{{"save"}, {"save", "--json"}, {"list"}, {"list", "--json"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			dir := isolateContextHome(t)
			var stderr bytes.Buffer
			root := newContextTestRoot(strings.NewReader("my note"), failedContextWriter{}, &stderr, args...)
			err := root.Execute()
			if exitCode(err) != 1 || !errors.Is(err, io.ErrClosedPipe) {
				t.Fatalf("stdout failure = %v, exit %d", err, exitCode(err))
			}
			if args[0] == "save" {
				records, err := agentcontext.List(dir, "", nil)
				if err != nil || len(records) != 1 || !strings.Contains(stderr.String(), records[0].Path) {
					t.Fatalf("failed receipt lost the note: %v, %v, stderr %q", records, err, stderr.String())
				}
			}
		})
	}

	rows := make([]agentcontext.Record, contextListLimit+1)
	sink := newSinkWriters(failedContextWriter{noticeOnly: true}, io.Discard)
	if err := renderContextList(sink, rows, false); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("truncation notice write failure = %v", err)
	}
}

func TestContextCLIListAndRepeatedName(t *testing.T) {
	dir := isolateContextHome(t)
	out, stderr, code := runContextTest(t, nil, "list", "--json")
	if code != 0 || stderr != "" || !strings.Contains(out, `"result": []`) {
		t.Fatalf("empty list stdout = %q, stderr = %q, exit %d", out, stderr, code)
	}
	for i := range 12 {
		name := ""
		if i < 2 {
			name = "topic"
		}
		if _, err := agentcontext.Save(dir, name, []byte("notes\n"), agentcontext.Facts{}); err != nil {
			t.Fatal(err)
		}
	}
	out, stderr, code = runContextTest(t, nil, "list")
	if code != 0 || !strings.Contains(out, "… and 2 more; pass --all to list all") ||
		strings.Count(strings.TrimSpace(out), "\n") != 11 || stderr != "" {
		t.Errorf("capped list stdout = %q, stderr = %q, exit %d", out, stderr, code)
	}
	out, _, code = runContextTest(t, nil, "list", "--all")
	if code != 0 || strings.Contains(out, "pass --all") || strings.Count(strings.TrimSpace(out), "\n") != 12 {
		t.Errorf("all list stdout = %q, exit %d", out, code)
	}
	out, _, code = runContextTest(t, nil, "list", "--quiet", "--json")
	result := contextListResult(t, out, code, 12)
	for _, key := range []string{"id", "name", "saved_at", "agent", "agent_session", "transcript", "tab_url", "cwd", "repo", "branch", "head", "path", "bytes"} {
		if _, ok := result[0][key]; !ok {
			t.Errorf("list row is missing %q", key)
		}
	}
	if len(result[0]) != 13 || result[0]["agent"] != "" || result[0]["tab_url"] != "" {
		t.Errorf("unexpected fields or values in list row: %v", result[0])
	}

	out, _, code = runContextTest(t, nil, "list", "--name", "topic", "--json")
	result = contextListResult(t, out, code, 2)
	picked, want := result[0]["id"].(string), result[0]["path"].(string)
	data, err := os.ReadFile(want)
	if err != nil {
		t.Fatal(err)
	}
	out, stderr, code = runContextTest(t, nil, "load", "topic")
	if code != 0 || out != string(data) || !strings.Contains(stderr, "loaded "+picked+" (newest of 2 named") {
		t.Errorf("duplicate name stdout = %q, stderr = %q, exit %d", out, stderr, code)
	}
}

func contextListResult(t *testing.T, out string, code, count int) []map[string]any {
	t.Helper()
	var envelope struct {
		OK     bool
		Result []map[string]any
	}
	if err := json.Unmarshal([]byte(out), &envelope); err != nil || !envelope.OK || code != 0 || len(envelope.Result) != count {
		t.Fatalf("list JSON = %q, error = %v, exit %d", out, err, code)
	}
	return envelope.Result
}

func TestContextCLIHelpDump(t *testing.T) {
	family, found := childByName(buildDump(newRootCmd(), version).Root, "context")
	if !found {
		t.Fatal("context missing from help dump")
	}
	var names []string
	for _, child := range family.Commands {
		names = append(names, child.Name)
		if !strings.Contains(child.Text, "Examples:") {
			t.Errorf("missing examples for %s", child.Name)
		}
	}
	if !slices.Equal(names, []string{"list", "load", "save"}) {
		t.Errorf("context children = %v", names)
	}
}
