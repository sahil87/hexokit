package main

import (
	"fmt"
	"io"
	"strings"

	"rk/internal/mcp"
	"rk/internal/mcpclient"

	"github.com/spf13/cobra"
)

func dispatchHost(cmd *cobra.Command, args []string) (dispatchErr error) {
	sink := newSink(cmd)
	jsonOutput, _ := cmd.Flags().GetBool("json")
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
	rows, inv := mcp.InvocationRows(mcp.Table, mcp.Invocation{Cmd: cmd, Args: args, Stdin: cmd.InOrStdin()})
	if len(rows) == 0 {
		return writeMCPError(sink, jsonOutput, noHostTool(cmd))
	}
	if len(rows) == 1 {
		row := rows[0]
		if reason := mcp.CallOnlyTools[row.Tool]; reason != "" {
			return writeMCPError(sink, jsonOutput, hostUsage(
				fmt.Sprintf("%s is not available over --host (%s)", row.Path, reason),
				"rk mcp call "+row.Tool+" --host "+commandHost))
		}
	}
	row, input, err := mcp.SelectInvocation(rows, inv)
	if err != nil {
		return writeMCPError(sink, jsonOutput, hostInvocationError(row, err))
	}
	if mcp.MissingInvocationServer(row, inv) {
		return writeMCPError(sink, jsonOutput, hostUsage(
			row.Path+" needs -L <server> over --host (another machine has no own server to infer)",
			"rk mux inventory --json --host "+commandHost))
	}
	client := mcpclient.Client{Endpoint: host.endpoint, Version: displayVersion()}
	reply, err := client.CallTool(cmd.Context(), row.Tool, input)
	if err != nil {
		return writeMCPError(sink, jsonOutput, mcpClientError(host, commandHost, err))
	}
	return writeHostResult(sink, jsonOutput, row.Result, reply)
}

func hostUsage(message, hint string) envelopeError {
	return envelopeError{Code: envelopeCodeUsage, Message: "--host: " + message, Hint: hint}
}

func noHostTool(cmd *cobra.Command) envelopeError {
	path := strings.TrimPrefix(cmd.CommandPath(), rootCmd.Name()+" ")
	message := fmt.Sprintf("%q cannot run on another machine (no MCP tool runs it)", path)
	if cmd == rootCmd || cmd == serveCmd {
		message += ". Set RK_HOST / RK_PORT to change where this daemon listens"
	}
	return hostUsage(message, "rk mcp tools --host "+commandHost)
}

func hostInvocationError(row mcp.Row, err error) envelopeError {
	message := err.Error()
	switch message {
	case `missing required argument "target"`, `missing required argument "window"`:
		message += " (another machine has no own pane or tab to default to)"
	}
	return hostUsage(message, "rk mcp tools "+row.Tool+" --host "+commandHost)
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
	switch cmd {
	case mcpToolsCmd, mcpCallCmd, agentHookFamilyCmd, agentHookAliasCmd, tmuxGuardAliasCmd:
		return
	}
	if cmd.Runnable() {
		cmd.RunE = hostRun(cmd, cmd.RunE, cmd.Run)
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
	command *cobra.Command,
	runE func(*cobra.Command, []string) error,
	run func(*cobra.Command, []string),
) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		if command.DisableFlagParsing && command != riffCmd {
			if err := parsePassthroughHost(cmd, args); err != nil {
				return cmd.FlagErrorFunc()(cmd, err)
			}
		}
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

// Raw-argv commands pass opener or tmux options through. The root host flag
// belongs to rk in this raw argv, and only before the passthrough separator.
func parsePassthroughHost(cmd *cobra.Command, args []string) error {
	for i := 0; i < len(args) && args[i] != "--"; i++ {
		name, value, hasValue := strings.Cut(args[i], "=")
		if name != "--"+hostFlagName {
			continue
		}
		if !hasValue {
			i++
			if i == len(args) {
				return fmt.Errorf("flag needs an argument: --%s", hostFlagName)
			}
			value = args[i]
		}
		cmd.InheritedFlags()
		if err := cmd.Flags().Set(hostFlagName, value); err != nil {
			return err
		}
	}
	return nil
}
