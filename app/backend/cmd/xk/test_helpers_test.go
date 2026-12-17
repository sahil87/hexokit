package main

import (
	"testing"

	"github.com/spf13/cobra"
)

func findSubcmd(t *testing.T, root *cobra.Command, path ...string) *cobra.Command {
	t.Helper()
	cmd, _, err := root.Find(path)
	if err != nil || cmd == nil {
		t.Fatalf("Find(%v): cmd=%v err=%v", path, cmd, err)
	}
	return cmd
}
