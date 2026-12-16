package main

// rk tab mark — the tab's left-gutter marker. Writes @rk_win_marker through
// the shared signal setter (tab_signal.go); reads go through `rk tab show`.

import (
	"hexokit/internal/tmux"
	"hexokit/internal/validate"

	"github.com/spf13/cobra"
)

func newTabMarkCmd() *cobra.Command {
	var off bool
	cmd := &cobra.Command{
		Use:   "mark [@N] <mode>[:<stage>] | --off",
		Short: "Set or clear the tab's left-gutter marker",
		Long: "Write @rk_win_marker — the left-gutter marker the sidebar renders.\n" +
			"Accepted values: manual|auto|blocked, each optionally suffixed :1|:2|:3\n" +
			"(a bare mode means stage 1). Prints the stored token on stdout; --off\n" +
			"clears the option and prints nothing (also when already unset).\n" +
			"Reads go through 'xk tab show'.",
		Args:         cobra.RangeArgs(0, 2),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTabOptionSet(cmd, args, tmux.MarkerOption, off,
				func(v string) (tmux.WindowOptionOp, string) {
					parsed, err := validate.ParseMarker(v)
					if err != nil {
						return tmux.WindowOptionOp{}, err.Error()
					}
					return tmux.MarkerOp(parsed), ""
				})
		},
	}
	cmd.Flags().BoolVar(&off, "off", false, "Clear the marker (unset @rk_win_marker)")
	return cmd
}
