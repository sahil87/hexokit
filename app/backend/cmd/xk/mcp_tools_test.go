package main

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"hexokit/internal/mcp"
	"hexokit/internal/mcpclient"
	"hexokit/internal/testutil"
)

func serveMCPCommands(t *testing.T, stub string) (*mcp.Server, string) {
	t.Helper()
	server, handler := newMCPCommandHandler(t, stub)
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	return server, httpServer.URL
}

func newMCPCommandHandler(t *testing.T, stub string) (*mcp.Server, http.Handler) {
	t.Helper()
	dir := t.TempDir()
	testutil.WriteStub(t, dir, "rk-stub", "#!/bin/sh\n"+stub)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	server, err := mcp.New(mcp.Config{Root: rootCmd, Exe: filepath.Join(dir, "rk-stub"), Version: "v1-test", Logger: logger})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle(mcp.HTTPRoutePath, server.HTTPHandler(mcp.NewOriginPolicy(nil), logger))
	return server, mux
}

func runMCPCmd(t *testing.T, stdin string, args ...string) (string, string, error) {
	t.Helper()
	resetRootFlagState(t)
	reset := func() {
		resetFlagChanged(rootCmd, hostFlagName)
		resetFlagChanged(mcpCmd, "help")
		resetFlagChanged(mcpToolsCmd, "json", "help")
		resetFlagChanged(mcpCallCmd, "input", "help")
	}
	reset()
	t.Cleanup(reset)
	return captureRootCmd(t, stdin, append([]string{"mcp"}, args...)...)
}

func captureRootCmd(t *testing.T, stdin string, args ...string) (string, string, error) {
	t.Helper()
	var stdout, stderr strings.Builder
	rootCmd.SetIn(strings.NewReader(stdin))
	rootCmd.SetOut(&stdout)
	rootCmd.SetErr(&stderr)
	rootCmd.SetArgs(args)
	t.Cleanup(func() {
		rootCmd.SetIn(nil)
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		rootCmd.SetArgs(nil)
	})
	err := rootCmd.Execute()
	return stdout.String(), stderr.String(), err
}

func TestMCPToolsListing(t *testing.T) {
	server, host := serveMCPCommands(t, "exit 99")
	for _, tt := range []struct {
		name string
		args []string
		want []string
	}{
		{"full", nil, server.Tools()},
		{"filtered", []string{"status", "capture"}, []string{"capture", "status"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			out, _, err := runMCPCmd(t, "", append([]string{"tools", "--host", host, "--json"}, tt.args...)...)
			if err != nil {
				t.Fatal(err)
			}
			list := readMCPEnvelope(t, out, 0).Result
			var got struct {
				Endpoint string
				Server   mcpclient.ServerInfo
				Tools    []mcpclient.Tool
			}
			if err := json.Unmarshal(list, &got); err != nil {
				t.Fatal(err)
			}
			if got.Endpoint != host+mcp.HTTPRoutePath || got.Server.Name != "hexokit" || got.Server.Version != "v1-test" {
				t.Errorf("listing identifies %q and %+v", got.Endpoint, got.Server)
			}
			var names []string
			for _, tool := range got.Tools {
				names = append(names, tool.Name)
				if len(tool.InputSchema) == 0 || len(tool.Annotations) == 0 || tool.Description == "" {
					t.Errorf("incomplete listing for %q: %+v", tool.Name, tool)
				}
			}
			if !slices.Equal(names, tt.want) {
				t.Errorf("tool names = %v, want %v", names, tt.want)
			}
		})
	}
}

func TestMCPToolsTable(t *testing.T) {
	server, host := serveMCPCommands(t, "exit 99")
	out, _, err := runMCPCmd(t, "", "tools", "--host", host)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != len(server.Tools())+1 || strings.Join(strings.Fields(lines[0]), " ") != "TOOL INPUTS DESCRIPTION" {
		t.Fatalf("unexpected tools table:\n%s", out)
	}
	for i, name := range server.Tools() {
		if row := strings.Fields(lines[i+1]); len(row) == 0 || row[0] != name {
			t.Errorf("row %d = %v, want %s", i+1, row, name)
		}
	}
	out, _, err = runMCPCmd(t, "", "tools", "capture", "--host", host)
	lines = strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if err != nil || len(lines) != 2 || !strings.Contains(lines[1], "target* lines server") {
		t.Errorf("tools capture = %q, %v", out, err)
	}
}

func TestMCPToolsUnknownFilter(t *testing.T) {
	_, host := serveMCPCommands(t, "exit 99")
	out, stderr, err := runMCPCmd(t, "", "tools", "nope", "--host", host)
	if exitCode(err) != exitUsage || out != "" || !strings.Contains(stderr, `unknown tool "nope" — available tools:`) ||
		!strings.Contains(stderr, "capture") || !strings.Contains(stderr, "status") {
		t.Errorf("unexpected filter error: stdout=%q stderr=%q err=%v", out, stderr, err)
	}
	out, _, err = runMCPCmd(t, "", "tools", "nope", "--json", "--host", host)
	if exitCode(err) != exitUsage {
		t.Fatalf("JSON filter exit = %d, want 2", exitCode(err))
	}
	if doc := readMCPEnvelope(t, out, 2).Error; !strings.Contains(doc.Message, `unknown tool "nope"`) {
		t.Errorf("JSON filter error = %+v", doc)
	}
}

func TestMCPToolsFormat(t *testing.T) {
	schema := json.RawMessage(`{"properties":{"d":{},"c":{},"b":{},"a":{}},"required":["d","b"]}`)
	if got := mcpToolInputs(schema); got != "d* b* a c" {
		t.Errorf("inputs = %q", got)
	}
	if got := mcpToolInputs(json.RawMessage(`{"type":"object"}`)); got != "-" {
		t.Errorf("empty inputs = %q", got)
	}
	text := strings.Repeat("字", mcpDescriptionWidth+1) + "\nsecond line"
	if got := mcpToolDescription(text); utf8.RuneCountInString(got) != mcpDescriptionWidth || !strings.HasSuffix(got, "…") {
		t.Errorf("description = %q", got)
	}
	if got := mcpToolDescription("first line\nsecond line"); got != "first line" {
		t.Errorf("description = %q", got)
	}
}

func TestMCPToolsDiagnostics(t *testing.T) {
	host := closedMCPHost(t)
	out, stderr, err := runMCPCmd(t, "", "tools", "--host", host)
	if exitCode(err) != 1 || out != "" || !strings.Contains(stderr, "mcp: no answer from "+host+mcp.HTTPRoutePath) ||
		!strings.Contains(stderr, "Hint: check the address") {
		t.Errorf("tools failure: stdout=%q stderr=%q err=%v", out, stderr, err)
	}
	out, _, err = runMCPCmd(t, "", "tools", "--host", host, "--json")
	if exitCode(err) != 1 || readMCPEnvelope(t, out, 1).Error.Reason != "unreachable" {
		t.Errorf("tools --json failure: stdout=%q err=%v", out, err)
	}
}

func TestMCPClientHelpDump(t *testing.T) {
	mcpNode, ok := childByName(buildDump(rootCmd, displayVersion()).Root, "mcp")
	if !ok {
		t.Fatal("help-dump omits mcp")
	}
	for _, child := range []string{"tools", "call"} {
		node, ok := childByName(mcpNode, child)
		if !ok {
			t.Fatalf("help-dump omits mcp %s", child)
		}
		_, global, _ := strings.Cut(node.Text, "Global Flags:")
		if !strings.Contains(global, "--host string") || strings.Count(node.Text, "--host string") != 1 {
			t.Errorf("mcp %s help must show --host once under Global Flags", child)
		}
	}
	for _, args := range [][]string{{"bogus"}, {"call"}, {"call", "status", "--json"}} {
		out, _, err := runMCPCmd(t, "", args...)
		if exitCode(err) != exitUsage || out != "" {
			t.Errorf("xk mcp %v = %q, %v; want exit 2 and no document", args, out, err)
		}
	}
}

func TestMCPClientUsesLocalDaemonWithoutHost(t *testing.T) {
	_, endpoint := serveMCPCommands(t, "printf '%s\\n' '{\"ok\":true,\"result\":{\"local\":true}}'")
	pointConfigAt(t, endpoint)
	t.Run("tools", func(t *testing.T) {
		out, _, err := runMCPCmd(t, "", "tools", "status", "--json")
		if err != nil || !strings.Contains(string(readMCPEnvelope(t, out, 0).Result), endpoint+"/mcp") {
			t.Fatalf("local listing = %q, %v", out, err)
		}
	})
	t.Run("call", func(t *testing.T) {
		out, _, err := runMCPCmd(t, "", "call", "status")
		if err != nil {
			t.Fatalf("local call = %q, %v", out, err)
		}
		var result struct{ Local bool }
		if err := json.Unmarshal(readMCPEnvelope(t, out, 0).Result, &result); err != nil || !result.Local {
			t.Fatalf("local call = %q, %v", out, err)
		}
	})
}
