package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hexokit/internal/cron"
)

// cron_once_test.go — the one-shot (schedule kind `once`) slice of the cron
// HTTP surface: create and edit bodies (`at` / `in`), the read shape, and the
// delivery fields a removed one-shot leaves behind.

const cronOnceNow = int64(1_796_474_400)

// postCronCreate fires one POST /api/cron/create round-trip with the raw body.
func postCronCreate(t *testing.T, router http.Handler, raw string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/cron/create?server=default", strings.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestCronCreateOnce(t *testing.T) {
	const target = `"target":{"kind":"role","role":"conductor"},"payload":"re-check the deploy"`

	t.Run("in is resolved on the server and the deliver policy defaults to when-idle", func(t *testing.T) {
		dir := setupCronState(t)
		server, _ := newWakeSeamServer(t, &mockTmuxOps{})
		server.nowFn = func() time.Time { return time.Unix(cronOnceNow, 0) }
		rec := postCronCreate(t, server.buildRouter(), `{"schedule":{"kind":"once","in":"20m"},`+target+`}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201; body=%s", rec.Code, rec.Body.String())
		}
		var created cronEntryJSON
		if err := json.NewDecoder(rec.Body).Decode(&created); err != nil {
			t.Fatal(err)
		}
		wantAt := cronOnceNow + 20*60
		if created.Schedule.Kind != cron.ScheduleOnce || created.Schedule.At != wantAt || created.Deliver != cron.DeliverWhenIdle {
			t.Errorf("created = %+v, want once at %d with deliver when-idle", created, wantAt)
		}
		entries := loadCronEntries(t, dir, "default")
		if len(entries) != 1 || entries[0].Schedule != (cron.Schedule{Kind: cron.ScheduleOnce, At: wantAt}) ||
			entries[0].Deliver != cron.DeliverWhenIdle {
			t.Errorf("persisted = %+v, want the one-shot with the default policy", entries)
		}
	})

	t.Run("at is stored as given and an explicit deliver is kept", func(t *testing.T) {
		dir := setupCronState(t)
		server, _ := newWakeSeamServer(t, &mockTmuxOps{})
		server.nowFn = func() time.Time { return time.Unix(cronOnceNow, 0) }
		rec := postCronCreate(t, server.buildRouter(),
			`{"schedule":{"kind":"once","at":`+jsonNumber(cronOnceNow+3600)+`},"deliver":"immediate",`+target+`}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201; body=%s", rec.Code, rec.Body.String())
		}
		entries := loadCronEntries(t, dir, "default")
		if len(entries) != 1 || entries[0].Schedule.At != cronOnceNow+3600 || entries[0].Deliver != cron.DeliverImmediate {
			t.Errorf("persisted = %+v, want at now+1h with deliver immediate", entries)
		}
	})

	rejected := []struct {
		name, schedule, wantInErr string
	}{
		{"both at and in", `{"kind":"once","at":` + jsonNumber(cronOnceNow+60) + `,"in":"5m"}`, "at or in, not both"},
		{"neither at nor in", `{"kind":"once"}`, "needs at"},
		{"at in the past", `{"kind":"once","at":` + jsonNumber(cronOnceNow-60) + `}`, "must be in the future"},
		{"at equal to now", `{"kind":"once","at":` + jsonNumber(cronOnceNow) + `}`, "must be in the future"},
		{"in not a duration", `{"kind":"once","in":"soon"}`, "bad duration"},
		{"in not positive", `{"kind":"once","in":"0s"}`, "in must be a positive duration"},
		{"in on another kind", `{"kind":"every","interval":"1h","in":"5m"}`, "only apply to kind once"},
		{"a zero at beside in", `{"kind":"once","at":0,"in":"5m"}`, "at or in, not both"},
		{"an empty in beside at", `{"kind":"once","at":` + jsonNumber(cronOnceNow+60) + `,"in":""}`, "at or in, not both"},
		{"a zero at alone", `{"kind":"once","at":0}`, "must be in the future"},
		{"an empty in alone", `{"kind":"once","in":""}`, "bad duration"},
		{"a zero at on another kind", `{"kind":"every","interval":"1h","at":0}`, "only apply to kind once"},
		{"a null at beside in", `{"kind":"once","in":"5m","at":null}`, "at or in, not both"},
		{"a null in beside at", `{"kind":"once","at":` + jsonNumber(cronOnceNow+60) + `,"in":null}`, "at or in, not both"},
		{"a null at alone", `{"kind":"once","at":null}`, "at must be a whole number"},
		{"a null in alone", `{"kind":"once","in":null}`, "in must be a duration string"},
		{"a null in on another kind", `{"kind":"every","interval":"1h","in":null}`, "only apply to kind once"},
		{"an at that is not a number", `{"kind":"once","at":"soon"}`, "at must be a whole number"},
		{"an in that is not a string", `{"kind":"once","in":20}`, "in must be a duration string"},
		{"at on another kind", `{"kind":"every","interval":"1h","at":` + jsonNumber(cronOnceNow+60) + `}`, "only apply to kind once"},
	}
	for _, tc := range rejected {
		t.Run(tc.name+" is a 400 that writes nothing", func(t *testing.T) {
			dir := setupCronState(t)
			server, _ := newWakeSeamServer(t, &mockTmuxOps{})
			server.nowFn = func() time.Time { return time.Unix(cronOnceNow, 0) }
			rec := postCronCreate(t, server.buildRouter(), `{"schedule":`+tc.schedule+`,`+target+`}`)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
			}
			if msg := cronErrorText(t, rec); !strings.Contains(msg, tc.wantInErr) {
				t.Errorf("error = %q, want it containing %q", msg, tc.wantInErr)
			}
			if entries := loadCronEntries(t, dir, "default"); len(entries) != 0 {
				t.Errorf("persisted = %+v, want nothing", entries)
			}
		})
	}
}

// TestCronEditOnce: an edit body may re-arm an entry as a one-shot with `in`;
// the stored deliver policy is kept and the anchor reset is logged.
func TestCronEditOnce(t *testing.T) {
	dir := setupCronState(t)
	writeCronEntries(t, dir, "default", cronEditFixture)
	server, _ := newWakeSeamServer(t, &mockTmuxOps{})
	server.nowFn = func() time.Time { return time.Unix(cronOnceNow, 0) }
	router := server.buildRouter()

	rec := postCronEdit(t, router, `{"id":"ed01","schedule":{"kind":"once","in":"45m"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	entries := loadCronEntries(t, dir, "default")
	if len(entries) != 1 || entries[0].Schedule != (cron.Schedule{Kind: cron.ScheduleOnce, At: cronOnceNow + 45*60}) {
		t.Fatalf("persisted = %+v, want a one-shot at now+45m", entries)
	}
	if entries[0].Deliver != "" {
		t.Errorf("deliver = %q, want the stored (empty) policy untouched by a schedule edit", entries[0].Deliver)
	}
	if got := rescheduledLines(t, dir, "default", "ed01"); len(got) != 1 {
		t.Errorf("rescheduled lines = %+v, want one", got)
	}

	for name, schedule := range map[string]string{
		"past at":                 `{"kind":"once","at":` + jsonNumber(cronOnceNow-1) + `}`,
		"null at beside in":       `{"kind":"once","in":"5m","at":null}`,
		"null in on another kind": `{"kind":"every","interval":"1h","in":null}`,
	} {
		rec = postCronEdit(t, router, `{"id":"ed01","schedule":`+schedule+`}`)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: status = %d, want 400; body=%s", name, rec.Code, rec.Body.String())
		}
	}
}

// TestCronListOnce: the read shape carries a one-shot's `at` and derives its
// next fire from it; a fired and removed one-shot's delivery still carries its
// name and how late it was.
func TestCronListOnce(t *testing.T) {
	dir := setupCronState(t)
	at := cronOnceNow + 1200
	writeCronEntries(t, dir, "default", `entries:
  - id: k7q2
    name: re-check
    schedule: {kind: once, at: `+jsonNumber(at)+`}
    target: {kind: role, role: conductor}
    payload: re-check the deploy
    deliver: when-idle
`)
	log := `{"ts":` + jsonNumber(cronOnceNow-100) + `,"entry":"gone","target":"%5","reason":"schedule","outcome":"delivered","name":"standup in five","late":600}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "default.log"), []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}
	server, _ := newWakeSeamServer(t, &mockTmuxOps{})
	server.nowFn = func() time.Time { return time.Unix(cronOnceNow, 0) }
	server.cronFactsFn = cronFactsStub(map[string]cron.TargetFacts{"k7q2": {PaneID: "%5"}})

	req := httptest.NewRequest(http.MethodGet, "/api/cron?server=default", nil)
	rec := httptest.NewRecorder()
	server.buildRouter().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Entries    []cronEntryJSON    `json:"entries"`
		Deliveries []cronDeliveryJSON `json:"deliveries"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if len(body.Entries) != 1 || body.Entries[0].Schedule.At != at || body.Entries[0].NextFire != at {
		t.Errorf("entries = %+v, want the one-shot with at and nextFire %d", body.Entries, at)
	}
	if len(body.Deliveries) != 1 || body.Deliveries[0].Name != "standup in five" || body.Deliveries[0].Late != 600 {
		t.Errorf("deliveries = %+v, want the removed one-shot's name and late 600", body.Deliveries)
	}
}
