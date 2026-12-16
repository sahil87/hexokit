package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"hexokit/internal/hop"
)

// HopOps defines the hop CLI seam used by /api/hop/* handlers.
type HopOps interface {
	List(ctx context.Context) (hop.ListResult, error)
	Scan(ctx context.Context, dir string, depth int) (hop.ScanResult, error)
	Add(ctx context.Context, dir, group string) (hop.ScanResult, error)
	Clone(ctx context.Context, name string) (hop.CloneResult, error)
}

func (s *Server) hopOps() HopOps {
	if s.hop != nil {
		return s.hop
	}
	return hop.NewClient()
}

// handleHopRepos serves GET /api/hop/repos.
// `missing` and `unconfigured` are normal 200 responses.
func (s *Server) handleHopRepos(w http.ResponseWriter, r *http.Request) {
	res, err := s.hopOps().List(r.Context())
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
// Body: {"dir"?: "~/code", "depth"?: 3}
func (s *Server) handleHopScan(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Dir   string `json:"dir"`
		Depth int    `json:"depth"`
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

	res, err := s.hopOps().Scan(r.Context(), body.Dir, body.Depth)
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
// Body: {"name": "<repo-name>"}
func (s *Server) handleHopClone(w http.ResponseWriter, r *http.Request) {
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

	res, err := s.hopOps().Clone(r.Context(), body.Name)
	if err != nil {
		writeHopError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func writeHopError(w http.ResponseWriter, err error) {
	if errors.Is(err, hop.ErrInvalidInput) || errors.Is(err, hop.ErrHopMissing) || errors.Is(err, hop.ErrRepoNotFound) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeError(w, http.StatusInternalServerError, err.Error())
}
