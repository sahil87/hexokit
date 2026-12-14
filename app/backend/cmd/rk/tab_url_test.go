package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"rk/internal/hosts"
	"rk/internal/remote"
)

func TestTabURLOwnTabAndFlags(t *testing.T) {
	useMCPHosts(t)
	useMCPRemotes(t)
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
	useMCPRemotes(t, remote.Remote{Name: "tun", Target: "builder", LocalPort: 3102})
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

	// SSH remote works without network hop and reports canonical: false.
	stdout, _, err = runTargetCmd(t, "", "tab", "url", "tun/work/@7", "--short")
	if err != nil || stdout != "tun/work/@7\n" {
		t.Fatalf("tun/work/@7 --short = %q, %v", stdout, err)
	}
	stdout, _, err = runTargetCmd(t, "", "tab", "url", "tun/work/@7", "--json")
	if err != nil {
		t.Fatalf("tun/work/@7 --json err = %v", err)
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if doc.Result.URL != "http://127.0.0.1:3102/work/7" || doc.Result.Canonical || doc.Result.Host != "tun" {
		t.Fatalf("tun result = %+v, want non-canonical http://127.0.0.1:3102/work/7", doc.Result)
	}
}

func TestTabURLOfflineFallbackAndExitCodes(t *testing.T) {
	useMCPHosts(t, hosts.Host{Name: "peer", URL: "https://hk-peer.tail1234.ts.net"})
	useMCPRemotes(t)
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
