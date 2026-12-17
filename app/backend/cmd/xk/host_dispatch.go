package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"hexokit/internal/mcp"
	"hexokit/internal/mcpclient"

	"github.com/spf13/cobra"
)

// The executor's marker applies only to its direct child, even when that child
// starts a long-lived daemon or tmux server.
var startedAsMCPToolChild = func() bool {
	_, marked := os.LookupEnv(mcp.ToolChildEnv)
	if marked {
		_ = os.Unsetenv(mcp.ToolChildEnv)
	}
	return marked
}()

func subcommandPath(cmd *cobra.Command) string {
	if cmd == nil {
		return ""
	}
	root := cmd.Root()
	if cmd == root {
		return ""
	}
	return strings.TrimPrefix(cmd.CommandPath(), root.Name()+" ")
}

func commandHostValue(cmd *cobra.Command) string {
	if cmd == nil {
		return ""
	}
	v, _ := cmd.Flags().GetString(hostFlagName)
	return v
}

func resolveCommandMCPHost(cmd *cobra.Command) (mcpHost, error) {
	supplied := cmd.Flags().Changed(hostFlagName)
	if supplied && (startedAsMCPToolChild || mcp.IsToolChild(cmd.Context())) {
		return mcpHost{}, usageError(errors.New("--host is not available inside an MCP tool call"))
	}
	return resolveMCPHost(cmd.Context(), commandHostValue(cmd), supplied)
}

func dispatchHost(cmd *cobra.Command, args []string) (dispatchErr error) {
	sink := newSink(cmd)
	jsonOutput, _ := cmd.Flags().GetBool("json")
	rawHost := commandHostValue(cmd)
	// Some local verbs suppress Cobra's diagnostics for their own RunE.
	if cmd.SilenceErrors && !jsonOutput {
		defer func() {
			if dispatchErr != nil {
				fmt.Fprintln(cmd.ErrOrStderr(), cmd.ErrPrefix(), dispatchErr)
			}
		}()
	}
	host, err := resolveCommandMCPHost(cmd)
	if err != nil {
		return writeMCPError(sink, jsonOutput, mcpHostError(host, err))
	}
	baseRows, _ := mcp.InvocationRows(mcp.Table, mcp.Invocation{Cmd: cmd, Args: args, Stdin: cmd.InOrStdin()})
	if len(baseRows) == 0 {
		return writeMCPError(sink, jsonOutput, noHostTool(cmd, rawHost))
	}
	rewrittenArgs, restoreFlags, err := prepareHostDispatchTarget(cmd, args, host, rawHost)
	if err != nil {
		return writeMCPError(sink, jsonOutput, envelopeError{Code: envelopeCodeForErr(err), Message: err.Error()})
	}
	defer restoreFlags()
	rows, inv := mcp.InvocationRows(mcp.Table, mcp.Invocation{Cmd: cmd, Args: rewrittenArgs, Stdin: cmd.InOrStdin()})
	if len(rows) == 1 {
		row := rows[0]
		if reason := mcp.CallOnlyTools[row.Tool]; reason != "" {
			return writeMCPError(sink, jsonOutput, hostUsage(
				fmt.Sprintf("%s is not available over --host (%s)", row.Path, reason),
				"xk mcp call "+row.Tool+" --host "+rawHost))
		}
	}
	row, input, err := mcp.SelectInvocation(rows, inv)
	if err != nil {
		return writeMCPError(sink, jsonOutput, hostInvocationError(row, rawHost, err))
	}
	client := mcpclient.Client{Endpoint: host.endpoint, Version: displayVersion()}
	reply, err := client.CallTool(cmd.Context(), row.Tool, input)
	if err != nil {
		return writeMCPError(sink, jsonOutput, mcpClientError(host, rawHost, err))
	}
	return writeHostResult(sink, jsonOutput, row.Result, reply)
}

func hostUsage(message, hint string) envelopeError {
	return envelopeError{Code: envelopeCodeUsage, Message: "--host: " + message, Hint: hint}
}

func noHostTool(cmd *cobra.Command, rawHost string) envelopeError {
	path := subcommandPath(cmd)
	if path == "" {
		path = cmd.CommandPath()
	}
	message := fmt.Sprintf("%q cannot run on another machine (no MCP tool runs it)", path)
	if cmd == cmd.Root() || path == "serve" {
		message += ". Set RK_HOST / RK_PORT to change where this daemon listens"
	}
	return hostUsage(message, "xk mcp tools --host "+rawHost)
}

func hostInvocationError(row mcp.Row, rawHost string, err error) envelopeError {
	if errors.Is(err, mcp.ErrInvocationServerRequired) {
		return hostUsage(row.Path+" "+err.Error(), "xk mux inventory --json --host "+rawHost)
	}
	message := err.Error()
	switch message {
	case `missing required argument "target"`, `missing required argument "window"`:
		message += " (another machine has no own pane or tab to default to)"
	}
	return hostUsage(message, "xk mcp tools "+row.Tool+" --host "+rawHost)
}

func writeHostResult(sink outputSink, jsonOutput bool, kind mcp.ResultKind, result mcpclient.Result) error {
	if kind == mcp.ResultText && !result.IsError {
		_, err := io.WriteString(sink.data, result.Text)
		return err
	}
	ok, value, doc := result.Envelope()
	if ok {
		return sink.Envelope(value, nil)
	}
	if kind == mcp.ResultText && strings.HasPrefix(result.Text, "exit 2: ") {
		doc.Code = envelopeCodeUsage
	}
	return writeMCPError(sink, jsonOutput, envelopeError(*doc))
}

func installHostDispatch(cmd *cobra.Command) {
	switch subcommandPath(cmd) {
	case "mcp tools", "mcp call", "agent hook", "agent-hook", "tmux-guard":
		return
	}
	// Raw argv belongs to the handler. Riff checks --host after its own parse.
	if cmd.Runnable() && !cmd.DisableFlagParsing {
		cmd.RunE = hostRun(cmd.RunE, cmd.Run)
	}
	if preRun := cmd.PersistentPreRunE; preRun != nil {
		cmd.PersistentPreRunE = func(leaf *cobra.Command, args []string) error {
			if leaf.Flags().Changed(hostFlagName) {
				return nil
			}
			return preRun(leaf, args)
		}
	}
	for _, child := range cmd.Commands() {
		installHostDispatch(child)
	}
}

func hostRun(
	runE func(*cobra.Command, []string) error,
	run func(*cobra.Command, []string),
) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		if cmd.Flags().Changed(hostFlagName) {
			return dispatchHost(cmd, args)
		}
		if runE != nil {
			return runE(cmd, args)
		}
		run(cmd, args)
		return nil
	}
}
