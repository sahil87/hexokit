package mcpclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
)

var errMethodDeadline = errors.New("MCP method deadline exceeded")

type UnreachableError struct {
	Endpoint string
	Err      error
}

func (e *UnreachableError) Error() string {
	return fmt.Sprintf("MCP endpoint %s: %v", e.Endpoint, e.Err)
}
func (e *UnreachableError) Unwrap() error { return e.Err }

type TimeoutError struct {
	Endpoint string
	Tool     string
	After    time.Duration
	Err      error
}

func (e *TimeoutError) Error() string {
	return fmt.Sprintf("MCP endpoint %s did not answer within %s: %v", e.Endpoint, e.After, e.Err)
}
func (e *TimeoutError) Unwrap() error { return e.Err }

type UnknownToolError struct {
	Endpoint string
	Tool     string
	Message  string
	Err      error
}

func (e *UnknownToolError) Error() string {
	return fmt.Sprintf("MCP endpoint %s: %s", e.Endpoint, e.Message)
}
func (e *UnknownToolError) Unwrap() error { return e.Err }

type ProtocolError struct {
	Endpoint string
	Err      error
}

func (e *ProtocolError) Error() string { return fmt.Sprintf("MCP endpoint %s: %v", e.Endpoint, e.Err) }
func (e *ProtocolError) Unwrap() error { return e.Err }

func (c *Client) unknownTool(tool string, err error) *UnknownToolError {
	var rpcErr *jsonrpc.Error
	if errors.As(err, &rpcErr) && rpcErr.Code == jsonrpc.CodeInvalidParams {
		return &UnknownToolError{Endpoint: c.Endpoint, Tool: tool, Message: rpcErr.Message, Err: err}
	}
	return nil
}

func (c *Client) classify(ctx context.Context, transport *postTransport, tool string, timeout time.Duration, err error) error {
	if errors.Is(context.Cause(ctx), errMethodDeadline) && (transport.connected.Load() || transport.answered.Load()) {
		return &TimeoutError{Endpoint: c.Endpoint, Tool: tool, After: timeout, Err: err}
	}
	var urlErr *url.Error
	var netErr net.Error
	if !transport.answered.Load() && (errors.As(err, &urlErr) || errors.As(err, &netErr)) {
		return &UnreachableError{Endpoint: c.Endpoint, Err: err}
	}
	return &ProtocolError{Endpoint: c.Endpoint, Err: err}
}
