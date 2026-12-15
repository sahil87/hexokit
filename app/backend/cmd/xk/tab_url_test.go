package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"hexokit/internal/hosts"
)

func TestTabURLOwnTabAndFlags(t *testing.T) {
	useMCPHosts(t)
	stubLocalSelfIdentity(t, "http://127.0.0.1:6124", hosts.HealthInfo{
		Status:       "ok",
		Hostname:     "loom2.local",
		InstanceName: "loom2",
		CanonicalURL: "https://hk-loom2.tail1234.ts.net",
	}, true, "loom2.local", "")

	origTMUX := ownTabOriginalTMUXFn
	origOut := ownTabRunOutputFn
	ownTabOriginalTMUXFn = func() string { return "/tmp/tmux-1000/hexokit,1,0" }
	ownTabRunOutputFn = func(_ context.Context, args []string) ([]byte, error) {
		return []byte("@12\n"), nil
	}
	t.Cleanup(func() {
		ownTabOriginalTMUXFn = origTMUX
		ownTabRunOutputFn = origOut
	})
	t.Setenv("TMUX_PANE", "%7")

	// Default plain URL.
	stdout, stderr, err := runTargetCmd(t, "", "tab", "url")
	if err != nil || stderr != "" || stdout != "https://hk-loom2.tail1234.ts.net/hexokit/12\n" {
		t.Fatalf("tab url = out=%q err=%q rv=%v", stdout, stderr, err)
	}

	// Survives --quiet.
	stdout, stderr, err = runTargetCmd(t, "", "tab", "url", "-q")
	if err != nil || stderr != "" || stdout != "https://hk-loom2.tail1234.ts.net/hexokit/12\n" {
		t.Fatalf("tab url -q = out=%q err=%q rv=%v", stdout, stderr, err)
	}

	// --short.
	stdout, _, err = runTargetCmd(t, "", "tab", "url", "--short")
	if err != nil || stdout != "loom2/hexokit/@12\n" {
		t.Fatalf("tab url --short = out=%q rv=%v", stdout, err)
	}

	// --pane.
	stdout, _, err = runTargetCmd(t, "", "tab", "url", "--pane")
	if err != nil || stdout != "https://hk-loom2.tail1234.ts.net/hexokit/12#%7\n" {
		t.Fatalf("tab url --pane = out=%q rv=%v", stdout, err)
	}

	// --short --pane.
	stdout, _, err = runTargetCmd(t, "", "tab", "url", "--short", "--pane")
	if err != nil || stdout != "loom2/hexokit/%7\n" {
		t.Fatalf("tab url --short --pane = out=%q rv=%v", stdout, err)
	}

	// --json (without --pane: url omits #%7, pane carries %7).
	stdout, _, err = runTargetCmd(t, "", "tab", "url", "--json")
	if err != nil {
		t.Fatalf("tab url --json err = %v", err)
	}
	var doc struct {
		OK     bool         `json:"ok"`
		Result tabURLResult `json:"result"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("json unmarshal: %v (%q)", err, stdout)
	}
	want := tabURLResult{
		URL:       "https://hk-loom2.tail1234.ts.net/hexokit/12",
		Short:     "loom2/hexokit/@12",
		Host:      "loom2",
		Canonical: true,
		Server:    "hexokit",
		Window:    "@12",
		Pane:      "%7",
	}
	if !doc.OK || doc.Result != want {
		t.Fatalf("tab url --json = %+v, want %+v", doc, want)
	}

	// --json --pane: url includes #%7 and short uses %7.
	stdout, _, err = runTargetCmd(t, "", "tab", "url", "--json", "--pane")
	if err != nil {
		t.Fatalf("tab url --json --pane err = %v", err)
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("json unmarshal: %v", err)
	}
	if doc.Result.URL != "https://hk-loom2.tail1234.ts.net/hexokit/12#%7" || doc.Result.Short != "loom2/hexokit/%7" {
		t.Fatalf("tab url --json --pane = %+v", doc.Result)
	}
}

func TestTabURLExplicitLocalAndRemoteTargets(t *testing.T) {
	useMCPHosts(t,
		hosts.Host{Name: "peer", URL: "http://10.0.0.8:6124", CanonicalURL: "https://hk-peer.tail1234.ts.net"},
		hosts.Host{Name: "lan", URL: "http://10.0.0.9:6124"},
	)
	stubLocalSelfIdentity(t, "http://127.0.0.1:6124", hosts.HealthInfo{
		Status:       "ok",
		Hostname:     "loom2",
		InstanceName: "loom2",
		CanonicalURL: "https://hk-loom2.tail1234.ts.net",
	}, true, "loom2", "")

	origTMUX := ownTabOriginalTMUXFn
	origOut := ownTabRunOutputFn
	origPaneWin := tabURLPaneWindowFn
	origResolveAgent := tabURLResolveAgentPaneFn
	ownTabOriginalTMUXFn = func() string { return "/tmp/tmux-1000/hexokit,1,0" }
	ownTabRunOutputFn = func(_ context.Context, args []string) ([]byte, error) {
		return []byte("@9\n"), nil
	}
	tabURLPaneWindowFn = func(_ context.Context, paneID, server string) (string, error) {
		if paneID == "%15" && server == "work" {
			return "@15", nil
		}
		return "", errors.New("unexpected pane")
	}
	tabURLResolveAgentPaneFn = func(_ context.Context, windowID, server string) (string, error) {
		return "%21", nil
	}
	t.Cleanup(func() {
		ownTabOriginalTMUXFn = origTMUX
		ownTabRunOutputFn = origOut
		tabURLPaneWindowFn = origPaneWin
		tabURLResolveAgentPaneFn = origResolveAgent
	})

	// Explicit @N with --pane resolves agent pane.
	stdout, _, err := runTargetCmd(t, "", "tab", "url", "@5", "--pane")
	if err != nil || stdout != "https://hk-loom2.tail1234.ts.net/hexokit/5#%21\n" {
		t.Fatalf("@5 --pane = %q, %v", stdout, err)
	}

	// =session:window resolves to @N.
	stdout, _, err = runTargetCmd(t, "", "tab", "url", "=main:work")
	if err != nil || stdout != "https://hk-loom2.tail1234.ts.net/hexokit/9\n" {
		t.Fatalf("=main:work = %q, %v", stdout, err)
	}

	// Local workspace pane-only shorthand resolves enclosing @N.
	stdout, _, err = runTargetCmd(t, "", "tab", "url", "work/%15")
	if err != nil || stdout != "https://hk-loom2.tail1234.ts.net/work/15\n" {
		t.Fatalf("work/%%15 = %q, %v", stdout, err)
	}

	// Remote host short prefers CanonicalURL from hosts.yaml.
	stdout, _, err = runTargetCmd(t, "", "tab", "url", "peer/work/@3")
	if err != nil || stdout != "https://hk-peer.tail1234.ts.net/work/3\n" {
		t.Fatalf("peer/work/@3 = %q, %v", stdout, err)
	}

	// Remote HTTP-only host sets canonical: false in JSON.
	stdout, _, err = runTargetCmd(t, "", "tab", "url", "lan/work/@3", "--json")
	if err != nil {
		t.Fatalf("lan/work/@3 --json err = %v", err)
	}
	var doc struct {
		OK     bool         `json:"ok"`
		Result tabURLResult `json:"result"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if doc.Result.URL != "http://10.0.0.9:6124/work/3" || doc.Result.Canonical {
		t.Fatalf("lan result = %+v, want non-canonical http://10.0.0.9:6124/work/3", doc.Result)
	}

	// Remote URL passes through and normalizes.
	stdout, _, err = runTargetCmd(t, "", "tab", "url", "HTTPS://AdHoc.tail1234.ts.net:443/work/%404#%8", "--pane")
	if err != nil || stdout != "https://adhoc.tail1234.ts.net/work/4#%8\n" {
		t.Fatalf("remote URL = %q, %v", stdout, err)
	}
}

func TestTabURLOfflineFallbackAndExitCodes(t *testing.T) {
	useMCPHosts(t, hosts.Host{Name: "peer", URL: "https://hk-peer.tail1234.ts.net"})
	stubLocalSelfIdentity(t, "http://127.0.0.1:6124", hosts.HealthInfo{}, false, "loom2.local", "")

	origTMUX := ownTabOriginalTMUXFn
	origOut := ownTabRunOutputFn
	ownTabOriginalTMUXFn = func() string { return "/tmp/tmux-1000/default,1,0" }
	ownTabRunOutputFn = func(context.Context, []string) ([]byte, error) { return []byte("@2\n"), nil }
	t.Cleanup(func() {
		ownTabOriginalTMUXFn = origTMUX
		ownTabRunOutputFn = origOut
	})
	t.Setenv("TMUX_PANE", "%1")

	// Offline daemon fallback emits localOrigin with canonical: false.
	stdout, _, err := runTargetCmd(t, "", "tab", "url", "--json")
	if err != nil {
		t.Fatalf("offline tab url err = %v", err)
	}
	var doc struct {
		OK     bool         `json:"ok"`
		Result tabURLResult `json:"result"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if doc.Result.URL != "http://127.0.0.1:6124/default/2" || doc.Result.Canonical || doc.Result.Host != "loom2" {
		t.Fatalf("offline result = %+v", doc.Result)
	}

	// -L without positional arg exits 2 (usage).
	_, _, err = runTargetCmd(t, "", "tab", "url", "-L", "work")
	if exitCode(err) != exitUsage {
		t.Fatalf("-L with no target exit = %d (err=%v), want 2", exitCode(err), err)
	}

	// Remote pane-only %N exits 2 (usage).
	_, _, err = runTargetCmd(t, "", "tab", "url", "peer/hexokit/%7")
	if exitCode(err) != exitUsage || !strings.Contains(err.Error(), "@N") {
		t.Fatalf("remote pane-only exit = %d (err=%v), want 2 naming @N", exitCode(err), err)
	}

	// Malformed ref exits 2.
	_, _, err = runTargetCmd(t, "", "tab", "url", "https://u:p@box/hexokit/1")
	if exitCode(err) != exitUsage {
		t.Fatalf("malformed ref exit = %d (err=%v), want 2", exitCode(err), err)
	}

	// Outside tmux with no positional arg exits 1 (operational).
	t.Setenv("TMUX_PANE", "")
	_, _, err = runTargetCmd(t, "", "tab", "url")
	if exitCode(err) != 1 {
		t.Fatalf("outside tmux exit = %d (err=%v), want 1", exitCode(err), err)
	}
}

func TestTabURLSurfaceAndWebTabRefs(t *testing.T) {
	useMCPHosts(t,
		hosts.Host{Name: "loom2", URL: "https://hk-loom2.tail1234.ts.net"},
		hosts.Host{Name: "peer", URL: "https://hk-peer.tail1234.ts.net"},
	)
	stubLocalSelfIdentity(t, "http://127.0.0.1:6124", hosts.HealthInfo{
		Status:       "ok",
		Hostname:     "loom2",
		InstanceName: "loom2",
		CanonicalURL: "https://hk-loom2.tail1234.ts.net",
	}, true, "loom2", "")

	origTMUX := ownTabOriginalTMUXFn
	origOut := ownTabRunOutputFn
	ownTabOriginalTMUXFn = func() string { return "/tmp/tmux-1000/hexokit,1,0" }
	ownTabRunOutputFn = func(context.Context, []string) ([]byte, error) { return []byte("@12\n"), nil }
	t.Cleanup(func() {
		ownTabOriginalTMUXFn = origTMUX
		ownTabRunOutputFn = origOut
	})
	t.Setenv("TMUX_PANE", "%7")

	cases := []struct {
		name      string
		args      []string
		wantOut   string
		wantShort string
		wantSurf  string
		wantIdx   int
	}{
		{
			name:      "own tab web/2",
			args:      []string{"tab", "url", "web/2"},
			wantOut:   "https://hk-loom2.tail1234.ts.net/hexokit/12#web/2\n",
			wantShort: "loom2/hexokit/@12/web/2\n",
			wantSurf:  "web",
			wantIdx:   2,
		},
		{
			name:      "own tab bare 2",
			args:      []string{"tab", "url", "2"},
			wantOut:   "https://hk-loom2.tail1234.ts.net/hexokit/12#web/2\n",
			wantShort: "loom2/hexokit/@12/web/2\n",
			wantSurf:  "web",
			wantIdx:   2,
		},
		{
			name:      "own tab code",
			args:      []string{"tab", "url", "code"},
			wantOut:   "https://hk-loom2.tail1234.ts.net/hexokit/12#code\n",
			wantShort: "loom2/hexokit/@12/code\n",
			wantSurf:  "code",
		},
		{
			name:      "explicit @12/web/2",
			args:      []string{"tab", "url", "@12/web/2"},
			wantOut:   "https://hk-loom2.tail1234.ts.net/hexokit/12#web/2\n",
			wantShort: "loom2/hexokit/@12/web/2\n",
			wantSurf:  "web",
			wantIdx:   2,
		},
		{
			name:      "workspace short hexokit/@12/code",
			args:      []string{"tab", "url", "hexokit/@12/code"},
			wantOut:   "https://hk-loom2.tail1234.ts.net/hexokit/12#code\n",
			wantShort: "loom2/hexokit/@12/code\n",
			wantSurf:  "code",
		},
		{
			name:      "remote host short peer/work/@4/web/3",
			args:      []string{"tab", "url", "peer/work/@4/web/3"},
			wantOut:   "https://hk-peer.tail1234.ts.net/work/4#web/3\n",
			wantShort: "peer/work/@4/web/3\n",
			wantSurf:  "web",
			wantIdx:   3,
		},
		{
			name:      "remote canonical URL with #web/2",
			args:      []string{"tab", "url", "https://adhoc.tail1234.ts.net/work/4#web/2"},
			wantOut:   "https://adhoc.tail1234.ts.net/work/4#web/2\n",
			wantShort: "adhoc/work/@4/web/2\n",
			wantSurf:  "web",
			wantIdx:   2,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr, err := runTargetCmd(t, "", tc.args...)
			if err != nil || stderr != "" || stdout != tc.wantOut {
				t.Fatalf("url: out=%q stderr=%q err=%v, want %q", stdout, stderr, err, tc.wantOut)
			}

			shortArgs := append(append([]string(nil), tc.args...), "--short")
			stdout, _, err = runTargetCmd(t, "", shortArgs...)
			if err != nil || stdout != tc.wantShort {
				t.Fatalf("--short: out=%q err=%v, want %q", stdout, err, tc.wantShort)
			}

			jsonArgs := append(append([]string(nil), tc.args...), "--json")
			stdout, _, err = runTargetCmd(t, "", jsonArgs...)
			if err != nil {
				t.Fatalf("--json: err=%v", err)
			}
			var doc struct {
				OK     bool         `json:"ok"`
				Result tabURLResult `json:"result"`
			}
			if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if !doc.OK || doc.Result.Surface != tc.wantSurf || doc.Result.Index != tc.wantIdx || doc.Result.Pane != "" {
				t.Fatalf("--json result = %+v, want surface=%q index=%d pane=\"\"", doc.Result, tc.wantSurf, tc.wantIdx)
			}
		})
	}

	// --pane combined with a surface/web-tab ref exits 2.
	for _, ref := range []string{"@12/code", "web/2", "https://hk-peer.tail1234.ts.net/work/4#web/2"} {
		_, _, err := runTargetCmd(t, "", "tab", "url", ref, "--pane")
		if exitCode(err) != exitUsage {
			t.Fatalf("tab url %q --pane exit = %d (err=%v), want 2", ref, exitCode(err), err)
		}
	}

	// -L with omitted @N surface ref exits 2.
	_, _, err := runTargetCmd(t, "", "tab", "url", "-L", "work", "code")
	if exitCode(err) != exitUsage {
		t.Fatalf("tab url -L work code exit = %d (err=%v), want 2", exitCode(err), err)
	}
}
