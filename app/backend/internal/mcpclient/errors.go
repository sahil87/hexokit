package mcpclient

import (
	"context"
	"errors"
	"fmt"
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

// unansweredRequestError follows the transport error through the SDK so a
// successful discovery cannot mask a later request's connection failure.
type unansweredRequestError struct{ err error }

func (e *unansweredRequestError) Error() string { return e.err.Error() }
func (e *unansweredRequestError) Unwrap() error { return e.err }

func (c *Client) classify(ctx context.Context, transport *postTransport, tool string, timeout time.Duration, err error) error {
	if errors.Is(context.Cause(ctx), errMethodDeadline) {
		if connected := transport.lastConnected.Load(); connected != nil && connected.Load() {
			return &TimeoutError{Endpoint: c.Endpoint, Tool: tool, After: timeout, Err: err}
		}
		return &UnreachableError{Endpoint: c.Endpoint, Err: err}
	}
	var unanswered *unansweredRequestError
	if errors.As(err, &unanswered) {
		return &UnreachableError{Endpoint: c.Endpoint, Err: err}
	}
	return &ProtocolError{Endpoint: c.Endpoint, Err: err}
}
