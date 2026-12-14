package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"rk/internal/hosts"
	"rk/internal/mcp"
	"rk/internal/portpolicy"
	"rk/internal/remote"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

var hostArgvSamples = map[string]string{
	"sessions":         `{"server":"work","all":true}`,
	"panes":            `{"server":"work"}`,
	"inventory":        `{"agents_only":true}`,
	"capture":          `{"server":"work","target":"%3","lines":100}`,
	"process":          `{"server":"work","target":"%3"}`,
	"status":           `{}`,
	"cron_list":        `{"server":"work"}`,
	"gui_status":       `{}`,
	"tab_show":         `{"server":"work","window":"@3"}`,
	"tab_web_ls":       `{"server":"work","window":"@3"}`,
	"send":             `{"server":"work","target":"%3","message":"hello"}`,
	"board":            `{"server":"work","action":"reorder","name":"main","window":"@3","after":"@2"}`,
	"operator_request": `{"server":"work","template":"annotate-tab","window":"@3"}`,
	"answer":           `{"server":"work","target":"%3","key":"Enter"}`,
	"await":            `{"server":"work","target":"%3","until":"waiting"}`,
	"snapshot_list":    `{"server":"work"}`,
	"snapshot_offers":  `{}`,
	"snapshot_show":    `{"server":"work","at":1}`,
	"skill_topic":      `{"topic":"mux"}`,
	"notify":           `{"message":"hello","title":"Build"}`,
	"new_server":       `{"name":"work","ephemeral":true}`,
	"snapshot_restore": `{"server":"work","at":2,"resume":true}`,
	"new_window":       `{"server":"work","name":"test","session":"=main"}`,
	"operator":         `{"server":"work","dir":"/work","workers":"workers"}`,
	"cron_add":         `{"server":"work","prompt":"report","in":"1h0m0s","pane":"%3"}`,
	"tab_layout":       `{"server":"work","window":"@3","cycle":true}`,
	"tab_web":          `{"server":"work","action":"mv","window":"@3","slot":2,"to":1}`,
	"tab_code":         `{"server":"work","window":"@3","folder":"/work"}`,
	"code_exec":        `{"command":"ls","args":["src","42"],"timeout":"1h0m0s"}`,
	"gui_exec":         `{"command":"xterm","args":["-title","Test"]}`,
	"kill":             `{"server":"work","target":"%3"}`,
	"cron_rm":          `{"server":"work","id":"abc123"}`,
	"cron_mute":        `{"server":"work","id":"abc123","for":"1h0m0s"}`,
}

func TestHostArgvRoundTrip(t *testing.T) {
	seen := make(map[string]bool)
	for _, row := range mcp.Table {
		seen[row.Tool] = true
		t.Run(row.Tool, func(t *testing.T) {
			sample, hasSample := hostArgvSamples[row.Tool]
			reason, callOnly := mcp.CallOnlyTools[row.Tool]
			if callOnly {
				if reason == "" || hasSample {
					t.Fatalf("call-only tool needs a reason and no sample, got %q and %q", reason, sample)
				}
				return
			}
			if !hasSample {
				t.Fatal("tool needs a round-trip sample or a call-only reason")
			}
			checkHostArgvRoundTrip(t, row, sample)
		})
	}
	for tool := range mcp.CallOnlyTools {
		if !seen[tool] {
			t.Errorf("call-only tool %q is absent from the policy table", tool)
		}
	}
	for tool := range hostArgvSamples {
		if !seen[tool] {
			t.Errorf("sample tool %q is absent from the policy table", tool)
		}
	}
}

func checkHostArgvRoundTrip(t *testing.T, row mcp.Row, sample string) {
	t.Helper()
	input, err := mcp.ValidateArgs(row, json.RawMessage(sample))
	if err != nil {
		t.Fatal(err)
	}
	argv := mcp.BuildArgv(row, input)
	cmd, args, err := rootCmd.Find(argv)
	if err != nil {
		t.Fatal(err)
	}
	reset := func() { resetHostTestFlags(cmd) }
	reset()
	t.Cleanup(reset)
	if err := cmd.ParseFlags(args); err != nil {
		t.Fatalf("parse %v: %v", argv, err)
	}
	stdin, _ := input[row.Stdin].(string)
	rows, inv := mcp.InvocationRows(mcp.Table, mcp.Invocation{Cmd: cmd, Args: cmd.Flags().Args(), Stdin: strings.NewReader(stdin)})
	selected, raw, err := mcp.SelectInvocation(rows, inv)
	if err != nil || selected.Tool != row.Tool {
		t.Fatalf("select %v: tool = %q, error = %v", argv, selected.Tool, err)
	}
	inverted, err := mcp.ValidateArgs(row, raw)
	if err != nil {
		t.Fatal(err)
	}
	if got := mcp.BuildArgv(row, inverted); !slices.Equal(argv, got) {
		t.Fatalf("round trip: got %q, want %q", got, argv)
	}
}

func resetHostTestFlags(cmd *cobra.Command) {
	// Cobra reuses flag objects, including inherited flags, between invocations.
	cmd.InheritedFlags()
	cmd.Flags().VisitAll(func(flag *pflag.Flag) {
		if flag.Changed {
			resetFlagChanged(cmd, flag.Name)
		}
	})
}

const hostDispatchStub = `
case "$1" in
	skill) printf 'remote topic\nsecond line\n'; exit 0 ;;
	status) printf '{"ok":true,"result":{"source":"stub"}}\n'; exit 0 ;;
esac
if [ "$1 $2 $3" = "mux snapshot show" ]; then
	printf 'invalid snapshot selection\n' >&2
	exit 2
fi
if [ "$1 $2" = "mux kill" ]; then
	printf '{"ok":false,"error":{"code":"usage","message":"remote rejected target","hint":"check the pane","reason":"fixture"}}\n'
	exit 2
fi
case "$*" in
	"mux send "*)
		case " $* " in
			*" - "*) message=$(cat) ;;
		esac ;;
esac
printf '{"ok":true,"result":{"argv":['
sep=''
for arg do
	printf '%s"%s"' "$sep" "$arg"
	sep=','
done
printf '],"stdin":"%s"}}\n' "${message:-}"
`

func serveHostDispatch(t *testing.T) (string, *atomic.Int32) {
	t.Helper()
	_, handler := newMCPCommandHandler(t, hostDispatchStub)
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return server.URL, &hits
}

func runHostCmd(t *testing.T, stdin string, args ...string) (string, string, error) {
	t.Helper()
	cmd, _, err := rootCmd.Find(args)
	if err != nil {
		t.Fatal(err)
	}
	resetHostTestFlags(cmd)
	t.Cleanup(func() { resetHostTestFlags(cmd) })
	return captureRootCmd(t, stdin, args...)
}

func TestHostDispatchArgv(t *testing.T) {
	host, _ := serveHostDispatch(t)
	pointConfigAt(t, closedMCPHost(t))
	for _, tt := range []struct {
		name     string
		args     []string
		want     string
		stdin    string
		wantRead string
	}{
		{name: "flag first", args: []string{"--host", host, "mux", "panes", "-L", "work", "--json"}, want: "mux panes -L work --json"},
		{name: "flag in path", args: []string{"mux", "--host", host, "panes", "-L", "work", "--json"}, want: "mux panes -L work --json"},
		{name: "flag last", args: []string{"mux", "panes", "-L", "work", "--json", "--host", host}, want: "mux panes -L work --json"},
		{name: "send literal", args: []string{"mux", "send", "%3", "hello", "-L", "work", "--json", "--host", host}, want: "mux send -L work %3 - --json", wantRead: "hello"},
		{name: "send stdin", args: []string{"mux", "send", "%3", "-", "-L", "work", "--json", "--host", host}, want: "mux send -L work %3 - --json", stdin: "from stdin", wantRead: "from stdin"},
		{name: "answer text", args: []string{"mux", "send", "%3", "yes", "--answer", "-L", "work", "--json", "--host", host}, want: "mux send -L work %3 --answer - --json", wantRead: "yes"},
		{name: "answer key", args: []string{"mux", "send", "%3", "--key", "Enter", "-L", "work", "--json", "--host", host}, want: "mux send -L work --key Enter %3 --json"},
		{name: "board action", args: []string{"board", "pin", "main", "@3", "-L", "work", "--json", "--host", host}, want: "board -L work pin main @3 --json"},
		{
			name: "operator plan merge mode",
			args: []string{"operator", "request", "conductor-plan", "-L", "work", "--text", "/abs/plan.md", "--mode", "merge-auto", "--json", "--host", host},
			want: "operator request -L work --text /abs/plan.md --mode merge-auto conductor-plan --json",
		},
		{name: "tab web action", args: []string{"tab", "web", "rm", "@3/web/2", "-L", "work", "--json", "--host", host}, want: "tab web rm -L work @3/web/2 --json"},
		{name: "tab web move", args: []string{"tab", "web", "mv", "@3/web/2", "1", "-L", "work", "--json", "--host", host}, want: "tab web mv -L work @3/web/2 1 --json"},
		{name: "exact tab web path", args: []string{"tab", "web", "ls", "@3", "-L", "work", "--json", "--host", host}, want: "tab web ls -L work @3 --json"},
		{name: "inventory across servers", args: []string{"mux", "inventory", "--json", "--host", host}, want: "mux inventory --limit 500 --json"},
		{name: "boards without a server", args: []string{"board", "show", "--json", "--host", host}, want: "board show --json"},
		{name: "remote await default", args: []string{"mux", "await", "%3", "-L", "work", "--json", "--host", host}, want: "mux await -L work --timeout 40 %3 --json"},
		{name: "passthrough", args: []string{"gui", "exec", "--detach", "--json", "--host", host, "--", "xterm", "-title", "Test"}, want: "gui exec --detach --json -- xterm -title Test"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			out, stderr, err := runHostCmd(t, tt.stdin, tt.args...)
			if err != nil || stderr != "" {
				t.Fatalf("exit = %d, stderr = %q, error = %v", exitCode(err), stderr, err)
			}
			checkHostArgvReceipt(t, out, tt.want, tt.wantRead)
		})
	}
}

func checkHostArgvReceipt(t *testing.T, out, argv, stdin string) {
	t.Helper()
	var got struct {
		Argv  []string `json:"argv"`
		Stdin string   `json:"stdin"`
	}
	if err := json.Unmarshal(readMCPEnvelope(t, out, 0).Result, &got); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Argv, strings.Fields(argv)) || got.Stdin != stdin {
		t.Fatalf("remote ran %q with stdin %q, want %q with stdin %q", got.Argv, got.Stdin, argv, stdin)
	}
}

func TestHostDispatchRegisteredRemote(t *testing.T) {
	listener, port := listenOnTunnelPort(t)
	_, handler := newMCPCommandHandler(t, hostDispatchStub)
	server := &httptest.Server{Listener: listener, Config: &http.Server{Handler: handler}}
	server.Start()
	t.Cleanup(server.Close)
	useMCPHosts(t)
	useMCPRemotes(t, remote.Remote{Name: "build-1", Target: "builder", LocalPort: port})
	out, stderr, err := runHostCmd(t, "", "mux", "panes", "-L", "work", "--json", "--host", "build-1")
	if err != nil || stderr != "" {
		t.Fatalf("run named remote: %q, %v", stderr, err)
	}
	checkHostArgvReceipt(t, out, "mux panes -L work --json", "")
}

func TestHostDispatchRegisteredDirectHost(t *testing.T) {
	hostURL, _ := serveHostDispatch(t)
	useMCPHosts(t, hosts.Host{Name: "loom2", URL: hostURL})
	useMCPRemotes(t, remote.Remote{Name: "loom2", Target: "shadowed", LocalPort: 3101})
	out, stderr, err := runHostCmd(t, "", "mux", "panes", "-L", "work", "--json", "--host", "loom2")
	if err != nil || stderr != "" {
		t.Fatalf("run named host: %q, %v", stderr, err)
	}
	checkHostArgvReceipt(t, out, "mux panes -L work --json", "")
}

func listenOnTunnelPort(t *testing.T) (net.Listener, int) {
	t.Helper()
	for port := portpolicy.Tunnel.Start; port <= portpolicy.Tunnel.End; port++ {
		listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err == nil {
			t.Cleanup(func() { listener.Close() })
			return listener, port
		}
	}
	t.Fatal("no available port in the reserved tunnel range")
	return nil, 0
}

func TestHostDispatchOutput(t *testing.T) {
	host, _ := serveHostDispatch(t)
	t.Run("local RunE replaced", func(t *testing.T) {
		out, _, err := runHostCmd(t, "", "status", "--json", "--host", host)
		if err != nil {
			t.Fatalf("remote status = %q, %v", out, err)
		}
		var result struct{ Source string }
		if err := json.Unmarshal(readMCPEnvelope(t, out, 0).Result, &result); err != nil || result.Source != "stub" {
			t.Fatalf("remote status = %q, %v", out, err)
		}
	})
	t.Run("text", func(t *testing.T) {
		out, stderr, err := runHostCmd(t, "", "skill", "mux", "--host", host)
		if err != nil || stderr != "" || out != "remote topic\nsecond line" {
			t.Fatalf("remote skill = stdout %q, stderr %q, %v", out, stderr, err)
		}
	})
	t.Run("text usage", func(t *testing.T) {
		out, stderr, err := runHostCmd(t, "", "mux", "snapshot", "show", "work", "--host", host)
		if exitCode(err) != exitUsage || out != "" || !strings.Contains(stderr, "invalid snapshot selection") {
			t.Fatalf("remote snapshot = stdout %q, stderr %q, exit %d, error %v", out, stderr, exitCode(err), err)
		}
	})
	t.Run("remote usage", func(t *testing.T) {
		out, _, err := runHostCmd(t, "", "mux", "kill", "%3", "-L", "work", "--json", "--host", host)
		if exitCode(err) != exitUsage {
			t.Fatalf("remote kill = %q, %v", out, err)
		}
		want := envelopeError{Code: "usage", Message: "remote rejected target", Hint: "check the pane", Reason: "fixture"}
		if got := readMCPEnvelope(t, out, exitUsage).Error; *got != want {
			t.Fatalf("remote error = %+v, want %+v", got, want)
		}
	})
	t.Run("unreachable", func(t *testing.T) {
		out, _, err := runHostCmd(t, "", "mux", "panes", "-L", "work", "--json", "--host", closedMCPHost(t))
		if exitCode(err) != 1 || readMCPEnvelope(t, out, 1).Error.Reason != "unreachable" {
			t.Fatalf("unreachable = %q, %v", out, err)
		}
	})
}

func TestHostDispatchRefusesBeforeRequest(t *testing.T) {
	host, hits := serveHostDispatch(t)
	pointConfigAt(t, host)
	useMCPHosts(t)
	useMCPRemotes(t, remote.Remote{Name: "build-1", Target: "builder", LocalPort: 3101})
	for _, tt := range []struct {
		name, message, hint string
		args                []string
		host                string
		json                bool
	}{
		{name: "no row", args: []string{"daemon", "status"}, host: host, message: "daemon status", hint: "rk mcp tools --host " + host},
		{name: "bare root", host: host, message: "RK_HOST / RK_PORT"},
		{name: "missing json", args: []string{"mux", "panes", "-L", "work"}, host: host, message: "add --json"},
		{name: "human diagnostic for silent verb", args: []string{"notify", "hello"}, host: host, message: "add --json"},
		{name: "missing server", args: []string{"mux", "panes", "--json"}, host: host, json: true, message: "needs -L <server>"},
		{name: "missing detach", args: []string{"gui", "exec", "xterm", "--json"}, host: host, json: true, message: "add --detach"},
		{name: "unexposed flag", args: []string{"mux", "send", "%3", "yes", "--force", "-L", "work", "--json"}, host: host, json: true, message: "--force is not available over --host", hint: "rk mcp tools send --host " + host},
		{name: "not one key", args: []string{"mux", "send", "%3", "--key", "Enter", "--key", "Up", "-L", "work", "--json"}, host: host, json: true, message: "only one --key"},
		{name: "unknown remote", args: []string{"mux", "panes", "--json", "-L", "work"}, host: "nope", json: true, message: "registered hosts: build-1"},
		{name: "empty host", args: []string{"mux", "panes", "--json", "-L", "work"}, json: true, message: "--host cannot be empty"},
		{name: "call-only image", args: []string{"gui", "shot", "--json"}, host: host, json: true, message: "returns an image", hint: "rk mcp call gui_shot --host " + host},
		{name: "call-only riff", args: []string{"riff", "--skill", "/test", "--json"}, host: host, json: true, message: "shared --skill and --cmd", hint: "rk mcp call riff --host " + host},
		{name: "invalid timeout", args: []string{"mux", "await", "%3", "-L", "work", "--timeout", "300", "--json"}, host: host, json: true, message: "timeout"},
		{name: "invalid web move destination", args: []string{"tab", "web", "mv", "@3/web/2", "nope", "-L", "work", "--json"}, host: host, json: true, message: `argument "to" must be an integer`},
		{name: "out of range web move destination", args: []string{"tab", "web", "mv", "@3/web/2", "0", "-L", "work", "--json"}, host: host, json: true, message: `argument "to" must be >= 1`},
		{name: "optional flag value", args: []string{"code", "exec", "ls", "--tab=@3", "--json"}, host: host, json: true, message: "the tool cannot carry --tab"},
		{name: "no implicit pane", args: []string{"tab", "show", "-L", "work", "--json"}, host: host, json: true, message: "no own pane or tab"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			args := append(append([]string(nil), tt.args...), "--host", tt.host)
			out, stderr, err := runHostCmd(t, "", args...)
			if exitCode(err) != exitUsage || hits.Load() != 0 {
				t.Fatalf("exit = %d, requests = %d, stdout = %q, stderr = %q, err = %v", exitCode(err), hits.Load(), out, stderr, err)
			}
			checkHostUsage(t, out, stderr, tt.json, tt.message, tt.hint)
		})
	}
}

func checkHostUsage(t *testing.T, out, stderr string, jsonOutput bool, message, hint string) {
	t.Helper()
	if jsonOutput {
		doc := readMCPEnvelope(t, out, exitUsage).Error
		if !strings.Contains(doc.Message, message) || hint != "" && doc.Hint != hint {
			t.Fatalf("error = %+v, want %q and hint %q", doc, message, hint)
		}
		return
	}
	if out != "" || !strings.Contains(stderr, message) || hint != "" && !strings.Contains(stderr, "\nHint: "+hint) {
		t.Fatalf("stdout = %q, stderr = %q, want message %q and hint %q", out, stderr, message, hint)
	}
}

func TestMCPToolChildRefusesHostBeforeResolution(t *testing.T) {
	const subprocessProbe = "RK_TEST_MCP_TOOL_CHILD"
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if os.Getenv(subprocessProbe) == "" {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMCPToolChildRefusesHostBeforeResolution$")
		cmd.Env = append(os.Environ(), subprocessProbe+"=1", mcp.ToolChildEnv+"=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("marked test process: %v\n%s", err, out)
		}
		return
	}

	checkMCPToolChildEnvironment(ctx, t)
	host, hits := serveHostDispatch(t)
	originalHosts := hostsPathFn
	hostsPathFn = func() (string, error) {
		t.Error("an MCP tool child attempted to resolve a registered host")
		return "", fmt.Errorf("unexpected host lookup")
	}
	t.Cleanup(func() { hostsPathFn = originalHosts })
	original := remotesPathFn
	remotesPathFn = func() (string, error) {
		t.Error("an MCP tool child attempted to resolve a registered remote")
		return "", fmt.Errorf("unexpected remote lookup")
	}
	t.Cleanup(func() { remotesPathFn = original })
	for _, args := range [][]string{
		{"code", "exec", "ls", "--json", "--host=" + host},
		{"code", "exec", "ls", "--json", "--host", "build-1"},
		{"mcp", "tools", "--json", "--host", host},
		{"mcp", "call", "status", "--host", host},
	} {
		t.Run(strings.Join(args[:3], " "), func(t *testing.T) {
			out, stderr, err := runHostCmd(t, "", args...)
			if exitCode(err) != exitUsage || hits.Load() != 0 {
				t.Fatalf("exit = %d, requests = %d, stdout = %q, stderr = %q, err = %v", exitCode(err), hits.Load(), out, stderr, err)
			}
			checkHostUsage(t, out, stderr, true, "--host is not available inside an MCP tool call", "")
		})
	}
}

func checkMCPToolChildEnvironment(ctx context.Context, t *testing.T) {
	t.Helper()
	if _, inherited := os.LookupEnv(mcp.ToolChildEnv); inherited {
		t.Error("the marked process kept the marker in its environment")
	}
	out, err := exec.CommandContext(ctx, "printenv", mcp.ToolChildEnv).Output()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 || len(out) != 0 {
		t.Errorf("printenv in the next process = %q, %v, want an unset marker", out, err)
	}
}

func TestHostDispatchCobraBoundary(t *testing.T) {
	host, hits := serveHostDispatch(t)
	for _, tt := range []struct {
		args []string
		want string
		code int
	}{
		{[]string{"mux", "panes", "--help"}, "Global Flags:", 0},
		{[]string{"daemon"}, "Available Commands:", 0},
		{[]string{"--version"}, "version", 0},
		{[]string{"mux", "panes", "--json", "--bogus"}, "unknown flag", 2},
		{[]string{"notify", "too", "many"}, "accepts 1", 2},
		{[]string{"mux", "send", "%3", "--answer", "--force"}, "in the group", 2},
	} {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			localOut, localErr, localRun := runHostCmd(t, "", tt.args...)
			out, stderr, err := runHostCmd(t, "", append(slices.Clone(tt.args), "--host", host)...)
			if hits.Load() != 0 || out != localOut || stderr != localErr || fmt.Sprint(err) != fmt.Sprint(localRun) || exitCode(err) != exitCode(localRun) {
				t.Fatalf("local = %q, %q, %v; --host = %q, %q, %v; requests = %d", localOut, localErr, localRun, out, stderr, err, hits.Load())
			}
			if !strings.Contains(out+stderr+fmt.Sprint(err), tt.want) || exitCode(err) != tt.code {
				t.Fatalf("stdout = %q, stderr = %q, exit = %d, want %q and exit %d", out, stderr, exitCode(err), tt.want, tt.code)
			}
		})
	}
}

func TestHostDispatchLocalContracts(t *testing.T) {
	host, hits := serveHostDispatch(t)
	t.Setenv("TMUX_PANE", "")
	for _, args := range [][]string{
		{"agent", "hook", "idle"},
		{"agent-hook", "idle"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			out, stderr, err := runHostCmd(t, "", append(slices.Clone(args), "--host", host)...)
			if out != "" || stderr != "" || err != nil || hits.Load() != 0 {
				t.Fatalf("hook = stdout %q, stderr %q, error %v, requests %d", out, stderr, err, hits.Load())
			}
		})
	}
	for _, args := range [][]string{{"mux", "guard"}, {"tmux-guard"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var forwarded []string
			original := tmuxGuardExec
			tmuxGuardExec = func(_ string, argv, _ []string) error {
				forwarded = slices.Clone(argv[1:])
				return nil
			}
			t.Cleanup(func() { tmuxGuardExec = original })
			want := []string{"--host", host, "list-panes"}
			_, _, err := runHostCmd(t, "", append(slices.Clone(args), want...)...)
			if err != nil || hits.Load() != 0 || !slices.Equal(forwarded, want) {
				t.Fatalf("guard forwarded %v (want %v), error %v, requests %d", forwarded, want, err, hits.Load())
			}
		})
	}
	t.Run("browse help", func(t *testing.T) {
		testBrowseHelpWithHost(t, host, hits)
	})
}

func testBrowseHelpWithHost(t *testing.T, host string, hits *atomic.Int32) {
	t.Helper()
	dir := t.TempDir()
	writeStub(t, dir, xdgOpenName, "#!/bin/sh\n", 0o755)
	t.Setenv("PATH", dir)
	var forwarded []string
	original := browseExec
	browseExec = func(_ string, argv, _ []string) error {
		forwarded = slices.Clone(argv[1:])
		fmt.Fprintln(rootCmd.OutOrStdout(), "opener help")
		return nil
	}
	t.Cleanup(func() { browseExec = original })
	local, _, localErr := runHostCmd(t, "", "browse", "--help")
	want := []string{"--help", "--host", host}
	out, stderr, err := runHostCmd(t, "", append([]string{"browse"}, want...)...)
	if err != nil || localErr != nil || out != local || out != "opener help\n" || stderr != "" {
		t.Fatalf("browse help = %q, %q, %v (local = %q, %v)", out, stderr, err, local, localErr)
	}
	if hits.Load() != 0 || !slices.Equal(forwarded, want) {
		t.Fatalf("browse forwarded %v (want %v), requests %d", forwarded, want, hits.Load())
	}
}
