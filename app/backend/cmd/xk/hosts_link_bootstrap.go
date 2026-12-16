package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"hexokit/internal/apphome"
	"hexokit/internal/settings"
	"hexokit/internal/tailnet"

	"github.com/spf13/cobra"
)

const (
	bootstrapDefaultInstallURL = "https://hexokit.com/install"
	bootstrapEnvTmpDir         = "HEXOKIT_BOOTSTRAP_TMP"
	bootstrapFetchTimeout      = 30 * time.Second
	bootstrapScriptMaxBytes    = 5 << 20
	bootstrapCmdWaitDelay      = 5 * time.Second
	bootstrapLogTailLines      = 20
)

// Package-level seams keep bootstrap orchestration unit-testable without real
// network calls, installer scripts, tsnet servers, or OS service managers.
var (
	bootstrapHTTPClientFn      = func() *http.Client { return &http.Client{Timeout: bootstrapFetchTimeout} }
	bootstrapEnrollFn          = tailnet.Enroll
	bootstrapEnableTailscaleFn = defaultBootstrapEnableTailscale
	bootstrapTailnetDirFn      = apphome.TailnetDir
	bootstrapSettingsLoadFn    = settings.Load
	bootstrapOSHostnameFn      = os.Hostname
	bootstrapSelfExeFn         = os.Executable
	bootstrapUserHomeDirFn     = os.UserHomeDir
	bootstrapLookPathFn        = exec.LookPath
	resolveInstalledXKFn       = defaultResolveInstalledXK
	bootstrapDaemonStartFn     = defaultBootstrapDaemonStart
	bootstrapAutostartFn       = defaultBootstrapAutostart
	bootstrapSystemBinDirs     = []string{"/opt/homebrew/bin", "/usr/local/bin", "/home/linuxbrew/.linuxbrew/bin"}
	bootstrapLogPollInterval   = 100 * time.Millisecond
)

type hostsLinkBootstrapOpts struct {
	peerOrigin   string
	explicitName string
	oneWay       bool
	timeout      time.Duration
	jsonOn       bool
	installURL   string
}

func validateBootstrapInstallURL(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return errors.New("must not be empty")
	}
	if strings.ContainsAny(trimmed, " \t\r\n") {
		return errors.New("must not contain whitespace")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return err
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return errors.New("must use http:// or https://")
	}
	if u.Host == "" || u.Hostname() == "" {
		return errors.New("must include a host")
	}
	return nil
}

func runHostsLinkBootstrap(cmd *cobra.Command, sink outputSink, opts hostsLinkBootstrapOpts) error {
	stateDir, err := bootstrapTailnetDirFn()
	if err != nil {
		return err
	}

	logFile, err := os.CreateTemp("", "hexokit-install-*.log")
	if err != nil {
		return fmt.Errorf("create install log file: %w", err)
	}

	sigCtx, stopSig := signal.NotifyContext(cmdContext(cmd), os.Interrupt, syscall.SIGTERM)
	defer stopSig()

	if err := runBootstrapParallelPhase(sigCtx, cmd.ErrOrStderr(), sink, stateDir, logFile, opts); err != nil {
		return err
	}
	return finalizeBootstrapHandoff(sigCtx, sink, opts)
}

func runBootstrapParallelPhase(
	sigCtx context.Context,
	errOut io.Writer,
	sink outputSink,
	stateDir string,
	logFile *os.File,
	opts hostsLinkBootstrapOpts,
) error {
	logPath := logFile.Name()
	installCtx, cancelInstall := context.WithCancel(sigCtx)
	defer cancelInstall()

	enrollCtx, cancelEnroll := context.WithTimeout(sigCtx, opts.timeout)
	defer cancelEnroll()

	installDone := make(chan struct{})
	var installErr error
	go func() {
		defer close(installDone)
		defer func() { _ = logFile.Close() }()
		installErr = runBootstrapInstall(installCtx, logFile, opts.installURL)
	}()

	type enrollOutcome struct {
		status tailnet.Status
		err    error
	}
	enrollCh := make(chan enrollOutcome, 1)
	cur := bootstrapSettingsLoadFn()
	reporter := newTailscaleProgressReporter(sink)
	go func() {
		st, eErr := bootstrapEnrollFn(enrollCtx, tailnet.EnrollOptions{
			StateDir:   stateDir,
			Hostname:   desiredBootstrapHostname(cur),
			ControlURL: cur.TailscaleControlURL,
			OnProgress: reporter.Report,
		})
		enrollCh <- enrollOutcome{status: st, err: eErr}
	}()

	res, installClosed, earlyErr := awaitParallelInstallAndEnroll(errOut, logPath, cancelEnroll, enrollCh, installDone, &installErr)
	if earlyErr != nil {
		return earlyErr
	}
	if res.err != nil {
		cancelInstall()
		if !installClosed {
			<-installDone
		}
		_ = os.Remove(logPath)
		return res.err
	}

	if err := bootstrapEnableTailscaleFn(); err != nil {
		cancelInstall()
		if !installClosed {
			<-installDone
		}
		_ = os.Remove(logPath)
		return fmt.Errorf("persist tailscale.enabled: %w", err)
	}

	canonicalURL := res.status.CanonicalURL
	if canonicalURL == "" {
		canonicalURL = res.status.URL
	}
	sink.Notef("✓ Tailscale ready (%s).\n", canonicalURL)

	if !installClosed {
		sink.Notef("Finishing HexoKit toolkit install...\n")
		streamLogUntilDone(sigCtx, sink.chatter, logPath, installDone)
		<-installDone
	}
	if installErr != nil {
		dumpInstallLogTail(errOut, logPath, bootstrapLogTailLines)
		return fmt.Errorf("background toolkit install failed: %w", installErr)
	}
	_ = os.Remove(logPath)
	return nil
}

func desiredBootstrapHostname(cur settings.Settings) string {
	if cur.TailscaleHostname != "" {
		return cur.TailscaleHostname
	}
	host, _ := bootstrapOSHostnameFn()
	return tailnet.DefaultHostnameFrom(cur.InstanceName, host)
}

func awaitParallelInstallAndEnroll[T any](
	errOut io.Writer,
	logPath string,
	cancelEnroll context.CancelFunc,
	enrollCh <-chan T,
	installDone <-chan struct{},
	installErr *error,
) (res T, installClosed bool, err error) {
	select {
	case res = <-enrollCh:
		return res, false, nil
	case <-installDone:
		if *installErr != nil {
			cancelEnroll()
			<-enrollCh
			dumpInstallLogTail(errOut, logPath, bootstrapLogTailLines)
			return res, true, fmt.Errorf("background toolkit install failed: %w", *installErr)
		}
		res = <-enrollCh
		return res, true, nil
	}
}

func finalizeBootstrapHandoff(ctx context.Context, sink outputSink, opts hostsLinkBootstrapOpts) error {
	installedXK, err := resolveInstalledXKFn()
	if err != nil {
		return err
	}

	localOrigin := tailscaleOriginFn(ctx)
	if _, ok := selfHealthFn(ctx, localOrigin); !ok {
		sink.Notef("Starting local HexoKit daemon...\n")
		if err := bootstrapDaemonStartFn(ctx, installedXK, localOrigin); err != nil {
			return err
		}
	}

	st, err := tailscaleFetchStatus(ctx, localOrigin)
	if err != nil {
		return err
	}
	if st.State != tailnet.StateReady || strings.TrimSpace(st.CanonicalURL) == "" {
		if !st.Enabled {
			if err := tailscalePostJSON(ctx, localOrigin, "/api/settings", map[string]any{"tailscale.enabled": true}, nil); err != nil {
				return err
			}
		}
		if _, err := pollTailscaleReady(ctx, localOrigin, opts.timeout, sink); err != nil {
			return err
		}
	}

	if err := bootstrapAutostartFn(ctx, installedXK); err != nil {
		sink.Notef("Note: could not enable daemon autostart (%v); run 'xk daemon autostart on' manually if needed.\n", err)
	}

	return linkPeerAndReport(ctx, sink, localOrigin, opts.peerOrigin, opts.explicitName, opts.oneWay, opts.jsonOn)
}

func runBootstrapInstall(ctx context.Context, logFile *os.File, installURL string) error {
	scriptBody, err := fetchBootstrapScript(ctx, installURL)
	if err != nil {
		_, _ = fmt.Fprintf(logFile, "fetch install script error: %v\n", err)
		return err
	}
	cmd := exec.CommandContext(ctx, "sh")
	cmd.Stdin = bytes.NewReader(scriptBody)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = bootstrapCmdWaitDelay
	cmd.Cancel = func() error {
		if cmd.Process == nil || cmd.Process.Pid <= 0 {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	return nil
}

func fetchBootstrapScript(ctx context.Context, installURL string) ([]byte, error) {
	fetchCtx, cancel := context.WithTimeout(ctx, bootstrapFetchTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, installURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := bootstrapHTTPClientFn().Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch install script %s: %w", installURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("fetch install script %s: HTTP %d", installURL, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, bootstrapScriptMaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read install script %s: %w", installURL, err)
	}
	if len(body) > bootstrapScriptMaxBytes {
		return nil, fmt.Errorf("install script %s exceeds %d bytes", installURL, bootstrapScriptMaxBytes)
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return nil, fmt.Errorf("install script %s is empty", installURL)
	}
	return body, nil
}

func defaultBootstrapEnableTailscale() error {
	return settings.Update(func(s *settings.Settings) (bool, error) {
		if s.TailscaleEnabled {
			return false, nil
		}
		s.TailscaleEnabled = true
		return true, nil
	})
}

func streamLogUntilDone(ctx context.Context, out io.Writer, logPath string, done <-chan struct{}) {
	if out == nil || out == io.Discard {
		select {
		case <-done:
		case <-ctx.Done():
		}
		return
	}

	f, err := os.Open(logPath)
	if err != nil {
		select {
		case <-done:
		case <-ctx.Done():
		}
		return
	}
	defer f.Close()

	buf := make([]byte, 4096)
	drain := func() {
		for {
			n, rerr := f.Read(buf)
			if n > 0 {
				_, _ = out.Write(buf[:n])
			}
			if rerr != nil {
				return
			}
		}
	}

	ticker := time.NewTicker(bootstrapLogPollInterval)
	defer ticker.Stop()
	for {
		drain()
		select {
		case <-done:
			drain()
			return
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func dumpInstallLogTail(errOut io.Writer, logPath string, maxLines int) {
	if errOut == nil {
		return
	}
	data, err := os.ReadFile(logPath)
	if err == nil {
		trimmed := strings.TrimRight(string(data), "\r\n")
		if trimmed != "" {
			lines := strings.Split(trimmed, "\n")
			if maxLines > 0 && len(lines) > maxLines {
				lines = lines[len(lines)-maxLines:]
			}
			_, _ = fmt.Fprintf(errOut, "--- Install log (last %d lines) ---\n%s\n--- End install log ---\n", len(lines), strings.Join(lines, "\n"))
		}
	}
	_, _ = fmt.Fprintf(errOut, "Install log preserved at: %s\n", logPath)
}

func defaultResolveInstalledXK() (string, error) {
	home, _ := bootstrapUserHomeDirFn()
	var dirs []string
	if home != "" {
		dirs = append(dirs,
			filepath.Join(home, ".local", "share", "shll", "bin"),
			filepath.Join(home, ".local", "bin"),
		)
	}
	dirs = append(dirs, bootstrapSystemBinDirs...)

	var candidates []string
	for _, dir := range dirs {
		candidates = append(candidates,
			filepath.Join(dir, "xk"),
			filepath.Join(dir, "hexokit"),
		)
	}
	for _, name := range []string{"xk", "hexokit"} {
		if p, err := bootstrapLookPathFn(name); err == nil && p != "" {
			candidates = append(candidates, p)
		}
	}

	var selfRaw, selfResolved string
	if exe, err := bootstrapSelfExeFn(); err == nil && exe != "" {
		selfRaw = filepath.Clean(exe)
		if r, rerr := filepath.EvalSymlinks(selfRaw); rerr == nil {
			selfResolved = r
		} else {
			selfResolved = selfRaw
		}
	}

	tmpRaw, tmpResolved := normalizedBootstrapTmpDir()

	for _, cand := range candidates {
		if isAcceptedInstalledXK(cand, selfRaw, selfResolved, tmpRaw, tmpResolved) {
			return cand, nil
		}
	}
	return "", errors.New("installed xk binary not found in standard bin directories or PATH")
}

func isAcceptedInstalledXK(cand, selfRaw, selfResolved, tmpRaw, tmpResolved string) bool {
	if cand == "" {
		return false
	}
	cleanCand := filepath.Clean(cand)
	info, err := os.Stat(cleanCand)
	if err != nil || info.IsDir() || info.Mode()&0o111 == 0 {
		return false
	}
	resolvedCand, err := filepath.EvalSymlinks(cleanCand)
	if err != nil {
		return false
	}
	if selfResolved != "" && (resolvedCand == selfResolved || cleanCand == selfRaw) {
		return false
	}
	if tmpRaw != "" && isPathWithinDir(cleanCand, tmpRaw) {
		return false
	}
	if tmpResolved != "" && isPathWithinDir(resolvedCand, tmpResolved) {
		return false
	}
	return true
}

func defaultBootstrapDaemonStart(ctx context.Context, installedXK, localOrigin string) error {
	return startLocalDaemonWithBin(ctx, installedXK, localOrigin)
}

func defaultBootstrapAutostart(ctx context.Context, installedXK string) error {
	autoCtx, cancel := context.WithTimeout(ctx, hostsLinkAutostartTimeout)
	defer cancel()

	cmd := exec.CommandContext(autoCtx, installedXK, "daemon", "autostart", "on")
	out, err := cmd.CombinedOutput()
	if err != nil {
		trimmed := strings.TrimSpace(string(out))
		if trimmed != "" {
			return fmt.Errorf("%s (%w)", trimmed, err)
		}
		return err
	}
	return nil
}

func normalizedBootstrapTmpDir() (cleanRaw, resolved string) {
	raw := strings.TrimSpace(os.Getenv(bootstrapEnvTmpDir))
	if raw == "" || !filepath.IsAbs(raw) {
		return "", ""
	}
	cleanRaw = filepath.Clean(raw)
	if cleanRaw == string(filepath.Separator) {
		return "", ""
	}
	r, err := filepath.EvalSymlinks(cleanRaw)
	if err != nil {
		return cleanRaw, ""
	}
	return cleanRaw, r
}

func cleanupBootstrapTmp() {
	cleanRaw, resolvedTmp := normalizedBootstrapTmpDir()
	if cleanRaw == "" || resolvedTmp == "" {
		return
	}
	exe, err := bootstrapSelfExeFn()
	if err != nil || exe == "" {
		return
	}
	resolvedExe, err := filepath.EvalSymlinks(exe)
	if err != nil {
		resolvedExe = filepath.Clean(exe)
	}
	if !isPathWithinDir(resolvedExe, resolvedTmp) {
		return
	}
	_ = os.RemoveAll(cleanRaw)
}

func isPathWithinDir(target, dir string) bool {
	if target == "" || dir == "" {
		return false
	}
	rel, err := filepath.Rel(dir, target)
	if err != nil {
		return false
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}
