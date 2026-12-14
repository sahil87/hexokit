package mcpclient

import (
	"context"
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
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"hexokit/internal/mcp"
	"hexokit/internal/testutil"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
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
	if want := (ServerInfo{Name: "hexokit", Version: "v1-test"}); list.Server != want {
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

func serveTestSDK(t *testing.T, server *mcpsdk.Server) string {
	t.Helper()
	handler := mcpsdk.NewStreamableHTTPHandler(
		func(*http.Request) *mcpsdk.Server { return server },
		&mcpsdk.StreamableHTTPOptions{Stateless: true},
	)
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	return httpServer.URL + mcp.HTTPRoutePath
}

func TestClientToolPages(t *testing.T) {
	for _, scenario := range []string{"complete", "null entry", "cursor cycle"} {
		t.Run(scenario, func(t *testing.T) {
			server := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "fixture"}, nil)
			var requests atomic.Int32
			server.AddReceivingMiddleware(func(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
				return func(ctx context.Context, method string, req mcpsdk.Request) (mcpsdk.Result, error) {
					params, ok := req.GetParams().(*mcpsdk.ListToolsParams)
					if !ok {
						return next(ctx, method, req)
					}
					if requests.Add(1) > 3 {
						return nil, errors.New("client fetched a page a second time")
					}
					return fixtureToolPage(scenario, params.Cursor), nil
				}
			})
			client := &Client{Endpoint: serveTestSDK(t, server)}
			listing, err := client.ListTools(t.Context())
			switch scenario {
			case "complete":
				if err != nil || len(listing.Tools) != 2 || listing.Tools[0].Name != "alpha" || listing.Tools[1].Name != "zeta" {
					t.Fatalf("listing = %+v, %v, want two tools sorted across pages", listing, err)
				}
			case "null entry":
				assertListProtocolError(t, err, "empty tool entry")
			case "cursor cycle":
				assertListProtocolError(t, err, "repeated page cursor")
				if got := requests.Load(); got != 3 {
					t.Errorf("tools/list requests = %d, want 3 distinct pages", got)
				}
			}
		})
	}
}

func fixtureToolPage(scenario, cursor string) *mcpsdk.ListToolsResult {
	alpha := &mcpsdk.Tool{Name: "alpha", InputSchema: json.RawMessage(`{"type":"object"}`)}
	zeta := &mcpsdk.Tool{Name: "zeta", InputSchema: json.RawMessage(`{"type":"object"}`)}
	if scenario == "null entry" {
		return &mcpsdk.ListToolsResult{Tools: []*mcpsdk.Tool{alpha, nil}}
	}
	if cursor == "" {
		return &mcpsdk.ListToolsResult{Tools: []*mcpsdk.Tool{zeta}, NextCursor: "second"}
	}
	next := ""
	if scenario == "cursor cycle" {
		next = "second"
		if cursor == "second" {
			next = "third"
		}
	}
	return &mcpsdk.ListToolsResult{Tools: []*mcpsdk.Tool{alpha}, NextCursor: next}
}

func assertListProtocolError(t *testing.T, err error, message string) {
	t.Helper()
	var protocol *ProtocolError
	if !errors.As(err, &protocol) || !strings.Contains(protocol.Error(), message) {
		t.Errorf("listing error = %v, want ProtocolError containing %q", err, message)
	}
}

func TestListToolPagesStopsAtDeadline(t *testing.T) {
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	calls := 0
	_, err := listToolPages(ctx, func(context.Context, *mcpsdk.ListToolsParams) (*mcpsdk.ListToolsResult, error) {
		calls++
		return &mcpsdk.ListToolsResult{NextCursor: "another-page"}, nil
	})
	if !errors.Is(err, context.DeadlineExceeded) || calls != 0 {
		t.Errorf("listToolPages = %v after %d fetches, want deadline before a cached page can be read", err, calls)
	}
}

type refuseAfterDiscovery struct {
	http.RoundTripper
	attempts atomic.Int32
}

func (rt *refuseAfterDiscovery) RoundTrip(req *http.Request) (*http.Response, error) {
	if rt.attempts.Add(1) > 1 {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
	}
	return rt.RoundTripper.RoundTrip(req)
}

func TestClientUnreachableAfterDiscovery(t *testing.T) {
	server := httptest.NewServer(testMCPHandler(t))
	defer server.Close()
	transport := &refuseAfterDiscovery{RoundTripper: server.Client().Transport}
	client := &Client{
		Endpoint:   server.URL + mcp.HTTPRoutePath,
		HTTPClient: &http.Client{Transport: transport},
	}
	_, err := client.ListTools(t.Context())
	var unreachable *UnreachableError
	var urlErr *url.Error
	if !errors.As(err, &unreachable) || !errors.As(err, &urlErr) ||
		!errors.Is(err, syscall.ECONNREFUSED) || transport.attempts.Load() != 2 {
		t.Fatalf("ListTools error = %v after %d requests, want unreachable on the second POST", err, transport.attempts.Load())
	}
}

func TestClientJoinsTextBlocks(t *testing.T) {
	server := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "fixture"}, nil)
	server.AddTool(&mcpsdk.Tool{Name: "read", InputSchema: json.RawMessage(`{"type":"object"}`)},
		func(context.Context, *mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
			return &mcpsdk.CallToolResult{Content: []mcpsdk.Content{
				&mcpsdk.TextContent{Text: "first"},
				&mcpsdk.ImageContent{Data: []byte{1}, MIMEType: "image/png"},
				&mcpsdk.TextContent{Text: "second"},
				&mcpsdk.TextContent{Text: "third"},
			}}, nil
		})
	client := &Client{Endpoint: serveTestSDK(t, server)}
	result, err := client.CallTool(t.Context(), "read", nil)
	if want := (Result{Text: "first\nsecond\nthird", Omitted: 1}); err != nil || result != want {
		t.Fatalf("CallTool = %+v, %v, want %+v", result, err, want)
	}
}

func TestListToolPagesStopsBetweenPages(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	_, err := listToolPages(ctx, func(context.Context, *mcpsdk.ListToolsParams) (*mcpsdk.ListToolsResult, error) {
		calls++
		cancel()
		return &mcpsdk.ListToolsResult{NextCursor: "another-page"}, nil
	})
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Errorf("listToolPages = %v after %d fetches, want cancellation after one page", err, calls)
	}
}
