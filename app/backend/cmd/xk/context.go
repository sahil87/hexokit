package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"hexokit/internal/agentcontext"
	"hexokit/internal/apphome"
)

func newContextCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "context",
		Short: "Save, load, and list private agent handoff notes",
		Long: "Save an agent's working summary as Markdown under the HexoKit state home's contexts/ directory. " +
			"Each save stamps its id, time and available caller, transcript path and git facts. " +
			"Load or list saved summaries on the same host.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	cmd.AddCommand(newContextSaveCmd(), newContextLoadCmd(), newContextListCmd())
	return cmd
}

func contextStoreDir() (string, error) {
	dir, err := apphome.ContextsDir()
	if err != nil {
		return "", fmt.Errorf("resolve contexts directory: %w", err)
	}
	return dir, nil
}

func validateContextNameFlag(cmd *cobra.Command, name string) error {
	if cmd.Flags().Changed("name") {
		if err := agentcontext.ValidateName(name); err != nil {
			return usageError(err)
		}
	}
	return nil
}

func contextDiagnostic(sink outputSink) func(string, error) {
	return func(path string, err error) {
		sink.Notef("skipped context file %q: %q\n", path, err)
	}
}
