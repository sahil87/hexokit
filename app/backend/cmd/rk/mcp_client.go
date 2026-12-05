package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"rk/internal/mcp"
	"rk/internal/mcpclient"
	"rk/internal/portpolicy"
	"rk/internal/remote"

	"github.com/spf13/cobra"
)

type mcpHostKind int

const (
	mcpHostLocal mcpHostKind = iota
	mcpHostURL
	mcpHostRemote
)

type mcpHost struct {
	endpoint   string
	kind       mcpHostKind
	remoteName string
}

func resolveCommandMCPHost(cmd *cobra.Command) (mcpHost, error) {
	return resolveMCPHost(cmd.Context(), commandHost, cmd.Flags().Changed(hostFlagName))
}

func resolveMCPHost(ctx context.Context, raw string, supplied bool) (mcpHost, error) {
	if !supplied {
		return mcpHost{endpoint: resolveOrigin(ctx) + mcp.HTTPRoutePath, kind: mcpHostLocal}, nil
	}
	if raw == "" {
		return mcpHost{}, usageError(errors.New("mcp: --host cannot be empty"))
	}
	if strings.ContainsAny(raw, "/?#") {
		host := mcpHost{kind: mcpHostURL}
		u := parseMCPURL(raw)
		if u == nil {
			return host, usageError(errors.New("mcp: --host needs an http:// or https:// URL with a host and no credentials"))
		}
		if u.EscapedPath() == "" || u.EscapedPath() == "/" {
			u.Path = mcp.HTTPRoutePath
		}
		host.endpoint = u.String()
		return host, nil
	}
	return resolveMCPRemote(raw)
}

func parseMCPURL(raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return nil
	}
	return u
}

func resolveMCPRemote(raw string) (mcpHost, error) {
	host := mcpHost{kind: mcpHostRemote}
	path, err := remotesPathFn()
	if err != nil {
		return host, err
	}
	store, err := remote.Load(path)
	if err != nil {
		return host, err
	}
	if r := store.Find(raw); r != nil {
		host.endpoint = r.Origin() + mcp.HTTPRoutePath
		host.remoteName = r.Name
		return host, nil
	}
	names := make([]string, 0, len(store.Remotes))
	for _, r := range store.Remotes {
		names = append(names, r.Name)
	}
	slices.Sort(names)
	registered := "no remotes are registered"
	if len(names) > 0 {
		registered = "registered remotes: " + strings.Join(names, ", ")
	}
	return host, usageError(fmt.Errorf("mcp: unknown host %q — %s; or pass a full URL such as %s", raw, registered, mcpExampleURL(raw)))
}

// mcpExampleURL turns a rejected bare host into the URL form --host accepts:
// host:port keeps its port, a bare name gets the default daemon port.
func mcpExampleURL(raw string) string {
	example := "http://" + raw
	if !strings.Contains(raw, ":") {
		example += fmt.Sprintf(":%d", portpolicy.DaemonDefault)
	}
	if parseMCPURL(example) != nil {
		return example
	}
	return fmt.Sprintf("http://box:%d", portpolicy.DaemonDefault)
}

func mcpHostError(host mcpHost, err error) envelopeError {
	doc := envelopeError{Code: envelopeCodeForErr(err), Message: err.Error()}
	if host.kind == mcpHostRemote && doc.Code == envelopeCodeUsage {
		doc.Hint = "rk remote list"
	}
	return doc
}

const mcpEndpointHint = "rk url --mcp on that machine prints its endpoint"

func mcpClientError(host mcpHost, rawHost string, err error) envelopeError {
	var unreachable *mcpclient.UnreachableError
	var timeout *mcpclient.TimeoutError
	var unknown *mcpclient.UnknownToolError
	var protocol *mcpclient.ProtocolError
	doc := envelopeError{Code: envelopeCodeOperational}
	switch {
	case errors.As(err, &unreachable):
		cause := unreachable.Err
		var urlErr *url.Error
		if errors.As(cause, &urlErr) {
			cause = urlErr.Err
		}
		doc.Message = fmt.Sprintf("mcp: no answer from %s (%v)", unreachable.Endpoint, cause)
		doc.Hint = mcpUnreachableHint(host)
		doc.Reason = "unreachable"
	case errors.As(err, &timeout):
		tool := timeout.Tool
		if tool == "" {
			tool = "tools/list"
		}
		doc.Message = fmt.Sprintf("mcp: %s on %s did not answer within %s", tool, timeout.Endpoint, timeout.After)
		doc.Reason = "timeout"
	case errors.As(err, &unknown):
		doc.Code = envelopeCodeUsage
		doc.Message = unknown.Message
		doc.Hint = "rk mcp tools"
		if rawHost != "" {
			doc.Hint += " --host " + rawHost
		}
	case errors.As(err, &protocol):
		doc.Message = fmt.Sprintf("mcp: %s did not answer as an MCP server: %v", protocol.Endpoint, protocol.Err)
		doc.Hint = mcpEndpointHint
	default:
		doc.Message = err.Error()
	}
	return doc
}

func mcpUnreachableHint(host mcpHost) string {
	switch host.kind {
	case mcpHostRemote:
		return "rk remote connect " + host.remoteName
	case mcpHostURL:
		return "check the address, and that rk serve is running there (" + mcpEndpointHint + ")"
	case mcpHostLocal:
		return "is rk serve running? (rk daemon status)"
	}
	return ""
}

func writeMCPError(sink outputSink, jsonOutput bool, doc envelopeError) error {
	message := doc.Message
	if jsonOutput {
		sink.JSONError(doc)
	} else if doc.Hint != "" {
		message += "\nHint: " + doc.Hint
	}
	if doc.Code == envelopeCodeUsage {
		return &exitCodeError{code: exitUsage, msg: message}
	}
	// Remote messages can start with a Cobra usage prefix. The envelope code
	// already classifies them, so do not infer an exit code from their text.
	return &exitCodeError{code: 1, msg: message}
}
