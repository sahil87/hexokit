package main

// rk tab layout — read or mutate a tab's @rk_win_layout. The verbs are
// internal/layoutspec's pure port of the frontend tree mutations, so agent
// and human go through one add/close/promote/cycle model. An unset or
// unparseable stored value reads as layoutspec.Default() (the bare tty leaf —
// the frontend's effectiveLayout fallback) and is REPLACED on write, never an
// error (Constitution II degrade rule).

import (
	"context"
	"errors"
	"fmt"

	"hexokit/internal/layoutspec"
	"hexokit/internal/tabaddr"
	"hexokit/internal/tmux"

	"github.com/spf13/cobra"
)

var (
	tabLayoutAddFlag     string
	tabLayoutRmFlag      string
	tabLayoutPromoteFlag string
	tabLayoutCycleFlag   bool
	tabLayoutJSONFlag    bool
)

// tabLayoutReceipt is the --json success document, on the read and every
// mutating form alike: the window id and the resulting layout value.
type tabLayoutReceipt struct {
	Window string `json:"window"`
	Layout string `json:"layout"`
}

var tabLayoutCmd = &cobra.Command{
	Use:   "layout [@N] [L | --add S | --rm S | --promote S | --cycle]",
	Short: "Read or mutate a tab's surface layout",
	Long: "Read or mutate a tab's @rk_win_layout — a canonical split tree\n" +
		"(e.g. h(tty,v(code,web)): h lays children left→right, v top→bottom,\n" +
		"1–3 tiles). Legacy <shape>:<surface,…> preset strings still parse and\n" +
		"rewrite to the tree form.\n\n" +
		"With a positional value the layout is SET (either grammar, validated;\n" +
		"malformed is a usage error). The flag forms mutate the current value\n" +
		"through the shared tree verbs: --add splits the last tile (reading\n" +
		"order) along its longer axis, --rm removes a tile (its neighbours\n" +
		"absorb the space, the structure is kept), --promote moves a tile to\n" +
		"slot A (the template's main tile), --cycle walks the tile count's\n" +
		"templates. Exactly one form may be given. With neither, the effective\n" +
		"layout prints and nothing is written.\n\n" +
		"An unset or unparseable stored value reads as tty. Every form prints\n" +
		"the tree form of the resulting layout on stdout.",
	Args:         cobra.MaximumNArgs(2),
	SilenceUsage: true,
	RunE:         runTabLayout,
}

func init() {
	tabLayoutCmd.Flags().StringVar(&tabLayoutAddFlag, "add", "",
		"Add a surface (splits the last tile along its longer axis)")
	tabLayoutCmd.Flags().StringVar(&tabLayoutRmFlag, "rm", "",
		"Remove a surface from the layout (its neighbours absorb the space)")
	tabLayoutCmd.Flags().StringVar(&tabLayoutPromoteFlag, "promote", "",
		"Move a surface to slot A")
	tabLayoutCmd.Flags().BoolVar(&tabLayoutCycleFlag, "cycle", false,
		"Cycle to the next template for the tile count")
	tabLayoutCmd.Flags().BoolVar(&tabLayoutJSONFlag, "json", false,
		"Emit the machine-readable envelope (exactly one JSON document on stdout)")
	tabLayoutCmd.MarkFlagsMutuallyExclusive("add", "rm", "promote", "cycle")
}

// layoutSentinelError maps a layoutspec sentinel to its exit class:
// ErrUnknownSurface is user input (usage, exit 2); the rest are operational
// (exit 1).
func layoutSentinelError(err error) error {
	switch {
	case errors.Is(err, layoutspec.ErrUnknownSurface):
		return usageError(err)
	default:
		return err
	}
}

func runTabLayout(cmd *cobra.Command, args []string) error {
	addrArg := ""
	value := ""
	switch len(args) {
	case 1:
		// One bare argument is the layout value to set (layoutspec decides);
		// tab references (canonical URL, shorthand, @N, or =session:window)
		// select the read-only form.
		if tabaddr.LooksLikeRef(args[0]) {
			addrArg = args[0]
		} else {
			value = args[0]
		}
	case 2:
		addrArg, value = args[0], args[1]
	}

	mutating := value != "" || tabLayoutAddFlag != "" || tabLayoutRmFlag != "" ||
		tabLayoutPromoteFlag != "" || tabLayoutCycleFlag
	if value != "" && (tabLayoutAddFlag != "" || tabLayoutRmFlag != "" ||
		tabLayoutPromoteFlag != "" || tabLayoutCycleFlag) {
		return usageError(fmt.Errorf("give exactly one of a positional layout, --add, --rm, --promote, or --cycle"))
	}
	if value != "" {
		if _, err := layoutspec.Parse(value); err != nil {
			return usageError(err)
		}
	}

	ctx := tabContext(cmd)
	res, _, windowID, server, err := resolveTabTarget(ctx, cmd, addrArg, tabServerFlag)
	if err != nil {
		return err
	}
	if !res.IsSelf {
		return dispatchRemoteTarget(cmd, args, 0, true, res)
	}
	ctx, cancel := context.WithTimeout(ctx, tabCmdTimeout)
	defer cancel()

	layout, invalid, err := tabLayoutValue(ctx, windowID, server, value, mutating)
	sink := newSink(cmd)
	if invalid != "" {
		sink.Notef("replacing unparseable @rk_win_layout %q with %s\n", invalid, layoutspec.Default())
	}
	if err != nil {
		return err
	}
	tabLayoutReport(sink, windowID, layout)
	if mutating {
		tabWakeFn(ctx, server)
	}
	return nil
}

// tabLayoutValue completes the layout transaction before the caller reports
// the result or wakes the viewer. invalid carries a malformed stored value.
func tabLayoutValue(ctx context.Context, windowID, server, value string, mutating bool) (layout, invalid string, err error) {
	if mutating {
		locked, unlock, err := tmux.LockWebTabs(ctx, windowID, server)
		if err != nil {
			return "", "", err
		}
		defer unlock()
		ctx = locked
	}

	var next layoutspec.Node
	if value != "" {
		next, err = layoutspec.Parse(value)
		if err != nil {
			return "", "", usageError(err)
		}
		// A plain write refuses a foreign leaf that another window holds.
		// Only a tree with foreign leaves requires a server-wide read.
		if next.HasForeign() {
			windows, err := tabServerWindows(ctx, server)
			if err != nil {
				return "", "", err
			}
			if err := tmux.CheckLiveInOnePlace(next, windowID, windows); err != nil {
				var held *tmux.LeafHeldError
				if errors.As(err, &held) {
					return "", "", err
				}
				return "", "", usageError(err)
			}
		}
	} else {
		raw, err := tmux.GetWindowOption(ctx, windowID, server, tmux.LayoutOption)
		if err != nil {
			return "", "", err
		}
		current, err := layoutspec.Parse(raw)
		if err != nil {
			invalid = raw
			current = layoutspec.Default()
		}
		if !mutating {
			return current.String(), invalid, nil
		}
		next, err = editTabLayout(current)
		if err != nil {
			return "", invalid, layoutSentinelError(err)
		}
	}

	layout = next.String()
	return layout, invalid, tabSetWindowOptionsFn(ctx, windowID, server, []tmux.WindowOptionOp{{Key: tmux.LayoutOption, Value: &layout}})
}

func editTabLayout(layout layoutspec.Node) (layoutspec.Node, error) {
	switch {
	case tabLayoutAddFlag != "":
		return layoutspec.Add(layout, tabLayoutAddFlag)
	case tabLayoutRmFlag != "":
		return layoutspec.Close(layout, tabLayoutRmFlag)
	case tabLayoutPromoteFlag != "":
		if !layout.Has(tabLayoutPromoteFlag) {
			if !layoutspec.IsSurface(tabLayoutPromoteFlag) {
				return layoutspec.Node{}, fmt.Errorf("%w: %q", layoutspec.ErrUnknownSurface, tabLayoutPromoteFlag)
			}
			return layoutspec.Node{}, fmt.Errorf("%w: %q", layoutspec.ErrSurfaceAbsent, tabLayoutPromoteFlag)
		}
		return layoutspec.Promote(layout, tabLayoutPromoteFlag), nil
	default: // --cycle
		return layoutspec.Cycle(layout), nil
	}
}

// tabServerWindows enumerates every window on the server across all sessions
// — the holder-lookup input for the live-in-one-place check. @N is unique per
// server, so a foreign leaf may name a window in any session.
//
// It runs under the server mutation lock, so it reads ids and layouts straight
// from tmux — ListWindows' per-window status reconcilers must not run while
// the lock is held.
func tabServerWindows(ctx context.Context, server string) ([]tmux.WindowInfo, error) {
	return tmux.ListServerWindowLayouts(ctx, server)
}

// tabLayoutReport prints the verb's one result line, or the --json receipt
// when the flag is set.
func tabLayoutReport(sink outputSink, windowID, layout string) {
	if tabLayoutJSONFlag {
		sink.JSONResult(tabLayoutReceipt{Window: windowID, Layout: layout})
		return
	}
	sink.Dataf("%s\n", layout)
}
