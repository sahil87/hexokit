package hosts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func stubRunCmd(t *testing.T, fn func(name string, args []string) execResult) *[][]string {
	t.Helper()
	var calls [][]string
	orig := runCmdFn
	runCmdFn = func(_ context.Context, name string, args ...string) execResult {
		calls = append(calls, append([]string{name}, args...))
		return fn(name, args)
	}
	t.Cleanup(func() { runCmdFn = orig })
	return &calls
}

func stubRunCmdStream(t *testing.T, fn func(onStderrLine func(string), name string, args []string) execResult) *[][]string {
	t.Helper()
	var calls [][]string
	orig := runCmdStreamFn
	runCmdStreamFn = func(_ context.Context, onStderrLine func(string), name string, args ...string) execResult {
		calls = append(calls, append([]string{name}, args...))
		return fn(onStderrLine, name, args)
	}
	t.Cleanup(func() { runCmdStreamFn = orig })
	return &calls
}

func stubNoSubprocess(t *testing.T) {
	t.Helper()
	origRun, origStream := runCmdFn, runCmdStreamFn
	runCmdFn = func(_ context.Context, name string, args ...string) execResult {
		t.Errorf("subprocess %q %v ran — invalid input must be rejected first", name, args)
		return execResult{}
	}
	runCmdStreamFn = func(_ context.Context, _ func(string), name string, args ...string) execResult {
		t.Errorf("streaming subprocess %q %v ran — invalid input must be rejected first", name, args)
		return execResult{}
	}
	t.Cleanup(func() {
		runCmdFn, runCmdStreamFn = origRun, origStream
	})
}

type sshScript struct {
	responses    map[string]execResult
	streamStderr map[string][]string
	ran          []string
}

func stubSSH(t *testing.T, s *sshScript) {
	t.Helper()
	orig := runCmdFn
	origStream := runCmdStreamFn
	dispatch := func(onStderrLine func(string), name string, args ...string) execResult {
		if name != "ssh" {
			t.Fatalf("unexpected subprocess %q %v", name, args)
		}
		if len(args) < 6 || args[4] != "--" {
			t.Fatalf("ssh argv missing `--` separator before target: %v", args)
		}
		remoteCmd := args[len(args)-1]
		s.ran = append(s.ran, remoteCmd)
		if onStderrLine != nil {
			for _, line := range s.streamStderr[remoteCmd] {
				onStderrLine(line)
			}
		}
		if res, ok := s.responses[remoteCmd]; ok {
			return res
		}
		t.Fatalf("unscripted remote command %q", remoteCmd)
		return execResult{}
	}
	runCmdFn = func(_ context.Context, name string, args ...string) execResult {
		return dispatch(nil, name, args...)
	}
	runCmdStreamFn = func(_ context.Context, onStderrLine func(string), name string, args ...string) execResult {
		return dispatch(onStderrLine, name, args...)
	}
	t.Cleanup(func() {
		runCmdFn = orig
		runCmdStreamFn = origStream
	})
}

func tailnetStubClient(t *testing.T, srv *httptest.Server, expectedHost string) *http.Client {
	t.Helper()
	parsed, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	base := srv.Client()
	return &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if req.URL.Hostname() != expectedHost {
				return nil, fmt.Errorf("unexpected host %q", req.URL.Hostname())
			}
			cloned := req.Clone(req.Context())
			cloned.URL.Scheme = parsed.Scheme
			cloned.URL.Host = parsed.Host
			return base.Transport.RoundTrip(cloned)
		}),
	}
}

func okVersion(v string) execResult {
	return execResult{stdout: "run-kit version v" + v + "\n"}
}

func TestDefaultNameFromTarget(t *testing.T) {
	tests := []struct {
		target string
		want   string
	}{
		{"buildbox", "buildbox"},
		{"sahil@buildbox", "buildbox"},
		{"sahil@build.example.com", "build-example-com"},
		{"a@b@c-host", "c-host"},
		{"10.0.0.7", "10-0-0-7"},
	}
	for _, tt := range tests {
		got, err := DefaultNameFromTarget(tt.target)
		if err != nil {
			t.Errorf("DefaultNameFromTarget(%q) error = %v", tt.target, err)
			continue
		}
		if got != tt.want {
			t.Errorf("DefaultNameFromTarget(%q) = %q, want %q", tt.target, got, tt.want)
		}
	}

	if _, err := DefaultNameFromTarget("sahil@"); err == nil || !strings.Contains(err.Error(), "--name") {
		t.Errorf("DefaultNameFromTarget(\"sahil@\") error = %v, want --name hint", err)
	}
}

func TestSSHExec_ArgvShapeWithEndOfOptionsMarker(t *testing.T) {
	calls := stubRunCmd(t, func(string, []string) execResult { return execResult{} })

	sshExec(context.Background(), "sahil@buildbox", remoteVersionCmd, time.Second)

	if len(*calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(*calls))
	}
	got := (*calls)[0]
	want := []string{"ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", "--", "sahil@buildbox", remoteVersionCmd}
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("argv = %q, want %q", got, want)
	}
}

func TestSSHExecStream_ArgvShapeAndLineDelivery(t *testing.T) {
	calls := stubRunCmdStream(t, func(onStderrLine func(string), _ string, _ []string) execResult {
		onStderrLine("Sign in to Tailscale:")
		onStderrLine("https://login.tailscale.com/a/123")
		return execResult{stdout: "https://hk-box.tail1234.ts.net\n"}
	})

	var streamed []string
	res := sshExecStream(context.Background(), "sahil@buildbox", remoteTailscaleOnCmd, time.Second, func(line string) {
		streamed = append(streamed, line)
	})

	if len(*calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(*calls))
	}
	got := (*calls)[0]
	want := []string{"ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", "--", "sahil@buildbox", remoteTailscaleOnCmd}
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("argv = %q, want %q", got, want)
	}
	if len(streamed) != 2 || streamed[0] != "Sign in to Tailscale:" || streamed[1] != "https://login.tailscale.com/a/123" {
		t.Errorf("streamed = %v", streamed)
	}
	if strings.TrimSpace(res.stdout) != "https://hk-box.tail1234.ts.net" {
		t.Errorf("stdout = %q", res.stdout)
	}
}

func TestRunCmdStreamImpl_StreamsStderrAndCapturesStdout(t *testing.T) {
	if os.Getenv("RK_HOSTS_SSH_STREAM_HELPER") == "1" {
		fmt.Fprintln(os.Stderr, "  first line  ")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "   ")
		fmt.Fprintln(os.Stderr, "second line")
		fmt.Fprintln(os.Stdout, "https://hk-box.tail1234.ts.net")
		os.Exit(0)
	}
	t.Setenv("RK_HOSTS_SSH_STREAM_HELPER", "1")
	var lines []string
	res := runCmdStreamImpl(context.Background(), func(line string) {
		lines = append(lines, line)
	}, os.Args[0], "-test.run=^TestRunCmdStreamImpl_StreamsStderrAndCapturesStdout$")
	if res.err != nil || res.exitCode != 0 {
		t.Fatalf("runCmdStreamImpl err=%v exitCode=%d stderr=%q", res.err, res.exitCode, res.stderr)
	}
	if len(lines) != 2 || lines[0] != "first line" || lines[1] != "second line" {
		t.Errorf("lines = %v, want [first line, second line]", lines)
	}
	if strings.TrimSpace(res.stdout) != "https://hk-box.tail1234.ts.net" {
		t.Errorf("stdout = %q", res.stdout)
	}
}

func TestRemoteCommandsAreFixedLiteralsWithPathPrefix(t *testing.T) {
	for _, cmd := range []string{remoteVersionCmd, remoteDaemonStartCmd, remoteWhoamiJSONCmd, remoteTailscaleOnCmd} {
		if !strings.HasPrefix(cmd, remotePathPrefix+" rk ") {
			t.Errorf("remote command %q missing PATH-prefixed rk shape", cmd)
		}
	}
	if remoteInstallCmd != "curl -fsSL https://hexokit.com/install | sh -s -- hexokit" {
		t.Errorf("install command = %q", remoteInstallCmd)
	}
	if sshProbeTimeout != 20*time.Second || sshInstallTimeout != 5*time.Minute || sshDaemonStartTimeout != 60*time.Second || sshTailscaleOnTimeout != 5*time.Minute+30*time.Second {
		t.Errorf("unexpected step timeouts")
	}
}

func TestVersionOlder(t *testing.T) {
	if !VersionOlder("3.1.0", "3.2.0") {
		t.Error("3.1.0 vs 3.2.0 should be older")
	}
	if VersionOlder("3.2.0", "3.2.0") {
		t.Error("equal versions must not be older")
	}
	if VersionOlder("3.3.0", "3.2.0") {
		t.Error("newer remote must never be treated as older (no downgrade)")
	}
	if VersionOlder("3.1.0", "dev") {
		t.Error("dev local build must skip version skew")
	}
	if !VersionOlder("v3.1.0", "v3.2.0") {
		t.Error("v-prefixed versions should compare")
	}
}

func TestBootstrap_HostileTargetAndInvalidNameRejectedBeforeSubprocess(t *testing.T) {
	stubNoSubprocess(t)
	for _, target := range []string{"", "   ", "-oProxyCommand=id", "user@host with space", `user@"evil"`} {
		if _, err := Bootstrap(t.Context(), target, "3.2.0", BootstrapOptions{}, nil); err == nil {
			t.Errorf("Bootstrap(%q) = nil error, want validation failure", target)
		}
	}
	if _, err := Bootstrap(t.Context(), "user@box", "3.2.0", BootstrapOptions{Name: "-bad"}, nil); err == nil {
		t.Error("Bootstrap with invalid --name = nil error, want failure")
	}
}

func TestBootstrap_ColdInstallAndStreamingTailscaleOn(t *testing.T) {
	tmpDir := t.TempDir()
	hostsPath := filepath.Join(tmpDir, FileName)
	canonical := "https://hk-freshbox.tail1234.ts.net"

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":       "ok",
			"hostname":     "freshbox.local",
			"instanceName": "Fresh Box",
			"canonicalUrl": canonical,
		})
	}))
	defer srv.Close()

	missing := execResult{exitCode: 127, stderr: "sh: rk: command not found", err: errors.New("exit status 127")}
	ssh := &sshScript{
		responses: map[string]execResult{
			remoteVersionCmd:     missing,
			remoteInstallCmd:     {stdout: "installed"},
			remoteDaemonStartCmd: {},
			remoteWhoamiJSONCmd:  {stdout: `{"ok":true,"result":{"transport":"local-only","daemonRunning":true}}`},
			remoteTailscaleOnCmd: {stdout: canonical + "\n"},
		},
		streamStderr: map[string][]string{
			remoteTailscaleOnCmd: {
				"Sign in to Tailscale:",
				"https://login.tailscale.com/a/deadbeef",
				"Waiting for HTTPS certificate...",
			},
		},
	}
	stubSSH(t, ssh)
	probes := 0
	inner := runCmdFn
	runCmdFn = func(ctx context.Context, name string, args ...string) execResult {
		if args[len(args)-1] == remoteVersionCmd {
			probes++
			if probes > 1 {
				ssh.responses[remoteVersionCmd] = okVersion("3.25.0")
			}
		}
		return inner(ctx, name, args...)
	}

	var progress []string
	res, err := Bootstrap(t.Context(), "user@freshbox", "3.25.0", BootstrapOptions{
		HostsPath:  hostsPath,
		HTTPClient: tailnetStubClient(t, srv, "hk-freshbox.tail1234.ts.net"),
	}, func(f string, a ...any) {
		progress = append(progress, fmt.Sprintf(f, a...))
	})
	if err != nil {
		t.Fatalf("Bootstrap error = %v", err)
	}
	if !res.Installed || res.Updated || !res.Probed || res.Existing {
		t.Errorf("flags = %+v, want Installed=true, Probed=true, Updated=false, Existing=false", res)
	}
	if res.Name != "fresh-box" || res.URL != canonical || res.CanonicalURL != canonical || res.Transport != TransportTailnet || res.RemoteVersion != "3.25.0" || res.Warning != "" {
		t.Errorf("res = %+v", res)
	}
	joined := strings.Join(progress, "\n")
	if !strings.Contains(joined, "installing HexoKit") || !strings.Contains(joined, "https://login.tailscale.com/a/deadbeef") {
		t.Errorf("progress missing install or login URL: %v", progress)
	}

	hf, err := Load(hostsPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(hf.Hosts) != 1 || hf.Hosts[0].Name != "fresh-box" || hf.Hosts[0].URL != canonical || hf.Hosts[0].CanonicalURL != canonical {
		t.Errorf("hosts.yaml = %+v", hf.Hosts)
	}
}

func TestBootstrap_VersionSkewUpgradeNeverDowngradesAndSkipsDev(t *testing.T) {
	canonical := "https://hk-box.tail1234.ts.net"
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":       "ok",
			"hostname":     "box",
			"canonicalUrl": canonical,
		})
	}))
	defer srv.Close()

	run := func(remoteV, localV string) (BootstrapResult, []string, error) {
		hostsPath := filepath.Join(t.TempDir(), FileName)
		ssh := &sshScript{responses: map[string]execResult{
			remoteVersionCmd:     okVersion(remoteV),
			remoteInstallCmd:     {stdout: "updated"},
			remoteDaemonStartCmd: {stderr: "Error: daemon already running", exitCode: 1, err: errors.New("exit status 1")},
			remoteWhoamiJSONCmd:  {stdout: fmt.Sprintf(`{"ok":true,"result":{"canonicalUrl":%q,"hostname":"box","transport":"tsnet","daemonRunning":true}}`, canonical)},
		}}
		stubSSH(t, ssh)
		res, err := Bootstrap(t.Context(), "sahil@box", localV, BootstrapOptions{
			HostsPath:  hostsPath,
			HTTPClient: tailnetStubClient(t, srv, "hk-box.tail1234.ts.net"),
		}, nil)
		return res, ssh.ran, err
	}

	res, _, err := run("3.1.0", "3.2.0")
	if err != nil || !res.Updated {
		t.Fatalf("older remote: res=%+v err=%v, want Updated=true", res, err)
	}

	res, ran, err := run("3.3.0", "3.2.0")
	if err != nil || res.Updated {
		t.Fatalf("newer remote: res=%+v err=%v, want Updated=false", res, err)
	}
	for _, cmd := range ran {
		if cmd == remoteInstallCmd {
			t.Error("installer must never run to downgrade a newer remote")
		}
	}

	res, _, err = run("3.1.0", "dev")
	if err != nil || res.Updated {
		t.Fatalf("dev local: res=%+v err=%v, want Updated=false", res, err)
	}
}

func TestBootstrap_WhoamiReuseIdempotenceAndConflict(t *testing.T) {
	hostsPath := filepath.Join(t.TempDir(), FileName)
	canonical := "https://hk-loom2.tail1234.ts.net"

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":       "ok",
			"hostname":     "loom2",
			"instanceName": "Loom 2",
			"canonicalUrl": canonical,
		})
	}))
	defer srv.Close()

	ssh := &sshScript{responses: map[string]execResult{
		remoteVersionCmd:     okVersion("3.25.0"),
		remoteDaemonStartCmd: {},
		remoteWhoamiJSONCmd:  {stdout: fmt.Sprintf(`{"ok":true,"result":{"canonicalUrl":%q,"name":"Loom 2","hostname":"loom2","transport":"tsnet","daemonRunning":true}}`, canonical)},
	}}
	stubSSH(t, ssh)

	opts := BootstrapOptions{
		HostsPath:  hostsPath,
		HTTPClient: tailnetStubClient(t, srv, "hk-loom2.tail1234.ts.net"),
	}

	// First run registers.
	res1, err := Bootstrap(t.Context(), "sahil@loom2", "3.25.0", opts, nil)
	if err != nil {
		t.Fatalf("first Bootstrap error = %v", err)
	}
	if res1.Existing || res1.Name != "loom-2" {
		t.Errorf("first res = %+v", res1)
	}
	for _, cmd := range ssh.ran {
		if cmd == remoteTailscaleOnCmd {
			t.Error("rk tailscale on must not run when whoami already returned HTTPS canonicalUrl")
		}
	}

	// Second run is idempotent and marks Existing=true.
	res2, err := Bootstrap(t.Context(), "sahil@loom2", "3.25.0", opts, nil)
	if err != nil {
		t.Fatalf("second Bootstrap error = %v", err)
	}
	if !res2.Existing || res2.Name != "loom-2" {
		t.Errorf("second res = %+v, want Existing=true", res2)
	}

	// Explicit conflicting --name returns an error without clobbering hosts.yaml.
	optsConflict := opts
	optsConflict.Name = "different-name"
	if _, err := Bootstrap(t.Context(), "sahil@loom2", "3.25.0", optsConflict, nil); err == nil || !strings.Contains(err.Error(), "already registered") {
		t.Errorf("conflicting --name err = %v, want already registered error", err)
	}

	// Derived name collision with a different URL fails cleanly.
	canonicalOther := "https://hk-loom2-other.tail1234.ts.net"
	srvOther := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":       "ok",
			"hostname":     "loom2",
			"instanceName": "Loom 2",
			"canonicalUrl": canonicalOther,
		})
	}))
	defer srvOther.Close()
	ssh.responses[remoteWhoamiJSONCmd] = execResult{stdout: fmt.Sprintf(`{"ok":true,"result":{"canonicalUrl":%q,"name":"Loom 2","hostname":"loom2","transport":"tsnet","daemonRunning":true}}`, canonicalOther)}

	if _, err := Bootstrap(t.Context(), "sahil@loom2-other", "3.25.0", BootstrapOptions{
		HostsPath:  hostsPath,
		HTTPClient: tailnetStubClient(t, srvOther, "hk-loom2-other.tail1234.ts.net"),
	}, nil); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("derived name collision err = %v, want already exists error", err)
	}

	hf, err := Load(hostsPath)
	if err != nil || len(hf.Hosts) != 1 || hf.Hosts[0].URL != canonical {
		t.Errorf("hosts.yaml modified unexpectedly: %+v, err=%v", hf.Hosts, err)
	}
}

func TestBootstrap_ExplicitNameOverridesHealthAndWhoami(t *testing.T) {
	hostsPath := filepath.Join(t.TempDir(), FileName)
	canonical := "https://hk-box.tail1234.ts.net"
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":       "ok",
			"hostname":     "box",
			"instanceName": "Health Name",
			"canonicalUrl": canonical,
		})
	}))
	defer srv.Close()

	ssh := &sshScript{responses: map[string]execResult{
		remoteVersionCmd:     okVersion("3.25.0"),
		remoteDaemonStartCmd: {},
		remoteWhoamiJSONCmd:  {stdout: fmt.Sprintf(`{"ok":true,"result":{"canonicalUrl":%q,"name":"Whoami Name","hostname":"box","transport":"tsnet"}}`, canonical)},
	}}
	stubSSH(t, ssh)

	res, err := Bootstrap(t.Context(), "sahil@box", "3.25.0", BootstrapOptions{
		Name:       "my-custom-name",
		HostsPath:  hostsPath,
		HTTPClient: tailnetStubClient(t, srv, "hk-box.tail1234.ts.net"),
	}, nil)
	if err != nil {
		t.Fatalf("Bootstrap error = %v", err)
	}
	if res.Name != "my-custom-name" {
		t.Errorf("Name = %q, want my-custom-name", res.Name)
	}
}

func TestBootstrap_UnreachablePeerRegistersWithWarning(t *testing.T) {
	hostsPath := filepath.Join(t.TempDir(), FileName)
	canonical := "https://hk-headless.tail1234.ts.net"

	unreachableClient := &http.Client{
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("no tailnet route")
		}),
	}
	ssh := &sshScript{responses: map[string]execResult{
		remoteVersionCmd:     okVersion("3.25.0"),
		remoteDaemonStartCmd: {},
		remoteWhoamiJSONCmd:  {stdout: `{"ok":true,"result":{"transport":"local-only","daemonRunning":true}}`},
		remoteTailscaleOnCmd: {stdout: canonical + "\n"},
	}}
	stubSSH(t, ssh)

	var progress []string
	res, err := Bootstrap(t.Context(), "ubuntu@headless", "3.25.0", BootstrapOptions{
		HostsPath:  hostsPath,
		HTTPClient: unreachableClient,
	}, func(f string, a ...any) {
		progress = append(progress, fmt.Sprintf(f, a...))
	})
	if err != nil {
		t.Fatalf("Bootstrap error = %v", err)
	}
	if res.Probed || res.Warning == "" || !strings.Contains(res.Warning, "could not verify direct reachability") {
		t.Errorf("res = %+v, want Probed=false and reachability warning", res)
	}
	if res.Name != "headless" || res.URL != canonical {
		t.Errorf("res = %+v", res)
	}
	hf, err := Load(hostsPath)
	if err != nil || len(hf.Hosts) != 1 || hf.Hosts[0].URL != canonical {
		t.Errorf("hosts.yaml = %+v, err=%v", hf.Hosts, err)
	}
}

func TestBootstrap_SelfDedupeRefuses(t *testing.T) {
	hostsPath := filepath.Join(t.TempDir(), FileName)
	canonical := "https://hk-self.tail1234.ts.net"
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":       "ok",
			"hostname":     "self",
			"canonicalUrl": canonical,
		})
	}))
	defer srv.Close()

	ssh := &sshScript{responses: map[string]execResult{
		remoteVersionCmd:     okVersion("3.25.0"),
		remoteDaemonStartCmd: {},
		remoteWhoamiJSONCmd:  {stdout: fmt.Sprintf(`{"ok":true,"result":{"canonicalUrl":%q,"transport":"tsnet"}}`, canonical)},
	}}
	stubSSH(t, ssh)

	_, err := Bootstrap(t.Context(), "sahil@self", "3.25.0", BootstrapOptions{
		HostsPath:        hostsPath,
		HTTPClient:       tailnetStubClient(t, srv, "hk-self.tail1234.ts.net"),
		SelfCanonicalURL: canonical,
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "refusing to register this host") {
		t.Fatalf("err = %v, want self-dedupe refusal", err)
	}
	if _, statErr := os.Stat(hostsPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("hosts.yaml must not be created on self-dedupe refusal")
	}
}

func TestBootstrap_TailscaleFailureOrMissingURLDoesNotFallbackOrMutateHosts(t *testing.T) {
	t.Run("tailscale on fails", func(t *testing.T) {
		hostsPath := filepath.Join(t.TempDir(), FileName)
		ssh := &sshScript{responses: map[string]execResult{
			remoteVersionCmd:     okVersion("3.25.0"),
			remoteDaemonStartCmd: {},
			remoteWhoamiJSONCmd:  {stdout: `{"ok":true,"result":{"transport":"local-only"}}`},
			remoteTailscaleOnCmd: {exitCode: 1, stderr: "tailscale login timed out", err: errors.New("exit status 1")},
		}}
		stubSSH(t, ssh)

		_, err := Bootstrap(t.Context(), "sahil@box", "3.25.0", BootstrapOptions{HostsPath: hostsPath}, nil)
		if err == nil || !strings.Contains(err.Error(), "enabling built-in Tailscale") {
			t.Fatalf("err = %v, want actionable tailscale failure", err)
		}
		if _, statErr := os.Stat(hostsPath); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("hosts.yaml must not be created on failure")
		}
	})

	t.Run("tailscale on emits no HTTPS URL and fallback whoami empty", func(t *testing.T) {
		hostsPath := filepath.Join(t.TempDir(), FileName)
		ssh := &sshScript{responses: map[string]execResult{
			remoteVersionCmd:     okVersion("3.25.0"),
			remoteDaemonStartCmd: {},
			remoteWhoamiJSONCmd:  {stdout: `{"ok":true,"result":{"transport":"local-only"}}`},
			remoteTailscaleOnCmd: {stdout: "http://127.0.0.1:6123\n"},
		}}
		stubSSH(t, ssh)

		_, err := Bootstrap(t.Context(), "sahil@box", "3.25.0", BootstrapOptions{HostsPath: hostsPath}, nil)
		if err == nil || !strings.Contains(err.Error(), "did not produce a canonical HTTPS URL") {
			t.Fatalf("err = %v, want missing HTTPS URL error", err)
		}
		if _, statErr := os.Stat(hostsPath); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("hosts.yaml must not be created when no HTTPS URL is produced")
		}
	})

	t.Run("tailscale on stdout empty falls back once to whoami", func(t *testing.T) {
		hostsPath := filepath.Join(t.TempDir(), FileName)
		canonical := "https://hk-box.tail1234.ts.net"
		ssh := &sshScript{responses: map[string]execResult{
			remoteVersionCmd:     okVersion("3.25.0"),
			remoteDaemonStartCmd: {},
			remoteTailscaleOnCmd: {stdout: ""},
		}}
		stubSSH(t, ssh)
		whoamiCalls := 0
		inner := runCmdFn
		runCmdFn = func(ctx context.Context, name string, args ...string) execResult {
			if args[len(args)-1] == remoteWhoamiJSONCmd {
				whoamiCalls++
				if whoamiCalls == 1 {
					return execResult{stdout: `{"ok":true,"result":{"transport":"local-only"}}`}
				}
				return execResult{stdout: fmt.Sprintf(`{"ok":true,"result":{"canonicalUrl":%q,"hostname":"box","transport":"tsnet"}}`, canonical)}
			}
			return inner(ctx, name, args...)
		}

		res, err := Bootstrap(t.Context(), "sahil@box", "3.25.0", BootstrapOptions{
			HostsPath:  hostsPath,
			HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, errors.New("offline") })},
		}, nil)
		if err != nil {
			t.Fatalf("Bootstrap error = %v", err)
		}
		if res.URL != canonical || whoamiCalls != 2 {
			t.Errorf("res=%+v whoamiCalls=%d", res, whoamiCalls)
		}
	})

	t.Run("ssh auth failure surfaces interactive ssh hint", func(t *testing.T) {
		hostsPath := filepath.Join(t.TempDir(), FileName)
		ssh := &sshScript{responses: map[string]execResult{
			remoteVersionCmd: {exitCode: 255, stderr: "Permission denied (publickey).", err: errors.New("exit status 255")},
		}}
		stubSSH(t, ssh)

		_, err := Bootstrap(t.Context(), "sahil@box", "3.25.0", BootstrapOptions{HostsPath: hostsPath}, nil)
		if err == nil || !strings.Contains(err.Error(), "ssh sahil@box") {
			t.Errorf("err = %v, want interactive ssh hint", err)
		}
	})
}

func TestBootstrap_BidirectionalPeerBack(t *testing.T) {
	canonical := "https://hk-loom2.tail1234.ts.net"
	selfCanonical := "https://hk-loom1.tail1234.ts.net"

	t.Run("posts SelfCanonicalURL to remote /api/hosts/add after probe succeeds", func(t *testing.T) {
		hostsPath := filepath.Join(t.TempDir(), FileName)
		var postedURL string
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/health":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"status":       "ok",
					"hostname":     "loom2",
					"canonicalUrl": canonical,
				})
			case "/api/hosts/add":
				var body struct {
					URL string `json:"url"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				postedURL = body.URL
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		ssh := &sshScript{responses: map[string]execResult{
			remoteVersionCmd:     okVersion("3.25.0"),
			remoteDaemonStartCmd: {},
			remoteWhoamiJSONCmd:  {stdout: fmt.Sprintf(`{"ok":true,"result":{"canonicalUrl":%q,"hostname":"loom2","transport":"tsnet"}}`, canonical)},
		}}
		stubSSH(t, ssh)

		res, err := Bootstrap(t.Context(), "sahil@loom2", "3.25.0", BootstrapOptions{
			HostsPath:        hostsPath,
			HTTPClient:       tailnetStubClient(t, srv, "hk-loom2.tail1234.ts.net"),
			SelfCanonicalURL: selfCanonical + "/extra",
		}, nil)
		if err != nil {
			t.Fatalf("Bootstrap error = %v", err)
		}
		if postedURL != selfCanonical {
			t.Errorf("postedURL = %q, want %q", postedURL, selfCanonical)
		}
		if res.Warning != "" {
			t.Errorf("unexpected Warning = %q", res.Warning)
		}
	})

	t.Run("peer-back failure records non-fatal warning and keeps local entry", func(t *testing.T) {
		hostsPath := filepath.Join(t.TempDir(), FileName)
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/health":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"status":       "ok",
					"hostname":     "loom2",
					"canonicalUrl": canonical,
				})
			case "/api/hosts/add":
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "forbidden: owner only"})
			}
		}))
		defer srv.Close()

		ssh := &sshScript{responses: map[string]execResult{
			remoteVersionCmd:     okVersion("3.25.0"),
			remoteDaemonStartCmd: {},
			remoteWhoamiJSONCmd:  {stdout: fmt.Sprintf(`{"ok":true,"result":{"canonicalUrl":%q,"hostname":"loom2","transport":"tsnet"}}`, canonical)},
		}}
		stubSSH(t, ssh)

		res, err := Bootstrap(t.Context(), "sahil@loom2", "3.25.0", BootstrapOptions{
			HostsPath:        hostsPath,
			HTTPClient:       tailnetStubClient(t, srv, "hk-loom2.tail1234.ts.net"),
			SelfCanonicalURL: selfCanonical,
		}, nil)
		if err != nil {
			t.Fatalf("Bootstrap error = %v, want non-fatal warning", err)
		}
		if res.Warning == "" || !strings.Contains(res.Warning, "could not register this host on") || !strings.Contains(res.Warning, "forbidden: owner only") {
			t.Errorf("Warning = %q, want peer-back warning", res.Warning)
		}
		hf, err := Load(hostsPath)
		if err != nil || len(hf.Hosts) != 1 || hf.Hosts[0].URL != canonical {
			t.Errorf("local hosts.yaml = %+v, err=%v", hf.Hosts, err)
		}
	})
}
