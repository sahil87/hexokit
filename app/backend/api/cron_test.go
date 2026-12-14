package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"hexokit/internal/cron"
	"hexokit/internal/tmux"
)

// cron_test.go — table-driven HTTP round-trips for the five /api/cron routes
// against a directly-built Server (the newWakeSeamServer pattern). The cron
// state root is redirected per test via XDG_STATE_HOME; the facts seam
// (cronFactsFn) is stubbed so no live tmux server is touched. Wake assertions
// share the sessions_test.go seam helpers: a successful mutation must drive a
// fresh FetchSessions pass, a rejected one must not.

// setupCronState redirects the cron state root into a temp dir and returns it.
func setupCronState(t *testing.T) string {
	t.Helper()
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	dir := filepath.Join(state, "hexokit", "cron")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

// writeCronEntries writes a server entry file verbatim (fixtures may include
// deliberately corrupt entries — LoadEntries is the tolerant reader).
func writeCronEntries(t *testing.T, dir, slug, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, slug+".yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// loadCronEntries reads back the persisted intent for assertions.
func loadCronEntries(t *testing.T, dir, slug string) []cron.Entry {
	t.Helper()
	path, err := cron.EntriesPath(dir, slug)
	if err != nil {
		t.Fatal(err)
	}
	entries, diags := cron.LoadEntries(path)
	if len(diags) > 0 {
		t.Fatalf("unexpected load diagnostics: %+v", diags)
	}
	return entries
}

// cronFactsStub is the resolved-target fixture seam for GET /api/cron.
func cronFactsStub(targets map[string]cron.TargetFacts) func(context.Context, string, []cron.Entry) cron.ServerFacts {
	return func(_ context.Context, _ string, _ []cron.Entry) cron.ServerFacts {
		return cron.ServerFacts{Targets: targets}
	}
}

func TestCronList(t *testing.T) {
	const T = int64(1_700_000_000)

	t.Run("absent entry file yields an empty list, never 404", func(t *testing.T) {
		setupCronState(t)
		server, _ := newWakeSeamServer(t, &mockTmuxOps{})
		router := server.buildRouter()
		req := httptest.NewRequest(http.MethodGet, "/api/cron?server=default", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		var body struct {
			Entries []cronEntryJSON `json:"entries"`
		}
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if len(body.Entries) != 0 {
			t.Fatalf("entries = %+v, want empty", body.Entries)
		}
	})

	t.Run("valid entries carry derived facts; a corrupt entry is skipped", func(t *testing.T) {
		dir := setupCronState(t)
		writeCronEntries(t, dir, "default", `entries:
  - id: b1cd
    name: operator tick
    schedule: {kind: backoff, min: 60s, max: 30m}
    target: {kind: role, role: operator}
    payload: tick
    deliver: immediate
    if_absent: respawn
    pinned: true
  - id: e2fg
    name: hourly
    schedule: {kind: every, interval: 1h}
    target: {kind: session, session: s1}
    payload: ping
  - id: zz99
    schedule: {kind: bogonic}
    target: {kind: role, role: operator}
    payload: skipped
`)
		// Delivery log: b1cd at T+60s and T+180s (the anchor-join worked
		// scenario), e2fg at T.
		log := strings.Join([]string{
			`{"ts":` + jsonNumber(T+60) + `,"entry":"b1cd","target":"%5","reason":"schedule","outcome":"delivered"}`,
			`{"ts":` + jsonNumber(T+180) + `,"entry":"b1cd","target":"%5","reason":"schedule","outcome":"delivered"}`,
			`{"ts":` + jsonNumber(T) + `,"entry":"e2fg","target":"%6","reason":"schedule","outcome":"delivered"}`,
		}, "\n") + "\n"
		if err := os.WriteFile(filepath.Join(dir, "default.log"), []byte(log), 0o600); err != nil {
			t.Fatal(err)
		}

		server, _ := newWakeSeamServer(t, &mockTmuxOps{})
		server.cronFactsFn = cronFactsStub(map[string]cron.TargetFacts{
			// b1cd: raw idle epoch 5s after its newest delivery (attributed).
			"b1cd": {PaneID: "%5", AgentState: "idle", StateEpoch: T + 185},
			"e2fg": {PaneID: "%6", AgentState: "idle", StateEpoch: T},
		})
		router := server.buildRouter()
		req := httptest.NewRequest(http.MethodGet, "/api/cron?server=default", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		var body struct {
			Entries []cronEntryJSON `json:"entries"`
		}
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if len(body.Entries) != 2 {
			t.Fatalf("entries = %d, want 2 (corrupt entry skipped): %+v", len(body.Entries), body.Entries)
		}
		byID := map[string]cronEntryJSON{}
		for _, e := range body.Entries {
			byID[e.ID] = e
		}
		b := byID["b1cd"]
		if b.Name != "operator tick" || b.Schedule.Kind != "backoff" || b.Schedule.Min != "1m0s" || !b.Pinned || b.Muted {
			t.Errorf("b1cd intent fields wrong: %+v", b)
		}
		if b.Target.Kind != "role" || b.Target.Role != "operator" || b.Deliver != "immediate" || b.IfAbsent != "respawn" {
			t.Errorf("b1cd target/policy fields wrong: %+v", b)
		}
		if b.Rung != 3 || b.NextFire != T+420 || b.LastFired != T+180 || b.Orphaned {
			t.Errorf("b1cd derived fields wrong: rung=%d nextFire=%d lastFired=%d orphaned=%v (want 3/%d/%d/false)",
				b.Rung, b.NextFire, b.LastFired, b.Orphaned, T+420, T+180)
		}
		e := byID["e2fg"]
		if e.NextFire != T+3600 || e.Rung != 0 || e.LastFired != T || e.Orphaned {
			t.Errorf("e2fg derived fields wrong: %+v (want nextFire %d, rung 0, lastFired %d, orphaned false)", e, T+3600, T)
		}
	})

	t.Run("an entry whose target fails resolution reports orphaned", func(t *testing.T) {
		dir := setupCronState(t)
		writeCronEntries(t, dir, "default", `entries:
  - id: o3hi
    schedule: {kind: backoff, min: 60s, max: 30m}
    target: {kind: role, role: operator}
    payload: tick
`)
		server, _ := newWakeSeamServer(t, &mockTmuxOps{})
		server.cronFactsFn = cronFactsStub(map[string]cron.TargetFacts{
			"o3hi": {Unresolved: "no window carries role operator"},
		})
		router := server.buildRouter()
		req := httptest.NewRequest(http.MethodGet, "/api/cron?server=default", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
		}
		var body struct {
			Entries []cronEntryJSON `json:"entries"`
		}
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if len(body.Entries) != 1 || !body.Entries[0].Orphaned {
			t.Fatalf("want one orphaned entry, got %+v", body.Entries)
		}
		if body.Entries[0].NextFire != 0 {
			t.Errorf("orphaned backoff entry nextFire = %d, want unset (anchor unknowable)", body.Entries[0].NextFire)
		}
		// Role entries are never GC subjects: the orphan streak stays zero
		// even while the entry is orphaned.
		if body.Entries[0].OrphanedSince != 0 || body.Entries[0].ExpiresAt != 0 {
			t.Errorf("role entry orphanedSince/expiresAt = %d/%d, want 0/0",
				body.Entries[0].OrphanedSince, body.Entries[0].ExpiresAt)
		}
	})

	t.Run("an orphaned unpinned session entry carries the orphan streak", func(t *testing.T) {
		dir := setupCronState(t)
		writeCronEntries(t, dir, "default", `entries:
  - id: s5jk
    schedule: {kind: every, interval: 1h}
    target: {kind: session, session: 4fe2}
    payload: sweep
`)
		log := strings.Join([]string{
			`{"ts":` + jsonNumber(T) + `,"entry":"s5jk","target":"4fe2","reason":"schedule","outcome":"delivered"}`,
			`{"ts":` + jsonNumber(T+600) + `,"entry":"s5jk","target":"4fe2","reason":"schedule","outcome":"skipped-absent"}`,
		}, "\n") + "\n"
		if err := os.WriteFile(filepath.Join(dir, "default.log"), []byte(log), 0o600); err != nil {
			t.Fatal(err)
		}

		server, _ := newWakeSeamServer(t, &mockTmuxOps{})
		server.cronFactsFn = cronFactsStub(map[string]cron.TargetFacts{
			"s5jk": {Unresolved: "no pane stamped with session 4fe2"},
		})
		router := server.buildRouter()
		req := httptest.NewRequest(http.MethodGet, "/api/cron?server=default", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
		}
		var body struct {
			Entries []cronEntryJSON `json:"entries"`
		}
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if len(body.Entries) != 1 || !body.Entries[0].Orphaned {
			t.Fatalf("want one orphaned entry, got %+v", body.Entries)
		}
		if body.Entries[0].OrphanedSince != T+600 {
			t.Errorf("orphanedSince = %d, want %d (the oldest line after the newest resolved line)",
				body.Entries[0].OrphanedSince, T+600)
		}
		if want := T + 600 + int64(cron.OrphanTTL/time.Second); body.Entries[0].ExpiresAt != want {
			t.Errorf("expiresAt = %d, want %d (orphanedSince + OrphanTTL)", body.Entries[0].ExpiresAt, want)
		}
	})

	t.Run("missing facts report orphaned, never resolved", func(t *testing.T) {
		dir := setupCronState(t)
		writeCronEntries(t, dir, "default", `entries:
  - id: m4no
    schedule: {kind: backoff, min: 60s, max: 30m}
    target: {kind: role, role: operator}
    payload: tick
`)
		// Nil cronFactsFn (the test-router default): no live resolution
		// happened, so the entry must not read as resolved.
		server, _ := newWakeSeamServer(t, &mockTmuxOps{})
		router := server.buildRouter()
		req := httptest.NewRequest(http.MethodGet, "/api/cron?server=default", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
		}
		var body struct {
			Entries []cronEntryJSON `json:"entries"`
		}
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if len(body.Entries) != 1 || !body.Entries[0].Orphaned {
			t.Fatalf("want one orphaned entry when facts are missing, got %+v", body.Entries)
		}
		if body.Entries[0].NextFire != 0 {
			t.Errorf("no-facts backoff entry nextFire = %d, want unset (anchor unknowable)", body.Entries[0].NextFire)
		}
	})

	t.Run("mute lease on the wire: live lease is muted+mutedUntil, an expired one is neither", func(t *testing.T) {
		dir := setupCronState(t)
		writeCronEntries(t, dir, "default", `entries:
  - id: l1ve
    schedule: {kind: every, interval: 1h}
    target: {kind: role, role: operator}
    payload: tick
    muted_until: 1700000300
  - id: xp1r
    schedule: {kind: every, interval: 1h}
    target: {kind: role, role: operator}
    payload: tick
    muted_until: 1699999900
  - id: fl4g
    schedule: {kind: every, interval: 1h}
    target: {kind: role, role: operator}
    payload: tick
    muted: true
`)
		server, _ := newWakeSeamServer(t, &mockTmuxOps{})
		server.nowFn = func() time.Time { return time.Unix(T, 0) }
		server.cronFactsFn = cronFactsStub(nil)
		router := server.buildRouter()
		req := httptest.NewRequest(http.MethodGet, "/api/cron?server=default", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		// Decode raw: key ABSENCE is the contract for an expired lease and the
		// retired schedule anchor, so a typed decode (which zero-fills) cannot
		// see it.
		var body struct {
			Entries []map[string]any `json:"entries"`
		}
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if len(body.Entries) != 3 {
			t.Fatalf("entries = %d, want 3", len(body.Entries))
		}
		byID := map[string]map[string]any{}
		for _, e := range body.Entries {
			byID[e["id"].(string)] = e
		}
		live := byID["l1ve"]
		if live["muted"] != true || live["mutedUntil"] != float64(T+300) {
			t.Errorf("live lease entry = %v, want muted:true mutedUntil:%d", live, T+300)
		}
		expired := byID["xp1r"]
		if expired["muted"] != false && expired["muted"] != nil {
			t.Errorf("expired lease entry muted = %v, want absent/false", expired["muted"])
		}
		if _, ok := expired["mutedUntil"]; ok {
			t.Errorf("expired lease entry carries mutedUntil — an expired lease must not surface: %v", expired)
		}
		flag := byID["fl4g"]
		if flag["muted"] != true {
			t.Errorf("indefinite mute entry = %v, want muted:true", flag)
		}
		if _, ok := flag["mutedUntil"]; ok {
			t.Errorf("indefinite mute entry carries mutedUntil: %v", flag)
		}
		for id, e := range byID {
			if sched, ok := e["schedule"].(map[string]any); ok {
				if _, has := sched["anchor"]; has {
					t.Errorf("entry %s schedule carries the retired anchor key: %v", id, sched)
				}
			}
		}
	})
}

func TestCronListDeliveries(t *testing.T) {
	const T = int64(1_700_000_000)

	t.Run("newest-first with names joined; a deleted entry's name is empty", func(t *testing.T) {
		dir := setupCronState(t)
		writeCronEntries(t, dir, "default", `entries:
  - id: b1cd
    name: operator tick
    schedule: {kind: every, interval: 1h}
    target: {kind: role, role: operator}
    payload: tick
`)
		log := strings.Join([]string{
			`{"ts":` + jsonNumber(T) + `,"entry":"b1cd","target":"%5","reason":"schedule","outcome":"delivered"}`,
			`{"ts":` + jsonNumber(T+60) + `,"entry":"zz99","target":"%6","reason":"schedule","outcome":"delivered"}`,
			`{"ts":` + jsonNumber(T+120) + `,"entry":"b1cd","target":"%5","reason":"wake","outcome":"failed: probe"}`,
		}, "\n") + "\n"
		if err := os.WriteFile(filepath.Join(dir, "default.log"), []byte(log), 0o600); err != nil {
			t.Fatal(err)
		}

		server, _ := newWakeSeamServer(t, &mockTmuxOps{})
		router := server.buildRouter()
		req := httptest.NewRequest(http.MethodGet, "/api/cron?server=default", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		var body struct {
			Deliveries []cronDeliveryJSON `json:"deliveries"`
		}
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if len(body.Deliveries) != 3 {
			t.Fatalf("deliveries = %+v, want 3", body.Deliveries)
		}
		wantTS := []int64{T + 120, T + 60, T}
		for i, d := range body.Deliveries {
			if d.TS != wantTS[i] {
				t.Errorf("deliveries[%d].ts = %d, want %d (newest-first)", i, d.TS, wantTS[i])
			}
		}
		newest := body.Deliveries[0]
		if newest.Entry != "b1cd" || newest.Name != "operator tick" || newest.Target != "%5" ||
			newest.Reason != "wake" || newest.Outcome != "failed: probe" {
			t.Errorf("newest delivery = %+v, want the b1cd line with its joined name", newest)
		}
		if gone := body.Deliveries[1]; gone.Entry != "zz99" || gone.Name != "" {
			t.Errorf("deleted entry's delivery = %+v, want an empty name", gone)
		}
	})

	t.Run("absent or empty log yields deliveries: [] at 200, never null", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			log  *string // nil = no log file at all
		}{
			{"absent log", nil},
			{"empty log", new(string)},
		} {
			t.Run(tc.name, func(t *testing.T) {
				dir := setupCronState(t)
				if tc.log != nil {
					if err := os.WriteFile(filepath.Join(dir, "default.log"), []byte(*tc.log), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				server, _ := newWakeSeamServer(t, &mockTmuxOps{})
				router := server.buildRouter()
				req := httptest.NewRequest(http.MethodGet, "/api/cron?server=default", nil)
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				if rec.Code != http.StatusOK {
					t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
				}
				var body struct {
					Deliveries []cronDeliveryJSON `json:"deliveries"`
				}
				if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if body.Deliveries == nil || len(body.Deliveries) != 0 {
					t.Errorf("deliveries = %+v, want a non-nil empty array (never null)", body.Deliveries)
				}
			})
		}
	})

	t.Run("the projection caps at maxCronDeliveries, keeping the newest", func(t *testing.T) {
		dir := setupCronState(t)
		var lines []string
		for i := range maxCronDeliveries + 5 {
			lines = append(lines, `{"ts":`+jsonNumber(T+int64(i))+`,"entry":"b1cd","target":"%5","reason":"schedule","outcome":"delivered"}`)
		}
		if err := os.WriteFile(filepath.Join(dir, "default.log"), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		server, _ := newWakeSeamServer(t, &mockTmuxOps{})
		router := server.buildRouter()
		req := httptest.NewRequest(http.MethodGet, "/api/cron?server=default", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		var body struct {
			Deliveries []cronDeliveryJSON `json:"deliveries"`
		}
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if len(body.Deliveries) != maxCronDeliveries {
			t.Fatalf("deliveries = %d, want the %d cap", len(body.Deliveries), maxCronDeliveries)
		}
		if body.Deliveries[0].TS != T+int64(maxCronDeliveries)+4 {
			t.Errorf("newest delivery ts = %d, want %d (the cap keeps the tail)", body.Deliveries[0].TS, T+int64(maxCronDeliveries)+4)
		}
	})
}

// jsonNumber renders an int64 for inline JSON fixture construction.
func jsonNumber(n int64) string {
	return strings.TrimSpace(string(mustJSON(n)))
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func TestWriteCronMutationErrorEntriesBusy(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"direct", cron.ErrEntriesBusy},
		{"wrapped", fmt.Errorf("updating entry: %w", cron.ErrEntriesBusy)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			writeCronMutationError(rec, tc.err, http.StatusInternalServerError)
			if rec.Code != http.StatusConflict {
				t.Fatalf("status = %d, want 409; body=%s", rec.Code, rec.Body.String())
			}
			if got := cronErrorText(t, rec); got != "cron entries busy — retry" {
				t.Errorf("error = %q, want the entry lock retry message", got)
			}
		})
	}
}

func TestCronCreateEntriesBusy(t *testing.T) {
	dir := setupCronState(t)
	lock, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	server, tracker := newWakeSeamServer(t, &mockTmuxOps{})
	before := tracker.count.Load()
	router := server.buildRouter()
	req := httptest.NewRequest(http.MethodPost, "/api/cron/create?server=default", strings.NewReader(
		`{"schedule":{"kind":"every","interval":"1h"},"target":{"kind":"role","role":"operator"},"payload":"tick"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409; body=%s", rec.Code, rec.Body.String())
	}
	if got := cronErrorText(t, rec); got != "cron entries busy — retry" {
		t.Errorf("error = %q, want the entry lock retry message", got)
	}
	if entries := loadCronEntries(t, dir, "default"); len(entries) != 0 {
		t.Errorf("persisted entries = %+v, want none", entries)
	}
	expectNoWake(t, tracker, before, "cron create entries busy")
}

func TestCronCreate(t *testing.T) {
	t.Run("valid body persists the entry, returns 201 with the assigned id, wakes the hub", func(t *testing.T) {
		dir := setupCronState(t)
		server, tracker := newWakeSeamServer(t, &mockTmuxOps{})
		before := tracker.count.Load()
		router := server.buildRouter()
		req := httptest.NewRequest(http.MethodPost, "/api/cron/create?server=default", strings.NewReader(
			`{"name":"operator tick","schedule":{"kind":"backoff","min":"60s","max":"30m"},"target":{"kind":"role","role":"operator"},"payload":"operator tick","deliver":"immediate","ifAbsent":"respawn","respawn":["rk","operator","-L","{server}"],"pinned":true}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201; body=%s", rec.Code, rec.Body.String())
		}
		var created cronEntryJSON
		if err := json.NewDecoder(rec.Body).Decode(&created); err != nil {
			t.Fatal(err)
		}
		if len(created.ID) != 4 {
			t.Errorf("created id = %q, want a 4-char id", created.ID)
		}
		if want := []string{"rk", "operator", "-L", "{server}"}; strings.Join(created.Respawn, " ") != strings.Join(want, " ") {
			t.Errorf("created respawn = %v, want %v (the body field echoes on the wire)", created.Respawn, want)
		}
		entries := loadCronEntries(t, dir, "default")
		if len(entries) != 1 {
			t.Fatalf("persisted entries = %d, want 1", len(entries))
		}
		e := entries[0]
		if e.ID != created.ID || e.Name != "operator tick" || e.Schedule.Kind != cron.ScheduleBackoff ||
			e.Schedule.Min.Duration.String() != "1m0s" || e.Target.Role != cron.RoleOperator ||
			e.Payload != "operator tick" || !e.Pinned || e.Deliver != cron.DeliverImmediate || e.IfAbsent != cron.IfAbsentRespawn {
			t.Errorf("persisted entry wrong: %+v", e)
		}
		if want := []string{"rk", "operator", "-L", "{server}"}; strings.Join(e.Respawn, " ") != strings.Join(want, " ") {
			t.Errorf("persisted respawn = %v, want %v", e.Respawn, want)
		}
		if e.CreatedBy.At == 0 {
			t.Error("created_by.at = 0, want now (the every-schedule pre-delivery anchor)")
		}
		expectWake(t, tracker, before, "cron create")
	})

	t.Run("a role target with ifAbsent respawn and no respawn command is a 400", func(t *testing.T) {
		dir := setupCronState(t)
		server, tracker := newWakeSeamServer(t, &mockTmuxOps{})
		before := tracker.count.Load()
		router := server.buildRouter()
		req := httptest.NewRequest(http.MethodPost, "/api/cron/create?server=default", strings.NewReader(
			`{"schedule":{"kind":"every","interval":"1h"},"target":{"kind":"role","role":"operator"},"payload":"tick","ifAbsent":"respawn"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "respawn command") {
			t.Errorf("body = %s, want it naming the missing respawn command", rec.Body.String())
		}
		if entries := loadCronEntries(t, dir, "default"); len(entries) != 0 {
			t.Errorf("persisted entries = %d after a rejected create, want 0", len(entries))
		}
		expectNoWake(t, tracker, before, "cron create respawn-less role respawn rejected")
	})

	t.Run("unknown deliver value is a 400 through the schema gate, persists nothing", func(t *testing.T) {
		dir := setupCronState(t)
		server, tracker := newWakeSeamServer(t, &mockTmuxOps{})
		before := tracker.count.Load()
		router := server.buildRouter()
		req := httptest.NewRequest(http.MethodPost, "/api/cron/create?server=default", strings.NewReader(
			`{"schedule":{"kind":"every","interval":"1h"},"target":{"kind":"role","role":"operator"},"payload":"nope","deliver":"bogus"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
		}
		if got := cronErrorText(t, rec); got != `unknown deliver value "bogus"` {
			t.Errorf("error = %q, want the schema's validation text", got)
		}
		if entries := loadCronEntries(t, dir, "default"); len(entries) != 0 {
			t.Errorf("persisted entries = %d after a rejected create, want 0", len(entries))
		}
		expectNoWake(t, tracker, before, "cron create bogus deliver rejected")
	})

	t.Run("invalid schedule is a 400, persists nothing, does not wake", func(t *testing.T) {
		dir := setupCronState(t)
		server, tracker := newWakeSeamServer(t, &mockTmuxOps{})
		before := tracker.count.Load()
		router := server.buildRouter()
		req := httptest.NewRequest(http.MethodPost, "/api/cron/create?server=default", strings.NewReader(
			`{"schedule":{"kind":"every"},"target":{"kind":"role","role":"operator"},"payload":"nope"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
		}
		if entries := loadCronEntries(t, dir, "default"); len(entries) != 0 {
			t.Errorf("persisted entries = %d after a rejected create, want 0", len(entries))
		}
		expectNoWake(t, tracker, before, "cron create rejected")
	})

	t.Run("unparsable duration is a 400", func(t *testing.T) {
		setupCronState(t)
		server, _ := newWakeSeamServer(t, &mockTmuxOps{})
		router := server.buildRouter()
		req := httptest.NewRequest(http.MethodPost, "/api/cron/create?server=default", strings.NewReader(
			`{"schedule":{"kind":"every","interval":"soon"},"target":{"kind":"role","role":"operator"},"payload":"nope"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
		}
	})

	t.Run("catchUp round-trips through create and GET", func(t *testing.T) {
		dir := setupCronState(t)
		server, _ := newWakeSeamServer(t, &mockTmuxOps{})
		server.cronFactsFn = cronFactsStub(nil)
		router := server.buildRouter()

		req := httptest.NewRequest(http.MethodPost, "/api/cron/create?server=default", strings.NewReader(
			`{"schedule":{"kind":"cron","expr":"0 9 * * *","catchUp":"once"},"target":{"kind":"role","role":"operator"},"payload":"standup"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201; body=%s", rec.Code, rec.Body.String())
		}
		var created cronEntryJSON
		if err := json.NewDecoder(rec.Body).Decode(&created); err != nil {
			t.Fatal(err)
		}
		if created.Schedule.CatchUp != cron.CatchUpOnce {
			t.Errorf("created catchUp = %q, want %q", created.Schedule.CatchUp, cron.CatchUpOnce)
		}
		entries := loadCronEntries(t, dir, "default")
		if len(entries) != 1 || entries[0].Schedule.CatchUp != cron.CatchUpOnce {
			t.Fatalf("persisted entries = %+v, want one with catch_up: once", entries)
		}

		req = httptest.NewRequest(http.MethodGet, "/api/cron?server=default", nil)
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		var list struct {
			Entries []cronEntryJSON `json:"entries"`
		}
		if err := json.NewDecoder(rec.Body).Decode(&list); err != nil {
			t.Fatal(err)
		}
		if len(list.Entries) != 1 || list.Entries[0].Schedule.CatchUp != cron.CatchUpOnce {
			t.Errorf("GET entries = %+v, want the catchUp echoed", list.Entries)
		}
		if list.Entries[0].NextFire == 0 {
			t.Error("GET nextFire = 0, want the cron entry's next occurrence")
		}
	})

	t.Run("bad catchUp value is a 400", func(t *testing.T) {
		dir := setupCronState(t)
		server, _ := newWakeSeamServer(t, &mockTmuxOps{})
		router := server.buildRouter()
		req := httptest.NewRequest(http.MethodPost, "/api/cron/create?server=default", strings.NewReader(
			`{"schedule":{"kind":"cron","expr":"0 9 * * *","catchUp":"always"},"target":{"kind":"role","role":"operator"},"payload":"standup"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
		}
		if entries := loadCronEntries(t, dir, "default"); len(entries) != 0 {
			t.Errorf("persisted entries = %d after a rejected create, want 0", len(entries))
		}
	})
}

// seedCronEntry persists one entry via cron.Add and returns it.
func seedCronEntry(t *testing.T, dir, slug string) cron.Entry {
	t.Helper()
	e, err := cron.Add(dir, slug, cron.Entry{
		Schedule: cron.Schedule{Kind: cron.ScheduleEvery, Interval: cron.Duration{Duration: 3600000000000}},
		Target:   cron.Target{Kind: cron.TargetRole, Role: cron.RoleOperator},
		Payload:  "seed",
	})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestCronDelete(t *testing.T) {
	t.Run("existing id deletes, 200, wakes", func(t *testing.T) {
		dir := setupCronState(t)
		seeded := seedCronEntry(t, dir, "default")
		server, tracker := newWakeSeamServer(t, &mockTmuxOps{})
		before := tracker.count.Load()
		router := server.buildRouter()
		req := httptest.NewRequest(http.MethodPost, "/api/cron/delete?server=default", strings.NewReader(`{"id":"`+seeded.ID+`"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		if entries := loadCronEntries(t, dir, "default"); len(entries) != 0 {
			t.Errorf("entries after delete = %+v, want none", entries)
		}
		expectWake(t, tracker, before, "cron delete")
	})

	t.Run("unknown id is a 404, no mutation, no wake", func(t *testing.T) {
		dir := setupCronState(t)
		seeded := seedCronEntry(t, dir, "default")
		server, tracker := newWakeSeamServer(t, &mockTmuxOps{})
		before := tracker.count.Load()
		router := server.buildRouter()
		req := httptest.NewRequest(http.MethodPost, "/api/cron/delete?server=default", strings.NewReader(`{"id":"zzzz"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404; body=%s", rec.Code, rec.Body.String())
		}
		if entries := loadCronEntries(t, dir, "default"); len(entries) != 1 || entries[0].ID != seeded.ID {
			t.Errorf("entries after failed delete = %+v, want the seeded entry untouched", entries)
		}
		expectNoWake(t, tracker, before, "cron delete unknown id")
	})
}

func TestCronMute(t *testing.T) {
	t.Run("existing id sets muted, 200, wakes", func(t *testing.T) {
		dir := setupCronState(t)
		seeded := seedCronEntry(t, dir, "default")
		server, tracker := newWakeSeamServer(t, &mockTmuxOps{})
		before := tracker.count.Load()
		router := server.buildRouter()
		req := httptest.NewRequest(http.MethodPost, "/api/cron/mute?server=default", strings.NewReader(`{"id":"`+seeded.ID+`","muted":true}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		entries := loadCronEntries(t, dir, "default")
		if len(entries) != 1 || !entries[0].Muted {
			t.Errorf("entries after mute = %+v, want the seeded entry muted", entries)
		}
		expectWake(t, tracker, before, "cron mute")
	})

	t.Run("muted with a for duration sets a lease about that far ahead", func(t *testing.T) {
		dir := setupCronState(t)
		seeded := seedCronEntry(t, dir, "default")
		server, tracker := newWakeSeamServer(t, &mockTmuxOps{})
		before := tracker.count.Load()
		router := server.buildRouter()
		start := time.Now()
		req := httptest.NewRequest(http.MethodPost, "/api/cron/mute?server=default", strings.NewReader(`{"id":"`+seeded.ID+`","muted":true,"for":"2h"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		entries := loadCronEntries(t, dir, "default")
		if len(entries) != 1 {
			t.Fatalf("entries after mute-lease = %+v, want the seeded entry", entries)
		}
		lo, hi := start.Add(2*time.Hour).Unix(), time.Now().Add(2*time.Hour).Unix()
		if entries[0].MutedUntil < lo || entries[0].MutedUntil > hi {
			t.Errorf("muted_until = %d, want within [%d, %d] (~2h ahead)", entries[0].MutedUntil, lo, hi)
		}
		if entries[0].Muted {
			t.Errorf("muted flag set alongside a lease, want cleared (a lease is a bounded mute)")
		}
		expectWake(t, tracker, before, "cron mute lease")
	})

	t.Run("unparsable for is a 400, no mutation, no wake", func(t *testing.T) {
		dir := setupCronState(t)
		seeded := seedCronEntry(t, dir, "default")
		server, tracker := newWakeSeamServer(t, &mockTmuxOps{})
		before := tracker.count.Load()
		router := server.buildRouter()
		for _, body := range []string{
			`{"id":"` + seeded.ID + `","muted":true,"for":"soon"}`,
			`{"id":"` + seeded.ID + `","muted":true,"for":"-5m"}`,
		} {
			req := httptest.NewRequest(http.MethodPost, "/api/cron/mute?server=default", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("body %s: status = %d, want 400; body=%s", body, rec.Code, rec.Body.String())
			}
		}
		entries := loadCronEntries(t, dir, "default")
		if len(entries) != 1 || entries[0].Muted || entries[0].MutedUntil != 0 {
			t.Errorf("entries after rejected mute = %+v, want the seeded entry untouched", entries)
		}
		expectNoWake(t, tracker, before, "cron mute invalid for")
	})

	t.Run("unknown id is a 404, no wake", func(t *testing.T) {
		setupCronState(t)
		server, tracker := newWakeSeamServer(t, &mockTmuxOps{})
		before := tracker.count.Load()
		router := server.buildRouter()
		req := httptest.NewRequest(http.MethodPost, "/api/cron/mute?server=default", strings.NewReader(`{"id":"zzzz","muted":true}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404; body=%s", rec.Code, rec.Body.String())
		}
		expectNoWake(t, tracker, before, "cron mute unknown id")
	})
}

// postCronPin fires one POST /api/cron/pin round-trip and returns the status.
func postCronPin(t *testing.T, router http.Handler, id string, pinned bool) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/cron/pin?server=default", strings.NewReader(
		`{"id":"`+id+`","pinned":`+strings.TrimSpace(string(mustJSON(pinned)))+`}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec.Code
}

func TestCronPin(t *testing.T) {
	t.Run("existing id sets pinned, 200 {\"ok\":true}, wakes", func(t *testing.T) {
		dir := setupCronState(t)
		seeded := seedCronEntry(t, dir, "default")
		server, tracker := newWakeSeamServer(t, &mockTmuxOps{})
		before := tracker.count.Load()
		router := server.buildRouter()
		req := httptest.NewRequest(http.MethodPost, "/api/cron/pin?server=default", strings.NewReader(`{"id":"`+seeded.ID+`","pinned":true}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		var body map[string]bool
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if !body["ok"] {
			t.Errorf("body = %v, want {\"ok\":true}", body)
		}
		entries := loadCronEntries(t, dir, "default")
		if len(entries) != 1 || !entries[0].Pinned {
			t.Errorf("entries after pin = %+v, want the seeded entry pinned", entries)
		}
		expectWake(t, tracker, before, "cron pin")
	})

	t.Run("unknown id is a 404, no mutation, no wake", func(t *testing.T) {
		dir := setupCronState(t)
		seeded := seedCronEntry(t, dir, "default")
		server, tracker := newWakeSeamServer(t, &mockTmuxOps{})
		before := tracker.count.Load()
		router := server.buildRouter()
		if code := postCronPin(t, router, "zzzz", true); code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", code)
		}
		if entries := loadCronEntries(t, dir, "default"); len(entries) != 1 || entries[0].ID != seeded.ID || entries[0].Pinned {
			t.Errorf("entries after failed pin = %+v, want the seeded entry untouched", entries)
		}
		expectNoWake(t, tracker, before, "cron pin unknown id")
	})

	t.Run("un-pin after pin succeeds identically", func(t *testing.T) {
		dir := setupCronState(t)
		seeded := seedCronEntry(t, dir, "default")
		server, _ := newWakeSeamServer(t, &mockTmuxOps{})
		router := server.buildRouter()
		if code := postCronPin(t, router, seeded.ID, true); code != http.StatusOK {
			t.Fatalf("pin status = %d, want 200", code)
		}
		if code := postCronPin(t, router, seeded.ID, false); code != http.StatusOK {
			t.Fatalf("un-pin status = %d, want 200", code)
		}
		if entries := loadCronEntries(t, dir, "default"); len(entries) != 1 || entries[0].Pinned {
			t.Errorf("entries after un-pin = %+v, want the seeded entry unpinned", entries)
		}
	})
}

// cronEditFixture is one backoff entry the edit route's subtests mutate.
const cronEditFixture = `entries:
  - id: ed01
    name: operator tick
    schedule: {kind: backoff, min: 60s, max: 30m}
    target: {kind: role, role: operator}
    payload: tick
`

// postCronEdit fires one POST /api/cron/edit round-trip with the raw body.
func postCronEdit(t *testing.T, router http.Handler, raw string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/cron/edit?server=default", strings.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// rescheduledLines counts the entry's `rescheduled` lines in its server's log.
func rescheduledLines(t *testing.T, dir, slug, id string) []cron.LogLine {
	t.Helper()
	path, err := cron.LogPath(dir, slug)
	if err != nil {
		t.Fatal(err)
	}
	var out []cron.LogLine
	for _, l := range cron.ReadLog(path) {
		if l.Entry == id && l.Outcome == "rescheduled" {
			out = append(out, l)
		}
	}
	return out
}

// cronErrorText decodes the {"error": msg} envelope of a rejected request.
func cronErrorText(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error string `json:"error"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decoding error body: %v", err)
	}
	return body.Error
}

func TestCronEditRoute(t *testing.T) {
	t.Run("partial merge: a deliver edit keeps the schedule, logs rescheduled, wakes, returns the entry", func(t *testing.T) {
		dir := setupCronState(t)
		writeCronEntries(t, dir, "default", cronEditFixture)
		server, tracker := newWakeSeamServer(t, &mockTmuxOps{})
		before := tracker.count.Load()
		router := server.buildRouter()
		rec := postCronEdit(t, router, `{"id":"ed01","deliver":"skip-if-busy"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		var updated cronEntryJSON
		if err := json.NewDecoder(rec.Body).Decode(&updated); err != nil {
			t.Fatal(err)
		}
		if updated.ID != "ed01" || updated.Deliver != "skip-if-busy" ||
			updated.Schedule.Kind != "backoff" || updated.Schedule.Min != "1m0s" || updated.Schedule.Max != "30m0s" ||
			updated.Target.Role != "operator" {
			t.Errorf("response entry wrong: %+v", updated)
		}
		entries := loadCronEntries(t, dir, "default")
		if len(entries) != 1 {
			t.Fatalf("entries = %d, want 1", len(entries))
		}
		e := entries[0]
		if e.Deliver != cron.DeliverSkipIfBusy || e.Schedule.Kind != cron.ScheduleBackoff ||
			e.Schedule.Min.Duration != time.Minute || e.Schedule.Max.Duration != 30*time.Minute ||
			e.Name != "operator tick" || e.Target.Role != cron.RoleOperator {
			t.Errorf("stored entry wrong: %+v", e)
		}
		lines := rescheduledLines(t, dir, "default", "ed01")
		if len(lines) != 1 || lines[0].Reason != "edit" || lines[0].Target != "" {
			t.Errorf("rescheduled lines = %+v, want exactly one {reason: edit, no target}", lines)
		}
		expectWake(t, tracker, before, "cron edit")
	})

	t.Run("schedule present replaces the whole schedule and logs rescheduled", func(t *testing.T) {
		dir := setupCronState(t)
		writeCronEntries(t, dir, "default", cronEditFixture)
		server, _ := newWakeSeamServer(t, &mockTmuxOps{})
		router := server.buildRouter()
		rec := postCronEdit(t, router, `{"id":"ed01","schedule":{"kind":"every","interval":"3m"}}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		var updated cronEntryJSON
		if err := json.NewDecoder(rec.Body).Decode(&updated); err != nil {
			t.Fatal(err)
		}
		if updated.Schedule.Kind != "every" || updated.Schedule.Interval != "3m0s" ||
			updated.Schedule.Min != "" || updated.Schedule.Max != "" {
			t.Errorf("response schedule = %+v, want every/3m0s with the backoff knobs gone", updated.Schedule)
		}
		entries := loadCronEntries(t, dir, "default")
		if len(entries) != 1 || entries[0].Schedule.Kind != cron.ScheduleEvery ||
			entries[0].Schedule.Interval.Duration != 3*time.Minute {
			t.Errorf("stored entries = %+v, want the schedule replaced", entries)
		}
		if lines := rescheduledLines(t, dir, "default", "ed01"); len(lines) != 1 {
			t.Errorf("rescheduled lines = %+v, want exactly one", lines)
		}
	})

	t.Run("name-only edit writes the field but no rescheduled line", func(t *testing.T) {
		dir := setupCronState(t)
		writeCronEntries(t, dir, "default", cronEditFixture)
		server, _ := newWakeSeamServer(t, &mockTmuxOps{})
		router := server.buildRouter()
		rec := postCronEdit(t, router, `{"id":"ed01","name":"renamed tick"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		entries := loadCronEntries(t, dir, "default")
		if len(entries) != 1 || entries[0].Name != "renamed tick" {
			t.Errorf("stored entries = %+v, want the name edited", entries)
		}
		if lines := rescheduledLines(t, dir, "default", "ed01"); len(lines) != 0 {
			t.Errorf("rescheduled lines = %+v, want none for a name-only edit", lines)
		}
	})

	t.Run("unknown id is a 404, no write, no wake", func(t *testing.T) {
		dir := setupCronState(t)
		writeCronEntries(t, dir, "default", cronEditFixture)
		server, tracker := newWakeSeamServer(t, &mockTmuxOps{})
		before := tracker.count.Load()
		router := server.buildRouter()
		rec := postCronEdit(t, router, `{"id":"zzzz","deliver":"skip-if-busy"}`)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404; body=%s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "cron entry not found") {
			t.Errorf("body = %s, want the not-found text", rec.Body.String())
		}
		if entries := loadCronEntries(t, dir, "default"); len(entries) != 1 || entries[0].Deliver != "" {
			t.Errorf("entries after failed edit = %+v, want the fixture untouched", entries)
		}
		expectNoWake(t, tracker, before, "cron edit unknown id")
	})

	t.Run("a target key is a 400, no write, no wake", func(t *testing.T) {
		dir := setupCronState(t)
		writeCronEntries(t, dir, "default", cronEditFixture)
		server, tracker := newWakeSeamServer(t, &mockTmuxOps{})
		before := tracker.count.Load()
		router := server.buildRouter()
		rec := postCronEdit(t, router, `{"id":"ed01","target":{"kind":"role","role":"other"}}`)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "target is immutable") {
			t.Errorf("body = %s, want the immutability text", rec.Body.String())
		}
		if entries := loadCronEntries(t, dir, "default"); len(entries) != 1 || entries[0].Target.Role != cron.RoleOperator {
			t.Errorf("entries after rejected edit = %+v, want the fixture untouched", entries)
		}
		expectNoWake(t, tracker, before, "cron edit target key rejected")
	})

	t.Run("a bad deliver value is a 400, no write, no wake", func(t *testing.T) {
		dir := setupCronState(t)
		writeCronEntries(t, dir, "default", cronEditFixture)
		server, tracker := newWakeSeamServer(t, &mockTmuxOps{})
		before := tracker.count.Load()
		router := server.buildRouter()
		rec := postCronEdit(t, router, `{"id":"ed01","deliver":"bogus"}`)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
		}
		if got := cronErrorText(t, rec); got != `unknown deliver value "bogus"` {
			t.Errorf("error = %q, want the validation text", got)
		}
		if entries := loadCronEntries(t, dir, "default"); len(entries) != 1 || entries[0].Deliver != "" {
			t.Errorf("entries after rejected edit = %+v, want the fixture untouched", entries)
		}
		expectNoWake(t, tracker, before, "cron edit bad deliver rejected")
	})

	t.Run("a schedule with max < min is a 400 from the merged-entry validation, no write", func(t *testing.T) {
		dir := setupCronState(t)
		writeCronEntries(t, dir, "default", cronEditFixture)
		server, tracker := newWakeSeamServer(t, &mockTmuxOps{})
		before := tracker.count.Load()
		router := server.buildRouter()
		rec := postCronEdit(t, router, `{"id":"ed01","schedule":{"kind":"backoff","min":"5m","max":"1m"}}`)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "backoff max must be ≥ min") {
			t.Errorf("body = %s, want the validate() text", rec.Body.String())
		}
		entries := loadCronEntries(t, dir, "default")
		if len(entries) != 1 || entries[0].Schedule.Min.Duration != time.Minute {
			t.Errorf("entries after rejected edit = %+v, want the fixture untouched", entries)
		}
		if lines := rescheduledLines(t, dir, "default", "ed01"); len(lines) != 0 {
			t.Errorf("rescheduled lines = %+v, want none after a rejected edit", lines)
		}
		expectNoWake(t, tracker, before, "cron edit max<min rejected")
	})

	t.Run("a non-respawn ifAbsent clears a carried respawn argv", func(t *testing.T) {
		dir := setupCronState(t)
		writeCronEntries(t, dir, "default", `entries:
  - id: ed01
    name: operator tick
    schedule: {kind: backoff, min: 60s, max: 30m}
    target: {kind: role, role: operator}
    payload: tick
    if_absent: respawn
    respawn: [rk, operator]
`)
		server, _ := newWakeSeamServer(t, &mockTmuxOps{})
		router := server.buildRouter()
		rec := postCronEdit(t, router, `{"id":"ed01","ifAbsent":"skip","respawn":["rk","operator","-L","{server}"]}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		entries := loadCronEntries(t, dir, "default")
		if len(entries) != 1 || entries[0].IfAbsent != cron.IfAbsentSkip || entries[0].Respawn != nil {
			t.Errorf("stored entries = %+v, want ifAbsent skip with the respawn argv cleared", entries)
		}
	})
}

// TestCronListOperatorLoop: a loop entry projects with run set and an empty
// target, derives its next fire from its own log, and its transcribed delivery
// carries the run id plus the run-log path while the run record exists.
func TestCronListOperatorLoop(t *testing.T) {
	const T = int64(1_700_000_000)
	const runID = "20261112T101500-ab12"
	dir := setupCronState(t)
	writeCronEntries(t, dir, "default", `entries:
  - id: lp01
    name: operator loop
    run: operator-loop
    schedule: {kind: backoff, min: 3m, max: 24m}
    wake_on: {event: agent-state-change, scope: server, debounce: 60s}
    pinned: true
    created_by: {at: `+jsonNumber(T-3600)+`}
`)
	log := strings.Join([]string{
		`{"ts":` + jsonNumber(T-100) + `,"entry":"lp01","target":"","reason":"schedule","outcome":"ran · gone · 5s","run":"20261112T090000-zzzz"}`,
		`{"ts":` + jsonNumber(T) + `,"entry":"lp01","target":"","reason":"schedule","outcome":"ran · stub acted · 20s","run":"` + runID + `"}`,
		`{"ts":` + jsonNumber(T+180) + `,"entry":"lp01","target":"","reason":"schedule","outcome":"no change"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dir, "default.log"), []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}
	runsDir := filepath.Join(t.TempDir(), "runs")
	if err := os.MkdirAll(runsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runsDir, runID+".json"), []byte(`{"id":"`+runID+`","server":"default","entry":"lp01","transcript":"/tmp/transcript.jsonl"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	server, _ := newWakeSeamServer(t, &mockTmuxOps{})
	server.cronFactsFn = cronFactsStub(nil) // a loop entry has no target facts
	server.cronRunsDirFn = func(context.Context, string) (string, error) { return runsDir, nil }
	rec := httptest.NewRecorder()
	server.buildRouter().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/cron?server=default", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Entries    []cronEntryJSON    `json:"entries"`
		Deliveries []cronDeliveryJSON `json:"deliveries"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if len(body.Entries) != 1 {
		t.Fatalf("entries = %+v", body.Entries)
	}
	e := body.Entries[0]
	if e.Run != "operator-loop" || e.Target.Kind != "" || e.Payload != "" || e.Orphaned || e.Rung != 2 {
		t.Errorf("entry = %+v", e)
	}
	// anchor = the ran line at T; one no-change ⇒ rung 2 ⇒ T + 3m + 6m
	if want := T + 9*60; e.NextFire != want {
		t.Errorf("nextFire = %d, want %d", e.NextFire, want)
	}
	if len(body.Deliveries) != 3 {
		t.Fatalf("deliveries = %+v", body.Deliveries)
	}
	byOutcome := map[string]cronDeliveryJSON{}
	for _, d := range body.Deliveries {
		byOutcome[d.Outcome] = d
	}
	ran := byOutcome["ran · stub acted · 20s"]
	if ran.Run != runID || ran.RunLog != filepath.Join(runsDir, runID+".log") || ran.Transcript != "/tmp/transcript.jsonl" {
		t.Errorf("ran delivery = %+v", ran)
	}
	if gone := byOutcome["ran · gone · 5s"]; gone.Run == "" || gone.RunLog != "" {
		t.Errorf("a pruned run keeps its id but has no run log: %+v", gone)
	}
	if nc := byOutcome["no change"]; nc.Run != "" || nc.RunLog != "" {
		t.Errorf("no-change delivery = %+v", nc)
	}
}

func TestCronListPlanSubscriptionAndEventReceipt(t *testing.T) {
	dir := setupCronState(t)
	writeCronEntries(t, dir, "default", `entries:
  - id: p3x8
    name: auth plan finished
    schedule: {kind: once}
    wake_on: {event: plan-done, group: auth}
    target: {kind: role, role: conductor}
    payload: "Review the auth PRs."
`)
	path, err := cron.LogPath(dir, "default")
	if err != nil {
		t.Fatal(err)
	}
	if err := cron.AppendLog(path, cron.LogLine{Entry: "p3x8", Reason: "event:plan-done", Event: "plan-done:auth:42", Outcome: "delivered"}); err != nil {
		t.Fatal(err)
	}
	server, _ := newWakeSeamServer(t, &mockTmuxOps{})
	rec := httptest.NewRecorder()
	server.buildRouter().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/cron?server=default", nil))
	var body struct {
		Entries []struct {
			WakeOn struct {
				Event string `json:"event"`
				Group string `json:"group"`
			} `json:"wakeOn"`
			NextFire int64 `json:"nextFire"`
		} `json:"entries"`
		Deliveries []struct {
			Event string `json:"event"`
		} `json:"deliveries"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil || rec.Code != 200 {
		t.Fatalf("status = %d, decode error = %v", rec.Code, err)
	}
	if len(body.Entries) != 1 || body.Entries[0].WakeOn.Event != "plan-done" ||
		body.Entries[0].WakeOn.Group != "auth" || body.Entries[0].NextFire != 0 ||
		len(body.Deliveries) != 1 || body.Deliveries[0].Event != "plan-done:auth:42" {
		t.Fatalf("response = %+v", body)
	}
}

type cronTargetServerTmux struct {
	cron.TmuxSeam
	t *testing.T
}

func (f cronTargetServerTmux) ListSessions(_ context.Context, server string) ([]tmux.SessionInfo, error) {
	switch server {
	case "work":
		return nil, nil
	case "home":
		return []tmux.SessionInfo{{Name: "home"}}, nil
	default:
		f.t.Fatalf("enumerated unexpected target server %q", server)
		return nil, nil
	}
}

func (f cronTargetServerTmux) ListWindows(_ context.Context, session, server string) ([]tmux.WindowInfo, error) {
	if session != "home" || server != "home" {
		f.t.Fatalf("window lookup on %s:%s", server, session)
	}
	return []tmux.WindowInfo{{WindowID: "@1", Role: "conductor"}}, nil
}

func (f cronTargetServerTmux) ResolveAgentPane(_ context.Context, window, server string) (string, error) {
	if window != "@1" || server != "home" {
		f.t.Fatalf("agent lookup on %s:%s", server, window)
	}
	return "%4", nil
}

func (f cronTargetServerTmux) PaneFacts(_ context.Context, pane, server string) (tmux.PaneFacts, error) {
	if pane != "%4" || server != "home" {
		f.t.Fatalf("pane lookup on %s:%s", server, pane)
	}
	return tmux.PaneFacts{AgentState: tmux.AgentStateIdle}, nil
}

func (f cronTargetServerTmux) KillWindow(context.Context, string, string) error {
	f.t.Fatal("cron projection tried to kill a window")
	return nil
}

func TestCronListTargetServer(t *testing.T) {
	dir := setupCronState(t)
	writeCronEntries(t, dir, "work", `entries:
  - {id: a3f9, schedule: {kind: every, interval: 1h}, target: {kind: role, role: conductor, server: home}, payload: x}
  - {id: k7q2, schedule: {kind: every, interval: 1h}, target: {kind: role, role: conductor, server: gone}, payload: x}
  - {id: zzzz, schedule: {kind: every, interval: 1h}, target: {kind: role, role: conductor, server: work}, payload: x}
`)
	logPath := filepath.Join(dir, "work.log")
	if err := cron.AppendLog(logPath, cron.LogLine{TS: 100, Entry: "zzzz", Target: "%4", Outcome: "delivered"}); err != nil {
		t.Fatal(err)
	}
	if err := cron.AppendLog(logPath, cron.LogLine{TS: 101, Entry: "a3f9", Target: "%4", TargetServer: "home", Outcome: "delivered"}); err != nil {
		t.Fatal(err)
	}
	server, _ := newWakeSeamServer(t, &mockTmuxOps{})
	server.cronFactsFn = func(ctx context.Context, slug string, entries []cron.Entry) cron.ServerFacts {
		return cron.GatherFacts(ctx, slug, entries, cronTargetServerTmux{t: t}, map[string]bool{"work": true, "home": true})
	}
	rec := httptest.NewRecorder()
	server.buildRouter().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/cron?server=work", nil))
	var out struct {
		Entries    []cronEntryJSON
		Deliveries []cronDeliveryJSON
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("status = %d, err = %v, body = %s", rec.Code, err, rec.Body)
	}
	want := cronTargetJSON{Kind: "role", Role: "conductor", Server: "home"}
	if len(out.Entries) != 3 || out.Entries[0].Target != want || out.Entries[0].Orphaned ||
		out.Entries[1].Target.Server != "gone" || !out.Entries[1].Orphaned || out.Entries[2].Target.Server != "" {
		t.Errorf("entries = %+v", out.Entries)
	}
	if len(out.Deliveries) != 2 || out.Deliveries[0].TargetServer != "home" || out.Deliveries[0].Target != "%4" ||
		out.Deliveries[1].TargetServer != "" || strings.Count(rec.Body.String(), `"targetServer"`) != 1 {
		t.Errorf("deliveries = %+v, JSON = %s", out.Deliveries, rec.Body)
	}
}

type slowCronTargetServerTmux struct {
	cronTargetServerTmux
	lookupErr error
}

func (f *slowCronTargetServerTmux) ListSessions(ctx context.Context, server string) ([]tmux.SessionInfo, error) {
	if server != "slow" {
		return f.cronTargetServerTmux.ListSessions(ctx, server)
	}
	timer := time.NewTimer(8 * time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		f.lookupErr = ctx.Err()
	case <-timer.C:
		f.lookupErr = fmt.Errorf("foreign lookup outlasted the route budget")
	}
	return nil, f.lookupErr
}

func TestCronListBoundsForeignLookup(t *testing.T) {
	dir := setupCronState(t)
	writeCronEntries(t, dir, "work", `entries:
  - {id: a3f9, schedule: {kind: every, interval: 1h}, target: {kind: role, role: conductor, server: home}, payload: x}
  - {id: b3f9, schedule: {kind: every, interval: 1h}, target: {kind: role, role: conductor, server: slow}, payload: x}
  - {id: c3f9, schedule: {kind: every, interval: 1h}, target: {kind: role, role: conductor, server: after}, payload: x}
`)
	seam := &slowCronTargetServerTmux{cronTargetServerTmux: cronTargetServerTmux{t: t}}
	server, _ := newWakeSeamServer(t, &mockTmuxOps{})
	server.cronFactsFn = func(ctx context.Context, slug string, entries []cron.Entry) cron.ServerFacts {
		return cron.GatherFacts(ctx, slug, entries, seam, map[string]bool{"work": true, "home": true, "slow": true, "after": true})
	}
	router := server.buildRouter()
	rec := httptest.NewRecorder()
	start := time.Now()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/cron?server=work", nil))
	if elapsed := time.Since(start); elapsed > 7*time.Second || seam.lookupErr != context.DeadlineExceeded {
		t.Fatalf("cron list took %v, lookup error = %v, want a five-second deadline", elapsed, seam.lookupErr)
	}
	var out struct{ Entries []cronEntryJSON }
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("status = %d, err = %v, body = %s", rec.Code, err, rec.Body)
	}
	if len(out.Entries) != 3 || out.Entries[0].Orphaned || !out.Entries[1].Orphaned || !out.Entries[2].Orphaned {
		t.Errorf("entries = %+v, want a resolved home target and two unresolved targets", out.Entries)
	}
}

func TestCronCreateTargetServer(t *testing.T) {
	dir := setupCronState(t)
	server, _ := newWakeSeamServer(t, &mockTmuxOps{})
	router := server.buildRouter()
	for _, tc := range []struct {
		target, want string
		status       int
	}{
		{"home", "home", http.StatusCreated},
		{"work", "", http.StatusCreated},
		{"bad/name", "", http.StatusBadRequest},
	} {
		t.Run(tc.target, func(t *testing.T) {
			body := fmt.Sprintf(`{"schedule":{"kind":"every","interval":"1h"},"target":{"kind":"role","role":"conductor","server":%q},"payload":"tick"}`, tc.target)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/cron/create?server=work", strings.NewReader(body)))
			if rec.Code != tc.status {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
			}
			if tc.status == http.StatusBadRequest {
				if !strings.Contains(rec.Body.String(), "invalid target server slug") {
					t.Fatalf("response = %s", rec.Body)
				}
				return
			}
			var created cronEntryJSON
			if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.Target.Server != tc.want {
				t.Fatalf("created = %+v, err = %v", created, err)
			}
			if tc.want == "" && strings.Contains(rec.Body.String(), `"server"`) {
				t.Errorf("local receipt carries a server key: %s", rec.Body)
			}
			entries := loadCronEntries(t, dir, "work")
			if got := entries[len(entries)-1]; got.ID != created.ID || got.Target.Server != tc.want {
				t.Errorf("stored entry = %+v", got)
			}
		})
	}
	if got := len(loadCronEntries(t, dir, "work")); got != 2 {
		t.Errorf("stored %d entries, want 2", got)
	}
}

func TestCronEditTargetServer(t *testing.T) {
	for _, tc := range []struct{ server, want string }{
		{"work", ""},
		{"home", "home"},
	} {
		t.Run(tc.server, func(t *testing.T) {
			dir := setupCronState(t)
			body := strings.Replace(cronEditFixture, "role: operator}", "role: operator, server: "+tc.server+"}", 1)
			writeCronEntries(t, dir, "work", body)
			server, _ := newWakeSeamServer(t, &mockTmuxOps{})
			router := server.buildRouter()
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/cron/edit?server=work",
				strings.NewReader(`{"id":"ed01","name":"renamed"}`)))
			var receipt struct {
				Name   string
				Target map[string]string
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &receipt); err != nil || rec.Code != http.StatusOK {
				t.Fatalf("status = %d, err = %v, body = %s", rec.Code, err, rec.Body)
			}
			got, present := receipt.Target["server"]
			if receipt.Name != "renamed" || receipt.Target["role"] != "operator" || got != tc.want || present != (tc.want != "") {
				t.Errorf("receipt = %+v", receipt)
			}
			entries := loadCronEntries(t, dir, "work")
			if len(entries) != 1 || entries[0].Target.Server != tc.server {
				t.Errorf("stored entries = %+v, want stored target server %q", entries, tc.server)
			}
		})
	}
}

func TestCronCreateFreshAfter(t *testing.T) {
	for _, tc := range []struct {
		name, schedule, threshold, wantErr string
	}{
		{"valid", `{"kind":"once","in":"10m"}`, "1h", ""},
		{"invalid duration", `{"kind":"once","in":"10m"}`, "later", "invalid freshAfter"},
		{"negative", `{"kind":"once","in":"10m"}`, "-1h", "fresh_after must be positive"},
		{"repeating", `{"kind":"every","interval":"1h"}`, "1h", "fresh_after only applies to a one-shot"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := setupCronState(t)
			server, _ := newWakeSeamServer(t, &mockTmuxOps{})
			router := server.buildRouter()
			body := fmt.Sprintf(`{"schedule":%s,"target":{"kind":"role","role":"conductor"},"payload":"tick","ifAbsent":"respawn","respawn":["rk","conductor"],"freshAfter":%q}`, tc.schedule, tc.threshold)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/cron/create?server=default", strings.NewReader(body)))
			entries := loadCronEntries(t, dir, "default")
			if tc.wantErr != "" {
				if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.wantErr) || len(entries) != 0 {
					t.Fatalf("status = %d, body = %s, entries = %+v", rec.Code, rec.Body, entries)
				}
				return
			}
			if rec.Code != http.StatusCreated || len(entries) != 1 || entries[0].FreshAfter.Duration != time.Hour {
				t.Fatalf("status = %d, body = %s, entries = %+v", rec.Code, rec.Body, entries)
			}
			var created cronEntryJSON
			if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.FreshAfter != "1h0m0s" {
				t.Fatalf("created = %+v, decode error = %v", created, err)
			}

			rec = httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/cron?server=default", nil))
			var result struct{ Entries []cronEntryJSON }
			if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || rec.Code != http.StatusOK ||
				len(result.Entries) != 1 || result.Entries[0].FreshAfter != "1h0m0s" {
				t.Fatalf("GET status = %d, body = %s, decode error = %v", rec.Code, rec.Body, err)
			}
		})
	}
}

func TestCronEditFreshAfter(t *testing.T) {
	for _, tc := range []struct {
		name, body, wantErr string
		want                time.Duration
	}{
		{name: "replace", body: `{"id":"f001","freshAfter":"2h"}`, want: 2 * time.Hour},
		{name: "clear empty", body: `{"id":"f001","freshAfter":""}`},
		{name: "clear zero", body: `{"id":"f001","freshAfter":"0s"}`},
		{name: "clear with policy", body: `{"id":"f001","ifAbsent":"notify","respawn":["rk"],"freshAfter":"2h"}`},
		{name: "parse error", body: `{"id":"f001","freshAfter":"later"}`, wantErr: "invalid freshAfter"},
		{name: "incompatible schedule", body: `{"id":"f001","schedule":{"kind":"every","interval":"1h"}}`, wantErr: "fresh_after only applies to a one-shot"},
		{name: "removed argv", body: `{"id":"f001","respawn":[]}`, wantErr: "fresh_after needs if_absent respawn with a respawn command"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := setupCronState(t)
			writeCronEntries(t, dir, "default", `entries:
  - {id: f001, schedule: {kind: once, at: 1757000001}, target: {kind: role, role: conductor}, payload: x, if_absent: respawn, respawn: [rk], fresh_after: 1h}
`)
			server, _ := newWakeSeamServer(t, &mockTmuxOps{})
			rec := postCronEdit(t, server.buildRouter(), tc.body)
			entries := loadCronEntries(t, dir, "default")
			if len(entries) != 1 {
				t.Fatalf("stored entries = %+v", entries)
			}
			if tc.wantErr != "" {
				if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.wantErr) ||
					entries[0].FreshAfter.Duration != time.Hour {
					t.Fatalf("status = %d, body = %s, entry = %+v", rec.Code, rec.Body, entries[0])
				}
			} else {
				if rec.Code != http.StatusOK || entries[0].FreshAfter.Duration != tc.want {
					t.Fatalf("status = %d, body = %s, entry = %+v", rec.Code, rec.Body, entries[0])
				}
				var projected map[string]any
				if err := json.Unmarshal(rec.Body.Bytes(), &projected); err != nil {
					t.Fatal(err)
				}
				got, present := projected["freshAfter"]
				if present != (tc.want > 0) || present && got != tc.want.String() {
					t.Errorf("projection = %v", projected)
				}
				if entries[0].IfAbsent == cron.IfAbsentNotify && len(entries[0].Respawn) != 0 {
					t.Errorf("stored respawn = %v, want cleared", entries[0].Respawn)
				}
			}
			if lines := rescheduledLines(t, dir, "default", "f001"); len(lines) != 0 {
				t.Errorf("edit logged %+v", lines)
			}
		})
	}
}

func TestCronEditRespawnFieldsNeedRespawnPolicy(t *testing.T) {
	dir := setupCronState(t)
	const fixture = `entries:
  - {id: f001, schedule: {kind: once, at: 1757000001}, target: {kind: role, role: conductor}, payload: x, if_absent: notify}
`
	writeCronEntries(t, dir, "default", fixture)
	server, tracker := newWakeSeamServer(t, &mockTmuxOps{})
	before := tracker.count.Load()
	router := server.buildRouter()
	for _, tc := range []struct{ body, want string }{
		{`{"id":"f001","freshAfter":"1h"}`, "fresh_after needs if_absent respawn with a respawn command"},
		{`{"id":"f001","freshAfter":"1h","ifAbsent":"notify"}`, "fresh_after needs if_absent respawn with a respawn command"},
		{`{"id":"f001","respawn":["rk"]}`, "respawn only applies with if_absent respawn"},
	} {
		rec := postCronEdit(t, router, tc.body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("edit %s returned %d %s, want 400 with %q", tc.body, rec.Code, rec.Body, tc.want)
		}
	}
	if data, err := os.ReadFile(filepath.Join(dir, "default.yaml")); err != nil || string(data) != fixture {
		t.Fatalf("rejected edits changed the entry: %q, %v", data, err)
	}
	expectNoWake(t, tracker, before, "cron edit without respawn policy")
}
