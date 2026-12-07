package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"rk/internal/gigfacts"
	"rk/internal/gigsettings"
)

func boolPtr(b bool) *bool { return &b }

// hooksRow runs agentHooksCheck over an injected status answer and a fresh
// HOME, restoring the version seam afterwards.
func hooksRow(t *testing.T, home string, rows []gigfacts.EventsStatusRow, err error) doctorCheck {
	t.Helper()
	return agentHooksCheck(home, func(context.Context) ([]gigfacts.EventsStatusRow, error) {
		return rows, err
	})
}

func currentRow(cli string) gigfacts.EventsStatusRow {
	return gigfacts.EventsStatusRow{CLI: cli, Tool: "hexokit", Path: "/home/u/." + cli + "/hooks", Present: true, Current: true, Runnable: boolPtr(true)}
}

func TestAgentHooksCheckSkipsWithoutGig(t *testing.T) {
	orig := gigVersionFn
	t.Cleanup(func() { gigVersionFn = orig })

	gigVersionFn = func(context.Context) (string, error) { return "", gigsettings.ErrNotInstalled }
	row := hooksRow(t, t.TempDir(), nil, nil)
	if !row.OK || !strings.Contains(row.Note, "skipped") {
		t.Errorf("missing gig row = %+v, want OK skipped", row)
	}

	gigVersionFn = func(context.Context) (string, error) { return "v0.5.2", nil }
	row = hooksRow(t, t.TempDir(), nil, nil)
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

func TestAgentHooksCheckErrorRowFails(t *testing.T) {
	row := gigfacts.EventsStatusRow{CLI: "kimi", Tool: "*", Path: "/home/u/.kimi-code/config.toml", Present: true, Detail: "malformed marker block"}
	got := hooksRow(t, t.TempDir(), []gigfacts.EventsStatusRow{row}, nil)
	if got.OK || !strings.Contains(got.Hint, "kimi") || !strings.Contains(got.Hint, "malformed marker block") {
		t.Errorf("error row = %+v, want a failure naming the file problem", got)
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
