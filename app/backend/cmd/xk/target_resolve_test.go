package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"hexokit/internal/hosts"
	"hexokit/internal/mcp"
	"hexokit/internal/settings"
	"hexokit/internal/tmux"
)

func stubLocalSelfIdentity(
	t *testing.T,
	localOrigin string,
	health hosts.HealthInfo,
	healthOK bool,
	osHostname string,
	storedInstance string,
) {
	t.Helper()
	origOrigin := targetResolveOriginFn
	origHealth := targetSelfHealthFn
	origOSHost := targetOSHostnameFn
	origSettings := targetSettingsLoadFn

	targetResolveOriginFn = func(context.Context) string { return localOrigin }
	targetSelfHealthFn = func(context.Context, string) (hosts.HealthInfo, bool) { return health, healthOK }
	targetOSHostnameFn = func() (string, error) { return osHostname, nil }
	targetSettingsLoadFn = func() settings.Settings { return settings.Settings{InstanceName: storedInstance} }

	t.Cleanup(func() {
		targetResolveOriginFn = origOrigin
		targetSelfHealthFn = origHealth
		targetOSHostnameFn = origOSHost
		targetSettingsLoadFn = origSettings
	})
}

const remoteTargetMCPStub = `
cmd="$1 $2"
case "$cmd" in
	"mux send")
		printf '{"ok":true,"result":{"report":"delivered","target":"%%7","server":"hexokit","enter":true}}\n'
		;;
	"mux capture")
		printf '{"ok":true,"result":{"pane":"%%7","lines":50,"content":"hello scrollback\\n","cwd":"/repo","agent_state":"idle","agent_state_duration":"2m"}}\n'
		;;
	"mux await")
		case " $* " in
			*" --ready "*)
				printf '{"ok":true,"result":{"report":"ready","target":"%%7","elapsed_ms":12,"detail":"state"}}\n'
				;;
			*)
				printf '{"ok":true,"result":{"report":"idle","target":"%%7","elapsed_ms":10}}\n'
				;;
		esac
		;;
	"mux kill")
		printf '{"ok":true,"result":{"report":"killed","target":"%%7"}}\n'
		;;
	"mux process")
		printf '{"ok":true,"result":{"pane":"%%7","pane_pid":1234,"processes":[{"pid":1234,"comm":"zsh","classification":"other","children":[{"pid":1250,"comm":"claude","classification":"agent"}]}],"has_agent":true}}\n'
		;;
	"tab show")
		printf '{"ok":true,"result":{"@rk_win_layout":"tty","@rk_win_note":"100:ok"}}\n'
		;;
	"tab layout")
		printf '{"ok":true,"result":{"window":"@12","layout":"h(tty,web)"}}\n'
		;;
	"tab web")
		sub="$3"
		case "$sub" in
			add)
				printf '{"ok":true,"result":{"window":"@12","index":2,"url":"http://127.0.0.1:3000","tabs":[{"index":1,"url":"https://a.test"},{"index":2,"url":"http://127.0.0.1:3000"}]}}\n'
				;;
			mv)
				printf '{"ok":true,"result":{"window":"@12","index":1,"tabs":[]}}\n'
				;;
			rm|select)
				printf '{"ok":true,"result":{"window":"@12","index":2,"tabs":[]}}\n'
				;;
			ls)
				printf '{"ok":true,"result":{"windowId":"@12","active":2,"tabs":[{"index":1,"url":"https://a.test"},{"index":2,"url":"http://127.0.0.1:3000"}]}}\n'
				;;
		esac
		;;
	"tab code")
		printf '{"ok":true,"result":{"window":"@12","code_root":"/remote/work"}}\n'
		;;
	"board -L"|board\ *)
		if echo " $* " | grep -q " pin "; then
			printf '{"ok":true,"result":{"board":"main","window":"@12"}}\n'
		elif echo " $* " | grep -q " unpin "; then
			printf '{"ok":true,"result":{"board":"main","window":"@12"}}\n'
		else
			printf '{"ok":true,"result":{"board":"main","window":"@12","orderKey":"0005"}}\n'
		fi
		;;
	*)
		printf 'unexpected stub argv: %s\n' "$*" >&2
		exit 1
		;;
esac
`

func serveRemoteTargetMCP(t *testing.T) (string, *atomic.Int32) {
	t.Helper()
	_, handler := newMCPCommandHandler(t, remoteTargetMCPStub)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, &hits
}

func runTargetCmd(t *testing.T, stdin string, args ...string) (string, string, error) {
	t.Helper()
	resetRootFlagState(t)
	resetFlagChanged(rootCmd, hostFlagName, "quiet")
	commandHost = ""
	quiet = false
	resetMuxFlags()
	resetTabFlagState(t)
	resetFlagChanged(boardCmd, "server", "json", "before", "after")
	boardServerFlag, boardJSONFlag, boardBeforeFlag, boardAfterFlag = "", false, "", ""
	t.Cleanup(func() {
		resetFlagChanged(rootCmd, hostFlagName, "quiet")
		commandHost = ""
		quiet = false
		resetMuxFlags()
		resetFlagChanged(boardCmd, "server", "json", "before", "after")
		boardServerFlag, boardJSONFlag, boardBeforeFlag, boardAfterFlag = "", false, "", ""
	})
	return captureRootCmd(t, stdin, args...)
}

func TestResolveCLITargetIsSelfAndAliases(t *testing.T) {
	useMCPHosts(t,
		hosts.Host{Name: "peer", URL: "https://hk-peer.tail1234.ts.net"},
		hosts.Host{Name: "selfhost", URL: "http://127.0.0.1:6124", CanonicalURL: "https://hk-loom2.tail1234.ts.net"},
	)
	stubLocalSelfIdentity(t, "http://127.0.0.1:6124", hosts.HealthInfo{
		Status:       "ok",
		Hostname:     "loom2.local",
		InstanceName: "Loom2",
		CanonicalURL: "https://hk-loom2.tail1234.ts.net",
	}, true, "loom2.local", "")

	selfTargets := []string{
		"https://hk-loom2.tail1234.ts.net/hexokit/12",
		"HTTPS://HK-LOOM2.tail1234.ts.net:443/hexokit/%4012#%7",
		"http://127.0.0.1:6124/hexokit/12",
		"http://localhost:6124/hexokit/12",
		"http://[::1]:6124/hexokit/12",
		"loom2/hexokit/@12",
		"hk-loom2/hexokit/@12",
		"selfhost/hexokit/@12",
		"hexokit/@12",
	}
	for _, tgt := range selfTargets {
		res, err := resolveCLITarget(context.Background(), tgt, "", false)
		if err != nil {
			t.Fatalf("resolveCLITarget(%q): %v", tgt, err)
		}
		if !res.IsSelf {
			t.Errorf("resolveCLITarget(%q).IsSelf = false, want true", tgt)
		}
		if res.Server != "hexokit" {
			t.Errorf("resolveCLITarget(%q).Server = %q, want hexokit", tgt, res.Server)
		}
	}

	// Registered direct host.
	res, err := resolveCLITarget(context.Background(), "peer/hexokit/@12", "", false)
	if err != nil || res.IsSelf || res.Endpoint != "https://hk-peer.tail1234.ts.net/mcp" {
		t.Fatalf("peer resolve = %+v, %v", res, err)
	}

	// Unregistered HTTPS URL parity.
	res, err = resolveCLITarget(context.Background(), "https://ad-hoc.tail9999.ts.net/work/4", "", false)
	if err != nil || res.IsSelf || res.Endpoint != "https://ad-hoc.tail9999.ts.net/mcp" || res.HostKind != mcpHostURL {
		t.Fatalf("unregistered URL resolve = %+v, %v", res, err)
	}

	// Unknown host alias exits 2 and lists registered hosts.
	_, err = resolveCLITarget(context.Background(), "ghost/hexokit/@12", "", false)
	if exitCode(err) != exitUsage || !strings.Contains(err.Error(), "peer") || !strings.Contains(err.Error(), "xk hosts list") {
		t.Fatalf("unknown host err = %v (code %d)", err, exitCode(err))
	}
}

func TestIsSelfExecutesLocallyWithZeroHTTPRequests(t *testing.T) {
	remoteURL, hits := serveRemoteTargetMCP(t)
	useMCPHosts(t)
	// Point canonicalUrl at remoteURL — IsSelf must win and execute locally
	// against tmux without dialing /mcp.
	stubLocalSelfIdentity(t, "http://127.0.0.1:6124", hosts.HealthInfo{
		Status:       "ok",
		Hostname:     "loom2",
		InstanceName: "loom2",
		CanonicalURL: remoteURL,
	}, true, "loom2", "")

	f := &muxFake{facts: map[string]tmux.PaneFacts{"%7": {AgentState: tmux.AgentStateIdle}}}
	installMuxFakes(t, f)

	stdout, stderr, err := runTargetCmd(t, "", "mux", "send", remoteURL+"/hexokit/12#%7", "hello")
	if err != nil {
		t.Fatalf("local self fast-path err = %v, stderr = %q", err, stderr)
	}
	if hits.Load() != 0 {
		t.Fatalf("IsSelf made %d HTTP requests, want 0", hits.Load())
	}
	if stdout != "delivered %7\n" {
		t.Errorf("stdout = %q, want delivered %%7\\n", stdout)
	}
	if len(f.engineCalls) != 1 || f.engineCalls[0].server != "hexokit" || f.engineCalls[0].paneID != "%7" {
		t.Errorf("engine calls = %+v, want server=hexokit pane=%%7", f.engineCalls)
	}
}

func TestTargetResolveOfflineDaemonFallback(t *testing.T) {
	useMCPHosts(t)
	stubLocalSelfIdentity(t, "http://127.0.0.1:6124", hosts.HealthInfo{}, false, "loom2.local", "")

	for _, tgt := range []string{"http://127.0.0.1:6124/hexokit/3", "loom2/hexokit/@3", "hexokit/@3"} {
		res, err := resolveCLITarget(context.Background(), tgt, "", false)
		if err != nil || !res.IsSelf {
			t.Errorf("offline resolve(%q) = %+v, %v; want IsSelf=true", tgt, res, err)
		}
	}
}

func TestRemoteMCPDispatchVerbsHumanAndJSON(t *testing.T) {
	remoteURL, hits := serveRemoteTargetMCP(t)
	useMCPHosts(t, hosts.Host{Name: "peer", URL: remoteURL})
	stubLocalSelfIdentity(t, "http://127.0.0.1:6124", hosts.HealthInfo{}, false, "loom2", "")

	tests := []struct {
		name     string
		args     []string
		wantOut  string
		wantErr  string
		contains []string
		isJSON   bool
	}{
		{
			name:    "mux send human via unregistered URL",
			args:    []string{"mux", "send", remoteURL + "/hexokit/12#%7", "hi"},
			wantOut: "delivered %7\n",
		},
		{
			name:   "mux send json via host short",
			args:   []string{"mux", "send", "peer/hexokit/%7", "hi", "--json"},
			isJSON: true,
		},
		{
			name:     "mux capture human",
			args:     []string{"mux", "capture", "peer/hexokit/%7"},
			contains: []string{"--- pane %7 ---", "cwd: /repo | agent: idle (2m)", "hello scrollback"},
		},
		{
			name:    "mux capture raw",
			args:    []string{"mux", "capture", "peer/hexokit/%7", "--raw"},
			wantOut: "hello scrollback\n",
		},
		{
			name:     "mux capture raw=false keeps header",
			args:     []string{"mux", "capture", "peer/hexokit/%7", "--raw=false"},
			contains: []string{"--- pane %7 ---", "cwd: /repo | agent: idle (2m)", "hello scrollback"},
		},
		{
			name:    "mux await human",
			args:    []string{"mux", "await", "peer/hexokit/%7"},
			wantOut: "idle\n",
		},
		{
			name:    "mux await ready human",
			args:    []string{"mux", "await", "peer/hexokit/%7", "--ready"},
			wantOut: "ready %7 (state)\n",
		},
		{
			name:    "mux kill human",
			args:    []string{"mux", "kill", "peer/hexokit/%7"},
			wantOut: "killed %7\n",
		},
		{
			name:     "mux process human",
			args:     []string{"mux", "process", "peer/hexokit/%7"},
			contains: []string{"Pane %7 (PID 1234)", "1250 claude [agent]", "Agent process detected."},
		},
		{
			name:     "tab show human",
			args:     []string{"tab", "show", remoteURL + "/hexokit/12"},
			contains: []string{"@rk_win_layout", "tty", "@rk_win_note", "100:ok"},
		},
		{
			name:     "tab show canonical url #code",
			args:     []string{"tab", "show", remoteURL + "/hexokit/12#code"},
			contains: []string{"@rk_win_layout", "tty", "@rk_win_note", "100:ok"},
		},
		{
			name:     "tab show canonical url #web/2",
			args:     []string{"tab", "show", remoteURL + "/hexokit/12#web/2"},
			contains: []string{"@rk_win_layout", "tty", "@rk_win_note", "100:ok"},
		},
		{
			name:    "tab layout read human",
			args:    []string{"tab", "layout", "peer/hexokit/@12"},
			wantOut: "h(tty,web)\n",
		},
		{
			name:    "tab layout read canonical url #code",
			args:    []string{"tab", "layout", remoteURL + "/hexokit/12#code"},
			wantOut: "h(tty,web)\n",
		},
		{
			name:    "tab layout mutate human",
			args:    []string{"tab", "layout", "peer/hexokit/@12", "--cycle"},
			wantOut: "h(tty,web)\n",
		},
		{
			name:    "tab layout mutate canonical url #web/2",
			args:    []string{"tab", "layout", remoteURL + "/hexokit/12#web/2", "--cycle"},
			wantOut: "h(tty,web)\n",
		},
		{
			name:    "tab web add human",
			args:    []string{"tab", "web", "add", "peer/hexokit/@12", "http://127.0.0.1:3000"},
			wantOut: "@12/web/2\n",
			wantErr: "url: http://127.0.0.1:3000\n",
		},
		{
			name:    "tab web add canonical url #web/2",
			args:    []string{"tab", "web", "add", remoteURL + "/hexokit/12#web/2", "http://127.0.0.1:3000"},
			wantOut: "@12/web/2\n",
			wantErr: "url: http://127.0.0.1:3000\n",
		},
		{
			name:    "tab web add canonical url #code",
			args:    []string{"tab", "web", "add", remoteURL + "/hexokit/12#code", "http://127.0.0.1:3000"},
			wantOut: "@12/web/2\n",
			wantErr: "url: http://127.0.0.1:3000\n",
		},
		{
			name:    "tab web rm human",
			args:    []string{"tab", "web", "rm", "peer/hexokit/@12/web/2"},
			wantOut: "",
		},
		{
			name:    "tab web rm canonical url fragment",
			args:    []string{"tab", "web", "rm", remoteURL + "/hexokit/12#web/2"},
			wantOut: "",
		},
		{
			name:    "tab web select human",
			args:    []string{"tab", "web", "select", "peer/hexokit/@12/web/2"},
			wantOut: "",
		},
		{
			name:    "tab web select canonical url fragment",
			args:    []string{"tab", "web", "select", remoteURL + "/hexokit/12#web/2"},
			wantOut: "",
		},
		{
			name:    "tab web mv human",
			args:    []string{"tab", "web", "mv", "peer/hexokit/@12/web/2", "1"},
			wantOut: "@12/web/1\n",
		},
		{
			name:    "tab web mv canonical url fragment",
			args:    []string{"tab", "web", "mv", remoteURL + "/hexokit/12#web/2", "1"},
			wantOut: "@12/web/1\n",
		},
		{
			name:    "mux send canonical url #tty",
			args:    []string{"mux", "send", remoteURL + "/hexokit/12#tty", "hi"},
			wantOut: "delivered %7\n",
		},
		{
			name:     "mux capture host-short @12/tty",
			args:     []string{"mux", "capture", "peer/hexokit/@12/tty"},
			contains: []string{"--- pane %7 ---", "hello scrollback"},
		},
		{
			name:     "tab web ls human",
			args:     []string{"tab", "web", "ls", "peer/hexokit/@12"},
			contains: []string{"1", "https://a.test", "2", "*", "http://127.0.0.1:3000"},
		},
		{
			name:     "tab web ls canonical url #web/2",
			args:     []string{"tab", "web", "ls", remoteURL + "/hexokit/12#web/2"},
			contains: []string{"1", "https://a.test", "2", "*", "http://127.0.0.1:3000"},
		},
		{
			name:    "tab code set human",
			args:    []string{"tab", "code", "set", "peer/hexokit/@12", "/remote/nonexistent"},
			wantOut: "/remote/work\n",
		},
		{
			name:    "tab code set canonical url #code",
			args:    []string{"tab", "code", "set", remoteURL + "/hexokit/12#code", "/remote/nonexistent"},
			wantOut: "/remote/work\n",
		},
		{
			name:    "board pin human",
			args:    []string{"board", "pin", "main", "peer/hexokit/@12"},
			wantOut: "pinned @12 to main\n",
		},
		{
			name:    "board pin canonical url #code",
			args:    []string{"board", "pin", "main", remoteURL + "/hexokit/12#code"},
			wantOut: "pinned @12 to main\n",
		},
		{
			name:    "board unpin human",
			args:    []string{"board", "unpin", "main", remoteURL + "/hexokit/12"},
			wantOut: "unpinned @12 from main\n",
		},
		{
			name:    "board unpin canonical url #web/2",
			args:    []string{"board", "unpin", "main", remoteURL + "/hexokit/12#web/2"},
			wantOut: "unpinned @12 from main\n",
		},
		{
			name:    "board reorder human",
			args:    []string{"board", "reorder", "main", "peer/hexokit/@12"},
			wantOut: "reordered @12 on main → 0005\n",
		},
		{
			name:    "board reorder canonical url #web/2",
			args:    []string{"board", "reorder", "main", remoteURL + "/hexokit/12#web/2"},
			wantOut: "reordered @12 on main → 0005\n",
		},
		{
			name:   "board pin json",
			args:   []string{"board", "pin", "main", "peer/hexokit/@12", "--json"},
			isJSON: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := hits.Load()
			stdout, stderr, err := runTargetCmd(t, "", tt.args...)
			if err != nil {
				t.Fatalf("cmd %v failed: err=%v, stderr=%q, stdout=%q", tt.args, err, stderr, stdout)
			}
			if hits.Load() == before {
				t.Fatalf("cmd %v did not hit remote /mcp", tt.args)
			}
			if tt.isJSON {
				env := readMCPEnvelope(t, stdout, 0)
				if !env.OK {
					t.Fatalf("expected ok envelope, got %q", stdout)
				}
				return
			}
			if tt.wantErr != "" && stderr != tt.wantErr {
				t.Errorf("stderr = %q, want %q", stderr, tt.wantErr)
			}
			if len(tt.contains) > 0 {
				for _, sub := range tt.contains {
					if !strings.Contains(stdout, sub) {
						t.Errorf("stdout = %q, missing %q", stdout, sub)
					}
				}
			} else if stdout != tt.wantOut {
				t.Errorf("stdout = %q, want %q", stdout, tt.wantOut)
			}
		})
	}
}

func TestTargetFlagConflictsAndErrorsExit2BeforeIO(t *testing.T) {
	remoteURL, hits := serveRemoteTargetMCP(t)
	otherURL, otherHits := serveRemoteTargetMCP(t)
	useMCPHosts(t,
		hosts.Host{Name: "peer", URL: remoteURL},
		hosts.Host{Name: "other", URL: otherURL},
	)
	stubLocalSelfIdentity(t, "http://127.0.0.1:6124", hosts.HealthInfo{
		Status:       "ok",
		Hostname:     "loom2",
		CanonicalURL: "https://hk-loom2.tail1234.ts.net",
	}, true, "loom2", "")

	cases := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "server conflict on workspace short",
			args: []string{"mux", "send", "-L", "other", "hexokit/@12", "hi"},
			want: "conflicts with -L/--server",
		},
		{
			name: "server conflict on URL",
			args: []string{"tab", "show", "-L", "other", remoteURL + "/hexokit/12"},
			want: "conflicts with -L/--server",
		},
		{
			name: "server conflict with --host",
			args: []string{"mux", "send", "--host", "peer", "-L", "other", "hexokit/@12", "hi"},
			want: "conflicts with -L/--server",
		},
		{
			name: "host conflict --host vs URL",
			args: []string{"mux", "send", "--host", "peer", otherURL + "/hexokit/12", "hi"},
			want: "conflicts with --host",
		},
		{
			name: "host conflict --host vs host short",
			args: []string{"mux", "send", "--host", "peer", "other/hexokit/@12", "hi"},
			want: "conflicts with --host",
		},
		{
			name: "mixed host mux await --any",
			args: []string{"mux", "await", "--any", "https://hk-loom2.tail1234.ts.net/hexokit/1", remoteURL + "/hexokit/2"},
			want: "mix targets across hosts",
		},
		{
			name: "remote mux await --any",
			args: []string{"mux", "await", "--any", remoteURL + "/hexokit/1", remoteURL + "/hexokit/2"},
			want: "not available on remote targets",
		},
		{
			name: "pane-only on tab verb",
			args: []string{"tab", "show", "hexokit/%7"},
			want: "@N",
		},
		{
			name: "pane-only on board verb",
			args: []string{"board", "pin", "main", "peer/hexokit/%7"},
			want: "@N",
		},
		{
			name: "remote signal verb rejected",
			args: []string{"tab", "mark", "peer/hexokit/@12", "auto"},
			want: "no MCP tool runs it",
		},
		{
			name: "malformed URL",
			args: []string{"mux", "capture", "https://user:pass@box/hexokit/12"},
			want: "credentials",
		},
		{
			name: "surface suffix rejected with --host on mux verb (bare)",
			args: []string{"mux", "send", "--host", "peer", "-L", "hexokit", "@12/web/3", "hi"},
			want: "want a pane ID (%N), a window ID (@N), or an exact session:window (=session:window)",
		},
		{
			name: "surface suffix rejected with --host on mux verb (host short)",
			args: []string{"mux", "send", "--host", "peer", "peer/hexokit/@12/web/3", "hi"},
			want: "want a pane ID (%N), a window ID (@N), or an exact session:window (=session:window)",
		},
		{
			name: "non-tty surface URL rejected on mux verb",
			args: []string{"mux", "send", remoteURL + "/hexokit/12#code", "hi"},
			want: "want a pane ID (%N), a window ID (@N), or an exact session:window (=session:window)",
		},
		{
			name: "non-tty web surface URL rejected on mux capture",
			args: []string{"mux", "capture", remoteURL + "/hexokit/12#web/2"},
			want: "want a pane ID (%N), a window ID (@N), or an exact session:window (=session:window)",
		},
		{
			name: "bare tty surface rejected on mux verb",
			args: []string{"mux", "send", "--host", "peer", "tty", "hi"},
			want: "want a pane ID (%N), a window ID (@N), or an exact session:window (=session:window)",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr, err := runTargetCmd(t, "", tc.args...)
			if exitCode(err) != exitUsage {
				t.Fatalf("exit = %d (err=%v, stderr=%q, stdout=%q), want exit 2", exitCode(err), err, stderr, stdout)
			}
			if !strings.Contains(err.Error()+stderr, tc.want) {
				t.Fatalf("err=%v stderr=%q, want %q", err, stderr, tc.want)
			}
			if hits.Load() != 0 || otherHits.Load() != 0 {
				t.Fatalf("conflict/usage error made HTTP calls: %d, %d", hits.Load(), otherHits.Load())
			}
		})
	}

	// Compatible --host + URL and --host + workspace short dispatch cleanly.
	for _, args := range [][]string{
		{"mux", "send", "--host", "peer", remoteURL + "/hexokit/12#%7", "hi", "--json"},
		{"mux", "send", "--host", "peer", remoteURL + "/hexokit/12#tty", "hi", "--json"},
		{"mux", "send", "--host", "peer", "hexokit/@12/tty", "hi", "--json"},
		{"mux", "send", "--host", "peer", "hexokit/@12", "hi", "--json"},
	} {
		stdout, stderr, err := runTargetCmd(t, "", args...)
		if err != nil {
			t.Fatalf("compatible --host %v: err=%v, stderr=%q, stdout=%q", args, err, stderr, stdout)
		}
		var doc struct {
			OK     bool        `json:"ok"`
			Result sendReceipt `json:"result"`
		}
		if err := json.Unmarshal([]byte(stdout), &doc); err != nil || !doc.OK || doc.Result.Target != "%7" {
			t.Fatalf("unexpected stdout %q (err=%v)", stdout, err)
		}
	}

	// Compatible --host dispatch for window-scoped tab/board verbs (strips #code / #web/2 to @12)
	// and slot-bearing tab web verbs (preserves @12/web/2).
	for _, args := range [][]string{
		{"tab", "show", "--host", "peer", remoteURL + "/hexokit/12#code", "--json"},
		{"tab", "layout", "--host", "peer", "hexokit/@12/web/2", "--json"},
		{"tab", "code", "set", "--host", "peer", remoteURL + "/hexokit/12#code", "/remote/work", "--json"},
		{"tab", "web", "ls", "--host", "peer", remoteURL + "/hexokit/12#web/2", "--json"},
		{"tab", "web", "add", "--host", "peer", remoteURL + "/hexokit/12#web/2", "http://127.0.0.1:3000", "--json"},
		{"tab", "web", "select", "--host", "peer", remoteURL + "/hexokit/12#web/2", "--json"},
		{"tab", "web", "rm", "--host", "peer", "hexokit/@12/web/2", "--json"},
		{"tab", "web", "mv", "--host", "peer", remoteURL + "/hexokit/12#web/2", "1", "--json"},
		{"board", "pin", "--host", "peer", "main", remoteURL + "/hexokit/12#code", "--json"},
		{"board", "unpin", "--host", "peer", "main", "hexokit/@12/web/2", "--json"},
		{"board", "reorder", "--host", "peer", "main", remoteURL + "/hexokit/12#web/2", "--json"},
	} {
		stdout, stderr, err := runTargetCmd(t, "", args...)
		if err != nil {
			t.Fatalf("compatible --host %v: err=%v, stderr=%q, stdout=%q", args, err, stderr, stdout)
		}
		env := readMCPEnvelope(t, stdout, 0)
		if !env.OK {
			t.Fatalf("compatible --host %v returned !ok: %q", args, stdout)
		}
	}
}

func TestTargetResolveMCPToolChildNoPivot(t *testing.T) {
	const subprocessProbe = "RK_TEST_TARGET_MCP_CHILD"
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if os.Getenv(subprocessProbe) == "" {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestTargetResolveMCPToolChildNoPivot$")
		cmd.Env = append(os.Environ(), subprocessProbe+"=1", mcp.ToolChildEnv+"=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("marked test process: %v\n%s", err, out)
		}
		return
	}

	remoteURL, hits := serveRemoteTargetMCP(t)
	useMCPHosts(t, hosts.Host{Name: "peer", URL: remoteURL})
	stubLocalSelfIdentity(t, "http://127.0.0.1:6124", hosts.HealthInfo{
		Status:       "ok",
		Hostname:     "loom2",
		CanonicalURL: "https://hk-loom2.tail1234.ts.net",
	}, true, "loom2", "")

	for _, args := range [][]string{
		{"mux", "capture", remoteURL + "/hexokit/12"},
		{"mux", "send", "peer/hexokit/@12", "hi"},
		{"tab", "show", "peer/hexokit/@12"},
	} {
		_, _, err := runTargetCmd(t, "", args...)
		if exitCode(err) != exitUsage || hits.Load() != 0 {
			t.Fatalf("%v: exit=%d hits=%d err=%v", args, exitCode(err), hits.Load(), err)
		}
		if !strings.Contains(err.Error(), "cross-host tab targets are not available inside an MCP tool call") {
			t.Fatalf("%v: err=%v, want no-pivot message", args, err)
		}
	}

	// Self target remains allowed locally inside MCP tool child.
	res, err := resolveCLITarget(context.Background(), "https://hk-loom2.tail1234.ts.net/hexokit/12", "", false)
	if err != nil || !res.IsSelf {
		t.Fatalf("self inside MCP child: %+v, %v", res, err)
	}
}

func TestMuxAwaitAnyMultiWorkspaceLocal(t *testing.T) {
	useMCPHosts(t)
	stubLocalSelfIdentity(t, "http://127.0.0.1:6124", hosts.HealthInfo{}, false, "loom2", "")

	f := &muxFake{}
	installMuxFakes(t, f)

	origDeps := muxAwaitDepsFn
	muxAwaitDepsFn = func(server string) awaitDeps {
		return awaitDeps{
			readState: func(_ context.Context, paneID string) (string, bool, error) {
				if server == "other" && paneID == "%9" {
					return "idle", false, nil
				}
				return "active", false, nil
			},
			fileStat: func(string) bool { return false },
			sleep:    func(context.Context, time.Duration) error { return nil },
			now:      func() time.Time { return time.Unix(1000, 0) },
			notify:   func(context.Context, string, string) {},
		}
	}
	t.Cleanup(func() { muxAwaitDepsFn = origDeps })

	stdout, _, err := runTargetCmd(t, "", "mux", "await", "--any", "hexokit/%5", "other/%9")
	if err != nil {
		t.Fatalf("multi-workspace await --any err = %v", err)
	}
	if stdout != "idle %9\n" {
		t.Errorf("stdout = %q, want idle %%9\\n", stdout)
	}
}

func TestTabWebAdd1ArgRemainsOwnTabWebTarget(t *testing.T) {
	useMCPHosts(t)
	stubLocalSelfIdentity(t, "http://127.0.0.1:6124", hosts.HealthInfo{}, false, "loom2", "")

	origTMUX := ownTabOriginalTMUXFn
	origOut := ownTabRunOutputFn
	origAdd := presentWebAddFn
	origWake := tabWakeFn
	ownTabOriginalTMUXFn = func() string { return "/tmp/tmux-1000/default,1,0" }
	ownTabRunOutputFn = func(context.Context, []string) ([]byte, error) { return []byte("@4\n"), nil }
	var addedURL string
	presentWebAddFn = func(_ context.Context, windowID, server, url, root string) (int, bool, error) {
		addedURL = url
		return 1, false, nil
	}
	tabWakeFn = func(context.Context, string) {}
	t.Cleanup(func() {
		ownTabOriginalTMUXFn = origTMUX
		ownTabRunOutputFn = origOut
		presentWebAddFn = origAdd
		tabWakeFn = origWake
	})
	t.Setenv("TMUX_PANE", "%1")

	stdout, _, err := runTargetCmd(t, "", "tab", "web", "add", "https://example.com")
	if err != nil {
		t.Fatalf("1-arg tab web add err = %v", err)
	}
	if addedURL != "https://example.com" || stdout != "@4/web/1\n" {
		t.Errorf("addedURL=%q stdout=%q, want https://example.com and @4/web/1", addedURL, stdout)
	}
}

func TestTabLayout1ArgDisambiguatesRefVsExpr(t *testing.T) {
	remoteURL, hits := serveRemoteTargetMCP(t)
	useMCPHosts(t, hosts.Host{Name: "peer", URL: remoteURL})
	stubLocalSelfIdentity(t, "http://127.0.0.1:6124", hosts.HealthInfo{}, false, "loom2", "")

	// 1-arg ref reads remotely.
	stdout, _, err := runTargetCmd(t, "", "tab", "layout", "peer/hexokit/@12")
	afterRefHits := hits.Load()
	if err != nil || stdout != "h(tty,web)\n" || afterRefHits == 0 {
		t.Fatalf("1-arg ref: out=%q err=%v hits=%d", stdout, err, afterRefHits)
	}

	// 1-arg layout expr mutates own tab locally (zero remote hits).
	origTMUX := ownTabOriginalTMUXFn
	origOut := ownTabRunOutputFn
	origSet := tabSetWindowOptionsFn
	origWake := tabWakeFn
	ownTabOriginalTMUXFn = func() string { return "/tmp/tmux-1000/default,1,0" }
	ownTabRunOutputFn = func(context.Context, []string) ([]byte, error) { return []byte("@4\n"), nil }
	var setLayout string
	tabSetWindowOptionsFn = func(_ context.Context, _, _ string, ops []tmux.WindowOptionOp) error {
		if len(ops) > 0 && ops[0].Value != nil {
			setLayout = *ops[0].Value
		}
		return nil
	}
	tabWakeFn = func(context.Context, string) {}
	t.Cleanup(func() {
		ownTabOriginalTMUXFn = origTMUX
		ownTabRunOutputFn = origOut
		tabSetWindowOptionsFn = origSet
		tabWakeFn = origWake
	})
	t.Setenv("TMUX_PANE", "%1")

	stdout, _, err = runTargetCmd(t, "", "tab", "layout", "h(tty,web)")
	if err != nil || stdout != "h(tty,web)\n" || setLayout != "h(tty,web)" || hits.Load() != afterRefHits {
		t.Fatalf("1-arg expr: out=%q set=%q err=%v hits=%d (want %d)", stdout, setLayout, err, hits.Load(), afterRefHits)
	}
}

func TestIsSelfMuxTTYAndTabWebFragmentLocal(t *testing.T) {
	remoteURL, hits := serveRemoteTargetMCP(t)
	useMCPHosts(t)
	stubLocalSelfIdentity(t, "http://127.0.0.1:6124", hosts.HealthInfo{
		Status:       "ok",
		Hostname:     "loom2",
		InstanceName: "loom2",
		CanonicalURL: remoteURL,
	}, true, "loom2", "")

	f := &muxFake{
		windowPanes: map[string]string{"@12": "%7"},
		facts:       map[string]tmux.PaneFacts{"%7": {AgentState: tmux.AgentStateIdle}},
	}
	installMuxFakes(t, f)

	// Self canonical URL with #tty resolves to tab @12's agent pane locally.
	stdout, stderr, err := runTargetCmd(t, "", "mux", "send", remoteURL+"/hexokit/12#tty", "hello")
	if err != nil {
		t.Fatalf("local #tty send err = %v, stderr = %q", err, stderr)
	}
	if hits.Load() != 0 {
		t.Fatalf("IsSelf #tty made %d HTTP requests, want 0", hits.Load())
	}
	if stdout != "delivered %7\n" {
		t.Errorf("stdout = %q, want delivered %%7\\n", stdout)
	}

	// Self canonical URL with #web/2 resolves cleanly through resolveWebSlot locally.
	res, gotWin, gotSrv, gotN, err := resolveWebSlot(context.Background(), tabWebSelectCmd, remoteURL+"/hexokit/12#web/2")
	if err != nil {
		t.Fatalf("local resolveWebSlot #web/2 err = %v", err)
	}
	if hits.Load() != 0 || !res.IsSelf || gotWin != "@12" || gotSrv != "hexokit" || gotN != 2 {
		t.Fatalf("got=(self=%v,%q,%q,%d) hits=%d, want (true,@12,hexokit,2) hits=0", res.IsSelf, gotWin, gotSrv, gotN, hits.Load())
	}
}
