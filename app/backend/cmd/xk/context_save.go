package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"hexokit/internal/agentcontext"
	"hexokit/internal/apphome"
)

func newContextSaveCmd() *cobra.Command {
	var name string
	var jsonOn bool
	cmd := &cobra.Command{
		Use:   "save [--name <name>] [--json]",
		Short: "Save a Markdown handoff summary from stdin",
		Long: "Create a private note in the state home's contexts/ directory. Pipe a Markdown summary of at most 64 KiB. " +
			"HexoKit adds a YAML header with the id, time and available agent, transcript path, cwd and git facts. " +
			"Stdout is the id, or a JSON receipt with --json. Exit 2 means invalid input and exit 1 means the save failed.",
		Example: `  xk context save --name auth-refactor < note.md
  xk context save --json < note.md`,
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runContextSave(cmd, name, jsonOn)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "Optional name (may be reused)")
	cmd.Flags().BoolVar(&jsonOn, "json", false, "Output a JSON receipt")
	return cmd
}

func runContextSave(cmd *cobra.Command, name string, jsonOn bool) error {
	if err := validateContextNameFlag(cmd, name); err != nil {
		return err
	}
	in := cmd.InOrStdin()
	if isTerminal(in) {
		return usageError(fmt.Errorf("context save requires a Markdown summary on stdin. Use xk context save < note.md or a heredoc"))
	}
	body, err := agentcontext.ReadBody(in)
	var invalid agentcontext.InputError
	if errors.As(err, &invalid) {
		return usageError(err)
	}
	if err != nil {
		return err
	}
	sink := newSink(cmd)
	facts := saveContextFacts(cmd.Context(), sink)
	receipt, err := publishContext(cmd.Context(), name, body, facts)
	if err != nil {
		return err
	}
	sink.Notef("saved context to %s\n", receipt.Path)
	if jsonOn {
		return sink.Envelope(receipt, nil)
	}
	_, err = fmt.Fprintln(sink.data, receipt.ID)
	return err
}

func publishContext(ctx context.Context, name string, body []byte, facts agentcontext.Facts) (agentcontext.Receipt, error) {
	lock, err := apphome.LockStateHome(ctx)
	if err != nil {
		return agentcontext.Receipt{}, fmt.Errorf("prepare context store: %w", err)
	}
	defer lock.Close()
	dir, err := contextStoreDir()
	if err != nil {
		return agentcontext.Receipt{}, err
	}
	return agentcontext.Save(dir, name, body, facts)
}
