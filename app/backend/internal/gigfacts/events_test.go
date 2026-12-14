package gigfacts

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"hexokit/internal/gigsettings"
	"hexokit/internal/testutil"
)

func TestParseFixtureDecodesEventsPayload(t *testing.T) {
	facts := fixtureFacts(t)
	claude, ok := facts.LookupComm("claude")
	if !ok {
		t.Fatal("claude missing")
	}
	if claude.Events.Payload.ChatField != "session_id" {
		t.Errorf("claude chat field = %q", claude.Events.Payload.ChatField)
	}
	if !reflect.DeepEqual(claude.Events.Payload.MidTurnSources, []string{"compact"}) {
		t.Errorf("claude mid-turn sources = %v", claude.Events.Payload.MidTurnSources)
	}
	agy, ok := facts.LookupComm("agy")
	if !ok {
		t.Fatal("agy missing")
	}
	if agy.Events.Payload.ChatField != "conversationId" || agy.Events.Payload.IdleField != "fullyIdle" {
		t.Errorf("agy payload = %+v", agy.Events.Payload)
	}
}

func TestLoadRefusesCacheV1AndRefetches(t *testing.T) {
	isolateState(t)
	_, log := testutil.GigOnPath(t, testutil.GigStub{})
	id, err := CurrentIdentity()
	if err != nil {
		t.Fatalf("CurrentIdentity: %v", err)
	}
	path, err := CachePath()
	if err != nil {
		t.Fatalf("CachePath: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	empty := []CLI{}
	old, _ := json.Marshal(cacheDoc{Cache: 1, Gig: id, CLIs: &empty})
	if err := os.WriteFile(path, old, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadCache(); !errors.Is(err, ErrCacheUnusable) {
		t.Fatalf("ReadCache on a v1 document = %v, want ErrCacheUnusable", err)
	}

	before := len(testutil.ReadGigCalls(t, log))
	facts, err := Load(context.Background())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(facts.CLIs) != 8 {
		t.Fatalf("CLIs after refetch = %d, want 8", len(facts.CLIs))
	}
	if after := len(testutil.ReadGigCalls(t, log)); after != before+1 {
		t.Errorf("v1 cache did not trigger a gig read: %d → %d", before, after)
	}
	if cached, err := ReadCache(); err != nil || len(cached.CLIs) != 8 {
		t.Errorf("rewritten cache = %d CLIs, %v", len(cached.CLIs), err)
	}
}

func TestEventsInstallArgv(t *testing.T) {
	_, log := testutil.GigOnPath(t, testutil.GigStub{})

	res, err := EventsInstall(context.Background(), "/usr/bin/rk", true, nil)
	if err != nil {
		t.Fatalf("EventsInstall: %v", err)
	}
	want := []string{
		"events", "install", "--by", "hexokit", "--json", "--dry-run", "--",
		"/usr/bin/rk", "agent", "hook", "--agent", "{cli}",
		"--chat-field={chat_field}", "--mid-turn-sources={mid_turn_sources}",
		"--idle-field={idle_field}", "--hook-format=" + HookFormat, "{moment}",
	}
	calls := testutil.ReadGigCalls(t, log)
	if len(calls) != 1 || !reflect.DeepEqual(calls[0].Argv, want) {
		t.Fatalf("argv = %#v, want %#v", calls[0].Argv, want)
	}
	if !res.DryRun || len(res.CLIs) == 0 {
		t.Errorf("result = %+v", res)
	}
	if got := res.CLIs[0].Action; got != EventWouldWrite {
		t.Errorf("dry-run action = %q, want would-write", got)
	}
}

func TestEventsRemoveArgv(t *testing.T) {
	_, log := testutil.GigOnPath(t, testutil.GigStub{})
	res, err := EventsRemove(context.Background(), true, nil)
	if err != nil {
		t.Fatalf("EventsRemove: %v", err)
	}
	want := []string{"events", "rm", "--by", "hexokit", "--json", "--dry-run"}
	calls := testutil.ReadGigCalls(t, log)
	if len(calls) != 1 || !reflect.DeepEqual(calls[0].Argv, want) {
		t.Fatalf("argv = %#v, want %#v", calls[0].Argv, want)
	}
	if len(res.CLIs) == 0 {
		t.Error("rm result carried no rows")
	}
}

func TestEventsInstallParsesFailedRowOnExitOne(t *testing.T) {
	stub := testutil.GigStub{
		EventsInstall:     testutil.GigResult(map[string]any{"by": "hexokit", "clis": []map[string]any{{"cli": "claude", "action": "failed", "error": "unreadable"}}}),
		EventsInstallExit: 1,
	}
	testutil.GigOnPath(t, stub)
	res, err := EventsInstall(context.Background(), "/usr/bin/rk", false, nil)
	if err != nil {
		t.Fatalf("EventsInstall on exit 1: %v", err)
	}
	if len(res.CLIs) != 1 || !res.CLIs[0].Action.Failed() {
		t.Fatalf("rows = %+v", res.CLIs)
	}
}

func TestEventsInstallErrorEnvelopeIsRefusal(t *testing.T) {
	stub := testutil.GigStub{
		EventsInstall:     testutil.GigRefusal("operational", "no config home"),
		EventsInstallExit: 1,
	}
	testutil.GigOnPath(t, stub)
	_, err := EventsInstall(context.Background(), "/usr/bin/rk", false, nil)
	var refused *gigsettings.RefusedError
	if !errors.As(err, &refused) {
		t.Fatalf("error = %v, want RefusedError", err)
	}
}

func TestEventsStatusParsesExitOneRows(t *testing.T) {
	stale := false
	stub := testutil.GigStub{
		EventsStatus: testutil.GigResult([]map[string]any{{
			"cli": "claude", "tool": "hexokit", "path": "/home/u/.claude/settings.json",
			"present": true, "current": false, "runnable": &stale, "detail": "entries differ",
		}}),
		EventsStatusExit: 1,
	}
	testutil.GigOnPath(t, stub)
	rows, err := EventsStatus(context.Background())
	if err != nil {
		t.Fatalf("EventsStatus on exit 1: %v", err)
	}
	if len(rows) != 1 || rows[0].Current || rows[0].Runnable == nil || *rows[0].Runnable {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestEventsInstallMissingGig(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := EventsInstall(context.Background(), "/usr/bin/rk", false, nil)
	if !errors.Is(err, gigsettings.ErrNotInstalled) {
		t.Fatalf("error = %v, want ErrNotInstalled", err)
	}
}

func TestEventsInstallSurfacesRecordError(t *testing.T) {
	stub := testutil.GigStub{
		EventsInstall: testutil.GigResult(map[string]any{
			"by": "hexokit", "record": "/home/u/.config/gig/events.d/hexokit.yaml",
			"record_error": "events.d is read-only",
			"clis":         []map[string]any{{"cli": "claude", "path": "/x", "action": "written"}},
		}),
		EventsInstallExit: 1,
	}
	testutil.GigOnPath(t, stub)
	res, err := EventsInstall(context.Background(), "/usr/bin/rk", false, nil)
	if err == nil || !strings.Contains(err.Error(), "events.d is read-only") {
		t.Fatalf("error = %v, want the registration failure", err)
	}
	if len(res.CLIs) != 1 || res.CLIs[0].Action != EventWritten {
		t.Errorf("rows lost with the error: %+v", res.CLIs)
	}
}

func TestEventsInstallMissingGigCarriesTheHint(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := EventsInstall(context.Background(), "/usr/bin/rk", false, nil)
	if !errors.Is(err, gigsettings.ErrNotInstalled) {
		t.Fatalf("error = %v, want errors.Is ErrNotInstalled", err)
	}
	if !strings.Contains(err.Error(), "shll install") {
		t.Fatalf("error = %v, want the install hint", err)
	}
}

func TestEventsInstallPassesExplicitCLIList(t *testing.T) {
	_, log := testutil.GigOnPath(t, testutil.GigStub{})
	if _, err := EventsInstall(context.Background(), "/usr/bin/rk", false, []string{"codex", "kimi"}); err != nil {
		t.Fatalf("EventsInstall: %v", err)
	}
	want := []string{
		"events", "install", "--by", "hexokit", "--cli", "codex", "--cli", "kimi", "--json", "--",
		"/usr/bin/rk", "agent", "hook", "--agent", "{cli}",
		"--chat-field={chat_field}", "--mid-turn-sources={mid_turn_sources}",
		"--idle-field={idle_field}", "--hook-format=" + HookFormat, "{moment}",
	}
	calls := testutil.ReadGigCalls(t, log)
	if len(calls) != 1 || !reflect.DeepEqual(calls[0].Argv, want) {
		t.Fatalf("argv = %#v, want %#v", calls[0].Argv, want)
	}
}
