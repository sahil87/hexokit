package main

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"

	"hexokit/internal/mcpclient"

	"github.com/spf13/cobra"
)

const mcpDescriptionWidth = 72

func newMCPToolsCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:          "tools [tool...]",
		Short:        "List MCP tools and their inputs on a daemon",
		Long:         "List MCP tools on a daemon. Pass tool names to limit the listing or --json for full schemas and annotations.",
		Example:      "  xk mcp tools capture --host http://build-1:6123 --json",
		Args:         usageArgs(cobra.ArbitraryArgs),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runMCPTools(cmd, args, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the full listing as a JSON envelope")
	return cmd
}

func runMCPTools(cmd *cobra.Command, args []string, asJSON bool) error {
	sink := newSink(cmd)
	rawHost := commandHostValue(cmd)
	host, err := resolveCommandMCPHost(cmd)
	if err != nil {
		return writeMCPError(sink, asJSON, mcpHostError(host, err))
	}
	client := mcpclient.Client{Endpoint: host.endpoint, Version: displayVersion()}
	list, err := client.ListTools(cmd.Context())
	if err != nil {
		return writeMCPError(sink, asJSON, mcpClientError(host, rawHost, err))
	}
	tools, err := filterMCPTools(list.Tools, args)
	if err != nil {
		doc := envelopeError{Code: envelopeCodeUsage, Message: err.Error()}
		return writeMCPError(sink, asJSON, doc)
	}
	if asJSON {
		return sink.Envelope(struct {
			Endpoint string               `json:"endpoint"`
			Server   mcpclient.ServerInfo `json:"server"`
			Tools    []mcpclient.Tool     `json:"tools"`
		}{host.endpoint, list.Server, tools}, nil)
	}
	return writeMCPToolsTable(sink.data, tools)
}

func filterMCPTools(tools []mcpclient.Tool, filter []string) ([]mcpclient.Tool, error) {
	if len(filter) == 0 {
		return tools, nil
	}
	names := make([]string, 0, len(tools))
	filtered := make([]mcpclient.Tool, 0, len(filter))
	for _, tool := range tools {
		names = append(names, tool.Name)
		if slices.Contains(filter, tool.Name) {
			filtered = append(filtered, tool)
		}
	}
	for _, name := range filter {
		if !slices.Contains(names, name) {
			available := strings.Join(names, ", ")
			if available == "" {
				available = "(none)"
			}
			return nil, fmt.Errorf("mcp: unknown tool %q — available tools: %s", name, available)
		}
	}
	return filtered, nil
}

func writeMCPToolsTable(out io.Writer, tools []mcpclient.Tool) error {
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "TOOL\tINPUTS\tDESCRIPTION")
	for _, tool := range tools {
		fmt.Fprintf(w, "%s\t%s\t%s\n", tool.Name, mcpToolInputs(tool.InputSchema), mcpToolDescription(tool.Description))
	}
	return w.Flush()
}

func mcpToolInputs(raw json.RawMessage) string {
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	}
	if json.Unmarshal(raw, &schema) != nil || len(schema.Properties) == 0 {
		return "-"
	}
	var required, optional []string
	for _, name := range schema.Required {
		if _, exists := schema.Properties[name]; exists {
			required = append(required, name+"*")
			delete(schema.Properties, name)
		}
	}
	for name := range schema.Properties {
		optional = append(optional, name)
	}
	slices.Sort(optional)
	return strings.Join(append(required, optional...), " ")
}

func mcpToolDescription(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	line = strings.TrimSuffix(line, "\r")
	runes := []rune(line)
	if len(runes) > mcpDescriptionWidth {
		return string(runes[:mcpDescriptionWidth-1]) + "…"
	}
	return line
}
