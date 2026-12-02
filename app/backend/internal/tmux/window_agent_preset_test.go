package tmux

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestWindowAgentPresetOptionName(t *testing.T) {
	if WindowAgentPresetOption != "@rk_win_agent_preset" {
		t.Errorf("WindowAgentPresetOption = %q, want the window-scoped @rk_win_agent_preset", WindowAgentPresetOption)
	}
}

// A name failing the identifier allowlist never reaches tmux: the setter
// errors before any exec (the server label does not exist).
func TestSetWindowAgentPresetValidatesTheName(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for _, bad := range []string{"", "a;b", "--evil", "has space", strings.Repeat("a", 200)} {
		if err := SetWindowAgentPreset(ctx, "rk-no-such-server", "@1", bad); err == nil {
			t.Errorf("SetWindowAgentPreset(%q) = nil, want a validation error", bad)
		}
	}
}

func TestWindowInfoAgentPresetJSON(t *testing.T) {
	out, err := json.Marshal(WindowInfo{WindowID: "@1", AgentPreset: "claude-kimi"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"agentPreset":"claude-kimi"`) {
		t.Errorf("WindowInfo JSON = %s, want agentPreset", out)
	}
	out, _ = json.Marshal(WindowInfo{WindowID: "@1"})
	if strings.Contains(string(out), "agentPreset") {
		t.Errorf("an unset preset must be omitted: %s", out)
	}
}

// The option rides the list-windows format just before the legacy note, which
// stays the last field.
func TestParseWindowsAgentPreset(t *testing.T) {
	base := strings.Split(windowLineFullRoots("", "", "", "", "", "", "", "", "", "", "", nil, nil), listDelim)
	// base ends with the (empty) agent-preset and legacy-note slots; the preset
	// sits just before the legacy note.
	withPreset := func(preset, legacyNote string) string {
		fields := append([]string{}, base[:len(base)-2]...)
		fields = append(fields, preset, legacyNote)
		return strings.Join(fields, listDelim)
	}
	got := parseWindows([]string{withPreset("claude-kimi", "1700000001:legacy note")}, 1700000000)
	if len(got) != 1 {
		t.Fatalf("parseWindows returned %d windows", len(got))
	}
	if got[0].AgentPreset != "claude-kimi" {
		t.Errorf("AgentPreset = %q, want claude-kimi", got[0].AgentPreset)
	}
	if got[0].Note != "legacy note" {
		t.Errorf("Note = %q, want the legacy note still read from the last field", got[0].Note)
	}
	if got := parseWindows([]string{withPreset("", "")}, 1700000000); got[0].AgentPreset != "" {
		t.Errorf("unset AgentPreset = %q, want empty", got[0].AgentPreset)
	}
}

func TestParseLayoutWindowsAgentPreset(t *testing.T) {
	base := strings.Split(layoutLine("s", "@1", "0", "w", "1", "l", "", "", "", "", "", "", "", "", "", "", nil, nil), listDelim)
	fields := append([]string{}, base[:len(base)-2]...)
	fields = append(fields, "codex", "")
	got := parseLayoutWindows([]string{strings.Join(fields, listDelim)})
	if len(got) != 1 || got[0].AgentPreset != "codex" {
		t.Fatalf("parseLayoutWindows = %+v, want one window with AgentPreset codex", got)
	}
}

// Against a real isolated tmux server: the setter writes the window-scoped
// option, ListWindows and the layout read both surface it, and the unsetter
// clears it.
func TestWindowAgentPresetRealTmuxRoundTrip(t *testing.T) {
	server := withBoardTmux(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	wid := createHomeWindow(t, server, "home", "agent")
	other := createHomeWindow(t, server, "home", "other")

	if err := SetWindowAgentPreset(ctx, server, wid, "claude-kimi"); err != nil {
		t.Fatalf("SetWindowAgentPreset: %v", err)
	}
	find := func(id string) WindowInfo {
		t.Helper()
		wins, err := ListWindows(ctx, "home", server)
		if err != nil {
			t.Fatalf("ListWindows: %v", err)
		}
		for _, w := range wins {
			if w.WindowID == id {
				return w
			}
		}
		t.Fatalf("window %s not listed", id)
		return WindowInfo{}
	}
	if got := find(wid).AgentPreset; got != "claude-kimi" {
		t.Errorf("ListWindows AgentPreset = %q, want claude-kimi", got)
	}
	if got := find(other).AgentPreset; got != "" {
		t.Errorf("a sibling window inherited %q; the option is window-scoped", got)
	}
	lw, found, err := ListLayoutWindow(ctx, server, wid)
	if err != nil || !found || lw.AgentPreset != "claude-kimi" {
		t.Errorf("ListLayoutWindow = %+v found=%v err=%v, want AgentPreset claude-kimi", lw, found, err)
	}

	if err := UnsetWindowAgentPreset(ctx, server, wid); err != nil {
		t.Fatalf("UnsetWindowAgentPreset: %v", err)
	}
	if got := find(wid).AgentPreset; got != "" {
		t.Errorf("after unset AgentPreset = %q, want empty", got)
	}
	if err := UnsetWindowAgentPreset(ctx, server, wid); err != nil {
		t.Errorf("unsetting an unset option = %v, want success", err)
	}
}
