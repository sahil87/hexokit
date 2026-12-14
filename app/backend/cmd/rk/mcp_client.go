package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"rk/internal/hosts"
	"rk/internal/mcp"
	"rk/internal/mcpclient"
	"rk/internal/portpolicy"
	"rk/internal/remote"
)

type mcpHostKind int

const (
	mcpHostLocal mcpHostKind = iota
	mcpHostURL
	mcpHostRemote
	mcpHostDirect
)

type mcpHost struct {
	endpoint     string
	canonicalURL string
	kind         mcpHostKind
	remoteName   string
	hostName     string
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
	return resolveMCPNamedHost(raw)
}

func parseMCPURL(raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return nil
	}
	return u
}

func resolveMCPNamedHost(raw string) (mcpHost, error) {
	hPath, err := hostsPathFn()
	if err != nil {
		return mcpHost{kind: mcpHostDirect}, err
	}
	hStore, err := hosts.Load(hPath)
	if err != nil {
		return mcpHost{kind: mcpHostDirect}, err
	}
	if h := hStore.FindByName(raw); h != nil {
		return mcpHost{
			endpoint:     h.URL + mcp.HTTPRoutePath,
			canonicalURL: h.CanonicalURL,
			kind:         mcpHostDirect,
			hostName:     h.Name,
		}, nil
	}

	rPath, err := remotesPathFn()
	if err != nil {
		return mcpHost{kind: mcpHostRemote}, err
	}
	rStore, err := remote.Load(rPath)
	if err != nil {
		return mcpHost{kind: mcpHostRemote}, err
	}
	if r := rStore.Find(raw); r != nil {
		return mcpHost{
			endpoint:   r.Origin() + mcp.HTTPRoutePath,
			kind:       mcpHostRemote,
			remoteName: r.Name,
		}, nil
	}

	return mcpHost{kind: mcpHostDirect}, usageError(fmt.Errorf("mcp: unknown host %q — %s; or pass a full URL such as %s", raw, registeredHostsSummary(hStore, rStore), mcpExampleURL(raw)))
}

func registeredHostsSummary(hStore hosts.File, rStore remote.File) string {
	seen := make(map[string]bool, len(hStore.Hosts)+len(rStore.Remotes))
	names := make([]string, 0, len(hStore.Hosts)+len(rStore.Remotes))
	for _, h := range hStore.Hosts {
		if !seen[h.Name] {
			seen[h.Name] = true
			names = append(names, h.Name)
		}
	}
	for _, r := range rStore.Remotes {
		if !seen[r.Name] {
			seen[r.Name] = true
			names = append(names, r.Name)
		}
	}
	slices.Sort(names)
	if len(names) == 0 {
		return "no hosts or remotes are registered"
	}
	return "registered hosts: " + strings.Join(names, ", ")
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
	if (host.kind == mcpHostDirect || host.kind == mcpHostRemote) && doc.Code == envelopeCodeUsage {
		doc.Hint = "rk hosts list"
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
	case mcpHostDirect:
		return "check that the host is online and reachable (rk hosts check " + host.hostName + ")"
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
