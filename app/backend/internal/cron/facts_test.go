package cron

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"

	"hexokit/internal/tmux"
)

// fakeTmux records every call (per server) so tests can pin which servers were
// touched — the dead-server "zero tmux commands" property.
type fakeTmux struct {
	calls    []string // "method server ..."
	sessions map[string][]tmux.SessionInfo
	windows  map[string]map[string][]tmux.WindowInfo // server → session → windows
	panes    map[string]map[string]tmux.PaneFacts    // server → paneID → facts
	alive    map[string]map[string]bool              // server → paneID → alive
	agent    map[string]map[string]string            // server → windowID → agent pane
	runWins  map[string][]tmux.RunWindow             // server → live run windows
	killErr  error
}

func newFakeTmux() *fakeTmux {
	return &fakeTmux{
		sessions: map[string][]tmux.SessionInfo{},
		windows:  map[string]map[string][]tmux.WindowInfo{},
		panes:    map[string]map[string]tmux.PaneFacts{},
		alive:    map[string]map[string]bool{},
		agent:    map[string]map[string]string{},
		runWins:  map[string][]tmux.RunWindow{},
	}
}

func (f *fakeTmux) ListSessions(ctx context.Context, server string) ([]tmux.SessionInfo, error) {
	f.calls = append(f.calls, "ListSessions "+server)
	return f.sessions[server], nil
}

func (f *fakeTmux) ListWindows(ctx context.Context, session, server string) ([]tmux.WindowInfo, error) {
	f.calls = append(f.calls, "ListWindows "+server+" "+session)
	return f.windows[server][session], nil
}

func (f *fakeTmux) ResolveAgentPane(ctx context.Context, windowTarget, server string) (string, error) {
	f.calls = append(f.calls, "ResolveAgentPane "+server+" "+windowTarget)
	if p, ok := f.agent[server][windowTarget]; ok {
		return p, nil
	}
	return "", errors.New("no agent pane for " + windowTarget)
}

func (f *fakeTmux) PaneFacts(ctx context.Context, paneID, server string) (tmux.PaneFacts, error) {
	f.calls = append(f.calls, "PaneFacts "+server+" "+paneID)
	if pf, ok := f.panes[server][paneID]; ok {
		return pf, nil
	}
	return tmux.PaneFacts{}, errors.New("can't find pane " + paneID)
}

func (f *fakeTmux) PaneExists(ctx context.Context, paneID, server string) (bool, error) {
	f.calls = append(f.calls, "PaneExists "+server+" "+paneID)
	return f.alive[server][paneID], nil
}

func (f *fakeTmux) KillWindow(_ context.Context, windowID, server string) error {
	f.calls = append(f.calls, "KillWindow "+server+" "+windowID)
	return f.killErr
}

func (f *fakeTmux) ListRunWindows(ctx context.Context, server string) ([]tmux.RunWindow, error) {
	f.calls = append(f.calls, "ListRunWindows "+server)
	return f.runWins[server], nil
}

func (f *fakeTmux) callsFor(server string) int {
	n := 0
	for _, c := range f.calls {
		if len(c) > len(server) && c[len(c)-len(server):] == server || containsCall(c, server) {
			n++
		}
	}
	return n
}

func containsCall(call, server string) bool {
	for _, m := range []string{"ListSessions ", "ListWindows ", "ResolveAgentPane ", "PaneFacts ", "PaneExists ", "ListRunWindows ", "KillWindow "} {
		if len(call) > len(m)+len(server) && call[:len(m)] == m && call[len(m):len(m)+len(server)] == server {
			return true
		}
	}
	return false
}

func factsEntries() []Entry {
	return []Entry{
		{ID: "role", Target: Target{Kind: TargetRole, Role: RoleOperator}},
		{ID: "sess", Target: Target{Kind: TargetSession, Session: "4fe2"}},
		{ID: "pane", Target: Target{Kind: TargetPane, Pane: "%42"}},
		{ID: "dead", Target: Target{Kind: TargetPane, Pane: "%99"}},
		{ID: "gone", Target: Target{Kind: TargetSession, Session: "no-such"}},
		{ID: "badrole", Target: Target{Kind: TargetRole, Role: "wizard"}},
	}
}

// TestGatherFactsResolution covers R16: role targets resolve via the
// @rk_win_role radio (operator window → agent pane), session targets via the
// @rk_pane_agent_session carrier, pane targets by liveness; unresolvable
// targets produce skip diagnostics, not errors.
func TestGatherFactsResolution(t *testing.T) {
	fk := newFakeTmux()
	fk.sessions["dev"] = []tmux.SessionInfo{{Name: "work"}, {Name: tmux.OperatorSessionName}}
	fk.windows["dev"] = map[string][]tmux.WindowInfo{
		"work": {{
			WindowID: "@5",
			Panes: []tmux.PaneInfo{
				{PaneID: "%10", AgentState: tmux.AgentStateIdle, AgentSessionRef: "4fe2"},
				{PaneID: "%11"},
			},
		}},
		tmux.OperatorSessionName: {{
			WindowID: "@9",
			Role:     RoleOperator,
			Panes:    []tmux.PaneInfo{{PaneID: "%12", AgentState: tmux.AgentStateIdle}},
		}},
	}
	fk.agent["dev"] = map[string]string{"@9": "%12"}
	fk.panes["dev"] = map[string]tmux.PaneFacts{
		"%12": {AgentState: tmux.AgentStateIdle, AgentStateEpoch: 1700000000},
		"%10": {AgentState: tmux.AgentStateIdle, AgentStateEpoch: 1700001000},
		"%42": {AgentState: tmux.AgentStateActive, AgentStateEpoch: 1700002000},
	}
	fk.alive["dev"] = map[string]bool{"%42": true, "%99": false}

	out := GatherFacts(context.Background(), "dev", factsEntries(), fk, nil)

	role := out.Targets["role"]
	if !role.Resolved() || role.PaneID != "%12" || role.StateEpoch != 1700000000 {
		t.Errorf("role target = %+v, want %%12 epoch 1700000000", role)
	}
	if role.WindowID != "@9" || role.WindowPanes != 1 {
		t.Errorf("role window facts = %+v, want @9 with 1 pane", role)
	}
	sess := out.Targets["sess"]
	if !sess.Resolved() || sess.PaneID != "%10" || sess.StateEpoch != 1700001000 {
		t.Errorf("session target = %+v, want %%10 epoch 1700001000", sess)
	}
	pane := out.Targets["pane"]
	if !pane.Resolved() || pane.PaneID != "%42" || pane.AgentState != tmux.AgentStateActive {
		t.Errorf("pane target = %+v", pane)
	}
	if sess.WindowID != "" || sess.WindowPanes != 0 || pane.WindowID != "" || pane.WindowPanes != 0 {
		t.Errorf("non-role targets carry window facts: session=%+v pane=%+v", sess, pane)
	}

	for _, id := range []string{"dead", "gone", "badrole"} {
		if out.Targets[id].Resolved() {
			t.Errorf("%s should be unresolved: %+v", id, out.Targets[id])
		}
	}
	var diags int
	for _, d := range out.Diags {
		if d.Reason == "target-unresolved" {
			diags++
		}
	}
	if diags != 3 {
		t.Errorf("diags = %v, want 3 target-unresolved", out.Diags)
	}
}

// TestGatherFactsFingerprint: the server agent-state map covers every pane
// with a known agent state; its rendering is sorted and stable.
func TestGatherFactsFingerprint(t *testing.T) {
	fk := newFakeTmux()
	fk.sessions["dev"] = []tmux.SessionInfo{{Name: "work"}}
	fk.windows["dev"] = map[string][]tmux.WindowInfo{
		"work": {{
			WindowID: "@5",
			Panes: []tmux.PaneInfo{
				{PaneID: "%10", AgentState: tmux.AgentStateIdle},
				{PaneID: "%11", AgentState: tmux.AgentStateActive},
				{PaneID: "%12"}, // unknown state — excluded
			},
		}},
	}
	out := GatherFacts(context.Background(), "dev", nil, fk, nil)
	if want := "%10=idle\n%11=active\n"; Fingerprint(out.States) != want {
		t.Errorf("fingerprint = %q, want %q", Fingerprint(out.States), want)
	}
	if _, present := out.States["%12"]; present {
		t.Error("pane with an unknown state should be absent from States")
	}
}

// TestGatherFactsNoOperatorWindow: a role target on a server without an
// operator window is unresolvable, not an error.
func TestGatherFactsNoOperatorWindow(t *testing.T) {
	fk := newFakeTmux()
	fk.sessions["dev"] = []tmux.SessionInfo{{Name: "work"}}
	fk.windows["dev"] = map[string][]tmux.WindowInfo{
		"work": {{WindowID: "@5"}},
	}
	out := GatherFacts(context.Background(), "dev",
		[]Entry{{ID: "role", Target: Target{Kind: TargetRole, Role: RoleOperator}}}, fk, nil)
	if out.Targets["role"].Resolved() {
		t.Error("role target resolved without an operator window")
	}
	if len(out.Diags) != 1 || out.Diags[0].Reason != "target-unresolved" {
		t.Errorf("diags = %+v", out.Diags)
	}
}

// TestGatherFactsEnumerationFailure: a session enumeration error degrades to
// diagnostics + empty facts, never an error return.
func TestGatherFactsEnumerationFailure(t *testing.T) {
	fk := newFakeTmux()
	// No sessions registered: ListSessions returns nil — the server enumerates
	// empty. Targets are unresolvable but nothing errors.
	out := GatherFacts(context.Background(), "dev", factsEntries(), fk, nil)
	if len(out.States) != 0 {
		t.Errorf("states = %v, want empty", out.States)
	}
	if out.Targets["role"].Resolved() || out.Targets["sess"].Resolved() {
		t.Errorf("targets resolved on an empty server: %+v", out.Targets)
	}
}

// TestGatherFactsAnyRole: role targets accept any @rk_win_role value — a
// window stamped `reviewer` resolves a `role: reviewer` entry to that
// window's agent pane; a role with no carrier reads unresolved with the
// role-naming diagnostic.
func TestGatherFactsAnyRole(t *testing.T) {
	fk := newFakeTmux()
	fk.sessions["dev"] = []tmux.SessionInfo{{Name: "work"}}
	fk.windows["dev"] = map[string][]tmux.WindowInfo{
		"work": {{
			WindowID: "@5",
			Role:     "reviewer",
			Panes:    []tmux.PaneInfo{{PaneID: "%20", AgentState: tmux.AgentStateIdle}},
		}},
	}
	fk.agent["dev"] = map[string]string{"@5": "%20"}
	fk.panes["dev"] = map[string]tmux.PaneFacts{
		"%20": {AgentState: tmux.AgentStateIdle, AgentStateEpoch: 1700000000},
	}

	entries := []Entry{
		{ID: "rev", Target: Target{Kind: TargetRole, Role: "reviewer"}},
		{ID: "none", Target: Target{Kind: TargetRole, Role: "wizard"}},
	}
	out := GatherFacts(context.Background(), "dev", entries, fk, nil)

	rev := out.Targets["rev"]
	if !rev.Resolved() || rev.PaneID != "%20" || rev.StateEpoch != 1700000000 {
		t.Errorf("reviewer role target = %+v, want %%20 epoch 1700000000", rev)
	}
	none := out.Targets["none"]
	if none.Resolved() {
		t.Errorf("un-carried role resolved: %+v", none)
	}
	if none.Unresolved != "no window carries role wizard" {
		t.Errorf("unresolved detail = %q, want the role-naming form", none.Unresolved)
	}
	var sawDiag bool
	for _, d := range out.Diags {
		if d.EntryID == "none" && d.Reason == "target-unresolved" && d.Detail == "no window carries role wizard" {
			sawDiag = true
		}
	}
	if !sawDiag {
		t.Errorf("diags = %+v, want the no-window-carries diagnostic for wizard", out.Diags)
	}
}

func TestGatherFactsLocalStoredRole(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is required to exercise parsed window roles")
	}
	const server, session, role = "rk-test-cron-role", "work", "reviewer"
	// A long TMPDIR can put the tmux socket past the Unix socket path limit.
	socketRoot, err := os.MkdirTemp("/tmp", "rk")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(socketRoot); err != nil {
			t.Errorf("remove isolated tmux socket root: %v", err)
		}
	})
	t.Setenv("TMUX_TMPDIR", socketRoot)
	window, _, err := tmux.CreateSessionForRestore(session, role, t.TempDir(), server)
	if err != nil {
		t.Fatalf("create isolated tmux session: %v", err)
	}
	t.Cleanup(func() {
		if err := tmux.KillServer(server); err != nil {
			t.Errorf("clean up isolated tmux server: %v", err)
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := tmux.SetWindowOption(ctx, window, server, tmux.RoleOption, role); err != nil {
		t.Fatal(err)
	}
	windows, err := tmux.ListWindows(ctx, session, server)
	if err != nil || len(windows) != 1 || len(windows[0].Panes) != 1 {
		t.Fatalf("parsed windows = %+v, err = %v", windows, err)
	}
	if w := windows[0]; w.Role != "" || w.StoredRole() != role {
		t.Fatalf("parsed Role = %q, StoredRole() = %q", w.Role, w.StoredRole())
	}
	entry := Entry{ID: "rev", Target: Target{Kind: TargetRole, Role: role}}
	facts := GatherFactsLive(ctx, server, []Entry{entry})
	got, ok := facts.Targets[entry.ID]
	if !ok || !got.Resolved() || got.PaneID != windows[0].Panes[0].PaneID {
		t.Fatalf("target facts = %+v, diagnostics = %+v", got, facts.Diags)
	}
}

func TestGatherFactsForeignTargets(t *testing.T) {
	fk := newFakeTmux()
	fk.sessions["work"] = []tmux.SessionInfo{{Name: "work"}}
	fk.windows["work"] = map[string][]tmux.WindowInfo{
		"work": {{Panes: []tmux.PaneInfo{{PaneID: "%4", AgentState: tmux.AgentStateActive}}}},
	}
	fk.sessions["home"] = []tmux.SessionInfo{{Name: "home"}}
	fk.windows["home"] = map[string][]tmux.WindowInfo{
		"home": {{
			WindowID: "@1",
			Role:     "conductor",
			Panes:    []tmux.PaneInfo{{PaneID: "%4", AgentSessionRef: "ref", AgentState: tmux.AgentStateIdle}},
		}},
	}
	fk.agent["home"] = map[string]string{"@1": "%4"}
	fk.alive["home"] = map[string]bool{"%4": true}
	fk.panes["home"] = map[string]tmux.PaneFacts{"%4": {AgentState: tmux.AgentStateIdle, AgentStateEpoch: 123}}
	entries := []Entry{
		{ID: "role", Target: Target{Kind: TargetRole, Role: "conductor", Server: "home"}},
		{ID: "session", Target: Target{Kind: TargetSession, Session: "ref", Server: "home"}},
		{ID: "pane", Target: Target{Kind: TargetPane, Pane: "%4", Server: "home"}},
		{ID: "gone", Target: Target{Kind: TargetPane, Pane: "%4", Server: "gone"}},
	}
	out := GatherFacts(context.Background(), "work", entries, fk, map[string]bool{"work": true, "home": true})
	for _, e := range entries[:3] {
		want := TargetFacts{PaneID: "%4", AgentState: tmux.AgentStateIdle, StateEpoch: 123}
		if e.Target.Kind == TargetRole {
			want.WindowID, want.WindowPanes = "@1", 1
		}
		if got := out.Targets[e.ID]; got != want {
			t.Errorf("%s facts = %+v, want %+v", e.ID, got, want)
		}
	}
	if len(out.States) != 1 || out.States["%4"] != tmux.AgentStateActive.String() {
		t.Errorf("entry server states = %v", out.States)
	}
	const detail = "target server gone is not live"
	if got := out.Targets["gone"].Unresolved; got != detail {
		t.Errorf("gone target = %q, want %q", got, detail)
	}
	wantDiag := Diagnostic{Server: "work", EntryID: "gone", Reason: "target-unresolved", Detail: detail}
	if len(out.Diags) != 1 || out.Diags[0] != wantDiag {
		t.Errorf("diagnostics = %+v, want %+v", out.Diags, wantDiag)
	}
	if got := fk.callsFor("gone"); got != 0 {
		t.Errorf("called dead target server %d times: %v", got, fk.calls)
	}
	var sessions int
	for _, call := range fk.calls {
		if call == "ListSessions home" {
			sessions++
		}
	}
	if sessions != 1 {
		t.Errorf("home enumerations = %d, want 1 (%v)", sessions, fk.calls)
	}
}

func TestGatherFactsLiveDiscoversOnlyForForeignTargets(t *testing.T) {
	fk := newFakeTmux()
	fk.alive["work"] = map[string]bool{"%4": true}
	fk.panes["work"] = map[string]tmux.PaneFacts{"%4": {AgentState: tmux.AgentStateIdle}}
	calls := 0
	list := func(context.Context) ([]string, error) {
		calls++
		return []string{"home"}, errors.New("discovery failed")
	}
	entries := []Entry{{ID: "local", Target: Target{Kind: TargetPane, Pane: "%4", Server: "work"}}}
	out := gatherFactsLive(context.Background(), "work", entries, fk, list)
	if calls != 0 || !out.Targets["local"].Resolved() {
		t.Fatalf("local facts = %+v, discovery calls = %d", out, calls)
	}
	entries = append(entries,
		Entry{ID: "foreign", Target: Target{Kind: TargetPane, Pane: "%4", Server: "home"}},
		Entry{ID: "other", Target: Target{Kind: TargetPane, Pane: "%4", Server: "other"}},
	)
	out = gatherFactsLive(context.Background(), "work", entries, fk, list)
	if calls != 1 || out.Targets["foreign"].Unresolved != "target server home is not live" ||
		out.Targets["other"].Resolved() || fk.callsFor("home") != 0 || fk.callsFor("other") != 0 {
		t.Fatalf("facts = %+v, discovery calls = %d, tmux calls = %v", out, calls, fk.calls)
	}
}
