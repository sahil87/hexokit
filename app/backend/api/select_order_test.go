package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hexokit/internal/sessions"
	"hexokit/internal/tmux"
)

func TestSelectCoordinator_DropsOutOfOrderClientSeqAndAdvancesRev(t *testing.T) {
	coord := newSelectCoordinator()
	if coord.Epoch() == "" {
		t.Fatal("expected non-empty select epoch")
	}
	if got := coord.CurrentRev("srv"); got != 0 {
		t.Fatalf("initial CurrentRev = %d, want 0", got)
	}

	var executed []string
	active, rev, epoch, superseded, err := coord.Run("srv", "tab-1", 2, func() (string, error) {
		executed = append(executed, "@5")
		return "@5", nil
	})
	if err != nil || superseded {
		t.Fatalf("seq=2 failed: err=%v superseded=%v", err, superseded)
	}
	if active != "@5" || rev != 1 || epoch != coord.Epoch() {
		t.Fatalf("seq=2 got active=%q rev=%d epoch=%q", active, rev, epoch)
	}

	// Delayed out-of-order request (seq=1 < 2) from the SAME tab must be dropped
	// without executing tmux select-window.
	_, revStale, epochStale, supersededStale, errStale := coord.Run("srv", "tab-1", 1, func() (string, error) {
		executed = append(executed, "@6-MUST-NOT-RUN")
		return "@6", nil
	})
	if errStale != nil {
		t.Fatalf("stale seq=1 returned error: %v", errStale)
	}
	if !supersededStale || revStale != 1 || epochStale != coord.Epoch() {
		t.Fatalf("stale seq=1 got superseded=%v rev=%d epoch=%q, want true/1/%q", supersededStale, revStale, epochStale, coord.Epoch())
	}
	if len(executed) != 1 || executed[0] != "@5" {
		t.Fatalf("executed = %v, want [@5]", executed)
	}

	// Another browser tab (tab-2) with seq=1 is independent and MUST execute.
	active2, rev2, _, superseded2, err2 := coord.Run("srv", "tab-2", 1, func() (string, error) {
		executed = append(executed, "@9")
		return "@9", nil
	})
	if err2 != nil || superseded2 || active2 != "@9" || rev2 != 2 {
		t.Fatalf("tab-2 seq=1 got active=%q rev=%d superseded=%v err=%v", active2, rev2, superseded2, err2)
	}
}

func TestHandleWindowSelect_OutOfOrderBodyAndCausalRev(t *testing.T) {
	ops := &mockTmuxOps{
		resolveWindowSessionResult: "work",
		activeWindowIDResult:       "@5",
	}
	router := newTestRouter(&mockSessionFetcher{}, ops)

	postSelect := func(windowID, body string) map[string]any {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/windows/"+windowID+"/select?server=srv", strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("select %s status = %d, body = %s", windowID, rec.Code, rec.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		return out
	}

	// Newer request (clientSeq=2) lands first and selects @5.
	r1 := postSelect("@5", `{"clientId":"viewer-a","clientSeq":2}`)
	if r1["activeWindow"] != "@5" || r1["superseded"] != nil {
		t.Fatalf("r1 = %+v, want activeWindow=@5 without superseded", r1)
	}
	rev1, _ := r1["selectRev"].(float64)
	epoch1, _ := r1["selectEpoch"].(string)
	if rev1 != 1 || epoch1 == "" {
		t.Fatalf("r1 selectRev=%v selectEpoch=%q, want 1 and non-empty", r1["selectRev"], epoch1)
	}
	if !ops.selectWindowInSessionCalled || ops.selectWindowInSessionWindowID != "@5" {
		t.Fatalf("called=%v lastSelectWindow=%q, want true/@5", ops.selectWindowInSessionCalled, ops.selectWindowInSessionWindowID)
	}

	// Delayed earlier request (clientSeq=1) from the same viewer must NOT roll back tmux.
	ops.selectWindowInSessionCalled = false
	r2 := postSelect("@6", `{"clientId":"viewer-a","clientSeq":1}`)
	if r2["superseded"] != true || r2["selectRev"] != float64(1) || r2["selectEpoch"] != epoch1 {
		t.Fatalf("r2 = %+v, want superseded=true rev=1 epoch=%q", r2, epoch1)
	}
	if ops.selectWindowInSessionCalled || ops.selectWindowInSessionWindowID != "@5" {
		t.Fatalf("stale request mutated tmux: called=%v lastSelectWindow=%q", ops.selectWindowInSessionCalled, ops.selectWindowInSessionWindowID)
	}

	// Body-less legacy/CLI caller continues to work and bumps selectRev.
	ops.activeWindowIDResult = "@7"
	r3 := postSelect("@7", "")
	if r3["activeWindow"] != "@7" || r3["selectRev"] != float64(2) || r3["selectEpoch"] != epoch1 {
		t.Fatalf("r3 = %+v, want activeWindow=@7 rev=2 epoch=%q", r3, epoch1)
	}
	if !ops.selectWindowInSessionCalled || ops.selectWindowInSessionWindowID != "@7" {
		t.Fatalf("legacy body-less select did not execute: called=%v win=%q", ops.selectWindowInSessionCalled, ops.selectWindowInSessionWindowID)
	}
}

func TestSSEHub_PollTagsSelectRevAndReemitsOnRevAdvance(t *testing.T) {
	coord := newSelectCoordinator()
	fetcher := &mockSessionFetcher{
		result: []sessions.ProjectSession{
			{
				Name: "work",
				Windows: []tmux.WindowInfo{
					{WindowID: "@5", Index: 0, Name: "hostA", IsActiveWindow: true},
					{WindowID: "@6", Index: 1, Name: "hostB", IsActiveWindow: false},
				},
			},
		},
	}
	hub := newSSEHub(fetcher, nil, nil, nil)
	hub.selectCoord = coord

	ch := make(chan hubEvent, 8)
	hub.mu.Lock()
	hub.clients["srv"] = []*sseClient{{ch: ch, server: "srv", expanded: map[string]bool{}}}
	hub.mu.Unlock()

	// First poll at selectRev=0 MUST explicitly emit "selectRev":0 on the wire
	// (never omitted via zero-value omitempty) so clients enforce causal 0 -> 1 ordering.
	hub.pollServerUnit(context.Background(), "srv", true)
	ev1 := <-ch
	raw1 := string(ev1.renderEnvelope())
	if !strings.Contains(raw1, `"selectRev":0`) {
		t.Fatalf("frame1 wire JSON missing explicit selectRev:0: %s", raw1)
	}
	var frame1 eventFrame
	if err := json.Unmarshal([]byte(raw1), &frame1); err != nil {
		t.Fatalf("unmarshal frame1: %v", err)
	}
	if frame1.Type != "sessions" || frame1.SelectRev == nil || *frame1.SelectRev != 0 || frame1.SelectEpoch != coord.Epoch() {
		t.Fatalf("frame1 = %+v, want sessions rev=0 epoch=%q", frame1, coord.Epoch())
	}

	// Subscribe replays the cached sessions event AND sends ack — both at selectRev=0
	// MUST explicitly emit "selectRev":0 and "selectEpoch" on the wire.
	sc := &stateConn{ch: make(chan hubEvent, 4), connID: "c-ack", subs: map[string]*sseClient{}}
	hub.stateSubscribe(sc, clientMsg{Op: opSubscribe, Kind: kindServer, Key: "srv", Req: 42})
	replayEv := <-sc.ch
	replayRaw := string(replayEv.renderEnvelope())
	if !strings.Contains(replayRaw, `"op":"event"`) || !strings.Contains(replayRaw, `"selectRev":0`) || !strings.Contains(replayRaw, `"selectEpoch":"`+coord.Epoch()+`"`) {
		t.Fatalf("replay wire JSON missing explicit selectRev:0 / selectEpoch: %s", replayRaw)
	}
	ackEv := <-sc.ch
	ackRaw := string(ackEv.renderEnvelope())
	if !strings.Contains(ackRaw, `"op":"ack"`) || !strings.Contains(ackRaw, `"selectRev":0`) || !strings.Contains(ackRaw, `"selectEpoch":"`+coord.Epoch()+`"`) {
		t.Fatalf("ack wire JSON missing explicit selectRev:0 / selectEpoch: %s", ackRaw)
	}

	// Non-session events omit selectRev on the wire.
	nonSessionRaw := string(hubEvent{kind: kindServer, typ: "session-order", key: "srv", data: `{}`}.renderEnvelope())
	if strings.Contains(nonSessionRaw, `"selectRev"`) {
		t.Fatalf("non-session frame unexpectedly carried selectRev: %s", nonSessionRaw)
	}

	// Simulate rapid A -> B -> A where tmux returns to @5 (identical sessionsDedupKey!)
	// while selectRev advances to 2 and cache is invalidated.
	_, _, _, _, _ = coord.Run("srv", "c1", 1, func() (string, error) { return "@6", nil })
	_, _, _, _, _ = coord.Run("srv", "c1", 2, func() (string, error) { return "@5", nil })
	hub.invalidateServerCache("srv")

	// Next poll MUST emit even though sessionsDedupKey is identical so the
	// client receives causal confirmation at selectRev=2.
	hub.pollServerUnit(context.Background(), "srv", false)
	select {
	case ev2 := <-ch:
		var frame2 eventFrame
		if err := json.Unmarshal(ev2.renderEnvelope(), &frame2); err != nil {
			t.Fatalf("unmarshal frame2: %v", err)
		}
		if frame2.SelectRev == nil || *frame2.SelectRev != 2 || frame2.SelectEpoch != coord.Epoch() {
			t.Fatalf("frame2 = %+v, want rev=2 epoch=%q", frame2, coord.Epoch())
		}
	default:
		t.Fatal("expected sessions frame when selectRev advanced despite identical dedup key")
	}

	// Reaping removes per-server coordinator state.
	hub.mu.Lock()
	hub.reapServerLocked("srv")
	hub.mu.Unlock()
	if got := coord.CurrentRev("srv"); got != 0 {
		t.Fatalf("CurrentRev after reap = %d, want 0", got)
	}
}
