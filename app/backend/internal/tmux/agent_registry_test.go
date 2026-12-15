package tmux

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInteractiveStatusRequiresExactOwner(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", root)
	dir := filepath.Join(root, "sessions")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		status, session, pane string
		want                  AgentState
	}{
		{"idle", "live", "%11", AgentStateIdle},
		{"busy", "live", "%11", AgentStateActive},
		{"waiting", "live", "%11", AgentStateWaiting},
		{"idle", "different", "%11", AgentStateActive},
		{"idle", "live", "%1", AgentStateActive},
		{"unfamiliar", "live", "%11", AgentStateActive},
	} {
		s := fmt.Sprintf(`{"kind":"interactive","pid":123,"sessionId":%q,"tmux":"loom:@11.%s","status":%q,"statusUpdatedAt":1700000000000}`, tc.session, tc.pane, tc.status)
		if err := os.WriteFile(filepath.Join(dir, "123.json"), []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
		p := PaneInfo{PaneID: "%11", AgentSessionRef: "live", AgentState: AgentStateActive}
		if tc.status == "busy" {
			p.AgentState = AgentStateIdle
		}
		readInteractiveStatus(&p, 123)
		if p.AgentState != tc.want {
			t.Errorf("%s: %+v", s, p)
		}
	}
}

func TestPaneCommandAndResultAreIndependent(t *testing.T) {
	fields := []string{"@1", "%2", "0", "/work", "claude", "1", "", "0", "idle:123", "", "claude:abc", "0", "", "1", "456|claude:abc"}
	pane := func() PaneInfo { return parsePanes([]string{strings.Join(fields, listDelim)})["@1"][0] }
	if p := pane(); !p.CommandRunning || p.AgentResultID != "456" {
		t.Fatalf("missing execution or result: %+v", p)
	}
	fields[13], fields[14] = "0", "456|claude:different"
	if p := pane(); p.CommandRunning || p.AgentResultID != "" {
		t.Fatalf("stale result or command: %+v", p)
	}
}
