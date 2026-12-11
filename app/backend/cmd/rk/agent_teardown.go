package main

import (
	"bufio"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"
)

// rk agent teardown — remove every hook hexokit installed into the agent CLIs'
// configs: the ones gig installed for it (`gig events rm --by hexokit`) and
// the ones an older xk installed itself under the run-kit mark. It touches
// nothing else setup manages (the tmux shim, the launcher, the gui block, the
// context hook, the operator skill); `rk agent setup --uninstall` removes
// those too. `rk agent teardown && rk agent setup` is the one-time move from
// the old hooks to gig's.

var agentTeardownCmd = func() *cobra.Command {
	var yes, dryRun bool
	c := &cobra.Command{
		Use:   "teardown",
		Short: "Remove every agent hook hexokit installed, old and new",
		Long: "Remove the agent-harness hooks hexokit installed: the ones gig installed for it " +
			"(`gig events rm --by hexokit`) and the ones an older xk wrote itself, which carry the " +
			"run-kit mark — handlers calling `agent hook --agent` or `agent-hook --agent`, the oldest " +
			"inline @rk_agent_state writes, Copilot's hooks/run-kit.json, OpenCode's plugins/run-kit.js, " +
			"Kimi's `# >>> rk agent hooks >>>` block and agy's \"run-kit\" key. Only those entries are " +
			"removed; the rest of each file is kept. Anything that cannot be removed safely is listed " +
			"and left as it is. A preview is shown before anything is written. Run " +
			"`rk agent teardown && rk agent setup` once to move from the old hooks to gig's. Use --yes " +
			"to remove without prompting, or --dry-run to preview and write nothing.",
		Args:         usageArgs(cobra.NoArgs),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			in := cmd.InOrStdin()
			return runAgentTeardown(newSink(cmd), in, consent{yes: yes, dryRun: dryRun, stdinIsTTY: isTerminal(in)})
		},
	}
	c.Flags().BoolVarP(&yes, "yes", "y", false, "Remove without prompting (non-interactive consent)")
	c.Flags().BoolVar(&dryRun, "dry-run", false, "Show what would be removed and write nothing (wins over --yes)")
	return c
}()

// runAgentTeardown runs the teardown step; split from RunE so it is testable
// without a TTY.
func runAgentTeardown(sink outputSink, in io.Reader, cons consent) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("could not determine home directory: %w", err)
	}
	_, err = agentTeardownStep(sink, bufio.NewReader(in), home, cons)
	return err
}

func init() {
	agentCmd.AddCommand(agentTeardownCmd)
}
