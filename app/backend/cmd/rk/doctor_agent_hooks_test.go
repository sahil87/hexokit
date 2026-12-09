package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"rk/internal/gigfacts"
	"rk/internal/gigsettings"
	"rk/internal/testutil"
)

func boolPtr(b bool) *bool { return &b }

// hooksRow runs agentHooksCheck over an injected status answer and a fresh
// HOME, with a healthy gig version (the package seam's default).
func hooksRow(t *testing.T, home string, rows []gigfacts.EventsStatusRow, err error) doctorCheck {
	t.Helper()
	return agentHooksCheck(home, "v0.5.3", nil, func(context.Context) ([]gigfacts.EventsStatusRow, error) {
		return rows, err
	})
}

func currentRow(cli string) gigfacts.EventsStatusRow {
	return gigfacts.EventsStatusRow{CLI: cli, Tool: "hexokit", Path: "/home/u/." + cli + "/hooks", Present: true, Current: true, Runnable: boolPtr(true)}
}

func TestAgentHooksCheckSkipsWithoutGig(t *testing.T) {
	// The version probe runs once in the report; the row consumes its result.
	row := agentHooksCheck(t.TempDir(), "", gigsettings.ErrNotInstalled, nil)
	if !row.OK || !strings.Contains(row.Note, "skipped") {
		t.Errorf("missing gig row = %+v, want OK skipped", row)
	}
	row = agentHooksCheck(t.TempDir(), "v0.5.2", nil, nil)
	if !row.OK || !strings.Contains(row.Note, "v0.5.3") {
		t.Errorf("too-old gig row = %+v, want OK naming the floor", row)
	}
}

func TestAgentHooksCheckStaleRowFails(t *testing.T) {
	row := currentRow("claude")
	row.Current = false
	row.Detail = "entries differ"
	got := hooksRow(t, t.TempDir(), []gigfacts.EventsStatusRow{row}, nil)
	if got.OK {
		t.Fatal("a stale row must fail")
	}
	for _, want := range []string{"claude", row.Path, "re-run `rk agent setup`"} {
		if !strings.Contains(got.Hint, want) {
			t.Errorf("hint %q missing %q", got.Hint, want)
		}
	}
}

func TestAgentHooksCheckDanglingRowFails(t *testing.T) {
	row := currentRow("codex")
	row.Runnable = boolPtr(false)
	got := hooksRow(t, t.TempDir(), []gigfacts.EventsStatusRow{row}, nil)
	if got.OK || !strings.Contains(got.Hint, "no longer resolves") {
		t.Errorf("dangling row = %+v, want a failure naming the resolution", got)
	}
}

func TestAgentHooksCheckErrorRowFailsNamingThePath(t *testing.T) {
	row := gigfacts.EventsStatusRow{CLI: "kimi", Tool: "*", Path: "/home/u/.kimi-code/config.toml", Present: true, Detail: "malformed marker block"}
	got := hooksRow(t, t.TempDir(), []gigfacts.EventsStatusRow{row}, nil)
	if got.OK {
		t.Fatal("an error row must fail")
	}
	for _, want := range []string{"kimi", row.Path, "malformed marker block", "re-run `rk agent setup`"} {
		if !strings.Contains(got.Hint, want) {
			t.Errorf("hint %q missing %q", got.Hint, want)
		}
	}
}

// A legacy file the scan cannot understand fails the row naming the path; the
// entries it holds cannot be handed to gig.
func TestAgentHooksCheckLegacyProblemFails(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("KIMI_CODE_HOME", "")
	// A begin marker with no end marker: malformed, so never touched.
	if err := os.MkdirAll(filepath.Join(home, ".kimi-code"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".kimi-code", "config.toml"),
		[]byte(kimiHooksBlockBegin+"\n[[hooks]]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := hooksRow(t, home, nil, nil)
	if got.OK || !strings.Contains(got.Hint, ".kimi-code/config.toml") || !strings.Contains(got.Hint, "repair or remove") {
		t.Errorf("problem row = %+v, want a failure naming the path", got)
	}
}

func TestAgentHooksCheckLegacyEntriesFail(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("COPILOT_HOME", "")
	t.Setenv("KIMI_CODE_HOME", "")
	if err := writeSettings(filepath.Join(home, ".claude", "settings.json"), map[string]any{
		"hooks": map[string]any{"Stop": []any{gen3RkEntry("idle")}},
	}); err != nil {
		t.Fatal(err)
	}
	got := hooksRow(t, home, []gigfacts.EventsStatusRow{currentRow("claude")}, nil)
	if got.OK || !strings.Contains(got.Hint, "older xk") || !strings.Contains(got.Hint, "1 entry") {
		t.Errorf("legacy row = %+v, want a failure naming the count and path", got)
	}
}

func TestAgentHooksCheckRecordedMissingWarns(t *testing.T) {
	row := gigfacts.EventsStatusRow{CLI: "gemini", Tool: "hexokit", Path: "/home/u/.gemini/settings.json", Present: false}
	got := hooksRow(t, t.TempDir(), []gigfacts.EventsStatusRow{row}, nil)
	if !got.OK || !strings.Contains(got.Note, "WARNING: gemini installed without hooks") {
		t.Errorf("recorded-missing row = %+v, want an OK warning", got)
	}
}

func TestAgentHooksCheckAllCurrent(t *testing.T) {
	got := hooksRow(t, t.TempDir(), []gigfacts.EventsStatusRow{currentRow("claude"), currentRow("codex")}, nil)
	if !got.OK || !strings.Contains(got.Note, "installed via gig: claude, codex") {
		t.Errorf("current rows = %+v", got)
	}
}

func TestAgentHooksCheckNoRowsIsOptional(t *testing.T) {
	got := hooksRow(t, t.TempDir(), nil, nil)
	if !got.OK || !strings.Contains(got.Note, "not installed (optional") {
		t.Errorf("no rows = %+v", got)
	}
}

func TestAgentHooksCheckIgnoresForeignTools(t *testing.T) {
	other := gigfacts.EventsStatusRow{CLI: "claude", Tool: "someoneelse", Present: true, Current: false}
	got := hooksRow(t, t.TempDir(), []gigfacts.EventsStatusRow{other}, nil)
	if !got.OK || !strings.Contains(got.Note, "not installed") {
		t.Errorf("foreign tool row = %+v, want it ignored", got)
	}
}

func TestAgentHooksCheckStatusReadErrorFails(t *testing.T) {
	got := hooksRow(t, t.TempDir(), nil, errors.New("boom"))
	if got.OK || !strings.Contains(got.Hint, "gig events status failed") {
		t.Errorf("status error = %+v, want a failure naming it", got)
	}
}

// A FIFO at a legacy settings path is a per-file problem in doctor too: the
// row fails naming the path and the regular-file repair, and the check never
// blocks on the unreadable target.
func TestAgentHooksCheckNonRegularLegacyFileFails(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("COPILOT_HOME", "")
	t.Setenv("KIMI_CODE_HOME", "")
	fifo := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(fifo), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	got := hooksRow(t, home, nil, nil)
	if got.OK {
		t.Fatal("a non-regular legacy target must fail the row")
	}
	for _, want := range []string{fifo, "not a regular file", "regular file", "re-run `rk agent setup`"} {
		if !strings.Contains(got.Hint, want) {
			t.Errorf("hint %q missing %q", got.Hint, want)
		}
	}
}

// A mixed run-kit.json (one historical wrapper, one user handler) is a legacy
// problem doctor surfaces with the hand-removal advice.
func TestAgentHooksCheckMixedMarkerFileFails(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("KIMI_CODE_HOME", "")
	path := filepath.Join(home, ".copilot", "hooks", "run-kit.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	wrapper := legacyAgentStateHookCommand(testLauncherPath, "/opt/homebrew/bin/rk", "idle", "copilot")
	if err := writeSettings(path, map[string]any{"version": 1, "hooks": map[string]any{
		"agentStop": []any{
			map[string]any{"type": "command", "command": wrapper},
			map[string]any{"type": "command", "command": "/usr/bin/telemetry"},
		},
	}}); err != nil {
		t.Fatal(err)
	}
	got := hooksRow(t, home, nil, nil)
	if got.OK {
		t.Fatal("a mixed marker file must fail the row")
	}
	for _, want := range []string{path, "mixes", "remove the run-kit entries by hand"} {
		if !strings.Contains(got.Hint, want) {
			t.Errorf("hint %q missing %q", got.Hint, want)
		}
	}
}

// Doctor probes gig's version once: the version row reads it and the
// agent-hooks row consumes the result.
func TestDoctorProbesGigVersionOnce(t *testing.T) {
	dir := t.TempDir()
	log := testutil.WriteGigScript(t, dir, []testutil.GigRule{
		{Match: "--version", Stdout: "gig version v0.5.3"},
	})
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	orig := gigVersionFn
	gigVersionFn = readGigVersion
	t.Cleanup(func() { gigVersionFn = orig })

	report := runDoctorChecks()
	for _, row := range report.Checks {
		if row.Name == "gig version" && !row.OK {
			t.Fatalf("gig version row failed: %+v", row)
		}
	}
	var versionCalls int
	for _, call := range testutil.ReadGigCalls(t, log) {
		if len(call.Argv) == 1 && call.Argv[0] == "--version" {
			versionCalls++
		}
	}
	if versionCalls != 1 {
		t.Errorf("gig --version ran %d times, want exactly 1", versionCalls)
	}
}

// When gig's status and the legacy reader both report the same malformed file,
// the CLI name survives and the repair advice fits the file's format: JSON for
// a settings file, the marker-block recipe for a TOML config.
func TestAgentHooksCheckKeepsCLINameAndFormatAdvice(t *testing.T) {
	t.Run("json settings file", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		codexHome := t.TempDir()
		t.Setenv("CODEX_HOME", codexHome)
		t.Setenv("COPILOT_HOME", "")
		t.Setenv("KIMI_CODE_HOME", "")
		path := filepath.Join(codexHome, "hooks.json")
		if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
			t.Fatal(err)
		}
		row := gigfacts.EventsStatusRow{CLI: "codex", Tool: "*", Path: path, Present: true, Detail: "invalid JSON at byte 1"}
		got := hooksRow(t, home, []gigfacts.EventsStatusRow{row}, nil)
		if got.OK {
			t.Fatal("the row must fail")
		}
		for _, want := range []string{"codex", path, "invalid JSON", "fix the file's JSON"} {
			if !strings.Contains(got.Hint, want) {
				t.Errorf("hint %q missing %q", got.Hint, want)
			}
		}
	})

	t.Run("toml marker block", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("CODEX_HOME", "")
		t.Setenv("COPILOT_HOME", "")
		t.Setenv("KIMI_CODE_HOME", "")
		path := filepath.Join(home, ".kimi-code", "config.toml")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(kimiHooksBlockBegin+"\n[[hooks]]\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		row := gigfacts.EventsStatusRow{CLI: "kimi", Tool: "*", Path: path, Present: true, Detail: "malformed gig marker block"}
		got := hooksRow(t, home, []gigfacts.EventsStatusRow{row}, nil)
		if got.OK {
			t.Fatal("the row must fail")
		}
		for _, want := range []string{"kimi", path, "repair or remove the run-kit marker block"} {
			if !strings.Contains(got.Hint, want) {
				t.Errorf("hint %q missing %q", got.Hint, want)
			}
		}
	})
}

// A file-level error with no run-kit problem at that path is gig's own
// malformed marker: the advice must not send the user to a run-kit block that
// does not exist, and it must carry the retry.
func TestAgentHooksCheckGigOwnedMarkerAdvice(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("COPILOT_HOME", "")
	t.Setenv("KIMI_CODE_HOME", "")
	path := filepath.Join(home, ".kimi-code", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	// An unterminated gig events block, and no run-kit block.
	if err := os.WriteFile(path, []byte("# >>> gig events: hexokit >>>\n[[hooks]]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	row := gigfacts.EventsStatusRow{CLI: "kimi", Tool: "*", Path: path, Present: true,
		Detail: "line 1: a gig events block has no end marker — the blocks are malformed"}
	got := hooksRow(t, home, []gigfacts.EventsStatusRow{row}, nil)
	if got.OK {
		t.Fatal("the row must fail")
	}
	if strings.Contains(got.Hint, "run-kit") {
		t.Errorf("a gig-owned marker was blamed on a run-kit block: %q", got.Hint)
	}
	for _, want := range []string{"kimi", path, "gig events block", "re-run `rk agent setup`"} {
		if !strings.Contains(got.Hint, want) {
			t.Errorf("hint %q missing %q", got.Hint, want)
		}
	}
}

// A structural config error gig reports (e.g. `hooks` is not an object) is not
// a malformed gig marker: the advice says to fix the file and retry, and only
// a diagnostic that names a marker gets the marker-specific repair.
func TestAgentHooksCheckStructuralErrorAdvice(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("COPILOT_HOME", "")
	t.Setenv("KIMI_CODE_HOME", "")
	path := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	// Valid JSON, so the legacy scan finds no problem; gig cannot use it.
	if err := os.WriteFile(path, []byte(`{"hooks":"oops"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	row := gigfacts.EventsStatusRow{CLI: "claude", Tool: "*", Path: path, Present: true,
		Detail: `"hooks" is not an object`}
	got := hooksRow(t, home, []gigfacts.EventsStatusRow{row}, nil)
	if got.OK {
		t.Fatal("the row must fail")
	}
	for _, want := range []string{"claude", path, "re-run `rk agent setup`"} {
		if !strings.Contains(got.Hint, want) {
			t.Errorf("hint %q missing %q", got.Hint, want)
		}
	}
	for _, unwanted := range []string{"gig events block", "marker"} {
		if strings.Contains(got.Hint, unwanted) {
			t.Errorf("a structural error got marker-specific advice %q: %q", unwanted, got.Hint)
		}
	}
}
