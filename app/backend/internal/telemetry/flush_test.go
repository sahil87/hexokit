package telemetry

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	shared "github.com/sahil87/shll/src/telemetry"

	"hexokit/internal/settings"
)

// recordedVersion is the release a command-line tool recorded its use under.
const recordedVersion = "1.2.3"

// record leaves a use of tool on day as the tool itself would have: the
// pending entry of its file in the shared state directory. The file is
// written directly because telemetry.Start, under telemetrytest.Isolate,
// uploads what it records at once. Inspect confirms the shared library reads
// the file as a recorded use.
func (r *rig) record(tool string, day time.Time) {
	r.t.Helper()
	dir, err := shared.StateDir()
	if err != nil {
		r.t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		r.t.Fatal(err)
	}
	want := day.UTC().Format(time.DateOnly)
	use := `{"pending":{"day":"` + want + `","version":"` + recordedVersion + `","channel":"other"}}`
	if err := os.WriteFile(filepath.Join(dir, tool+".json"), []byte(use), 0600); err != nil {
		r.t.Fatal(err)
	}
	if got := recordedDay(tool); got != want {
		r.t.Fatalf("the shared library reads the recorded use of %s as day %q, want %q", tool, got, want)
	}
}

// recordedDay is the day of the use tool has recorded and not had sent.
func recordedDay(tool string) string {
	return shared.Inspect(tool, recordedVersion, "", nil).RecordedDay
}

// flush takes the upload half of one tick of Run at now.
func (r *rig) flush(s *Sender, now time.Time) {
	r.now = now
	s.flush(context.Background(), now)
}

func TestReleaseBuildUploadsARecordedUseWithNoClientAndNoInAppNotice(t *testing.T) {
	r := newRig(t)
	r.prime()
	id := shared.ReadMachine().InstallID
	r.record("wt", testNow)
	// newRig records the machine notice as shown, as the terminal notice the
	// tool printed would. HexoKit's own notice has never been shown.
	s := r.sender(releaseVersion, gate{})
	r.flush(s, testNow)
	got := r.take()
	want := ping{Schema: 1, Tool: "wt", InstallID: id, Version: recordedVersion, OS: got.OS, Arch: got.Arch, Channel: "other"}
	if id == "" || !reflect.DeepEqual(got, want) {
		t.Fatalf("uploaded ping = %+v, want %+v", got, want)
	}
	if day := recordedDay("wt"); day != "" {
		t.Fatalf("the answered use is still recorded for %s", day)
	}
	r.flush(s, testNow.Add(tickPeriod))
	r.quiet()

	// HexoKit's own ping still waits for its own notice.
	s.recorder.connect(testNow.Add(tickPeriod), chrome)
	r.deliver(s, testNow.Add(tickPeriod))
	r.quiet()
}

func TestUploadCreatesTheMachineIDWhenNoToolHasSentYet(t *testing.T) {
	r := newRig(t)
	r.record("gig", testNow)
	r.record("wt", testNow)
	r.flush(r.sender(releaseVersion, shownLongAgo), testNow)
	first, second := r.take(), r.take()
	id := shared.ReadMachine().InstallID
	if id == "" || first.InstallID != id || second.InstallID != id || first.Tool != "gig" || second.Tool != "wt" {
		t.Fatalf("uploaded %s under %q and %s under %q, want gig and wt under the machine's ID %q",
			first.Tool, first.InstallID, second.Tool, second.InstallID, id)
	}
}

func TestNothingIsUploaded(t *testing.T) {
	yesterday := testNow.Add(-24 * time.Hour)
	for _, tc := range []struct {
		name     string
		cfg      Config
		recorded time.Time
		close    func(*testing.T)
		// dropped marks a use the shared uploader removes without sending.
		dropped bool
	}{
		{name: "build without the release stamp", cfg: Config{Version: "3.28.4", Gate: shownLongAgo}, recorded: testNow},
		{name: "stamped development version", cfg: Config{Version: "dev", Release: true, Gate: shownLongAgo}, recorded: testNow},
		{name: "HexoKit switch off", cfg: Config{Version: releaseVersion, Release: true, Gate: shownLongAgo}, recorded: testNow,
			close: func(t *testing.T) { setSwitch(t, false) }},
		{name: "unreadable settings", cfg: Config{Version: releaseVersion, Release: true, Gate: shownLongAgo}, recorded: testNow,
			close: func(t *testing.T) {
				if err := os.Mkdir(filepath.Join(os.Getenv(settings.ConfigDirEnv), "config.yaml"), 0700); err != nil {
					t.Fatal(err)
				}
			}},
		{name: "DO_NOT_TRACK", cfg: Config{Version: releaseVersion, Release: true, Gate: shownLongAgo}, recorded: testNow,
			close: func(t *testing.T) { t.Setenv("DO_NOT_TRACK", "1") }},
		{name: "CI", cfg: Config{Version: releaseVersion, Release: true, Gate: shownLongAgo}, recorded: testNow,
			close: func(t *testing.T) { t.Setenv("CI", "true") }},
		{name: "use recorded yesterday", cfg: Config{Version: releaseVersion, Release: true, Gate: shownLongAgo}, recorded: yesterday, dropped: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			r.record("wt", tc.recorded)
			if tc.close != nil {
				tc.close(t)
			}
			s := r.build(tc.cfg)
			r.flush(s, testNow)
			r.flush(s, testNow.Add(recheckPeriod+tickPeriod))
			r.quiet()
			want := tc.recorded.Format(time.DateOnly)
			if tc.dropped {
				want = ""
			}
			if got := recordedDay("wt"); got != want {
				t.Fatalf("recorded use after the upload = %q, want %q", got, want)
			}
			if id := shared.ReadMachine().InstallID; id != "" {
				t.Fatalf("an upload that sent nothing created install ID %q", id)
			}
		})
	}
}

func TestSwitchOffLeavesTheRecordedUseForWhenItComesBackOn(t *testing.T) {
	r := newRig(t)
	r.record("wt", testNow)
	s := r.sender(releaseVersion, shownLongAgo)
	setSwitch(t, false)
	r.flush(s, testNow)
	r.quiet()
	setSwitch(t, true)
	r.flush(s, testNow.Add(tickPeriod))
	if got := r.take(); got.Tool != "wt" || got.Version != recordedVersion {
		t.Fatalf("ping after the switch came back on = %+v, want the recorded use of wt", got)
	}
}

func TestUnansweredUploadHoldsNeitherAConnectionNorTheDaemonsOwnPing(t *testing.T) {
	r := newRig(t)
	r.prime()
	r.record("wt", testNow)
	r.hold = make(chan struct{})
	answer := sync.OnceFunc(func() { close(r.hold) })
	t.Cleanup(answer)
	previous := flushTimeout
	flushTimeout = 100 * time.Millisecond
	t.Cleanup(func() { flushTimeout = previous })

	s := r.sender(releaseVersion, shownLongAgo)
	uploaded := make(chan struct{})
	go func() {
		defer close(uploaded)
		s.flush(context.Background(), testNow)
	}()
	select {
	case got := <-r.calls:
		if got.Tool != "wt" {
			t.Fatalf("the collector received a ping for %q, want wt", got.Tool)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the upload never reached the collector")
	}

	// The collector is still holding the request open.
	connected := make(chan struct{})
	go func() {
		defer close(connected)
		s.recorder.connect(testNow, chrome)
	}()
	for name, done := range map[string]chan struct{}{"a client connection": connected, "the upload": uploaded} {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s waited for a collector that does not answer", name)
		}
	}
	if day := recordedDay("wt"); day != testNow.Format(time.DateOnly) {
		t.Fatalf("recorded use after an unanswered upload = %q, want it kept for a later attempt", day)
	}

	answer()
	r.deliver(s, testNow)
	if got := r.take(); got.Tool != tool || !reflect.DeepEqual(got.Clients, []shared.Client{chromeClient}) {
		t.Fatalf("the daemon's own ping after an unanswered upload = %+v", got)
	}
}

func TestUploadStaysClearOfTheDaemonsOwnRequest(t *testing.T) {
	r := newRig(t)
	r.prime()
	r.record("wt", testNow)
	s := r.sender(releaseVersion, shownLongAgo)
	s.recorder.connect(testNow, chrome)
	r.step(s, testNow)
	// The daemon's own request is armed.
	r.flush(s, testNow)
	r.quiet()
	sent := testNow.Add(debounce)
	r.step(s, sent)
	if got := r.take(); got.Tool != tool {
		t.Fatalf("ping = %+v, want the daemon's own", got)
	}
	r.flush(s, sent)
	r.flush(s, sent.Add(tickPeriod-time.Second))
	r.quiet()
	r.flush(s, sent.Add(tickPeriod))
	if got := r.take(); got.Tool != "wt" {
		t.Fatalf("ping a tick after the daemon's own request = %+v, want the recorded use of wt", got)
	}
}

func TestSwitchOffWaitsForTheUploadInFlight(t *testing.T) {
	r := newRig(t)
	r.record("gig", testNow)
	r.record("wt", testNow)
	r.hold = make(chan struct{})
	answer := sync.OnceFunc(func() { close(r.hold) })
	t.Cleanup(answer)
	s := r.sender(releaseVersion, shownLongAgo)
	uploaded := make(chan struct{})
	go func() {
		defer close(uploaded)
		s.flush(context.Background(), testNow)
	}()
	select {
	case <-r.calls:
	case <-time.After(5 * time.Second):
		t.Fatal("the upload never reached the collector")
	}

	var answered atomic.Bool
	saved := make(chan error, 1)
	go func() {
		saved <- WhileNotSending(func() error {
			if !answered.Load() || recordedDay("wt") != "" {
				t.Error("the switch was written while an upload was in flight")
			}
			return settings.Update(func(next *settings.Settings) (bool, error) {
				next.TelemetryEnabled = false
				return true, nil
			})
		})
	}()
	select {
	case err := <-saved:
		t.Fatalf("the switch-off returned (%v) before the upload ended", err)
	case <-time.After(100 * time.Millisecond):
	}
	answered.Store(true)
	answer()
	if err := <-saved; err != nil {
		t.Fatal(err)
	}
	<-uploaded
	if got := r.take(); got.Tool != "wt" {
		t.Fatalf("second ping of the upload = %+v, want wt", got)
	}
}

func TestNoUploadStartsWhileTheSwitchIsBeingWritten(t *testing.T) {
	r := newRig(t)
	r.record("wt", testNow)
	s := r.sender(releaseVersion, shownLongAgo)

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
	r.flush(s, testNow)
	r.quiet()
	close(written)
	if err := <-saved; err != nil {
		t.Fatal(err)
	}
	r.flush(s, testNow.Add(tickPeriod))
	r.quiet()
	if id := shared.ReadMachine().InstallID; id != "" {
		t.Fatalf("an upload was reserved around a switch-off: install ID %q", id)
	}
	if day := recordedDay("wt"); day != testNow.Format(time.DateOnly) {
		t.Fatalf("recorded use after the switch-off = %q, want it left in place", day)
	}
}

func TestRunUploadsOnATickAndNotOnStartOrAConnection(t *testing.T) {
	r := newRig(t)
	r.record("wt", testNow)
	// run starts the daemon's sender with the given tick and has a client
	// connect and leave. No in-app notice exists, so its own ping never goes.
	run := func(tick time.Duration) (stop func()) {
		previous := tickPeriod
		tickPeriod = tick
		s := New(Config{Version: releaseVersion, Release: true})
		ctx, cancel := context.WithCancel(context.Background())
		stopped := make(chan struct{})
		go func() {
			defer close(stopped)
			s.Run(ctx)
		}()
		s.recorder.connect(time.Now(), chrome)
		s.recorder.disconnect(time.Now(), chrome)
		return func() {
			cancel()
			<-stopped
			tickPeriod = previous
		}
	}

	stop := run(time.Hour)
	time.Sleep(200 * time.Millisecond)
	stop()
	r.quiet()

	stop = run(10 * time.Millisecond)
	defer stop()
	select {
	case got := <-r.calls:
		if got.Tool != "wt" || got.Version != recordedVersion {
			t.Fatalf("ping on the tick = %+v, want the recorded use of wt", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a tick of the running sender uploaded nothing")
	}
}

func TestPipeInTheSharedStateIsNeverHandedToTheUploader(t *testing.T) {
	r := newRig(t)
	r.record("wt", testNow)
	dir, err := shared.StateDir()
	if err != nil {
		t.Fatal(err)
	}
	// Reading a named pipe with no writer never returns, and the uploader
	// would read gig's file before wt's.
	pipe := filepath.Join(dir, "gig.json")
	if err := syscall.Mkfifo(pipe, 0600); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	s := r.sender(releaseVersion, shownLongAgo)
	returned := make(chan struct{})
	go func() {
		defer close(returned)
		s.flush(context.Background(), testNow)
	}()
	select {
	case <-returned:
	case <-time.After(5 * time.Second):
		t.Fatal("the upload read a named pipe in the shared state directory")
	}
	r.quiet()
	if s.stalled != nil {
		t.Fatal("an upload was started with a named pipe in the shared state directory")
	}
	if day := recordedDay("wt"); day != testNow.Format(time.DateOnly) {
		t.Fatalf("recorded use beside the pipe = %q, want it left in place", day)
	}

	s.recorder.connect(testNow, chrome)
	r.deliver(s, testNow)
	if got := r.take(); got.Tool != tool || !reflect.DeepEqual(got.Clients, []shared.Client{chromeClient}) {
		t.Fatalf("the daemon's own ping beside the pipe = %+v", got)
	}

	if err := os.Remove(pipe); err != nil {
		t.Fatal(err)
	}
	r.flush(s, testNow.Add(debounce+tickPeriod))
	if got := r.take(); got.Tool != "wt" {
		t.Fatalf("ping once the pipe is gone = %+v, want the recorded use of wt", got)
	}
}

func TestStalledUploadHoldsNeitherTheSenderNorTheSwitch(t *testing.T) {
	r := newRig(t)
	r.record("wt", testNow)
	s := r.sender(releaseVersion, shownLongAgo)
	// The uploader reads the machine's file for each recorded use. As a
	// named pipe with no writer, that read never returns. Nothing in this
	// test may read the file itself until the pipe is gone.
	pipe, err := shared.ConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(pipe), 0755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(pipe, 0600); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	previous := flushTimeout
	flushTimeout = 100 * time.Millisecond
	t.Cleanup(func() { flushTimeout = previous })

	// The clock stays put while the read is parked: the upload reads it
	// again when the pipe lets go.
	ctx := context.Background()
	returned := make(chan struct{})
	go func() {
		defer close(returned)
		s.flush(ctx, testNow)
	}()
	select {
	case <-returned:
	case <-time.After(5 * time.Second):
		t.Fatal("the sender waited on a read that never returns")
	}
	parked := s.stalled
	if parked == nil {
		t.Fatal("the upload returned although the machine's file cannot be read")
	}
	// A writer ends the read, so the parked upload goes away with the test.
	// It writes a usable machine file: the upload then has every reason to
	// send but its ended context.
	letGo := sync.OnceFunc(func() {
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
			if writer, err := os.OpenFile(pipe, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
				_, _ = writer.WriteString(`{"disabled":false}`)
				_ = writer.Close()
			}
			select {
			case <-parked:
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
		t.Error("the parked upload never returned")
	})
	t.Cleanup(letGo)

	if err := WhileNotSending(func() error { return nil }); err != nil {
		t.Fatalf("a switch write while an upload is parked: %v", err)
	}
	s.flush(ctx, testNow.Add(tickPeriod))
	if s.stalled != parked {
		t.Fatal("a second upload started while the first was still reading")
	}

	letGo()
	if err := os.Remove(pipe); err != nil {
		t.Fatal(err)
	}
	// The upload that outlived its bound sent nothing when its read returned.
	r.quiet()
	if day := recordedDay("wt"); day != testNow.Format(time.DateOnly) {
		t.Fatalf("recorded use after the parked upload returned = %q, want it left for the next one", day)
	}
	r.flush(s, testNow.Add(2*tickPeriod))
	if got := r.take(); got.Tool != "wt" {
		t.Fatalf("ping once the file can be read again = %+v, want the recorded use of wt", got)
	}
}
