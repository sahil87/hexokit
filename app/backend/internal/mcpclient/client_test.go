package mcpclient

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"rk/internal/mcp"
	"rk/internal/testutil"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/spf13/cobra"
)

func testMCPHandler(t *testing.T) http.Handler {
	t.Helper()
	root := &cobra.Command{Use: "rk"}
	root.AddCommand(&cobra.Command{Use: "capture"}, &cobra.Command{Use: "bad"}, &cobra.Command{Use: "text"})
	dir := t.TempDir()
	testutil.WriteStub(t, dir, "rk-stub", `#!/bin/sh
case "$1" in
	capture) printf '%s\n' '{"ok":true,"result":{"n":1}}' ;;
	bad) printf '%s\n' '{"ok":false,"error":{"code":"usage","message":"bad target"}}'; exit 2 ;;
	text) printf '%s\n' 'plain text' ;;
esac
`)
	server, err := mcp.New(mcp.Config{
		Root: root, Exe: filepath.Join(dir, "rk-stub"), Version: "v1-test",
		Table: []mcp.Row{
			{Tool: "text", Path: "text", Result: mcp.ResultText, Description: "A text tool"},
			{Tool: "capture", Path: "capture", Description: "Capture a pane",
				Annotations: mcp.Annotations{ReadOnly: true},
				Args:        []mcp.Arg{{Name: "target", Positional: 1, Required: true, Description: "Pane ID"}}},
			{Tool: "bad", Path: "bad", Description: "Return a usage error"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return server.HTTPHandler(mcp.NewOriginPolicy(nil), logger)
}

func TestClientRoundTrip(t *testing.T) {
	handler := testMCPHandler(t)
	type request struct{ method, origin, session string }
	var mu sync.Mutex
	var requests []request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		requests = append(requests, request{req.Method, req.Header.Get("Origin"), req.Header.Get("Mcp-Session-Id")})
		mu.Unlock()
		handler.ServeHTTP(w, req)
	}))
	defer server.Close()
	client := &Client{Endpoint: server.URL + mcp.HTTPRoutePath, Version: "v2-test"}
	checkListing(t, client)
	checkCalls(t, client)

	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 10 {
		t.Errorf("got %d requests, want discover plus one POST for each of five operations", len(requests))
	}
	for _, got := range requests {
		if want := (request{method: http.MethodPost}); got != want {
			t.Errorf("request = %+v, want %+v", got, want)
		}
	}
}

func checkListing(t *testing.T, client *Client) {
	t.Helper()
	list, err := client.ListTools(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if want := (ServerInfo{Name: "run-kit", Version: "v1-test"}); list.Server != want {
		t.Errorf("server = %+v, want %+v", list.Server, want)
	}
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
		if !json.Valid(tool.InputSchema) || !json.Valid(tool.Annotations) || tool.Description == "" {
			t.Errorf("incomplete tool entry: %+v", tool)
		}
	}
	if want := []string{"bad", "capture", "text"}; !slices.Equal(names, want) {
		t.Errorf("tool names = %v, want %v", names, want)
	}
}

func checkCalls(t *testing.T, client *Client) {
	t.Helper()
	tests := []struct {
		tool  string
		input json.RawMessage
		text  string
		fail  bool
	}{
		{"capture", json.RawMessage(`{"target":"%3"}`), `{"n":1}`, false},
		{"text", nil, "plain text", false},
		{"bad", nil, `{"code":"usage","message":"bad target"}`, true},
		{"capture", nil, `{"code":"usage","message":"missing required argument \"target\""}`, true},
	}
	for _, tt := range tests {
		got, err := client.CallTool(t.Context(), tt.tool, tt.input)
		if err != nil || strings.TrimSpace(got.Text) != tt.text || got.IsError != tt.fail || got.Omitted != 0 {
			t.Errorf("CallTool(%q, %s) = %+v, %v; want %q, isError=%v", tt.tool, tt.input, got, err, tt.text, tt.fail)
		}
	}
}

func TestClientUnknownTool(t *testing.T) {
	server := httptest.NewServer(testMCPHandler(t))
	defer server.Close()
	client := &Client{Endpoint: server.URL + mcp.HTTPRoutePath}
	_, err := client.CallTool(t.Context(), "missing", nil)
	var unknown *UnknownToolError
	var rpc *jsonrpc.Error
	if !errors.As(err, &unknown) || unknown.Message != `unknown tool "missing"` ||
		unknown.Endpoint != client.Endpoint || !errors.As(err, &rpc) || rpc.Code != jsonrpc.CodeInvalidParams {
		t.Fatalf("CallTool error = %v, want unknown tool with its JSON-RPC cause", err)
	}
}

func TestClientUnreachable(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	client := &Client{Endpoint: "http://" + listener.Addr().String() + mcp.HTTPRoutePath}
	listener.Close()
	_, err = client.ListTools(t.Context())
	var unreachable *UnreachableError
	var urlErr *url.Error
	if !errors.As(err, &unreachable) || unreachable.Endpoint != client.Endpoint || !errors.As(err, &urlErr) {
		t.Fatalf("ListTools error = %v, want unreachable wrapping a URL error", err)
	}
}

func TestClientProtocolErrors(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusForbidden, http.StatusNotFound, http.StatusBadGateway} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				w.WriteHeader(status)
				io.WriteString(w, "<html></html>")
			}))
			defer server.Close()
			client := &Client{Endpoint: server.URL + mcp.HTTPRoutePath}
			_, err := client.ListTools(t.Context())
			var protocol *ProtocolError
			if !errors.As(err, &protocol) || protocol.Endpoint != client.Endpoint || errors.Unwrap(protocol) == nil {
				t.Fatalf("ListTools error = %v, want protocol error with cause", err)
			}
		})
	}
}

func TestClientTimeout(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		io.Copy(io.Discard, req.Body)
		select {
		case <-req.Context().Done():
		case <-release:
		}
	}))
	defer server.Close()
	defer close(release)

	const deadline = 200 * time.Millisecond
	client := &Client{Endpoint: server.URL + mcp.HTTPRoutePath, callTimeout: deadline}
	start := time.Now()
	_, err := client.CallTool(t.Context(), "capture", nil)
	var timeout *TimeoutError
	if !errors.As(err, &timeout) || timeout.Tool != "capture" || timeout.After != deadline ||
		timeout.Endpoint != client.Endpoint || errors.Unwrap(timeout) == nil {
		t.Fatalf("CallTool error = %v, want timeout with cause after %s", err, deadline)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("CallTool took %s with a %s timeout", elapsed, deadline)
	}
}
