package main

import (
	"github.com/spf13/cobra"

	"hexokit/internal/agentcontext"
)

func newContextLoadCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "load <id-or-name>",
		Short: "Print a saved Markdown handoff note by id or name",
		Long: "Read a note from the state home's contexts/ directory. Stdout carries the stored YAML header and Markdown body. " +
			"When several saves share a name, the newest is selected and stderr identifies it. " +
			"Exit 2 means an invalid selector and exit 1 means the note could not be loaded.",
		Example: `  xk context load 261205-k7q2
  xk context load auth-refactor`,
		Args: usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runContextLoad(cmd, args[0])
		},
	}
}

func runContextLoad(cmd *cobra.Command, selector string) error {
	if err := agentcontext.ValidateSelector(selector); err != nil {
		return usageError(err)
	}
	dir, err := contextStoreDir()
	if err != nil {
		return err
	}
	sink := newSink(cmd)
	doc, err := agentcontext.Load(dir, selector, contextDiagnostic(sink))
	if err != nil {
		return err
	}
	if _, err := sink.data.Write(doc.Data); err != nil {
		return err
	}
	if doc.Matches == 1 {
		sink.Notef("loaded %s\n", doc.ID)
	} else {
		sink.Notef("loaded %s (newest of %d named %q; xk context list --name %s shows the others)\n",
			doc.ID, doc.Matches, selector, selector)
	}
	return nil
}
