package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	shared "github.com/sahil87/shll/src/telemetry"
	"github.com/sahil87/shll/src/telemetry/telemetrytest"
	"github.com/sahil87/shll/src/telemetry/upload"

	"hexokit/internal/announce"
	"hexokit/internal/apphome"
	"hexokit/internal/settings"
	"hexokit/internal/telemetry"
)

const telemetryTestVersion = "v2.14.0"

type testTelemetryNotice struct {
	at time.Time
}

func (g testTelemetryNotice) ShownAt() (time.Time, bool) { return g.at, !g.at.IsZero() }

// isolateTelemetryCLI gives the test a temporary home, a settings directory
// and a local collector answering with status. The machine notice is recorded
// as shown, as another tool's terminal notice would leave it.
func isolateTelemetryCLI(t *testing.T, status int) (requests *int) {
	t.Helper()
	requests = new(int)
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		*requests++
		w.WriteHeader(status)
	}))
	t.Cleanup(collector.Close)
	telemetrytest.Isolate(t, collector.URL)
	t.Setenv(settings.ConfigDirEnv, t.TempDir())
	return requests
}

func telemetryStatusText(t *testing.T, cfg telemetry.Config, now time.Time) string {
	t.Helper()
	cmd := findChildCmd(newTelemetryCmd(), "status")
	var out bytes.Buffer
	cmd.SetOut(&out)
	if err := runTelemetryStatus(cmd, cfg, now); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func setTelemetrySwitch(t *testing.T, enabled bool) {
	t.Helper()
	if err := settings.Update(func(s *settings.Settings) (bool, error) {
		s.TelemetryEnabled = enabled
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestTelemetryCLIStatusGates(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	shownLongAgo := testTelemetryNotice{now.Add(-telemetry.GracePeriod)}
	for _, tc := range []struct {
		name    string
		version string
		// unstamped is a binary the release workflow did not build.
		unstamped bool
		notice    telemetry.NoticeGate
		close     func(*testing.T)
		gate      telemetry.Gate
		want      string
	}{
		{name: "open", version: telemetryTestVersion, notice: shownLongAgo, want: "on"},
		{
			name: "local build with a release version", version: "3.28.4", unstamped: true, notice: shownLongAgo,
			gate: telemetry.GateDevBuild, want: "off — this is a development build; only release builds send",
		},
		{
			name: "development build", version: "dev", notice: shownLongAgo,
			close: func(t *testing.T) { setTelemetrySwitch(t, false) },
			gate:  telemetry.GateDevBuild, want: "off — this is a development build; only release builds send",
		},
		{
			name: "HexoKit switch", version: telemetryTestVersion, notice: shownLongAgo,
			close: func(t *testing.T) { setTelemetrySwitch(t, false) },
			gate:  telemetry.GateSwitch, want: "off — turned off for HexoKit (telemetry.enabled)",
		},
		{
			name: "unreadable settings", version: telemetryTestVersion, notice: shownLongAgo,
			close: func(t *testing.T) {
				if err := os.Mkdir(filepath.Join(os.Getenv(settings.ConfigDirEnv), "config.yaml"), 0700); err != nil {
					t.Fatal(err)
				}
			},
			gate: telemetry.GateSwitch, want: "off — HexoKit's settings could not be read",
		},
		{
			name: "shared opt-out", version: telemetryTestVersion, notice: shownLongAgo,
			close: func(t *testing.T) {
				if err := shared.Disable(); err != nil {
					t.Fatal(err)
				}
			},
			gate: telemetry.GateSharedOptOut, want: "off — turned off for every shll tool on this machine (shll telemetry disable)",
		},
		{
			name: "DO_NOT_TRACK", version: telemetryTestVersion, notice: shownLongAgo,
			close: func(t *testing.T) { t.Setenv("DO_NOT_TRACK", "1") },
			gate:  telemetry.GateDoNotTrack, want: "off — DO_NOT_TRACK is set in this environment",
		},
		{
			name: "CI", version: telemetryTestVersion, notice: shownLongAgo,
			close: func(t *testing.T) { t.Setenv("CI", "true") },
			gate:  telemetry.GateCI, want: "off — CI is set in this environment",
		},
		{
			name: "unusable shared file", version: telemetryTestVersion, notice: shownLongAgo,
			close: func(t *testing.T) {
				path := shared.ReadMachine().ConfigPath
				if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(`{"install_id":"not-an-id"}`), 0600); err != nil {
					t.Fatal(err)
				}
			},
			gate: telemetry.GateSharedState, want: "off — the shared telemetry file cannot be used (",
		},
		{
			name: "retired version", version: telemetryTestVersion, notice: shownLongAgo,
			gate: telemetry.GateRetired, want: "off — the collector asked this version to stop",
		},
		{
			name: "in-app notice not shown", version: telemetryTestVersion, notice: testTelemetryNotice{},
			gate: telemetry.GateNotice, want: "off — waiting for the in-app notice to be shown",
		},
		{
			name: "in-app notice shown an hour ago", version: telemetryTestVersion, notice: testTelemetryNotice{now.Add(-time.Hour)},
			gate: telemetry.GateNotice, want: "off — notice shown 2026-12-06T11:00:00Z; sending starts 2026-12-07T11:00:00Z",
		},
		{
			name: "in-app notice not yet in the shared state", version: telemetryTestVersion, notice: shownLongAgo,
			close: func(t *testing.T) {
				if err := os.Remove(filepath.Join(shared.ReadMachine().StateDir, "notice.json")); err != nil {
					t.Fatal(err)
				}
			},
			gate: telemetry.GateNotice, want: "off — the in-app notice was shown, but the daemon has not recorded it in the shared state yet",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			telemetrytest.SetNow(t, func() time.Time { return now })
			answer := http.StatusNoContent
			if tc.gate == telemetry.GateRetired {
				answer = http.StatusGone
			}
			requests := isolateTelemetryCLI(t, answer)
			if tc.gate == telemetry.GateOpen || tc.gate == telemetry.GateRetired {
				// One answered request gives the machine its ID and the tool its history.
				kinds := []shared.Client{{Surface: "browser", OS: "macos", Browser: "chrome", Form: "desktop"}}
				upload.Send(context.Background(), "hexokit", tc.version, kinds)
				if *requests != 1 {
					t.Fatalf("seeding made %d requests, want 1", *requests)
				}
			}
			if tc.close != nil {
				tc.close(t)
			}
			seeded := *requests
			out := telemetryStatusText(t, telemetry.Config{Version: tc.version, Release: !tc.unstamped, Gate: tc.notice}, now)
			if *requests != seeded {
				t.Fatal("status contacted the collector")
			}
			lines := strings.Split(out, "\n")
			if !strings.HasPrefix(lines[0], tc.want) {
				t.Errorf("status = %q, want %q", lines[0], tc.want)
			}
			if tc.gate == telemetry.GateOpen {
				id := shared.ReadMachine().InstallID
				for _, want := range []string{
					"HexoKit switch (telemetry.enabled): on",
					"Install ID (shared by the shll tools on this machine): " + id,
					"Last day sent: 2026-12-06",
					`"tool": "hexokit"`, `"install_id": "` + id + `"`, `"version": "2.14.0"`,
				} {
					if id == "" || !strings.Contains(out, want) {
						t.Errorf("status missing %q:\n%s", want, out)
					}
				}
				return
			}
			if lines[1] != "Closed gate: "+string(tc.gate) {
				t.Errorf("gate line = %q, want %q", lines[1], tc.gate)
			}
			if _, err := telemetry.ParseGate(string(tc.gate)); err != nil {
				t.Error(err)
			}
			// Only these two gates leave the daemon uploading what other tools record.
			stillUploads := tc.gate == telemetry.GateNotice || tc.gate == telemetry.GateRetired
			const uploadsLine = "This gate holds HexoKit's own ping only: the daemon can still send the uses the other shll tools record."
			if (lines[2] == uploadsLine) != stillUploads || strings.Count(out, uploadsLine) > 1 {
				t.Errorf("gate %q: line after the gate = %q, want the upload line: %t", tc.gate, lines[2], stillUploads)
			}
			if tc.gate == telemetry.GateDevBuild {
				for _, want := range []string{"Last day sent: not read by a development build", "A ping would carry: nothing; this build never sends"} {
					if !strings.Contains(out, want) {
						t.Errorf("development build status missing %q:\n%s", want, out)
					}
				}
			}
		})
	}
}

func TestTelemetryCLIStatusUsesAnnouncementState(t *testing.T) {
	requests := isolateTelemetryCLI(t, http.StatusNoContent)
	path, err := apphome.AnnouncementsPath()
	if err != nil {
		t.Fatal(err)
	}
	cfg := daemonTelemetryConfig()
	cfg.Version, cfg.Release = telemetryTestVersion, true
	waiting := "off — waiting for the in-app notice to be shown"
	assertStatus := func(now time.Time, want string) {
		t.Helper()
		if first, _, _ := strings.Cut(telemetryStatusText(t, cfg, now), "\n"); first != want {
			t.Errorf("status = %q, want %q", first, want)
		}
	}
	assertClosed := func() {
		t.Helper()
		if at, ok := cfg.Gate.ShownAt(); ok || !at.IsZero() {
			t.Errorf("gate = (%v, %t), want zero time and false", at, ok)
		}
		assertStatus(time.Now(), waiting)
	}

	assertClosed()
	beforeMark := time.Now()
	store := announce.NewStore(path, announce.Registry())
	if err := store.MarkShown(announce.TelemetryNoticeID); err != nil {
		t.Fatal(err)
	}
	shown, ok := cfg.Gate.ShownAt()
	if !ok || shown.Before(beforeMark) || shown.After(time.Now()) {
		t.Fatalf("gate first shown = (%v, %t), want the persisted mark", shown, ok)
	}
	if at, ok := daemonTelemetryConfig().Gate.ShownAt(); !ok || !at.Equal(shown) {
		t.Fatalf("fresh gate first shown = (%v, %t), want %v", at, ok, shown)
	}
	start := shown.Add(telemetry.GracePeriod)
	assertStatus(start.Add(-time.Nanosecond), "off — notice shown "+shown.UTC().Format(time.RFC3339)+"; sending starts "+start.UTC().Format(time.RFC3339))
	assertStatus(start, "on")

	for _, data := range []string{
		`{"schema":1,"entries":{`,
		fmt.Sprintf(`{"schema":2,"entries":{%q:{"first_shown_at":"2026-12-05T12:00:00Z"}}}`, announce.TelemetryNoticeID),
		fmt.Sprintf(`{"schema":1,"entries":{%q:{"first_shown_at":"0001-01-01T00:00:00Z"}}}`, announce.TelemetryNoticeID),
		// A mark on the notice this one replaced is not consent to the new facts.
		`{"schema":1,"entries":{"telemetry-notice":{"first_shown_at":"2026-12-01T12:00:00Z","dismissed_at":"2026-12-01T12:00:00Z"}}}`,
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		assertClosed()
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	assertClosed()
	if *requests != 0 {
		t.Fatal("status contacted the collector")
	}
}

func TestTelemetryNoticePathUnavailable(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("HOME", "")
	if at, ok := daemonTelemetryConfig().Gate.ShownAt(); ok || !at.IsZero() {
		t.Fatalf("gate with unavailable path = (%v, %t), want zero time and false", at, ok)
	}
}

func TestTelemetryCLIVerbsAndJSON(t *testing.T) {
	requests := isolateTelemetryCLI(t, http.StatusNoContent)
	upload.Send(context.Background(), "hexokit", telemetryTestVersion, nil)
	machine := shared.ReadMachine()
	before, err := os.ReadFile(machine.ConfigPath)
	if err != nil || machine.InstallID == "" || *requests != 1 {
		t.Fatalf("seeding left no shared install ID: %v", err)
	}
	previous, previousStamp := version, telemetryRelease
	t.Cleanup(func() { version, telemetryRelease = previous, previousStamp })
	version = telemetryTestVersion

	run := func(args ...string) string {
		t.Helper()
		cmd := newTelemetryCmd()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	type envelope struct {
		OK     bool             `json:"ok"`
		Result telemetry.Status `json:"result"`
	}
	status := func() telemetry.Status {
		t.Helper()
		var report envelope
		if err := json.Unmarshal([]byte(run("status", "--json")), &report); err != nil || !report.OK {
			t.Fatalf("status envelope: %+v, %v", report, err)
		}
		return report.Result
	}
	sharedUnchanged := func(step string) {
		t.Helper()
		if after, err := os.ReadFile(machine.ConfigPath); err != nil || !bytes.Equal(after, before) {
			t.Fatalf("%s changed the machine's shared telemetry file: %q, %v", step, after, err)
		}
	}

	// Stamped only with a version, as scripts/build.sh does: a local build.
	if got := status(); got.Enabled || got.Gate != telemetry.GateDevBuild || string(got.Body) != "null" || got.SentDay != "" {
		t.Fatalf("status of a build without the release stamp = %+v with body %s", got, got.Body)
	}
	if out := run("status"); !strings.HasPrefix(out, "off — this is a development build; only release builds send\nClosed gate: development_build\n") {
		t.Fatalf("text status of a build without the release stamp:\n%s", out)
	}
	telemetryRelease = "true"

	var body struct {
		Tool, Version string
		InstallID     string `json:"install_id"`
	}
	got := status()
	if err := json.Unmarshal(got.Body, &body); err != nil {
		t.Fatal(err)
	}
	if got.Enabled || got.Gate != telemetry.GateNotice || !got.Switch || got.InstallID != machine.InstallID ||
		got.SentDay == "" || body.Tool != "hexokit" || body.Version != "2.14.0" || body.InstallID != machine.InstallID {
		t.Fatalf("unexpected JSON status: %+v with body %s", got, got.Body)
	}

	out := run("disable")
	for _, want := range []string{"HexoKit's telemetry switch is off", "shared by every shll tool", "was not changed", "shll telemetry disable", "DO_NOT_TRACK=1"} {
		if !strings.Contains(out, want) {
			t.Errorf("disable output missing %q: %q", want, out)
		}
	}
	if settings.Load().TelemetryEnabled {
		t.Fatal("disable left HexoKit's switch on")
	}
	sharedUnchanged("disable")
	if got := status(); got.Enabled || got.Gate != telemetry.GateSwitch || got.Switch ||
		got.Reason != "turned off for HexoKit (telemetry.enabled)" || got.InstallID != machine.InstallID {
		t.Fatalf("unexpected JSON status after disable: %+v", got)
	}

	if out := run("enable"); !strings.Contains(out, "HexoKit's telemetry switch is on") || strings.Count(out, "\n") != 1 || !settings.Load().TelemetryEnabled {
		t.Fatalf("enable output or setting was wrong: %q", out)
	}
	sharedUnchanged("enable")
	run("status")
	if *requests != 1 {
		t.Fatal("a telemetry command contacted the collector")
	}
}
