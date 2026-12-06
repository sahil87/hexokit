package gigfacts

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"rk/internal/apphome"
	"rk/internal/gigfacts/gigfactstest"
	"rk/internal/gigsettings"
	"rk/internal/testutil"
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

func TestParseFixture(t *testing.T) {
	facts := fixtureFacts(t)
	if len(facts.CLIs) != 7 {
		t.Fatalf("CLIs = %d, want 7", len(facts.CLIs))
	}
	var names []string
	for _, cli := range facts.CLIs {
		names = append(names, cli.Name)
	}
	sort.Strings(names)
	want := []string{"agy", "claude", "codex", "copilot", "gemini", "kimi", "opencode"}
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
	if len(facts.CLIs) != 7 {
		t.Errorf("CLIs = %d, want 7", len(facts.CLIs))
	}
}

func TestReadRefusesWrongSchema(t *testing.T) {
	testutil.GigOnPath(t, testutil.GigStub{CLIsFull: `{"schema":2,"result":[]}`})
	if _, err := Read(context.Background()); err == nil {
		t.Fatal("schema 2 decoded without error")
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
}

func TestCommNames(t *testing.T) {
	names := fixtureFacts(t).CommNames()
	want := []string{"agy", "antigravity", "claude", "claude-code", "codex", "copilot", "gemini", "kimi", "kimi-code", "opencode"}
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
	if len(facts.CommNames()) != 0 || len(facts.ScreenSet().Composer) != 0 {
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
	if len(facts.CLIs) != 7 {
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
	if err != nil || len(facts.CLIs) != 7 {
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
	if len(facts.CLIs) != 7 {
		t.Errorf("ReadCache CLIs = %d, want 7", len(facts.CLIs))
	}
}

func TestStoreRefreshAndIdentity(t *testing.T) {
	isolateState(t)
	testutil.GigOnPath(t, testutil.GigStub{})
	store := NewStore()
	if !store.Seed() {
		t.Log("no seed cache before the first refresh (expected on a cold start)")
	}
	if err := store.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if len(store.Get().CLIs) != 7 {
		t.Fatalf("store CLIs = %d", len(store.Get().CLIs))
	}
	if store.IdentityChanged() {
		t.Error("identity changed immediately after a refresh")
	}
	if !NewStore().Seed() {
		t.Error("a fresh store did not seed from the refreshed cache")
	}
}

func TestStoreRefreshMissingGig(t *testing.T) {
	isolateState(t)
	t.Setenv("PATH", "")
	store := NewStore()
	if err := store.Refresh(context.Background()); !errors.Is(err, gigsettings.ErrNotInstalled) {
		t.Fatalf("Refresh error = %v, want ErrNotInstalled", err)
	}
	if len(store.Get().CLIs) != 0 {
		t.Error("failed refresh installed facts")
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
