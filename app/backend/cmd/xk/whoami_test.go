package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hexokit/internal/settings"
	"hexokit/internal/tailnet"

	"github.com/spf13/cobra"
)

func execWhoami(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	root := &cobra.Command{Use: "hexokit", SilenceUsage: true, SilenceErrors: true}
	var q bool
	root.PersistentFlags().BoolVarP(&q, "quiet", "q", false, "")
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return preRunError{usageError(err)}
	})
	w := newWhoamiCmd()
	if w.Args != nil {
		w.Args = usageArgs(w.Args)
	}
	root.AddCommand(w)

	var outBuf, errBuf bytes.Buffer
	root.SetOut(&outBuf)
	root.SetErr(&errBuf)
	root.SetArgs(append([]string{"whoami"}, args...))
	err := root.Execute()
	return outBuf.String(), errBuf.String(), err
}

func stubWhoamiServer(t *testing.T, health any, ts any) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/health":
			if health == nil {
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode(health)
		case "/api/tailscale/status":
			if ts == nil {
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode(ts)
		default:
			http.NotFound(w, r)
		}
	}))
	origClient := whoamiHTTPClient
	origOrigin := whoamiOriginFn
	origHost := whoamiOSHostnameFn
	origSettings := whoamiSettingsLoadFn
	whoamiHTTPClient = srv.Client()
	whoamiOriginFn = func(context.Context) string { return srv.URL }
	whoamiOSHostnameFn = func() (string, error) { return "loom2", nil }
	whoamiSettingsLoadFn = func() settings.Settings { return settings.Settings{} }
	t.Cleanup(func() {
		srv.Close()
		whoamiHTTPClient = origClient
		whoamiOriginFn = origOrigin
		whoamiOSHostnameFn = origHost
		whoamiSettingsLoadFn = origSettings
	})
}

func TestWhoamiTSNetQuietAndJSON(t *testing.T) {
	stubWhoamiServer(t,
		map[string]any{
			"status":       "ok",
			"hostname":     "loom2",
			"instanceName": "Loom 2",
			"canonicalUrl": "https://hk-loom2.tail1234.ts.net",
		},
		tailnet.Status{
			State:        tailnet.StateReady,
			Enabled:      true,
			URL:          "https://hk-loom2.tail1234.ts.net",
			CanonicalURL: "https://hk-loom2.tail1234.ts.net",
		},
	)

	// Default: bare URL on stdout, metadata on stderr.
	stdout, stderr, err := execWhoami(t)
	if err != nil {
		t.Fatalf("whoami err = %v", err)
	}
	if stdout != "https://hk-loom2.tail1234.ts.net\n" {
		t.Errorf("stdout = %q, want bare canonical URL", stdout)
	}
	for _, want := range []string{"MCP:       https://hk-loom2.tail1234.ts.net/mcp", "Name:      Loom 2", "Transport: tsnet"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr missing %q:\n%s", want, stderr)
		}
	}

	// -q / --quiet: bare URL on stdout, empty stderr, exit 0.
	qOut, qErr, err := execWhoami(t, "-q")
	if err != nil {
		t.Fatalf("whoami -q err = %v", err)
	}
	if qOut != "https://hk-loom2.tail1234.ts.net\n" || qErr != "" {
		t.Errorf("whoami -q stdout=%q stderr=%q", qOut, qErr)
	}

	// --json: standard envelope with exact fields.
	jOut, jErr, err := execWhoami(t, "--json")
	if err != nil || jErr != "" {
		t.Fatalf("whoami --json err=%v stderr=%q", err, jErr)
	}
	var env struct {
		OK     bool       `json:"ok"`
		Result whoamiInfo `json:"result"`
	}
	if err := json.Unmarshal([]byte(jOut), &env); err != nil {
		t.Fatalf("unmarshal envelope: %v (%s)", err, jOut)
	}
	if !env.OK || env.Result.CanonicalURL != "https://hk-loom2.tail1234.ts.net" ||
		env.Result.MCPURL != "https://hk-loom2.tail1234.ts.net/mcp" ||
		env.Result.Name != "Loom 2" || env.Result.Hostname != "loom2" ||
		env.Result.Transport != transportTSNet || !env.Result.DaemonRunning {
		t.Errorf("unexpected whoami --json result: %+v", env.Result)
	}
}

func TestWhoamiTailscaleServeFallback(t *testing.T) {
	stubWhoamiServer(t,
		map[string]any{
			"status":       "ok",
			"hostname":     "loom2",
			"canonicalUrl": "https://loom2.tail1234.ts.net",
		},
		tailnet.Status{
			State:                 tailnet.StateOff,
			Enabled:               false,
			HostTailscaleServeURL: "https://loom2.tail1234.ts.net",
			CanonicalURL:          "https://loom2.tail1234.ts.net",
		},
	)

	jOut, _, err := execWhoami(t, "--json")
	if err != nil {
		t.Fatalf("whoami --json err = %v", err)
	}
	var env struct {
		OK     bool       `json:"ok"`
		Result whoamiInfo `json:"result"`
	}
	if err := json.Unmarshal([]byte(jOut), &env); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if env.Result.Transport != transportTailscaleServe ||
		env.Result.CanonicalURL != "https://loom2.tail1234.ts.net" ||
		env.Result.MCPURL != "https://loom2.tail1234.ts.net/mcp" {
		t.Errorf("unexpected tailscale-serve result: %+v", env.Result)
	}
}

func TestWhoamiLocalOnlyAndOfflineDegrade(t *testing.T) {
	t.Run("daemon up local-only", func(t *testing.T) {
		stubWhoamiServer(t,
			map[string]any{"status": "ok", "hostname": "devbox"},
			tailnet.Status{State: tailnet.StateOff, Enabled: false},
		)

		stdout, stderr, err := execWhoami(t)
		if err != nil {
			t.Fatalf("whoami local-only err = %v, want nil", err)
		}
		if stdout != "" {
			t.Errorf("local-only stdout = %q, want empty", stdout)
		}
		if !strings.Contains(stderr, "local-only") || !strings.Contains(stderr, "xk tailscale on") {
			t.Errorf("local-only stderr = %q", stderr)
		}

		qOut, qErr, err := execWhoami(t, "-q")
		if err != nil || qOut != "" || qErr != "" {
			t.Errorf("local-only -q: out=%q err=%q exitErr=%v", qOut, qErr, err)
		}

		jOut, _, err := execWhoami(t, "--json")
		if err != nil {
			t.Fatalf("local-only --json err = %v", err)
		}
		var raw struct {
			OK     bool           `json:"ok"`
			Result map[string]any `json:"result"`
		}
		if err := json.Unmarshal([]byte(jOut), &raw); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if _, hasCanonical := raw.Result["canonicalUrl"]; hasCanonical {
			t.Errorf("canonicalUrl should be omitted when local-only, got %s", jOut)
		}
		if raw.Result["transport"] != "local-only" || raw.Result["daemonRunning"] != true {
			t.Errorf("unexpected local-only JSON: %s", jOut)
		}
	})

	t.Run("daemon unreachable", func(t *testing.T) {
		origOrigin := whoamiOriginFn
		origHost := whoamiOSHostnameFn
		origSettings := whoamiSettingsLoadFn
		whoamiOriginFn = func(context.Context) string { return "http://127.0.0.1:1" }
		whoamiOSHostnameFn = func() (string, error) { return "offline-box", nil }
		whoamiSettingsLoadFn = func() settings.Settings { return settings.Settings{InstanceName: "Offline Box"} }
		t.Cleanup(func() {
			whoamiOriginFn = origOrigin
			whoamiOSHostnameFn = origHost
			whoamiSettingsLoadFn = origSettings
		})

		stdout, stderr, err := execWhoami(t)
		if err != nil {
			t.Fatalf("offline whoami err = %v, want nil", err)
		}
		if stdout != "" || !strings.Contains(stderr, "xk daemon start") {
			t.Errorf("offline whoami stdout=%q stderr=%q", stdout, stderr)
		}

		jOut, _, err := execWhoami(t, "--json")
		if err != nil {
			t.Fatalf("offline whoami --json err = %v", err)
		}
		var env struct {
			OK     bool       `json:"ok"`
			Result whoamiInfo `json:"result"`
		}
		if err := json.Unmarshal([]byte(jOut), &env); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if env.Result.DaemonRunning || env.Result.Name != "Offline Box" || env.Result.Transport != transportLocalOnly {
			t.Errorf("unexpected offline result: %+v", env.Result)
		}
	})

	t.Run("dotted FQDN defaults Name to short label while keeping raw Hostname", func(t *testing.T) {
		const fqdn = "dev-ws-sahil-04.asia-south1-a.c.dev2-k8s.internal"
		stubWhoamiServer(t,
			map[string]any{"status": "ok", "hostname": fqdn},
			tailnet.Status{State: tailnet.StateOff},
		)

		_, stderr, err := execWhoami(t)
		if err != nil {
			t.Fatalf("whoami err = %v", err)
		}
		if !strings.Contains(stderr, "Name:          dev-ws-sahil-04\n") {
			t.Errorf("expected short Name in stderr, got %q", stderr)
		}

		jOut, _, err := execWhoami(t, "--json")
		if err != nil {
			t.Fatalf("whoami --json err = %v", err)
		}
		var env struct {
			OK     bool       `json:"ok"`
			Result whoamiInfo `json:"result"`
		}
		if err := json.Unmarshal([]byte(jOut), &env); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if env.Result.Name != "dev-ws-sahil-04" || env.Result.Hostname != fqdn {
			t.Errorf("got Name=%q Hostname=%q, want dev-ws-sahil-04 / %q", env.Result.Name, env.Result.Hostname, fqdn)
		}
	})

	t.Run("daemon unreachable with dotted FQDN defaults Name to short label", func(t *testing.T) {
		const fqdn = "dev-ws-sahil-04.asia-south1-a.c.dev2-k8s.internal"
		origOrigin := whoamiOriginFn
		origHost := whoamiOSHostnameFn
		origSettings := whoamiSettingsLoadFn
		whoamiOriginFn = func(context.Context) string { return "http://127.0.0.1:1" }
		whoamiOSHostnameFn = func() (string, error) { return fqdn, nil }
		whoamiSettingsLoadFn = func() settings.Settings { return settings.Settings{} }
		t.Cleanup(func() {
			whoamiOriginFn = origOrigin
			whoamiOSHostnameFn = origHost
			whoamiSettingsLoadFn = origSettings
		})

		jOut, _, err := execWhoami(t, "--json")
		if err != nil {
			t.Fatalf("offline whoami --json err = %v", err)
		}
		var env struct {
			OK     bool       `json:"ok"`
			Result whoamiInfo `json:"result"`
		}
		if err := json.Unmarshal([]byte(jOut), &env); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if env.Result.Name != "dev-ws-sahil-04" || env.Result.Hostname != fqdn {
			t.Errorf("got Name=%q Hostname=%q, want dev-ws-sahil-04 / %q", env.Result.Name, env.Result.Hostname, fqdn)
		}
	})

	t.Run("explicit dotted instanceName is preserved verbatim", func(t *testing.T) {
		const fqdn = "dev-ws-sahil-04.asia-south1-a.c.dev2-k8s.internal"
		stubWhoamiServer(t,
			map[string]any{"status": "ok", "hostname": fqdn, "instanceName": "My Box 2.0"},
			tailnet.Status{State: tailnet.StateOff},
		)

		jOut, _, err := execWhoami(t, "--json")
		if err != nil {
			t.Fatalf("whoami --json err = %v", err)
		}
		var env struct {
			OK     bool       `json:"ok"`
			Result whoamiInfo `json:"result"`
		}
		if err := json.Unmarshal([]byte(jOut), &env); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if env.Result.Name != "My Box 2.0" || env.Result.Hostname != fqdn {
			t.Errorf("got Name=%q Hostname=%q, want My Box 2.0 / %q", env.Result.Name, env.Result.Hostname, fqdn)
		}
	})
}

func TestWhoamiTransportParseAndUsageError(t *testing.T) {
	for _, valid := range []whoamiTransport{transportTSNet, transportTailscaleServe, transportLocalOnly} {
		got, err := parseWhoamiTransport(string(valid))
		if err != nil || got != valid {
			t.Errorf("parseWhoamiTransport(%q) = (%q, %v)", valid, got, err)
		}
	}
	if _, err := parseWhoamiTransport("bogus"); err == nil {
		t.Error("parseWhoamiTransport(bogus) = nil, want error")
	}
	var bad whoamiTransport
	if err := json.Unmarshal([]byte(`"bogus"`), &bad); err == nil {
		t.Error("unmarshaling invalid transport succeeded, want error")
	}

	_, _, err := execWhoami(t, "stray-arg")
	if err == nil || exitCode(err) != exitUsage {
		t.Errorf("stray arg: err=%v exit=%d, want exit 2", err, exitCode(err))
	}
}
