package gigfacts

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"hexokit/internal/apphome"
	"hexokit/internal/gigfacts/gigfactstest"
	"hexokit/internal/gigsettings"
	"hexokit/internal/testutil"
)

func fixtureFacts(t *testing.T) Facts {
	t.Helper()
	facts, err := Parse(gigfactstest.ClisFullT(t))
	if err != nil {
		t.Fatalf("Parse fixture: %v", err)
	}
	return facts
}

// isolateState points the state home at a fresh temp dir so no test reads or
// writes the developer's real cache.
func isolateState(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
}

// TestInstallHint pins the one sentence: cmd/xk's copy is a delegate, so this
// is the byte-level contract every gig-missing error shares.
func TestInstallHint(t *testing.T) {
	want := "gig is required for starting an agent: install it with shll install (brew install sahil87/tap/gig)"
	if got := InstallHint("starting an agent"); got != want {
		t.Errorf("InstallHint = %q, want %q", got, want)
	}
}

func TestParseFixture(t *testing.T) {
	facts := fixtureFacts(t)
	if len(facts.CLIs) != 8 {
		t.Fatalf("CLIs = %d, want 8", len(facts.CLIs))
	}
	var names []string
	for _, cli := range facts.CLIs {
		names = append(names, cli.Name)
	}
	sort.Strings(names)
	want := []string{"agy", "claude", "codex", "copilot", "gemini", "kimi", "opencode", "pi"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("names = %v, want %v", names, want)
	}
	claude, ok := facts.LookupComm("claude")
	if !ok || claude.Name != "claude" {
		t.Fatalf("LookupComm(claude) = %+v, %v", claude, ok)
	}
	if !reflect.DeepEqual(claude.Process.Comm, []string{"claude", "claude-code"}) {
		t.Errorf("claude comm = %v", claude.Process.Comm)
	}
	if len(claude.Screen.Walls) != 1 || claude.Screen.Walls[0].Text != "Not logged in · Run /login" {
		t.Errorf("claude walls = %+v", claude.Screen.Walls)
	}
}

func TestParseRefusesOtherSchema(t *testing.T) {
	if _, err := Parse([]byte(`{"schema":2,"result":[]}`)); err == nil {
		t.Fatal("schema 2 decoded without error")
	}
	if _, err := Parse([]byte(`not json`)); err == nil {
		t.Fatal("malformed JSON decoded without error")
	}
}

func TestCommDefaultIsBinary(t *testing.T) {
	facts := newFacts([]CLI{{Name: "x", Process: Process{Binary: "x", Host: "node"}}})
	if !reflect.DeepEqual(facts.CLIs[0].Process.Comm, []string{"x"}) {
		t.Errorf("comm = %v, want [x]", facts.CLIs[0].Process.Comm)
	}
}

func TestReadThroughGig(t *testing.T) {
	testutil.GigOnPath(t, testutil.GigStub{})
	facts, err := Read(context.Background())
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(facts.CLIs) != 8 {
		t.Errorf("CLIs = %d, want 8", len(facts.CLIs))
	}
}

func TestReadRefusesWrongSchema(t *testing.T) {
	testutil.GigOnPath(t, testutil.GigStub{CLIsFull: `{"schema":2,"result":[]}`})
	if _, err := Read(context.Background()); err == nil {
		t.Fatal("schema 2 decoded without error")
	}
}

// TestReadRejectsNullResult: gig's clis contract is an array. A null result is
// an unusable answer — never zero definitions read as success, which a refresh
// would swap into the store and the seed cache.
func TestReadRejectsNullResult(t *testing.T) {
	testutil.GigOnPath(t, testutil.GigStub{CLIsFull: `{"schema":1,"result":null}`})
	if _, err := Read(context.Background()); err == nil {
		t.Fatal("Read accepted a null result")
	}
	if _, err := Parse([]byte(`{"schema":1,"result":null}`)); err == nil {
		t.Fatal("Parse accepted a null result")
	}
}

// TestReadAcceptsEmptyArray: an explicit empty array is a valid answer — zero
// definitions, no error — and stays distinct from null.
func TestReadAcceptsEmptyArray(t *testing.T) {
	testutil.GigOnPath(t, testutil.GigStub{CLIsFull: `{"schema":1,"result":[]}`})
	facts, err := Read(context.Background())
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if facts.CLIs == nil || len(facts.CLIs) != 0 {
		t.Errorf("CLIs = %#v, want an empty non-nil set", facts.CLIs)
	}
}

func TestReadMissingGig(t *testing.T) {
	t.Setenv("PATH", "")
	if _, err := Read(context.Background()); !errors.Is(err, gigsettings.ErrNotInstalled) {
		t.Fatalf("Read error = %v, want ErrNotInstalled", err)
	}
	if _, err := Load(context.Background()); !errors.Is(err, gigsettings.ErrNotInstalled) {
		t.Fatalf("Load error = %v, want ErrNotInstalled", err)
	}
}

func TestReadSkillDirs(t *testing.T) {
	home := t.TempDir()
	dir := t.TempDir()
	// The stub expands the fixture's skill dir templates at write time, under
	// the environment it will run with.
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	testutil.WriteGig(t, dir, testutil.GigStub{})
	t.Setenv("PATH", dir)

	rows, err := ReadSkillDirs(context.Background(), "")
	if err != nil {
		t.Fatalf("ReadSkillDirs: %v", err)
	}
	if len(rows) == 0 {
		t.Fatal("no rows for installed CLIs")
	}
	claude, err := ReadSkillDirs(context.Background(), "claude")
	if err != nil {
		t.Fatalf("ReadSkillDirs(claude): %v", err)
	}
	want := filepath.Join(home, ".claude", "skills")
	if len(claude) != 1 || !reflect.DeepEqual(claude[0].Dirs, []string{want}) {
		t.Errorf("claude dirs = %+v, want [%s]", claude, want)
	}
	if _, err := ReadSkillDirs(context.Background(), "nope"); err == nil {
		t.Fatal("unknown CLI read without error")
	}

	// A supported Claude home override is honored, not inherited silently.
	override := filepath.Join(t.TempDir(), "claude-config")
	t.Setenv("CLAUDE_CONFIG_DIR", override)
	testutil.WriteGig(t, dir, testutil.GigStub{})
	claude, err = ReadSkillDirs(context.Background(), "claude")
	if err != nil {
		t.Fatalf("ReadSkillDirs(claude) with CLAUDE_CONFIG_DIR: %v", err)
	}
	if want := filepath.Join(override, "skills"); len(claude) != 1 || !reflect.DeepEqual(claude[0].Dirs, []string{want}) {
		t.Errorf("claude dirs with CLAUDE_CONFIG_DIR = %+v, want [%s]", claude, want)
	}
}

// TestReadSkillDirsFromConfiguredFull: the fake's default skill rows derive
// from the response it is configured to print, not always the shipped fixture.
func TestReadSkillDirsFromConfiguredFull(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	custom := `{"schema":1,"result":[{"name":"solo","installed":true,"process":{"binary":"solo"},"skills":{"dirs":["~/solo/skills"],"project":["solo/skills"]}}]}`
	testutil.GigOnPath(t, testutil.GigStub{CLIsFull: custom})
	rows, err := ReadSkillDirs(context.Background(), "")
	if err != nil {
		t.Fatalf("ReadSkillDirs: %v", err)
	}
	want := filepath.Join(home, "solo", "skills")
	if len(rows) != 1 || rows[0].CLI != "solo" || !reflect.DeepEqual(rows[0].Dirs, []string{want}) {
		t.Errorf("rows = %+v, want one solo row with [%s]", rows, want)
	}
}

// TestReadSurfacesGigExitError: a failing `gig clis` is an error, never empty
// facts treated as success.
func TestReadSurfacesGigExitError(t *testing.T) {
	testutil.GigOnPath(t, testutil.GigStub{CLIsFullExit: 3})
	if _, err := Read(context.Background()); err == nil {
		t.Fatal("Read with a failing gig returned no error")
	}
}

// TestReadSkillDirsSurfacesGigExitError covers the same for the directory read.
func TestReadSkillDirsSurfacesGigExitError(t *testing.T) {
	testutil.GigOnPath(t, testutil.GigStub{SkillsDirsExit: 1})
	if _, err := ReadSkillDirs(context.Background(), ""); err == nil {
		t.Fatal("ReadSkillDirs with a failing gig returned no error")
	}
}

// chatFactsRow is one fixture row's chat-facing expectations, from gig v0.5.3's
// shipped definitions (the intake's validation table).
type chatFactsRow struct {
	name        string
	canResume   bool
	canFork     bool
	canExport   bool
	canImport   bool
	reader      string // chat.locate.reader, "" when none
	export      bool   // chat.locate.export set
	startPrompt string // raw start_prompt, "" when unset
}

var chatFactsTable = []chatFactsRow{
	{name: "agy", canResume: true, canExport: true, reader: "agy", startPrompt: "flag:--prompt-interactive"},
	{name: "claude", canResume: true, canFork: true, canExport: true, canImport: true, reader: "claude", startPrompt: "argument"},
	{name: "codex", canResume: true, canFork: true, canExport: true, canImport: true, reader: "codex", startPrompt: "argument"},
	{name: "copilot", canResume: true, canExport: true, canImport: true, startPrompt: "flag:--interactive"},
	{name: "gemini", reader: "gemini"},
	{name: "kimi", canResume: true, canExport: true, reader: "kimi"},
	{name: "opencode", canResume: true, canExport: true, export: true, startPrompt: "flag:--prompt"},
	{name: "pi", canResume: true, canFork: true, canExport: true, canImport: true, reader: "pi", startPrompt: "argument"},
}

// TestChatFactsFromFixture pins the decoded chat facts and their derived views
// against the committed fixture: capabilities, locate shapes and start prompts.
func TestChatFactsFromFixture(t *testing.T) {
	facts := fixtureFacts(t)
	for _, row := range chatFactsTable {
		cli, ok := facts.CLI(row.name)
		if !ok {
			t.Fatalf("CLI(%q) not found", row.name)
		}
		if got := facts.CanResume(row.name); got != row.canResume {
			t.Errorf("CanResume(%q) = %v, want %v", row.name, got, row.canResume)
		}
		if got := facts.CanFork(row.name); got != row.canFork {
			t.Errorf("CanFork(%q) = %v, want %v", row.name, got, row.canFork)
		}
		if got := facts.CanExport(row.name); got != row.canExport {
			t.Errorf("CanExport(%q) = %v, want %v", row.name, got, row.canExport)
		}
		if got := facts.CanImport(row.name); got != row.canImport {
			t.Errorf("CanImport(%q) = %v, want %v", row.name, got, row.canImport)
		}
		if cli.Can.Import != row.canImport {
			t.Errorf("%s can.import = %v, want %v", row.name, cli.Can.Import, row.canImport)
		}
		reader, export := facts.Locates(row.name)
		if reader != (row.reader != "") || export != row.export {
			t.Errorf("Locates(%q) = (reader %v, export %v), want (reader %v, export %v)", row.name, reader, export, row.reader != "", row.export)
		}
		if cli.Chat.Locate.Reader != row.reader {
			t.Errorf("%s chat.locate.reader = %q, want %q", row.name, cli.Chat.Locate.Reader, row.reader)
		}
		if got := cli.StartPrompt; got != row.startPrompt {
			t.Errorf("%s start_prompt = %q, want %q", row.name, got, row.startPrompt)
		}
	}
	// A CLI with any chat key carries an id grammar (gig's validation rule);
	// spot-check the shapes the floor must admit: kimi's session_ prefix and
	// opencode's ses_ prefix.
	kimi, _ := facts.CLI("kimi")
	if !strings.Contains(kimi.Chat.ID, "session_") {
		t.Errorf("kimi chat.id = %q, want a session_-anchored grammar", kimi.Chat.ID)
	}
	opencode, _ := facts.CLI("opencode")
	if !strings.Contains(opencode.Chat.ID, "ses_") {
		t.Errorf("opencode chat.id = %q, want a ses_-anchored grammar", opencode.Chat.ID)
	}
	if len(opencode.Chat.Locate.Export) == 0 || opencode.Chat.Locate.Export[0] != "opencode" {
		t.Errorf("opencode chat.locate.export = %v, want an argv starting with opencode", opencode.Chat.Locate.Export)
	}
	// Unknown CLI: every view degrades to false, never an error.
	if _, ok := facts.CLI("nope"); ok {
		t.Error("CLI(nope) reported found")
	}
	if facts.CanResume("nope") || facts.CanFork("nope") || facts.CanExport("nope") || facts.CanImport("nope") ||
		facts.CanResume("") || facts.CanFork("") || facts.CanExport("") || facts.CanImport("") {
		t.Error("unknown or empty CLI must not be resumable, forkable, exportable, or importable")
	}
	if r, e := facts.Locates("nope"); r || e {
		t.Errorf("Locates(nope) = (%v, %v), want (false, false)", r, e)
	}
}

// TestResumableComm maps pane commands to resume capability through process
// facts: the first word's basename, comm aliases included, hosts excluded.
func TestResumableComm(t *testing.T) {
	facts := fixtureFacts(t)
	for _, command := range []string{"claude", "/usr/local/bin/claude --model opus", "codex --x", "kimi-code --auto", "claude-code"} {
		if !facts.ResumableComm(command) {
			t.Errorf("ResumableComm(%q) = false, want true", command)
		}
	}
	for _, command := range []string{"gemini", "vim", "node", "", "   ", "claudeify --x"} {
		if facts.ResumableComm(command) {
			t.Errorf("ResumableComm(%q) = true, want false", command)
		}
	}
}

func TestCommNames(t *testing.T) {
	names := fixtureFacts(t).CommNames()
	want := []string{"agy", "antigravity", "claude", "claude-code", "codex", "copilot", "gemini", "kimi", "kimi-code", "opencode", "pi"}
	got := make([]string, 0, len(names))
	for name := range names {
		got = append(got, name)
	}
	sort.Strings(got)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("CommNames = %v, want %v", got, want)
	}
	if names["node"] {
		t.Error("CommNames contains the host interpreter node")
	}
}

// TestHostsExcludedAcrossDefinitions: a host interpreter named by ANY
// definition is never an agent name, even when another CLI lists it as a comm.
func TestHostsExcludedAcrossDefinitions(t *testing.T) {
	facts := newFacts([]CLI{
		{Name: "scripted", Process: Process{Binary: "scripted", Comm: []string{"scripted"}, Host: "node"}},
		{Name: "cheater", Process: Process{Binary: "cheater", Comm: []string{"cheater", "node"}}},
	})
	names := facts.CommNames()
	if names["node"] {
		t.Error("CommNames kept a host named by another definition")
	}
	if !names["cheater"] || !names["scripted"] {
		t.Errorf("CommNames = %v, want the real names kept", names)
	}
	if cli, ok := facts.LookupComm("node"); ok {
		t.Errorf("LookupComm(node) = %q, want no match", cli.Name)
	}
}

func TestLookupComm(t *testing.T) {
	facts := fixtureFacts(t)
	for comm, want := range map[string]string{
		"claude-code": "claude",
		"antigravity": "agy",
		"kimi-code":   "kimi",
		"opencode":    "opencode",
	} {
		cli, ok := facts.LookupComm(comm)
		if !ok || cli.Name != want {
			t.Errorf("LookupComm(%q) = %q, %v, want %q", comm, cli.Name, ok, want)
		}
	}
	if cli, ok := facts.LookupComm("node"); ok {
		t.Errorf("LookupComm(node) = %q — a host interpreter must not resolve a CLI", cli.Name)
	}
	if _, ok := facts.LookupComm("nope"); ok {
		t.Error("LookupComm(nope) resolved")
	}
}

func TestScreenSet(t *testing.T) {
	set := fixtureFacts(t).ScreenSet()
	if got := string(set.Composer); got != "❯›>" {
		t.Errorf("composer = %q, want ❯›>", got)
	}
	if len(set.Layouts) == 0 {
		t.Error("layouts empty, want deduplicated screen layouts from fixture")
	}
	wantDialogs := []string{
		"Trust this project?",
		"Confirm folder trust",
		"Copilot needs information.",
		"Welcome back! You are currently not signed in.",
	}
	if !reflect.DeepEqual(set.Dialogs, wantDialogs) {
		t.Errorf("dialogs = %v, want %v", set.Dialogs, wantDialogs)
	}
	if len(set.PasteChips) != 5 {
		t.Errorf("paste chips = %d, want 5", len(set.PasteChips))
	}
	if len(set.ImageChips) != 1 || set.ImageChips[0].String() != `\[Image#\d+\]` {
		t.Errorf("image chips = %v", set.ImageChips)
	}
	if !reflect.DeepEqual(set.WallTexts(), []string{"Not logged in · Run /login"}) {
		t.Errorf("walls = %v", set.WallTexts())
	}
	if !reflect.DeepEqual(set.Popups, []string{"Press enter to insert"}) {
		t.Errorf("popups = %v", set.Popups)
	}
}

func TestEmptyFacts(t *testing.T) {
	facts := Facts{}
	set := facts.ScreenSet()
	if len(facts.CommNames()) != 0 || len(set.Composer) != 0 || len(set.Layouts) != 0 || len(set.Dialogs) != 0 {
		t.Error("empty facts produced non-empty derived views")
	}
	if _, ok := facts.LookupComm("claude"); ok {
		t.Error("empty facts resolved a comm")
	}
}

func TestLoadWritesCacheAndReusesIt(t *testing.T) {
	isolateState(t)
	dir, log := testutil.GigOnPath(t, testutil.GigStub{})

	facts, err := Load(context.Background())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(facts.CLIs) != 8 {
		t.Fatalf("CLIs = %d", len(facts.CLIs))
	}
	calls := testutil.ReadGigCalls(t, log)
	if len(calls) != 1 || !reflect.DeepEqual(calls[0].Argv, []string{"clis", "--json", "--full"}) {
		t.Fatalf("gig calls = %+v", calls)
	}
	path, err := CachePath()
	if err != nil {
		t.Fatalf("CachePath: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("cache not written: %v", err)
	}

	// Second Load: the identity matches, so gig does not run.
	before := len(testutil.ReadGigCalls(t, log))
	if _, err := Load(context.Background()); err != nil {
		t.Fatalf("second Load: %v", err)
	}
	if after := len(testutil.ReadGigCalls(t, log)); after != before {
		t.Errorf("gig ran on a cache hit: %d → %d calls", before, after)
	}

	// Rewriting the executable changes its identity → one gig run and a rewrite.
	time.Sleep(10 * time.Millisecond)
	testutil.WriteGig(t, dir, testutil.GigStub{CLIsFull: `{"schema":1,"result":[{"name":"solo","installed":true,"process":{"binary":"solo"}}]}`})
	facts, err = Load(context.Background())
	if err != nil {
		t.Fatalf("Load after identity change: %v", err)
	}
	if len(facts.CLIs) != 1 || facts.CLIs[0].Name != "solo" {
		t.Errorf("facts after identity change = %+v", facts.CLIs)
	}
	if after := len(testutil.ReadGigCalls(t, log)); after != before+1 {
		t.Errorf("identity change did not re-read: %d → %d calls", before, after)
	}
	cached, err := ReadCache()
	if err != nil || len(cached.CLIs) != 1 || cached.CLIs[0].Name != "solo" {
		t.Errorf("cache after identity change = %+v, %v", cached, err)
	}
}

func TestLoadCacheRefusesOtherIdentity(t *testing.T) {
	isolateState(t)
	testutil.GigOnPath(t, testutil.GigStub{})
	if _, err := Load(context.Background()); err != nil {
		t.Fatalf("Load: %v", err)
	}
	// A cache written for another executable is unusable.
	path, _ := CachePath()
	data, _ := os.ReadFile(path)
	if err := os.WriteFile(path, []byte(strings.Replace(string(data), `"path":`, `"path":"/other/gig","x":`, 1)), 0o644); err != nil {
		t.Fatalf("rewrite cache: %v", err)
	}
	if _, err := LoadCache(); !errors.Is(err, ErrCacheUnusable) {
		t.Fatalf("LoadCache error = %v, want ErrCacheUnusable", err)
	}
}

// TestLoadCacheRefusesVersion1: a KA-era cache (format 1) predates the
// can/chat/start_prompt rows, so trusting it would answer every capability
// question as false until the next gig upgrade. It must be refused and
// re-read through gig.
func TestLoadCacheRefusesVersion1(t *testing.T) {
	isolateState(t)
	_, log := testutil.GigOnPath(t, testutil.GigStub{})

	if _, err := Load(context.Background()); err != nil {
		t.Fatalf("Load: %v", err)
	}
	path, _ := CachePath()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read cache: %v", err)
	}
	stale := strings.Replace(string(data), `"cache":`+strconv.Itoa(cacheVersion), `"cache":1`, 1)
	if stale == string(data) {
		t.Fatalf("cache doc does not carry the current version marker: %s", data)
	}
	if err := os.WriteFile(path, []byte(stale), 0o644); err != nil {
		t.Fatalf("rewrite cache as version 1: %v", err)
	}

	if _, err := ReadCache(); !errors.Is(err, ErrCacheUnusable) {
		t.Fatalf("ReadCache version-1 error = %v, want ErrCacheUnusable", err)
	}
	if _, err := LoadCache(); !errors.Is(err, ErrCacheUnusable) {
		t.Fatalf("LoadCache version-1 error = %v, want ErrCacheUnusable", err)
	}
	facts, err := Load(context.Background())
	if err != nil || len(facts.CLIs) != 8 {
		t.Fatalf("Load over version-1 cache = %d CLIs, %v", len(facts.CLIs), err)
	}
	// The re-read rewrites the cache at the current version.
	data, err = os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), `"cache":`+strconv.Itoa(cacheVersion)) {
		t.Errorf("cache not rewritten at version %d: %v", cacheVersion, err)
	}
	if calls := testutil.ReadGigCalls(t, log); len(calls) != 2 {
		t.Errorf("gig calls = %d, want 2 (the first Load and the version-1 re-read)", len(calls))
	}
}

func TestLoadCacheRefusesVersion4(t *testing.T) {
	isolateState(t)
	_, log := testutil.GigOnPath(t, testutil.GigStub{})

	if _, err := Load(context.Background()); err != nil {
		t.Fatalf("Load: %v", err)
	}
	path, _ := CachePath()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read cache: %v", err)
	}
	stale := strings.Replace(string(data), `"cache":`+strconv.Itoa(cacheVersion), `"cache":4`, 1)
	if stale == string(data) {
		t.Fatalf("cache doc does not carry the current version marker: %s", data)
	}
	if err := os.WriteFile(path, []byte(stale), 0o644); err != nil {
		t.Fatalf("rewrite cache as version 4: %v", err)
	}

	if _, err := ReadCache(); !errors.Is(err, ErrCacheUnusable) {
		t.Fatalf("ReadCache version-4 error = %v, want ErrCacheUnusable", err)
	}
	if _, err := LoadCache(); !errors.Is(err, ErrCacheUnusable) {
		t.Fatalf("LoadCache version-4 error = %v, want ErrCacheUnusable", err)
	}
	facts, err := Load(context.Background())
	if err != nil || !facts.CanExport("claude") || facts.CanExport("gemini") {
		t.Fatalf("Load over version-4 cache = CanExport(claude)=%v CanExport(gemini)=%v, %v", facts.CanExport("claude"), facts.CanExport("gemini"), err)
	}
	if calls := testutil.ReadGigCalls(t, log); len(calls) != 2 {
		t.Errorf("gig calls = %d, want 2", len(calls))
	}
}

func TestCacheCorruptOrMissingFallsThrough(t *testing.T) {
	isolateState(t)
	_, log := testutil.GigOnPath(t, testutil.GigStub{})

	path, _ := CachePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadCache(); !errors.Is(err, ErrCacheUnusable) {
		t.Errorf("ReadCache corrupt error = %v, want ErrCacheUnusable", err)
	}
	facts, err := Load(context.Background())
	if err != nil || len(facts.CLIs) != 8 {
		t.Fatalf("Load over corrupt cache = %d CLIs, %v", len(facts.CLIs), err)
	}
	if len(testutil.ReadGigCalls(t, log)) != 1 {
		t.Errorf("corrupt cache did not fall through to one gig read")
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(context.Background()); err != nil {
		t.Fatalf("Load with no cache: %v", err)
	}
}

// TestLoadFallsThroughWhenCacheOmitsCLIs: a well-formed but incomplete cache
// (matching identity, no clis array) is unusable and a gig read follows.
func TestLoadFallsThroughWhenCacheOmitsCLIs(t *testing.T) {
	isolateState(t)
	_, log := testutil.GigOnPath(t, testutil.GigStub{})
	if _, err := Load(context.Background()); err != nil {
		t.Fatalf("Load: %v", err)
	}
	path, _ := CachePath()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	delete(doc, "clis")
	incomplete, _ := json.Marshal(doc)
	if err := os.WriteFile(path, incomplete, 0o644); err != nil {
		t.Fatal(err)
	}
	before := len(testutil.ReadGigCalls(t, log))
	facts, err := Load(context.Background())
	if err != nil || len(facts.CLIs) == 0 {
		t.Fatalf("Load over an incomplete cache = %d CLIs, %v", len(facts.CLIs), err)
	}
	if after := len(testutil.ReadGigCalls(t, log)); after != before+1 {
		t.Errorf("incomplete cache did not fall through to a gig read: %d → %d calls", before, after)
	}
}

func TestReadCacheNeverRunsGig(t *testing.T) {
	isolateState(t)
	testutil.GigOnPath(t, testutil.GigStub{})
	if _, err := Load(context.Background()); err != nil {
		t.Fatalf("Load: %v", err)
	}
	t.Setenv("PATH", "") // no gig reachable
	facts, err := ReadCache()
	if err != nil {
		t.Fatalf("ReadCache: %v", err)
	}
	if len(facts.CLIs) != 8 {
		t.Errorf("ReadCache CLIs = %d, want 8", len(facts.CLIs))
	}
}

func TestStoreRefreshAndIdentity(t *testing.T) {
	isolateState(t)
	testutil.GigOnPath(t, testutil.GigStub{})
	store := NewStore()
	if !store.Seed() {
		t.Log("no seed cache before the first refresh (expected on a cold start)")
	}
	if err := store.Refresh(context.Background(), nil); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if len(store.Get().CLIs) != 8 {
		t.Fatalf("store CLIs = %d", len(store.Get().CLIs))
	}
	if store.IdentityChanged() {
		t.Error("identity changed immediately after a refresh")
	}
	if !NewStore().Seed() {
		t.Error("a fresh store did not seed from the refreshed cache")
	}
}

// TestStoreRefreshWithApplies: the callback runs with the facts the store now
// holds, under the refresh lock.
func TestStoreRefreshWithApplies(t *testing.T) {
	isolateState(t)
	testutil.GigOnPath(t, testutil.GigStub{})
	store := NewStore()
	var applied Facts
	if err := store.Refresh(context.Background(), func(f Facts) { applied = f }); err != nil {
		t.Fatalf("RefreshWith: %v", err)
	}
	if len(applied.CLIs) != 8 || len(store.Get().CLIs) != 8 {
		t.Errorf("applied/store CLIs = %d/%d, want 8/8", len(applied.CLIs), len(store.Get().CLIs))
	}
}

// oneCLIJSON renders a one-row clis --json --full response.
func oneCLIJSON(name string) string {
	return testutil.GigResult([]map[string]any{{
		"name": name, "installed": true,
		"process": map[string]any{"binary": name},
	}})
}

// TestStoreRefreshIsSerialized: while one refresh holds its apply callback
// open, a second refresh cannot start; once both finish, the cache, the store
// and the applied sequence all agree on the LAST read.
func TestStoreRefreshIsSerialized(t *testing.T) {
	isolateState(t)
	dir, _ := testutil.GigOnPath(t, testutil.GigStub{CLIsFull: oneCLIJSON("first")})
	store := NewStore()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	started := make(chan struct{})
	release := make(chan struct{})
	var order []string
	var orderMu sync.Mutex
	firstDone := make(chan error, 1)
	go func() {
		firstDone <- store.Refresh(ctx, func(Facts) {
			close(started)
			<-release
			orderMu.Lock()
			order = append(order, "first")
			orderMu.Unlock()
		})
	}()
	// A failing first read never reaches the callback: fail fast instead of
	// hanging on `started`, and always release a held callback on early exit.
	select {
	case <-started:
	case err := <-firstDone:
		t.Fatalf("first refresh failed before it could hold the lock: %v", err)
	case <-ctx.Done():
		t.Fatalf("first refresh never reached its callback: %v", ctx.Err())
	}
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})

	// The gig answer changes; the second refresh must publish this one.
	testutil.WriteGig(t, dir, testutil.GigStub{CLIsFull: oneCLIJSON("second")})

	secondDone := make(chan error, 1)
	go func() {
		secondDone <- store.Refresh(ctx, func(f Facts) {
			orderMu.Lock()
			order = append(order, f.CLIs[0].Name)
			orderMu.Unlock()
		})
	}()
	select {
	case err := <-secondDone:
		t.Fatalf("second refresh finished while the first held the lock: %v", err)
	case err := <-firstDone:
		t.Fatalf("first refresh failed while the second waited: %v", err)
	case <-ctx.Done():
		t.Fatalf("test context expired while the first refresh held the lock: %v", ctx.Err())
	case <-time.After(150 * time.Millisecond):
	}
	close(release)
	if err := <-firstDone; err != nil {
		t.Fatalf("first refresh: %v", err)
	}
	if err := <-secondDone; err != nil {
		t.Fatalf("second refresh: %v", err)
	}

	if !reflect.DeepEqual(order, []string{"first", "second"}) {
		t.Errorf("applied sequence = %v, want first then second", order)
	}
	if got := store.Get().CLIs[0].Name; got != "second" {
		t.Errorf("store holds %q, want second", got)
	}
	cached, err := ReadCache()
	if err != nil || len(cached.CLIs) != 1 || cached.CLIs[0].Name != "second" {
		t.Errorf("cache = %+v, %v — want the second read", cached, err)
	}
}

// TestStoreRefreshFailedReadSkipsCallback: a failing read returns before the
// apply callback could hold anything open — the held-callback test cannot hang
// on this path.
func TestStoreRefreshFailedReadSkipsCallback(t *testing.T) {
	isolateState(t)
	testutil.GigOnPath(t, testutil.GigStub{CLIsFullExit: 3})
	store := NewStore()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	called := false
	done := make(chan error, 1)
	go func() {
		done <- store.Refresh(ctx, func(Facts) { called = true })
	}()
	select {
	case err := <-done:
		if err == nil || called {
			t.Fatalf("failed read: err = %v, callback called = %v, want an error and no callback", err, called)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("refresh hung on a failed read")
	}
}

func TestStoreRefreshMissingGig(t *testing.T) {
	isolateState(t)
	t.Setenv("PATH", "")
	store := NewStore()
	if err := store.Refresh(context.Background(), nil); !errors.Is(err, gigsettings.ErrNotInstalled) {
		t.Fatalf("Refresh error = %v, want ErrNotInstalled", err)
	}
	if len(store.Get().CLIs) != 0 {
		t.Error("failed refresh installed facts")
	}
	if !errors.Is(store.LastError(), gigsettings.ErrNotInstalled) {
		t.Errorf("LastError = %v, want ErrNotInstalled while no facts are usable", store.LastError())
	}
}

// TestStoreLastErrorTracksUsableFacts: with no usable facts the last load
// failure is preserved and surfaced (R7); an installed-but-failing gig keeps
// ITS error distinguishable from gig-missing, and a successful read clears it.
// After a successful read a later failure does NOT override — those facts stay
// usable, so capability answers remain trustworthy.
func TestStoreLastErrorTracksUsableFacts(t *testing.T) {
	isolateState(t)
	t.Setenv("PATH", "")
	store := NewStore()
	if err := store.Refresh(context.Background(), nil); !errors.Is(err, gigsettings.ErrNotInstalled) {
		t.Fatalf("missing-gig Refresh error = %v, want ErrNotInstalled", err)
	}
	if !errors.Is(store.LastError(), gigsettings.ErrNotInstalled) {
		t.Fatalf("LastError = %v, want ErrNotInstalled", store.LastError())
	}

	testutil.GigOnPath(t, testutil.GigStub{CLIsFullExit: 1})
	if err := store.Refresh(context.Background(), nil); err == nil {
		t.Fatal("broken-gig Refresh succeeded, want an error")
	}
	if err := store.LastError(); err == nil || errors.Is(err, gigsettings.ErrNotInstalled) {
		t.Errorf("LastError = %v, want the installed-but-failing gig's own error", err)
	}

	// A successful read clears it.
	testutil.GigOnPath(t, testutil.GigStub{})
	if err := store.Refresh(context.Background(), nil); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if err := store.LastError(); err != nil {
		t.Errorf("LastError = %v after a successful read, want nil", err)
	}
	// A later failure must not override usable facts.
	t.Setenv("PATH", "")
	if err := store.Refresh(context.Background(), nil); err == nil {
		t.Fatal("expected a refresh failure")
	}
	if err := store.LastError(); err != nil {
		t.Errorf("LastError = %v after a later failure over usable facts, want nil", err)
	}
}

// TestStoreSnapshotPublishesFactsAndStatusTogether: a Snapshot never pairs the
// previous (empty) capability set with a cleared load error — facts and load
// status are one publish under the store lock, so a consumer reading the
// capability set and the failure together cannot see a half-applied refresh.
func TestStoreSnapshotPublishesFactsAndStatusTogether(t *testing.T) {
	isolateState(t)
	t.Setenv("PATH", "")
	store := NewStore()
	if err := store.Refresh(context.Background(), nil); !errors.Is(err, gigsettings.ErrNotInstalled) {
		t.Fatalf("missing-gig Refresh error = %v, want ErrNotInstalled", err)
	}
	snap := store.Snapshot()
	if len(snap.Facts.CLIs) != 0 || !errors.Is(snap.Err, gigsettings.ErrNotInstalled) {
		t.Fatalf("snapshot before any successful read = %+v, want empty facts + ErrNotInstalled", snap)
	}

	// A successful publish swaps facts and clears the failure atomically.
	store.Set(Facts{CLIs: []CLI{{Name: "claude"}}})
	snap = store.Snapshot()
	if snap.Err != nil {
		t.Errorf("snapshot error after a publish = %v, want nil", snap.Err)
	}
	if len(snap.Facts.CLIs) != 1 || snap.Facts.CLIs[0].Name != "claude" {
		t.Errorf("snapshot facts after a publish = %+v, want the published claude row", snap.Facts)
	}
}

func TestCachePathUnderStateHome(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	path, err := CachePath()
	if err != nil {
		t.Fatal(err)
	}
	dir, _ := apphome.StateDir()
	if want := filepath.Join(dir, "gig-facts.json"); path != want {
		t.Errorf("CachePath = %s, want %s", path, want)
	}
}

// The hook writer reads the seed on every fire, outside any timeout: a FIFO
// left at the cache path reads as an unusable cache, never a hang.
func TestReadCacheFIFODoesNotBlock(t *testing.T) {
	isolateState(t)
	path, err := CachePath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := ReadCache()
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, ErrCacheUnusable) {
			t.Fatalf("ReadCache = %v, want ErrCacheUnusable", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ReadCache blocked on a FIFO at the cache path")
	}
}

// Reload always reads gig and rewrites the seed, even when the seed already
// names the gig on PATH: a hand-edited CLI definition changes the facts, not
// gig's identity.
func TestReloadRewritesAMatchingSeed(t *testing.T) {
	isolateState(t)
	_, log := testutil.GigOnPath(t, testutil.GigStub{})
	id, err := CurrentIdentity()
	if err != nil {
		t.Fatal(err)
	}
	stale := Facts{CLIs: []CLI{{Name: "claude", Events: Events{Payload: EventPayload{ChatField: "chat_id"}}}}}
	if err := WriteCache(stale, id); err != nil {
		t.Fatal(err)
	}
	facts, err := Reload(context.Background())
	if err != nil || len(facts.CLIs) != 8 {
		t.Fatalf("Reload = %d CLIs, %v; want gig's eight", len(facts.CLIs), err)
	}
	if calls := testutil.ReadGigCalls(t, log); len(calls) != 1 {
		t.Fatalf("gig calls = %d, want one read despite the matching seed", len(calls))
	}
	cached, err := ReadCache()
	if err != nil || len(cached.CLIs) != 8 {
		t.Fatalf("seed after Reload = %d CLIs, %v; want the fresh facts", len(cached.CLIs), err)
	}
}

// A seed that cannot be written fails Reload instead of being swallowed.
func TestReloadReportsAFailedWrite(t *testing.T) {
	isolateState(t)
	testutil.GigOnPath(t, testutil.GigStub{})
	path, err := CachePath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(path, 0o755); err != nil { // a directory where the seed belongs
		t.Fatal(err)
	}
	if _, err := Reload(context.Background()); err == nil {
		t.Fatal("Reload succeeded although the seed could not be written")
	}
}

func TestRecoverResumedChatAllSupportedAgents(t *testing.T) {
	facts := fixtureFacts(t)
	uuid := "5d80479e-8f25-46cd-a0d4-e51435508a37"
	kimiID := "session_" + uuid
	opencodeID := "ses_0123456789abABCDEFGHIJKLMN"

	cases := []struct {
		name     string
		argv     []string
		wantCLI  string
		wantChat string
	}{
		{"claude resume", []string{"/usr/bin/claude", "--permission-mode", "bypassPermissions", "--resume", uuid}, "claude", uuid},
		{"claude resume equals", []string{"claude", "--resume=" + uuid}, "claude", uuid},
		{"claude fork excluded", []string{"claude", "--resume", uuid, "--fork-session"}, "", ""},
		{"codex gig resume", []string{"/bin/codex", "--dangerously-bypass-approvals-and-sandbox", "-m", "gpt-6.3-astra", "-c", "model_reasoning_effort=high", "resume", uuid}, "codex", uuid},
		{"codex resume with subcommand flags", []string{"codex", "--no-daemon", "resume", "--all", uuid}, "codex", uuid},
		{"codex resume with prompt mentioning fork", []string{"codex", "resume", uuid, "help me fork this repo"}, "codex", uuid},
		{"codex fork excluded", []string{"codex", "-m", "gpt-6.3-astra", "fork", uuid}, "", ""},
		{"codex exec resume excluded", []string{"codex", "exec", "resume", uuid}, "", ""},
		{"codex resume last excluded", []string{"codex", "resume", "--last"}, "", ""},
		{"codex resume non-uuid excluded", []string{"codex", "resume", "project-name"}, "", ""},
		{"pi resume", []string{"pi", "--model", "opus", "--session", uuid}, "pi", uuid},
		{"pi fork excluded", []string{"pi", "--fork", uuid}, "", ""},
		{"pi invalid id rejected", []string{"pi", "--session", "not-a-uuid"}, "", ""},
		{"agy resume", []string{"agy", "--dangerously-skip-permissions", "--conversation", uuid}, "agy", uuid},
		{"copilot resume", []string{"copilot", "--yolo", "--resume=" + uuid}, "copilot", uuid},
		{"kimi resume", []string{"kimi-code", "--auto", "--session", kimiID}, "kimi", kimiID},
		{"kimi invalid id rejected", []string{"kimi", "--session", uuid}, "", ""},
		{"opencode resume", []string{"opencode", "--auto", "--session", opencodeID}, "opencode", opencodeID},
		{"opencode invalid id rejected", []string{"opencode", "--session", uuid}, "", ""},
		{"gemini has no resume template", []string{"node", "/usr/local/bin/gemini", "--yolo"}, "", ""},
		{"unknown binary", []string{"zsh", "--session", uuid}, "", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotCLI, gotChat := facts.RecoverResumedChat(tc.argv)
			if gotCLI != tc.wantCLI || gotChat != tc.wantChat {
				t.Errorf("RecoverResumedChat(%q) = (%q, %q), want (%q, %q)", tc.argv, gotCLI, gotChat, tc.wantCLI, tc.wantChat)
			}
		})
	}
}
