package api

// POST /api/windows/{windowId}/code-open?server=<server> — resolve a terminal
// file reference against the window's tmux-derived candidate roots, verify it
// exists as a non-directory file on disk, and open it inside the tab's live
// code-server editor via rk-code-bridge (`rk.openFile` with automatic
// `vscode.open` fallback on older installed VSIX builds).

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"hexokit/internal/codebridge"
	"hexokit/internal/codeserver"
	"hexokit/internal/config"
	"hexokit/internal/tmux"
	"hexokit/internal/validate"
)

const (
	maxCodeOpenBody       = 16 << 10
	maxCodeOpenPathBytes  = 1024
	maxCodeOpenWaitMs     = 10000
	codeOpenPollInterval  = 250 * time.Millisecond
	codeOpenTmuxTimeout   = 5 * time.Second
	codeOpenBridgeTimeout = 5 * time.Second
	codeOpenPingTimeout   = 2 * time.Second
)

type codeOpenRequest struct {
	Path   string `json:"path"`
	Line   int    `json:"line,omitempty"`
	Col    int    `json:"col,omitempty"`
	WaitMs int    `json:"waitMs,omitempty"`
}

type codeOpenSuccessResponse struct {
	OK            bool   `json:"ok"`
	ResolvedPath  string `json:"resolvedPath"`
	LineSupported bool   `json:"lineSupported"`
}

type codeOpenErrorResponse struct {
	Error        string `json:"error"`
	Code         string `json:"code"`
	ResolvedPath string `json:"resolvedPath,omitempty"`
}

type openFileBridgeArg struct {
	Path string `json:"path"`
	Line int    `json:"line,omitempty"`
	Col  int    `json:"col,omitempty"`
}

var (
	codeServerReachableFn = defaultCodeServerReachable
	codeBridgeInstalledFn = defaultCodeBridgeInstalled
	codeBridgeHostsDirFn  = codebridge.HostsDir
	codeBridgeCallFn      = codebridge.Call
	codeBridgePingFn      = codebridge.Ping
	codeOpenPIDAliveFn    = codebridge.PIDAlive
	codeOpenStatFn        = os.Stat
	codeOpenExpandTildeFn = validate.ExpandTilde
)

func defaultCodeServerReachable(port int) bool {
	if port <= 0 {
		return false
	}
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), codeServerDialTimeout)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func defaultCodeBridgeInstalled() bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	version, err := codeserver.InstalledBridgeVersion(codeserver.ExtensionsDir(home))
	return err == nil && version != ""
}

func (s *Server) handleCodeOpen(w http.ResponseWriter, r *http.Request) {
	windowID, ok := parseWindowID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid window ID")
		return
	}

	server := r.URL.Query().Get("server")
	if server == "" {
		server = "default"
	} else if msg := validate.ValidateServerName(server); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	var req codeOpenRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCodeOpenBody)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON request body")
		return
	}
	if len(req.Path) == 0 || len(req.Path) > maxCodeOpenPathBytes || strings.ContainsRune(req.Path, '\x00') || strings.TrimSpace(req.Path) == "" {
		writeError(w, http.StatusBadRequest, "Invalid file path")
		return
	}
	if req.Line < 0 || req.Col < 0 {
		writeError(w, http.StatusBadRequest, "Line and column must be non-negative")
		return
	}
	if req.WaitMs < 0 {
		req.WaitMs = 0
	} else if req.WaitMs > maxCodeOpenWaitMs {
		req.WaitMs = maxCodeOpenWaitMs
	}

	roots, folderFallback := s.deriveCodeOpenRoots(r.Context(), server, windowID)
	absPath, errStatus, errCode, errMsg := resolveCodeOpenPath(req.Path, roots, codeOpenStatFn, codeOpenExpandTildeFn)
	if errCode != "" {
		writeJSON(w, errStatus, codeOpenErrorResponse{
			Error:        errMsg,
			Code:         errCode,
			ResolvedPath: absPath,
		})
		return
	}

	if !codeServerReachableFn(s.codeServerPort) {
		writeJSON(w, http.StatusServiceUnavailable, codeOpenErrorResponse{
			Error:        "code-server is not running",
			Code:         "code_server_unavailable",
			ResolvedPath: absPath,
		})
		return
	}
	if !codeBridgeInstalledFn() {
		writeJSON(w, http.StatusServiceUnavailable, codeOpenErrorResponse{
			Error:        "code bridge extension is not installed",
			Code:         "bridge_not_installed",
			ResolvedPath: absPath,
		})
		return
	}

	hostsDir, err := codeBridgeHostsDirFn()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, codeOpenErrorResponse{
			Error:        "code editor is not open for this tab",
			Code:         "editor_not_ready",
			ResolvedPath: absPath,
		})
		return
	}

	host, err := waitForLiveCodeOpenHost(r.Context(), hostsDir, server, windowID, folderFallback, time.Duration(req.WaitMs)*time.Millisecond)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if host == nil {
		writeJSON(w, http.StatusServiceUnavailable, codeOpenErrorResponse{
			Error:        "code editor is not open for this tab",
			Code:         "editor_not_ready",
			ResolvedPath: absPath,
		})
		return
	}

	lineSupported, err := callCodeOpenBridge(r.Context(), host.Sock, absPath, req.Line, req.Col)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, codeOpenErrorResponse{
			Error:        err.Error(),
			Code:         "bridge_error",
			ResolvedPath: absPath,
		})
		return
	}

	writeJSON(w, http.StatusOK, codeOpenSuccessResponse{
		OK:            true,
		ResolvedPath:  absPath,
		LineSupported: lineSupported,
	})
}

func (s *Server) deriveCodeOpenRoots(ctx context.Context, server, windowID string) (roots []string, folderFallback string) {
	tmuxCtx, cancel := context.WithTimeout(ctx, codeOpenTmuxTimeout)
	defer cancel()

	var activeCwd, codeRoot, worktreePath string
	if s.tmux != nil {
		if session, err := s.tmux.ResolveWindowSession(tmuxCtx, server, windowID); err == nil && session != "" {
			if windows, err := s.tmux.ListWindows(tmuxCtx, session, server); err == nil {
				for _, win := range windows {
					if win.WindowID == windowID {
						activeCwd = windowCwd(win)
						codeRoot = win.CodeRoot
						worktreePath = win.WorktreePath
						break
					}
				}
			}
		}
	}
	if codeRoot == "" {
		if opt, err := getWindowOptionFn(tmuxCtx, windowID, server, tmux.CodeRootOption); err == nil {
			codeRoot = opt
		}
	}

	var gitRoot string
	if activeCwd != "" {
		gitRoot = config.FindGitRoot(activeCwd)
	}
	if gitRoot == "" && worktreePath != "" {
		gitRoot = config.FindGitRoot(worktreePath)
	}

	for _, candidate := range []string{activeCwd, codeRoot, gitRoot} {
		if candidate == "" {
			continue
		}
		cleaned := filepath.Clean(candidate)
		if !containsString(roots, cleaned) {
			roots = append(roots, cleaned)
		}
	}

	switch {
	case codeRoot != "":
		folderFallback = filepath.Clean(codeRoot)
	case gitRoot != "":
		folderFallback = filepath.Clean(gitRoot)
	case activeCwd != "":
		folderFallback = filepath.Clean(activeCwd)
	}
	return roots, folderFallback
}

func containsString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func resolveCodeOpenPath(
	rawPath string,
	roots []string,
	statFn func(string) (os.FileInfo, error),
	expandTildeFn func(string) (string, string),
) (absPath string, status int, code string, errMsg string) {
	pathToResolve := rawPath
	if rawPath == "~" || strings.HasPrefix(rawPath, "~/") {
		expanded, expandErr := expandTildeFn(rawPath)
		if expandErr != "" {
			return "", http.StatusNotFound, "not_found", "File not found: " + rawPath
		}
		pathToResolve = expanded
	}

	if filepath.IsAbs(pathToResolve) {
		cleaned := filepath.Clean(pathToResolve)
		info, err := statFn(cleaned)
		if err != nil {
			return "", http.StatusNotFound, "not_found", "File not found: " + rawPath
		}
		if info.IsDir() {
			return cleaned, http.StatusUnprocessableEntity, "is_directory", "Path is a directory: " + rawPath
		}
		return cleaned, http.StatusOK, "", ""
	}

	if resolved, status, code, msg, matched := probeRelativePath(rawPath, pathToResolve, roots, statFn); matched {
		return resolved, status, code, msg
	}
	if strings.HasPrefix(pathToResolve, "a/") || strings.HasPrefix(pathToResolve, "b/") {
		if stripped := pathToResolve[2:]; stripped != "" {
			if resolved, status, code, msg, matched := probeRelativePath(rawPath, stripped, roots, statFn); matched {
				return resolved, status, code, msg
			}
		}
	}

	return "", http.StatusNotFound, "not_found", "File not found: " + rawPath
}

func probeRelativePath(
	rawPath string,
	relPath string,
	roots []string,
	statFn func(string) (os.FileInfo, error),
) (resolved string, status int, code string, errMsg string, matched bool) {
	for _, base := range roots {
		candidate := filepath.Clean(filepath.Join(base, relPath))
		info, err := statFn(candidate)
		if err != nil {
			continue
		}
		if info.IsDir() {
			return candidate, http.StatusUnprocessableEntity, "is_directory", "Path is a directory: " + rawPath, true
		}
		return candidate, http.StatusOK, "", "", true
	}
	return "", 0, "", "", false
}

func waitForLiveCodeOpenHost(
	ctx context.Context,
	hostsDir string,
	server string,
	windowID string,
	folderFallback string,
	wait time.Duration,
) (*codebridge.HostRecord, error) {
	host, err := findLiveCodeOpenHost(ctx, hostsDir, server, windowID, folderFallback)
	if err != nil || host != nil || wait <= 0 {
		return host, err
	}

	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	ticker := time.NewTicker(codeOpenPollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil, nil
		case <-deadline.C:
			return nil, nil
		case <-ticker.C:
			host, err := findLiveCodeOpenHost(ctx, hostsDir, server, windowID, folderFallback)
			if err != nil || host != nil {
				return host, err
			}
		}
	}
}

func findLiveCodeOpenHost(
	ctx context.Context,
	hostsDir string,
	server string,
	windowID string,
	folderFallback string,
) (*codebridge.HostRecord, error) {
	records, err := codebridge.ReadRecords(hostsDir)
	if err != nil {
		return nil, err
	}

	var tabMatches []codebridge.HostRecord
	var tabless []codebridge.HostRecord
	for _, rec := range records {
		if !codeOpenPIDAliveFn(rec.PID) {
			continue
		}
		if rec.Tab == windowID && rec.Server == server {
			tabMatches = append(tabMatches, rec)
		} else if rec.Tab == "" {
			tabless = append(tabless, rec)
		}
	}

	// Prefer the newest/first responsive host matching (server, windowId).
	for i := len(tabMatches) - 1; i >= 0; i-- {
		if pingCodeOpenHost(ctx, tabMatches[i].Sock) {
			rec := tabMatches[i]
			return &rec, nil
		}
	}

	if folderFallback == "" || len(tabless) == 0 {
		return nil, nil
	}

	var liveTabless []codebridge.HostRecord
	for _, rec := range tabless {
		if pingCodeOpenHost(ctx, rec.Sock) {
			liveTabless = append(liveTabless, rec)
		}
	}
	if len(liveTabless) == 0 {
		return nil, nil
	}
	chosen, fallback, err := codebridge.Resolve(ctx, liveTabless, codebridge.Selector{Folder: folderFallback})
	if err != nil || fallback {
		return nil, nil
	}
	return &chosen, nil
}

func pingCodeOpenHost(ctx context.Context, sock string) bool {
	pingCtx, cancel := context.WithTimeout(ctx, codeOpenPingTimeout)
	defer cancel()
	_, err := codeBridgePingFn(pingCtx, sock)
	return err == nil
}

func callCodeOpenBridge(ctx context.Context, sock, absPath string, line, col int) (bool, error) {
	argBytes, err := json.Marshal(openFileBridgeArg{
		Path: absPath,
		Line: line,
		Col:  col,
	})
	if err != nil {
		return false, err
	}

	callCtx, cancel := context.WithTimeout(ctx, codeOpenBridgeTimeout)
	defer cancel()
	resp, err := codeBridgeCallFn(callCtx, sock, codebridge.Request{
		ID:        "code-open",
		Command:   "rk.openFile",
		Args:      []json.RawMessage{argBytes},
		TimeoutMs: int64(codeOpenBridgeTimeout / time.Millisecond),
	})
	if err != nil {
		return false, err
	}
	if resp.OK {
		return true, nil
	}
	if resp.Error == nil {
		return false, fmt.Errorf("code bridge command rk.openFile failed")
	}
	if resp.Error.Kind != codebridge.ErrKindUnknownCommand {
		return false, fmt.Errorf("code bridge %s: %s", resp.Error.Kind, resp.Error.Message)
	}

	// Backward compatibility for older installed rk-code-bridge VSIX builds
	// that do not yet register `rk.openFile`.
	uriArg, err := json.Marshal(map[string]string{
		"$uri": (&url.URL{Scheme: "file", Path: filepath.ToSlash(absPath)}).String(),
	})
	if err != nil {
		return false, err
	}
	optsArg, err := json.Marshal(map[string]bool{"preview": false})
	if err != nil {
		return false, err
	}

	fbCtx, fbCancel := context.WithTimeout(ctx, codeOpenBridgeTimeout)
	defer fbCancel()
	fbResp, err := codeBridgeCallFn(fbCtx, sock, codebridge.Request{
		ID:        "code-open-fallback",
		Command:   "vscode.open",
		Args:      []json.RawMessage{uriArg, optsArg},
		TimeoutMs: int64(codeOpenBridgeTimeout / time.Millisecond),
	})
	if err != nil {
		return false, err
	}
	if !fbResp.OK {
		if fbResp.Error != nil {
			return false, fmt.Errorf("code bridge %s: %s", fbResp.Error.Kind, fbResp.Error.Message)
		}
		return false, fmt.Errorf("code bridge command vscode.open failed")
	}
	return false, nil
}
