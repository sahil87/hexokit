package telemetry

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	shared "github.com/sahil87/shll/src/telemetry"
	"github.com/sahil87/shll/src/telemetry/telemetrytest"
	"github.com/sahil87/shll/src/telemetry/upload"

	"hexokit/internal/apphome"
	"hexokit/internal/clientkind"
	"hexokit/internal/settings"
)

const releaseVersion = "v2.14.0"

var (
	testNow = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	chrome  = clientkind.Classify("Mozilla/5.0 (X11; Linux) Chrome/131")
	safari  = clientkind.Classify("Mozilla/5.0 (iPhone) Mobile Safari/604.1")
	shell   = clientkind.Classify("Mozilla/5.0 (Macintosh) Chrome/131 Electron/33")

	chromeClient = shared.Client{Surface: "browser", OS: "linux", Browser: "chrome", Form: "desktop"}
	safariClient = shared.Client{Surface: "browser", OS: "ios", Browser: "safari", Form: "mobile"}
	shellClient  = shared.Client{Surface: "shell", OS: "macos", Browser: "electron", Form: "desktop"}
)

type gate struct {
	at time.Time
	ok bool
}

func (g gate) ShownAt() (time.Time, bool) { return g.at, g.ok }

var shownLongAgo = gate{testNow.Add(-2 * GracePeriod), true}

type noticeFunc func() (time.Time, bool)

func (fn noticeFunc) ShownAt() (time.Time, bool) { return fn() }

// ping is the contract's request body. Decoding rejects any other field.
// The shared sender orders client kinds by surface, OS, browser, then form.
type ping struct {
	Schema    int             `json:"schema"`
	Tool      string          `json:"tool"`
	InstallID string          `json:"install_id"`
	Version   string          `json:"version"`
	OS        string          `json:"os"`
	Arch      string          `json:"arch"`
	Channel   string          `json:"channel"`
	Clients   []shared.Client `json:"clients"`
}

// rig is one isolated machine: a local collector, a temporary home, a
// settings directory, and a clock shared by the sender and the shared library.
type rig struct {
	t     *testing.T
	now   time.Time
	calls chan ping
	// status is the collector's answer. Tests change it between sends.
	status atomic.Int32
	// hold, when set, keeps each request open until the test closes it.
	hold chan struct{}
}

func newRig(t *testing.T) *rig { return newRigAt(t, testNow) }

// newRigAt starts the clock at now, which is also when the machine notice is
// recorded as shown two grace periods earlier.
func newRigAt(t *testing.T, now time.Time) *rig {
	t.Helper()
	r := &rig{t: t, now: now, calls: make(chan ping, 8)}
	r.status.Store(http.StatusNoContent)
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body ping
		decoder := json.NewDecoder(req.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&body); err != nil {
			t.Errorf("collector could not decode the request: %v", err)
		}
		if req.Method != http.MethodPost || req.UserAgent() != body.Tool+"/"+body.Version {
			t.Errorf("unexpected request: %s as %q", req.Method, req.UserAgent())
		}
		r.calls <- body
		if r.hold != nil {
			<-r.hold
		}
		w.WriteHeader(int(r.status.Load()))
	}))
	t.Cleanup(collector.Close)
	telemetrytest.SetNow(t, func() time.Time { return r.now })
	telemetrytest.Isolate(t, collector.URL)
	t.Setenv(settings.ConfigDirEnv, t.TempDir())
	return r
}

// sender builds a sender for a binary the release workflow stamped and gives
// it the step Run takes when the daemon starts.
func (r *rig) sender(version string, notice NoticeGate) *Sender {
	return r.build(Config{Version: version, Release: true, Gate: notice})
}

func (r *rig) build(cfg Config) *Sender {
	s := New(cfg)
	s.step(context.Background(), r.now)
	return s
}

// prime gives the machine its install ID, as an earlier ping would have.
func (r *rig) prime() {
	r.t.Helper()
	upload.Send(context.Background(), tool, releaseVersion, nil)
	r.take()
}

func (r *rig) step(s *Sender, now time.Time) {
	r.now = now
	s.step(context.Background(), now)
}

// deliver runs the sender through one debounce starting at now. The first
// step absorbs a change to the machine's shared file, the second arms the
// debounce, and the third is due.
func (r *rig) deliver(s *Sender, now time.Time) {
	r.step(s, now)
	r.step(s, now)
	r.step(s, now.Add(debounce))
}

func (r *rig) take() ping {
	r.t.Helper()
	select {
	case body := <-r.calls:
		return body
	default:
		r.t.Fatal("collector received no ping")
		return ping{}
	}
}

func (r *rig) quiet() {
	r.t.Helper()
	select {
	case body := <-r.calls:
		r.t.Fatalf("unexpected ping carrying %d client kinds", len(body.Clients))
	default:
	}
}

func setSwitch(t *testing.T, enabled bool) {
	t.Helper()
	if err := settings.Update(func(next *settings.Settings) (bool, error) {
		next.TelemetryEnabled = enabled
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestReleaseBuildPingsThenOnlyForANewKind(t *testing.T) {
	r := newRig(t)
	s := r.sender(releaseVersion, shownLongAgo)
	s.recorder.connect(testNow, chrome)
	r.step(s, testNow)
	s.recorder.connect(testNow.Add(5*time.Second), safari)
	s.recorder.disconnect(testNow.Add(20*time.Second), safari)
	r.step(s, testNow.Add(debounce-time.Second))
	r.quiet()
	r.step(s, testNow.Add(debounce))
	first := r.take()
	want := ping{
		Schema: 1, Tool: "hexokit", InstallID: shared.ReadMachine().InstallID, Version: "2.14.0",
		OS: first.OS, Arch: first.Arch, Channel: "other", Clients: []shared.Client{safariClient, chromeClient},
	}
	if first.InstallID == "" || !reflect.DeepEqual(first, want) {
		t.Fatalf("first ping = %+v, want %+v", first, want)
	}

	later := testNow.Add(time.Hour)
	s.recorder.connect(later, chrome)
	r.deliver(s, later)
	r.quiet()

	s.recorder.connect(later.Add(time.Hour), shell)
	r.deliver(s, later.Add(time.Hour))
	second := r.take()
	if second.InstallID != first.InstallID || !reflect.DeepEqual(second.Clients, []shared.Client{safariClient, chromeClient, shellClient}) {
		t.Fatalf("second ping = %+v, want the cumulative set under the same ID", second)
	}
	r.deliver(s, later.Add(2*time.Hour))
	r.quiet()
}

func TestNothingIsSent(t *testing.T) {
	for _, tc := range []struct {
		name    string
		version string
		notice  NoticeGate
		close   func(*testing.T)
		// stops marks a gate that cannot open again within the process.
		stops bool
	}{
		{name: "development build", version: "dev", notice: shownLongAgo, stops: true},
		{name: "prerelease build", version: "v2.14.0-rc1", notice: shownLongAgo, stops: true},
		{name: "DO_NOT_TRACK", version: releaseVersion, notice: shownLongAgo, stops: true, close: func(t *testing.T) { t.Setenv("DO_NOT_TRACK", "1") }},
		{name: "CI", version: releaseVersion, notice: shownLongAgo, stops: true, close: func(t *testing.T) { t.Setenv("CI", "true") }},
		{name: "HexoKit switch off", version: releaseVersion, notice: shownLongAgo, close: func(t *testing.T) { setSwitch(t, false) }},
		{name: "shared opt-out", version: releaseVersion, notice: shownLongAgo, close: func(t *testing.T) {
			if err := shared.Disable(); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "unreadable settings", version: releaseVersion, notice: shownLongAgo, close: func(t *testing.T) {
			if err := os.Mkdir(filepath.Join(os.Getenv(settings.ConfigDirEnv), "config.yaml"), 0700); err != nil {
				t.Fatal(err)
			}
		}},
		// newRig records the machine notice as shown, as a tool's terminal
		// notice would. The in-app notice still has to appear.
		{name: "in-app notice never shown", version: releaseVersion, notice: gate{}},
		{name: "no notice gate", version: releaseVersion},
		{name: "in-app notice shown an hour ago", version: releaseVersion, notice: gate{testNow.Add(-time.Hour), true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			if tc.close != nil {
				tc.close(t)
			}
			s := r.sender(tc.version, tc.notice)
			s.recorder.connect(testNow, chrome)
			r.deliver(s, testNow)
			if s.stopped != tc.stops {
				t.Fatalf("sender stopped = %t, want %t", s.stopped, tc.stops)
			}
			r.deliver(s, testNow.Add(recheckPeriod+tickPeriod))
			r.quiet()
			if id := shared.ReadMachine().InstallID; id != "" {
				t.Fatalf("a closed gate created install ID %q", id)
			}
		})
	}
	t.Run("no client", func(t *testing.T) {
		r := newRig(t)
		r.deliver(r.sender(releaseVersion, shownLongAgo), testNow)
		r.quiet()
	})
}

func TestOnlyABuildWithTheReleaseStampSends(t *testing.T) {
	const version = "3.28.4"
	r := newRig(t)
	local := r.build(Config{Version: version, Gate: shownLongAgo})
	local.recorder.connect(testNow, chrome)
	r.deliver(local, testNow)
	r.deliver(local, testNow.Add(recheckPeriod+tickPeriod))
	r.quiet()
	if !local.stopped {
		t.Fatal("a build without the release stamp keeps trying to send")
	}
	if id := shared.ReadMachine().InstallID; id != "" {
		t.Fatalf("a build without the release stamp created install ID %q", id)
	}

	official := r.build(Config{Version: version, Release: true, Gate: shownLongAgo})
	official.recorder.connect(testNow, chrome)
	r.deliver(official, testNow)
	if got := r.take(); got.Version != version || !reflect.DeepEqual(got.Clients, []shared.Client{chromeClient}) {
		t.Fatalf("ping from the stamped build = %+v", got)
	}
}

func TestSendingStartsADayAfterTheInAppNotice(t *testing.T) {
	r := newRig(t)
	dir, err := shared.StateDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "notice.json")); err != nil {
		t.Fatal(err)
	}
	shown := testNow.Add(-time.Hour)
	s := r.sender(releaseVersion, gate{shown, true})
	s.recorder.connect(testNow, chrome)
	r.deliver(s, testNow)
	r.quiet()
	if recorded, ok := shared.NoticeShownAt(); !ok || !recorded.Equal(shown) {
		t.Fatalf("shared notice record = %v, %v; want the in-app mark %v", recorded, ok, shown)
	}
	r.deliver(s, shown.Add(GracePeriod-2*debounce))
	r.quiet()
	r.deliver(s, shown.Add(GracePeriod))
	if got := r.take().Clients; !reflect.DeepEqual(got, []shared.Client{chromeClient}) {
		t.Fatalf("ping after the grace period = %+v", got)
	}
}

func TestInAppMarkReplacesALostSharedRecord(t *testing.T) {
	r := newRig(t)
	s := r.sender(releaseVersion, shownLongAgo)
	r.step(s, testNow)
	dir, err := shared.StateDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "notice.json")); err != nil {
		t.Fatal(err)
	}
	s.recorder.connect(testNow, chrome)
	r.deliver(s, testNow)
	r.quiet()
	r.deliver(s, testNow.Add(debounce+recheckPeriod))
	r.take()
}

func TestRestartOnTheSameDayDoesNotResend(t *testing.T) {
	r := newRig(t)
	s := r.sender(releaseVersion, shownLongAgo)
	s.recorder.connect(testNow, chrome)
	r.deliver(s, testNow)
	first := r.take()

	restarted := r.sender(releaseVersion, shownLongAgo)
	later := testNow.Add(time.Hour)
	restarted.recorder.connect(later, chrome)
	r.deliver(restarted, later)
	r.quiet()

	restarted.recorder.connect(later.Add(time.Hour), shell)
	r.deliver(restarted, later.Add(time.Hour))
	second := r.take()
	if second.InstallID != first.InstallID || !reflect.DeepEqual(second.Clients, []shared.Client{chromeClient, shellClient}) {
		t.Fatalf("ping after restart = %+v, want the day's cumulative set", second)
	}
}

func TestClientConnectedAcrossMidnightCountsOnTheNewDay(t *testing.T) {
	r := newRig(t)
	s := r.sender(releaseVersion, shownLongAgo)
	before := time.Date(2026, 12, 6, 23, 55, 0, 0, time.UTC)
	s.recorder.connect(before, chrome)
	s.recorder.connect(before, shell)
	s.recorder.disconnect(before.Add(time.Minute), shell)
	r.deliver(s, before.Add(time.Minute))
	if got := r.take().Clients; len(got) != 2 {
		t.Fatalf("first day lost a disconnected kind: %+v", got)
	}
	// The first ping created the machine's shared file, so this one step sees
	// both that change and the new day, and the next is due one debounce on.
	after := before.Add(6 * time.Minute).In(time.FixedZone("UTC-8", -8*60*60))
	r.step(s, after)
	r.step(s, after.Add(debounce))
	if got := r.take().Clients; !reflect.DeepEqual(got, []shared.Client{chromeClient}) {
		t.Fatalf("new day's ping = %+v, want only the client still connected", got)
	}
	if day := shared.Inspect(tool, releaseVersion, "", nil).LastDay; day != "2026-12-07" {
		t.Fatalf("last day sent = %q", day)
	}
}

func TestCollectorAnswers(t *testing.T) {
	t.Run("a rejected payload is not retried that day", func(t *testing.T) {
		r := newRig(t)
		r.status.Store(http.StatusBadRequest)
		s := r.sender(releaseVersion, shownLongAgo)
		s.recorder.connect(testNow, chrome)
		r.deliver(s, testNow)
		r.take()
		r.deliver(s, testNow.Add(recheckPeriod+tickPeriod))
		r.quiet()
	})
	t.Run("410 stops this version and an upgrade sends again", func(t *testing.T) {
		r := newRig(t)
		r.status.Store(http.StatusGone)
		s := r.sender(releaseVersion, shownLongAgo)
		s.recorder.connect(testNow, chrome)
		r.deliver(s, testNow)
		r.take()
		if !s.stopped {
			t.Fatal("a retired sender keeps running")
		}
		r.status.Store(http.StatusNoContent)
		later := testNow.Add(time.Hour)
		for _, version := range []string{releaseVersion, "v2.13.9"} {
			retired := r.sender(version, shownLongAgo)
			retired.recorder.connect(later, chrome)
			r.deliver(retired, later)
			r.quiet()
			if !retired.stopped {
				t.Fatalf("version %s keeps running after the collector retired %s", version, releaseVersion)
			}
		}
		upgraded := r.sender("v2.14.1", shownLongAgo)
		upgraded.recorder.connect(later, chrome)
		r.deliver(upgraded, later)
		if got := r.take().Version; got != "2.14.1" {
			t.Fatalf("upgraded ping version = %q", got)
		}
	})
	t.Run("an unanswered day is retried while a client stays connected", func(t *testing.T) {
		r := newRig(t)
		r.prime()
		r.status.Store(http.StatusServiceUnavailable)
		s := r.sender(releaseVersion, shownLongAgo)
		s.recorder.connect(testNow, chrome)
		r.deliver(s, testNow)
		failed := r.take()
		attempted := testNow.Add(debounce)
		if !s.retry.at.Equal(attempted.Add(recheckPeriod)) {
			t.Fatalf("recheck at %v, want %v", s.retry.at, attempted.Add(recheckPeriod))
		}

		// The shared sender holds an unanswered request off by itself, so a
		// quiet collector proves nothing here: no send may even be armed.
		s.recorder.connect(attempted.Add(time.Minute), safari)
		r.step(s, attempted.Add(time.Minute))
		if !s.sendAt.IsZero() || !s.retry.waiting(observation{active: true}, r.now) {
			t.Fatalf("a send is armed for %v inside the recheck wait", s.sendAt)
		}
		r.step(s, attempted.Add(time.Minute+debounce))
		r.quiet()

		r.status.Store(http.StatusNoContent)
		r.deliver(s, attempted.Add(recheckPeriod))
		retried := r.take()
		if retried.InstallID != failed.InstallID || !reflect.DeepEqual(retried.Clients, []shared.Client{safariClient, chromeClient}) {
			t.Fatalf("retry = %+v", retried)
		}
	})
	t.Run("an unanswered day waits for a client once none is connected", func(t *testing.T) {
		r := newRig(t)
		r.prime()
		r.status.Store(http.StatusServiceUnavailable)
		s := r.sender(releaseVersion, shownLongAgo)
		s.recorder.connect(testNow, chrome)
		r.deliver(s, testNow)
		r.take()
		s.recorder.disconnect(testNow.Add(2*debounce), chrome)
		r.status.Store(http.StatusNoContent)
		later := testNow.Add(2 * recheckPeriod)
		r.deliver(s, later)
		r.quiet()
		if today, err := s.recorder.snapshot(r.now); err != nil || len(today.clients) != 1 || !s.retry.waiting(today, r.now) {
			t.Fatalf("the unanswered kind is not waiting for a client: %+v, %v", today, err)
		}
		s.recorder.connect(later.Add(time.Hour), chrome)
		r.deliver(s, later.Add(time.Hour))
		r.take()
	})
}

func TestSharedOptOutIsHonouredAndLifted(t *testing.T) {
	r := newRig(t)
	s := r.sender(releaseVersion, shownLongAgo)
	s.recorder.connect(testNow, chrome)
	r.deliver(s, testNow)
	first := r.take()

	if err := shared.Disable(); err != nil {
		t.Fatal(err)
	}
	off := testNow.Add(time.Hour)
	s.recorder.connect(off, shell)
	s.recorder.connect(off, safari)
	s.recorder.disconnect(off.Add(time.Second), safari)
	r.deliver(s, off)
	r.quiet()
	r.deliver(s, off.Add(recheckPeriod))
	r.quiet()

	// Safari came and went while telemetry was off for the machine, so it is
	// never reported. Chrome and the shell are still connected.
	if err := shared.Enable(); err != nil {
		t.Fatal(err)
	}
	r.deliver(s, off.Add(2*recheckPeriod))
	second := r.take()
	if second.InstallID == first.InstallID || !reflect.DeepEqual(second.Clients, []shared.Client{chromeClient, shellClient}) {
		t.Fatalf("ping after the shared opt-out was lifted = %+v, want a new ID and the two connected kinds", second)
	}
}

func TestKindSeenWhileTheMachineSwitchMayHaveBeenOffIsDropped(t *testing.T) {
	r := newRig(t)
	s := r.sender(releaseVersion, shownLongAgo)
	s.recorder.connect(testNow, chrome)
	r.deliver(s, testNow)
	first := r.take()

	// The sender takes no step between these: it never sees the switch off.
	if err := shared.Disable(); err != nil {
		t.Fatal(err)
	}
	later := testNow.Add(time.Hour)
	s.recorder.connect(later, safari)
	s.recorder.disconnect(later.Add(time.Second), safari)
	if err := shared.Enable(); err != nil {
		t.Fatal(err)
	}
	r.deliver(s, later.Add(time.Minute))
	second := r.take()
	if second.InstallID == first.InstallID || !reflect.DeepEqual(second.Clients, []shared.Client{chromeClient}) {
		t.Fatalf("ping after the switch went off and on = %+v, want only the client still connected, under the new ID", second)
	}
}

// rewriteSharedFile replaces the machine's shared telemetry file the way the
// shared sender does, through a rename.
func rewriteSharedFile(t *testing.T, content string) {
	t.Helper()
	path := shared.ReadMachine().ConfigPath
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".next", []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".next", path); err != nil {
		t.Fatal(err)
	}
}

func TestKindSeenWhileOnlyTheOptOutMarkerRemainsIsDropped(t *testing.T) {
	r := newRig(t)
	s := r.sender(releaseVersion, shownLongAgo)
	s.recorder.connect(testNow, chrome)
	r.deliver(s, testNow)
	r.take()

	// An opt-out that could not take the file's lock leaves a marker beside
	// it. Turning telemetry back on rewrites the file first and removes the
	// marker second; the sender steps between the two.
	if err := shared.Disable(); err != nil {
		t.Fatal(err)
	}
	path := shared.ReadMachine().ConfigPath
	if err := os.WriteFile(path+".disabled", []byte(`{"disabled": true}`), 0600); err != nil {
		t.Fatal(err)
	}
	later := testNow.Add(time.Hour)
	r.step(s, later)
	rewriteSharedFile(t, `{"disabled": false}`)
	r.step(s, later.Add(time.Second))
	s.recorder.connect(later.Add(2*time.Second), safari)
	s.recorder.disconnect(later.Add(3*time.Second), safari)
	if err := os.Remove(path + ".disabled"); err != nil {
		t.Fatal(err)
	}
	r.deliver(s, later.Add(time.Minute))
	if got := r.take().Clients; !reflect.DeepEqual(got, []shared.Client{chromeClient}) {
		t.Fatalf("ping = %+v, want only the client still connected once the marker was gone", got)
	}
}

func TestKindSeenUnderTheMarkerWithNothingConnectedIsDropped(t *testing.T) {
	r := newRig(t)
	if err := shared.Disable(); err != nil {
		t.Fatal(err)
	}
	path := shared.ReadMachine().ConfigPath
	if err := os.WriteFile(path+".disabled", []byte(`{"disabled": true}`), 0600); err != nil {
		t.Fatal(err)
	}
	s := r.sender(releaseVersion, shownLongAgo)
	// Nothing is connected, so no step reads the switch as off: only the
	// marker's removal can tell the sender that telemetry was off.
	rewriteSharedFile(t, `{"disabled": false}`)
	r.step(s, testNow.Add(time.Second))
	if !s.sendAt.IsZero() {
		t.Fatalf("a change with no client connected armed a send for %v", s.sendAt)
	}
	s.recorder.connect(testNow.Add(2*time.Second), safari)
	s.recorder.disconnect(testNow.Add(3*time.Second), safari)
	if err := os.Remove(path + ".disabled"); err != nil {
		t.Fatal(err)
	}
	r.deliver(s, testNow.Add(time.Minute))
	r.quiet()

	// A connection just before an idle step's change would have been due
	// starts its own full debounce.
	connected := testNow.Add(time.Hour)
	s.recorder.connect(connected, chrome)
	r.step(s, connected)
	r.step(s, connected.Add(debounce-time.Second))
	r.quiet()
	r.step(s, connected.Add(debounce))
	if got := r.take().Clients; !reflect.DeepEqual(got, []shared.Client{chromeClient}) {
		t.Fatalf("ping = %+v, want only the client that connected after the marker was gone", got)
	}
}

func TestClientConnectedThroughAMachineOptOutCountsAgain(t *testing.T) {
	r := newRig(t)
	if err := shared.Disable(); err != nil {
		t.Fatal(err)
	}
	s := r.sender(releaseVersion, shownLongAgo)
	s.recorder.connect(testNow, chrome)
	r.deliver(s, testNow)
	r.quiet()
	// The switch came back on between a step's reading of it and its look at
	// the file: the step holds "off" beside the stamp of the enabled file.
	if err := shared.Enable(); err != nil {
		t.Fatal(err)
	}
	s.stamp = readSharedStamp()
	r.deliver(s, testNow.Add(time.Hour))
	if got := r.take().Clients; !reflect.DeepEqual(got, []shared.Client{chromeClient}) {
		t.Fatalf("ping = %+v, want the client that stayed connected", got)
	}
}

func TestShortConnectionAfterTheMachineSwitchComesBackIsReported(t *testing.T) {
	r := newRig(t)
	s := r.sender(releaseVersion, shownLongAgo)
	if err := shared.Disable(); err != nil {
		t.Fatal(err)
	}
	s.recorder.connect(testNow, chrome)
	r.deliver(s, testNow)
	s.recorder.disconnect(testNow.Add(2*debounce), chrome)
	r.quiet()

	if err := shared.Enable(); err != nil {
		t.Fatal(err)
	}
	idle := testNow.Add(time.Hour)
	r.step(s, idle)
	s.recorder.connect(idle.Add(time.Minute), safari)
	s.recorder.disconnect(idle.Add(time.Minute+time.Second), safari)
	r.deliver(s, idle.Add(2*time.Minute))
	if got := r.take().Clients; !reflect.DeepEqual(got, []shared.Client{safariClient}) {
		t.Fatalf("ping = %+v, want the client that connected after telemetry came back on", got)
	}
}

func TestSwitchOffWaitsForTheRequestInFlight(t *testing.T) {
	r := newRig(t)
	r.hold = make(chan struct{})
	answer := sync.OnceFunc(func() { close(r.hold) })
	t.Cleanup(answer)
	s := r.sender(releaseVersion, shownLongAgo)
	s.recorder.connect(testNow, chrome)
	r.step(s, testNow)
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		s.step(context.Background(), testNow.Add(debounce))
	}()
	select {
	case <-r.calls:
	case <-time.After(5 * time.Second):
		t.Fatal("the request never reached the collector")
	}

	var answered atomic.Bool
	saved := make(chan error, 1)
	go func() {
		saved <- WhileNotSending(func() error {
			if !answered.Load() {
				t.Error("the switch was written while a request was in flight")
			}
			return settings.Update(func(next *settings.Settings) (bool, error) {
				next.TelemetryEnabled = false
				return true, nil
			})
		})
	}()
	select {
	case err := <-saved:
		t.Fatalf("the switch-off returned (%v) before the request ended", err)
	case <-time.After(100 * time.Millisecond):
	}
	answered.Store(true)
	answer()
	if err := <-saved; err != nil {
		t.Fatal(err)
	}
	<-sent
}

func TestNoRequestStartsWhileTheSwitchIsBeingWritten(t *testing.T) {
	r := newRig(t)
	s := r.sender(releaseVersion, shownLongAgo)
	s.recorder.connect(testNow, chrome)
	r.step(s, testNow)

	writing, written := make(chan struct{}), make(chan struct{})
	saved := make(chan error, 1)
	go func() {
		saved <- WhileNotSending(func() error {
			close(writing)
			<-written
			return settings.Update(func(next *settings.Settings) (bool, error) {
				next.TelemetryEnabled = false
				return true, nil
			})
		})
	}()
	<-writing
	r.step(s, testNow.Add(debounce))
	r.quiet()
	close(written)
	if err := <-saved; err != nil {
		t.Fatal(err)
	}
	r.deliver(s, testNow.Add(2*debounce))
	r.quiet()
	if id := shared.ReadMachine().InstallID; id != "" {
		t.Fatalf("a request was reserved around a switch-off: install ID %q", id)
	}
}

func TestMachineSwitchCycleWithinADueStepSendsNothingSeenDuringIt(t *testing.T) {
	r := newRig(t)
	var s *Sender
	due := false
	s = r.sender(releaseVersion, noticeFunc(func() (time.Time, bool) {
		if due {
			// Between this step vouching for its kinds and the request.
			if err := shared.Disable(); err != nil {
				t.Error(err)
			}
			s.recorder.connect(r.now, safari)
			s.recorder.disconnect(r.now, safari)
			if err := shared.Enable(); err != nil {
				t.Error(err)
			}
		}
		return shownLongAgo.ShownAt()
	}))
	s.recorder.connect(testNow, chrome)
	r.step(s, testNow)
	due = true
	r.step(s, testNow.Add(debounce))
	r.quiet()
	due = false
	r.deliver(s, testNow.Add(2*debounce))
	if got := r.take().Clients; !reflect.DeepEqual(got, []shared.Client{chromeClient}) {
		t.Fatalf("ping after the switch went off and on mid-step = %+v, want only the client still connected", got)
	}
}

func TestSwitchWriteFailsWithoutSavingWhenTheLockCannotBeHad(t *testing.T) {
	newRig(t)
	previous := switchLockWait
	switchLockWait = 50 * time.Millisecond
	t.Cleanup(func() { switchLockWait = previous })
	release, err := settings.LockTelemetrySwitch(0)
	if err != nil {
		t.Fatal(err)
	}
	saved := false
	save := func() error {
		saved = true
		return nil
	}
	// The lock sits beside the settings file: a writer with another state
	// home still meets the daemon's lock.
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := WhileNotSending(save); err == nil || saved {
		t.Fatalf("a writer that could not take the lock saved the switch (saved %t, error %v)", saved, err)
	}
	release()
	if err := WhileNotSending(save); err != nil || !saved {
		t.Fatalf("a writer with the lock free: saved %t, error %v", saved, err)
	}
}

func TestSwitchTurnedOffDuringTheNoticeReadIsHonoured(t *testing.T) {
	r := newRigAt(t, testNow)
	due := false
	s := r.sender(releaseVersion, noticeFunc(func() (time.Time, bool) {
		if due {
			setSwitch(t, false)
		}
		return shownLongAgo.ShownAt()
	}))
	s.recorder.connect(testNow, chrome)
	r.step(s, testNow)
	due = true
	r.step(s, testNow.Add(debounce))
	r.quiet()
	if id := shared.ReadMachine().InstallID; id != "" {
		t.Fatalf("an opt-out that landed before the request still created install ID %q", id)
	}
}

func TestMidnightStartsANewDebounce(t *testing.T) {
	armed := time.Date(2026, 12, 6, 23, 59, 20, 0, time.UTC)
	r := newRigAt(t, armed)
	s := r.sender(releaseVersion, gate{armed.Add(-2 * GracePeriod), true})
	s.recorder.connect(armed, chrome)
	r.step(s, armed)
	midnight := time.Date(2026, 12, 7, 0, 0, 5, 0, time.UTC)
	r.step(s, midnight)
	s.recorder.connect(midnight.Add(5*time.Second), safari)
	r.step(s, armed.Add(debounce))
	r.quiet()
	r.step(s, midnight.Add(debounce))
	if got := r.take().Clients; !reflect.DeepEqual(got, []shared.Client{safariClient, chromeClient}) {
		t.Fatalf("first ping of the new day = %+v, want both clients in one ping", got)
	}
}

func TestUnreadableSharedFileCannotStallStartOrAConnection(t *testing.T) {
	newRig(t)
	path := shared.ReadMachine().ConfigPath
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	// Reading a named pipe with no writer never returns.
	if err := syscall.Mkfifo(path, 0600); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		s := New(Config{Version: releaseVersion, Release: true, Gate: shownLongAgo})
		s.recorder.connect(testNow, chrome)
		s.recorder.disconnect(testNow, chrome)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("building the sender or recording a connection read the machine's shared file")
	}
}

func TestSwitchOffKeepsTheSharedInstallID(t *testing.T) {
	r := newRig(t)
	s := r.sender(releaseVersion, shownLongAgo)
	s.recorder.connect(testNow, chrome)
	r.deliver(s, testNow)
	id := r.take().InstallID

	setSwitch(t, false)
	later := testNow.Add(time.Hour)
	s.recorder.connect(later, shell)
	s.recorder.disconnect(later.Add(time.Second), shell)
	r.deliver(s, later)
	r.quiet()
	if got := shared.ReadMachine().InstallID; got != id {
		t.Fatalf("install ID after HexoKit's switch went off = %q, want %q", got, id)
	}

	// The shell connected and left while the switch was off, so it is never
	// reported. Chrome is still connected and was already answered for.
	setSwitch(t, true)
	s.recorder.connect(later.Add(time.Hour), safari)
	r.deliver(s, later.Add(time.Hour))
	if got := r.take(); got.InstallID != id || !reflect.DeepEqual(got.Clients, []shared.Client{safariClient, chromeClient}) {
		t.Fatalf("ping after the switch came back on = %+v", got)
	}
}

func TestContractClientsCarryOnlyTypedBuckets(t *testing.T) {
	installed := clientkind.Classify("Mozilla/5.0 (Linux; Android 14) Chrome/131 Mobile").Installed()
	unknown := clientkind.Classify("Mozilla/5.0 (PlayStation 5) Gecko")
	got := contractClients([]clientkind.Kind{installed, unknown})
	want := []shared.Client{
		{Surface: "pwa", OS: "android", Browser: "chrome", Form: "mobile"},
		{Surface: "browser", OS: "other", Browser: "other", Form: "desktop"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("contract clients = %+v, want %+v", got, want)
	}
}

func TestRemoveLegacyState(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := RemoveLegacyState(); err != nil {
		t.Fatalf("nothing to remove: %v", err)
	}
	path, err := apphome.LegacyTelemetryPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(filepath.Dir(path), "announcements.json")
	stale := []string{path, path + ".lock", path + ".tmp-4242-1"}
	for _, file := range append(stale, kept) {
		if err := os.WriteFile(file, []byte("{}\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := RemoveLegacyState(); err != nil {
		t.Fatal(err)
	}
	for _, file := range stale {
		if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s survived: %v", filepath.Base(file), err)
		}
	}
	if _, err := os.Stat(kept); err != nil {
		t.Errorf("unrelated state was removed: %v", err)
	}
}
