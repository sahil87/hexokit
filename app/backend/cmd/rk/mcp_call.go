package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"rk/internal/mcpclient"

	"github.com/spf13/cobra"
)

const mcpInputLimit = 1 << 20

var (
	mcpCallHost  string
	mcpCallInput string

	mcpCallCmd = &cobra.Command{
		Use:   "call <tool>",
		Short: "Run an MCP tool on a daemon and print its JSON envelope",
		Long: "Run an MCP tool on a daemon. A call may change remote state. See tool annotations in 'rk mcp tools --json'.\n" +
			"Pass a JSON object with --input, or use --input - to read it from stdin. " +
			"Output is a JSON envelope containing the text result. Image blocks are omitted.",
		Example:      "  rk mcp call capture --host http://build-1:6123 --input '{\"target\":\"%3\"}'",
		Args:         usageArgs(cobra.ExactArgs(1)),
		SilenceUsage: true,
		RunE:         runMCPCall,
	}
)

func runMCPCall(cmd *cobra.Command, args []string) error {
	sink := newSink(cmd)
	input, err := readMCPInput(mcpCallInput, cmd.InOrStdin())
	if err != nil {
		return sink.Envelope(nil, err)
	}
	host, err := resolveMCPHost(cmd.Context(), mcpCallHost, cmd.Flags().Changed("host"))
	if err != nil {
		return writeMCPError(sink, true, mcpHostError(host, err))
	}
	client := mcpclient.Client{Endpoint: host.endpoint, Version: displayVersion()}
	reply, err := client.CallTool(cmd.Context(), args[0], input)
	if err != nil {
		return writeMCPError(sink, true, mcpClientError(host, mcpCallHost, err))
	}
	if reply.Omitted > 0 {
		suffix := "s"
		if reply.Omitted == 1 {
			suffix = ""
		}
		fmt.Fprintf(cmd.ErrOrStderr(), "note: %d image block%s not shown (rk mcp call prints text content only)\n", reply.Omitted, suffix)
	}
	ok, result, doc := reply.Envelope()
	if ok {
		return sink.Envelope(result, nil)
	}
	return writeMCPError(sink, true, envelopeError(*doc))
}

func readMCPInput(input string, stdin io.Reader) (json.RawMessage, error) {
	var raw []byte
	if input == "-" {
		var err error
		raw, err = io.ReadAll(io.LimitReader(stdin, mcpInputLimit+1))
		if err != nil {
			return nil, fmt.Errorf("mcp: reading --input from stdin: %w", err)
		}
	} else {
		raw = []byte(input)
	}
	if len(raw) > mcpInputLimit {
		return nil, usageError(errors.New("mcp: --input exceeds 1 MiB"))
	}
	raw = bytes.Trim(raw, " \t\r\n")
	if len(raw) == 0 || raw[0] != '{' || !json.Valid(raw) {
		return nil, usageError(errors.New("mcp: --input must be a JSON object"))
	}
	return json.RawMessage(raw), nil
}
