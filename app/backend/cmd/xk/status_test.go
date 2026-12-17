package main

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"hexokit/internal/tmux"

	"github.com/spf13/cobra"
)

// TestStatusJSONShape pins the --json document contract: a JSON array whose
// entries are {name, windows}. Callers parse this shape, so the field names and
// types are a stable contract (Principle 2: machine formats stay stable).
func TestStatusJSONShape(t *testing.T) {
	sessions := []statusSession{
		{Name: "work", Windows: 3},
		{Name: "scratch", Windows: 1},
	}
	data, err := json.Marshal(sessions)
	if err != nil {
		t.Fatalf("marshal status sessions: %v", err)
	}

	var out []map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("unmarshal status JSON: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("got %d entries, want 2", len(out))
	}
	if out[0]["name"] != "work" {
		t.Errorf("entry 0 name = %v, want %q", out[0]["name"], "work")
	}
	// JSON numbers unmarshal into float64 through interface{}.
	if out[0]["windows"] != float64(3) {
		t.Errorf("entry 0 windows = %v, want 3", out[0]["windows"])
	}
	// Only the two contract keys are present.
	for k := range out[0] {
		if k != "name" && k != "windows" {
			t.Errorf("unexpected key %q in status JSON entry", k)
		}
	}
}

// TestStatusJSONEmptyIsArray confirms an empty session list makes
// writeSessionStatusJSON emit the envelope with `result: []`, not `null` — a
// consumer iterating the result must never get a null it has to special-case.
// This drives
// the real emit path (the `make([]statusSession, 0, ...)` slice that guarantees
// `[]`), not a parallel json.Marshal — an
// empty session list means the window-listing loop never runs, so no tmux
// subprocess is touched.
func TestStatusJSONEmptyIsArray(t *testing.T) {
	var out bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(&out)

	if err := writeSessionStatusJSON(context.Background(), cmd, "runkit", []tmux.SessionInfo{}); err != nil {
		t.Fatalf("writeSessionStatusJSON error: %v, want exit 0", err)
	}
	if got, want := out.String(), "{\n  \"ok\": true,\n  \"result\": []\n}\n"; got != want {
		t.Errorf("empty status JSON stdout = %q, want %q", got, want)
	}
}

// TestStatusJSONFlagRegistered pins that the --json flag exists on the status
// command (the command-tree surface the help-dump re-verification depends on).
func TestStatusJSONFlagRegistered(t *testing.T) {
	if newStatusCmd().Flags().Lookup("json") == nil {
		t.Error("status command is missing the --json flag")
	}
}

func TestStatusContextUsageJSON(t *testing.T) {
	orig := statusWindowsFn
	t.Cleanup(func() { statusWindowsFn = orig })

	capTokens := 200000
	pct := 43
	tps := 68.4
	statusWindowsFn = func(_ context.Context, session, _ string) ([]tmux.WindowInfo, error) {
		if session == "work" {
			return []tmux.WindowInfo{{
				WindowID: "@1",
				Panes: []tmux.PaneInfo{
					{
						PaneID: "%5",
						ContextUsage: &tmux.PaneContextUsage{
							UsedTokens:     86000,
							CapacityTokens: &capTokens,
							Percent:        &pct,
							TPS:            &tps,
							Model:          "claude-opus-4-6",
							ObservedAt:     "2026-12-12T05:07:46Z",
							AgentSession:   "claude:sess-1",
						},
					},
				},
			}}, nil
		}
		return []tmux.WindowInfo{{WindowID: "@2", Panes: []tmux.PaneInfo{{PaneID: "%6"}}}}, nil
	}

	var out bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(&out)
	err := writeSessionStatusJSON(context.Background(), cmd, "runkit", []tmux.SessionInfo{
		{Name: "work", Windows: 1},
		{Name: "scratch", Windows: 1},
	})
	if err != nil {
		t.Fatalf("writeSessionStatusJSON: %v", err)
	}
	var env struct {
		OK     bool            `json:"ok"`
		Result []statusSession `json:"result"`
	}
	if err := json.Unmarshal(out.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(env.Result) != 2 {
		t.Fatalf("len(result) = %d, want 2", len(env.Result))
	}
	if env.Result[0].ContextUsage == nil || env.Result[0].ContextUsage["%5"] == nil {
		t.Fatalf("work session missing %%5 context_usage: %+v", env.Result[0])
	}
	if env.Result[0].ContextUsage["%5"].UsedTokens != 86000 || *env.Result[0].ContextUsage["%5"].Percent != 43 {
		t.Errorf("work %%5 context_usage = %+v", env.Result[0].ContextUsage["%5"])
	}
	if env.Result[1].ContextUsage != nil {
		t.Errorf("scratch session should omit context_usage, got %+v", env.Result[1].ContextUsage)
	}
}

