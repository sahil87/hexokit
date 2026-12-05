package telemetry

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"rk/internal/apphome"
	"rk/internal/clientkind"
	"rk/internal/settings"
)

var (
	testNow = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	chrome  = clientkind.Classify("Mozilla/5.0 (X11; Linux) Chrome/131")
	safari  = clientkind.Classify("Mozilla/5.0 (iPhone) Mobile Safari/604.1")
	shell   = clientkind.Classify("Mozilla/5.0 (Macintosh) Chrome/131 Electron/33")
)

type gate struct {
	at time.Time
	ok bool
}

func (g gate) ShownAt() (time.Time, bool) { return g.at, g.ok }

func isolateTelemetry(t *testing.T) string {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv(settings.ConfigDirEnv, t.TempDir())
	path, err := apphome.TelemetryPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	return path
}

func setEnabled(t *testing.T, enabled bool) {
	t.Helper()
	if err := settings.Update(func(next *settings.Settings) (bool, error) {
		next.TelemetryEnabled = enabled
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
}

func senderAt(url string) *Sender {
	return New(Config{URL: url, Version: "v2.14.0", Gate: gate{testNow.Add(-2 * GracePeriod), true}})
}

func testCollector(t *testing.T, status int) (string, chan payload) {
	t.Helper()
	calls := make(chan payload, 32)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/ping" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("unexpected request: %s %s %s", r.Method, r.URL, r.Header.Get("Content-Type"))
		}
		var ping payload
		if err := json.NewDecoder(r.Body).Decode(&ping); err != nil {
			t.Error(err)
		}
		if r.UserAgent() != "hexokit/"+ping.Version {
			t.Errorf("collector User-Agent = %q", r.UserAgent())
		}
		calls <- ping
		w.WriteHeader(status)
	}))
	t.Cleanup(server.Close)
	return server.URL + "/v1/ping", calls
}

func takePing(t *testing.T, calls <-chan payload) payload {
	t.Helper()
	select {
	case ping := <-calls:
		return ping
	default:
		t.Fatal("collector received no ping")
		return payload{}
	}
}

func requireNoPing(t *testing.T, calls <-chan payload) {
	t.Helper()
	select {
	case ping := <-calls:
		t.Fatalf("unexpected ping: %+v", ping)
	default:
	}
}

func mustReadState(t *testing.T, path string) state {
	t.Helper()
	stored, err := readState(path)
	if err != nil {
		t.Fatal(err)
	}
	return stored
}

func (s *Sender) sendAtTestTime(now time.Time) {
	s.step(context.Background(), now)
	s.step(context.Background(), now.Add(debounce))
}

func TestTelemetryDueConditions(t *testing.T) {
	cases := []struct {
		name  string
		block func(*testing.T, *Sender, string)
	}{
		{"setting off", func(t *testing.T, _ *Sender, _ string) { setEnabled(t, false) }},
		{"no collector URL", func(_ *testing.T, s *Sender, _ string) { s.cfg.URL = "" }},
		{"dev version", func(_ *testing.T, s *Sender, _ string) { s.cfg.Version = "dev" }},
		{"prerelease version", func(_ *testing.T, s *Sender, _ string) { s.cfg.Version = "v2.14.0-rc1" }},
		{"notice not shown", func(_ *testing.T, s *Sender, _ string) { s.cfg.Gate = gate{} }},
		{"grace period", func(_ *testing.T, s *Sender, _ string) { s.cfg.Gate = gate{testNow.Add(-time.Hour), true} }},
		{"retired release", func(t *testing.T, s *Sender, path string) {
			known := state{Schema: schemaVersion, InstallID: newInstallID(), RetiredVersion: s.cfg.releaseVersion()}
			if err := writeState(path, known); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := isolateTelemetry(t)
			url, calls := testCollector(t, http.StatusNoContent)
			s := senderAt(url)
			c.block(t, s, path)
			before := mustReadState(t, path)
			s.recorder.connect(testNow, chrome)
			s.sendAtTestTime(testNow)
			requireNoPing(t, calls)
			if got := mustReadState(t, path); got.InstallID != before.InstallID {
				t.Fatalf("blocked sender created or replaced an ID: %q", got.InstallID)
			}
		})
	}
	t.Run("no client", func(t *testing.T) {
		path := isolateTelemetry(t)
		url, calls := testCollector(t, http.StatusNoContent)
		senderAt(url).sendAtTestTime(testNow)
		requireNoPing(t, calls)
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("idle sender created state: %v", err)
		}
	})
}

func TestTelemetryDebounceAndCumulativeKinds(t *testing.T) {
	path := isolateTelemetry(t)
	url, calls := testCollector(t, http.StatusNoContent)
	s := senderAt(url)
	ctx := context.Background()
	s.cfg.Gate = gate{testNow.Add(-GracePeriod), true}
	s.recorder.connect(testNow, chrome)
	s.step(ctx, testNow)
	s.recorder.connect(testNow.Add(5*time.Second), safari)
	s.recorder.connect(testNow.Add(10*time.Second), chrome)
	s.recorder.disconnect(testNow.Add(12*time.Second), chrome)
	s.recorder.disconnect(testNow.Add(20*time.Second), safari)
	s.step(ctx, testNow.Add(debounce-time.Second))
	requireNoPing(t, calls)
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("state before first delivery: %v", err)
	}
	s.step(ctx, testNow.Add(debounce))
	first := takePing(t, calls)
	if !reflect.DeepEqual(first.Clients, []clientkind.Kind{chrome, safari}) {
		t.Fatalf("first ping = %+v", first)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("state permissions = %v", info.Mode().Perm())
	}

	// Restart and record a new kind. Today's previously acknowledged kinds
	// must remain in the request even when there are no live sockets for them.
	s = senderAt(url)
	then := testNow.Add(2 * debounce)
	s.recorder.connect(then, shell)
	s.sendAtTestTime(then)
	second := takePing(t, calls)
	if second.InstallID != first.InstallID || !reflect.DeepEqual(second.Clients, []clientkind.Kind{chrome, safari, shell}) {
		t.Fatalf("second ping = %+v", second)
	}
	s.recorder.connect(then.Add(2*debounce), shell)
	s.sendAtTestTime(then.Add(2 * debounce))
	requireNoPing(t, calls)
	ack := mustReadState(t, path)
	if ack.SentDay != "2026-12-06" || ack.SentCount != 2 || !reflect.DeepEqual(ack.SentClients, second.Clients) {
		t.Fatalf("durable acknowledgement = %+v", ack)
	}
}

func TestTelemetryRetryKeepsAttemptedKindsAfterRestart(t *testing.T) {
	path := isolateTelemetry(t)
	_, resume := pauseDelivery(t, http.StatusServiceUnavailable, testNow)
	if got := mustReadState(t, path); got.SentCount != 1 || len(got.Acknowledged) != 0 ||
		!reflect.DeepEqual(got.Attempted, []clientkind.Kind{chrome}) {
		t.Fatalf("state during first request = %+v", got)
	}
	first := resume()

	url, calls := testCollector(t, http.StatusNoContent)
	s := senderAt(url)
	next := testNow.Add(2 * debounce)
	s.recorder.connect(next, safari)
	s.sendAtTestTime(next)
	want := []clientkind.Kind{chrome, safari}
	if retry := takePing(t, calls); retry.InstallID != first.InstallID || !reflect.DeepEqual(retry.Clients, want) {
		t.Fatalf("retry = %+v, want client kinds %v and install ID %q", retry, want, first.InstallID)
	}
	if got := mustReadState(t, path); got.SentCount != 2 || !reflect.DeepEqual(got.SentClients, want) {
		t.Fatalf("state after successful retry = %+v", got)
	}
}

func TestTelemetryResponses(t *testing.T) {
	for _, tc := range []struct {
		code         int
		ack, retired bool
	}{
		{http.StatusNoContent, true, false},
		{http.StatusBadRequest, true, false},
		{http.StatusNotFound, true, false},
		{http.StatusMethodNotAllowed, true, false},
		{http.StatusRequestEntityTooLarge, true, false},
		{http.StatusGone, false, true},
		{http.StatusTooManyRequests, false, false},
		{http.StatusServiceUnavailable, false, false},
	} {
		t.Run(http.StatusText(tc.code), func(t *testing.T) {
			path := isolateTelemetry(t)
			url, calls := testCollector(t, tc.code)
			s := senderAt(url)
			s.recorder.connect(testNow, chrome)
			s.sendAtTestTime(testNow)
			first := takePing(t, calls)
			got := mustReadState(t, path)
			if got.SentCount != 1 || (len(got.Acknowledged) == 1) != tc.ack || (len(got.SentClients) == 1) != (tc.code == http.StatusNoContent) || (got.RetiredVersion == first.Version) != tc.retired {
				t.Fatalf("state after HTTP %d = %+v", tc.code, got)
			}
			s.sendAtTestTime(testNow.Add(2 * debounce))
			requireNoPing(t, calls)
			next := testNow.Add(4 * debounce)
			s.recorder.connect(next, chrome)
			s.sendAtTestTime(next)
			if tc.ack || tc.retired {
				requireNoPing(t, calls)
			} else if retry := takePing(t, calls); !reflect.DeepEqual(retry, first) {
				t.Fatalf("retry changed the unacknowledged payload: %+v", retry)
			}
			if tc.retired {
				s.cfg.Version = "v2.14.1"
				s.sendAtTestTime(next.Add(2 * debounce))
				if upgraded := takePing(t, calls); upgraded.InstallID != first.InstallID || upgraded.Version != "2.14.1" {
					t.Fatalf("upgraded ping = %+v", upgraded)
				}
			}
		})
	}
}

func TestTelemetryDailyCapsAndHourlyRetry(t *testing.T) {
	t.Run("attempt cap includes failures and survives restart", func(t *testing.T) {
		path := isolateTelemetry(t)
		url, calls := testCollector(t, http.StatusTooManyRequests)
		s := senderAt(url)
		for i := 0; i < maxDailyPings; i++ {
			now := testNow.Add(time.Duration(2*i) * debounce)
			s.recorder.connect(now, chrome)
			s.sendAtTestTime(now)
			takePing(t, calls)
		}
		s = senderAt(url)
		then := testNow.Add(time.Hour)
		s.recorder.connect(then, safari)
		s.sendAtTestTime(then)
		requireNoPing(t, calls)
		if got := mustReadState(t, path).SentCount; got != 12 {
			t.Fatalf("attempt count = %d, want 12", got)
		}
	})

	t.Run("same live kind retries hourly", func(t *testing.T) {
		isolateTelemetry(t)
		url, calls := testCollector(t, http.StatusTooManyRequests)
		s := senderAt(url)
		s.recorder.connect(testNow, chrome)
		s.sendAtTestTime(testNow)
		first := takePing(t, calls)
		ctx := context.Background()
		s.step(ctx, testNow.Add(retryPeriod))
		s.step(ctx, testNow.Add(retryPeriod+debounce))
		requireNoPing(t, calls)
		s.sendAtTestTime(testNow.Add(retryPeriod + debounce))
		if retry := takePing(t, calls); !reflect.DeepEqual(retry, first) {
			t.Fatalf("hourly retry changed the payload: %+v", retry)
		}
		then := testNow.Add(retryPeriod + 3*debounce)
		s.recorder.disconnect(then, chrome)
		s.sendAtTestTime(then.Add(retryPeriod + debounce))
		requireNoPing(t, calls)
	})

	t.Run("kind cap preserves the first twelve", func(t *testing.T) {
		isolateTelemetry(t)
		url, calls := testCollector(t, http.StatusNoContent)
		s := senderAt(url)
		for _, os := range []string{"Macintosh", "Linux", "Windows", "CrOS", "Android"} {
			for _, browser := range []string{"Chrome/", "Firefox/", "Safari/"} {
				s.recorder.connect(testNow, clientkind.Classify("Mozilla/5.0 ("+os+") "+browser))
			}
		}
		s.sendAtTestTime(testNow)
		got := takePing(t, calls)
		if len(got.Clients) != 12 || got.Clients[11].OS != clientkind.OSChromeOS {
			t.Fatalf("capped set = %+v", got.Clients)
		}
		s.recorder.connect(testNow.Add(2*debounce), shell)
		s.sendAtTestTime(testNow.Add(2 * debounce))
		requireNoPing(t, calls)
	})
}

func TestTelemetryMidnightAndDisconnect(t *testing.T) {
	path := isolateTelemetry(t)
	url, calls := testCollector(t, http.StatusNoContent)
	s := senderAt(url)
	before := time.Date(2026, 12, 6, 23, 55, 0, 0, time.UTC)
	s.recorder.connect(before, chrome)
	s.recorder.connect(before, chrome)
	s.recorder.connect(before, shell)
	s.recorder.disconnect(before.Add(time.Minute), chrome)
	s.recorder.disconnect(before.Add(time.Minute), shell)
	s.sendAtTestTime(before.Add(time.Minute))
	first := takePing(t, calls)
	if len(first.Clients) != 2 {
		t.Fatalf("first day lost a disconnected kind: %+v", first)
	}
	after := before.Add(6 * time.Minute).In(time.FixedZone("UTC-8", -8*60*60))
	s.sendAtTestTime(after)
	second := takePing(t, calls)
	if second.InstallID != first.InstallID || !reflect.DeepEqual(second.Clients, []clientkind.Kind{chrome}) {
		t.Fatalf("rollover payload = %+v", second)
	}
	if got := mustReadState(t, path); got.SentDay != "2026-12-07" || got.SentCount != 1 {
		t.Fatalf("state after UTC rollover = %+v", got)
	}
}

func TestTelemetryCorruptStateAndOptOut(t *testing.T) {
	path := isolateTelemetry(t)
	if err := os.WriteFile(path, []byte(`{"schema":1, "install_id": "bad-id"}`), 0600); err != nil {
		t.Fatal(err)
	}
	url, calls := testCollector(t, http.StatusNoContent)
	s := senderAt(url)
	s.recorder.connect(testNow, chrome)
	s.sendAtTestTime(testNow)
	first := takePing(t, calls)
	if !installIDPattern.MatchString(first.InstallID) {
		t.Fatalf("corrupt file yielded invalid identity: %q", first.InstallID)
	}
	setEnabled(t, false)
	s.step(context.Background(), testNow.Add(2*debounce))
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("opt-out left state: %v", err)
	}
	requireNoPing(t, calls)

	setEnabled(t, true)
	s.sendAtTestTime(testNow.Add(3 * debounce))
	if newPing := takePing(t, calls); newPing.InstallID == first.InstallID {
		t.Fatalf("re-enabled sender reused %q", first.InstallID)
	}
}

func TestTelemetryInFlightOptOut(t *testing.T) {
	path := isolateTelemetry(t)
	_, resume := pauseDelivery(t, http.StatusNoContent, testNow)
	setEnabled(t, false)
	if err := Forget(); err != nil {
		t.Fatal(err)
	}
	setEnabled(t, true)
	resume()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale response restored forgotten state: %v", err)
	}
}

func TestTelemetryTimeoutNetworkErrorAndRedirect(t *testing.T) {
	for _, mode := range []string{"timeout", "network error", "redirect"} {
		t.Run(mode, func(t *testing.T) {
			path := isolateTelemetry(t)
			redirectURL, redirected := testCollector(t, http.StatusNoContent)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch mode {
				case "timeout":
					_, _ = io.Copy(io.Discard, r.Body)
					<-r.Context().Done()
				case "network error":
					panic(http.ErrAbortHandler) // Close the connection without an HTTP response.
				case "redirect":
					http.Redirect(w, r, redirectURL, http.StatusTemporaryRedirect)
				}
			}))
			t.Cleanup(server.Close)
			s := senderAt(server.URL)
			s.recorder.connect(testNow, chrome)
			s.step(context.Background(), testNow)
			ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
			defer cancel()
			s.step(ctx, testNow.Add(debounce))
			requireNoPing(t, redirected)
			known := mustReadState(t, path)
			if known.SentCount != 1 || len(known.SentClients) != 0 || s.retry.at.IsZero() {
				t.Fatalf("%s acknowledged the payload or failed to schedule a retry: %+v", mode, known)
			}
			url, calls := testCollector(t, http.StatusNoContent)
			s.cfg.URL = url
			next := testNow.Add(2 * debounce)
			s.recorder.connect(next, chrome)
			s.sendAtTestTime(next)
			if retried := takePing(t, calls); retried.InstallID != known.InstallID {
				t.Fatalf("%s retry used a different ID: %+v", mode, retried)
			}
		})
	}
}

func TestTelemetryUnreadableSettingsBlocksSending(t *testing.T) {
	path := isolateTelemetry(t)
	if err := os.Mkdir(filepath.Join(os.Getenv(settings.ConfigDirEnv), "config.yaml"), 0700); err != nil {
		t.Fatal(err)
	}
	url, calls := testCollector(t, http.StatusNoContent)
	s := senderAt(url)
	s.recorder.connect(testNow, chrome)
	s.sendAtTestTime(testNow)
	requireNoPing(t, calls)
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unreadable config left telemetry state: %v", err)
	}
}

func TestTelemetryDiscardsClientKindsSeenWhileDisabled(t *testing.T) {
	for _, mode := range []string{"registry", "manual"} {
		t.Run(mode, func(t *testing.T) {
			path := isolateTelemetry(t)
			url, calls := testCollector(t, http.StatusNoContent)
			s := senderAt(url)
			set := func(enabled bool) {
				if mode == "registry" {
					setEnabled(t, enabled)
					return
				}
				text := "telemetry.enabled: false\n"
				if enabled {
					text = "telemetry.enabled: true\n"
				}
				if err := os.WriteFile(filepath.Join(os.Getenv(settings.ConfigDirEnv), "config.yaml"), []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
			}
			set(false)
			s.recorder.connect(testNow, safari)
			s.recorder.disconnect(testNow.Add(time.Second), safari)
			set(true)
			s.sendAtTestTime(testNow.Add(2 * debounce))
			requireNoPing(t, calls)
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("disconnected opt-out client caused an ID to be minted: %v", err)
			}

			set(false)
			then := testNow.Add(4 * debounce)
			s.recorder.connect(then, safari)
			s.recorder.connect(then, chrome)
			s.recorder.disconnect(then.Add(time.Second), safari)
			set(true)
			s.sendAtTestTime(then.Add(2 * debounce))
			if got := takePing(t, calls).Clients; !reflect.DeepEqual(got, []clientkind.Kind{chrome}) {
				t.Fatalf("opt-in sent %v, want just the still-connected kind", got)
			}
		})
	}
}

func makeStateDirReadOnly(t *testing.T, path string) func() {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root can write to a read-only directory")
	}
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0500); err != nil {
		t.Fatal(err)
	}
	restore := func() {
		t.Helper()
		if err := os.Chmod(dir, 0700); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(restore)
	return restore
}

func TestTelemetryObservedOptOutRetriesFailedDelete(t *testing.T) {
	path := isolateTelemetry(t)
	url, calls := testCollector(t, http.StatusNoContent)
	s := senderAt(url)
	s.recorder.connect(testNow, chrome)
	s.sendAtTestTime(testNow)
	old := takePing(t, calls)
	restore := makeStateDirReadOnly(t, path)

	setEnabled(t, false)
	next := testNow.Add(2 * debounce)
	s.step(context.Background(), next)
	status, err := ReadStatus(s.cfg, next)
	if err != nil || status.Enabled || !strings.HasPrefix(status.Reason, "telemetry state cannot be updated (access ") {
		t.Fatalf("status after failed cleanup = %+v, %v", status, err)
	}

	setEnabled(t, true)
	s.sendAtTestTime(next.Add(debounce))
	requireNoPing(t, calls)
	if current := mustReadState(t, path); current.InstallID != old.InstallID {
		t.Fatalf("failed cleanup left %+v, want original identity %q", current, old.InstallID)
	}

	restore()
	s.sendAtTestTime(next.Add(3 * debounce))
	if renewed := takePing(t, calls); renewed.InstallID == old.InstallID {
		t.Fatalf("re-enabled sender reused %q", old.InstallID)
	}
}

func TestTelemetryObservedOptOutRetriesFailedTempCleanup(t *testing.T) {
	path := isolateTelemetry(t)
	temp := path + ".tmp-123-0"
	if err := os.WriteFile(temp, []byte(newInstallID()), 0600); err != nil {
		t.Fatal(err)
	}
	release := holdStateLock(t, path)
	release()
	restore := makeStateDirReadOnly(t, path)
	setEnabled(t, false)
	s := senderAt("")
	s.step(context.Background(), testNow)
	status, err := ReadStatus(s.cfg, testNow)
	if err != nil || status.Enabled || !strings.HasPrefix(status.Reason, "telemetry state cannot be updated (access ") {
		t.Fatalf("status after failed temp cleanup = %+v, %v", status, err)
	}

	setEnabled(t, true)
	restore()
	status, err = ReadStatus(s.cfg, testNow)
	if err != nil || status.Enabled || status.Reason != "local telemetry temporary files are still on disk" {
		t.Fatalf("status after re-enabling with a leftover temp file = %+v, %v", status, err)
	}

	s.step(context.Background(), testNow.Add(tickPeriod))
	if _, err := os.Stat(temp); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("next trigger left a telemetry temp file: %v", err)
	}
}

func TestTelemetrySendsAndOptsOutWithoutListingStateDir(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can list a directory without read permission")
	}
	path := isolateTelemetry(t)
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0300); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0700) })
	url, calls := testCollector(t, http.StatusNoContent)
	s := senderAt(url)
	before, err := ReadStatus(s.cfg, testNow)
	if err != nil || !before.Enabled || before.Reason != "" || before.InstallID != "" {
		t.Errorf("status before sending = %+v, %v", before, err)
	}
	if _, err := os.Stat(stateLockPath(path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("status created a sidecar before sending: %v", err)
	}
	s.recorder.connect(testNow, chrome)
	s.sendAtTestTime(testNow)
	ping := takePing(t, calls)
	after, err := ReadStatus(s.cfg, testNow.Add(debounce))
	if err != nil || !after.Enabled || after.Reason != "" || after.InstallID != ping.InstallID ||
		after.SentDay != testNow.Format(time.DateOnly) || !reflect.DeepEqual(after.SentClients, ping.Clients) {
		t.Fatalf("status after 204 = %+v, %v", after, err)
	}

	setEnabled(t, false)
	if err := s.OptOut(); err != nil {
		t.Fatalf("opt-out with an unlistable state directory: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("opt-out left canonical state on disk: %v", err)
	}
	next := testNow.Add(2 * debounce)
	status, err := ReadStatus(s.cfg, next)
	if err != nil || status.Enabled || status.Reason != "disabled in settings" ||
		status.InstallID != "" || status.SentDay != "" || len(status.SentClients) != 0 {
		t.Fatalf("status after opt-out = %+v, %v", status, err)
	}

	setEnabled(t, true)
	status, err = ReadStatus(s.cfg, next)
	if err != nil || !status.Enabled || status.Reason != "" || status.InstallID != "" {
		t.Fatalf("status after re-enable = %+v, %v", status, err)
	}
	s.sendAtTestTime(next)
	if renewed := takePing(t, calls); renewed.InstallID == ping.InstallID {
		t.Fatal("re-enabled sender reused the old install ID")
	}
}

func TestTelemetryStatusReportsReadOnlyLockAfterOptOut(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can open a read-only lock file for writing")
	}
	path := isolateTelemetry(t)
	url, calls := testCollector(t, http.StatusNoContent)
	s := senderAt(url)
	s.recorder.connect(testNow, chrome)
	s.sendAtTestTime(testNow)
	old := takePing(t, calls)

	lock := stateLockPath(path)
	if err := os.Chmod(lock, 0400); err != nil {
		t.Fatal(err)
	}
	setEnabled(t, false)
	if err := s.OptOut(); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("opt-out with a read-only lock returned %v", err)
	}
	for _, enabled := range []bool{false, true} {
		setEnabled(t, enabled)
		next := testNow.Add(2 * debounce)
		s.step(context.Background(), next)
		status, err := ReadStatus(s.cfg, next)
		if err != nil || status.Enabled || !strings.HasPrefix(status.Reason, "telemetry state cannot be updated (open telemetry.json.lock:") || status.InstallID != old.InstallID {
			t.Errorf("status with preference %t and cleanup pending = %+v, %v", enabled, status, err)
		}
	}
	requireNoPing(t, calls)
	if err := os.Chmod(lock, 0600); err != nil {
		t.Fatal(err)
	}
	s.sendAtTestTime(testNow.Add(3 * debounce))
	if ping := takePing(t, calls); ping.InstallID == old.InstallID {
		t.Fatal("sender reused the old install ID after cleanup")
	}
}

func TestTelemetryStatusReportsUnreadableStateFile(t *testing.T) {
	path := isolateTelemetry(t)
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	status, err := ReadStatus(senderAt("").cfg, testNow)
	if err != nil || status.Enabled || !strings.HasPrefix(status.Reason, "telemetry state cannot be updated (read telemetry.json:") {
		t.Fatalf("status with an unreadable state file = %+v, %v", status, err)
	}
}

func TestTelemetryDoesNotSendWhenReservationCannotBeWritten(t *testing.T) {
	path := isolateTelemetry(t)
	url, calls := testCollector(t, http.StatusNoContent)
	s := senderAt(url)
	s.recorder.connect(testNow, chrome)
	s.sendAtTestTime(testNow)
	takePing(t, calls)
	before := mustReadState(t, path)
	makeStateDirReadOnly(t, path)

	next := testNow.Add(2 * debounce)
	s.recorder.connect(next, safari)
	s.sendAtTestTime(next)
	requireNoPing(t, calls)
	if got := mustReadState(t, path); !reflect.DeepEqual(got, before) {
		t.Fatalf("failed reservation changed state: %+v", got)
	}
}

func TestTelemetryStatusPreservesLastConfirmedDay(t *testing.T) {
	for _, code := range []int{http.StatusServiceUnavailable, http.StatusBadRequest, http.StatusGone} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			path := isolateTelemetry(t)
			url, calls := testCollector(t, http.StatusNoContent)
			s := senderAt(url)
			s.recorder.connect(testNow, chrome)
			s.sendAtTestTime(testNow)
			takePing(t, calls)
			s.recorder.disconnect(testNow.Add(2*debounce), chrome)

			url, calls = testCollector(t, code)
			s.cfg.URL = url
			tomorrow := testNow.Add(24 * time.Hour)
			s.recorder.connect(tomorrow, safari)
			s.sendAtTestTime(tomorrow)
			takePing(t, calls)
			status, err := ReadStatus(s.cfg, tomorrow)
			if err != nil {
				t.Fatal(err)
			}
			if status.SentDay != "2026-12-06" || !reflect.DeepEqual(status.SentClients, []clientkind.Kind{chrome}) {
				t.Fatalf("status replaced the last confirmed ping with a failed attempt: %+v", status)
			}
			if disk := mustReadState(t, path); disk.AttemptDay != "2026-12-07" || disk.SentCount != 1 {
				t.Fatalf("failed attempt did not consume a slot for the new day: %+v", disk)
			}
		})
	}
}

// pauseDelivery holds the collector response until the test resumes it.
func pauseDelivery(t *testing.T, code int, start time.Time) (*Sender, func() payload) {
	t.Helper()
	entered := make(chan payload, 1)
	resume := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body payload
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		entered <- body
		select {
		case <-resume:
			w.WriteHeader(code)
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(server.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	s := senderAt(server.URL)
	s.recorder.connect(start, chrome)
	s.step(ctx, start)
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.step(ctx, start.Add(debounce))
	}()
	var first payload
	select {
	case first = <-entered:
	case <-ctx.Done():
		t.Fatal("request never went in flight")
	}
	return s, func() payload {
		t.Helper()
		close(resume)
		select {
		case <-done:
		case <-ctx.Done():
			t.Fatal("sender did not finish processing the response")
		}
		return first
	}
}

func TestTelemetryObservesHandEditedOptOutDuringAcknowledgement(t *testing.T) {
	path := isolateTelemetry(t)
	cfg := filepath.Join(os.Getenv(settings.ConfigDirEnv), "config.yaml")
	s, resume := pauseDelivery(t, http.StatusNoContent, testNow)
	if err := os.WriteFile(cfg, []byte("telemetry.enabled: false\n"), 0600); err != nil {
		t.Fatal(err)
	}
	first := resume()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("observed opt-out during acknowledgement left an identity: %v", err)
	}

	// Re-enable before the next sender tick could observe the off setting.
	if err := os.WriteFile(cfg, []byte("telemetry.enabled: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	url, calls := testCollector(t, http.StatusNoContent)
	s.cfg.URL = url
	s.sendAtTestTime(testNow.Add(2 * debounce))
	if next := takePing(t, calls); next.InstallID == first.InstallID {
		t.Fatalf("re-enabled sender reused %q", first.InstallID)
	}
}

func TestTelemetryRecordsAcknowledgementDespiteSettingsReadError(t *testing.T) {
	for _, code := range []int{http.StatusNoContent, http.StatusBadRequest} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			path := isolateTelemetry(t)
			s, resume := pauseDelivery(t, code, testNow)
			cfg := filepath.Join(os.Getenv(settings.ConfigDirEnv), "config.yaml")
			if err := os.Mkdir(cfg, 0700); err != nil {
				t.Fatal(err)
			}
			first := resume()
			stored := mustReadState(t, path)
			if stored.InstallID != first.InstallID || stored.SentCount != 1 || !reflect.DeepEqual(stored.Acknowledged, first.Clients) {
				t.Fatalf("state after HTTP %d = %+v", code, stored)
			}
			if code == http.StatusNoContent {
				if stored.SentDay != testNow.Format(time.DateOnly) || !reflect.DeepEqual(stored.SentClients, first.Clients) {
					t.Fatalf("confirmed history after 204 = %+v", stored)
				}
			} else if stored.SentDay != "" || len(stored.SentClients) != 0 {
				t.Fatalf("rejected payload appeared in confirmed history: %+v", stored)
			}
			if err := os.Remove(cfg); err != nil {
				t.Fatal(err)
			}
			url, calls := testCollector(t, http.StatusNoContent)
			s.cfg.URL = url
			next := testNow.Add(2 * debounce)
			s.recorder.connect(next, chrome)
			s.sendAtTestTime(next)
			requireNoPing(t, calls)
		})
	}
}

func TestTelemetryRetirementSurvivesSettingsContentionAndReadFailure(t *testing.T) {
	for _, scenario := range []string{"write lock held", "unreadable settings"} {
		t.Run(scenario, func(t *testing.T) {
			path := isolateTelemetry(t)
			cfg := filepath.Join(os.Getenv(settings.ConfigDirEnv), "config.yaml")
			_, resume := pauseDelivery(t, http.StatusGone, testNow)
			var release func()
			if scenario == "write lock held" {
				lock, err := os.OpenFile(cfg+".lock", os.O_CREATE|os.O_RDWR, 0600)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = lock.Close() })
				if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
					t.Fatal(err)
				}
				release = func() { _ = lock.Close() }
			} else {
				if err := os.Mkdir(cfg, 0700); err != nil {
					t.Fatal(err)
				}
				release = func() {
					if err := os.Remove(cfg); err != nil {
						t.Fatal(err)
					}
				}
			}
			first := resume()
			if retired := mustReadState(t, path).RetiredVersion; retired != first.Version {
				t.Fatalf("retirement after 410 = %q, want %q", retired, first.Version)
			}
			release()

			url, calls := testCollector(t, http.StatusNoContent)
			s := senderAt(url)
			then := testNow.Add(2 * debounce)
			s.recorder.connect(then, chrome)
			s.sendAtTestTime(then)
			requireNoPing(t, calls)
			status, err := ReadStatus(s.cfg, then)
			if err != nil || status.Enabled || status.Reason != "the collector asked this version to stop" {
				t.Fatalf("retired status after restart = %+v, %v", status, err)
			}
			s.cfg.Version = "v2.14.1"
			s.sendAtTestTime(then.Add(2 * debounce))
			if next := takePing(t, calls); next.Version != "2.14.1" || next.InstallID != first.InstallID {
				t.Fatalf("unexpected first ping on the new release: %+v", next)
			}
		})
	}
}

func TestTelemetryRetirementSurvivesOptOut(t *testing.T) {
	for _, mode := range []string{"observed", "immediate"} {
		t.Run(mode, func(t *testing.T) {
			path := isolateTelemetry(t)
			url, calls := testCollector(t, http.StatusGone)
			s := senderAt(url)
			s.recorder.connect(testNow, chrome)
			s.sendAtTestTime(testNow)
			first := takePing(t, calls)
			if retired := mustReadState(t, path).RetiredVersion; retired != first.Version {
				t.Fatalf("retirement after 410 = %q, want %q", retired, first.Version)
			}

			setEnabled(t, false)
			next := testNow.Add(2 * debounce)
			if mode == "immediate" {
				if err := s.OptOut(); err != nil {
					t.Fatal(err)
				}
			} else {
				s.step(context.Background(), next)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			assertKeys(t, data, []string{"retired_version"})
			checkStatus := func() {
				t.Helper()
				status, err := ReadStatus(s.cfg, next)
				if err != nil || status.Enabled || status.Reason != "the collector asked this version to stop" ||
					status.InstallID != "" || status.SentDay != "" || len(status.SentClients) != 0 {
					t.Fatalf("status after opt-out = %+v, %v", status, err)
				}
			}
			checkStatus()
			setEnabled(t, true)
			s.sendAtTestTime(next)
			requireNoPing(t, calls)
			checkStatus()

			restarted := senderAt(url)
			restarted.recorder.connect(next, safari)
			restarted.sendAtTestTime(next)
			requireNoPing(t, calls)
			if got := mustReadState(t, path); got.RetiredVersion != first.Version || got.InstallID != "" {
				t.Fatalf("state after restart = %+v", got)
			}
		})
	}
}

func holdStateLock(t *testing.T, path string) func() {
	t.Helper()
	release, err := lockState(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	return release
}

func TestTelemetryCLIDisableWaitsForRetirementWrite(t *testing.T) {
	for _, previous := range []string{"", "2.13.0"} {
		t.Run("previous retirement "+previous, func(t *testing.T) {
			path := isolateTelemetry(t)
			url, calls := testCollector(t, http.StatusGone)
			s := senderAt(url)
			release := holdStateLock(t, path)
			stored := state{Schema: schemaVersion, InstallID: newInstallID(), SentDay: testNow.Format(time.DateOnly),
				SentClients: []clientkind.Kind{chrome}, SentCount: 1, RetiredVersion: previous}
			if err := writeState(path, stored); err != nil {
				t.Fatal(err)
			}
			code, err := s.post(context.Background(), s.cfg.payload(stored.InstallID, stored.SentClients))
			if err != nil || code != http.StatusGone {
				t.Fatalf("collector response = %d, %v", code, err)
			}
			retired := takePing(t, calls).Version

			setEnabled(t, false)
			done := make(chan error, 1)
			go func() { done <- Forget() }()
			select {
			case err := <-done:
				t.Fatalf("CLI finished before the daemon released the lock: %v", err)
			case <-time.After(5 * stateLockPoll):
			}
			stored.RetiredVersion = retired
			if err := writeState(path, stored); err != nil {
				t.Fatal(err)
			}
			release()
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(stateLockWait):
				t.Fatal("CLI did not finish after the daemon released the lock")
			}
			assertRetiredOnly(t, path, retired)

			setEnabled(t, true)
			restarted := senderAt(url)
			restarted.recorder.connect(testNow, safari)
			restarted.sendAtTestTime(testNow)
			requireNoPing(t, calls)
		})
	}
}

func TestTelemetryOptOutKeepsHighestRetirement(t *testing.T) {
	for _, tc := range []struct{ name, stored, observed, want string }{
		{"higher major", "9.2.0", "10.1.0", "10.1.0"},
		{"higher minor", "2.9.0", "2.10.0", "2.10.0"},
		{"higher patch on disk", "2.14.12", "2.14.9", "2.14.12"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := isolateTelemetry(t)
			if err := writeState(path, state{Schema: schemaVersion, InstallID: newInstallID(), RetiredVersion: tc.stored}); err != nil {
				t.Fatal(err)
			}
			if err := forgetState(path, tc.observed); err != nil {
				t.Fatal(err)
			}
			assertRetiredOnly(t, path, tc.want)
		})
	}
}

func TestTelemetryOptOutKeepsNewerSendersRetirement(t *testing.T) {
	path := isolateTelemetry(t)
	url, calls := testCollector(t, http.StatusGone)
	older := senderAt(url)
	newer := senderAt(url)
	newer.cfg.Version = "v2.15.0"
	older.recorder.connect(testNow, chrome)
	older.sendAtTestTime(testNow)
	if ping := takePing(t, calls); ping.Version != "2.14.0" {
		t.Fatalf("first sender posted as %s", ping.Version)
	}
	newer.recorder.connect(testNow, safari)
	newer.sendAtTestTime(testNow)
	if ping := takePing(t, calls); ping.Version != "2.15.0" {
		t.Fatalf("second sender posted as %s", ping.Version)
	}

	setEnabled(t, false)
	if err := Forget(); err != nil {
		t.Fatal(err)
	}
	assertRetiredOnly(t, path, "2.15.0")
	next := testNow.Add(2 * debounce)
	older.step(context.Background(), next)
	assertRetiredOnly(t, path, "2.15.0")

	setEnabled(t, true)
	for _, cfg := range []Config{newer.cfg, older.cfg} {
		status, err := ReadStatus(cfg, next)
		if err != nil || status.Enabled || status.Reason != "the collector asked this version to stop" {
			t.Errorf("status for version %s with a 2.15.0 retirement = %+v, %v", cfg.Version, status, err)
		}
		restarted := New(cfg)
		restarted.recorder.connect(next, safari)
		restarted.sendAtTestTime(next)
		requireNoPing(t, calls)
	}
}

func TestTelemetryReservationRetriesAfterLockTimeout(t *testing.T) {
	for _, tc := range []struct {
		name      string
		releaseAt time.Time
	}{
		{"same day", testNow.Add(2 * debounce)},
		{"before UTC rollover", time.Date(2026, 12, 6, 23, 59, 20, 0, time.UTC)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := isolateTelemetry(t)
			url, calls := testCollector(t, http.StatusNoContent)
			s := senderAt(url)
			start := tc.releaseAt.Add(-debounce - stateLockWait)
			s.recorder.connect(start, chrome)
			release := holdStateLock(t, path)
			s.sendAtTestTime(start)
			requireNoPing(t, calls)
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("timed-out reservation changed state: %v", err)
			}
			release()
			connectAt := tc.releaseAt.Add(time.Second)
			s.recorder.connect(connectAt, safari)
			s.step(context.Background(), connectAt)
			if sent := takePing(t, calls); !reflect.DeepEqual(sent.Clients, []clientkind.Kind{chrome, safari}) {
				t.Fatalf("first trigger after lock release sent %+v", sent)
			}
			if got := mustReadState(t, path); got.SentCount != 1 || got.SentDay != start.Format(time.DateOnly) {
				t.Fatalf("first trigger after lock release recorded %+v", got)
			}
		})
	}
}

func TestTelemetryRetainsCollectorResponseAfterLockTimeout(t *testing.T) {
	for _, code := range []int{http.StatusNoContent, http.StatusGone} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			path := isolateTelemetry(t)
			s, resume := pauseDelivery(t, code, testNow)
			release := holdStateLock(t, path)
			first := resume()
			if s.pendingResponse == nil || s.pendingResponse.code != code {
				t.Fatalf("response after lock timeout = %+v", s.pendingResponse)
			}
			if stored := mustReadState(t, path); stored.InstallID != first.InstallID ||
				stored.SentDay != "" || stored.RetiredVersion != "" {
				t.Fatalf("state changed while lock was held: %+v", stored)
			}
			release()
			url, calls := testCollector(t, http.StatusNoContent)
			s.cfg.URL = url
			s.sendAtTestTime(testNow.Add(2 * debounce))
			requireNoPing(t, calls)
			stored := mustReadState(t, path)
			if code == http.StatusGone && stored.RetiredVersion != first.Version {
				t.Fatalf("retirement after next trigger = %+v", stored)
			}
			if code == http.StatusNoContent && (stored.SentDay != testNow.Format(time.DateOnly) ||
				!reflect.DeepEqual(stored.SentClients, first.Clients)) {
				t.Fatalf("acknowledgement after next trigger = %+v", stored)
			}
		})
	}
}

func assertRetiredOnly(t *testing.T, path, version string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	assertKeys(t, data, []string{"retired_version"})
	if got := mustReadState(t, path).RetiredVersion; got != version {
		t.Fatalf("stored retirement = %q, want %q", got, version)
	}
}

func TestTelemetryRetriesFailedRetirementOnNextTrigger(t *testing.T) {
	path := isolateTelemetry(t)
	s, resume := pauseDelivery(t, http.StatusGone, testNow)
	restore := makeStateDirReadOnly(t, path)
	first := resume()
	if stored := mustReadState(t, path); stored.RetiredVersion != "" || stored.InstallID != first.InstallID {
		t.Fatalf("failed retirement write left %+v", stored)
	}

	url, calls := testCollector(t, http.StatusNoContent)
	s.cfg.URL = url
	next := testNow.Add(2 * debounce)
	s.recorder.connect(next, safari)
	s.sendAtTestTime(next)
	requireNoPing(t, calls)

	restore()
	s.step(context.Background(), next.Add(2*debounce))
	if stored := mustReadState(t, path); stored.RetiredVersion != first.Version {
		t.Fatalf("next trigger did not persist retirement: %+v", stored)
	}
	requireNoPing(t, calls)

	restarted := senderAt(url)
	restarted.recorder.connect(next, safari)
	restarted.sendAtTestTime(next)
	requireNoPing(t, calls)
}

func TestTelemetryKeepsNewDayWhenResponseCrossesMidnight(t *testing.T) {
	path := isolateTelemetry(t)
	before := time.Date(2026, 12, 6, 23, 58, 0, 0, time.UTC)
	s, resume := pauseDelivery(t, http.StatusNoContent, before)
	after := before.Add(3 * time.Minute)
	s.recorder.connect(after, safari)
	s.recorder.disconnect(after.Add(time.Second), safari)
	first := resume()
	if ack := mustReadState(t, path); ack.SentDay != "2026-12-06" || !reflect.DeepEqual(ack.SentClients, first.Clients) {
		t.Fatalf("acknowledgement was recorded on the wrong day: %+v", ack)
	}

	want := []clientkind.Kind{chrome, safari}
	// A scheduler snapshot from before midnight must leave the new day intact.
	observation, err := s.recorder.snapshot(before)
	if err != nil || observation.day != "2026-12-07" || !reflect.DeepEqual(observation.clients, want) {
		t.Fatalf("new day's observations after acknowledgement = %+v, %v", observation, err)
	}
	url, calls := testCollector(t, http.StatusNoContent)
	s.cfg.URL = url
	s.sendAtTestTime(after.Add(debounce))
	if next := takePing(t, calls); next.InstallID != first.InstallID || !reflect.DeepEqual(next.Clients, want) {
		t.Fatalf("new day's ping = %+v, want clients %v and the same install ID", next, want)
	}
}

func TestTelemetryReadFailurePreservesPreviouslyObservedKinds(t *testing.T) {
	isolateTelemetry(t)
	url, calls := testCollector(t, http.StatusNoContent)
	s := senderAt(url)
	s.recorder.connect(testNow, safari)
	s.recorder.disconnect(testNow.Add(time.Second), safari)
	cfg := filepath.Join(os.Getenv(settings.ConfigDirEnv), "config.yaml")
	if err := os.Mkdir(cfg, 0700); err != nil {
		t.Fatal(err)
	}
	next := testNow.Add(2 * debounce)
	s.sendAtTestTime(next)
	requireNoPing(t, calls)
	s.recorder.connect(next.Add(debounce), chrome)
	if err := os.Remove(cfg); err != nil {
		t.Fatal(err)
	}
	s.sendAtTestTime(next.Add(2 * debounce))
	if got := takePing(t, calls).Clients; !reflect.DeepEqual(got, []clientkind.Kind{safari, chrome}) {
		t.Fatalf("after read recovery, clients = %+v; want eligible Safari and connected Chrome", got)
	}
}

type noticeFunc func() (time.Time, bool)

func (fn noticeFunc) ShownAt() (time.Time, bool) { return fn() }

func TestTelemetryObservesOptOutAfterReservingBeforePost(t *testing.T) {
	path := isolateTelemetry(t)
	cfg := filepath.Join(os.Getenv(settings.ConfigDirEnv), "config.yaml")
	url, calls := testCollector(t, http.StatusNoContent)
	s := senderAt(url)
	s.recorder.connect(testNow, chrome)
	s.step(context.Background(), testNow)

	// Change the setting inside the reservation's gate check, after its
	// preference read and before the transport's final recheck.
	originalGate := s.cfg.Gate
	var checks int
	s.cfg.Gate = noticeFunc(func() (time.Time, bool) {
		checks++
		if checks == 3 {
			if err := os.WriteFile(cfg, []byte("telemetry.enabled: false\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		return originalGate.ShownAt()
	})
	s.step(context.Background(), testNow.Add(debounce))
	if checks != 3 {
		t.Fatalf("saw %d gate checks, want 3 including the reservation", checks)
	}
	requireNoPing(t, calls)
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("observed pre-POST opt-out left an identity: %v", err)
	}
}
