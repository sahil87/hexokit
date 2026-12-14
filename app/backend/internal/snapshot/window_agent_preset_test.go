package snapshot

import (
	"context"
	"encoding/json"
	"testing"

	"hexokit/internal/tmux"
)

func opValue(ops []tmux.WindowOptionOp, key string) (string, bool) {
	for _, op := range ops {
		if op.Key == key && op.Value != nil {
			return *op.Value, true
		}
	}
	return "", false
}

// Restore re-sets the tab-level preset; a window captured without one (or by a
// binary that predates the field) restores with the option unset.
func TestWindowOptionOpsAgentPreset(t *testing.T) {
	ops := WindowOptionOps(Window{AgentPreset: "codex"})
	if v, ok := opValue(ops, tmux.WindowAgentPresetOption); !ok || v != "codex" {
		t.Errorf("ops = %+v, want %s = codex", ops, tmux.WindowAgentPresetOption)
	}
	if _, ok := opValue(WindowOptionOps(Window{}), tmux.WindowAgentPresetOption); ok {
		t.Error("an empty AgentPreset must not be restored")
	}
}

// Capture, JSON storage, and restore carry the PR nudge options together.
func TestSnapshotPRNudgeOptionsRoundTrip(t *testing.T) {
	const stamp = `{"pr":"https://github.com/example/repo/pull/1","ci":{"head":"001","rounds":1}}`
	window := layoutWindowToSnapshot(tmux.LayoutWindow{PRNudge: "off", PRNudgeState: stamp}, nil)
	raw, err := json.Marshal(window)
	if err != nil {
		t.Fatal(err)
	}
	var restored Window
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	ops := WindowOptionOps(restored)
	for key, want := range map[string]string{tmux.PRNudgeOption: "off", tmux.PRNudgeStateOption: stamp} {
		if got, ok := opValue(ops, key); !ok || got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
		if _, ok := opValue(WindowOptionOps(Window{}), key); ok {
			t.Errorf("missing %s should stay unset", key)
		}
	}
}

// Capture → JSON → decode → restore ops keeps the tab option; an older
// snapshot document without the key restores with no option.
func TestSnapshotAgentPresetRoundTrip(t *testing.T) {
	stubLayoutReads(t,
		[]tmux.LayoutSession{{Name: "alpha", Created: 100}}, nil,
		[]tmux.LayoutWindow{
			{Session: "alpha", WindowID: "@1", Index: 1, Name: "serve", AgentPreset: "claude-kimi"},
			{Session: "alpha", WindowID: "@2", Index: 2, Name: "plain"},
		}, nil,
		map[string][]tmux.LayoutPane{}, nil,
		nil, nil,
	)
	snap, err := CaptureServer(context.Background(), "kit")
	if err != nil {
		t.Fatalf("CaptureServer: %v", err)
	}
	wins := snap.Sessions[0].Windows
	if wins[0].AgentPreset != "claude-kimi" || wins[1].AgentPreset != "" {
		t.Fatalf("captured presets = %q / %q, want claude-kimi / empty", wins[0].AgentPreset, wins[1].AgentPreset)
	}

	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	var back Snapshot
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if v, ok := opValue(WindowOptionOps(back.Sessions[0].Windows[0]), tmux.WindowAgentPresetOption); !ok || v != "claude-kimi" {
		t.Errorf("restored ops lack the tab preset after a JSON round trip")
	}

	var legacy Window
	if err := json.Unmarshal([]byte(`{"index":1,"id":"@1","name":"old","active":false,"layout":"l"}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if _, ok := opValue(WindowOptionOps(legacy), tmux.WindowAgentPresetOption); ok {
		t.Error("a snapshot without the field must restore with the option unset")
	}
}
