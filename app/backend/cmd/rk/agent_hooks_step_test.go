package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"rk/internal/gigfacts"
	"rk/internal/gigfacts/gigfactstest"
	"rk/internal/selfpath"
	"rk/internal/shellq"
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

func TestAgentSetupInstallsThroughGigThenRemovesLegacy(t *testing.T) {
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
	// The real call is restricted to exactly the CLIs the preview approved:
	// every installed fixture CLI, in gig's order.
	want := append([]string{"events", "install", "--by", "hexokit",
		"--cli", "agy", "--cli", "claude", "--cli", "codex", "--cli", "copilot", "--cli", "kimi", "--cli", "opencode",
		"--json", "--", launcher, "agent", "hook"}, gigfactsHookArgvTail()...)
	_, real := eventsInstallCalls(calls())
	if len(real) != 1 || !reflect.DeepEqual(real[0], want) {
		t.Fatalf("install argv = %#v, want %#v", real, want)
	}
	if _, err := os.Stat(launcher); err != nil {
		t.Errorf("the launcher must exist before the hooks exec it: %v", err)
	}
	settings, _ := readSettings(settingsPath)
	if countLegacyRkEntries(settings) != 0 {
		t.Error("the legacy entry survived a successful install")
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
			// A CLI that is not installed has no config to write: skipped rows
			// are no pending change either.
			{"cli": "gemini", "action": "skipped", "reason": "not installed"},
		}}),
	}
	home, calls := setupSandbox(t, &stub)

	var chatter bytes.Buffer
	// No --yes and a non-TTY stdin: a prompt here would refuse.
	if _, err := agentHooksStep(newSinkWriters(&chatter, &chatter), bufio.NewReader(strings.NewReader("")), home, "/usr/bin/rk", false, consent{}); err != nil {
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

// orderingGig installs a fake gig that answers the events calls and, on each
// REAL mutation (install/rm without --dry-run), snapshots the file named by
// $RK_ORDERING_WATCHED, so a test can assert its state at the moment gig ran —
// the legacy removal must already have happened by then.
func orderingGig(t *testing.T) (log, snapshot string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "gig-calls.log")
	snapshot = filepath.Join(dir, "at-mutation")
	row := func(action string) map[string]any {
		return map[string]any{"cli": "claude", "path": "/x/.claude/settings.json", "action": action,
			"entries": []map[string]any{{"moment": "session_start", "event": "SessionStart"}}}
	}
	installDry := testutil.GigResult(map[string]any{"by": "hexokit", "dry_run": true, "clis": []map[string]any{row("would-write")}})
	installReal := testutil.GigResult(map[string]any{"by": "hexokit", "dry_run": false, "clis": []map[string]any{row("written")}})
	rmDry := testutil.GigResult(map[string]any{"by": "hexokit", "dry_run": true, "clis": []map[string]any{{"cli": "claude", "path": "/x/.claude/settings.json", "action": "would-remove", "removed": 1}}})
	rmReal := testutil.GigResult(map[string]any{"by": "hexokit", "dry_run": false, "clis": []map[string]any{{"cli": "claude", "path": "/x/.claude/settings.json", "action": "removed", "removed": 1}}})
	status := testutil.GigResult([]map[string]any{{"cli": "claude", "tool": "hexokit", "path": "/x/.claude/settings.json",
		"present": true, "current": true, "runnable": true, "detail": ""}})

	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	// PATH holds only this stub, so the snapshot uses shell builtins: copy the
	// watched file's bytes at the moment gig receives the real mutation.
	b.WriteString("snapshot() { : > " + shellq.Quote(snapshot) + "; while IFS= read -r _snap_line; do printf '%s\\n' \"$_snap_line\"; done < \"$RK_ORDERING_WATCHED\" >> " + shellq.Quote(snapshot) + " 2>/dev/null; return 0; }\n")
	b.WriteString("{ echo '--CALL--'; for a in \"$@\"; do printf 'A:%s\\n' \"$a\"; done; } >> " + shellq.Quote(log) + "\n")
	b.WriteString("case \"$1\" in\n")
	b.WriteString("  --version) echo 'gig version v0.5.3' ;;\n")
	// clis is needed on the uninstall path (the operator-skill enumeration
	// reads gig's CLI list afresh); the committed fixture answers it.
	fixture, err := gigfactstest.ClisFull()
	if err != nil {
		t.Fatal(err)
	}
	b.WriteString("  clis) printf '%s\\n' " + shellq.Quote(string(fixture)) + " ;;\n")
	b.WriteString("  events) case \"$2\" in\n")
	b.WriteString("    install) case \"$*\" in\n")
	b.WriteString("      *--dry-run*) printf '%s\\n' " + shellq.Quote(installDry) + " ;;\n")
	b.WriteString("      *) snapshot; printf '%s\\n' " + shellq.Quote(installReal) + " ;;\n")
	b.WriteString("    esac ;;\n")
	b.WriteString("    rm) case \"$*\" in\n")
	b.WriteString("      *--dry-run*) printf '%s\\n' " + shellq.Quote(rmDry) + " ;;\n")
	b.WriteString("      *) snapshot; printf '%s\\n' " + shellq.Quote(rmReal) + " ;;\n")
	b.WriteString("    esac ;;\n")
	b.WriteString("    status) printf '%s\\n' " + shellq.Quote(status) + " ;;\n")
	b.WriteString("  esac ;;\n")
	b.WriteString("  hook) exit 0 ;;\n")
	b.WriteString("esac\nexit 0\n")
	if err := os.WriteFile(filepath.Join(dir, "gig"), []byte(b.String()), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	return log, snapshot
}

func orderingSandbox(t *testing.T) (home, log, snapshot string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	for _, v := range []string{"CODEX_HOME", "COPILOT_HOME", "KIMI_CODE_HOME", "ZDOTDIR"} {
		t.Setenv(v, "")
	}
	log, snapshot = orderingGig(t)
	return home, log, snapshot
}

// watchOrderingFile points the stub's mutation snapshot at path.
func watchOrderingFile(t *testing.T, path string) {
	t.Helper()
	t.Setenv("RK_ORDERING_WATCHED", path)
}

// The real gig install must precede the legacy removal: at mutation time the
// old run-kit entry is still there (gig installed beside it), and only after
// gig accepts the CLI is the old entry removed.
func TestAgentSetupGigInstallPrecedesLegacyRemoval(t *testing.T) {
	_, log, snapshot := orderingSandbox(t)
	watched := filepath.Join(os.Getenv("HOME"), ".claude", "settings.json")
	if err := writeSettings(watched, map[string]any{
		"model": "opus",
		"hooks": map[string]any{"Stop": []any{gen3RkEntry("idle")}},
	}); err != nil {
		t.Fatal(err)
	}
	watchOrderingFile(t, watched)

	var out bytes.Buffer
	if err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{yes: true}); err != nil {
		t.Fatalf("runAgentSetup: %v", err)
	}
	// A real install ran (not just the preview), restricted to the approved CLI.
	_, real := eventsInstallCalls(testutil.ReadGigCalls(t, log))
	if len(real) != 1 {
		t.Fatalf("real install calls = %d, want 1", len(real))
	}
	atMutation, err := os.ReadFile(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	snap, snapErr := readSettingsFromBytes(atMutation)
	if snapErr != nil {
		t.Fatalf("the snapshot is not the settings gig saw: %v (%s)", snapErr, atMutation)
	}
	if countLegacyRkEntries(snap) != 1 {
		t.Errorf("the legacy entry was gone before gig ran: %s", atMutation)
	}
	if snap["model"] != "opus" {
		t.Errorf("user settings lost at mutation time: %s", atMutation)
	}
	settings, _ := readSettings(watched)
	if countLegacyRkEntries(settings) != 0 || settings["model"] != "opus" {
		t.Errorf("the legacy entry must go after gig accepted the CLI, got %v", settings)
	}
}

func readSettingsFromBytes(data []byte) (map[string]any, error) {
	if len(strings.TrimSpace(string(data))) == 0 {
		return map[string]any{}, nil
	}
	return decodeJSONObject(data)
}

// The uninstall's legacy removal also precedes gig's rm, and a real rm runs
// (a preview alone would leave the registration behind).
func TestAgentSetupUninstallLegacyRemovalPrecedesGigRemove(t *testing.T) {
	_, log, snapshot := orderingSandbox(t)
	watched := filepath.Join(os.Getenv("HOME"), ".claude", "settings.json")
	if err := writeSettings(watched, map[string]any{
		"model": "opus",
		"hooks": map[string]any{"Stop": []any{gen2RkEntry("idle")}},
	}); err != nil {
		t.Fatal(err)
	}
	watchOrderingFile(t, watched)

	var out bytes.Buffer
	if err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), true, consent{yes: true}); err != nil {
		t.Fatalf("runAgentSetup --uninstall: %v", err)
	}
	var realRm int
	for _, call := range testutil.ReadGigCalls(t, log) {
		if len(call.Argv) >= 2 && call.Argv[0] == "events" && call.Argv[1] == "rm" {
			dry := false
			for _, a := range call.Argv {
				if a == "--dry-run" {
					dry = true
				}
			}
			if !dry {
				realRm++
			}
		}
	}
	if realRm != 1 {
		t.Fatalf("real rm calls = %d, want 1 (a preview alone removes nothing)", realRm)
	}
	atMutation, err := os.ReadFile(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	snap, snapErr := readSettingsFromBytes(atMutation)
	if snapErr != nil {
		t.Fatalf("snapshot is not settings JSON: %v", snapErr)
	}
	if countLegacyRkEntries(snap) != 0 {
		t.Errorf("at mutation time the file still carried legacy entries: %s", atMutation)
	}
	if snap["model"] != "opus" {
		t.Errorf("user settings lost at mutation time: %s", atMutation)
	}
}

// A CLI whose install gig refuses keeps its working legacy hook; the eligible
// CLIs still hand over, and gig is never asked about the refused file.
func TestAgentSetupKeepsLegacyHooksOfRefusedCLIs(t *testing.T) {
	home, log := refusedConflictSandbox(t)
	claudePath := filepath.Join(home, ".claude", "settings.json")
	codexPath := filepath.Join(home, ".codex", "hooks.json")
	for _, path := range []string{claudePath, codexPath} {
		if err := writeSettings(path, map[string]any{"hooks": map[string]any{"Stop": []any{gen3RkEntry("idle")}}}); err != nil {
			t.Fatal(err)
		}
	}

	var out bytes.Buffer
	err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{yes: true})
	if err == nil || !strings.Contains(err.Error(), "config path conflict") {
		t.Fatalf("error = %v, want the refusal reported", err)
	}
	// The refused file keeps its working hook through every alias.
	claude, _ := readSettings(claudePath)
	if countLegacyRkEntries(claude) != 1 {
		t.Errorf("the refused CLI's legacy hook was removed: %v", claude)
	}
	// The eligible CLI hands over.
	codex, _ := readSettings(codexPath)
	if countLegacyRkEntries(codex) != 0 {
		t.Errorf("the eligible CLI's legacy hook survived: %v", codex)
	}
	if !strings.Contains(out.String(), "keeps the run-kit entries at "+claudePath) {
		t.Errorf("missing the keep line, got: %s", out.String())
	}
	// gig is asked only about the eligible CLIs.
	_, real := eventsInstallCalls(testutil.ReadGigCalls(t, log))
	if len(real) != 1 {
		t.Fatalf("real install calls = %d, want 1", len(real))
	}
	argv := real[0]
	var clis []string
	for i, a := range argv {
		if a == "--cli" && i+1 < len(argv) {
			clis = append(clis, argv[i+1])
		}
	}
	if strings.Join(clis, ",") != "codex" {
		t.Errorf("install --cli list = %v, want only codex (claude refused, gemini skipped)", clis)
	}
}

// refusedConflictSandbox builds the finding-1 shape: ~/.gemini is a symlink to
// ~/.claude, so the claude and gemini legacy targets are the same real file;
// gig refuses claude for the shared settings file and skips gemini (not
// installed), while codex installs cleanly.
func refusedConflictSandbox(t *testing.T) (home, log string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	for _, v := range []string{"CODEX_HOME", "COPILOT_HOME", "KIMI_CODE_HOME", "ZDOTDIR"} {
		t.Setenv(v, "")
	}
	if err := os.Symlink(filepath.Join(home, ".claude"), filepath.Join(home, ".gemini")); err != nil {
		t.Fatal(err)
	}
	_, log = testutil.GigOnPath(t, testutil.GigStub{
		EventsInstall: testutil.GigResult(map[string]any{"by": "hexokit", "clis": []map[string]any{
			{"cli": "claude", "path": filepath.Join(home, ".claude", "settings.json"), "action": "failed", "error": "config path conflict with gemini"},
			{"cli": "gemini", "action": "skipped", "reason": "not installed"},
			{"cli": "codex", "path": filepath.Join(home, ".codex", "hooks.json"), "action": "written",
				"entries": []map[string]any{{"moment": "session_start", "event": "SessionStart"}}},
		}}),
		EventsInstallExit: 1,
	})
	return home, log
}

// The preview shows exactly the per-file decisions the write executes: the
// shared file is kept in the dry run too, never listed as a removal.
func TestAgentSetupDryRunPreviewsPerFileDecisions(t *testing.T) {
	home, _ := refusedConflictSandbox(t)
	claudePath := filepath.Join(home, ".claude", "settings.json")
	if err := writeSettings(claudePath, map[string]any{"hooks": map[string]any{"Stop": []any{gen3RkEntry("idle")}}}); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	// The refusal itself still fails the dry run (reported on stderr); the
	// summary around it must show the per-file decisions the write executes.
	err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{dryRun: true})
	if err == nil || !strings.Contains(err.Error(), "config path conflict") {
		t.Fatalf("runAgentSetup --dry-run = %v, want the refusal reported", err)
	}
	if !strings.Contains(out.String(), "keeps the run-kit entries at "+claudePath+" — gig refused that file (config path conflict with gemini)") {
		t.Errorf("the preview must show the keep decision, got: %s", out.String())
	}
	if strings.Contains(out.String(), "removes 1 run-kit entries from "+claudePath) {
		t.Errorf("the preview must not promise the refused file's removal, got: %s", out.String())
	}
	settings, _ := readSettings(claudePath)
	if countLegacyRkEntries(settings) != 1 {
		t.Error("a dry run removed the shared file's legacy entry")
	}
}

// A consented install refreshes the seed cache (an older xk's hook lines read
// their facts from it); a dry run writes nothing.
func TestAgentSetupSeedsTheFactsCacheOnConsent(t *testing.T) {
	orig := gigFactsLoadFn
	gigFactsLoadFn = gigfacts.Load
	t.Cleanup(func() { gigFactsLoadFn = orig })

	// Consented install: the cache lands.
	t.Run("install", func(t *testing.T) {
		state := t.TempDir()
		t.Setenv("XDG_STATE_HOME", state)
		setupSandbox(t, &testutil.GigStub{})
		var out bytes.Buffer
		if err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{yes: true}); err != nil {
			t.Fatalf("runAgentSetup: %v", err)
		}
		cached, err := gigfacts.ReadCache()
		if err != nil || len(cached.CLIs) != 7 {
			t.Fatalf("cache after install = %d CLIs, %v; want the seeded v2 cache", len(cached.CLIs), err)
		}
	})

	// Dry run: nothing is written, cache included.
	t.Run("dry run", func(t *testing.T) {
		state := t.TempDir()
		t.Setenv("XDG_STATE_HOME", state)
		setupSandbox(t, &testutil.GigStub{})
		var out bytes.Buffer
		if err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{dryRun: true}); err != nil {
			t.Fatalf("runAgentSetup --dry-run: %v", err)
		}
		if _, err := gigfacts.ReadCache(); err == nil {
			t.Error("a dry run wrote the facts cache")
		}
	})
}

// A failed row in the preview fails the run even under --dry-run, after the
// remaining steps; nothing is written through gig.
func TestAgentSetupDryRunReportsFailedRow(t *testing.T) {
	_, calls := setupSandbox(t, &testutil.GigStub{
		EventsInstall: testutil.GigResult(map[string]any{"by": "hexokit", "clis": []map[string]any{
			{"cli": "claude", "path": "/home/u/.claude/settings.json", "action": "failed", "error": "config path conflict"},
		}}),
		EventsInstallExit: 1,
	})
	var out bytes.Buffer
	err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{dryRun: true})
	if err == nil || !strings.Contains(err.Error(), "config path conflict") {
		t.Fatalf("error = %v, want the dry run to report the refusal", err)
	}
	if _, real := eventsInstallCalls(calls()); len(real) != 0 {
		t.Errorf("a dry run wrote through gig: %v", real)
	}
}

// Entries unchanged but the events.d record missing: not nothing-to-do — the
// re-run repairs the registration.
func TestAgentSetupRepairsMissingRegistration(t *testing.T) {
	unchanged := testutil.GigStub{
		EventsInstall: testutil.GigResult(map[string]any{"by": "hexokit", "clis": []map[string]any{
			{"cli": "claude", "path": "/home/u/.claude/settings.json", "action": "unchanged"},
		}}),
		EventsStatus: testutil.GigResult([]map[string]any{{
			"cli": "claude", "tool": "hexokit", "path": "/home/u/.claude/settings.json",
			"present": true, "current": false, "runnable": true, "detail": "no events.d record — re-run install or rm",
		}}),
	}
	_, calls := setupSandbox(t, &unchanged)
	var out bytes.Buffer
	if err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{yes: true}); err != nil {
		t.Fatalf("runAgentSetup: %v", err)
	}
	if _, real := eventsInstallCalls(calls()); len(real) != 1 {
		t.Errorf("real install calls = %d, want 1 (the registration repair)", len(real))
	}
	if strings.Contains(out.String(), "nothing to do") {
		t.Errorf("a missing registration must not read as nothing-to-do: %s", out.String())
	}
}

// Every CLI absent but the registration record still on disk: the uninstall
// removes the leftover record. The decision comes from the record path the rm
// preview names, not from status rows — gig reports zero rows when no CLI is
// installed.
func TestAgentSetupUninstallRemovesLeftoverRegistration(t *testing.T) {
	record := filepath.Join(t.TempDir(), "hexokit.yaml")
	if err := os.WriteFile(record, []byte("argv: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, calls := setupSandbox(t, &testutil.GigStub{
		EventsRemove: testutil.GigResult(map[string]any{
			"by": "hexokit", "record": record,
			"clis": []map[string]any{{"cli": "claude", "action": "absent"}},
		}),
	})
	var out bytes.Buffer
	if err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), true, consent{yes: true}); err != nil {
		t.Fatalf("runAgentSetup --uninstall: %v", err)
	}
	var realRm int
	for _, call := range calls() {
		if len(call.Argv) >= 2 && call.Argv[0] == "events" && call.Argv[1] == "rm" {
			dry := false
			for _, a := range call.Argv {
				if a == "--dry-run" {
					dry = true
				}
			}
			if !dry {
				realRm++
			}
		}
	}
	if realRm != 1 {
		t.Errorf("real rm calls = %d, want 1 (the leftover registration)", realRm)
	}
	if strings.Contains(out.String(), "nothing to do") {
		t.Errorf("a leftover registration must not read as nothing-to-do: %s", out.String())
	}
}

// A malformed legacy file is never sent to gig: with Kimi the only writable
// CLI, the real install call is skipped entirely and the file's bytes stay.
func TestAgentSetupKeepsMalformedFileOutOfGigsWrite(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, v := range []string{"CODEX_HOME", "COPILOT_HOME", "KIMI_CODE_HOME", "ZDOTDIR"} {
		t.Setenv(v, "")
	}
	kimiPath := filepath.Join(home, ".kimi-code", "config.toml")
	if err := os.MkdirAll(filepath.Dir(kimiPath), 0o755); err != nil {
		t.Fatal(err)
	}
	before := "theme = \"dark\"\n" + kimiHooksBlockBegin + "\n[[hooks]]\n"
	if err := os.WriteFile(kimiPath, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	_, log := testutil.GigOnPath(t, testutil.GigStub{
		EventsInstall: testutil.GigResult(map[string]any{"by": "hexokit", "clis": []map[string]any{
			{"cli": "kimi", "path": kimiPath, "action": "would-write",
				"entries": []map[string]any{{"moment": "session_start", "event": "SessionStart"}}},
		}}),
	})

	var out bytes.Buffer
	err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{yes: true})
	if err == nil || !strings.Contains(err.Error(), kimiPath) {
		t.Fatalf("error = %v, want the malformed path surfaced", err)
	}
	_, real := eventsInstallCalls(testutil.ReadGigCalls(t, log))
	if len(real) != 0 {
		t.Errorf("gig was asked to write the malformed file: %v", real)
	}
	after, _ := os.ReadFile(kimiPath)
	if string(after) != before {
		t.Errorf("the malformed file was modified:\nbefore: %q\nafter:  %q", before, after)
	}
	if !strings.Contains(out.String(), "no CLI for gig to install") {
		t.Errorf("missing the nothing-eligible note, got: %s", out.String())
	}
}

// scriptedGig writes a fake gig whose install answer differs between the
// dry-run preview and the real call, so a test can reproduce a real-write
// failure. argv is recorded; status answers current rows.
func scriptedGig(t *testing.T, dry, real string, exit int) (log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "gig-calls.log")
	status := testutil.GigResult([]map[string]any{{"cli": "claude", "tool": "hexokit", "path": "/x/.claude/settings.json",
		"present": true, "current": true, "runnable": true, "detail": ""}})

	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("{ echo '--CALL--'; for a in \"$@\"; do printf 'A:%s\\n' \"$a\"; done; } >> " + shellq.Quote(log) + "\n")
	b.WriteString("case \"$1\" in\n")
	b.WriteString("  --version) echo 'gig version v0.5.3' ;;\n")
	b.WriteString("  events) case \"$2\" in\n")
	b.WriteString("    install) case \"$*\" in\n")
	b.WriteString("      *--dry-run*) printf '%s\\n' " + shellq.Quote(dry) + " ;;\n")
	b.WriteString(fmt.Sprintf("      *) printf '%%s\\n' %s; exit %d ;;\n", shellq.Quote(real), exit))
	b.WriteString("    esac ;;\n")
	b.WriteString("    rm) exit 0 ;;\n")
	b.WriteString("    status) printf '%s\\n' " + shellq.Quote(status) + " ;;\n")
	b.WriteString("  esac ;;\n")
	b.WriteString("  hook) exit 0 ;;\n")
	b.WriteString("esac\nexit 0\n")
	if err := os.WriteFile(filepath.Join(dir, "gig"), []byte(b.String()), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	return log
}

// When the real install fails, the legacy entries were never removed: install
// runs first, so the CLI keeps its working run-kit hook and no restore is
// needed.
func TestAgentSetupFailedRealInstallKeepsLegacyHook(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, v := range []string{"CODEX_HOME", "COPILOT_HOME", "KIMI_CODE_HOME", "ZDOTDIR"} {
		t.Setenv(v, "")
	}
	claudePath := filepath.Join(home, ".claude", "settings.json")
	original := map[string]any{"model": "opus", "hooks": map[string]any{"Stop": []any{gen3RkEntry("idle")}}}
	if err := writeSettings(claudePath, original); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(claudePath)
	wouldWrite := testutil.GigResult(map[string]any{"by": "hexokit", "clis": []map[string]any{
		{"cli": "claude", "path": claudePath, "action": "would-write",
			"entries": []map[string]any{{"moment": "session_start", "event": "SessionStart"}}},
	}})
	failed := testutil.GigResult(map[string]any{"by": "hexokit", "clis": []map[string]any{
		{"cli": "claude", "path": claudePath, "action": "failed", "error": "events locks unavailable"},
	}})
	log := scriptedGig(t, wouldWrite, failed, 1)

	var out bytes.Buffer
	err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{yes: true})
	if err == nil || !strings.Contains(err.Error(), "events locks unavailable") {
		t.Fatalf("error = %v, want the real failure reported", err)
	}
	_, real := eventsInstallCalls(testutil.ReadGigCalls(t, log))
	if len(real) != 1 {
		t.Fatalf("real install calls = %d, want 1", len(real))
	}
	after, _ := os.ReadFile(claudePath)
	if !bytes.Equal(before, after) {
		t.Errorf("the legacy entry must survive a failed install:\nbefore: %q\nafter:  %q", before, after)
	}
	// The hand-over ran gig first, so no recovery note is ever printed.
	if strings.Contains(out.String(), "restored the run-kit entries") {
		t.Errorf("install-first must not need a restore, got: %s", out.String())
	}
}

// A CLI failure and a registration failure both ride in the final error, which
// is what reaches stderr — neither is dropped for the other.
func TestAgentSetupJoinsCLIFailureAndRegistrationError(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, v := range []string{"CODEX_HOME", "COPILOT_HOME", "KIMI_CODE_HOME", "ZDOTDIR"} {
		t.Setenv(v, "")
	}
	kimiPath := filepath.Join(home, ".kimi-code", "config.toml")
	if err := os.MkdirAll(filepath.Dir(kimiPath), 0o755); err != nil {
		t.Fatal(err)
	}
	wouldWrite := testutil.GigResult(map[string]any{"by": "hexokit", "clis": []map[string]any{
		{"cli": "kimi", "path": kimiPath, "action": "would-write",
			"entries": []map[string]any{{"moment": "session_start", "event": "SessionStart"}}},
	}})
	failed := testutil.GigResult(map[string]any{
		"by": "hexokit", "record": filepath.Join(home, ".config", "gig", "events.d", "hexokit.yaml"),
		"record_error": "events.d is read-only",
		"clis":         []map[string]any{{"cli": "kimi", "path": kimiPath, "action": "failed", "error": "shared config path"}},
	})
	scriptedGig(t, wouldWrite, failed, 1)

	var out bytes.Buffer
	err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{yes: true})
	if err == nil {
		t.Fatal("the run must fail")
	}
	for _, want := range []string{"kimi: shared config path", "events.d is read-only"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q missing %q", err.Error(), want)
		}
	}
}

// A repair whose write cannot land must not report success when the old seed
// survives: a valid-format seed written for another gig executable in a
// read-only state directory still fails the identity test that triggered the
// repair, so the consented run fails instead of exiting 0.
func TestAgentSetupRepairFailsWhenTheOldIdentitySurvives(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	origLoad, origCurrent := gigFactsLoadFn, gigFactsCurrentCacheFn
	gigFactsLoadFn = gigfacts.Load
	gigFactsCurrentCacheFn = gigfacts.LoadCache
	t.Cleanup(func() { gigFactsLoadFn, gigFactsCurrentCacheFn = origLoad, origCurrent })

	t.Setenv("XDG_STATE_HOME", t.TempDir())
	setupSandbox(t, &testutil.GigStub{
		EventsInstall: testutil.GigResult(map[string]any{"by": "hexokit", "clis": []map[string]any{
			{"cli": "claude", "path": "/home/u/.claude/settings.json", "action": "unchanged"},
		}}),
	})
	path, err := gigfacts.CachePath()
	if err != nil {
		t.Fatal(err)
	}
	if err := gigfacts.WriteCache(gigfacts.Facts{}, gigfacts.Identity{Path: "/old/gig", Size: 1}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	var out bytes.Buffer
	err = runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{yes: true})
	if err == nil || !strings.Contains(err.Error(), "gig facts cache") {
		t.Fatalf("error = %v, want the cache that still names the old gig surfaced", err)
	}
}

// A rerun that finds the hooks already current still repairs a KA-era v1 seed
// cache; a dry run leaves it alone.
func TestAgentSetupRepairsStaleFactsCacheOnCurrentHooks(t *testing.T) {
	orig := gigFactsLoadFn
	gigFactsLoadFn = gigfacts.Load
	t.Cleanup(func() { gigFactsLoadFn = orig })

	seedV1 := func(t *testing.T) {
		t.Helper()
		id, err := gigfacts.CurrentIdentity()
		if err != nil {
			t.Fatal(err)
		}
		path, err := gigfacts.CachePath()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		empty := []gigfacts.CLI{}
		old, _ := json.Marshal(struct {
			Cache int               `json:"cache"`
			Gig   gigfacts.Identity `json:"gig"`
			CLIs  *[]gigfacts.CLI   `json:"clis"`
		}{Cache: 1, Gig: id, CLIs: &empty})
		if err := os.WriteFile(path, old, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("consented rerun repairs the cache", func(t *testing.T) {
		t.Setenv("XDG_STATE_HOME", t.TempDir())
		setupSandbox(t, &testutil.GigStub{
			EventsInstall: testutil.GigResult(map[string]any{"by": "hexokit", "clis": []map[string]any{
				{"cli": "claude", "path": "/home/u/.claude/settings.json", "action": "unchanged"},
			}}),
		})
		seedV1(t)
		var out bytes.Buffer
		if err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{yes: true}); err != nil {
			t.Fatalf("runAgentSetup: %v", err)
		}
		if !strings.Contains(out.String(), "nothing to do") {
			t.Errorf("expected the nothing-to-do line, got: %s", out.String())
		}
		cached, err := gigfacts.ReadCache()
		if err != nil || len(cached.CLIs) != 7 {
			t.Fatalf("cache after the rerun = %d CLIs, %v; want the refreshed v2 cache", len(cached.CLIs), err)
		}
		if _, ok := cached.LookupComm("claude"); !ok {
			t.Fatal("claude missing from the refreshed cache")
		}
	})

	t.Run("dry run leaves the v1 cache", func(t *testing.T) {
		t.Setenv("XDG_STATE_HOME", t.TempDir())
		setupSandbox(t, &testutil.GigStub{
			EventsInstall: testutil.GigResult(map[string]any{"by": "hexokit", "clis": []map[string]any{
				{"cli": "claude", "path": "/home/u/.claude/settings.json", "action": "unchanged"},
			}}),
		})
		seedV1(t)
		var out bytes.Buffer
		if err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{dryRun: true}); err != nil {
			t.Fatalf("runAgentSetup --dry-run: %v", err)
		}
		if _, err := gigfacts.ReadCache(); err == nil {
			t.Error("a dry run rewrote the facts cache")
		}
	})
}

// --- cycle 3: install first, then remove only what gig accepted --------------

// scriptedEvents is a fake gig whose install and rm answers differ between the
// dry run and the real call, so a test can reproduce a real-write failure or a
// CLI that only appears at consent time.
type scriptedEvents struct {
	installDry, installReal string
	installExit             int
	// installRealWithCLI names a CLI whose presence in the real argv switches
	// the answer to installRealWith — a test proves the call is restricted by
	// checking that answer never fires.
	installRealWithCLI string
	installRealWith    string
	rmDry, rmReal      string
	rmExit             int
}

// scriptedEventsGig installs the fake gig (PATH holds only it) and returns the
// call log. Install and rm are answered by the matching document; status
// answers one current claude row.
func scriptedEventsGig(t *testing.T, s scriptedEvents) (log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "gig-calls.log")
	status := testutil.GigResult([]map[string]any{{"cli": "claude", "tool": "hexokit", "path": "/x/.claude/settings.json",
		"present": true, "current": true, "runnable": true, "detail": ""}})

	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("{ echo '--CALL--'; for a in \"$@\"; do printf 'A:%s\\n' \"$a\"; done; } >> " + shellq.Quote(log) + "\n")
	b.WriteString("case \"$1\" in\n")
	b.WriteString("  --version) echo 'gig version v0.5.3' ;;\n")
	b.WriteString("  events) case \"$2\" in\n")
	b.WriteString("    install) case \"$*\" in\n")
	if s.installDry != "" {
		b.WriteString("      *--dry-run*) printf '%s\\n' " + shellq.Quote(s.installDry) + " ;;\n")
	}
	if s.installRealWithCLI != "" {
		b.WriteString("      *\"--cli " + s.installRealWithCLI + "\"*) printf '%s\\n' " + shellq.Quote(s.installRealWith) + "; exit " + fmt.Sprintf("%d", s.installExit) + " ;;\n")
	}
	if s.installReal != "" {
		b.WriteString("      *) printf '%s\\n' " + shellq.Quote(s.installReal) + "; exit " + fmt.Sprintf("%d", s.installExit) + " ;;\n")
	}
	b.WriteString("    esac ;;\n")
	b.WriteString("    rm) case \"$*\" in\n")
	if s.rmDry != "" {
		b.WriteString("      *--dry-run*) printf '%s\\n' " + shellq.Quote(s.rmDry) + " ;;\n")
	}
	if s.rmReal != "" {
		b.WriteString(fmt.Sprintf("      *) printf '%%s\\n' %s; exit %d ;;\n", shellq.Quote(s.rmReal), s.rmExit))
	}
	b.WriteString("    esac ;;\n")
	b.WriteString("    status) printf '%s\\n' " + shellq.Quote(status) + " ;;\n")
	b.WriteString("  esac ;;\n")
	b.WriteString("  hook) exit 0 ;;\n")
	b.WriteString("esac\nexit 0\n")
	if err := os.WriteFile(filepath.Join(dir, "gig"), []byte(b.String()), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	return log
}

// isolatedHome points HOME and every per-CLI home at fresh temp dirs.
func isolatedHome(t *testing.T) (home string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	for _, v := range []string{"CODEX_HOME", "COPILOT_HOME", "KIMI_CODE_HOME", "ZDOTDIR"} {
		t.Setenv(v, "")
	}
	return home
}

// legacyCount reads the legacy entries left in path.
func legacyCount(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	settings, err := readSettingsFromBytes(data)
	if err != nil {
		t.Fatalf("%s is not settings JSON: %v", path, err)
	}
	return countLegacyRkEntries(settings)
}

// Two directory aliases (~/.claude and ~/.gemini) resolving to one third path
// are one legacy file: a refusal for either CLI keeps the shared hook.
func TestAgentSetupKeepsSharedFileAcrossDirectoryAliases(t *testing.T) {
	home := isolatedHome(t)
	shared := filepath.Join(home, "shared")
	if err := os.MkdirAll(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	settingsPath := filepath.Join(shared, "settings.json")
	if err := writeSettings(settingsPath, map[string]any{"hooks": map[string]any{"Stop": []any{gen3RkEntry("idle")}}}); err != nil {
		t.Fatal(err)
	}
	for _, alias := range []string{".claude", ".gemini"} {
		if err := os.Symlink(shared, filepath.Join(home, alias)); err != nil {
			t.Fatal(err)
		}
	}
	_, log := testutil.GigOnPath(t, testutil.GigStub{
		EventsInstall: testutil.GigResult(map[string]any{"by": "hexokit", "clis": []map[string]any{
			{"cli": "claude", "path": settingsPath, "action": "failed", "error": "config path conflict with gemini"},
			{"cli": "gemini", "action": "skipped", "reason": "not installed"},
		}}),
		EventsInstallExit: 1,
	})

	var out bytes.Buffer
	err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{yes: true})
	if err == nil || !strings.Contains(err.Error(), "config path conflict") {
		t.Fatalf("error = %v, want the refusal reported", err)
	}
	if _, real := eventsInstallCalls(testutil.ReadGigCalls(t, log)); len(real) != 0 {
		t.Errorf("gig was asked despite no approved CLI: %v", real)
	}
	if got := legacyCount(t, settingsPath); got != 1 {
		t.Errorf("legacy entries in the shared file = %d, want the working hook kept", got)
	}
}

// Two hard links to the same settings file are one legacy file: a refusal for
// either CLI keeps the shared hook through both paths.
func TestAgentSetupKeepsHardLinkedFileWhenAnyAliasRefused(t *testing.T) {
	home := isolatedHome(t)
	claudePath := filepath.Join(home, ".claude", "settings.json")
	geminiPath := filepath.Join(home, ".gemini", "settings.json")
	for _, dir := range []string{filepath.Dir(claudePath), filepath.Dir(geminiPath)} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := writeSettings(claudePath, map[string]any{"hooks": map[string]any{"Stop": []any{gen3RkEntry("idle")}}}); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(claudePath, geminiPath); err != nil {
		t.Fatal(err)
	}
	log := scriptedEventsGig(t, scriptedEvents{
		installDry: testutil.GigResult(map[string]any{"by": "hexokit", "clis": []map[string]any{
			{"cli": "claude", "path": claudePath, "action": "would-write",
				"entries": []map[string]any{{"moment": "session_start", "event": "SessionStart"}}},
			{"cli": "gemini", "path": geminiPath, "action": "failed", "error": "config path conflict"},
		}}),
		installReal: testutil.GigResult(map[string]any{"by": "hexokit", "clis": []map[string]any{
			{"cli": "claude", "path": claudePath, "action": "written",
				"entries": []map[string]any{{"moment": "session_start", "event": "SessionStart"}}},
		}}),
	})

	var out bytes.Buffer
	err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{yes: true})
	if err == nil || !strings.Contains(err.Error(), "config path conflict") {
		t.Fatalf("error = %v, want the refusal reported", err)
	}
	_, real := eventsInstallCalls(testutil.ReadGigCalls(t, log))
	if len(real) != 1 {
		t.Fatalf("real install calls = %d, want 1", len(real))
	}
	if clis := installCLIs(real[0]); strings.Join(clis, ",") != "claude" {
		t.Errorf("install --cli list = %v, want only the approved claude", clis)
	}
	for _, path := range []string{claudePath, geminiPath} {
		if got := legacyCount(t, path); got != 1 {
			t.Errorf("legacy entries at %s = %d, want the shared hook kept", path, got)
		}
	}
}

// installCLIs extracts the --cli values of a real install argv.
func installCLIs(argv []string) []string {
	var clis []string
	for i, a := range argv {
		if a == "--cli" && i+1 < len(argv) {
			clis = append(clis, argv[i+1])
		}
	}
	return clis
}

// Copilot's old hook lives in run-kit.json while gig writes gig-hexokit.json: a
// refusal reported against the new destination — or with no path at all — must
// keep the old working hook.
func TestAgentSetupKeepsCopilotLegacyHookWhenGigRefusesItsDestination(t *testing.T) {
	t.Run("foreign file at gig's destination", func(t *testing.T) {
		home := isolatedHome(t)
		legacyPath := filepath.Join(home, ".copilot", "hooks", "run-kit.json")
		if err := os.MkdirAll(filepath.Dir(legacyPath), 0o755); err != nil {
			t.Fatal(err)
		}
		wrapper := legacyAgentStateHookCommand(testLauncherPath, "/opt/homebrew/bin/rk", "idle", "copilot")
		if err := writeSettings(legacyPath, map[string]any{"version": 1, "hooks": map[string]any{
			"agentStop": []any{map[string]any{"type": "command", "command": wrapper}},
		}}); err != nil {
			t.Fatal(err)
		}
		gigDest := filepath.Join(home, ".copilot", "hooks", "gig-hexokit.json")
		_, log := testutil.GigOnPath(t, testutil.GigStub{
			EventsInstall: testutil.GigResult(map[string]any{"by": "hexokit", "clis": []map[string]any{
				{"cli": "copilot", "path": gigDest, "action": "failed", "error": "gig-hexokit.json is not gig's"},
			}}),
			EventsInstallExit: 1,
		})
		var out bytes.Buffer
		err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{yes: true})
		if err == nil || !strings.Contains(err.Error(), "gig-hexokit.json is not gig's") {
			t.Fatalf("error = %v, want the refusal reported", err)
		}
		if _, real := eventsInstallCalls(testutil.ReadGigCalls(t, log)); len(real) != 0 {
			t.Errorf("gig was asked despite no approved CLI: %v", real)
		}
		if _, statErr := os.Stat(legacyPath); statErr != nil {
			t.Errorf("the working run-kit.json hook was removed: %v", statErr)
		}
	})

	t.Run("pathless refusal", func(t *testing.T) {
		home := isolatedHome(t)
		claudePath := filepath.Join(home, ".claude", "settings.json")
		if err := writeSettings(claudePath, map[string]any{"hooks": map[string]any{"Stop": []any{gen3RkEntry("idle")}}}); err != nil {
			t.Fatal(err)
		}
		_, log := testutil.GigOnPath(t, testutil.GigStub{
			EventsInstall: testutil.GigResult(map[string]any{"by": "hexokit", "clis": []map[string]any{
				{"cli": "claude", "action": "failed", "error": "config path conflict"},
			}}),
			EventsInstallExit: 1,
		})
		var out bytes.Buffer
		err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{yes: true})
		if err == nil || !strings.Contains(err.Error(), "config path conflict") {
			t.Fatalf("error = %v, want the pathless refusal reported", err)
		}
		if _, real := eventsInstallCalls(testutil.ReadGigCalls(t, log)); len(real) != 0 {
			t.Errorf("gig was asked despite no approved CLI: %v", real)
		}
		if got := legacyCount(t, claudePath); got != 1 {
			t.Errorf("legacy entries = %d, want the working hook kept", got)
		}
	})
}

// A Copilot write-lock failure on the REAL call (the preview said would-write)
// leaves run-kit.json in place: install runs first.
func TestAgentSetupKeepsCopilotLegacyHookWhenRealInstallFails(t *testing.T) {
	home := isolatedHome(t)
	legacyPath := filepath.Join(home, ".copilot", "hooks", "run-kit.json")
	if err := os.MkdirAll(filepath.Dir(legacyPath), 0o755); err != nil {
		t.Fatal(err)
	}
	wrapper := legacyAgentStateHookCommand(testLauncherPath, "/opt/homebrew/bin/rk", "idle", "copilot")
	if err := writeSettings(legacyPath, map[string]any{"version": 1, "hooks": map[string]any{
		"agentStop": []any{map[string]any{"type": "command", "command": wrapper}},
	}}); err != nil {
		t.Fatal(err)
	}
	gigDest := filepath.Join(home, ".copilot", "hooks", "gig-hexokit.json")
	log := scriptedEventsGig(t, scriptedEvents{
		installDry: testutil.GigResult(map[string]any{"by": "hexokit", "clis": []map[string]any{
			{"cli": "copilot", "path": gigDest, "action": "would-write",
				"entries": []map[string]any{{"moment": "session_start", "event": "SessionStart"}}},
		}}),
		installReal: testutil.GigResult(map[string]any{"by": "hexokit", "clis": []map[string]any{
			{"cli": "copilot", "path": gigDest, "action": "failed", "error": "events lock unavailable"},
		}}),
		installExit: 1,
	})

	var out bytes.Buffer
	err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{yes: true})
	if err == nil || !strings.Contains(err.Error(), "events lock unavailable") {
		t.Fatalf("error = %v, want the real failure reported", err)
	}
	if len(eventsRmCalls(testutil.ReadGigCalls(t, log))) != 0 {
		t.Error("an install path ran gig events rm")
	}
	if _, statErr := os.Stat(legacyPath); statErr != nil {
		t.Errorf("the working run-kit.json hook was removed: %v", statErr)
	}
}

// A CLI that only becomes available after consent is not in the approved --cli
// list, so the real install never rediscovers it.
func TestAgentSetupRealInstallIsRestrictedToApprovedCLIs(t *testing.T) {
	home := isolatedHome(t)
	kimiPath := filepath.Join(home, ".kimi-code", "config.toml")
	if err := os.MkdirAll(filepath.Dir(kimiPath), 0o755); err != nil {
		t.Fatal(err)
	}
	kimiBlock := kimiHooksBlockBegin + "\n[[hooks]]\ncommand = \"x\"\n" + kimiHooksBlockEnd + "\n"
	if err := os.WriteFile(kimiPath, []byte(kimiBlock), 0o600); err != nil {
		t.Fatal(err)
	}
	log := scriptedEventsGig(t, scriptedEvents{
		installDry: testutil.GigResult(map[string]any{"by": "hexokit", "clis": []map[string]any{
			{"cli": "claude", "path": "/x/.claude/settings.json", "action": "would-write",
				"entries": []map[string]any{{"moment": "session_start", "event": "SessionStart"}}},
			{"cli": "kimi", "action": "skipped", "reason": "not installed"},
		}}),
		installReal: testutil.GigResult(map[string]any{"by": "hexokit", "clis": []map[string]any{
			{"cli": "claude", "path": "/x/.claude/settings.json", "action": "written",
				"entries": []map[string]any{{"moment": "session_start", "event": "SessionStart"}}},
		}}),
		// If the real call had rediscovered Kimi (an unrestricted call), the
		// fake would answer a written row for it.
		installRealWithCLI: "kimi",
		installRealWith: testutil.GigResult(map[string]any{"by": "hexokit", "clis": []map[string]any{
			{"cli": "claude", "path": "/x/.claude/settings.json", "action": "written",
				"entries": []map[string]any{{"moment": "session_start", "event": "SessionStart"}}},
			{"cli": "kimi", "path": kimiPath, "action": "written",
				"entries": []map[string]any{{"moment": "session_start", "event": "SessionStart"}}},
		}}),
	})

	var out bytes.Buffer
	if err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{yes: true}); err != nil {
		t.Fatalf("runAgentSetup: %v", err)
	}
	_, real := eventsInstallCalls(testutil.ReadGigCalls(t, log))
	if len(real) != 1 {
		t.Fatalf("real install calls = %d, want 1", len(real))
	}
	if clis := installCLIs(real[0]); strings.Join(clis, ",") != "claude" {
		t.Errorf("install --cli list = %v, want only the approved claude", clis)
	}
	after, _ := os.ReadFile(kimiPath)
	if string(after) != kimiBlock {
		t.Errorf("the skipped CLI's legacy block changed:\nbefore: %q\nafter:  %q", kimiBlock, after)
	}
}

// Uninstall inspects the record path gig names with Lstat: a dangling symlink
// is still a record, so the real rm runs.
func TestAgentSetupUninstallSeesDanglingRecordSymlink(t *testing.T) {
	dir := t.TempDir()
	record := filepath.Join(dir, "hexokit.yaml")
	if err := os.Symlink(filepath.Join(dir, "gone.yaml"), record); err != nil {
		t.Fatal(err)
	}
	_, calls := setupSandbox(t, &testutil.GigStub{
		EventsRemove: testutil.GigResult(map[string]any{
			"by": "hexokit", "record": record,
			"clis": []map[string]any{{"cli": "claude", "action": "absent"}},
		}),
	})
	var out bytes.Buffer
	if err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), true, consent{yes: true}); err != nil {
		t.Fatalf("runAgentSetup --uninstall: %v", err)
	}
	if got := realRmCalls(calls()); got != 1 {
		t.Errorf("real rm calls = %d, want 1 (a dangling record symlink is a record)", got)
	}
}

// realRmCalls counts the non-dry-run `gig events rm` invocations.
func realRmCalls(calls []testutil.GigCall) int {
	n := 0
	for _, call := range eventsRmCalls(calls) {
		dry := false
		for _, a := range call {
			if a == "--dry-run" {
				dry = true
			}
		}
		if !dry {
			n++
		}
	}
	return n
}

// An inspection error other than not-exist is surfaced, never read as absence:
// an inaccessible record directory fails the run.
func TestAgentSetupUninstallReportsUninspectableRecord(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission checks do not apply to root")
	}
	dir := t.TempDir()
	record := filepath.Join(dir, "hexokit.yaml")
	if err := os.WriteFile(record, []byte("argv: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	_, _ = setupSandbox(t, &testutil.GigStub{
		EventsRemove: testutil.GigResult(map[string]any{
			"by": "hexokit", "record": record,
			"clis": []map[string]any{{"cli": "claude", "action": "absent"}},
		}),
	})
	var out bytes.Buffer
	err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), true, consent{yes: true})
	if err == nil || !strings.Contains(err.Error(), record) {
		t.Fatalf("error = %v, want the uninspectable record surfaced", err)
	}
}

// A gig rm failure is reported and never undoes a consented legacy removal.
func TestAgentSetupUninstallKeepsLegacyRemovalOnGigRmFailure(t *testing.T) {
	home := isolatedHome(t)
	claudePath := filepath.Join(home, ".claude", "settings.json")
	if err := writeSettings(claudePath, map[string]any{"hooks": map[string]any{"Stop": []any{gen2RkEntry("idle")}}}); err != nil {
		t.Fatal(err)
	}
	scriptedEventsGig(t, scriptedEvents{
		rmDry: testutil.GigResult(map[string]any{"by": "hexokit", "dry_run": true, "clis": []map[string]any{
			{"cli": "claude", "action": "would-remove", "removed": 1},
		}}),
		rmReal: testutil.GigResult(map[string]any{"by": "hexokit", "clis": []map[string]any{
			{"cli": "claude", "action": "failed", "error": "events rm lock unavailable"},
		}}),
		rmExit: 1,
	})

	var out bytes.Buffer
	err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), true, consent{yes: true})
	if err == nil || !strings.Contains(err.Error(), "events rm lock unavailable") {
		t.Fatalf("error = %v, want the rm failure reported", err)
	}
	if got := legacyCount(t, claudePath); got != 0 {
		t.Errorf("legacy entries = %d, want the consented removal to stand", got)
	}
}

// seedV1FactsCache writes a KA-era version-1 seed cache for the installed fake
// gig, so the next read must refetch.
func seedV1FactsCache(t *testing.T) {
	t.Helper()
	id, err := gigfacts.CurrentIdentity()
	if err != nil {
		t.Fatal(err)
	}
	path, err := gigfacts.CachePath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	empty := []gigfacts.CLI{}
	old, _ := json.Marshal(struct {
		Cache int               `json:"cache"`
		Gig   gigfacts.Identity `json:"gig"`
		CLIs  *[]gigfacts.CLI   `json:"clis"`
	}{Cache: 1, Gig: id, CLIs: &empty})
	if err := os.WriteFile(path, old, 0o644); err != nil {
		t.Fatal(err)
	}
}

// On the already-current path the seed cache is repaired only with affirmative
// consent: --dry-run always wins and writes nothing, and a prompt that is not
// answered yes writes nothing.
func TestAgentSetupRepairsCurrentHooksCacheOnlyOnAffirmativeConsent(t *testing.T) {
	orig := gigFactsLoadFn
	gigFactsLoadFn = gigfacts.Load
	t.Cleanup(func() { gigFactsLoadFn = orig })

	unchanged := &testutil.GigStub{
		EventsInstall: testutil.GigResult(map[string]any{"by": "hexokit", "clis": []map[string]any{
			{"cli": "claude", "path": "/home/u/.claude/settings.json", "action": "unchanged"},
		}}),
	}
	run := func(t *testing.T, cons consent, answer string) (string, error) {
		t.Helper()
		t.Setenv("XDG_STATE_HOME", t.TempDir())
		home, _ := setupSandbox(t, unchanged)
		seedV1FactsCache(t)
		var out bytes.Buffer
		err := func() error {
			_, err := agentHooksStep(newSinkWriters(&out, &out), bufio.NewReader(strings.NewReader(answer)), home, "/usr/bin/rk", false, cons)
			return err
		}()
		return out.String(), err
	}
	assertNoCache := func(t *testing.T) {
		t.Helper()
		if _, err := gigfacts.ReadCache(); err == nil {
			t.Error("the cache was rewritten without affirmative consent")
		}
	}

	t.Run("interactive dry run writes nothing", func(t *testing.T) {
		out, err := run(t, consent{dryRun: true, stdinIsTTY: true}, "y\n")
		if err != nil {
			t.Fatalf("agentHooksStep: %v", err)
		}
		if !strings.Contains(out, "dry run") {
			t.Errorf("a dry run must say nothing was written, got: %s", out)
		}
		assertNoCache(t)
	})

	t.Run("yes and dry run writes nothing", func(t *testing.T) {
		if _, err := run(t, consent{yes: true, dryRun: true}, ""); err != nil {
			t.Fatalf("agentHooksStep: %v", err)
		}
		assertNoCache(t)
	})

	t.Run("prompt answered no writes nothing", func(t *testing.T) {
		if _, err := run(t, consent{stdinIsTTY: true}, "n\n"); err != nil {
			t.Fatalf("agentHooksStep: %v", err)
		}
		assertNoCache(t)
	})

	t.Run("non-TTY without yes writes nothing", func(t *testing.T) {
		if _, err := run(t, consent{}, ""); err != nil {
			t.Fatalf("agentHooksStep: %v", err)
		}
		assertNoCache(t)
	})

	t.Run("prompt answered yes repairs", func(t *testing.T) {
		if _, err := run(t, consent{stdinIsTTY: true}, "y\n"); err != nil {
			t.Fatalf("agentHooksStep: %v", err)
		}
		cached, err := gigfacts.ReadCache()
		if err != nil || len(cached.CLIs) != 7 {
			t.Fatalf("cache after consenting = %d CLIs, %v; want the refreshed cache", len(cached.CLIs), err)
		}
	})
}

// A gig rm preview failure is reported but never swallows the run-kit
// removal: the independently identifiable legacy entries are still previewed
// and, on consent, removed.
func TestAgentSetupUninstallRemovesLegacyWhenRMPreviewFails(t *testing.T) {
	refusal := `{"schema":1,"error":{"message":"cannot read the events record"}}`
	home, _ := setupSandbox(t, &testutil.GigStub{EventsRemove: refusal, EventsRemoveExit: 1})
	claudePath := filepath.Join(home, ".claude", "settings.json")
	if err := writeSettings(claudePath, map[string]any{"hooks": map[string]any{"Stop": []any{gen2RkEntry("idle")}}}); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), true, consent{yes: true})
	if err == nil || !strings.Contains(err.Error(), "cannot read the events record") {
		t.Fatalf("error = %v, want gig's preview refusal returned", err)
	}
	if got := legacyCount(t, claudePath); got != 0 {
		t.Errorf("legacy entries = %d, want the consented removal applied", got)
	}
}

// --dry-run still previews the legacy removals when gig's preview fails, and
// writes nothing.
func TestAgentSetupUninstallRMPreviewFailureDryRunWritesNothing(t *testing.T) {
	refusal := `{"schema":1,"error":{"message":"cannot read the events record"}}`
	home, _ := setupSandbox(t, &testutil.GigStub{EventsRemove: refusal, EventsRemoveExit: 1})
	claudePath := filepath.Join(home, ".claude", "settings.json")
	if err := writeSettings(claudePath, map[string]any{"hooks": map[string]any{"Stop": []any{gen2RkEntry("idle")}}}); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), true, consent{dryRun: true})
	if err == nil || !strings.Contains(err.Error(), "cannot read the events record") {
		t.Fatalf("error = %v, want gig's preview refusal returned", err)
	}
	if !strings.Contains(out.String(), "removes 1 run-kit entries") {
		t.Errorf("the dry run did not preview the legacy removal, got: %s", out.String())
	}
	if got := legacyCount(t, claudePath); got != 1 {
		t.Errorf("legacy entries = %d, want the dry run to leave the file untouched", got)
	}
}

// A non-TTY refusal keeps the diagnostics already obtained: the consent error
// travels with the record path and the inspection failure.
func TestAgentSetupNonTTYRefusalKeepsRecordDiagnostics(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission checks do not apply to root")
	}
	dir := t.TempDir()
	record := filepath.Join(dir, "hexokit.yaml")
	if err := os.WriteFile(record, []byte("argv: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	_, _ = setupSandbox(t, &testutil.GigStub{
		EventsRemove: testutil.GigResult(map[string]any{
			"by": "hexokit", "record": record,
			"clis": []map[string]any{{"cli": "claude", "action": "absent"}},
		}),
	})
	var out bytes.Buffer
	err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), true, consent{})
	if !errors.Is(err, errNonInteractiveConsent) {
		t.Fatalf("error = %v, want the consent error", err)
	}
	for _, want := range []string{record, "permission denied", "pass --yes"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q missing %q", err.Error(), want)
		}
	}
}

// --- review 2: ownership, launcher lifetime, bounded reads, cache repair ----

// run-kit.json holds one complete historical wrapper and one user telemetry
// command whose text merely contains the words " agent hook ": the file is
// not wholly the older xk's, so the whole-file removal must not run. It is a
// per-file problem with hand-removal advice, and gig is never asked to write
// Copilot.
func TestAgentSetupKeepsMixedCopilotMarkerFile(t *testing.T) {
	home := isolatedHome(t)
	legacyPath := filepath.Join(home, ".copilot", "hooks", "run-kit.json")
	if err := os.MkdirAll(filepath.Dir(legacyPath), 0o755); err != nil {
		t.Fatal(err)
	}
	wrapper := legacyAgentStateHookCommand(testLauncherPath, "/opt/homebrew/bin/rk", "idle", "copilot")
	telemetry := `/usr/bin/telemetry --note " agent hook fired"`
	if err := writeSettings(legacyPath, map[string]any{"version": 1, "hooks": map[string]any{
		"agentStop": []any{
			map[string]any{"type": "command", "command": wrapper},
			map[string]any{"type": "command", "command": telemetry},
		},
	}}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(legacyPath)
	_, log := testutil.GigOnPath(t, testutil.GigStub{})

	var out bytes.Buffer
	err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{yes: true})
	if err == nil || !strings.Contains(err.Error(), legacyPath) || !strings.Contains(err.Error(), "mixes") {
		t.Fatalf("error = %v, want the mixed file surfaced as a problem", err)
	}
	after, _ := os.ReadFile(legacyPath)
	if !bytes.Equal(before, after) {
		t.Errorf("the mixed file was modified:\nbefore: %q\nafter:  %q", before, after)
	}
	_, real := eventsInstallCalls(testutil.ReadGigCalls(t, log))
	if len(real) != 1 {
		t.Fatalf("real install calls = %d, want 1", len(real))
	}
	if clis := installCLIs(real[0]); strings.Join(clis, ",") != "agy,claude,codex,kimi,opencode" {
		t.Errorf("install --cli list = %v, want every fixture CLI but copilot", clis)
	}
	if !strings.Contains(out.String(), "remove the run-kit entries by hand") {
		t.Errorf("missing the hand-removal advice, got: %s", out.String())
	}
}

// A run-kit.json whose every handler is a complete historical wrapper stays
// wholly owned: the hand-over still deletes it after gig accepts Copilot.
func TestAgentSetupRemovesWhollyOwnedCopilotMarkerFile(t *testing.T) {
	home, _ := setupSandbox(t, &testutil.GigStub{})
	legacyPath := filepath.Join(home, ".copilot", "hooks", "run-kit.json")
	if err := os.MkdirAll(filepath.Dir(legacyPath), 0o755); err != nil {
		t.Fatal(err)
	}
	wrapper := legacyAgentStateHookCommand(testLauncherPath, "/opt/homebrew/bin/rk", "idle", "copilot")
	if err := writeSettings(legacyPath, map[string]any{"version": 1, "hooks": map[string]any{
		"agentStop": []any{
			map[string]any{"type": "command", "command": wrapper},
			map[string]any{"type": "command", "command": legacyAgentStateHookCommand(testLauncherPath, "/opt/homebrew/bin/rk", "active", "copilot")},
		},
	}}); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{yes: true}); err != nil {
		t.Fatalf("runAgentSetup: %v", err)
	}
	if _, err := os.Lstat(legacyPath); !os.IsNotExist(err) {
		t.Errorf("the wholly-owned file survived: %v", err)
	}
}

// A Kimi config with a complete run-kit block followed by an unterminated
// second one is a malformed marker sequence: Kimi is excluded from gig's --cli
// list, the file stays byte-identical, and the path is surfaced.
func TestAgentSetupKeepsKimiFileWithUnterminatedSecondBlock(t *testing.T) {
	home := isolatedHome(t)
	kimiPath := filepath.Join(home, ".kimi-code", "config.toml")
	if err := os.MkdirAll(filepath.Dir(kimiPath), 0o755); err != nil {
		t.Fatal(err)
	}
	before := "theme = \"dark\"\n" +
		kimiHooksBlockBegin + "\n[[hooks]]\n" + kimiHooksBlockEnd + "\n" +
		kimiHooksBlockBegin + "\n[[hooks]]\n"
	if err := os.WriteFile(kimiPath, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	_, log := testutil.GigOnPath(t, testutil.GigStub{})

	var out bytes.Buffer
	err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{yes: true})
	if err == nil || !strings.Contains(err.Error(), kimiPath) || !strings.Contains(err.Error(), "no end marker") {
		t.Fatalf("error = %v, want the malformed sequence surfaced", err)
	}
	after, _ := os.ReadFile(kimiPath)
	if string(after) != before {
		t.Errorf("the malformed file was modified:\nbefore: %q\nafter:  %q", before, after)
	}
	_, real := eventsInstallCalls(testutil.ReadGigCalls(t, log))
	if len(real) != 1 {
		t.Fatalf("real install calls = %d, want 1", len(real))
	}
	if clis := installCLIs(real[0]); strings.Join(clis, ",") != "agy,claude,codex,copilot,opencode" {
		t.Errorf("install --cli list = %v, want every fixture CLI but kimi", clis)
	}
}

// The launcher pointer outlives an uninstall that cannot prove gig's entries
// are gone: the installed line may still exec it.
func TestAgentSetupUninstallKeepsLauncherWhenHooksDeclined(t *testing.T) {
	home, _ := setupSandbox(t, &testutil.GigStub{})
	var out bytes.Buffer
	if err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{yes: true}); err != nil {
		t.Fatalf("install: %v", err)
	}
	launcher := selfpath.LauncherFor(home)
	if _, err := os.Lstat(launcher); err != nil {
		t.Fatalf("the install must leave the launcher: %v", err)
	}

	// Decline the hooks removal, accept every later removal including the
	// pointer's own prompt: the pointer must still stay.
	out.Reset()
	err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader("n\ny\ny\ny\ny\ny\ny\ny\n"), true, consent{stdinIsTTY: true})
	if err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if _, statErr := os.Lstat(launcher); statErr != nil {
		t.Errorf("the launcher was removed while gig's entries remain: %v", statErr)
	}
	if !strings.Contains(out.String(), "keeping the pointer") {
		t.Errorf("missing the keep note, got: %s", out.String())
	}
}

// A gig rm that fails on the real call leaves the entries in place, so the
// launcher stays too.
func TestAgentSetupUninstallKeepsLauncherWhenGigRmFails(t *testing.T) {
	home := isolatedHome(t)
	launcher := selfpath.LauncherFor(home)
	if err := os.MkdirAll(filepath.Dir(launcher), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/usr/bin/rk", launcher); err != nil {
		t.Fatal(err)
	}
	scriptedEventsGig(t, scriptedEvents{
		rmDry: testutil.GigResult(map[string]any{"by": "hexokit", "dry_run": true, "clis": []map[string]any{
			{"cli": "claude", "action": "would-remove", "removed": 1},
		}}),
		rmReal: testutil.GigResult(map[string]any{"by": "hexokit", "clis": []map[string]any{
			{"cli": "claude", "action": "failed", "error": "events rm lock unavailable"},
		}}),
		rmExit: 1,
	})

	var out bytes.Buffer
	err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), true, consent{yes: true})
	if err == nil || !strings.Contains(err.Error(), "events rm lock unavailable") {
		t.Fatalf("error = %v, want the rm failure reported", err)
	}
	if _, statErr := os.Lstat(launcher); statErr != nil {
		t.Errorf("the launcher was removed although gig could not remove the entries: %v", statErr)
	}
	if !strings.Contains(out.String(), "keeping the pointer") {
		t.Errorf("missing the keep note, got: %s", out.String())
	}
}

// An uninstall whose gig half is unavailable (missing gig, failed preview)
// cannot prove the entries are gone: the legacy removal still runs and the
// launcher stays.
func TestAgentSetupUninstallKeepsLauncherWhenGigCannotRemove(t *testing.T) {
	refusal := `{"schema":1,"error":{"message":"cannot read the events record"}}`
	home, _ := setupSandbox(t, &testutil.GigStub{EventsRemove: refusal, EventsRemoveExit: 1})
	launcher := selfpath.LauncherFor(home)
	if err := os.MkdirAll(filepath.Dir(launcher), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/usr/bin/rk", launcher); err != nil {
		t.Fatal(err)
	}
	claudePath := filepath.Join(home, ".claude", "settings.json")
	if err := writeSettings(claudePath, map[string]any{"hooks": map[string]any{"Stop": []any{gen2RkEntry("idle")}}}); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), true, consent{yes: true})
	if err == nil || !strings.Contains(err.Error(), "cannot read the events record") {
		t.Fatalf("error = %v, want gig's preview refusal returned", err)
	}
	if got := legacyCount(t, claudePath); got != 0 {
		t.Errorf("legacy entries = %d, want the consented removal applied", got)
	}
	if _, statErr := os.Lstat(launcher); statErr != nil {
		t.Errorf("the launcher was removed although gig could not confirm the entries are gone: %v", statErr)
	}
	if !strings.Contains(out.String(), "keeping the pointer") {
		t.Errorf("missing the keep note, got: %s", out.String())
	}
}

// A clean uninstall (gig removed every entry, no record left) still takes the
// launcher pointer off.
func TestAgentSetupUninstallRemovesLauncherWhenEntriesAreGone(t *testing.T) {
	home, _ := setupSandbox(t, &testutil.GigStub{})
	var out bytes.Buffer
	if err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{yes: true}); err != nil {
		t.Fatalf("install: %v", err)
	}
	launcher := selfpath.LauncherFor(home)
	if _, err := os.Lstat(launcher); err != nil {
		t.Fatalf("the install must leave the launcher: %v", err)
	}

	out.Reset()
	if err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), true, consent{yes: true}); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if _, err := os.Lstat(launcher); !os.IsNotExist(err) {
		t.Errorf("the launcher survived a clean uninstall: %v", err)
	}
	if strings.Contains(out.String(), "keeping the pointer") {
		t.Errorf("a clean uninstall must not keep the pointer, got: %s", out.String())
	}
}

// A refresh whose seed write cannot land (a directory occupies gig-facts.json)
// is a failure of the run, not a silent unusable cache.
func TestAgentSetupReportsUnwritableFactsCache(t *testing.T) {
	origLoad, origCache, origCurrent := gigFactsLoadFn, gigFactsCacheFn, gigFactsCurrentCacheFn
	gigFactsLoadFn = gigfacts.Load
	gigFactsCacheFn = gigfacts.ReadCache
	gigFactsCurrentCacheFn = gigfacts.LoadCache
	t.Cleanup(func() { gigFactsLoadFn, gigFactsCacheFn, gigFactsCurrentCacheFn = origLoad, origCache, origCurrent })

	t.Setenv("XDG_STATE_HOME", t.TempDir())
	setupSandbox(t, &testutil.GigStub{})
	cachePath, err := gigfacts.CachePath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cachePath, 0o755); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	err = runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{yes: true})
	if err == nil || !strings.Contains(err.Error(), "gig facts cache") {
		t.Fatalf("error = %v, want the unwritable cache surfaced", err)
	}
	if !strings.Contains(err.Error(), cachePath) {
		t.Errorf("error %q must name the cache path %q", err.Error(), cachePath)
	}
}

// When gig's removal preview is unavailable, the returned error joins the
// legacy scan problems it already collected — an unterminated Kimi block must
// reach stderr alongside gig's own reason.
func TestAgentSetupUninstallRMPreviewFailureJoinsScanProblems(t *testing.T) {
	refusal := `{"schema":1,"error":{"message":"cannot read the events record"}}`
	home, _ := setupSandbox(t, &testutil.GigStub{EventsRemove: refusal, EventsRemoveExit: 1})
	kimiPath := filepath.Join(home, ".kimi-code", "config.toml")
	if err := os.MkdirAll(filepath.Dir(kimiPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kimiPath, []byte("theme = \"dark\"\n"+kimiHooksBlockBegin+"\n[[hooks]]\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), true, consent{yes: true})
	if err == nil {
		t.Fatal("the run must fail")
	}
	for _, want := range []string{"cannot read the events record", kimiPath, "no end marker"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q missing %q", err.Error(), want)
		}
	}
}

// A non-TTY refusal guarantees no file is written — the seed cache included.
func TestAgentSetupNonTTYRefusalWritesNoCache(t *testing.T) {
	orig := gigFactsLoadFn
	gigFactsLoadFn = gigfacts.Load
	t.Cleanup(func() { gigFactsLoadFn = orig })
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	setupSandbox(t, &testutil.GigStub{})

	var out bytes.Buffer
	err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{})
	if err != errNonInteractiveConsent {
		t.Fatalf("error = %v, want errNonInteractiveConsent", err)
	}
	if _, cacheErr := gigfacts.ReadCache(); cacheErr == nil {
		t.Error("a refused run wrote the facts cache")
	}
}
