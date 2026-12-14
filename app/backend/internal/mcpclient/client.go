// Package mcpclient lists and calls run-kit's MCP tools over streamable HTTP.
package mcpclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptrace"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"hexokit/internal/mcp"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	// CallTimeout gives the server time to return its own timeout result.
	CallTimeout    = mcp.ToolTimeoutCap + 5*time.Second
	ListTimeout    = 15 * time.Second
	ConnectTimeout = 5 * time.Second
)

// Client opens a fresh SDK session for each operation at Endpoint.
type Client struct {
	Endpoint   string
	Version    string
	HTTPClient *http.Client // nil uses a transport with ConnectTimeout

	callTimeout time.Duration
}

type Listing struct {
	Server ServerInfo
	Tools  []Tool
}

type ServerInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
	Annotations json.RawMessage `json:"annotations,omitempty"`
}

// Result carries the MCP error flag and the text blocks joined by newlines.
type Result struct {
	Text    string
	IsError bool
	Omitted int // number of non-text blocks
}

func (c *Client) ListTools(ctx context.Context) (Listing, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, ListTimeout, errMethodDeadline)
	defer cancel()
	transport := c.newTransport(ctx)
	defer transport.closeIdleConnections()
	classify := func(err error) error {
		return c.classify(ctx, transport, "", ListTimeout, err)
	}

	session, err := c.connect(ctx, transport)
	if err != nil {
		return Listing{}, classify(err)
	}
	defer session.Close()

	info := session.InitializeResult().ServerInfo
	if info == nil {
		return Listing{}, classify(errors.New("missing MCP server info"))
	}
	tools, err := listToolPages(ctx, session.ListTools)
	if err != nil {
		return Listing{}, classify(err)
	}
	slices.SortFunc(tools, func(a, b Tool) int { return strings.Compare(a.Name, b.Name) })
	return Listing{Server: ServerInfo{Name: info.Name, Version: info.Version}, Tools: tools}, nil
}

func listToolPages(ctx context.Context, fetch func(context.Context, *mcpsdk.ListToolsParams) (*mcpsdk.ListToolsResult, error)) ([]Tool, error) {
	tools := []Tool{}
	seen := make(map[string]struct{})
	params := &mcpsdk.ListToolsParams{}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		page, err := fetch(ctx, params)
		if err != nil {
			return nil, err
		}
		for _, tool := range page.Tools {
			entry, err := listedTool(tool)
			if err != nil {
				return nil, err
			}
			tools = append(tools, entry)
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		cursor := page.NextCursor
		if cursor == "" {
			return tools, nil
		}
		// A repeated cursor can resolve from the SDK cache without an HTTP request.
		if _, repeated := seen[cursor]; repeated {
			return nil, fmt.Errorf("MCP tools/list repeated page cursor %q", cursor)
		}
		seen[cursor] = struct{}{}
		params.Cursor = cursor
	}
}

func listedTool(tool *mcpsdk.Tool) (Tool, error) {
	entry := Tool{Name: tool.Name, Description: tool.Description}
	schema, err := json.Marshal(tool.InputSchema)
	if err != nil {
		return Tool{}, fmt.Errorf("encoding %q input schema: %w", tool.Name, err)
	}
	entry.InputSchema = schema
	if tool.Annotations != nil {
		annotations, err := json.Marshal(tool.Annotations)
		if err != nil {
			return Tool{}, fmt.Errorf("encoding %q annotations: %w", tool.Name, err)
		}
		entry.Annotations = annotations
	}
	return entry, nil
}

func (c *Client) CallTool(ctx context.Context, name string, input json.RawMessage) (Result, error) {
	timeout := c.callTimeout
	if timeout == 0 {
		timeout = CallTimeout
	}
	ctx, cancel := context.WithTimeoutCause(ctx, timeout, errMethodDeadline)
	defer cancel()
	transport := c.newTransport(ctx)
	defer transport.closeIdleConnections()

	session, err := c.connect(ctx, transport)
	if err != nil {
		return Result{}, c.classify(ctx, transport, name, timeout, err)
	}
	defer session.Close()

	if len(input) == 0 {
		input = json.RawMessage(`{}`)
	}
	reply, err := session.CallTool(ctx, &mcpsdk.CallToolParams{Name: name, Arguments: input})
	if err != nil {
		if unknown := c.unknownTool(name, err); unknown != nil {
			return Result{}, unknown
		}
		return Result{}, c.classify(ctx, transport, name, timeout, err)
	}
	result := Result{IsError: reply.IsError}
	var text []string
	for _, block := range reply.Content {
		if content, ok := block.(*mcpsdk.TextContent); ok {
			text = append(text, content.Text)
		} else {
			result.Omitted++
		}
	}
	result.Text = strings.Join(text, "\n")
	return result, nil
}

func (c *Client) connect(ctx context.Context, transport *postTransport) (*mcpsdk.ClientSession, error) {
	httpClient := http.Client{}
	if c.HTTPClient != nil {
		httpClient = *c.HTTPClient
	}
	httpClient.Transport = transport
	httpClient.Jar = nil
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error {
		// The selected endpoint must receive the POST with its original method.
		return http.ErrUseLastResponse
	}
	client := mcpsdk.NewClient(
		&mcpsdk.Implementation{Name: "hexokit", Version: c.Version},
		&mcpsdk.ClientOptions{Capabilities: &mcpsdk.ClientCapabilities{}},
	)
	client.AddSendingMiddleware(validateToolEntries)
	return client.Connect(ctx, &mcpsdk.StreamableClientTransport{
		Endpoint: c.Endpoint, HTTPClient: &httpClient,
		DisableStandaloneSSE: true, MaxRetries: -1,
	}, nil)
}

// The SDK filters tool annotations after its sending middleware runs. Reject
// null entries here because the filter expects every decoded tool to exist.
func validateToolEntries(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
	return func(ctx context.Context, method string, req mcpsdk.Request) (mcpsdk.Result, error) {
		result, err := next(ctx, method, req)
		if page, ok := result.(*mcpsdk.ListToolsResult); ok {
			for _, tool := range page.Tools {
				if tool == nil {
					return nil, errors.New("empty tool entry in MCP listing")
				}
			}
		}
		return result, err
	}
}

// postTransport keeps SDK requests on the stateless transport and tracks
// connectivity for the current POST even if the SDK returns a context error.
type postTransport struct {
	ctx                  context.Context
	next                 http.RoundTripper
	closeIdleConnections func()
	lastConnected        atomic.Pointer[atomic.Bool]
}

func (c *Client) newTransport(ctx context.Context) *postTransport {
	if c.HTTPClient != nil && c.HTTPClient.Transport != nil {
		return &postTransport{ctx: ctx, next: c.HTTPClient.Transport, closeIdleConnections: func() {}}
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: ConnectTimeout}).DialContext
	return &postTransport{ctx: ctx, next: transport, closeIdleConnections: transport.CloseIdleConnections}
}

func (t *postTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// The SDK sends cancellation notifications with a detached context. An
	// unresponsive endpoint must not block the caller beyond its deadline.
	if err := t.ctx.Err(); err != nil {
		return nil, err
	}
	if req.URL.User != nil {
		return nil, errors.New("MCP URL must not contain credentials")
	}
	if req.Method != http.MethodPost {
		return nil, fmt.Errorf("stateless MCP transport does not support %s", req.Method)
	}
	connected := new(atomic.Bool)
	t.lastConnected.Store(connected)
	ctx := httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { connected.Store(true) },
	})
	resp, err := t.next.RoundTrip(req.WithContext(ctx))
	if resp != nil {
		connected.Store(true)
	} else if err != nil {
		err = &unansweredRequestError{err: err}
	}
	return resp, err
}
