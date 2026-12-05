package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"rk/internal/mcpclient"
	"rk/internal/remote"
)

func useMCPRemotes(t *testing.T, remotes ...remote.Remote) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "remotes.yaml")
	if len(remotes) > 0 {
		if err := remote.Save(path, remote.File{Remotes: remotes}); err != nil {
			t.Fatal(err)
		}
	}
	original := remotesPathFn
	remotesPathFn = func() (string, error) { return path, nil }
	t.Cleanup(func() { remotesPathFn = original })
}

func TestResolveMCPHost(t *testing.T) {
	useMCPRemotes(t, remote.Remote{Name: "build-1", Target: "builder", LocalPort: 3101})
	pointConfigAt(t, "http://127.0.0.1:6124")
	tests := []struct {
		raw  string
		want mcpHost
	}{
		{"build-1", mcpHost{endpoint: "http://127.0.0.1:3101/mcp", kind: mcpHostRemote, remoteName: "build-1"}},
		{"http://box:6123", mcpHost{endpoint: "http://box:6123/mcp", kind: mcpHostURL}},
		{"http://box:6123/?a=b", mcpHost{endpoint: "http://box:6123/mcp?a=b", kind: mcpHostURL}},
		{"https://box.ts.net/custom/mcp", mcpHost{endpoint: "https://box.ts.net/custom/mcp", kind: mcpHostURL}},
		{"", mcpHost{endpoint: "http://127.0.0.1:6124/mcp", kind: mcpHostLocal}},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			host, err := resolveMCPHost(t.Context(), tt.raw, tt.raw != "")
			if err != nil || host != tt.want {
				t.Errorf("resolveMCPHost(%q) = %+v, %v; want %+v", tt.raw, host, err, tt.want)
			}
		})
	}
}

func TestResolveMCPHostUsageErrors(t *testing.T) {
	useMCPRemotes(t,
		remote.Remote{Name: "b", Target: "build-b", LocalPort: 3102},
		remote.Remote{Name: "a", Target: "build-a", LocalPort: 3101},
	)
	for _, raw := range []string{"", "ssh://box", "http:///mcp", "https://:6123", "http://user:password@box"} {
		t.Run(raw, func(t *testing.T) {
			_, err := resolveMCPHost(t.Context(), raw, true)
			if exitCode(err) != exitUsage {
				t.Fatalf("resolveMCPHost(%q) = %v, want usage error", raw, err)
			}
		})
	}
}

func TestMCPUnknownHostExamples(t *testing.T) {
	useMCPRemotes(t,
		remote.Remote{Name: "b", Target: "build-b", LocalPort: 3102},
		remote.Remote{Name: "a", Target: "build-a", LocalPort: 3101},
	)
	for _, tt := range []struct{ raw, example string }{
		{"nope", "http://nope:6123"},
		{"box:6123", "http://box:6123"},
		{"[::1]:6124", "http://[::1]:6124"},
		{"user@box", "http://box:6123"},
		{"box:invalid", "http://box:6123"},
		{"with spaces", "http://box:6123"},
		{":6123", "http://box:6123"},
	} {
		t.Run(tt.raw, func(t *testing.T) {
			host, err := resolveMCPHost(t.Context(), tt.raw, true)
			if exitCode(err) != exitUsage {
				t.Fatalf("resolveMCPHost(%q) = %v, want usage error", tt.raw, err)
			}
			doc := mcpHostError(host, err)
			_, example, found := strings.Cut(doc.Message, "registered remotes: a, b; or pass a full URL such as ")
			if !found || example != tt.example || doc.Hint != "rk remote list" {
				t.Fatalf("unknown host diagnostic = %+v, want complete example URL %q", doc, tt.example)
			}
			resolved, err := resolveMCPHost(t.Context(), example, true)
			if err != nil || resolved.kind != mcpHostURL || resolved.endpoint != example+"/mcp" {
				t.Errorf("printed example %q resolves to %+v, %v", example, resolved, err)
			}
		})
	}
}

func TestResolveMCPHostEmptyStore(t *testing.T) {
	useMCPRemotes(t)
	_, err := resolveMCPHost(t.Context(), "nope", true)
	if exitCode(err) != exitUsage || !strings.Contains(err.Error(), "no remotes are registered") {
		t.Fatalf("resolveMCPHost = %v, want usage error describing the empty store", err)
	}
}

func TestMCPClientErrorDocs(t *testing.T) {
	const endpoint = "http://box:6123/mcp"
	cause := errors.New("test cause")
	remoteHost := mcpHost{kind: mcpHostRemote, remoteName: "box", endpoint: endpoint}
	tests := []struct {
		err  error
		want envelopeError
	}{
		{&mcpclient.UnreachableError{Endpoint: endpoint, Err: cause}, envelopeError{
			Code: "operational", Message: "mcp: no answer from " + endpoint + " (test cause)",
			Hint: "rk remote connect box", Reason: "unreachable",
		}},
		{&mcpclient.TimeoutError{Endpoint: endpoint, Tool: "status", After: mcpclient.CallTimeout, Err: cause}, envelopeError{
			Code: "operational", Message: "mcp: status on " + endpoint + " did not answer within 50s", Reason: "timeout",
		}},
		{&mcpclient.TimeoutError{Endpoint: endpoint, After: mcpclient.ListTimeout, Err: cause}, envelopeError{
			Code: "operational", Message: "mcp: tools/list on " + endpoint + " did not answer within 15s", Reason: "timeout",
		}},
		{&mcpclient.ProtocolError{Endpoint: endpoint, Err: cause}, envelopeError{
			Code: "operational", Message: "mcp: " + endpoint + " did not answer as an MCP server: test cause",
			Hint: "rk url --mcp on that machine prints its endpoint",
		}},
		{&mcpclient.UnknownToolError{Endpoint: endpoint, Message: `unknown tool "nope"`, Err: cause}, envelopeError{
			Code: "usage", Message: `unknown tool "nope"`, Hint: "rk mcp tools",
		}},
	}
	for _, tt := range tests {
		if got := mcpClientError(remoteHost, "", tt.err); got != tt.want {
			t.Errorf("%T maps to %+v, want %+v", tt.err, got, tt.want)
		}
	}
}
