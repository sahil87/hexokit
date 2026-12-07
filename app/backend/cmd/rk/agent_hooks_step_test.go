package main

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"rk/internal/selfpath"
	"rk/internal/testutil"
)

// eventsInstallCalls returns the fake gig's `events install` invocations, split
// by whether they were a dry run.
func eventsInstallCalls(calls []testutil.GigCall) (dry, real [][]string) {
	for _, c := range calls {
		if len(c.Argv) < 2 || c.Argv[0] != "events" || c.Argv[1] != "install" {
			continue
		}
		isDry := false
		for _, a := range c.Argv {
			if a == "--dry-run" {
				isDry = true
			}
		}
		if isDry {
			dry = append(dry, c.Argv)
		} else {
			real = append(real, c.Argv)
		}
	}
	return dry, real
}

func eventsRmCalls(calls []testutil.GigCall) [][]string {
	var out [][]string
	for _, c := range calls {
		if len(c.Argv) >= 2 && c.Argv[0] == "events" && c.Argv[1] == "rm" {
			out = append(out, c.Argv)
		}
	}
	return out
}

func TestAgentSetupInstallsThroughGigAfterLegacyRemoval(t *testing.T) {
	home, calls := setupSandbox(t, &testutil.GigStub{})

	// An entry an older xk left behind.
	settingsPath := filepath.Join(home, ".claude", "settings.json")
	if err := writeSettings(settingsPath, map[string]any{
		"model": "opus",
		"hooks": map[string]any{"Stop": []any{gen3RkEntry("idle")}},
	}); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{yes: true}); err != nil {
		t.Fatalf("runAgentSetup: %v", err)
	}

	launcher := selfpath.LauncherFor(home)
	want := append([]string{"events", "install", "--by", "hexokit", "--json", "--", launcher, "agent", "hook"},
		gigfactsHookArgvTail()...)
	_, real := eventsInstallCalls(calls())
	if len(real) != 1 || !reflect.DeepEqual(real[0], want) {
		t.Fatalf("install argv = %#v, want %#v", real, want)
	}
	if _, err := os.Stat(launcher); err != nil {
		t.Errorf("the launcher must exist before the hooks exec it: %v", err)
	}
	settings, _ := readSettings(settingsPath)
	if countLegacyRkEntries(settings) != 0 {
		t.Error("the legacy entry survived the install")
	}
	if settings["model"] != "opus" {
		t.Error("non-hook settings were lost")
	}
}

// gigfactsHookArgvTail is the placeholder tail gig substitutes at install
// time.
func gigfactsHookArgvTail() []string {
	return []string{"--agent", "{cli}", "--chat-field={chat_field}", "--mid-turn-sources={mid_turn_sources}", "--idle-field={idle_field}", "{moment}"}
}

func TestAgentSetupDryRunPassesDryRunAndWritesNothing(t *testing.T) {
	home, calls := setupSandbox(t, &testutil.GigStub{})
	settingsPath := filepath.Join(home, ".claude", "settings.json")
	before := map[string]any{"hooks": map[string]any{"Stop": []any{gen3RkEntry("idle")}}}
	if err := writeSettings(settingsPath, before); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{dryRun: true}); err != nil {
		t.Fatalf("runAgentSetup --dry-run: %v", err)
	}
	dry, real := eventsInstallCalls(calls())
	if len(dry) != 1 {
		t.Errorf("dry-run install calls = %d, want 1", len(dry))
	}
	if len(real) != 0 {
		t.Errorf("a dry run wrote through gig: %v", real)
	}
	after, _ := readSettings(settingsPath)
	if mustMarshalIndent(before) != mustMarshalIndent(after) {
		t.Error("a dry run modified the legacy settings file")
	}
	if !strings.Contains(out.String(), "agent hooks: will install through gig") {
		t.Errorf("missing the summary, got: %s", out.String())
	}
}

func TestAgentHooksStepNothingToDoNeedsNoConsent(t *testing.T) {
	stub := testutil.GigStub{
		EventsInstall: testutil.GigResult(map[string]any{"by": "hexokit", "clis": []map[string]any{
			{"cli": "claude", "path": "/home/u/.claude/settings.json", "action": "unchanged"},
		}}),
	}
	home, calls := setupSandbox(t, &stub)

	var chatter bytes.Buffer
	// No --yes and a non-TTY stdin: a prompt here would refuse.
	if err := agentHooksStep(newSinkWriters(&chatter, &chatter), bufio.NewReader(strings.NewReader("")), home, "/usr/bin/rk", false, consent{}); err != nil {
		t.Fatalf("a nothing-to-do run must not need consent: %v", err)
	}
	if !strings.Contains(chatter.String(), "agent hooks already installed — nothing to do") {
		t.Errorf("missing the nothing-to-do line, got: %s", chatter.String())
	}
	if _, real := eventsInstallCalls(calls()); len(real) != 0 {
		t.Errorf("a nothing-to-do run wrote through gig: %v", real)
	}
}

func TestAgentSetupNonTTYWithoutYesRefuses(t *testing.T) {
	_, calls := setupSandbox(t, &testutil.GigStub{})
	var out bytes.Buffer
	err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{})
	if err != errNonInteractiveConsent {
		t.Fatalf("error = %v, want errNonInteractiveConsent", err)
	}
	if _, real := eventsInstallCalls(calls()); len(real) != 0 {
		t.Errorf("a refused run wrote through gig: %v", real)
	}
}

func TestAgentSetupFailedRowRunsOtherStepsAndFails(t *testing.T) {
	stub := testutil.GigStub{
		EventsInstall: testutil.GigResult(map[string]any{"by": "hexokit", "clis": []map[string]any{
			{"cli": "claude", "path": "/home/u/.claude/settings.json", "action": "failed", "error": "settings is not JSON"},
		}}),
		EventsInstallExit: 1,
	}
	home, _ := setupSandbox(t, &stub)

	var data, chatter bytes.Buffer
	err := runAgentSetup(newSinkWriters(&data, &chatter), strings.NewReader(""), false, consent{yes: true})
	if err == nil || !strings.Contains(err.Error(), "settings is not JSON") {
		t.Fatalf("error = %v, want gig's failure reason", err)
	}
	if _, statErr := os.Stat(operatorSkillNeutralPath(home)); statErr != nil {
		t.Errorf("the other setup steps must still run: %v", statErr)
	}
}

func TestAgentSetupUninstallRunsLegacyRemovalThenGigRemove(t *testing.T) {
	home, calls := setupSandbox(t, &testutil.GigStub{})
	settingsPath := filepath.Join(home, ".claude", "settings.json")
	if err := writeSettings(settingsPath, map[string]any{"hooks": map[string]any{"Stop": []any{gen2RkEntry("idle")}}}); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), true, consent{yes: true}); err != nil {
		t.Fatalf("runAgentSetup --uninstall: %v", err)
	}
	if got := eventsRmCalls(calls()); len(got) == 0 {
		t.Error("uninstall did not ask gig to remove its entries")
	}
	settings, _ := readSettings(settingsPath)
	if countLegacyRkEntries(settings) != 0 {
		t.Error("the legacy entry survived the uninstall")
	}
}

func TestAgentSetupDryRunNeverPrintsSettingsContents(t *testing.T) {
	home, _ := setupSandbox(t, &testutil.GigStub{})
	settingsPath := filepath.Join(home, ".claude", "settings.json")
	if err := writeSettings(settingsPath, map[string]any{
		"apiKey": "SUPER-SECRET-VALUE",
		"hooks":  map[string]any{"Stop": []any{gen3RkEntry("idle")}},
	}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{dryRun: true}); err != nil {
		t.Fatalf("runAgentSetup --dry-run: %v", err)
	}
	if strings.Contains(out.String(), "SUPER-SECRET-VALUE") {
		t.Errorf("the preview printed settings contents: %s", out.String())
	}
}

func TestAgentSetupUsesStablePathWhenLauncherIsForeign(t *testing.T) {
	home, calls := setupSandbox(t, &testutil.GigStub{})
	launcher := selfpath.LauncherFor(home)
	if err := os.MkdirAll(filepath.Dir(launcher), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(launcher, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{yes: true}); err != nil {
		t.Fatalf("runAgentSetup: %v", err)
	}
	_, real := eventsInstallCalls(calls())
	if len(real) != 1 {
		t.Fatalf("install calls = %d, want 1", len(real))
	}
	argv := real[0]
	i := 0
	for ; i < len(argv) && argv[i] != "--"; i++ {
	}
	if i+1 >= len(argv) {
		t.Fatalf("no argv after --: %v", argv)
	}
	if argv[i+1] == launcher {
		t.Errorf("a foreign launcher was embedded: %s", argv[i+1])
	}
	if !filepath.IsAbs(argv[i+1]) {
		t.Errorf("argv[0] is not absolute: %q", argv[i+1])
	}
}
