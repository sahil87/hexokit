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
	bootstrapDefaultInstallURL  = "https://hexokit.com/install"
	bootstrapEnvTmpDir          = "HEXOKIT_BOOTSTRAP_TMP"
	bootstrapFetchTimeout       = 30 * time.Second
	bootstrapScriptMaxBytes     = 5 << 20
	bootstrapCmdWaitDelay       = 5 * time.Second
	bootstrapDaemonStartTimeout = 60 * time.Second
	bootstrapAutostartTimeout   = 15 * time.Second
	bootstrapLogTailLines       = 20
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
	defer cleanupBootstrapTmp()

	stateDir, err := bootstrapTailnetDirFn()
	if err != nil {
		return err
	}

	logFile, err := os.CreateTemp("", "hexokit-install-*.log")
	if err != nil {
		return fmt.Errorf("create install log file: %w", err)
	}
	logPath := logFile.Name()

	ctx := cmdContext(cmd)
	sigCtx, stopSig := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stopSig()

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

	cur := bootstrapSettingsLoadFn()
	desired := cur.TailscaleHostname
	if desired == "" {
		host, _ := bootstrapOSHostnameFn()
		desired = tailnet.DefaultHostnameFrom(cur.InstanceName, host)
	}

	type enrollOutcome struct {
		status tailnet.Status
		err    error
	}
	enrollCh := make(chan enrollOutcome, 1)

	isTTY := sink.chatter != io.Discard && isStderrTTYFn(sink.chatter)
	var (
		lastState   tailnet.State
		lastAuthURL string
		lastLockCmd string
	)

	go func() {
		st, eErr := bootstrapEnrollFn(enrollCtx, tailnet.EnrollOptions{
			StateDir:   stateDir,
			Hostname:   desired,
			ControlURL: cur.TailscaleControlURL,
			OnProgress: func(s tailnet.Status) {
				reportBootstrapEnrollProgress(sink, isTTY, s, &lastState, &lastAuthURL, &lastLockCmd)
			},
		})
		enrollCh <- enrollOutcome{status: st, err: eErr}
	}()

	var res enrollOutcome
	installClosed := false
	select {
	case res = <-enrollCh:
	case <-installDone:
		installClosed = true
		if installErr != nil {
			cancelEnroll()
			<-enrollCh
			dumpInstallLogTail(cmd.ErrOrStderr(), logPath, bootstrapLogTailLines)
			return fmt.Errorf("background toolkit install failed: %w", installErr)
		}
		res = <-enrollCh
	}

	if res.err != nil {
		cancelInstall()
		if !installClosed {
			<-installDone
		}
		if installClosed && installErr != nil {
			dumpInstallLogTail(cmd.ErrOrStderr(), logPath, bootstrapLogTailLines)
		} else {
			_ = os.Remove(logPath)
		}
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
		dumpInstallLogTail(cmd.ErrOrStderr(), logPath, bootstrapLogTailLines)
		return fmt.Errorf("background toolkit install failed: %w", installErr)
	}
	_ = os.Remove(logPath)

	installedXK, err := resolveInstalledXKFn()
	if err != nil {
		return err
	}

	localOrigin := tailscaleOriginFn(sigCtx)
	if _, ok := selfHealthFn(sigCtx, localOrigin); !ok {
		sink.Notef("Starting local HexoKit daemon...\n")
		if err := bootstrapDaemonStartFn(sigCtx, installedXK, localOrigin); err != nil {
			return err
		}
	}

	st, err := tailscaleFetchStatus(sigCtx, localOrigin)
	if err != nil {
		return err
	}
	if st.State != tailnet.StateReady || strings.TrimSpace(st.CanonicalURL) == "" {
		if _, err := pollTailscaleReady(sigCtx, localOrigin, opts.timeout, sink); err != nil {
			return err
		}
	}

	if err := bootstrapAutostartFn(sigCtx, installedXK); err != nil {
		sink.Notef("Note: could not enable daemon autostart (%v); run 'xk daemon autostart on' manually if needed.\n", err)
	}

	return linkPeerAndReport(sigCtx, sink, localOrigin, opts.peerOrigin, opts.explicitName, opts.oneWay, opts.jsonOn)
}

func reportBootstrapEnrollProgress(
	sink outputSink,
	isTTY bool,
	st tailnet.Status,
	lastState *tailnet.State,
	lastAuthURL *string,
	lastLockCmd *string,
) {
	//exhaustive:enforce
	switch st.State {
	case tailnet.StateOff:
		// Enroll never transitions into StateOff.
	case tailnet.StateStarting:
		if *lastState != tailnet.StateStarting {
			sink.Notef("Starting embedded Tailscale...\n")
		}
	case tailnet.StateNeedsLogin:
		if st.AuthURL != "" && st.AuthURL != *lastAuthURL {
			writeTailscaleAuthPrompt(sink, isTTY, st.AuthURL)
			*lastAuthURL = st.AuthURL
		} else if *lastState != tailnet.StateNeedsLogin && st.AuthURL == "" {
			sink.Notef("Waiting for Tailscale login URL...\n")
		}
	case tailnet.StateNeedsApproval:
		if *lastState != tailnet.StateNeedsApproval {
			if st.DocsURL != "" {
				sink.Notef("Waiting for Tailscale admin machine approval: %s\n", st.DocsURL)
			} else {
				sink.Notef("Waiting for Tailscale admin machine approval...\n")
			}
		}
	case tailnet.StateTailnetLock:
		if st.LockCommand != *lastLockCmd || *lastState != tailnet.StateTailnetLock {
			if st.LockCommand != "" {
				sink.Notef("Tailnet Lock signing required:\n  %s\nWaiting for node signature...\n", st.LockCommand)
			} else {
				sink.Notef("Waiting for Tailnet Lock signing...\n")
			}
			*lastLockCmd = st.LockCommand
		}
	case tailnet.StateWaitingCert:
		if *lastState != tailnet.StateWaitingCert {
			sink.Notef("Waiting for HTTPS certificate...\n")
		}
	case tailnet.StateReady:
		if st.HostnameSuffixed {
			sink.Notef("Note: desired hostname %q was taken; assigned %q.\n", st.DesiredHostname, st.AssignedHostname)
		}
	case tailnet.StateError:
		// Enroll surfaces StateError via its returned error.
	}
	*lastState = st.State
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
	startCtx, cancel := context.WithTimeout(ctx, bootstrapDaemonStartTimeout)
	defer cancel()

	cmd := exec.CommandContext(startCtx, installedXK, "daemon", "start", "--if-not-running")
	out, err := cmd.CombinedOutput()
	if err != nil {
		trimmed := strings.TrimSpace(string(out))
		if trimmed != "" {
			return fmt.Errorf("start local daemon: %s (%w)", trimmed, err)
		}
		return fmt.Errorf("start local daemon: %w", err)
	}
	return waitForLocalDaemonHealth(ctx, localOrigin)
}

func defaultBootstrapAutostart(ctx context.Context, installedXK string) error {
	autoCtx, cancel := context.WithTimeout(ctx, bootstrapAutostartTimeout)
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
