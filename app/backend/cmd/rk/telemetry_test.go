package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rk/internal/apphome"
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

func TestTelemetryCLIVerbsAndJSON(t *testing.T) {
	path := isolateTelemetryCLI(t)
	seedTelemetryCLI(t, path, "")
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
	if out := run("enable"); !strings.Contains(out, "Telemetry enabled") || strings.Count(out, "\n") != 1 || !settings.Load().TelemetryEnabled {
		t.Fatalf("enable output or setting was wrong: %q", out)
	}
	run("status")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("CLI left or created telemetry state: %v", err)
	}
}
