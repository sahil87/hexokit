package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rk/internal/announce"
	"rk/internal/apphome"
	"rk/internal/fsatomic"
	"rk/internal/settings"
	"rk/internal/telemetry"
)

const telemetryTestID = "3f2b8c1e-9a4d-4c7b-8e21-5d6f7a8b9c0d"

type testTelemetryNotice struct {
	at time.Time
}

func (g testTelemetryNotice) ShownAt() (time.Time, bool) { return g.at, true }

func isolateTelemetryCLI(t *testing.T) string {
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

func seedTelemetryCLI(t *testing.T, path, retired string) {
	t.Helper()
	data := fmt.Sprintf(`{"schema":1,"install_id":%q,"sent_day":"2026-12-05","sent_clients":[{"surface":"browser","os":"macos","browser":"chrome","form":"desktop"}],"sent_count":1,"retired_version":%q}`, telemetryTestID, retired)
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestTelemetryCLIStatusReasons(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	collector := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("status contacted the collector")
	}))
	t.Cleanup(collector.Close)
	release := telemetry.Config{URL: collector.URL + "/v1/ping", Version: "v2.14.0", Gate: testTelemetryNotice{now.Add(-telemetry.GracePeriod)}}
	for _, tc := range []struct {
		name, want string
		configure  func(*telemetry.Config, string)
	}{
		{"off", "off — disabled in settings", nil},
		{"build", "off — this build has no collector (built from source or a dev build)", func(cfg *telemetry.Config, _ string) { cfg.URL = "" }},
		{"closed gate", "off — waiting for the in-app notice to be shown", func(cfg *telemetry.Config, _ string) { cfg.Gate = daemonTelemetryConfig().Gate }},
		{"grace period", "off — notice shown 2026-12-06T11:00:00Z; sending starts 2026-12-07T11:00:00Z", func(cfg *telemetry.Config, _ string) { cfg.Gate = testTelemetryNotice{now.Add(-time.Hour)} }},
		{"retired", "off — the collector asked this version to stop", func(_ *telemetry.Config, path string) { seedTelemetryCLI(t, path, "2.14.0") }},
		{"on", "on", func(_ *telemetry.Config, path string) { seedTelemetryCLI(t, path, "") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := isolateTelemetryCLI(t)
			cfg := release
			if tc.configure != nil {
				tc.configure(&cfg, path)
			} else if err := settings.Update(func(s *settings.Settings) (bool, error) {
				s.TelemetryEnabled = false
				return true, nil
			}); err != nil {
				t.Fatal(err)
			}
			group := newTelemetryCmd()
			cmd := findChildCmd(group, "status")
			var out bytes.Buffer
			cmd.SetOut(&out)
			if err := runTelemetryStatus(cmd, cfg, now); err != nil {
				t.Fatal(err)
			}
			first, _, _ := strings.Cut(out.String(), "\n")
			if first != tc.want {
				t.Errorf("status = %q, want %q", first, tc.want)
			}
			if tc.name == "on" {
				for _, want := range []string{telemetryTestID, "2026-12-05", "browser / macos / chrome / desktop"} {
					if !strings.Contains(out.String(), want) {
						t.Errorf("status missing %q: %s", want, &out)
					}
				}
			} else if tc.name == "build" && !strings.Contains(out.String(), "not created yet") {
				t.Errorf("missing empty-install status: %s", &out)
			}
		})
	}
}

func TestTelemetryCLIStatusUsesAnnouncementState(t *testing.T) {
	isolateTelemetryCLI(t)
	path, err := apphome.AnnouncementsPath()
	if err != nil {
		t.Fatal(err)
	}
	collector := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("status contacted the collector")
	}))
	t.Cleanup(collector.Close)

	cfg := daemonTelemetryConfig()
	cfg.URL = collector.URL + "/v1/ping"
	cfg.Version = "v3.26.4"
	waiting := "off — waiting for the in-app notice to be shown"
	assertStatus := func(now time.Time, want string) {
		t.Helper()
		cmd := findChildCmd(newTelemetryCmd(), "status")
		var out bytes.Buffer
		cmd.SetOut(&out)
		if err := runTelemetryStatus(cmd, cfg, now); err != nil {
			t.Fatal(err)
		}
		if first, _, _ := strings.Cut(out.String(), "\n"); first != want {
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
	if err := announce.NewStore(path, announce.Registry()).MarkShown(announce.TelemetryNoticeID); err != nil {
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
}

func TestTelemetryNoticePathUnavailable(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("HOME", "")
	if at, ok := daemonTelemetryConfig().Gate.ShownAt(); ok || !at.IsZero() {
		t.Fatalf("gate with unavailable path = (%v, %t), want zero time and false", at, ok)
	}
}

func TestTelemetryCLIVerbsAndJSON(t *testing.T) {
	path := isolateTelemetryCLI(t)
	seedTelemetryCLI(t, path, "")
	seedTelemetryCLI(t, path+".tmp-123-0", "")
	seedTelemetryCLI(t, path+".tmp-456-100", "")
	dir := filepath.Dir(path)
	unrelated := []string{"telemetry.json.tmp-123-0.bak", "telemetry.json.tmp-123-01", "other.json.tmp-123-0"}
	for _, name := range unrelated {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("keep"), 0600); err != nil {
			t.Fatal(err)
		}
	}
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
	var report struct {
		OK     bool             `json:"ok"`
		Result telemetry.Status `json:"result"`
	}
	if err := json.Unmarshal([]byte(run("status", "--json")), &report); err != nil {
		t.Fatal(err)
	}
	if !report.OK || report.Result.Enabled || report.Result.InstallID != telemetryTestID || report.Result.SentDay != "2026-12-05" || len(report.Result.SentClients) != 1 {
		t.Fatalf("unexpected JSON status: %+v", report)
	}
	if out := run("disable"); !strings.Contains(out, "Telemetry disabled") || strings.Count(out, "\n") != 1 || settings.Load().TelemetryEnabled {
		t.Fatalf("disable output or setting was wrong: %q", out)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte(telemetryTestID)) {
			t.Errorf("disable left the install ID in %s", entry.Name())
		}
	}
	for _, name := range unrelated {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(data) != "keep" {
			t.Errorf("disable changed %s: %q, %v", name, data, err)
		}
	}
	if err := json.Unmarshal([]byte(run("status", "--json")), &report); err != nil {
		t.Fatal(err)
	}
	if !report.OK || report.Result.Enabled || report.Result.Reason != "disabled in settings" ||
		report.Result.InstallID != "" || report.Result.SentDay != "" || len(report.Result.SentClients) != 0 {
		t.Fatalf("unexpected JSON status after disable: %+v", report)
	}
	if out := run("enable"); !strings.Contains(out, "Telemetry enabled") || strings.Count(out, "\n") != 1 || !settings.Load().TelemetryEnabled {
		t.Fatalf("enable output or setting was wrong: %q", out)
	}
	run("status")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("CLI left or created telemetry state: %v", err)
	}
}

func TestTelemetryCLIDisableKeepsRetirementWithoutListingStateDir(t *testing.T) {
	path := isolateTelemetryCLI(t)
	seedTelemetryCLI(t, path, "2.14.0")
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0300); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0700) })
	cmd := newTelemetryCmd()
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetArgs([]string{"disable"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]string
	if err := json.Unmarshal(data, &fields); err != nil || len(fields) != 1 || fields["retired_version"] != "2.14.0" {
		t.Fatalf("state after disable = %s, %v", data, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("retirement marker permissions = %v", info.Mode().Perm())
	}
	status := findChildCmd(newTelemetryCmd(), "status")
	var out bytes.Buffer
	status.SetOut(&out)
	if err := runTelemetryStatus(status, telemetry.Config{Version: "v2.14.0"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if line, _, _ := strings.Cut(out.String(), "\n"); line != "off — the collector asked this version to stop" {
		t.Fatalf("status after disable = %q", line)
	}
}

func TestTelemetryCLIStatusReadsWhileDisableTimesOut(t *testing.T) {
	path := isolateTelemetryCLI(t)
	seedTelemetryCLI(t, path, "2.14.0")
	release, err := fsatomic.AcquireLock(path+".lock", time.Second, 10*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)

	cfg := telemetry.Config{Version: "v2.14.0"}
	status, err := telemetry.ReadStatus(cfg, time.Now())
	if err != nil || status.InstallID != telemetryTestID || status.Reason != "the collector asked this version to stop" {
		t.Fatalf("status while writer holds the lock = %+v, %v", status, err)
	}
	var out bytes.Buffer
	if err := setTelemetryEnabled(&out, false); !errors.Is(err, fsatomic.ErrLockTimeout) || out.Len() != 0 {
		t.Fatalf("disable while writer holds the lock = %q, %v", &out, err)
	}
	if enabled, err := settings.LoadTelemetryPreference(); err != nil || enabled {
		t.Fatalf("saved opt-out after lock timeout = %t, %v", enabled, err)
	}
	release()
	if err := setTelemetryEnabled(&out, false); err != nil {
		t.Fatal(err)
	}
	status, err = telemetry.ReadStatus(cfg, time.Now())
	if err != nil || status.InstallID != "" || status.SentDay != "" || len(status.SentClients) != 0 ||
		status.Reason != "the collector asked this version to stop" {
		t.Fatalf("status after disable retry = %+v, %v", status, err)
	}
}

func TestTelemetryCLIDisableReportsPartialOptOut(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can remove files from a read-only directory")
	}
	path := isolateTelemetryCLI(t)
	seedTelemetryCLI(t, path, "")
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0700)

	var out bytes.Buffer
	err := setTelemetryEnabled(&out, false)
	if err == nil || !strings.Contains(err.Error(), "disabled in settings") || out.Len() != 0 {
		t.Fatalf("partial opt-out output = %q, %v", &out, err)
	}
	if current, err := settings.LoadTelemetryPreference(); err != nil || current {
		t.Fatalf("opt-out was not durable: %+v, %v", current, err)
	}
}

func TestTelemetryCLIStatusReportsUnreadableSettings(t *testing.T) {
	isolateTelemetryCLI(t)
	if err := os.Mkdir(filepath.Join(os.Getenv(settings.ConfigDirEnv), "config.yaml"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"text", "json"} {
		t.Run(format, func(t *testing.T) {
			cmd := newTelemetryCmd()
			var out bytes.Buffer
			cmd.SetOut(&out)
			args := []string{"status"}
			if format == "json" {
				args = append(args, "--json")
			}
			cmd.SetArgs(args)
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			if format == "text" {
				if line, _, _ := strings.Cut(out.String(), "\n"); line != "off — settings could not be read" {
					t.Fatalf("status reported %q", line)
				}
				return
			}
			var report struct {
				OK     bool             `json:"ok"`
				Result telemetry.Status `json:"result"`
			}
			if err := json.Unmarshal(out.Bytes(), &report); err != nil {
				t.Fatal(err)
			}
			if !report.OK || report.Result.Enabled || report.Result.Reason != "settings could not be read" {
				t.Fatalf("unexpected status envelope: %+v", report)
			}
		})
	}
}
