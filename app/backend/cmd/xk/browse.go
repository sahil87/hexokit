package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"hexokit/internal/present"
	"hexokit/internal/tmux"
	"hexokit/internal/validate"

	"github.com/spf13/cobra"
)

const (
	browserShimName       = "xk-browser"
	legacyBrowserShimName = "rk-browser"
	xdgOpenName           = "xdg-open"
	macOpener             = "/usr/bin/open"
	browserMarker         = "managed-by: rk agent-setup (browser shim)"
	xdgOpenMarker         = "managed-by: rk agent-setup (xdg-open shim)"
	browseTimeout         = 5 * time.Second
	browseReceiptMax      = 128 << 10
)

func newBrowseCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "browse <url>",
		Short: "Open a URL in the calling tab's web strip",
		Long: "Open an HTTP, HTTPS or file URL, or a :PORT target, in the calling tab's web strip. " +
			"Outside a covered pane or if the daemon is unreachable, use the platform opener. " +
			"Other opener arguments pass through. JavaScript and data URLs are refused. " +
			"On macOS, direct /usr/bin/open calls open on the Mac host. " +
			"See 'rk help browse' for this help.",
		Example:            "  xk browse https://example.com\n  xk browse :4321",
		DisableFlagParsing: true,
		Args:               cobra.ArbitraryArgs,
		SilenceUsage:       true,
		RunE:               runBrowse,
	}
}

var (
	browseExec   = syscall.Exec
	browseClient = &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
)

func runBrowse(cmd *cobra.Command, args []string) error {
	for _, arg := range args {
		if present.UnsafeBrowseScheme(arg) {
			return errors.New("javascript and data URLs are refused")
		}
	}
	if len(args) != 1 {
		return browsePassThrough(args)
	}
	if _, _, err := present.BrowseTarget(args[0]); err != nil {
		return browsePassThrough(args)
	}

	ctx, cancel := context.WithTimeout(tabContext(cmd), browseTimeout)
	defer cancel()
	pane := os.Getenv("TMUX_PANE")
	if !tmux.ValidPaneID(pane) {
		return browsePassThrough(args)
	}
	prefix, server, ok := callerContext()
	if !ok || !filepath.IsAbs(prefix[1]) || validate.ValidateServerName(server) != "" {
		return browsePassThrough(args)
	}
	origin := coveredOrigin(ctx, prefix)
	if origin == "" {
		return browsePassThrough(args)
	}
	window, err := ownTabDisplayValue(ctx, prefix, pane, "#{window_id}")
	if err != nil || validate.ValidateWindowID(window, "Window ID") != "" {
		return browsePassThrough(args)
	}
	reached, full, err := postBrowserOpen(ctx, origin, window, server, pane, args[0])
	if !reached {
		return browsePassThrough(args)
	}
	if full {
		fmt.Fprintf(cmd.ErrOrStderr(), "Web strip is full. Agent link: %s\n", args[0])
	}
	return err
}

func postBrowserOpen(ctx context.Context, origin, window, server, pane, rawURL string) (reached, full bool, err error) {
	payload, err := json.Marshal(map[string]string{"url": rawURL, "pane": pane, "server": server})
	if err != nil {
		return true, false, err
	}
	endpoint := origin + "/api/windows/" + url.PathEscape(window) + "/open-url"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return true, false, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := browseClient.Do(req)
	if err != nil {
		return false, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var failure struct{ Error string }
		if json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&failure) == nil && failure.Error != "" {
			return true, false, fmt.Errorf("open URL in %s: %s", window, failure.Error)
		}
		return true, false, fmt.Errorf("open URL in %s: %s", window, resp.Status)
	}
	var receipt struct{ Shown *bool }
	err = json.NewDecoder(io.LimitReader(resp.Body, browseReceiptMax)).Decode(&receipt)
	return true, err == nil && receipt.Shown != nil && !*receipt.Shown, nil
}

func browserShimDir() string {
	if home, err := os.UserHomeDir(); err == nil {
		return rkShimsDir(home)
	}
	return ""
}

func findRealXdgOpen(pathEnv, shimDir string) (string, error) {
	for _, dir := range filepath.SplitList(pathEnv) {
		if dir == "" || (shimDir != "" && filepath.Clean(dir) == filepath.Clean(shimDir)) {
			continue
		}
		candidate, err := filepath.Abs(filepath.Join(dir, xdgOpenName))
		if err == nil && isRealXdgOpen(candidate) {
			return candidate, nil
		}
	}
	return "", errors.New("no real xdg-open found on PATH — install xdg-utils or fix PATH ordering")
}

func isRealXdgOpen(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, tmuxShimSniffLimit)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return false
	}
	head := string(buf[:n])
	return !strings.Contains(head, browserMarker) && !strings.Contains(head, xdgOpenMarker)
}

func browserFallbackEnv() []string {
	// xdg-open can itself consult BROWSER. Forwarding our own value would
	// re-enter the shim from the real opener on headless Linux.
	env := make([]string, 0, len(os.Environ())+1)
	for _, entry := range os.Environ() {
		if entry != "BROWSER="+browserShimName && entry != "BROWSER="+legacyBrowserShimName {
			env = append(env, entry)
		}
	}
	if tmux.OriginalTMUX != "" {
		env = append(env, "TMUX="+tmux.OriginalTMUX)
	}
	return env
}

func browsePassThrough(args []string) error {
	path := macOpener
	if runtime.GOOS != "darwin" {
		var err error
		path, err = findRealXdgOpen(os.Getenv("PATH"), browserShimDir())
		if err != nil {
			return err
		}
	}
	return browseExec(path, append([]string{path}, args...), browserFallbackEnv())
}
