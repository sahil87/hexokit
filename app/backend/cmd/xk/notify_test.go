package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hexokit/internal/operatorloop"
)

func TestNotifyCommandRegistered(t *testing.T) {
	found := false
	for _, cmd := range newRootCmd().Commands() {
		if cmd.Name() == "notify" {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected 'notify' subcommand to be registered on newRootCmd()")
	}
}

// pointConfigAt sets RK_HOST/RK_PORT so config.Load() resolves to the given
// test server's host:port.
func pointConfigAt(t *testing.T, serverURL string) {
	t.Helper()
	// serverURL looks like http://127.0.0.1:PORT
	hostport := strings.TrimPrefix(serverURL, "http://")
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		t.Fatalf("split host:port from %q: %v", serverURL, err)
	}
	t.Setenv("RK_HOST", host)
	t.Setenv("RK_PORT", port)
}

func TestNotify_postsTitleAndBody(t *testing.T) {
	var gotBody map[string]string
	var gotPath, gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotMethod = r.Method
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &gotBody)
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"sent":0,"pruned":0}`))
	}))
	defer srv.Close()
	pointConfigAt(t, srv.URL)

	sendNotify(context.Background(), "CI", "deploy done")

	if gotMethod != http.MethodPost {
		t.Errorf("method = %q, want POST", gotMethod)
	}
	if gotPath != "/api/notify" {
		t.Errorf("path = %q, want /api/notify", gotPath)
	}
	if gotBody["title"] != "CI" {
		t.Errorf("title = %q, want %q", gotBody["title"], "CI")
	}
	if gotBody["body"] != "deploy done" {
		t.Errorf("body = %q, want %q", gotBody["body"], "deploy done")
	}
}

func TestNotify_failSilentOnUnreachable(t *testing.T) {
	// Point at a port nothing is listening on; sendNotify must not panic or
	// surface anything — it simply returns.
	t.Setenv("RK_HOST", "127.0.0.1")
	t.Setenv("RK_PORT", "1") // privileged/unused — connection refused

	// No assertion beyond "does not panic / returns": the fail-silent contract
	// is that the function returns without error and RunE returns nil.
	sendNotify(context.Background(), "", "msg")
}

func TestNotify_failSilentOnNon2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	pointConfigAt(t, srv.URL)

	// A 500 is swallowed: no panic, no surfaced error.
	sendNotify(context.Background(), "", "msg")
}

func TestNotifyCmd_RunEReturnsNil(t *testing.T) {
	// Even with no reachable server, RunE must return nil (fail-silent).
	t.Setenv("RK_HOST", "127.0.0.1")
	t.Setenv("RK_PORT", "1")
	notifyCmd := newNotifyCmd()
	if err := notifyCmd.RunE(notifyCmd, []string{"hello"}); err != nil {
		t.Errorf("RunE returned %v, want nil (fail-silent)", err)
	}
}

// TestNotify_usesTmuxOptionOrigin asserts that with no explicit RK_HOST/RK_PORT
// env, a pane in a covered server POSTs to the daemon-stamped @rk_srv_origin.
func TestNotify_usesTmuxOptionOrigin(t *testing.T) {
	var gotPath string
	hit := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit = true
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	t.Setenv("RK_HOST", "")
	t.Setenv("RK_PORT", "")
	stubOriginSeams(t, originTestSocket+",1234,0", srv.URL+"\n", nil)

	sendNotify(context.Background(), "", "msg")

	if !hit {
		t.Fatal("expected the POST to target the @rk_srv_origin origin; no request received")
	}
	if gotPath != "/api/notify" {
		t.Errorf("path = %q, want /api/notify", gotPath)
	}
}

// TestNotify_envWinsOverTmuxOption asserts explicit RK_HOST/RK_PORT beat a
// stamped @rk_srv_origin (deliberate operator override).
func TestNotify_envWinsOverTmuxOption(t *testing.T) {
	hit := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit = true
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	pointConfigAt(t, srv.URL)
	// A stamped option pointing elsewhere must be ignored in favor of env.
	stubOriginSeams(t, originTestSocket+",1234,0", "http://127.0.0.1:1\n", nil)

	sendNotify(context.Background(), "", "msg")

	if !hit {
		t.Error("expected the POST to target the env-derived origin; no request received")
	}
}

// TestNotifyJSONDeliveredTrue: --json against a reachable daemon prints the
// {delivered:true} envelope, exit 0.
func TestNotifyJSONDeliveredTrue(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	pointConfigAt(t, srv.URL)

	var stdout bytes.Buffer
	notifyCmd := newNotifyCmd()
	if err := notifyCmd.Flags().Set("json", "true"); err != nil {
		t.Fatal(err)
	}
	notifyCmd.SetOut(&stdout)

	if err := notifyCmd.RunE(notifyCmd, []string{"hi"}); err != nil {
		t.Fatalf("RunE = %v, want nil (fail-silent)", err)
	}
	assertEnvelopeResult(t, stdout.String(), map[string]any{"delivered": true})
}

// TestNotifyJSONDeliveredFalse: no daemon reachable — the receipt says
// delivered:false and the exit code is still 0 (the fail-silent contract is
// unchanged; the receipt is where the truth goes). Non-2xx is the same.
func TestNotifyJSONDeliveredFalse(t *testing.T) {
	var stdout bytes.Buffer
	notifyCmd := newNotifyCmd()
	if err := notifyCmd.Flags().Set("json", "true"); err != nil {
		t.Fatal(err)
	}
	notifyCmd.SetOut(&stdout)

	t.Setenv("RK_HOST", "127.0.0.1")
	t.Setenv("RK_PORT", "1") // connection refused
	if err := notifyCmd.RunE(notifyCmd, []string{"hi"}); err != nil {
		t.Fatalf("RunE = %v, want nil (fail-silent)", err)
	}
	assertEnvelopeResult(t, stdout.String(), map[string]any{"delivered": false})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	pointConfigAt(t, srv.URL)
	stdout.Reset()
	if err := notifyCmd.RunE(notifyCmd, []string{"hi"}); err != nil {
		t.Fatalf("RunE = %v, want nil (fail-silent)", err)
	}
	assertEnvelopeResult(t, stdout.String(), map[string]any{"delivered": false})
}

// TestNotifyWithoutJSONPrintsNothing: the default path stays byte-identical —
// nothing on stdout, delivered or not.
func TestNotifyWithoutJSONPrintsNothing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	pointConfigAt(t, srv.URL)

	var stdout bytes.Buffer
	notifyCmd := newNotifyCmd()
	notifyCmd.SetOut(&stdout)

	if err := notifyCmd.RunE(notifyCmd, []string{"hi"}); err != nil {
		t.Fatalf("RunE = %v, want nil", err)
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want empty without --json", stdout.String())
	}
}

// inRunRig puts rk notify inside an operator run: both run env vars, a run
// log, a dedupe file under a temp state dir, a controllable clock and a daemon
// that counts posts.
type inRunRig struct {
	t      *testing.T
	posts  int
	now    time.Time
	logs   string
	dedupe string
}

func newInRunRig(t *testing.T, status int) *inRunRig {
	t.Helper()
	r := &inRunRig{t: t, now: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		r.posts++
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	pointConfigAt(t, srv.URL)

	dir := t.TempDir()
	r.logs = filepath.Join(dir, "run.log")
	r.dedupe = filepath.Join(dir, "operator", "dev.notify.json")
	t.Setenv(operatorloop.RunEnv, "20261202T100000-abcd")
	t.Setenv(operatorloop.ServerEnv, "dev")
	t.Setenv(operatorloop.RunLogEnv, r.logs)

	prevNow, prevPath := notifyNowFn, notifyDedupePathFn
	notifyNowFn = func() time.Time { return r.now }
	notifyDedupePathFn = func(_ context.Context, server string) (string, error) {
		if server != "dev" {
			t.Errorf("dedupe path asked for server %q, want the run's", server)
		}
		return r.dedupe, nil
	}
	t.Cleanup(func() { notifyNowFn, notifyDedupePathFn = prevNow, prevPath })
	return r
}

// send runs the notify command once and returns its stdout.
func (r *inRunRig) send(title, message string, asJSON bool) string {
	r.t.Helper()
	var stdout bytes.Buffer
	notifyCmd := newNotifyCmd()
	if title != "" {
		if err := notifyCmd.Flags().Set("title", title); err != nil {
			r.t.Fatal(err)
		}
	}
	if asJSON {
		if err := notifyCmd.Flags().Set("json", "true"); err != nil {
			r.t.Fatal(err)
		}
	}
	notifyCmd.SetOut(&stdout)
	if err := notifyCmd.RunE(notifyCmd, []string{message}); err != nil {
		r.t.Fatalf("RunE = %v, want nil (fail-silent)", err)
	}
	return stdout.String()
}

func (r *inRunRig) runLog() string {
	data, _ := os.ReadFile(r.logs)
	return string(data)
}

func TestNotifyInRunDedupesRepeatsOnTheLadder(t *testing.T) {
	r := newInRunRig(t, http.StatusOK)
	if out := r.send("a", "waiting 45m on #1229", false); out != "" || r.posts != 1 {
		t.Fatalf("first send: stdout %q posts %d", out, r.posts)
	}
	r.now = r.now.Add(10 * time.Minute)
	if out := r.send("a", "Waiting 2h on #1230", false); out != "" || r.posts != 1 {
		t.Fatalf("repeat after 10m: stdout %q posts %d, want it silent and not posted", out, r.posts)
	}
	if got := r.runLog(); got != "notify suppressed: a (1×)\n" {
		t.Errorf("run log = %q", got)
	}
	r.now = r.now.Add(20 * time.Minute) // 30m after the delivered send
	r.send("a", "waiting 1h on #1", false)
	if r.posts != 2 {
		t.Fatalf("posts = %d, want the 30m repeat delivered", r.posts)
	}
	for i, gap := range []time.Duration{time.Hour, 2 * time.Hour, 4 * time.Hour, 4 * time.Hour} {
		r.now = r.now.Add(gap - time.Second)
		r.send("a", "waiting 3h on #7", false)
		if r.posts != 2+i {
			t.Fatalf("send after %s-1s was delivered (posts %d)", gap, r.posts)
		}
		r.now = r.now.Add(time.Second)
		r.send("a", "waiting 3h on #7", false)
		if r.posts != 3+i {
			t.Fatalf("send after %s was held back (posts %d)", gap, r.posts)
		}
	}
	info, err := os.Stat(r.dedupe)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("dedupe file: %v mode %v, want 0600", err, info)
	}
}

func TestNotifyInRunDedupeKeysOnServerTitleAndMessage(t *testing.T) {
	r := newInRunRig(t, http.StatusOK)
	r.send("a", "waiting 1h", false)
	r.send("b", "waiting 1h", false)
	r.send("a", "a different message entirely", false)
	if r.posts != 3 {
		t.Errorf("posts = %d, want distinct titles and messages all delivered", r.posts)
	}
}

func TestNotifyInRunSuppressedJSONReceipt(t *testing.T) {
	r := newInRunRig(t, http.StatusOK)
	r.send("a", "waiting 1h", true)
	out := r.send("a", "waiting 2h", true)
	assertEnvelopeResult(t, out, map[string]any{"delivered": false, "suppressed": true})
	if r.posts != 1 {
		t.Errorf("posts = %d, want the suppressed send not posted", r.posts)
	}
}

func TestNotifyInRunFailedPostDoesNotArmTheDedupe(t *testing.T) {
	r := newInRunRig(t, http.StatusInternalServerError)
	r.send("a", "waiting 1h", false)
	r.send("a", "waiting 1h", false)
	if r.posts != 2 {
		t.Errorf("posts = %d, want a failed delivery not to suppress the retry", r.posts)
	}
	if _, err := os.Stat(r.dedupe); !os.IsNotExist(err) {
		t.Errorf("a failed POST wrote dedupe state (%v)", err)
	}
	if got := r.runLog(); got != "" {
		t.Errorf("run log = %q, want nothing", got)
	}
}

func TestNotifyInRunDedupeNeedsBothEnvVarsAndATitle(t *testing.T) {
	cases := map[string]func(*inRunRig, *testing.T) (title string){
		"no run env": func(r *inRunRig, t *testing.T) string { t.Setenv(operatorloop.RunEnv, ""); return "a" },
		"no server env": func(r *inRunRig, t *testing.T) string {
			t.Setenv(operatorloop.ServerEnv, "")
			return "a"
		},
		"no title": func(r *inRunRig, t *testing.T) string { return "" },
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			r := newInRunRig(t, http.StatusOK)
			title := setup(r, t)
			r.send(title, "waiting 1h", false)
			r.send(title, "waiting 1h", false)
			if r.posts != 2 {
				t.Errorf("posts = %d, want every send delivered", r.posts)
			}
			if _, err := os.Stat(r.dedupe); !os.IsNotExist(err) {
				t.Errorf("dedupe file written without the gate (%v)", err)
			}
		})
	}
}

func TestNotifyOutsideARunLeavesNoFile(t *testing.T) {
	dir := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	defer srv.Close()
	pointConfigAt(t, srv.URL)
	t.Setenv(operatorloop.RunEnv, "")
	t.Setenv(operatorloop.ServerEnv, "")
	prev := notifyDedupePathFn
	notifyDedupePathFn = func(context.Context, string) (string, error) { return filepath.Join(dir, "x.notify.json"), nil }
	t.Cleanup(func() { notifyDedupePathFn = prev })
	sendNotify(context.Background(), "a", "m")
	notifyCmd := newNotifyCmd()
	if err := notifyCmd.RunE(notifyCmd, []string{"m"}); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("files written outside a run: %v", entries)
	}
}

// A dedupe file that is corrupt, or a ledger path that cannot be resolved,
// never blocks a send or fails the command.
func TestNotifyInRunDedupeFailsOpen(t *testing.T) {
	r := newInRunRig(t, http.StatusOK)
	if err := os.MkdirAll(filepath.Dir(r.dedupe), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.dedupe, []byte("{garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.send("a", "waiting 1h", false)
	if r.posts != 1 {
		t.Fatalf("posts = %d, want a corrupt file to allow the send", r.posts)
	}

	notifyDedupePathFn = func(context.Context, string) (string, error) { return "", errors.New("no tmux server") }
	r.send("a", "waiting 1h", false)
	r.send("a", "waiting 1h", false)
	if r.posts != 3 {
		t.Errorf("posts = %d, want an unresolvable ledger path to allow every send", r.posts)
	}
}

func TestNotifyHelpDescribesTheInRunDedupe(t *testing.T) {
	notifyCmd := newNotifyCmd()
	for _, want := range []string{"RK_OPERATOR_RUN", "30 minutes", "24 hours", "suppressed"} {
		if !strings.Contains(notifyCmd.Long, want) {
			t.Errorf("notify help lacks %q", want)
		}
	}
}

func TestSendNotifyWithURLPayload(t *testing.T) {
	var bodies []map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]string
		_ = json.NewDecoder(r.Body).Decode(&m)
		bodies = append(bodies, m)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	pointConfigAt(t, srv.URL)

	if !sendNotifyWithURL(context.Background(), "t", "b", "/hexokit/12") {
		t.Fatal("sendNotifyWithURL failed")
	}
	if !sendNotify(context.Background(), "t", "b") {
		t.Fatal("sendNotify failed")
	}
	if len(bodies) != 2 || bodies[0]["url"] != "/hexokit/12" {
		t.Fatalf("first payload = %+v, want url=/hexokit/12", bodies)
	}
	if _, hasURL := bodies[1]["url"]; hasURL {
		t.Fatalf("second payload unexpectedly carried url: %+v", bodies[1])
	}
}
