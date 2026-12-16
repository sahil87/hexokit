package main

// rk tab show — dump every @rk_win_* option of a tab in one read (the
// internal/tmux ShowWindowOptions primitive), human key-value rows or --json.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"text/tabwriter"

	"hexokit/internal/tabaddr"
	"hexokit/internal/tmux"

	"github.com/spf13/cobra"
)

var _ = context.Background // tabContext's return type anchors the import

func newTabShowCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "show [@N] [--json]",
		Short: "Dump every @rk_win_* option and canonical addresses of a tab",
		Long: "Dump a tab's @rk_win_* tmux options (layout, web-tab family, code root)\n" +
			"alongside its derived short address and canonical URL in one read:\n" +
			"key<TAB>value rows sorted by key, so 'xk tab show | grep web_' works.\n" +
			"--json prints the flat object inside the standard {\"ok\",\"result\"}\n" +
			"envelope. Even a live tab with no @rk_win_* options emits short and url\n" +
			"and exits 0.",
		Args:         cobra.MaximumNArgs(1),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTabShow(cmd, args, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false,
		"Print the options as a flat JSON object inside the {\"ok\",\"result\"} envelope")
	return cmd
}

func runTabShow(cmd *cobra.Command, args []string, asJSON bool) error {
	addrArg := ""
	if len(args) == 1 {
		addrArg = args[0]
	}
	ctx := tabContext(cmd)
	res, _, windowID, server, err := resolveTabTarget(ctx, cmd, addrArg, tabServerFlagValue(cmd))
	if err != nil {
		return err
	}
	if !res.IsSelf {
		return dispatchRemoteTarget(cmd, args, 0, true, res)
	}
	ctx, cancel := context.WithTimeout(ctx, tabCmdTimeout)
	defer cancel()
	opts, err := tmux.ShowWindowOptions(ctx, windowID, server)
	if err != nil {
		return err
	}
	if opts == nil {
		opts = make(map[string]string)
	}
	self := resolveLocalHostIdentity(ctx)
	origin, hostLabel, _ := localTabURLOrigin(self, "")
	if u := formatLocalTabURL(origin, server, windowID); u != "" {
		opts["url"] = u
	}
	if short := tabaddr.FormatShort(hostLabel, server, windowID, ""); short != "" {
		opts["short"] = short
	}

	sink := newSink(cmd)
	if asJSON {
		if err := sink.Envelope(opts, nil); err != nil {
			return fmt.Errorf("encoding window options: %w", err)
		}
		return nil
	}

	return renderTabShowHuman(sink, opts)
}

func renderTabShowHuman(sink outputSink, opts map[string]string) error {
	if len(opts) == 0 {
		return nil
	}
	keys := make([]string, 0, len(opts))
	for k := range opts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var buf strings.Builder
	tw := tabwriter.NewWriter(&buf, 0, 0, 2, ' ', 0)
	for _, k := range keys {
		fmt.Fprintf(tw, "%s\t%s\n", k, opts[k])
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	sink.Dataf("%s", buf.String())
	return nil
}
