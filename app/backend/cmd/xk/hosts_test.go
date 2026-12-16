package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hexokit/internal/daemon/autostart"
	"hexokit/internal/hosts"
	"hexokit/internal/tailnet"
)

func withHostsStores(t *testing.T, selfHealth hosts.HealthInfo, selfOK bool) string {
	t.Helper()
	dir := t.TempDir()
	hostsPath := filepath.Join(dir, "hosts.yaml")

	origHosts := hostsPathFn
	origSelf := selfHealthFn
	hostsPathFn = func() (string, error) { return hostsPath, nil }
	selfHealthFn = func(context.Context, string) (hosts.HealthInfo, bool) {
		return selfHealth, selfOK
	}
	t.Cleanup(func() {
		hostsPathFn = origHosts
		selfHealthFn = origSelf
	})
	return hostsPath
}

func resetHostsFlags() {
	for _, cmd := range hostsCmd.Commands() {
		for _, name := range []string{"name", "no-probe", "one-way", "timeout", "bootstrap", "install-url", "json"} {
			if f := cmd.Flags().Lookup(name); f != nil {
				_ = f.Value.Set(f.DefValue)
				f.Changed = false
			}
		}
	}
	quiet = false
	if f := rootCmd.PersistentFlags().Lookup("quiet"); f != nil {
		_ = f.Value.Set("false")
		f.Changed = false
	}
	hostsLinkCmd.SetContext(context.Background())
}

func execHosts(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	resetHostsFlags()
	t.Cleanup(resetHostsFlags)
	var out, errBuf bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&errBuf)
	t.Cleanup(func() {
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
	})
	rootCmd.SetArgs(args)
	err = rootCmd.Execute()
	return out.String(), errBuf.String(), err
}

func TestHostsCommandSurface(t *testing.T) {
	want := map[string]bool{"add": true, "link": true, "list": true, "remove": true, "check": true}
	var got []string
	for _, c := range hostsCmd.Commands() {
		got = append(got, c.Name())
		if !want[c.Name()] {
			t.Errorf("unexpected hosts subcommand %q", c.Name())
		}
		if c.Hidden {
			t.Errorf("hosts %s must be visible", c.Name())
		}
	}
	if len(got) != len(want) {
		t.Errorf("hosts subcommands = %v, want %v", got, want)
	}

	doc := buildDump(rootCmd, displayVersion())
	if _, hasRemote := childByName(doc.Root, "remote"); hasRemote {
		t.Error("help-dump must omit retired remote command")
	}
	if _, hasTsnet := childByName(doc.Root, "tsnet"); hasTsnet {
		t.Error("help-dump must not expose a tsnet alias")
	}
	hostsNode, ok := childByName(doc.Root, "hosts")
	if !ok {
		t.Fatal("help-dump omits hosts")
	}
	for sub := range want {
		if _, ok := childByName(hostsNode, sub); !ok {
			t.Errorf("help-dump omits hosts %s", sub)
		}
	}

	if _, _, err := execHosts(t, "hosts", "bootstrap", "user@box"); err == nil || exitCode(err) != exitUsage || !strings.Contains(err.Error(), "unknown command") {
		t.Errorf("retired hosts bootstrap err = %v (exit %d), want exit 2 unknown command", err, exitCode(err))
	}
}

func TestHostsAdd_ProbedAndIdempotent(t *testing.T) {
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":       "ok",
			"hostname":     "loom2.tail1234.ts.net",
			"instanceName": "Loom 2",
			"canonicalUrl": "https://hk-loom2.tail1234.ts.net",
			"version":      "v3.25.0",
		})
	}))
	defer peer.Close()

	hostsPath := withHostsStores(t, hosts.HealthInfo{CanonicalURL: "https://hk-loom1.tail1234.ts.net"}, true)

	stdout, _, err := execHosts(t, "hosts", "add", peer.URL+"/api/health", "--json")
	if err != nil {
		t.Fatalf("hosts add --json error = %v", err)
	}
	assertEnvelopeResult(t, stdout, map[string]any{
		"name":         "loom-2",
		"url":          peer.URL,
		"canonicalUrl": "https://hk-loom2.tail1234.ts.net",
		"transport":    "http",
		"probed":       true,
		"existing":     false,
	})

	// Idempotent re-add succeeds with existing=true.
	stdout2, _, err := execHosts(t, "hosts", "add", peer.URL, "--json")
	if err != nil {
		t.Fatalf("hosts re-add error = %v", err)
	}
	assertEnvelopeResult(t, stdout2, map[string]any{
		"name":         "loom-2",
		"url":          peer.URL,
		"canonicalUrl": "https://hk-loom2.tail1234.ts.net",
		"transport":    "http",
		"probed":       true,
		"existing":     true,
	})

	// Conflicting rename of existing URL fails.
	if _, _, err := execHosts(t, "hosts", "add", peer.URL, "--name", "other"); err == nil || exitCode(err) != 1 {
		t.Errorf("rename conflict err = %v, want exit 1", err)
	}
	// Name collision on a different URL fails.
	if _, _, err := execHosts(t, "hosts", "add", "https://other.ts.net", "--name", "loom-2", "--no-probe"); err == nil || exitCode(err) != 1 {
		t.Errorf("name collision err = %v, want exit 1", err)
	}

	f, err := hosts.Load(hostsPath)
	if err != nil || len(f.Hosts) != 1 || f.Hosts[0].Name != "loom-2" {
		t.Errorf("persisted hosts = %+v, err=%v", f.Hosts, err)
	}
}

func TestHostsAdd_OfflineNoProbeSelfAndUsage(t *testing.T) {
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadURL := dead.URL
	dead.Close()

	pointConfigAt(t, "http://127.0.0.1:6123")
	withHostsStores(t, hosts.HealthInfo{CanonicalURL: "https://hk-loom1.tail1234.ts.net"}, true)

	// Invalid URL -> exit 2.
	if _, _, err := execHosts(t, "hosts", "add", "ssh://bad"); exitCode(err) != exitUsage {
		t.Errorf("invalid URL exit = %d, want %d", exitCode(err), exitUsage)
	}
	// Invalid --name -> exit 2.
	if _, _, err := execHosts(t, "hosts", "add", "https://box.ts.net", "--name", "-bad", "--no-probe"); exitCode(err) != exitUsage {
		t.Errorf("invalid --name exit = %d, want %d", exitCode(err), exitUsage)
	}
	// --no-probe without --name -> exit 2.
	if _, _, err := execHosts(t, "hosts", "add", "https://box.ts.net", "--no-probe"); exitCode(err) != exitUsage {
		t.Errorf("--no-probe without --name exit = %d, want %d", exitCode(err), exitUsage)
	}
	// Offline without --name -> exit 1 with --name hint.
	if _, _, err := execHosts(t, "hosts", "add", deadURL); err == nil || exitCode(err) != 1 || !strings.Contains(err.Error(), "--name") {
		t.Errorf("offline without --name err = %v, want exit 1 with --name hint", err)
	}
	// Self-dedupe via canonicalUrl and local loopback -> exit 1.
	if _, _, err := execHosts(t, "hosts", "add", "https://hk-loom1.tail1234.ts.net", "--name", "self", "--no-probe"); err == nil || exitCode(err) != 1 || !strings.Contains(err.Error(), "itself") {
		t.Errorf("self canonical err = %v, want exit 1", err)
	}
	if _, _, err := execHosts(t, "hosts", "add", "http://localhost:6123", "--name", "self", "--no-probe"); err == nil || exitCode(err) != 1 || !strings.Contains(err.Error(), "itself") {
		t.Errorf("self loopback err = %v, want exit 1", err)
	}

	// Offline with explicit --name emits stderr warning (suppressed under --quiet) and saves.
	stdout, stderr, err := execHosts(t, "hosts", "add", deadURL, "--name", "offline-box")
	if err != nil {
		t.Fatalf("offline with --name error = %v", err)
	}
	if !strings.Contains(stdout, "Name:      offline-box") || !strings.Contains(stderr, "Warning:") {
		t.Errorf("offline output stdout=%q stderr=%q", stdout, stderr)
	}

	// --quiet drops warning while keeping data lines.
	stdoutQ, stderrQ, err := execHosts(t, "hosts", "add", deadURL, "--name", "offline-box", "--quiet")
	if err != nil {
		t.Fatalf("offline --quiet error = %v", err)
	}
	if !strings.Contains(stdoutQ, "Name:      offline-box") || stderrQ != "" {
		t.Errorf("quiet output stdout=%q stderr=%q", stdoutQ, stderrQ)
	}
}

func TestHostsList_DirectHostsAndEmpty(t *testing.T) {
	hostsPath := withHostsStores(t, hosts.HealthInfo{}, false)

	// Empty store.
	stdout, _, err := execHosts(t, "hosts", "list")
	if err != nil || !strings.Contains(stdout, "No hosts registered") {
		t.Fatalf("empty list = (%q, %v)", stdout, err)
	}
	stdoutJSON, _, err := execHosts(t, "hosts", "list", "--json")
	if err != nil {
		t.Fatalf("empty list --json = %v", err)
	}
	assertEnvelopeResult(t, stdoutJSON, map[string]any{"hosts": []any{}})

	if err := hosts.Save(hostsPath, hosts.File{
		Hosts: []hosts.Host{
			{Name: "loom2", URL: "https://hk-loom2.tail1234.ts.net", CanonicalURL: "https://hk-loom2.tail1234.ts.net"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	table, _, err := execHosts(t, "hosts", "list")
	if err != nil {
		t.Fatalf("list error = %v", err)
	}
	for _, want := range []string{"NAME", "TRANSPORT", "URL", "CANONICAL", "loom2", "tailnet"} {
		if !strings.Contains(table, want) {
			t.Errorf("list table missing %q:\n%s", want, table)
		}
	}

	js, _, err := execHosts(t, "hosts", "list", "--json")
	if err != nil {
		t.Fatalf("list --json error = %v", err)
	}
	if strings.Contains(js, `"source"`) || strings.Contains(js, `"target"`) {
		t.Errorf("list --json should drop legacy source/target fields: %s", js)
	}
}

func TestHostsRemove(t *testing.T) {
	hostsPath := withHostsStores(t, hosts.HealthInfo{}, false)
	if err := hosts.Save(hostsPath, hosts.File{
		Hosts: []hosts.Host{{Name: "loom2", URL: "https://hk-loom2.tail1234.ts.net"}},
	}); err != nil {
		t.Fatal(err)
	}

	// Unknown host gives rk hosts list hint (even if remotes.yaml existed).
	_, _, err := execHosts(t, "hosts", "remove", "ghost")
	if err == nil || exitCode(err) != 1 || !strings.Contains(err.Error(), "xk hosts list") || strings.Contains(err.Error(), "rk remote") {
		t.Errorf("remove ghost err = %v, want xk hosts list hint without rk remote", err)
	}
	outGhostJSON, _, err := execHosts(t, "hosts", "remove", "ghost", "--json")
	if err == nil || exitCode(err) != 1 {
		t.Fatalf("remove ghost --json err = %v", err)
	}
	if doc := parseFailureEnvelope(t, outGhostJSON); doc.Hint != "xk hosts list" {
		t.Errorf("remove ghost json error = %+v", doc)
	}

	// Remove direct host succeeds.
	out, _, err := execHosts(t, "hosts", "remove", "loom2", "--json")
	if err != nil {
		t.Fatalf("remove loom2 error = %v", err)
	}
	assertEnvelopeResult(t, out, map[string]any{
		"name":    "loom2",
		"url":     "https://hk-loom2.tail1234.ts.net",
		"removed": true,
	})
}

func TestHostsCheck(t *testing.T) {
	hostsPath := withHostsStores(t, hosts.HealthInfo{}, false)

	// Empty store -> exit 0.
	if out, _, err := execHosts(t, "hosts", "check"); err != nil || !strings.Contains(out, "No hosts registered") {
		t.Fatalf("empty check = (%q, %v)", out, err)
	}

	live := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":       "ok",
			"hostname":     "loom2",
			"version":      "v3.25.0",
			"canonicalUrl": "https://hk-loom2-new.tail1234.ts.net",
		})
	}))
	defer live.Close()

	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadURL := dead.URL
	dead.Close()

	if err := hosts.Save(hostsPath, hosts.File{
		Hosts: []hosts.Host{
			{Name: "loom2", URL: live.URL, CanonicalURL: "https://hk-loom2.tail1234.ts.net"},
			{Name: "deadbox", URL: deadURL},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Single reachable host with drift exits 0.
	outOK, _, err := execHosts(t, "hosts", "check", "loom2")
	if err != nil {
		t.Fatalf("check loom2 error = %v", err)
	}
	if !strings.Contains(outOK, "reachable") || !strings.Contains(outOK, "v3.25.0") || !strings.Contains(outOK, "yes -> https://hk-loom2-new.tail1234.ts.net") {
		t.Errorf("check loom2 table:\n%s", outOK)
	}

	// All hosts with one unreachable -> exits 1 and emits verdict-bearing JSON envelope.
	outJSON, _, err := execHosts(t, "hosts", "check", "--json")
	if exitCode(err) != 1 {
		t.Fatalf("check all --json exit = %d, want 1 (err=%v)", exitCode(err), err)
	}
	var env struct {
		OK     bool `json:"ok"`
		Result struct {
			Reachable   int                 `json:"reachable"`
			Unreachable int                 `json:"unreachable"`
			Results     []hosts.CheckResult `json:"results"`
		} `json:"result"`
		Error envelopeError `json:"error"`
	}
	if jerr := json.Unmarshal([]byte(outJSON), &env); jerr != nil {
		t.Fatalf("unmarshal verdict envelope: %v (%s)", jerr, outJSON)
	}
	if env.OK || env.Result.Reachable != 1 || env.Result.Unreachable != 1 || len(env.Result.Results) != 2 || env.Error.Code != "operational" {
		t.Errorf("verdict envelope = %+v", env)
	}

	// Unknown name -> exit 2 usage error.
	if _, _, err := execHosts(t, "hosts", "check", "ghost"); exitCode(err) != exitUsage {
		t.Errorf("check unknown exit = %d, want %d", exitCode(err), exitUsage)
	}
}

type cliRoundTripFunc func(*http.Request) (*http.Response, error)

func (f cliRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestHostsCheck_AutoSwitchAndQuietChatter(t *testing.T) {
	hostsPath := withHostsStores(t, hosts.HealthInfo{}, false)
	if err := hosts.Save(hostsPath, hosts.File{
		Hosts: []hosts.Host{
			{Name: "loom2", URL: "https://loom2.tail1234.ts.net", CanonicalURL: "https://loom2.tail1234.ts.net"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	origHTTP := hostsHTTPClientFn
	hostsHTTPClientFn = func() *http.Client {
		return &http.Client{
			Transport: cliRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				var body string
				switch r.URL.Host {
				case "loom2.tail1234.ts.net":
					body = `{"status":"ok","hostname":"loom2","version":"v3.26.0","canonicalUrl":"https://hk-loom2.tail1234.ts.net"}`
				case "hk-loom2.tail1234.ts.net":
					body = `{"status":"ok","hostname":"hk-loom2","version":"v3.26.0","canonicalUrl":"https://hk-loom2.tail1234.ts.net"}`
				default:
					return nil, fmt.Errorf("unexpected host %s", r.URL.Host)
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(body)),
				}, nil
			}),
		}
	}
	t.Cleanup(func() { hostsHTTPClientFn = origHTTP })

	// First run: auto-switches in place, emits table + stderr chatter.
	stdout, stderr, err := execHosts(t, "hosts", "check")
	if err != nil {
		t.Fatalf("hosts check error = %v", err)
	}
	if !strings.Contains(stdout, "updated") || !strings.Contains(stdout, "https://hk-loom2.tail1234.ts.net") {
		t.Errorf("stdout missing updated URL:\n%s", stdout)
	}
	if !strings.Contains(stderr, "loom2: updated url -> https://hk-loom2.tail1234.ts.net (was https://loom2.tail1234.ts.net)") {
		t.Errorf("stderr missing chatter:\n%s", stderr)
	}

	// Reset and verify --quiet suppresses chatter while still persisting + --json carries fields.
	if err := hosts.Save(hostsPath, hosts.File{
		Hosts: []hosts.Host{
			{Name: "loom2", URL: "https://loom2.tail1234.ts.net", CanonicalURL: "https://loom2.tail1234.ts.net"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	stdoutQ, stderrQ, err := execHosts(t, "hosts", "check", "--quiet")
	if err != nil {
		t.Fatalf("hosts check --quiet error = %v", err)
	}
	if stderrQ != "" || !strings.Contains(stdoutQ, "https://hk-loom2.tail1234.ts.net") {
		t.Errorf("quiet output stdout=%q stderr=%q", stdoutQ, stderrQ)
	}

	// Reset and verify --json emits autoSwitched + previousUrl.
	if err := hosts.Save(hostsPath, hosts.File{
		Hosts: []hosts.Host{
			{Name: "loom2", URL: "https://loom2.tail1234.ts.net", CanonicalURL: "https://loom2.tail1234.ts.net"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	stdoutJ, _, err := execHosts(t, "hosts", "check", "--json")
	if err != nil {
		t.Fatalf("hosts check --json error = %v", err)
	}
	var env struct {
		OK     bool `json:"ok"`
		Result struct {
			Results []hosts.CheckResult `json:"results"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(stdoutJ), &env); err != nil {
		t.Fatalf("unmarshal json: %v (%s)", err, stdoutJ)
	}
	if !env.OK || len(env.Result.Results) != 1 || !env.Result.Results[0].AutoSwitched ||
		env.Result.Results[0].PreviousURL != "https://loom2.tail1234.ts.net" ||
		env.Result.Results[0].URL != "https://hk-loom2.tail1234.ts.net" {
		t.Errorf("json envelope = %+v", env)
	}
}

func TestHostsLink_FlowDaemonAutoStartTailscalePollingQuietJSONAndUsage(t *testing.T) {
	origAuto := hostsLinkAutostartFn
	hostsLinkAutostartFn = func(context.Context) error { return nil }
	t.Cleanup(func() { hostsLinkAutostartFn = origAuto })

	t.Run("invalid args exit 2 before daemon start or HTTP calls", func(t *testing.T) {
		daemonCalls := 0
		origStart := hostsLinkDaemonStartFn
		hostsLinkDaemonStartFn = func(context.Context, string) error {
			daemonCalls++
			return nil
		}
		t.Cleanup(func() { hostsLinkDaemonStartFn = origStart })

		withHostsStores(t, hosts.HealthInfo{}, false)

		for _, args := range [][]string{
			{"hosts", "link", "ssh://bad"},
			{"hosts", "link", "https://hk-peer.tail1234.ts.net", "--name", "-bad"},
			{"hosts", "link", "https://hk-peer.tail1234.ts.net", "--timeout", "0s"},
		} {
			if _, _, err := execHosts(t, args...); exitCode(err) != exitUsage {
				t.Errorf("%v exit = %d, want %d", args, exitCode(err), exitUsage)
			}
		}
		if daemonCalls != 0 {
			t.Errorf("daemonCalls = %d, want 0", daemonCalls)
		}
	})

	t.Run("auto-starts daemon, enables Tailscale, polls to ready, and links", func(t *testing.T) {
		var statusSeq []tailnet.Status
		statusIdx := 0
		settingsEnabled := false
		var linkPayload struct {
			PeerURL string `json:"peerUrl"`
			Name    string `json:"name"`
			OneWay  bool   `json:"oneWay"`
		}

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/tailscale/status":
				idx := statusIdx
				if idx >= len(statusSeq) {
					idx = len(statusSeq) - 1
				}
				statusIdx++
				_ = json.NewEncoder(w).Encode(statusSeq[idx])
			case r.Method == http.MethodPost && r.URL.Path == "/api/settings":
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				if v, ok := body["tailscale.enabled"].(bool); ok && v {
					settingsEnabled = true
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
			case r.Method == http.MethodPost && r.URL.Path == "/api/hosts/link":
				_ = json.NewDecoder(r.Body).Decode(&linkPayload)
				_ = json.NewEncoder(w).Encode(hostsLinkJSONResult{
					SelfURL:  "https://hk-newbox.tail1234.ts.net",
					SelfName: "newbox",
					PeerURL:  linkPayload.PeerURL,
					PeerName: "loom2",
					Mutual:   !linkPayload.OneWay,
				})
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		statusSeq = []tailnet.Status{
			{State: tailnet.StateOff, Enabled: false},
			{State: tailnet.StateNeedsLogin, Enabled: true, AuthURL: "https://login.tailscale.com/a/link123"},
			{State: tailnet.StateNeedsLogin, Enabled: true, AuthURL: "https://login.tailscale.com/a/link123"},
			{State: tailnet.StateWaitingCert, Enabled: true},
			{State: tailnet.StateReady, Enabled: true, URL: "https://hk-newbox.tail1234.ts.net", CanonicalURL: "https://hk-newbox.tail1234.ts.net"},
		}

		origOrigin := tailscaleOriginFn
		origPoll := tailscalePollInterval
		origSelf := selfHealthFn
		origStart := hostsLinkDaemonStartFn
		tailscaleOriginFn = func(context.Context) string { return srv.URL }
		tailscalePollInterval = 5 * time.Millisecond
		daemonRunning := false
		startCalls := 0
		selfHealthFn = func(context.Context, string) (hosts.HealthInfo, bool) {
			return hosts.HealthInfo{}, daemonRunning
		}
		hostsLinkDaemonStartFn = func(_ context.Context, origin string) error {
			startCalls++
			if origin != srv.URL {
				return fmt.Errorf("unexpected origin %q", origin)
			}
			daemonRunning = true
			return nil
		}
		t.Cleanup(func() {
			tailscaleOriginFn = origOrigin
			tailscalePollInterval = origPoll
			selfHealthFn = origSelf
			hostsLinkDaemonStartFn = origStart
		})

		stdout, stderr, err := execHosts(t, "hosts", "link", "https://hk-loom2.tail1234.ts.net/extra")
		if err != nil {
			t.Fatalf("hosts link error = %v (stderr=%q)", err, stderr)
		}
		if startCalls != 1 || !settingsEnabled {
			t.Errorf("startCalls=%d settingsEnabled=%v, want 1 and true", startCalls, settingsEnabled)
		}
		if linkPayload.PeerURL != "https://hk-loom2.tail1234.ts.net" || linkPayload.OneWay {
			t.Errorf("linkPayload = %+v", linkPayload)
		}
		if stdout != "https://hk-newbox.tail1234.ts.net\n" {
			t.Errorf("stdout = %q, want bare self canonical URL", stdout)
		}
		if strings.Count(stderr, "https://login.tailscale.com/a/link123") != 1 {
			t.Errorf("expected login URL streamed once to stderr, got:\n%s", stderr)
		}
		if !strings.Contains(stderr, "Waiting for HTTPS certificate") || !strings.Contains(stderr, "Linked https://hk-newbox.tail1234.ts.net") {
			t.Errorf("stderr missing expected progress:\n%s", stderr)
		}
	})

	t.Run("already ready skips settings enable and honors -q and --json", func(t *testing.T) {
		settingsCalls := 0
		var gotReq struct {
			PeerURL string `json:"peerUrl"`
			Name    string `json:"name"`
			OneWay  bool   `json:"oneWay"`
		}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/tailscale/status":
				_ = json.NewEncoder(w).Encode(tailnet.Status{
					State:        tailnet.StateReady,
					Enabled:      true,
					URL:          "https://hk-newbox.tail1234.ts.net",
					CanonicalURL: "https://hk-newbox.tail1234.ts.net",
				})
			case r.Method == http.MethodPost && r.URL.Path == "/api/settings":
				settingsCalls++
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
			case r.Method == http.MethodPost && r.URL.Path == "/api/hosts/link":
				_ = json.NewDecoder(r.Body).Decode(&gotReq)
				_ = json.NewEncoder(w).Encode(hostsLinkJSONResult{
					SelfURL:  "https://hk-newbox.tail1234.ts.net",
					SelfName: gotReq.Name,
					PeerURL:  gotReq.PeerURL,
					Mutual:   !gotReq.OneWay,
				})
			}
		}))
		defer srv.Close()

		origOrigin := tailscaleOriginFn
		origSelf := selfHealthFn
		tailscaleOriginFn = func(context.Context) string { return srv.URL }
		selfHealthFn = func(context.Context, string) (hosts.HealthInfo, bool) {
			return hosts.HealthInfo{Status: "ok"}, true
		}
		t.Cleanup(func() {
			tailscaleOriginFn = origOrigin
			selfHealthFn = origSelf
		})

		stdoutQ, stderrQ, err := execHosts(t, "hosts", "link", "https://hk-loom2.tail1234.ts.net", "-q")
		if err != nil {
			t.Fatalf("hosts link -q error = %v", err)
		}
		if stdoutQ != "https://hk-newbox.tail1234.ts.net\n" || stderrQ != "" {
			t.Errorf("-q stdout=%q stderr=%q", stdoutQ, stderrQ)
		}
		if settingsCalls != 0 {
			t.Errorf("settingsCalls = %d, want 0 when already ready", settingsCalls)
		}

		stdoutJ, _, err := execHosts(t, "hosts", "link", "https://hk-loom2.tail1234.ts.net", "--name", "custom-box", "--one-way", "--json")
		if err != nil {
			t.Fatalf("hosts link --json error = %v", err)
		}
		if gotReq.Name != "custom-box" || !gotReq.OneWay {
			t.Errorf("gotReq = %+v", gotReq)
		}
		assertEnvelopeResult(t, stdoutJ, map[string]any{
			"selfUrl":         "https://hk-newbox.tail1234.ts.net",
			"selfName":        "custom-box",
			"peerUrl":         "https://hk-loom2.tail1234.ts.net",
			"linked":          true,
			"mutual":          false,
			"existingOnPeer":  false,
			"existingLocally": false,
		})
	})

	t.Run("already enabled without canonicalUrl skips redundant settings POST and polls to ready", func(t *testing.T) {
		settingsCalls := 0
		statusCalls := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/tailscale/status":
				statusCalls++
				if statusCalls <= 2 {
					_ = json.NewEncoder(w).Encode(tailnet.Status{
						State:   tailnet.StateWaitingCert,
						Enabled: true,
					})
					return
				}
				_ = json.NewEncoder(w).Encode(tailnet.Status{
					State:        tailnet.StateReady,
					Enabled:      true,
					URL:          "https://hk-newbox.tail1234.ts.net",
					CanonicalURL: "https://hk-newbox.tail1234.ts.net",
				})
			case r.Method == http.MethodPost && r.URL.Path == "/api/settings":
				settingsCalls++
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
			case r.Method == http.MethodPost && r.URL.Path == "/api/hosts/link":
				_ = json.NewEncoder(w).Encode(hostsLinkJSONResult{
					SelfURL:  "https://hk-newbox.tail1234.ts.net",
					SelfName: "newbox",
					PeerURL:  "https://hk-loom2.tail1234.ts.net",
					Mutual:   true,
				})
			}
		}))
		defer srv.Close()

		origOrigin := tailscaleOriginFn
		origPoll := tailscalePollInterval
		origSelf := selfHealthFn
		tailscaleOriginFn = func(context.Context) string { return srv.URL }
		tailscalePollInterval = 5 * time.Millisecond
		selfHealthFn = func(context.Context, string) (hosts.HealthInfo, bool) {
			return hosts.HealthInfo{Status: "ok"}, true
		}
		t.Cleanup(func() {
			tailscaleOriginFn = origOrigin
			tailscalePollInterval = origPoll
			selfHealthFn = origSelf
		})

		stdout, stderr, err := execHosts(t, "hosts", "link", "https://hk-loom2.tail1234.ts.net")
		if err != nil {
			t.Fatalf("hosts link error = %v (stderr=%q)", err, stderr)
		}
		if settingsCalls != 0 {
			t.Errorf("settingsCalls = %d, want 0 when tailscale already enabled", settingsCalls)
		}
		if strings.Contains(stderr, "Enabling built-in Tailscale") {
			t.Errorf("stderr unexpectedly logged enabling message:\n%s", stderr)
		}
		if stdout != "https://hk-newbox.tail1234.ts.net\n" {
			t.Errorf("stdout = %q, want self canonical URL", stdout)
		}
	})

	t.Run("accepts scheme-less *.ts.net peer hostname and rejects bare non-ts.net", func(t *testing.T) {
		var gotPeerURL string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/tailscale/status":
				_ = json.NewEncoder(w).Encode(tailnet.Status{
					State:        tailnet.StateReady,
					Enabled:      true,
					URL:          "https://hk-newbox.tail1234.ts.net",
					CanonicalURL: "https://hk-newbox.tail1234.ts.net",
				})
			case r.Method == http.MethodPost && r.URL.Path == "/api/hosts/link":
				var body struct {
					PeerURL string `json:"peerUrl"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				gotPeerURL = body.PeerURL
				_ = json.NewEncoder(w).Encode(hostsLinkJSONResult{
					SelfURL:  "https://hk-newbox.tail1234.ts.net",
					SelfName: "newbox",
					PeerURL:  body.PeerURL,
					PeerName: "loom2",
					Mutual:   true,
				})
			}
		}))
		defer srv.Close()

		origOrigin := tailscaleOriginFn
		origSelf := selfHealthFn
		tailscaleOriginFn = func(context.Context) string { return srv.URL }
		selfHealthFn = func(context.Context, string) (hosts.HealthInfo, bool) {
			return hosts.HealthInfo{Status: "ok"}, true
		}
		t.Cleanup(func() {
			tailscaleOriginFn = origOrigin
			selfHealthFn = origSelf
		})

		stdout, stderr, err := execHosts(t, "hosts", "link", "HK-Loom2.tail1234.ts.net")
		if err != nil {
			t.Fatalf("hosts link bare ts.net error = %v (stderr=%q)", err, stderr)
		}
		if gotPeerURL != "https://hk-loom2.tail1234.ts.net" {
			t.Errorf("forwarded peerUrl = %q, want https://hk-loom2.tail1234.ts.net", gotPeerURL)
		}
		if stdout != "https://hk-newbox.tail1234.ts.net\n" {
			t.Errorf("stdout = %q, want self canonical URL", stdout)
		}

		_, _, badErr := execHosts(t, "hosts", "link", "example.com")
		if exitCode(badErr) != exitUsage {
			t.Errorf("bare non-ts.net exit = %d (err=%v), want %d", exitCode(badErr), badErr, exitUsage)
		}
	})
}

func TestHostsLink_AutostartBestEffort(t *testing.T) {
	newLinkServer := func(t *testing.T, linkCalled *int) *httptest.Server {
		t.Helper()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/tailscale/status":
				_ = json.NewEncoder(w).Encode(tailnet.Status{
					State:        tailnet.StateReady,
					Enabled:      true,
					URL:          "https://hk-newbox.tail1234.ts.net",
					CanonicalURL: "https://hk-newbox.tail1234.ts.net",
				})
			case r.Method == http.MethodPost && r.URL.Path == "/api/hosts/link":
				*linkCalled++
				_ = json.NewEncoder(w).Encode(hostsLinkJSONResult{
					SelfURL:  "https://hk-newbox.tail1234.ts.net",
					SelfName: "newbox",
					PeerURL:  "https://hk-loom2.tail1234.ts.net",
					PeerName: "loom2",
					Mutual:   true,
				})
			default:
				http.NotFound(w, r)
			}
		}))
		origOrigin := tailscaleOriginFn
		origSelf := selfHealthFn
		tailscaleOriginFn = func(context.Context) string { return srv.URL }
		selfHealthFn = func(context.Context, string) (hosts.HealthInfo, bool) {
			return hosts.HealthInfo{Status: "ok"}, true
		}
		t.Cleanup(func() {
			srv.Close()
			tailscaleOriginFn = origOrigin
			selfHealthFn = origSelf
		})
		return srv
	}

	t.Run("skips On when autostart already active", func(t *testing.T) {
		var linkCalled int
		newLinkServer(t, &linkCalled)
		fa := &fakeAutostart{
			status: autostart.Status{
				Platform:   "linux",
				Registered: true,
				Enabled:    true,
				StartsAt:   autostart.StartsAtBoot,
			},
		}
		withFakeAutostart(t, fa)

		stdout, stderr, err := execHosts(t, "hosts", "link", "hk-loom2.tail1234.ts.net")
		if err != nil {
			t.Fatalf("hosts link err = %v (stderr=%q)", err, stderr)
		}
		if len(fa.onOpts) != 0 {
			t.Errorf("On called %d times, want 0 when already active", len(fa.onOpts))
		}
		if linkCalled != 1 || stdout != "https://hk-newbox.tail1234.ts.net\n" {
			t.Errorf("linkCalled=%d stdout=%q", linkCalled, stdout)
		}
		if strings.Contains(stderr, "autostart") {
			t.Errorf("unexpected autostart note on stderr: %q", stderr)
		}
	})

	t.Run("enables autostart when inactive", func(t *testing.T) {
		var linkCalled int
		newLinkServer(t, &linkCalled)
		fa := &fakeAutostart{
			status: autostart.Status{Platform: "linux", Registered: false},
			result: autostart.Result{Changed: true},
		}
		withFakeAutostart(t, fa)

		stdout, stderr, err := execHosts(t, "hosts", "link", "hk-loom2.tail1234.ts.net")
		if err != nil {
			t.Fatalf("hosts link err = %v (stderr=%q)", err, stderr)
		}
		if len(fa.onOpts) != 1 || fa.onOpts[0].Now {
			t.Errorf("onOpts = %+v, want single On{Now: false}", fa.onOpts)
		}
		if linkCalled != 1 || stdout != "https://hk-newbox.tail1234.ts.net\n" {
			t.Errorf("linkCalled=%d stdout=%q", linkCalled, stdout)
		}
		if strings.Contains(stderr, "Note: could not enable daemon autostart") {
			t.Errorf("unexpected autostart warning: %q", stderr)
		}
	})

	t.Run("warns without failing when autostart backend fails", func(t *testing.T) {
		var linkCalled int
		newLinkServer(t, &linkCalled)
		origBackend := autostartBackendFn
		autostartBackendFn = func() (autostart.Backend, error) {
			return nil, errors.New("systemd user bus unavailable")
		}
		t.Cleanup(func() { autostartBackendFn = origBackend })

		stdout, stderr, err := execHosts(t, "hosts", "link", "hk-loom2.tail1234.ts.net")
		if err != nil {
			t.Fatalf("hosts link err = %v, want nil despite autostart failure", err)
		}
		if linkCalled != 1 || stdout != "https://hk-newbox.tail1234.ts.net\n" {
			t.Errorf("linkCalled=%d stdout=%q", linkCalled, stdout)
		}
		if !strings.Contains(stderr, "Note: could not enable daemon autostart (systemd user bus unavailable); run 'xk daemon autostart on' manually if needed.") {
			t.Errorf("stderr missing non-fatal autostart warning:\n%s", stderr)
		}

		// --quiet suppresses the non-fatal note while still linking.
		stdoutQ, stderrQ, err := execHosts(t, "hosts", "link", "hk-loom2.tail1234.ts.net", "--quiet")
		if err != nil {
			t.Fatalf("hosts link --quiet err = %v", err)
		}
		if linkCalled != 2 || stdoutQ != "https://hk-newbox.tail1234.ts.net\n" || stderrQ != "" {
			t.Errorf("quiet linkCalled=%d stdout=%q stderr=%q", linkCalled, stdoutQ, stderrQ)
		}
	})
}

func TestHostsLink_NoAccessFallbackCompletion(t *testing.T) {
	newLinkMock := func(t *testing.T, handler http.HandlerFunc) {
		t.Helper()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/tailscale/status":
				_ = json.NewEncoder(w).Encode(tailnet.Status{
					State:        tailnet.StateReady,
					Enabled:      true,
					URL:          "https://hk-newbox.tail1234.ts.net",
					CanonicalURL: "https://hk-newbox.tail1234.ts.net",
				})
			case r.Method == http.MethodPost && r.URL.Path == "/api/hosts/link":
				handler(w, r)
			default:
				http.NotFound(w, r)
			}
		}))
		origOrigin := tailscaleOriginFn
		origSelf := selfHealthFn
		tailscaleOriginFn = func(context.Context) string { return srv.URL }
		selfHealthFn = func(context.Context, string) (hosts.HealthInfo, bool) {
			return hosts.HealthInfo{Status: "ok"}, true
		}
		withFakeAutostart(t, &fakeAutostart{
			status: autostart.Status{Platform: "linux", Registered: true, Enabled: true, StartsAt: autostart.StartsAtBoot},
		})
		t.Cleanup(func() {
			srv.Close()
			tailscaleOriginFn = origOrigin
			selfHealthFn = origSelf
		})
	}

	t.Run("peer_unreachable completes with exit 0, stdout URL, no-access note, fallback command, quiet, and JSON", func(t *testing.T) {
		newLinkMock(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"error":           "could not reach https://hk-macbook-pro.tail1234.ts.net/api/hosts/add (context deadline exceeded)",
				"code":            string(hosts.LinkFailurePeerUnreachable),
				"hint":            "This host may not have Tailscale ACL access to https://hk-macbook-pro.tail1234.ts.net.",
				"selfUrl":         "https://hk-newbox.tail1234.ts.net",
				"peerUrl":         "https://hk-macbook-pro.tail1234.ts.net",
				"fallbackCommand": "xk hosts add https://hk-newbox.tail1234.ts.net",
			})
		})

		stdout, stderr, err := execHosts(t, "hosts", "link", "hk-macbook-pro.tail1234.ts.net")
		if err != nil {
			t.Fatalf("expected exit 0 on peer_unreachable, got err=%v stderr=%q", err, stderr)
		}
		if stdout != "https://hk-newbox.tail1234.ts.net\n" {
			t.Errorf("stdout = %q, want bare selfUrl", stdout)
		}
		for _, want := range []string{
			"✓ HexoKit is ready on this host (https://hk-newbox.tail1234.ts.net).",
			"no access",
			"Finish linking from the other machine:",
			"xk hosts add https://hk-newbox.tail1234.ts.net",
		} {
			if !strings.Contains(stderr, want) {
				t.Errorf("stderr missing %q:\n%s", want, stderr)
			}
		}

		// --quiet drops stderr chatter while keeping bare selfUrl on stdout.
		stdoutQ, stderrQ, err := execHosts(t, "hosts", "link", "hk-macbook-pro.tail1234.ts.net", "--quiet")
		if err != nil {
			t.Fatalf("expected exit 0 with --quiet, got err=%v", err)
		}
		if stdoutQ != "https://hk-newbox.tail1234.ts.net\n" || stderrQ != "" {
			t.Errorf("quiet stdout=%q stderr=%q", stdoutQ, stderrQ)
		}

		// --json returns ok: true with linked: false and fallback metadata.
		stdoutJ, stderrJ, err := execHosts(t, "hosts", "link", "hk-macbook-pro.tail1234.ts.net", "--json")
		if err != nil {
			t.Fatalf("expected exit 0 with --json, got err=%v stderr=%q", err, stderrJ)
		}
		var env struct {
			OK     bool                `json:"ok"`
			Result hostsLinkJSONResult `json:"result"`
		}
		if err := json.Unmarshal([]byte(stdoutJ), &env); err != nil {
			t.Fatalf("decode json envelope: %v\nraw: %s", err, stdoutJ)
		}
		if !env.OK || env.Result.Linked || env.Result.Code != hosts.LinkFailurePeerUnreachable ||
			env.Result.SelfURL != "https://hk-newbox.tail1234.ts.net" ||
			env.Result.PeerURL != "https://hk-macbook-pro.tail1234.ts.net" ||
			env.Result.FallbackCommand != "xk hosts add https://hk-newbox.tail1234.ts.net" ||
			env.Result.Warning == "" {
			t.Errorf("unexpected JSON envelope: %+v", env)
		}
	})

	t.Run("peer_forbidden completes with exit 0, surfaces peer reason, and derives fallbackCommand when omitted", func(t *testing.T) {
		newLinkMock(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"error":   "forbidden: tailscale access restricted to node owner — Caller is a tagged Tailscale device.",
				"code":    string(hosts.LinkFailurePeerForbidden),
				"selfUrl": "https://hk-newbox.tail1234.ts.net",
				"peerUrl": "https://hk-macbook-pro.tail1234.ts.net",
			})
		})

		stdout, stderr, err := execHosts(t, "hosts", "link", "hk-macbook-pro.tail1234.ts.net", "--name", "ws-05")
		if err != nil {
			t.Fatalf("expected exit 0 on peer_forbidden, got err=%v stderr=%q", err, stderr)
		}
		if stdout != "https://hk-newbox.tail1234.ts.net\n" {
			t.Errorf("stdout = %q, want bare selfUrl", stdout)
		}
		for _, want := range []string{
			"✓ HexoKit is ready on this host (https://hk-newbox.tail1234.ts.net).",
			"access was denied by the peer",
			"Caller is a tagged Tailscale device.",
			"xk hosts add https://hk-newbox.tail1234.ts.net --name ws-05",
		} {
			if !strings.Contains(stderr, want) {
				t.Errorf("stderr missing %q:\n%s", want, stderr)
			}
		}
	})

	t.Run("200 OK JSON envelope sets linked: true", func(t *testing.T) {
		newLinkMock(t, func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"selfUrl":  "https://hk-newbox.tail1234.ts.net",
				"selfName": "newbox",
				"peerUrl":  "https://hk-loom2.tail1234.ts.net",
				"peerName": "loom2",
				"mutual":   true,
			})
		})
		stdoutJ, _, err := execHosts(t, "hosts", "link", "hk-loom2.tail1234.ts.net", "--json")
		if err != nil {
			t.Fatalf("hosts link --json err = %v", err)
		}
		var env struct {
			OK     bool                `json:"ok"`
			Result hostsLinkJSONResult `json:"result"`
		}
		if err := json.Unmarshal([]byte(stdoutJ), &env); err != nil {
			t.Fatalf("decode json: %v", err)
		}
		if !env.OK || !env.Result.Linked || !env.Result.Mutual {
			t.Errorf("unexpected 200 JSON envelope: %+v", env)
		}
	})

	t.Run("409, generic 502, unknown code, and missing selfUrl still fail with exit 1", func(t *testing.T) {
		cases := []struct {
			name   string
			status int
			body   map[string]string
		}{
			{"conflict 409", http.StatusConflict, map[string]string{"error": `a host named "ws" already exists`}},
			{"generic 502", http.StatusBadGateway, map[string]string{"error": "peer returned HTTP 500"}},
			{"unknown code 502", http.StatusBadGateway, map[string]string{"error": "boom", "code": "weird", "selfUrl": "https://hk-newbox.tail1234.ts.net"}},
			{"missing selfUrl 502", http.StatusBadGateway, map[string]string{"error": "boom", "code": string(hosts.LinkFailurePeerUnreachable)}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				newLinkMock(t, func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(tc.status)
					_ = json.NewEncoder(w).Encode(tc.body)
				})
				_, stderr, err := execHosts(t, "hosts", "link", "hk-loom2.tail1234.ts.net")
				if err == nil {
					t.Fatalf("expected error for %s, got nil (stderr=%q)", tc.name, stderr)
				}
				if strings.Contains(stderr, "Finish linking from the other machine") {
					t.Errorf("unexpected fallback message for %s:\n%s", tc.name, stderr)
				}
			})
		}
	})
}
