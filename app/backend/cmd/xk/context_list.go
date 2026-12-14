package main

import (
	"fmt"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"hexokit/internal/agentcontext"
)

const contextListLimit = 10

func newContextListCmd() *cobra.Command {
	var name string
	var all, jsonOn bool
	cmd := &cobra.Command{
		Use:   "list [--name <name>] [--all] [--json]",
		Short: "List saved agent handoff notes, newest first",
		Long: "List ids, names and available agent and git metadata from the saved YAML headers in the state home's contexts/ directory. " +
			"The table shows the newest ten rows unless --all is set. --json returns every matching record. " +
			"Exit 2 means invalid input and exit 1 means the directory could not be listed.",
		Example: `  xk context list
  xk context list --name auth-refactor --json`,
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runContextList(cmd, name, all, jsonOn)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "Filter by exact context name")
	cmd.Flags().BoolVar(&all, "all", false, "Show all rows in the table")
	cmd.Flags().BoolVar(&jsonOn, "json", false, "Output all matching records as JSON")
	return cmd
}

func runContextList(cmd *cobra.Command, name string, all, jsonOn bool) error {
	if err := validateContextNameFlag(cmd, name); err != nil {
		return err
	}
	dir, err := contextStoreDir()
	if err != nil {
		return err
	}
	sink := newSink(cmd)
	rows, err := agentcontext.List(dir, name, contextDiagnostic(sink))
	if err != nil {
		return err
	}
	if jsonOn {
		return sink.Envelope(rows, nil)
	}
	return renderContextList(sink, rows, all)
}

func renderContextList(sink outputSink, rows []agentcontext.Record, all bool) error {
	more := 0
	if !all && len(rows) > contextListLimit {
		more = len(rows) - contextListLimit
		rows = rows[:contextListLimit]
	}
	table := tabwriter.NewWriter(sink.data, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(table, "ID\tNAME\tAGENT\tBRANCH\tSAVED"); err != nil {
		return err
	}
	for _, row := range rows {
		if _, err := fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n",
			row.ID, optionalColumn(row.Name), optionalColumn(row.Agent), optionalColumn(row.Branch), row.SavedAt); err != nil {
			return err
		}
	}
	if err := table.Flush(); err != nil {
		return err
	}
	if more > 0 {
		_, err := fmt.Fprintf(sink.data, "… and %d more; pass --all to list all\n", more)
		return err
	}
	return nil
}
