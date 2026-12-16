package main

// rk tab owner — the tab's operator-ownership trail. Writes @rk_win_owner
// through the shared signal setter (tab_signal.go). Operator-facing: the
// intended writer is the operator at enrollment; the value persists after
// monitoring ends as the operator-touched trail. Reads go through
// `rk tab show`.

import (
	"hexokit/internal/tmux"
	"hexokit/internal/validate"

	"github.com/spf13/cobra"
)

func newTabOwnerCmd() *cobra.Command {
	var off bool
	cmd := &cobra.Command{
		Use:   "owner [@N] operator | --off",
		Short: "Set or clear the tab's operator-ownership trail",
		Long: "Write @rk_win_owner — records that an operator has taken responsibility\n" +
			"for this window at least once (the trail persists after monitoring ends;\n" +
			"the sidebar shows it as done · operator-touched). The only accepted value\n" +
			"is operator. Prints the stored token on stdout; --off clears the option\n" +
			"and prints nothing (also when already unset). Reads go through\n" +
			"'xk tab show'.",
		Args:         cobra.RangeArgs(0, 2),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTabOptionSet(cmd, args, tmux.OwnerOption, off,
				func(v string) (tmux.WindowOptionOp, string) {
					parsed, err := validate.ParseOwner(v)
					if err != nil {
						return tmux.WindowOptionOp{}, err.Error()
					}
					return tmux.OwnerOp(parsed), ""
				})
		},
	}
	cmd.Flags().BoolVar(&off, "off", false, "Clear the owner trail (unset @rk_win_owner)")
	return cmd
}
