package main

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"rk/internal/agentcontext"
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
		Example: `  rk context save --name auth-refactor < note.md
  rk context save --json < note.md`,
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
		return usageError(fmt.Errorf("context save requires a Markdown summary on stdin. Use rk context save < note.md or a heredoc"))
	}
	body, err := agentcontext.ReadBody(in)
	var invalid agentcontext.InputError
	if errors.As(err, &invalid) {
		return usageError(err)
	}
	if err != nil {
		return err
	}
	dir, err := contextStoreDir()
	if err != nil {
		return err
	}
	sink := newSink(cmd)
	receipt, err := agentcontext.Save(dir, name, body, saveContextFacts(cmd.Context(), sink))
	if err != nil {
		return err
	}
	sink.Notef("saved context to %s\n", receipt.Path)
	if jsonOn {
		return sink.Envelope(receipt, nil)
	}
	sink.Dataf("%s\n", receipt.ID)
	return nil
}
