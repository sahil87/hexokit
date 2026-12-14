package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"hexokit/internal/gigsettings"
	"hexokit/internal/riff"
	"hexokit/internal/testutil"
)

// setupSandbox points every rk agent setup write at a temp HOME, puts the fake
// gig (and only it) on PATH, and keeps real harnesses out of the run.
func setupSandbox(t *testing.T, g *testutil.GigStub) (home string, calls func() []testutil.GigCall) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	for _, v := range []string{"CODEX_HOME", "COPILOT_HOME", "KIMI_CODE_HOME", "ZDOTDIR"} {
		t.Setenv(v, "")
	}
	if g == nil {
		realHooks := gigHooksFn
		gigHooksFn = riff.GigHooks
		t.Cleanup(func() { gigHooksFn = realHooks })
		t.Setenv("PATH", t.TempDir())
		return home, func() []testutil.GigCall { return nil }
	}
	_, log := testutil.GigOnPath(t, *g)
	realHooks := gigHooksFn
	gigHooksFn = riff.GigHooks
	t.Cleanup(func() { gigHooksFn = realHooks })
	return home, func() []testutil.GigCall { return testutil.ReadGigCalls(t, log) }
}

func hookCalls(calls []testutil.GigCall) [][]string {
	var out [][]string
	for _, c := range calls {
		if len(c.Argv) > 0 && c.Argv[0] == "hook" {
			out = append(out, c.Argv)
		}
	}
	return out
}

func TestAgentSetupRegistersTheGigContextHook(t *testing.T) {
	_, calls := setupSandbox(t, &testutil.GigStub{})
	var data, chatter bytes.Buffer
	if err := runAgentSetup(newSinkWriters(&data, &chatter), strings.NewReader(""), false, consent{yes: true}); err != nil {
		t.Fatalf("runAgentSetup: %v", err)
	}
	want := [][]string{{"hook", "add", "hexokit", "--", "xk", "gig-context"}}
	if got := hookCalls(calls()); !reflect.DeepEqual(got, want) {
		t.Errorf("gig hook calls = %v, want %v", got, want)
	}
}

func TestAgentSetupUninstallRemovesTheGigContextHook(t *testing.T) {
	_, calls := setupSandbox(t, &testutil.GigStub{})
	var out bytes.Buffer
	if err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), true, consent{yes: true}); err != nil {
		t.Fatalf("runAgentSetup --uninstall: %v", err)
	}
	want := [][]string{{"hook", "rm", "hexokit"}}
	if got := hookCalls(calls()); !reflect.DeepEqual(got, want) {
		t.Errorf("gig hook calls = %v, want %v", got, want)
	}
}

func TestAgentSetupDryRunDoesNotCallGig(t *testing.T) {
	_, calls := setupSandbox(t, &testutil.GigStub{})
	var out bytes.Buffer
	if err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{dryRun: true}); err != nil {
		t.Fatalf("runAgentSetup --dry-run: %v", err)
	}
	if got := hookCalls(calls()); len(got) != 0 {
		t.Errorf("--dry-run ran gig: %v", got)
	}
	if !strings.Contains(out.String(), "gig hook add hexokit -- xk gig-context") {
		t.Errorf("--dry-run must report the command it would run, got: %s", out.String())
	}
}

func TestAgentSetupWithoutGigRefusesInstall(t *testing.T) {
	home, _ := setupSandbox(t, nil)
	orig := gigVersionFn
	gigVersionFn = func(context.Context) (string, error) { return "", gigsettings.ErrNotInstalled }
	t.Cleanup(func() { gigVersionFn = orig })

	var out bytes.Buffer
	err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{yes: true})
	if err == nil || !strings.Contains(err.Error(), "gig is required") {
		t.Fatalf("runAgentSetup without gig = %v, want the install hint", err)
	}
	if _, statErr := os.Stat(operatorSkillNeutralPath(home)); statErr == nil {
		t.Error("a missing gig must refuse before any artifact is written")
	}
}

func TestAgentSetupUninstallWithoutGigRemovesLegacyOnly(t *testing.T) {
	home, _ := setupSandbox(t, nil)
	orig := gigVersionFn
	gigVersionFn = func(context.Context) (string, error) { return "", gigsettings.ErrNotInstalled }
	t.Cleanup(func() { gigVersionFn = orig })

	// A run-kit entry an older xk wrote.
	path := filepath.Join(home, ".claude", "settings.json")
	if err := writeSettings(path, map[string]any{"hooks": map[string]any{"Stop": []any{gen2RkEntry("idle")}}}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), true, consent{yes: true})
	if err == nil || !strings.Contains(err.Error(), "gig is required") {
		t.Errorf("uninstall without gig = %v, want the report that gig is needed", err)
	}
	settings, _ := readSettings(path)
	if len(asSlice(asMap(settings["hooks"])["Stop"])) != 0 {
		t.Errorf("the legacy entry must be removed without gig, got %v", settings)
	}
}

func TestAgentSetupGigFailureIsReportedAndNonFatal(t *testing.T) {
	home, _ := setupSandbox(t, &testutil.GigStub{HookAddExit: 1})
	var data, chatter bytes.Buffer
	if err := runAgentSetup(newSinkWriters(&data, &chatter), strings.NewReader(""), false, consent{yes: true}); err != nil {
		t.Fatalf("runAgentSetup with a failing gig = %v, want success", err)
	}
	if !strings.Contains(chatter.String(), "hook add refused") {
		t.Errorf("gig's message must be reported on the status channel, got chatter %q", chatter.String())
	}
	if _, err := os.Stat(operatorSkillNeutralPath(home)); err != nil {
		t.Errorf("a gig failure must not abort the other artifacts: %v", err)
	}
}

func gigHookRow(t *testing.T) doctorCheck {
	t.Helper()
	for _, c := range runDoctorChecks().Checks {
		if c.Name == "gig context hook" {
			return c
		}
	}
	t.Fatal("doctor has no `gig context hook` row")
	return doctorCheck{}
}

func TestDoctorGigContextHookRow(t *testing.T) {
	registered := `{"schema":1,"result":[{"name":"other","argv":["x"],"path":"/p"},{"name":"hexokit","argv":["xk","gig-context"],"path":"/p"}]}`
	cases := []struct {
		name     string
		gig      *testutil.GigStub
		wantOK   bool
		wantNote string
		wantHint string
	}{
		{"gig not installed", nil, true, "gig not installed — skipped", ""},
		{"registered", &testutil.GigStub{HookLs: registered}, true, "", ""},
		{"absent", &testutil.GigStub{HookLs: `{"schema":1,"result":[{"name":"other","argv":["x"],"path":"/p"}]}`}, false, "", "run xk agent setup"},
		{"empty list", &testutil.GigStub{HookLs: `{"schema":1,"result":[]}`}, false, "", "run xk agent setup"},
		{"different argv", &testutil.GigStub{HookLs: `{"schema":1,"result":[{"name":"hexokit","argv":["rk","gig-context"],"path":"/p"}]}`}, false, "", "run xk agent setup to re-register"},
		{"ls errors", &testutil.GigStub{HookLsExit: 1}, false, "", "hook ls failed"},
		{"malformed JSON", &testutil.GigStub{HookLs: "not json"}, false, "", "gig hook ls"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setupSandbox(t, tc.gig)
			row := gigHookRow(t)
			if row.OK != tc.wantOK {
				t.Errorf("OK = %v, want %v (row %+v)", row.OK, tc.wantOK, row)
			}
			if tc.wantNote != "" && !strings.Contains(row.Note, tc.wantNote) {
				t.Errorf("Note = %q, want it to contain %q", row.Note, tc.wantNote)
			}
			if tc.wantHint != "" && !strings.Contains(row.Hint, tc.wantHint) {
				t.Errorf("Hint = %q, want it to contain %q", row.Hint, tc.wantHint)
			}
			if tc.wantOK && row.Hint != "" {
				t.Errorf("an OK row carries a hint: %q", row.Hint)
			}
		})
	}
}

// The package's default test setup keeps the doctor's gig seam off the real
// gig: a runDoctorChecks() in an unrelated test never runs a gig process.
func TestDoctorChecksDoNotRunGigByDefault(t *testing.T) {
	dir := t.TempDir()
	log := testutil.WriteGig(t, dir, testutil.GigStub{})
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	runDoctorChecks()
	if calls := testutil.ReadGigCalls(t, log); len(calls) != 0 {
		t.Errorf("runDoctorChecks ran gig %d time(s): %+v", len(calls), calls)
	}
}
