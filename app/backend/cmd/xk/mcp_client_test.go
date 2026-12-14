package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"hexokit/internal/hosts"
	"hexokit/internal/mcpclient"
)

func useMCPHosts(t *testing.T, entries ...hosts.Host) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hosts.yaml")
	if len(entries) > 0 {
		if err := hosts.Save(path, hosts.File{Hosts: entries}); err != nil {
			t.Fatal(err)
		}
	}
	original := hostsPathFn
	hostsPathFn = func() (string, error) { return path, nil }
	t.Cleanup(func() { hostsPathFn = original })
}

func TestResolveMCPHost(t *testing.T) {
	useMCPHosts(t,
		hosts.Host{Name: "loom2", URL: "https://hk-loom2.tail1234.ts.net"},
		hosts.Host{Name: "shared", URL: "https://direct.tail1234.ts.net"},
	)
	pointConfigAt(t, "http://127.0.0.1:6124")
	tests := []struct {
		raw  string
		want mcpHost
	}{
		{"loom2", mcpHost{endpoint: "https://hk-loom2.tail1234.ts.net/mcp", kind: mcpHostDirect, hostName: "loom2"}},
		{"shared", mcpHost{endpoint: "https://direct.tail1234.ts.net/mcp", kind: mcpHostDirect, hostName: "shared"}},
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
	useMCPHosts(t,
		hosts.Host{Name: "b", URL: "https://b.tail1234.ts.net"},
		hosts.Host{Name: "a", URL: "https://a.tail1234.ts.net"},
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
	useMCPHosts(t,
		hosts.Host{Name: "c", URL: "https://c.tail1234.ts.net"},
		hosts.Host{Name: "a", URL: "https://a.tail1234.ts.net"},
		hosts.Host{Name: "b", URL: "https://b.tail1234.ts.net"},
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
			_, example, found := strings.Cut(doc.Message, "registered hosts: a, b, c; or pass a full URL such as ")
			if !found || example != tt.example || doc.Hint != "xk hosts list" {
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
	useMCPHosts(t)
	_, err := resolveMCPHost(t.Context(), "nope", true)
	if exitCode(err) != exitUsage || !strings.Contains(err.Error(), "no hosts are registered") {
		t.Fatalf("resolveMCPHost = %v, want usage error describing the empty store", err)
	}
}

func TestMCPClientErrorDocs(t *testing.T) {
	const endpoint = "http://box:6123/mcp"
	cause := errors.New("test cause")
	directHost := mcpHost{kind: mcpHostDirect, hostName: "loom2", endpoint: endpoint}
	urlHost := mcpHost{kind: mcpHostURL, endpoint: endpoint}
	tests := []struct {
		host mcpHost
		err  error
		want envelopeError
	}{
		{directHost, &mcpclient.UnreachableError{Endpoint: endpoint, Err: cause}, envelopeError{
			Code: "operational", Message: "mcp: no answer from " + endpoint + " (test cause)",
			Hint: "check that the host is online and reachable (xk hosts check loom2)", Reason: "unreachable",
		}},
		{urlHost, &mcpclient.UnreachableError{Endpoint: endpoint, Err: cause}, envelopeError{
			Code: "operational", Message: "mcp: no answer from " + endpoint + " (test cause)",
			Hint: "check the address, and that xk serve is running there (xk url --mcp on that machine prints its endpoint)", Reason: "unreachable",
		}},
		{directHost, &mcpclient.TimeoutError{Endpoint: endpoint, Tool: "status", After: mcpclient.CallTimeout, Err: cause}, envelopeError{
			Code: "operational", Message: "mcp: status on " + endpoint + " did not answer within 50s", Reason: "timeout",
		}},
		{directHost, &mcpclient.TimeoutError{Endpoint: endpoint, After: mcpclient.ListTimeout, Err: cause}, envelopeError{
			Code: "operational", Message: "mcp: tools/list on " + endpoint + " did not answer within 15s", Reason: "timeout",
		}},
		{directHost, &mcpclient.ProtocolError{Endpoint: endpoint, Err: cause}, envelopeError{
			Code: "operational", Message: "mcp: " + endpoint + " did not answer as an MCP server: test cause",
			Hint: "xk url --mcp on that machine prints its endpoint",
		}},
		{directHost, &mcpclient.UnknownToolError{Endpoint: endpoint, Message: `unknown tool "nope"`, Err: cause}, envelopeError{
			Code: "usage", Message: `unknown tool "nope"`, Hint: "xk mcp tools",
		}},
	}
	for _, tt := range tests {
		if got := mcpClientError(tt.host, "", tt.err); got != tt.want {
			t.Errorf("%T maps to %+v, want %+v", tt.err, got, tt.want)
		}
	}
}
