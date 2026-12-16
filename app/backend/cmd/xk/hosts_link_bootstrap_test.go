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
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"hexokit/internal/hosts"
	"hexokit/internal/settings"
	"hexokit/internal/tailnet"
)

func execHostsCtx(t *testing.T, ctx context.Context, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	resetHostsFlags()
	t.Cleanup(resetHostsFlags)
	var out, errBuf bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&errBuf)
	hostsLinkCmd.SetContext(ctx)
	t.Cleanup(func() {
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		rootCmd.SetContext(context.Background())
		hostsLinkCmd.SetContext(context.Background())
	})
	rootCmd.SetArgs(args)
	err = rootCmd.ExecuteContext(ctx)
	return out.String(), errBuf.String(), err
}

type bootstrapTestHarness struct {
	t          *testing.T
	stateDir   string
	configRoot string
	homeDir    string
	events     []string
	mu         sync.Mutex
}

func newBootstrapTestHarness(t *testing.T) *bootstrapTestHarness {
	t.Helper()
	base := t.TempDir()
	h := &bootstrapTestHarness{
		t:          t,
		stateDir:   filepath.Join(base, "state", "tsnet"),
		configRoot: filepath.Join(base, "config"),
		homeDir:    filepath.Join(base, "home"),
	}
	if err := os.MkdirAll(h.homeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(settings.ConfigDirEnv, h.configRoot)
	t.Setenv("HEXOKIT_BOOTSTRAP_TMP", "")

	origHTTP := bootstrapHTTPClientFn
	origEnroll := bootstrapEnrollFn
	origEnable := bootstrapEnableTailscaleFn
	origTailnetDir := bootstrapTailnetDirFn
	origSettings := bootstrapSettingsLoadFn
	origHost := bootstrapOSHostnameFn
	origSelfExe := bootstrapSelfExeFn
	origHome := bootstrapUserHomeDirFn
	origLookPath := bootstrapLookPathFn
	origResolveXK := resolveInstalledXKFn
	origDaemonStart := bootstrapDaemonStartFn
	origAutostart := bootstrapAutostartFn
	origPollInt := bootstrapLogPollInterval
	origOrigin := tailscaleOriginFn
	origSelfHealth := selfHealthFn
	origTSPoll := tailscalePollInterval
	origTTY := isStderrTTYFn
	origSysBins := bootstrapSystemBinDirs

	bootstrapTailnetDirFn = func() (string, error) { return h.stateDir, nil }
	bootstrapSettingsLoadFn = func() settings.Settings { return settings.Settings{InstanceName: "box"} }
	bootstrapOSHostnameFn = func() (string, error) { return "box.local", nil }
	bootstrapUserHomeDirFn = func() (string, error) { return h.homeDir, nil }
	bootstrapLogPollInterval = 5 * time.Millisecond
	tailscalePollInterval = 5 * time.Millisecond
	isStderrTTYFn = func(io.Writer) bool { return false }

	t.Cleanup(func() {
		bootstrapHTTPClientFn = origHTTP
		bootstrapEnrollFn = origEnroll
		bootstrapEnableTailscaleFn = origEnable
		bootstrapTailnetDirFn = origTailnetDir
		bootstrapSettingsLoadFn = origSettings
		bootstrapOSHostnameFn = origHost
		bootstrapSelfExeFn = origSelfExe
		bootstrapUserHomeDirFn = origHome
		bootstrapLookPathFn = origLookPath
		resolveInstalledXKFn = origResolveXK
		bootstrapDaemonStartFn = origDaemonStart
		bootstrapAutostartFn = origAutostart
		bootstrapLogPollInterval = origPollInt
		tailscaleOriginFn = origOrigin
		selfHealthFn = origSelfHealth
		tailscalePollInterval = origTSPoll
		isStderrTTYFn = origTTY
		bootstrapSystemBinDirs = origSysBins
	})
	return h
}

func (h *bootstrapTestHarness) record(ev string) {
	h.mu.Lock()
	h.events = append(h.events, ev)
	h.mu.Unlock()
}

func (h *bootstrapTestHarness) snapshotEvents() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.events...)
}

func extractSavedLogPath(stderr string) string {
	const prefix = "Install log preserved at: "
	idx := strings.LastIndex(stderr, prefix)
	if idx == -1 {
		return ""
	}
	rest := stderr[idx+len(prefix):]
	line, _, _ := strings.Cut(rest, "\n")
	return strings.TrimSpace(line)
}

func TestHostsLinkBootstrap_PreflightValidation(t *testing.T) {
	h := newBootstrapTestHarness(t)
	var httpCalled, enrollCalled bool
	bootstrapHTTPClientFn = func() *http.Client {
		httpCalled = true
		return http.DefaultClient
	}
	bootstrapEnrollFn = func(context.Context, tailnet.EnrollOptions) (tailnet.Status, error) {
		enrollCalled = true
		return tailnet.Status{}, nil
	}
	_ = h

	cases := [][]string{
		{"hosts", "link", "ssh://bad", "--bootstrap"},
		{"hosts", "link", "hk-peer.tail1234.ts.net", "--bootstrap", "--name", "-bad"},
		{"hosts", "link", "hk-peer.tail1234.ts.net", "--bootstrap", "--timeout", "0s"},
		{"hosts", "link", "hk-peer.tail1234.ts.net", "--bootstrap", "--install-url", "ftp://bad.example/install"},
		{"hosts", "link", "hk-peer.tail1234.ts.net", "--bootstrap", "--install-url", ""},
		{"hosts", "link", "hk-peer.tail1234.ts.net", "--bootstrap", "--install-url", "https:///no-host"},
	}
	for _, args := range cases {
		_, _, err := execHosts(t, args...)
		if exitCode(err) != exitUsage {
			t.Errorf("%v exit = %d (err=%v), want %d", args, exitCode(err), err, exitUsage)
		}
	}
	if httpCalled || enrollCalled {
		t.Errorf("preflight validation must not spawn install (%v) or enroll (%v)", httpCalled, enrollCalled)
	}

	// Invalid-arg exits under --bootstrap must still clean up HEXOKIT_BOOTSTRAP_TMP.
	bootTmp := filepath.Join(t.TempDir(), "boot")
	if err := os.MkdirAll(bootTmp, 0o755); err != nil {
		t.Fatal(err)
	}
	bootExe := filepath.Join(bootTmp, "hexokit")
	if err := os.WriteFile(bootExe, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HEXOKIT_BOOTSTRAP_TMP", bootTmp)
	bootstrapSelfExeFn = func() (string, error) { return bootExe, nil }
	_, _, err := execHosts(t, "hosts", "link", "ssh://bad", "--bootstrap")
	if exitCode(err) != exitUsage {
		t.Fatalf("err = %v, want exit 2", err)
	}
	if _, statErr := os.Stat(bootTmp); !os.IsNotExist(statErr) {
		t.Errorf("expected HEXOKIT_BOOTSTRAP_TMP %q cleaned on preflight exit 2 (statErr=%v)", bootTmp, statErr)
	}
}

func TestHostsLinkBootstrap_EarlyInstallFailureCancelsEnrollAndDumpsLogTail(t *testing.T) {
	newBootstrapTestHarness(t)

	installSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintln(w, "i=1; while [ $i -le 25 ]; do echo \"install-line-$i\"; i=$((i+1)); done; echo \"fatal: sudo missing\" >&2; exit 1")
	}))
	defer installSrv.Close()

	var enrollCancelled atomic.Bool
	var daemonCalls, linkCalls atomic.Int32
	bootstrapEnrollFn = func(ctx context.Context, opts tailnet.EnrollOptions) (tailnet.Status, error) {
		if opts.OnProgress != nil {
			opts.OnProgress(tailnet.Status{
				State:   tailnet.StateNeedsLogin,
				Enabled: true,
				AuthURL: "https://login.tailscale.com/a/earlyfail",
			})
		}
		<-ctx.Done()
		enrollCancelled.Store(true)
		return tailnet.Status{}, ctx.Err()
	}
	bootstrapDaemonStartFn = func(context.Context, string, string) error {
		daemonCalls.Add(1)
		return nil
	}
	tailscaleOriginFn = func(context.Context) string { return "http://127.0.0.1:1" }
	selfHealthFn = func(context.Context, string) (hosts.HealthInfo, bool) { return hosts.HealthInfo{}, false }
	resolveInstalledXKFn = func() (string, error) {
		linkCalls.Add(1)
		return "/usr/local/bin/xk", nil
	}

	_, stderr, err := execHosts(t, "hosts", "link", "hk-peer.tail1234.ts.net", "--bootstrap", "--install-url", installSrv.URL)
	if err == nil || exitCode(err) != 1 {
		t.Fatalf("err = %v (exit=%d), want exit 1", err, exitCode(err))
	}
	if !enrollCancelled.Load() {
		t.Error("expected early install failure to cancel Enroll immediately")
	}
	if daemonCalls.Load() != 0 || linkCalls.Load() != 0 {
		t.Errorf("daemonCalls=%d linkCalls=%d, want 0", daemonCalls.Load(), linkCalls.Load())
	}
	if !strings.Contains(stderr, "install-line-25") || !strings.Contains(stderr, "fatal: sudo missing") {
		t.Errorf("stderr missing log tail:\n%s", stderr)
	}
	if strings.Contains(stderr, "install-line-1\n") {
		t.Errorf("stderr should only dump last ~20 lines, got:\n%s", stderr)
	}
	logPath := extractSavedLogPath(stderr)
	if logPath == "" {
		t.Fatalf("stderr missing preserved log path:\n%s", stderr)
	}
	t.Cleanup(func() { _ = os.Remove(logPath) })
	if _, statErr := os.Stat(logPath); statErr != nil {
		t.Errorf("preserved log %q not found: %v", logPath, statErr)
	}
}

func TestHostsLinkBootstrap_EnrollFirstStreamsLogHandsOffAndLinksAfterHealth(t *testing.T) {
	h := newBootstrapTestHarness(t)

	// Create a fake installed binary under $HOME/.local/share/shll/bin/xk and
	// a separate bootstrap temp dir containing a fake bootstrap executable.
	bootTmp := filepath.Join(t.TempDir(), "boot")
	if err := os.MkdirAll(bootTmp, 0o755); err != nil {
		t.Fatal(err)
	}
	bootExe := filepath.Join(bootTmp, "hexokit")
	if err := os.WriteFile(bootExe, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HEXOKIT_BOOTSTRAP_TMP", bootTmp)
	bootstrapSelfExeFn = func() (string, error) { return bootExe, nil }

	installedBinDir := filepath.Join(h.homeDir, ".local", "share", "shll", "bin")
	if err := os.MkdirAll(installedBinDir, 0o755); err != nil {
		t.Fatal(err)
	}
	installedXK := filepath.Join(installedBinDir, "xk")
	if err := os.WriteFile(installedXK, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	releaseInstall := make(chan struct{})
	installSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "echo 'installing phase 1'\nwhile [ ! -f %q ]; do sleep 0.02; done\necho 'install complete'\n", filepath.Join(h.homeDir, "release-install"))
	}))
	defer installSrv.Close()

	var (
		daemonRunning  atomic.Bool
		tailscaleReady atomic.Bool
		settingsPosted atomic.Bool
	)
	var gotLinkReq struct {
		PeerURL string `json:"peerUrl"`
		Name    string `json:"name"`
		OneWay  bool   `json:"oneWay"`
	}
	daemonSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/health":
			_ = json.NewEncoder(w).Encode(hosts.HealthInfo{Status: "ok", CanonicalURL: "https://hk-newbox.tail1234.ts.net"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/settings":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if v, ok := body["tailscale.enabled"].(bool); ok && v {
				settingsPosted.Store(true)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		case r.Method == http.MethodGet && r.URL.Path == "/api/tailscale/status":
			h.record("status")
			if !settingsPosted.Load() {
				_ = json.NewEncoder(w).Encode(tailnet.Status{State: tailnet.StateOff, Enabled: false})
				return
			}
			if !tailscaleReady.Load() {
				tailscaleReady.Store(true)
				_ = json.NewEncoder(w).Encode(tailnet.Status{State: tailnet.StateWaitingCert, Enabled: true})
				return
			}
			_ = json.NewEncoder(w).Encode(tailnet.Status{
				State:        tailnet.StateReady,
				Enabled:      true,
				URL:          "https://hk-newbox.tail1234.ts.net",
				CanonicalURL: "https://hk-newbox.tail1234.ts.net",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/hosts/link":
			h.record("link")
			if !daemonRunning.Load() || !tailscaleReady.Load() {
				t.Errorf("POST /api/hosts/link fired before daemonRunning=%v tailscaleReady=%v", daemonRunning.Load(), tailscaleReady.Load())
			}
			_ = json.NewDecoder(r.Body).Decode(&gotLinkReq)
			_ = json.NewEncoder(w).Encode(hostsLinkJSONResult{
				SelfURL:  "https://hk-newbox.tail1234.ts.net",
				SelfName: "newbox",
				PeerURL:  gotLinkReq.PeerURL,
				PeerName: "loom2",
				Mutual:   !gotLinkReq.OneWay,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer daemonSrv.Close()

	tailscaleOriginFn = func(context.Context) string { return daemonSrv.URL }
	selfHealthFn = func(ctx context.Context, origin string) (hosts.HealthInfo, bool) {
		if !daemonRunning.Load() {
			return hosts.HealthInfo{}, false
		}
		return defaultSelfHealth(ctx, origin)
	}
	bootstrapDaemonStartFn = func(ctx context.Context, xkPath, origin string) error {
		h.record("daemon-start:" + xkPath)
		if xkPath != installedXK {
			return fmt.Errorf("expected installed xk %q, got %q", installedXK, xkPath)
		}
		daemonRunning.Store(true)
		return waitForLocalDaemonHealth(ctx, origin)
	}
	bootstrapAutostartFn = func(_ context.Context, xkPath string) error {
		h.record("autostart:" + xkPath)
		if xkPath != installedXK {
			return fmt.Errorf("expected installed xk %q, got %q", installedXK, xkPath)
		}
		return nil
	}

	bootstrapEnrollFn = func(ctx context.Context, opts tailnet.EnrollOptions) (tailnet.Status, error) {
		h.record("enroll")
		if opts.OnProgress != nil {
			opts.OnProgress(tailnet.Status{
				State:   tailnet.StateNeedsLogin,
				Enabled: true,
				AuthURL: "https://login.tailscale.com/a/boot123",
			})
		}
		close(releaseInstall)
		return tailnet.Status{
			State:        tailnet.StateReady,
			Enabled:      true,
			FQDN:         "hk-newbox.tail1234.ts.net",
			URL:          "https://hk-newbox.tail1234.ts.net",
			CanonicalURL: "https://hk-newbox.tail1234.ts.net",
		}, nil
	}

	go func() {
		<-releaseInstall
		time.Sleep(30 * time.Millisecond)
		_ = os.WriteFile(filepath.Join(h.homeDir, "release-install"), []byte("go"), 0o644)
	}()

	stdout, stderr, err := execHosts(t, "hosts", "link", "hk-loom2.tail1234.ts.net", "--bootstrap", "--install-url", installSrv.URL, "--name", "newbox")
	if err != nil {
		t.Fatalf("hosts link --bootstrap err = %v (stderr=%q)", err, stderr)
	}
	if stdout != "https://hk-newbox.tail1234.ts.net\n" {
		t.Errorf("stdout = %q, want bare canonical HTTPS URL", stdout)
	}
	if !strings.Contains(stderr, "https://login.tailscale.com/a/boot123") {
		t.Errorf("stderr missing auth URL:\n%s", stderr)
	}
	if !strings.Contains(stderr, "✓ Tailscale ready (https://hk-newbox.tail1234.ts.net).") {
		t.Errorf("stderr missing Tailscale ready banner:\n%s", stderr)
	}
	if !strings.Contains(stderr, "Finishing HexoKit toolkit install...") || !strings.Contains(stderr, "install complete") {
		t.Errorf("stderr missing live-tailed install output:\n%s", stderr)
	}
	if !settings.Load().TailscaleEnabled {
		t.Error("expected tailscale.enabled: true persisted to config.yaml")
	}
	if _, statErr := os.Stat(bootTmp); !os.IsNotExist(statErr) {
		t.Errorf("HEXOKIT_BOOTSTRAP_TMP %q should have been cleaned up on exit (statErr=%v)", bootTmp, statErr)
	}

	events := h.snapshotEvents()
	wantOrder := []string{"enroll", "daemon-start:" + installedXK, "status", "autostart:" + installedXK, "link"}
	idx := 0
	for _, ev := range events {
		if idx < len(wantOrder) && ev == wantOrder[idx] {
			idx++
		}
	}
	if idx != len(wantOrder) {
		t.Errorf("event order = %v, want subsequence %v", events, wantOrder)
	}
	if gotLinkReq.PeerURL != "https://hk-loom2.tail1234.ts.net" || gotLinkReq.Name != "newbox" {
		t.Errorf("gotLinkReq = %+v", gotLinkReq)
	}
}

func TestHostsLinkBootstrap_InstallFirstWaitsForEnrollAndJSONOutput(t *testing.T) {
	h := newBootstrapTestHarness(t)

	installedBinDir := filepath.Join(h.homeDir, ".local", "share", "shll", "bin")
	if err := os.MkdirAll(installedBinDir, 0o755); err != nil {
		t.Fatal(err)
	}
	installedXK := filepath.Join(installedBinDir, "xk")
	if err := os.WriteFile(installedXK, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	installFinished := make(chan struct{})
	installSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintln(w, "echo 'fast install done'")
	}))
	defer installSrv.Close()

	daemonSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/tailscale/status":
			_ = json.NewEncoder(w).Encode(tailnet.Status{
				State:        tailnet.StateReady,
				Enabled:      true,
				URL:          "https://hk-fast.tail1234.ts.net",
				CanonicalURL: "https://hk-fast.tail1234.ts.net",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/hosts/link":
			_ = json.NewEncoder(w).Encode(hostsLinkJSONResult{
				SelfURL:  "https://hk-fast.tail1234.ts.net",
				SelfName: "fast",
				PeerURL:  "https://hk-loom2.tail1234.ts.net",
				Mutual:   false,
			})
		}
	}))
	defer daemonSrv.Close()

	tailscaleOriginFn = func(context.Context) string { return daemonSrv.URL }
	selfHealthFn = func(context.Context, string) (hosts.HealthInfo, bool) {
		return hosts.HealthInfo{Status: "ok"}, true
	}
	bootstrapAutostartFn = func(context.Context, string) error {
		return errors.New("no systemd")
	}

	bootstrapEnrollFn = func(ctx context.Context, opts tailnet.EnrollOptions) (tailnet.Status, error) {
		// Wait long enough for fast install to complete before Enroll returns.
		select {
		case <-installFinished:
		case <-time.After(100 * time.Millisecond):
		}
		return tailnet.Status{
			State:        tailnet.StateReady,
			Enabled:      true,
			URL:          "https://hk-fast.tail1234.ts.net",
			CanonicalURL: "https://hk-fast.tail1234.ts.net",
		}, nil
	}
	go func() {
		time.Sleep(40 * time.Millisecond)
		close(installFinished)
	}()

	stdout, stderr, err := execHosts(t, "hosts", "link", "hk-loom2.tail1234.ts.net", "--bootstrap", "--install-url", installSrv.URL, "--one-way", "--json")
	if err != nil {
		t.Fatalf("hosts link --bootstrap --json err = %v (stderr=%q)", err, stderr)
	}
	if strings.Contains(stderr, "Finishing HexoKit toolkit install...") {
		t.Errorf("should not print install tail header when install already finished:\n%s", stderr)
	}
	if !strings.Contains(stderr, "Note: could not enable daemon autostart (no systemd)") {
		t.Errorf("expected non-fatal autostart note on stderr:\n%s", stderr)
	}
	assertEnvelopeResult(t, stdout, map[string]any{
		"selfUrl":         "https://hk-fast.tail1234.ts.net",
		"selfName":        "fast",
		"peerUrl":         "https://hk-loom2.tail1234.ts.net",
		"linked":          true,
		"mutual":          false,
		"existingOnPeer":  false,
		"existingLocally": false,
	})
}

func TestHostsLinkBootstrap_ContextCancelKillsInstallerProcessGroup(t *testing.T) {
	newBootstrapTestHarness(t)

	pidFile := filepath.Join(t.TempDir(), "child.pid")
	installSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "sleep 30 &\necho $! > %q\nwait\n", pidFile)
	}))
	defer installSrv.Close()

	var enrollCancelled atomic.Bool
	bootstrapEnrollFn = func(ctx context.Context, opts tailnet.EnrollOptions) (tailnet.Status, error) {
		<-ctx.Done()
		enrollCancelled.Store(true)
		return tailnet.Status{}, ctx.Err()
	}

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if b, err := os.ReadFile(pidFile); err == nil && strings.TrimSpace(string(b)) != "" {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
	}()

	_, _, err := execHostsCtx(t, ctx, "hosts", "link", "hk-loom2.tail1234.ts.net", "--bootstrap", "--install-url", installSrv.URL)
	if err == nil {
		t.Fatal("expected cancellation error")
	}
	if !enrollCancelled.Load() {
		t.Error("expected Enroll to be cancelled")
	}

	rawPID, readErr := os.ReadFile(pidFile)
	if readErr != nil {
		t.Fatalf("read child pid file: %v", readErr)
	}
	pid, convErr := strconv.Atoi(strings.TrimSpace(string(rawPID)))
	if convErr != nil || pid <= 0 {
		t.Fatalf("invalid child pid %q: %v", string(rawPID), convErr)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if killErr := syscall.Kill(pid, 0); errors.Is(killErr, syscall.ESRCH) {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
	t.Fatalf("installer child process %d survived process-group cancellation", pid)
}

func TestHostsLinkBootstrap_QRPromptTTYGating(t *testing.T) {
	runCase := func(t *testing.T, isTTY bool, extraArgs ...string) (string, string) {
		t.Helper()
		h := newBootstrapTestHarness(t)
		installedBinDir := filepath.Join(h.homeDir, ".local", "share", "shll", "bin")
		_ = os.MkdirAll(installedBinDir, 0o755)
		_ = os.WriteFile(filepath.Join(installedBinDir, "xk"), []byte("#!/bin/sh\n"), 0o755)

		isStderrTTYFn = func(io.Writer) bool { return isTTY }

		installSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = fmt.Fprintln(w, "true")
		}))
		defer installSrv.Close()

		daemonSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/tailscale/status":
				_ = json.NewEncoder(w).Encode(tailnet.Status{
					State:        tailnet.StateReady,
					Enabled:      true,
					URL:          "https://hk-qr.tail1234.ts.net",
					CanonicalURL: "https://hk-qr.tail1234.ts.net",
				})
			case "/api/hosts/link":
				_ = json.NewEncoder(w).Encode(hostsLinkJSONResult{
					SelfURL:  "https://hk-qr.tail1234.ts.net",
					SelfName: "qr",
					PeerURL:  "https://hk-loom2.tail1234.ts.net",
					Mutual:   true,
				})
			}
		}))
		defer daemonSrv.Close()

		tailscaleOriginFn = func(context.Context) string { return daemonSrv.URL }
		selfHealthFn = func(context.Context, string) (hosts.HealthInfo, bool) {
			return hosts.HealthInfo{Status: "ok"}, true
		}
		bootstrapAutostartFn = func(context.Context, string) error { return nil }
		bootstrapEnrollFn = func(_ context.Context, opts tailnet.EnrollOptions) (tailnet.Status, error) {
			if opts.OnProgress != nil {
				opts.OnProgress(tailnet.Status{
					State:   tailnet.StateNeedsLogin,
					Enabled: true,
					AuthURL: "https://login.tailscale.com/a/bootqr",
				})
			}
			return tailnet.Status{
				State:        tailnet.StateReady,
				Enabled:      true,
				URL:          "https://hk-qr.tail1234.ts.net",
				CanonicalURL: "https://hk-qr.tail1234.ts.net",
			}, nil
		}

		args := append([]string{"hosts", "link", "hk-loom2.tail1234.ts.net", "--bootstrap", "--install-url", installSrv.URL}, extraArgs...)
		stdout, stderr, err := execHosts(t, args...)
		if err != nil {
			t.Fatalf("err = %v (stderr=%q)", err, stderr)
		}
		return stdout, stderr
	}

	t.Run("TTY renders URL and QR", func(t *testing.T) {
		_, stderr := runCase(t, true)
		if !strings.Contains(stderr, "https://login.tailscale.com/a/bootqr") || !strings.ContainsAny(stderr, "█▀▄") {
			t.Errorf("TTY stderr missing URL or QR:\n%s", stderr)
		}
	})

	t.Run("non-TTY renders URL without QR", func(t *testing.T) {
		_, stderr := runCase(t, false)
		if !strings.Contains(stderr, "https://login.tailscale.com/a/bootqr") {
			t.Errorf("non-TTY stderr missing URL:\n%s", stderr)
		}
		if strings.ContainsAny(stderr, "█▀▄") {
			t.Errorf("non-TTY stderr must not contain QR:\n%s", stderr)
		}
	})

	t.Run("quiet suppresses URL and QR even on TTY", func(t *testing.T) {
		stdout, stderr := runCase(t, true, "--quiet")
		if stdout != "https://hk-qr.tail1234.ts.net\n" {
			t.Errorf("stdout = %q", stdout)
		}
		if stderr != "" {
			t.Errorf("quiet stderr = %q, want empty", stderr)
		}
	})
}

func TestResolveInstalledXK_SkipsBootstrapAndTmpBinary(t *testing.T) {
	h := newBootstrapTestHarness(t)

	bootTmp := filepath.Join(t.TempDir(), "boot")
	_ = os.MkdirAll(bootTmp, 0o755)
	bootExe := filepath.Join(bootTmp, "hexokit")
	_ = os.WriteFile(bootExe, []byte("#!/bin/sh\n"), 0o755)
	t.Setenv("HEXOKIT_BOOTSTRAP_TMP", bootTmp)
	bootstrapSelfExeFn = func() (string, error) { return bootExe, nil }

	// Place a symlink inside ~/.local/share/shll/bin/xk pointing to bootExe (must be rejected),
	// and a real installed binary at ~/.local/bin/xk (must be selected).
	shllBin := filepath.Join(h.homeDir, ".local", "share", "shll", "bin")
	localBin := filepath.Join(h.homeDir, ".local", "bin")
	_ = os.MkdirAll(shllBin, 0o755)
	_ = os.MkdirAll(localBin, 0o755)

	_ = os.Symlink(bootExe, filepath.Join(shllBin, "xk"))
	realXK := filepath.Join(localBin, "xk")
	_ = os.WriteFile(realXK, []byte("#!/bin/sh\n"), 0o755)

	bootstrapLookPathFn = func(string) (string, error) { return "", errors.New("not in PATH") }

	got, err := defaultResolveInstalledXK()
	if err != nil {
		t.Fatalf("defaultResolveInstalledXK() error = %v", err)
	}
	if got != realXK {
		t.Errorf("resolved = %q, want %q", got, realXK)
	}

	// Also reject a separate binary inside HEXOKIT_BOOTSTRAP_TMP even if on PATH.
	bootstrapSystemBinDirs = nil
	otherInTmp := filepath.Join(bootTmp, "xk")
	_ = os.WriteFile(otherInTmp, []byte("#!/bin/sh\n"), 0o755)
	_ = os.Remove(realXK)
	bootstrapLookPathFn = func(name string) (string, error) {
		if name == "xk" {
			return otherInTmp, nil
		}
		return "", errors.New("missing")
	}
	if _, err := defaultResolveInstalledXK(); err == nil {
		t.Fatal("expected error when only candidate is inside HEXOKIT_BOOTSTRAP_TMP")
	}
}

func TestCleanupBootstrapTmp_SafetyGuards(t *testing.T) {
	origSelfExe := bootstrapSelfExeFn
	t.Cleanup(func() { bootstrapSelfExeFn = origSelfExe })

	t.Run("removes dir when absolute and contains running exe", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "boot")
		_ = os.MkdirAll(dir, 0o755)
		exe := filepath.Join(dir, "hexokit")
		_ = os.WriteFile(exe, []byte("x"), 0o755)
		bootstrapSelfExeFn = func() (string, error) { return exe, nil }
		t.Setenv("HEXOKIT_BOOTSTRAP_TMP", dir)

		cleanupBootstrapTmp()
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("expected %q removed, stat err = %v", dir, err)
		}
	})

	t.Run("refuses when running exe is outside dir", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "unrelated")
		_ = os.MkdirAll(dir, 0o755)
		outside := filepath.Join(t.TempDir(), "real-hexokit")
		_ = os.WriteFile(outside, []byte("x"), 0o755)
		bootstrapSelfExeFn = func() (string, error) { return outside, nil }
		t.Setenv("HEXOKIT_BOOTSTRAP_TMP", dir)

		cleanupBootstrapTmp()
		if _, err := os.Stat(dir); err != nil {
			t.Errorf("unrelated dir %q must not be removed (err=%v)", dir, err)
		}
	})

	t.Run("refuses relative path", func(t *testing.T) {
		bootstrapSelfExeFn = func() (string, error) { return "/tmp/hexokit", nil }
		t.Setenv("HEXOKIT_BOOTSTRAP_TMP", "relative/dir")
		cleanupBootstrapTmp()
	})
}

func TestHostsLinkBootstrap_PostEnrollFailuresSkipPeerLink(t *testing.T) {
	t.Run("late install failure preserves log and skips daemon/link", func(t *testing.T) {
		h := newBootstrapTestHarness(t)
		gate := filepath.Join(h.homeDir, "fail-now")
		installSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = fmt.Fprintf(w, "while [ ! -f %q ]; do sleep 0.02; done\necho 'late failure' >&2\nexit 1\n", gate)
		}))
		defer installSrv.Close()

		var daemonCalls, linkCalls atomic.Int32
		daemonSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			linkCalls.Add(1)
			http.Error(w, "must not link", http.StatusInternalServerError)
		}))
		defer daemonSrv.Close()

		tailscaleOriginFn = func(context.Context) string { return daemonSrv.URL }
		selfHealthFn = func(context.Context, string) (hosts.HealthInfo, bool) { return hosts.HealthInfo{}, false }
		bootstrapDaemonStartFn = func(context.Context, string, string) error {
			daemonCalls.Add(1)
			return nil
		}
		bootstrapEnrollFn = func(context.Context, tailnet.EnrollOptions) (tailnet.Status, error) {
			go func() {
				time.Sleep(30 * time.Millisecond)
				_ = os.WriteFile(gate, []byte("go"), 0o644)
			}()
			return tailnet.Status{
				State:        tailnet.StateReady,
				Enabled:      true,
				URL:          "https://hk-late.tail1234.ts.net",
				CanonicalURL: "https://hk-late.tail1234.ts.net",
			}, nil
		}

		_, stderr, err := execHosts(t, "hosts", "link", "hk-loom2.tail1234.ts.net", "--bootstrap", "--install-url", installSrv.URL, "--quiet")
		if err == nil {
			t.Fatal("expected error on late install failure")
		}
		if daemonCalls.Load() != 0 || linkCalls.Load() != 0 {
			t.Errorf("daemonCalls=%d linkCalls=%d, want 0", daemonCalls.Load(), linkCalls.Load())
		}
		logPath := extractSavedLogPath(stderr)
		if logPath == "" {
			t.Fatalf("stderr missing preserved log path under --quiet:\n%s", stderr)
		}
		t.Cleanup(func() { _ = os.Remove(logPath) })
		if !strings.Contains(stderr, "late failure") {
			t.Errorf("stderr missing failure log tail:\n%s", stderr)
		}
	})

	t.Run("missing installed xk skips daemon start and link", func(t *testing.T) {
		newBootstrapTestHarness(t)
		installSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = fmt.Fprintln(w, "true")
		}))
		defer installSrv.Close()

		var linkCalls atomic.Int32
		daemonSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			linkCalls.Add(1)
		}))
		defer daemonSrv.Close()

		tailscaleOriginFn = func(context.Context) string { return daemonSrv.URL }
		resolveInstalledXKFn = func() (string, error) { return "", errors.New("not installed") }
		bootstrapEnrollFn = func(context.Context, tailnet.EnrollOptions) (tailnet.Status, error) {
			return tailnet.Status{State: tailnet.StateReady, Enabled: true, URL: "https://hk-x.tail1234.ts.net", CanonicalURL: "https://hk-x.tail1234.ts.net"}, nil
		}

		if _, _, err := execHosts(t, "hosts", "link", "hk-loom2.tail1234.ts.net", "--bootstrap", "--install-url", installSrv.URL); err == nil {
			t.Fatal("expected error when installed xk missing")
		}
		if linkCalls.Load() != 0 {
			t.Errorf("linkCalls = %d, want 0", linkCalls.Load())
		}
	})

	t.Run("daemon health failure skips peer link", func(t *testing.T) {
		newBootstrapTestHarness(t)
		installSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = fmt.Fprintln(w, "true")
		}))
		defer installSrv.Close()

		var linkCalls atomic.Int32
		daemonSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			linkCalls.Add(1)
		}))
		defer daemonSrv.Close()

		tailscaleOriginFn = func(context.Context) string { return daemonSrv.URL }
		selfHealthFn = func(context.Context, string) (hosts.HealthInfo, bool) { return hosts.HealthInfo{}, false }
		resolveInstalledXKFn = func() (string, error) { return "/tmp/fake-xk", nil }
		bootstrapDaemonStartFn = func(context.Context, string, string) error { return errors.New("daemon failed to respond") }
		bootstrapEnrollFn = func(context.Context, tailnet.EnrollOptions) (tailnet.Status, error) {
			return tailnet.Status{State: tailnet.StateReady, Enabled: true, URL: "https://hk-x.tail1234.ts.net", CanonicalURL: "https://hk-x.tail1234.ts.net"}, nil
		}

		if _, _, err := execHosts(t, "hosts", "link", "hk-loom2.tail1234.ts.net", "--bootstrap", "--install-url", installSrv.URL); err == nil {
			t.Fatal("expected error when daemon start fails")
		}
		if linkCalls.Load() != 0 {
			t.Errorf("linkCalls = %d, want 0", linkCalls.Load())
		}
	})
}

func TestHostsLinkBootstrap_NoAccessFallbackCompletesCleanly(t *testing.T) {
	newBootstrapTestHarness(t)
	installSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintln(w, "true")
	}))
	defer installSrv.Close()

	daemonSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/tailscale/status":
			_ = json.NewEncoder(w).Encode(tailnet.Status{
				State:        tailnet.StateReady,
				Enabled:      true,
				URL:          "https://hk-dev-ws-05.tail1234.ts.net",
				CanonicalURL: "https://hk-dev-ws-05.tail1234.ts.net",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/hosts/link":
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"error":           "could not reach https://hk-macbook-pro.tail1234.ts.net/api/hosts/add (context deadline exceeded)",
				"code":            string(hosts.LinkFailurePeerUnreachable),
				"selfUrl":         "https://hk-dev-ws-05.tail1234.ts.net",
				"peerUrl":         "https://hk-macbook-pro.tail1234.ts.net",
				"fallbackCommand": "xk hosts add https://hk-dev-ws-05.tail1234.ts.net",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer daemonSrv.Close()

	var autostartCalled atomic.Int32
	tailscaleOriginFn = func(context.Context) string { return daemonSrv.URL }
	selfHealthFn = func(context.Context, string) (hosts.HealthInfo, bool) { return hosts.HealthInfo{}, false }
	resolveInstalledXKFn = func() (string, error) { return "/tmp/fake-xk", nil }
	bootstrapDaemonStartFn = func(context.Context, string, string) error { return nil }
	bootstrapAutostartFn = func(context.Context, string) error {
		autostartCalled.Add(1)
		return nil
	}
	bootstrapEnrollFn = func(context.Context, tailnet.EnrollOptions) (tailnet.Status, error) {
		return tailnet.Status{
			State:        tailnet.StateReady,
			Enabled:      true,
			URL:          "https://hk-dev-ws-05.tail1234.ts.net",
			CanonicalURL: "https://hk-dev-ws-05.tail1234.ts.net",
		}, nil
	}

	stdout, stderr, err := execHosts(t, "hosts", "link", "hk-macbook-pro.tail1234.ts.net", "--bootstrap", "--install-url", installSrv.URL)
	if err != nil {
		t.Fatalf("bootstrap link expected exit 0 on peer_unreachable, got err=%v stderr=%q", err, stderr)
	}
	if autostartCalled.Load() != 1 {
		t.Errorf("autostartCalled = %d, want 1", autostartCalled.Load())
	}
	if stdout != "https://hk-dev-ws-05.tail1234.ts.net\n" {
		t.Errorf("stdout = %q, want bare selfUrl", stdout)
	}
	for _, want := range []string{
		"✓ HexoKit is ready on this host (https://hk-dev-ws-05.tail1234.ts.net).",
		"no access",
		"xk hosts add https://hk-dev-ws-05.tail1234.ts.net",
	} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr missing %q:\n%s", want, stderr)
		}
	}
}
