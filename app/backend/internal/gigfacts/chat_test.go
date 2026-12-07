package gigfacts

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rk/internal/gigsettings"
	"rk/internal/testutil"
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
