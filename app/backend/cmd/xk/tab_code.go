package main

// rk tab code — the code surface's folder. `set` writes @rk_win_code_root
// (the folder the code surface opens, and the --folder source for
// `rk code exec --tab`). Reads go through `rk tab show`.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"hexokit/internal/tmux"

	"github.com/spf13/cobra"
)

// tabCodeSetReceipt is the --json success document: the window id and the
// absolute code root the human line prints.
type tabCodeSetReceipt struct {
	Window   string `json:"window"`
	CodeRoot string `json:"code_root"`
}

func newTabCodeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "code",
		Short: "Set the code surface's folder",
		Long: "Manage the tab's code surface. 'set' writes @rk_win_code_root — the\n" +
			"folder the code surface opens and the folder 'xk code exec --tab'\n" +
			"resolves its host by. Reads go through 'xk tab show'.\n\n" +
			"See 'xk tab code <subcommand> --help' for details.",
	}

	var asJSON bool
	setCmd := &cobra.Command{
		Use:   "set [@N] <folder>",
		Short: "Point the tab's code surface at a folder",
		Long: "Write @rk_win_code_root to the given folder, resolved to an absolute\n" +
			"path against the cwd. The folder must exist and be a directory. Prints\n" +
			"the absolute path on stdout; a missing or non-directory path is an\n" +
			"operational failure and the option is untouched.",
		Args:         cobra.RangeArgs(1, 2),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTabCodeSet(cmd, args, asJSON)
		},
	}
	setCmd.Flags().BoolVar(&asJSON, "json", false,
		"Emit the machine-readable envelope (exactly one JSON document on stdout)")

	cmd.AddCommand(setCmd)
	for _, c := range cmd.Commands() {
		if c.Args != nil {
			c.Args = usageArgs(c.Args)
		}
	}
	return cmd
}

func runTabCodeSet(cmd *cobra.Command, args []string, asJSON bool) error {
	folderArg := args[0]
	addrArg := ""
	if len(args) == 2 {
		addrArg, folderArg = args[0], args[1]
	}

	ctx := tabContext(cmd)
	res, _, windowID, server, err := resolveTabTarget(ctx, cmd, addrArg, tabServerFlagValue(cmd))
	if err != nil {
		return err
	}
	if !res.IsSelf {
		return dispatchRemoteTarget(cmd, args, 0, true, res)
	}

	abs, err := filepath.Abs(folderArg)
	if err != nil {
		return fmt.Errorf("resolve %q: %w", folderArg, err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return fmt.Errorf("folder %q does not exist", folderArg)
	}
	if !info.IsDir() {
		return fmt.Errorf("folder %q is not a directory", folderArg)
	}
	ctx, cancel := context.WithTimeout(ctx, tabCmdTimeout)
	defer cancel()
	if err := tabSetWindowOptionsFn(ctx, windowID, server, []tmux.WindowOptionOp{{Key: tmux.CodeRootOption, Value: &abs}}); err != nil {
		return err
	}
	sink := newSink(cmd)
	if asJSON {
		sink.JSONResult(tabCodeSetReceipt{Window: windowID, CodeRoot: abs})
	} else {
		sink.Dataf("%s\n", abs)
	}
	tabWakeFn(ctx, server)
	return nil
}
