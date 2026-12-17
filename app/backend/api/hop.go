package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"

	"hexokit/internal/hop"
	"hexokit/internal/settings"
	"hexokit/internal/validate"
)

// HopOps defines the hop CLI seam used by /api/hop/* handlers.
type HopOps interface {
	List(ctx context.Context) (hop.ListResult, error)
	ListWithOptions(ctx context.Context, opts hop.ListOptions) (hop.ListResult, error)
	ScanWithOptions(ctx context.Context, opts hop.ScanOptions) (hop.ScanResult, error)
	Add(ctx context.Context, dir, group string) (hop.ScanResult, error)
	Clone(ctx context.Context, name string) (hop.CloneResult, error)
	CloneURL(ctx context.Context, rawURL, group, overrideName string) (hop.CloneResult, error)
	Remove(ctx context.Context, name string) (hop.ListResult, error)
	FindBinary() (string, error)
}

func (s *Server) hopOps() HopOps {
	if s.hop != nil {
		return s.hop
	}
	return hop.NewClient()
}

// handleHopRepos serves GET /api/hop/repos[?trees=1].
// `missing` and `unconfigured` are normal 200 responses.
func (s *Server) handleHopRepos(w http.ResponseWriter, r *http.Request) {
	treesParam := strings.TrimSpace(r.URL.Query().Get("trees"))
	trees := treesParam == "1" || strings.EqualFold(treesParam, "true")

	var (
		res hop.ListResult
		err error
	)
	if trees {
		res, err = s.hopOps().ListWithOptions(r.Context(), hop.ListOptions{Trees: true})
	} else {
		res, err = s.hopOps().List(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if res.Repos == nil {
		res.Repos = []hop.Repo{}
	}
	writeJSON(w, http.StatusOK, res)
}

// handleHopScan serves POST /api/hop/scan.
// Body: {"dir"?: "~/code", "depth"?: 3, "group"?: "<group>", "dryRun"?: false}
func (s *Server) handleHopScan(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Dir    string `json:"dir"`
		Depth  int    `json:"depth"`
		Group  string `json:"group"`
		DryRun bool   `json:"dryRun"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	if strings.TrimSpace(body.Dir) == "" {
		body.Dir = "~/code"
	}
	if body.Depth < 0 || body.Depth > 5 {
		writeError(w, http.StatusBadRequest, "depth must be between 1 and 5")
		return
	}
	body.Group = strings.TrimSpace(body.Group)
	if body.Group != "" {
		if err := hop.ValidateGroupName(body.Group); err != nil {
			writeHopError(w, err)
			return
		}
	}

	res, err := s.hopOps().ScanWithOptions(r.Context(), hop.ScanOptions{
		Dir:    body.Dir,
		Depth:  body.Depth,
		Group:  body.Group,
		DryRun: body.DryRun,
	})
	if err != nil {
		writeHopError(w, err)
		return
	}
	if res.Repos == nil {
		res.Repos = []hop.Repo{}
	}
	writeJSON(w, http.StatusOK, res)
}

// handleHopAdd serves POST /api/hop/add.
// Body: {"dir": "<path>", "group"?: "<group>"}
func (s *Server) handleHopAdd(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Dir   string `json:"dir"`
		Group string `json:"group"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	if strings.TrimSpace(body.Dir) == "" {
		writeError(w, http.StatusBadRequest, "dir is required")
		return
	}

	res, err := s.hopOps().Add(r.Context(), body.Dir, body.Group)
	if err != nil {
		writeHopError(w, err)
		return
	}
	if res.Repos == nil {
		res.Repos = []hop.Repo{}
	}
	writeJSON(w, http.StatusOK, res)
}

// handleHopClone serves POST /api/hop/clone.
// Body: {"name": "<repo-name>"} OR {"url": "<git-url>", "group"?: "<group>", "overrideName"?: "<name>"}
func (s *Server) handleHopClone(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name         string `json:"name"`
		URL          string `json:"url"`
		Group        string `json:"group"`
		OverrideName string `json:"overrideName"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON body")
		return
	}

	hasName := strings.TrimSpace(body.Name) != ""
	hasURL := strings.TrimSpace(body.URL) != ""
	if hasName && hasURL {
		writeError(w, http.StatusBadRequest, "name and url are mutually exclusive")
		return
	}
	if !hasName && !hasURL {
		writeError(w, http.StatusBadRequest, "name or url is required")
		return
	}

	var (
		res hop.CloneResult
		err error
	)
	if hasURL {
		rawURL := strings.TrimSpace(body.URL)
		group := strings.TrimSpace(body.Group)
		overrideName := strings.TrimSpace(body.OverrideName)
		if err := hop.ValidateCloneURL(rawURL); err != nil {
			writeHopError(w, err)
			return
		}
		if group != "" {
			if err := hop.ValidateGroupName(group); err != nil {
				writeHopError(w, err)
				return
			}
		}
		if overrideName != "" {
			if err := hop.ValidateOverrideName(overrideName); err != nil {
				writeHopError(w, err)
				return
			}
		}
		res, err = s.hopOps().CloneURL(r.Context(), rawURL, group, overrideName)
	} else {
		res, err = s.hopOps().Clone(r.Context(), body.Name)
	}
	if err != nil {
		writeHopError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleHopRm serves POST /api/hop/rm.
// Body: {"name": "<repo-name>"}
func (s *Server) handleHopRm(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON body")
		return
	}
	if strings.TrimSpace(body.Name) == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}

	res, err := s.hopOps().Remove(r.Context(), body.Name)
	if err != nil {
		writeHopError(w, err)
		return
	}
	if res.Repos == nil {
		res.Repos = []hop.Repo{}
	}
	writeJSON(w, http.StatusOK, res)
}

// CloneBootMode is the closed set of workspace boot modes accepted by
// POST /api/hop/clone-workspace.
type CloneBootMode string

const (
	CloneBootModeShell CloneBootMode = "shell"
	CloneBootModeAgent CloneBootMode = "agent"
)

// ParseCloneBootMode parses a raw bootMode string into the closed
// CloneBootMode enum. Empty strings default to CloneBootModeShell.
func ParseCloneBootMode(raw string) (CloneBootMode, error) {
	switch strings.TrimSpace(raw) {
	case "", string(CloneBootModeShell):
		return CloneBootModeShell, nil
	case string(CloneBootModeAgent):
		return CloneBootModeAgent, nil
	default:
		return "", fmt.Errorf("bootMode must be shell or agent")
	}
}

// cloneWorkspaceShellScript runs `hop clone` visibly in a new workspace's
// initial pane with every dynamic input passed strictly via positional argv
// ($1..$7), never interpolated into a shell string (Constitution I).
// `trap : INT` keeps the outer shell alive on Ctrl+C while letting the
// foreground `hop` child keep default SIGINT handling; `trap - INT` restores
// default behavior before exec'ing the interactive shell.
const cloneWorkspaceShellScript = `
hop_bin="$1"
target="$2"
is_url="$3"
dest="$4"
hop_group="$5"
lookup_name="$6"
boot_mode="$7"

trap : INT
if [ "$is_url" = "1" ]; then
  if [ -n "$hop_group" ]; then
    "$hop_bin" clone "$target" --group "$hop_group" --no-cd
  else
    "$hop_bin" clone "$target" --no-cd
  fi
else
  "$hop_bin" clone "$target"
fi
rc=$?
trap - INT
if [ "$rc" -ne 0 ]; then
  printf '\nhop clone exited with status %s — interactive shell ready.\n' "$rc"
  exec "${SHELL:-/bin/sh}"
fi

if [ -z "$dest" ] && [ -n "$lookup_name" ]; then
  dest=$("$hop_bin" "$lookup_name" where 2>/dev/null || true)
fi
if [ -n "$dest" ] && [ -d "$dest" ]; then
  cd "$dest" || true
fi

if [ "$boot_mode" = "agent" ] && command -v gig >/dev/null 2>&1; then
  gig start session -- || true
fi
exec "${SHELL:-/bin/sh}"
`

// handleHopCloneWorkspace serves POST /api/hop/clone-workspace.
// Body: {"server": "<ws>", "name"?: "<repo>", "url"?: "<url>", "group"?: "<group>", "bootMode"?: "shell"|"agent"}
func (s *Server) handleHopCloneWorkspace(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Server   string `json:"server"`
		Name     string `json:"name"`
		URL      string `json:"url"`
		Group    string `json:"group"`
		BootMode string `json:"bootMode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON body")
		return
	}

	if errMsg := validate.ValidateServerName(body.Server); errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}
	if body.Server == daemonServerName {
		writeError(w, http.StatusBadRequest, daemonServerName+" is reserved and cannot be used as a workspace name")
		return
	}

	hasName := strings.TrimSpace(body.Name) != ""
	hasURL := strings.TrimSpace(body.URL) != ""
	if hasName && hasURL {
		writeError(w, http.StatusBadRequest, "name and url are mutually exclusive")
		return
	}
	if !hasName && !hasURL {
		writeError(w, http.StatusBadRequest, "name or url is required")
		return
	}

	bootMode, err := ParseCloneBootMode(body.BootMode)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	hopBin, err := s.hopOps().FindBinary()
	if err != nil {
		writeHopError(w, err)
		return
	}

	var (
		cloneTarget  string
		isURL        string
		destPath     string
		hopGroup     string
		lookupName   string
		sessionGroup string
	)

	if hasURL {
		rawURL := strings.TrimSpace(body.URL)
		if err := hop.ValidateCloneURL(rawURL); err != nil {
			writeHopError(w, err)
			return
		}
		hopGroup = strings.TrimSpace(body.Group)
		if hopGroup != "" {
			if err := hop.ValidateGroupName(hopGroup); err != nil {
				writeHopError(w, err)
				return
			}
		}
		cloneTarget = rawURL
		isURL = "1"
		lookupName = hop.DeriveRepoNameFromURL(rawURL)
		sessionGroup = validate.SessionNameFromPath(lookupName)
	} else {
		list, listErr := s.hopOps().List(r.Context())
		if listErr != nil {
			writeHopError(w, listErr)
			return
		}
		var matched *hop.Repo
		for i := range list.Repos {
			if list.Repos[i].Name == body.Name {
				matched = &list.Repos[i]
				break
			}
		}
		if matched == nil {
			writeHopError(w, fmt.Errorf("%w: %q", hop.ErrRepoNotFound, body.Name))
			return
		}
		cloneTarget = matched.Name
		isURL = "0"
		destPath = matched.Path
		lookupName = matched.Name
		if matched.Path != "" {
			sessionGroup = validate.SessionNameFromPath(matched.Path)
		} else {
			sessionGroup = validate.SessionNameFromPath(matched.Name)
		}
	}
	if sessionGroup == "" {
		sessionGroup = fallbackFirstGroup
	}

	live, err := s.tmux.ListServers(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if slices.Contains(live, body.Server) {
		writeError(w, http.StatusConflict, fmt.Sprintf("Workspace %q already exists", body.Server))
		return
	}

	homeDir, err := os.UserHomeDir()
	if err != nil || homeDir == "" {
		homeDir = "/"
	}

	cmdArgv := []string{
		"sh", "-c", cloneWorkspaceShellScript, "_",
		hopBin, cloneTarget, isURL, destPath, hopGroup, lookupName, string(bootMode),
	}
	windowID, err := s.tmux.CreateSessionWithCommandID(sessionGroup, homeDir, body.Server, cmdArgv)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	resp := map[string]any{"ok": true, "group": sessionGroup}
	if windowID != "" {
		resp["windowId"] = windowID
	}
	if color, err := settings.AssignDefaultServerColor(body.Server, live); err != nil {
		s.logger.Warn("hop clone-workspace: default color not assigned", "server", body.Server, "err", err)
	} else {
		resp["color"] = color
	}

	writeJSON(w, http.StatusCreated, resp)
}

func writeHopError(w http.ResponseWriter, err error) {
	if errors.Is(err, hop.ErrInvalidInput) || errors.Is(err, hop.ErrHopMissing) || errors.Is(err, hop.ErrRepoNotFound) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeError(w, http.StatusInternalServerError, err.Error())
}
