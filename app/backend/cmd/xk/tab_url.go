package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"hexokit/internal/tabaddr"
	"hexokit/internal/tmux"
	"hexokit/internal/validate"

	"github.com/spf13/cobra"
)

type tabURLOpts struct {
	short  bool
	pane   bool
	asJSON bool
}

// Package-level seams so `tab url` unit tests can resolve %N -> @N and
// @N -> agent pane without a live tmux server.
var (
	tabURLPaneWindowFn = func(ctx context.Context, paneID, server string) (string, error) {
		args := []string{"display-message", "-pt", paneID, "#{window_id}"}
		if server != "" && server != "default" {
			args = append([]string{"-L", server}, args...)
		}
		out, err := ownTabRunOutputFn(ctx, args)
		if err != nil {
			return "", fmt.Errorf("resolve window for pane %s: %w", paneID, err)
		}
		id := strings.TrimSpace(string(out))
		if msg := validate.ValidateWindowID(id, "Window ID"); msg != "" {
			return "", fmt.Errorf("resolve window for pane %s: %s", paneID, msg)
		}
		return id, nil
	}
	tabURLResolveAgentPaneFn = func(ctx context.Context, windowID, server string) (string, error) {
		return tmux.ResolveAgentPane(ctx, windowID, server)
	}
)

type tabURLResult struct {
	URL       string `json:"url"`
	Short     string `json:"short"`
	Host      string `json:"host"`
	Canonical bool   `json:"canonical"`
	Server    string `json:"server"`
	Window    string `json:"window"`
	Pane      string `json:"pane,omitempty"`
	Surface   string `json:"surface,omitempty"`
	Index     int    `json:"index,omitempty"`
}

func newTabURLCmd() *cobra.Command {
	var opts tabURLOpts
	cmd := &cobra.Command{
		Use:   "url [@N | <ref>] [--short] [--pane] [--json]",
		Short: "Print the canonical URL (or short address) of a tab",
		Long: "Print the canonical HTTPS tab URL (<origin>/{server}/{N}[#<frag>]) or\n" +
			"short slash address ([host/]{server}/@N[/<surface>[/<n>]]) of the\n" +
			"caller's own tab or an explicit tab, pane, surface, or web-tab ref.\n\n" +
			"With no positional argument, resolves the caller's own tab from\n" +
			"$TMUX_PANE / $TMUX. Surface refs without @N (code, web/2, 2) also\n" +
			"resolve against the caller's own tab. When the local daemon is\n" +
			"stopped or local-only, falls back to the bind-derived origin\n" +
			"(http://127.0.0.1:<port>) so the command still succeeds offline.\n\n" +
			"Stdout carries only the URL or short address (survives --quiet).\n" +
			"--pane appends #<pane> to the URL (or substitutes %P with --short),\n" +
			"and cannot be combined with a surface or web-tab reference.\n" +
			"--json emits {url, short, host, canonical, server, window, pane?,\n" +
			"surface?, index?} in the standard {\"ok\":true,\"result\":…} envelope.",
		Example: `  hexokit tab url
  hexokit tab url --short
  hexokit tab url --pane
  hexokit tab url web/2
  hexokit tab url @12/code
  hexokit tab url --json
  hexokit tab url loom2/hexokit/@12`,
		Args:         cobra.MaximumNArgs(1),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTabURL(cmd, args, opts)
		},
	}
	cmd.Flags().BoolVar(&opts.short, "short", false,
		"Emit the short slash address ([host/]server/@N or [host/]server/%P)")
	cmd.Flags().BoolVar(&opts.pane, "pane", false,
		"Include the pane fragment (#%P) in the URL (or %P with --short)")
	cmd.Flags().BoolVar(&opts.asJSON, "json", false,
		"Emit machine-readable tab URL metadata in the JSON result envelope")
	return cmd
}

func runTabURL(cmd *cobra.Command, args []string, opts tabURLOpts) error {
	ctx := tabContext(cmd)
	var cache targetResolverCache
	serverFlag := tabServerFlagValue(cmd)

	var (
		windowID  string
		paneID    string
		surface   string
		index     int
		server    string
		origin    string
		hostLabel string
		canonical bool
	)

	if len(args) == 0 {
		if cmd.Flags().Changed("server") || serverFlag != "" {
			return usageError(errors.New("@N is required when --server names another server"))
		}
		var err error
		windowID, server, err = ownWindowID(ctx)
		if err != nil {
			return err
		}
		if envPane := strings.TrimSpace(callerTMUXPaneFor(ctx)); tmux.ValidPaneID(envPane) {
			paneID = envPane
		}
		if opts.pane && paneID == "" {
			tctx, cancel := context.WithTimeout(ctx, tabCmdTimeout)
			paneID, err = tabURLResolveAgentPaneFn(tctx, windowID, server)
			cancel()
			if err != nil {
				return fmt.Errorf("resolve agent pane for %s: %w", windowID, err)
			}
		}
		self := cache.get(ctx)
		origin, hostLabel, canonical = localTabURLOrigin(self, "")
	} else {
		res, err := resolveCLITargetWithCache(ctx, args[0], serverFlag, cmd.Flags().Changed("server"), &cache)
		if err != nil {
			return err
		}
		if res.Ref.Surface != "" && opts.pane {
			return usageError(errors.New("--pane cannot be combined with a surface or web-tab reference"))
		}
		if res.IsSelf {
			server = res.Server
			if server == "" {
				if _, callerServer, ok := callerContextFor(ctx); ok {
					server = callerServer
				} else {
					server = "default"
				}
			}
			switch {
			case res.IsExactTmux:
				windowID, server, err = resolveTabWindow(ctx, tabaddr.Addr{WindowID: args[0]}, serverFlag)
				if err != nil {
					return err
				}
			case res.Ref.WindowID != "":
				windowID = res.Ref.WindowID
				paneID = res.Ref.PaneID
				surface = res.Ref.Surface
				index = res.Ref.Index
			case res.Ref.PaneID != "":
				paneID = res.Ref.PaneID
				tctx, cancel := context.WithTimeout(ctx, tabCmdTimeout)
				windowID, err = tabURLPaneWindowFn(tctx, paneID, server)
				cancel()
				if err != nil {
					return err
				}
			case res.Ref.Surface != "":
				surface = res.Ref.Surface
				index = res.Ref.Index
				windowID, server, err = resolveTabWindow(ctx, tabaddr.Addr{Surface: surface, Index: index}, res.Server)
				if err != nil {
					return err
				}
			default:
				return usageError(fmt.Errorf("invalid tab target %q: want @N, =session:window, %%N, surface, or canonical tab URL", args[0]))
			}
			if opts.pane && paneID == "" {
				tctx, cancel := context.WithTimeout(ctx, tabCmdTimeout)
				paneID, err = tabURLResolveAgentPaneFn(tctx, windowID, server)
				cancel()
				if err != nil {
					return fmt.Errorf("resolve agent pane for %s: %w", windowID, err)
				}
			}
			self := cache.get(ctx)
			origin, hostLabel, canonical = localTabURLOrigin(self, res.HostLabel)
		} else {
			if res.Ref.WindowID == "" {
				return usageError(errors.New("canonical tab URL requires a window ID (@N)"))
			}
			windowID = res.Ref.WindowID
			paneID = res.Ref.PaneID
			surface = res.Ref.Surface
			index = res.Ref.Index
			server = res.Server
			origin = res.Origin
			if res.CanonicalURL != "" {
				origin = res.CanonicalURL
			}
			canonical = strings.HasPrefix(strings.ToLower(origin), "https://") || res.CanonicalURL != ""
			hostLabel = res.HostLabel
		}
	}

	urlPane := ""
	if opts.pane {
		urlPane = paneID
	}
	formattedURL, err := tabaddr.FormatCanonicalSurfaceURL(origin, server, windowID, urlPane, surface, index)
	if err != nil {
		return err
	}
	shortAddr := tabaddr.FormatShortSurface(hostLabel, server, windowID, urlPane, surface, index)

	sink := newSink(cmd)
	if opts.asJSON {
		return sink.Envelope(tabURLResult{
			URL:       formattedURL,
			Short:     shortAddr,
			Host:      hostLabel,
			Canonical: canonical,
			Server:    server,
			Window:    windowID,
			Pane:      paneID,
			Surface:   surface,
			Index:     index,
		}, nil)
	}
	if opts.short {
		sink.Dataf("%s\n", shortAddr)
		return nil
	}
	sink.Dataf("%s\n", formattedURL)
	return nil
}

func localTabURLOrigin(self localHostIdentity, fallbackHost string) (origin, hostLabel string, canonical bool) {
	hostLabel = self.displayName
	if hostLabel == "" {
		hostLabel = fallbackHost
	}
	if self.canonicalURL != "" {
		return self.canonicalURL, hostLabel, true
	}
	return self.localOrigin, hostLabel, false
}
