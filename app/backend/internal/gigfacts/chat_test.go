package gigfacts

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hexokit/internal/gigsettings"
	"hexokit/internal/testutil"
)

const claudeRef = "claude:5d80479e-8f25-46cd-a0d4-e51435508a37"

// TestValidChatRef pins the provider-agnostic floor: a lowercase CLI token, a
// colon, and 1-128 identifier-safe characters — every per-CLI grammar gig
// ships (kimi's session_ prefix, opencode's ses_ prefix) fits inside it, and
// nothing path-, glob- or shell-bearing does.
func TestValidChatRef(t *testing.T) {
	for _, ref := range []string{
		claudeRef,
		"kimi:session_5d80479e-8f25-46cd-a0d4-e51435508a37",
		"opencode:ses_0123456789abABCDEFGHIJKLMN",
		"codex:5D80479E-8F25-46CD-A0D4-E51435508A37",
		"x:" + strings.Repeat("a", 128),
	} {
		if !ValidChatRef(ref) {
			t.Errorf("ValidChatRef(%q) = false, want true", ref)
		}
	}
	for _, ref := range []string{
		"",
		"claude",
		":uuid",
		"claude:",
		"claude:../etc",
		"claude:/etc/passwd",
		"claude:id;rm -rf",
		"claude:id with space",
		"claude:id$(x)",
		"Claude:uuid",
		"x:" + strings.Repeat("a", 129),
	} {
		if ValidChatRef(ref) {
			t.Errorf("ValidChatRef(%q) = true, want false", ref)
		}
	}
}

func TestParseChatKind(t *testing.T) {
	for raw, want := range map[string]ChatKind{"file": ChatKindFile, "export": ChatKindExport} {
		got, err := ParseChatKind(raw)
		if err != nil || got != want {
			t.Errorf("ParseChatKind(%q) = %q, %v, want %q", raw, got, err, want)
		}
	}
	if _, err := ParseChatKind("socket"); err == nil {
		t.Error("ParseChatKind(socket) succeeded, want an error")
	}
}

// TestChatPathFile: a found file answer decodes into the full location.
func TestChatPathFile(t *testing.T) {
	_, log := testutil.GigOnPath(t, testutil.GigStub{
		ChatPaths: map[string]testutil.GigChatPath{
			claudeRef: {Path: "/home/u/.claude/projects/p/5d80479e.jsonl"},
		},
	})
	loc, err := ChatPath(context.Background(), claudeRef)
	if err != nil {
		t.Fatalf("ChatPath: %v", err)
	}
	if loc.Chat != claudeRef || loc.CLI != "claude" || loc.ID != "5d80479e-8f25-46cd-a0d4-e51435508a37" {
		t.Errorf("location identity = %+v", loc)
	}
	if loc.Path != "/home/u/.claude/projects/p/5d80479e.jsonl" || loc.Kind != ChatKindFile {
		t.Errorf("location = %+v", loc)
	}
	calls := testutil.ReadGigCalls(t, log)
	if len(calls) != 1 || strings.Join(calls[0].Argv, " ") != "chat path "+claudeRef+" --json" {
		t.Errorf("gig calls = %+v", calls)
	}
}

// TestChatPathExport: an export answer (opencode) carries kind "export".
func TestChatPathExport(t *testing.T) {
	ref := "opencode:ses_0123456789abABCDEFGHIJKLMN"
	testutil.GigOnPath(t, testutil.GigStub{
		ChatPaths: map[string]testutil.GigChatPath{
			ref: {Path: "/state/gig/exports/ses_0123.jsonl", Export: true},
		},
	})
	loc, err := ChatPath(context.Background(), ref)
	if err != nil {
		t.Fatalf("ChatPath: %v", err)
	}
	if loc.Kind != ChatKindExport || loc.CLI != "opencode" {
		t.Errorf("location = %+v", loc)
	}
}

// TestChatPathFloorRefusedLocally: a ref failing the floor never reaches gig.
func TestChatPathFloorRefusedLocally(t *testing.T) {
	_, log := testutil.GigOnPath(t, testutil.GigStub{})
	for _, ref := range []string{"claude:../etc", "claude:", "claude:" + strings.Repeat("a", 129), "claude:x;y"} {
		if _, err := ChatPath(context.Background(), ref); !errors.Is(err, ErrInvalidChat) {
			t.Errorf("ChatPath(%q) error = %v, want ErrInvalidChat", ref, err)
		}
	}
	if calls := testutil.ReadGigCalls(t, log); len(calls) != 0 {
		t.Errorf("gig ran for floor-failing refs: %+v", calls)
	}
}

// TestChatPathExitClasses: gig's exit 2 is an invalid reference, exit 1 a
// missing chat; both carry gig's message.
func TestChatPathExitClasses(t *testing.T) {
	testutil.GigOnPath(t, testutil.GigStub{
		ChatPaths: map[string]testutil.GigChatPath{
			"claude:bad-id": {Exit: 2, Message: "invalid chat id"},
			// an unscripted ref defaults to gig's not-found exit 1
		},
	})
	if _, err := ChatPath(context.Background(), "claude:bad-id"); !errors.Is(err, ErrInvalidChat) {
		t.Errorf("exit 2 error = %v, want ErrInvalidChat", err)
	} else if !strings.Contains(err.Error(), "invalid chat id") {
		t.Errorf("exit 2 error = %v, want gig's message", err)
	}
	if _, err := ChatPath(context.Background(), claudeRef); !errors.Is(err, ErrChatNotFound) {
		t.Errorf("exit 1 error = %v, want ErrChatNotFound", err)
	} else if !strings.Contains(err.Error(), "not found") {
		t.Errorf("exit 1 error = %v, want gig's not-found message", err)
	}
}

// TestChatPathMissingGig: no gig on PATH is the shared ErrNotInstalled.
func TestChatPathMissingGig(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, err := ChatPath(context.Background(), claudeRef); !errors.Is(err, gigsettings.ErrNotInstalled) {
		t.Errorf("ChatPath without gig = %v, want ErrNotInstalled", err)
	}
}

// TestChatPathRejectsIncompleteResults: a successful answer must name the
// conversation and its file — an empty path or identity is not a usable
// location, and caching one would advertise an empty path as available.
func TestChatPathRejectsIncompleteResults(t *testing.T) {
	cases := map[string]string{
		"no path": `{"schema":1,"result":{"chat":"claude:%s","cli":"claude","id":"%s","kind":"file","path":""}}`,
		"no chat": `{"schema":1,"result":{"cli":"claude","id":"%s","kind":"file","path":"/x.jsonl"}}`,
		"no id":   `{"schema":1,"result":{"chat":"claude:%s","cli":"claude","kind":"file","path":"/x.jsonl"}}`,
	}
	for name, tmpl := range cases {
		t.Run(name, func(t *testing.T) {
			ref := "claude:" + strings.TrimPrefix(claudeRef, "claude:")
			body := strings.ReplaceAll(tmpl, "%s", "5d80479e-8f25-46cd-a0d4-e51435508a37")
			dir := t.TempDir()
			script := "#!/bin/sh\ncase \"$1\" in\n  chat) printf '%s\\n' " + "'" + strings.ReplaceAll(body, "'", `'\''`) + "'" + "; exit 0 ;;\nesac\n"
			if err := os.WriteFile(filepath.Join(dir, "gig"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir)

			if _, err := ChatPath(context.Background(), ref); err == nil {
				t.Errorf("ChatPath accepted an incomplete result (%s), want an error", name)
			}
		})
	}
}

// TestChatPathRejectsWrongIdentity: a success naming ANOTHER chat must never
// be published for the requested reference — the locator would cache it and
// later serve the wrong transcript for this ref.
func TestChatPathRejectsWrongIdentity(t *testing.T) {
	cases := map[string]struct {
		answer   testutil.GigChatPath
		wantPath string
		// wantErr true means the wrong identity must be refused.
		wantErr bool
	}{
		"another chat":    {answer: testutil.GigChatPath{Chat: "codex:other", Path: "/x/other.jsonl"}, wantErr: true},
		"another cli":     {answer: testutil.GigChatPath{CLI: "codex", Path: "/x/one.jsonl"}, wantErr: true},
		"another id":      {answer: testutil.GigChatPath{ID: "other", Path: "/x/other.jsonl"}, wantErr: true},
		"matching answer": {answer: testutil.GigChatPath{Path: "/x/one.jsonl"}, wantPath: "/x/one.jsonl"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, _ = testutil.GigOnPath(t, testutil.GigStub{ChatPaths: map[string]testutil.GigChatPath{claudeRef: tc.answer}})
			loc, err := ChatPath(context.Background(), claudeRef)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ChatPath accepted an answer for the wrong chat: %+v", loc)
				}
				return
			}
			if err != nil {
				t.Fatalf("ChatPath: %v", err)
			}
			if loc.Path != tc.wantPath {
				t.Errorf("path = %q, want %q", loc.Path, tc.wantPath)
			}
		})
	}
}

// TestFixtureGigChatPathMirrorsRealResolution: the committed rig fixture must
// exercise gig's real not-found class for a locator-capable reader — an empty
// fixture home answers ErrChatNotFound, and creating the synthetic store file
// flips it to a found location (GIG_STUB_SYNTHETIC_CHATS opts back into an
// always-found answer for rigs that need only a plausible path).
func TestFixtureGigChatPathMirrorsRealResolution(t *testing.T) {
	fixtureDir, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GIG_STUB_SYNTHETIC_CHATS", "")
	t.Setenv("PATH", fixtureDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	if _, err := ChatPath(context.Background(), claudeRef); !errors.Is(err, ErrChatNotFound) {
		t.Fatalf("empty fixture home: err = %v, want ErrChatNotFound", err)
	} else if !strings.Contains(err.Error(), claudeRef) {
		t.Errorf("not-found error %q does not name the requested reference", err)
	}

	store := filepath.Join(home, ".gig-stub", "chats", "claude", "5d80479e-8f25-46cd-a0d4-e51435508a37.jsonl")
	if err := os.MkdirAll(filepath.Dir(store), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	loc, err := ChatPath(context.Background(), claudeRef)
	if err != nil {
		t.Fatalf("recorded chat: %v", err)
	}
	if loc.Path != store || loc.Kind != ChatKindFile {
		t.Errorf("location = %+v, want the recorded file %s", loc, store)
	}

	t.Setenv("GIG_STUB_SYNTHETIC_CHATS", "1")
	other := "codex:11111111-2222-3333-4444-555555555555"
	loc, err = ChatPath(context.Background(), other)
	if err != nil {
		t.Fatalf("synthetic mode: %v", err)
	}
	if !strings.Contains(loc.Path, "11111111-2222-3333-4444-555555555555") {
		t.Errorf("synthetic path = %q", loc.Path)
	}
}

func TestChatStatsSuccess(t *testing.T) {
	model := "claude-opus-4-6"
	effort := "high"
	capTokens := 200000
	outTokens := 512
	tps := 68.4
	_, log := testutil.GigOnPath(t, testutil.GigStub{
		ChatStats: map[string]testutil.GigChatStats{
			claudeRef: {
				Model:          &model,
				Effort:         &effort,
				UsedTokens:     86136,
				CapacityTokens: &capTokens,
				OutputTokens:   &outTokens,
				TPS:            &tps,
				ObservedAt:     "2026-12-12T05:07:46Z",
			},
		},
	})
	got, err := ChatStats(context.Background(), claudeRef)
	if err != nil {
		t.Fatalf("ChatStats: %v", err)
	}
	if got.Chat != claudeRef || got.CLI != "claude" || got.ID != "5d80479e-8f25-46cd-a0d4-e51435508a37" {
		t.Errorf("identity = %+v", got)
	}
	if got.UsedTokens != 86136 || got.CapacityTokens == nil || *got.CapacityTokens != 200000 {
		t.Errorf("tokens = %+v", got)
	}
	if got.OutputTokens == nil || *got.OutputTokens != 512 || got.TPS == nil || *got.TPS != 68.4 {
		t.Errorf("output/tps = %+v", got)
	}
	if got.Model == nil || *got.Model != model || got.Effort == nil || *got.Effort != effort || got.ObservedAt != "2026-12-12T05:07:46Z" {
		t.Errorf("model/effort/observed_at = %+v", got)
	}
	calls := testutil.ReadGigCalls(t, log)
	if len(calls) != 1 || strings.Join(calls[0].Argv, " ") != "chat stats "+claudeRef+" --json" {
		t.Errorf("gig calls = %+v", calls)
	}
}

func TestChatStatsExitClassesAndFloor(t *testing.T) {
	_, log := testutil.GigOnPath(t, testutil.GigStub{
		ChatStats: map[string]testutil.GigChatStats{
			"claude:bad-id": {Exit: 2, Message: "unknown command \"stats\" for \"gig chat\""},
		},
	})
	if _, err := ChatStats(context.Background(), "claude:../etc"); !errors.Is(err, ErrInvalidChat) {
		t.Errorf("floor error = %v, want ErrInvalidChat", err)
	}
	if calls := testutil.ReadGigCalls(t, log); len(calls) != 0 {
		t.Errorf("gig ran for floor-failing ref: %+v", calls)
	}
	if _, err := ChatStats(context.Background(), "claude:bad-id"); !errors.Is(err, ErrInvalidChat) {
		t.Errorf("exit 2 error = %v, want ErrInvalidChat", err)
	}
	if _, err := ChatStats(context.Background(), claudeRef); !errors.Is(err, ErrChatStatsUnavailable) {
		t.Errorf("exit 1 error = %v, want ErrChatStatsUnavailable", err)
	}
}

func TestChatStatsRejectsIncompleteOrWrongIdentity(t *testing.T) {
	cases := map[string]testutil.GigChatStats{
		"zero used tokens": {UsedTokens: 0, ObservedAt: "2026-12-12T05:07:46Z"},
		"wrong chat":       {Chat: "codex:other", UsedTokens: 100, ObservedAt: "2026-12-12T05:07:46Z"},
		"wrong cli":        {CLI: "codex", UsedTokens: 100, ObservedAt: "2026-12-12T05:07:46Z"},
		"wrong id":         {ID: "other", UsedTokens: 100, ObservedAt: "2026-12-12T05:07:46Z"},
	}
	for name, stub := range cases {
		t.Run(name, func(t *testing.T) {
			testutil.GigOnPath(t, testutil.GigStub{
				ChatStats: map[string]testutil.GigChatStats{claudeRef: stub},
			})
			if _, err := ChatStats(context.Background(), claudeRef); err == nil {
				t.Errorf("ChatStats accepted %s, want an error", name)
			}
		})
	}
}

func TestValidExportID(t *testing.T) {
	for _, id := range []string{"261215-k8m2p4", "000000-0a1b2c", "991231-zzzzzz"} {
		if !ValidExportID(id) {
			t.Errorf("ValidExportID(%q) = false, want true", id)
		}
	}
	for _, id := range []string{
		"",
		"261215-k8m2p",
		"261215-k8m2p45",
		"26121-k8m2p4",
		"261215-K8M2P4",
		"261215_k8m2p4",
		"../etc/passwd",
		"261215-k8m2p4;rm",
		"261215-k8m2p4 ",
	} {
		if ValidExportID(id) {
			t.Errorf("ValidExportID(%q) = true, want false", id)
		}
	}
}

func TestChatExportSuccessAndOutArchive(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "bundle.tar.gz")
	_, log := testutil.GigOnPath(t, testutil.GigStub{
		ChatExports: map[string]testutil.GigChatExport{
			claudeRef: {
				ID:             "261215-k8m2p4",
				Path:           "/state/gig/exports/261215-k8m2p4",
				Archive:        outPath,
				TurnCount:      4,
				Digest:         "sha256:abc",
				HasNative:      true,
				ExportedAt:     "2026-12-15T10:00:00Z",
				ArchiveContent: "\x1f\x8b\x08\x00fake-tar-gz",
			},
		},
	})

	res, err := ChatExport(context.Background(), claudeRef, "")
	if err != nil {
		t.Fatalf("ChatExport: %v", err)
	}
	if res.ID != "261215-k8m2p4" || res.TurnCount != 4 || !res.HasNative {
		t.Errorf("ChatExport result = %+v", res)
	}

	res2, err := ChatExport(context.Background(), claudeRef, outPath)
	if err != nil {
		t.Fatalf("ChatExport with outArchive: %v", err)
	}
	if res2.Archive != outPath {
		t.Errorf("Archive = %q, want %q", res2.Archive, outPath)
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read archive: %v", err)
	}
	if string(data) != "\x1f\x8b\x08\x00fake-tar-gz" {
		t.Errorf("archive bytes = %q", data)
	}

	calls := testutil.ReadGigCalls(t, log)
	if len(calls) != 2 {
		t.Fatalf("calls = %d, want 2", len(calls))
	}
	if got := strings.Join(calls[0].Argv, " "); got != "chat export "+claudeRef+" --json" {
		t.Errorf("call 0 argv = %q", got)
	}
	if got := strings.Join(calls[1].Argv, " "); got != "chat export "+claudeRef+" --out "+outPath+" --json" {
		t.Errorf("call 1 argv = %q", got)
	}
}

func TestChatExportFloorAndExitClasses(t *testing.T) {
	_, log := testutil.GigOnPath(t, testutil.GigStub{
		ChatExports: map[string]testutil.GigChatExport{
			"claude:bad-id": {Exit: 2, Message: "invalid chat id"},
		},
	})
	if _, err := ChatExport(context.Background(), "claude:../etc", ""); !errors.Is(err, ErrInvalidChat) {
		t.Errorf("floor error = %v, want ErrInvalidChat", err)
	}
	if calls := testutil.ReadGigCalls(t, log); len(calls) != 0 {
		t.Errorf("gig ran for floor-failing ref: %+v", calls)
	}
	if _, err := ChatExport(context.Background(), "claude:bad-id", ""); !errors.Is(err, ErrInvalidChat) {
		t.Errorf("exit 2 error = %v, want ErrInvalidChat", err)
	}
	if _, err := ChatExport(context.Background(), claudeRef, ""); !errors.Is(err, ErrChatNotFound) {
		t.Errorf("exit 1 error = %v, want ErrChatNotFound", err)
	}

	t.Setenv("PATH", t.TempDir())
	if _, err := ChatExport(context.Background(), claudeRef, ""); !errors.Is(err, gigsettings.ErrNotInstalled) {
		t.Errorf("missing gig error = %v, want ErrNotInstalled", err)
	}
}

func TestChatExportRejectsInvalidExportID(t *testing.T) {
	testutil.GigOnPath(t, testutil.GigStub{
		ChatExports: map[string]testutil.GigChatExport{
			claudeRef: {ID: "../bad"},
		},
	})
	if _, err := ChatExport(context.Background(), claudeRef, ""); err == nil {
		t.Fatal("ChatExport accepted invalid export id")
	}
}

func TestChatExportRenderSuccessAndErrors(t *testing.T) {
	const exportID = "261215-k8m2p4"
	_, log := testutil.GigOnPath(t, testutil.GigStub{
		ChatExportRenders: map[string]testutil.GigChatExportRender{
			exportID:        {Markdown: "# Transcript\n\nHello"},
			"261215-bad000": {Exit: 2, Message: "invalid export id"},
			"261215-wrong0": {ID: "261215-other0", Markdown: "# Other"},
		},
	})

	if _, err := ChatExportRender(context.Background(), "../bad"); !errors.Is(err, ErrInvalidChat) {
		t.Errorf("floor error = %v, want ErrInvalidChat", err)
	}
	if calls := testutil.ReadGigCalls(t, log); len(calls) != 0 {
		t.Errorf("gig ran for invalid export ID: %+v", calls)
	}

	got, err := ChatExportRender(context.Background(), exportID)
	if err != nil {
		t.Fatalf("ChatExportRender: %v", err)
	}
	if got.ID != exportID || got.Markdown != "# Transcript\n\nHello" {
		t.Errorf("render result = %+v", got)
	}
	calls := testutil.ReadGigCalls(t, log)
	if len(calls) != 1 || strings.Join(calls[0].Argv, " ") != "chat export render "+exportID+" --format md --json" {
		t.Errorf("render argv = %+v", calls)
	}

	if _, err := ChatExportRender(context.Background(), "261215-bad000"); !errors.Is(err, ErrInvalidChat) {
		t.Errorf("exit 2 error = %v, want ErrInvalidChat", err)
	}
	if _, err := ChatExportRender(context.Background(), "261215-zzzzzz"); !errors.Is(err, ErrChatNotFound) {
		t.Errorf("exit 1 error = %v, want ErrChatNotFound", err)
	}
	if _, err := ChatExportRender(context.Background(), "261215-wrong0"); err == nil {
		t.Error("ChatExportRender accepted mismatched export ID")
	}
}

