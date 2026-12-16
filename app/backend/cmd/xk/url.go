package main

import (
	"fmt"

	"hexokit/internal/mcp"
	"hexokit/internal/portpolicy"

	"github.com/spf13/cobra"
)

// newURLCmd builds the `xk url` command printing the resolved HexoKit server
// origin (env → tmux option → default), or `<origin>/mcp` under --mcp.
func newURLCmd() *cobra.Command {
	var mcpOnly bool
	cmd := &cobra.Command{
		Use:   "url",
		Short: "Print the HexoKit server URL (env → tmux option → default)",
		Long: fmt.Sprintf("Print the HexoKit server URL resolved for this caller. Precedence: "+
			"explicit RK_HOST/RK_PORT env vars win; when run inside a tmux pane, the "+
			"covering tmux server's @rk_srv_origin option (stamped by the HexoKit daemon "+
			"covering that server) is used next; otherwise the config default "+
			"(127.0.0.1:%d) applies. This is a heuristic: it reports "+
			"what the server WOULD bind, not proof that a server is running. It "+
			"performs no liveness or port-owner probe. --mcp prints the MCP "+
			"streamable-HTTP endpoint (<url>/mcp) instead — the endpoint an MCP client "+
			"on the tailnet (Claude Code and kin) is pointed at; the Claude desktop app "+
			"uses `ssh <box> xk mcp` instead.", portpolicy.DaemonDefault),
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			origin := resolveOrigin(cmd.Context())
			if mcpOnly {
				origin += mcp.HTTPRoutePath
			}
			_, err := fmt.Fprintln(cmd.OutOrStdout(), origin)
			return err
		},
	}
	cmd.Flags().BoolVar(&mcpOnly, "mcp", false, "Print the MCP streamable-HTTP endpoint (<url>/mcp) instead of the server root")
	return cmd
}
