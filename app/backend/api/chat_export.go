package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"hexokit/internal/boundedfile"
	"hexokit/internal/gigfacts"
	"hexokit/internal/gigsettings"
	"hexokit/internal/sessions"
)

const (
	chatExportResolveTimeout  = 5 * time.Second
	chatExportMaxBodyBytes    = 4096
	chatExportArchiveMaxBytes = 128 << 20 // 128 MiB cap matching gig's archive bound
)

// ChatExportFormat is the closed set of formats supported by
// POST /api/windows/{windowId}/chat-export.
type ChatExportFormat string

const (
	ChatExportMarkdown ChatExportFormat = "md"
	ChatExportBundle   ChatExportFormat = "tar.gz"
)

// ParseChatExportFormat parses raw into a ChatExportFormat. Empty defaults to
// ChatExportMarkdown; any other unrecognized value returns an error.
func ParseChatExportFormat(raw string) (ChatExportFormat, error) {
	switch ChatExportFormat(raw) {
	case "":
		return ChatExportMarkdown, nil
	case ChatExportMarkdown, ChatExportBundle:
		return ChatExportFormat(raw), nil
	default:
		return "", fmt.Errorf("unknown chat export format %q — must be %q or %q", raw, ChatExportMarkdown, ChatExportBundle)
	}
}

func (s *Server) runChatExport(ctx context.Context, ref, outArchive string) (gigfacts.ChatExportResult, error) {
	if s.chatExportFn != nil {
		return s.chatExportFn(ctx, ref, outArchive)
	}
	return gigfacts.ChatExport(ctx, ref, outArchive)
}

func (s *Server) runChatExportRender(ctx context.Context, exportID string) (gigfacts.ChatExportRenderResult, error) {
	if s.chatExportRenderFn != nil {
		return s.chatExportRenderFn(ctx, exportID)
	}
	return gigfacts.ChatExportRender(ctx, exportID)
}

func decodeChatExportFormat(r *http.Request) (ChatExportFormat, error) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, chatExportMaxBodyBytes+1))
	if err != nil {
		return "", fmt.Errorf("invalid request body")
	}
	if len(raw) > chatExportMaxBodyBytes {
		return "", fmt.Errorf("request body too large")
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return ChatExportMarkdown, nil
	}
	var req struct {
		Format string `json:"format"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		return "", fmt.Errorf("Invalid JSON body")
	}
	return ParseChatExportFormat(req.Format)
}

func (s *Server) resolveChatExportIdentity(ctx context.Context, server, windowID string) (provider, ref string, found bool, err error) {
	sess, err := s.sessions.FetchSessions(ctx, server)
	if err != nil {
		return "", "", false, err
	}
	for si := range sess {
		for wi := range sess[si].Windows {
			w := &sess[si].Windows[wi]
			if w.WindowID != windowID {
				continue
			}
			provider, ref, _ = sessions.ResolveAgentPane(w.Panes)
			if provider == "" && ref == "" {
				provider, ref = w.AgentProvider, w.AgentSessionRef
			}
			return provider, ref, true, nil
		}
	}
	return "", "", false, nil
}

func writeChatExportError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, gigsettings.ErrNotInstalled):
		writeError(w, http.StatusServiceUnavailable, gigfacts.InstallHint("exporting an agent chat"))
	case errors.Is(err, gigfacts.ErrInvalidChat):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, gigfacts.ErrChatNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	default:
		writeError(w, http.StatusBadGateway, "chat export failed")
	}
}

// handleWindowChatExport serves POST /api/windows/{windowId}/chat-export:
// snapshots the window's agent conversation via gig and streams either rendered
// Markdown or a portable .tar.gz archive with X-Gig-Export-Id set.
func (s *Server) handleWindowChatExport(w http.ResponseWriter, r *http.Request) {
	windowID, ok := parseWindowID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid window ID")
		return
	}
	server := serverFromRequest(r)

	format, err := decodeChatExportFormat(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	resolveCtx, cancel := context.WithTimeout(r.Context(), chatExportResolveTimeout)
	provider, ref, found, err := s.resolveChatExportIdentity(resolveCtx, server, windowID)
	cancel()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "no such window")
		return
	}
	if provider == "" || ref == "" {
		writeError(w, http.StatusNotFound, "no agent session for this window")
		return
	}
	refStr := provider + ":" + ref
	if !gigfacts.ValidChatRef(refStr) {
		writeError(w, http.StatusNotFound, "malformed agent session ref for this window")
		return
	}

	snap := s.factsSnapshot()
	if snap.Err != nil {
		if errors.Is(snap.Err, gigsettings.ErrNotInstalled) {
			writeError(w, http.StatusServiceUnavailable, gigfacts.InstallHint("exporting an agent chat"))
			return
		}
		writeError(w, http.StatusInternalServerError, "agent facts unavailable")
		return
	}
	if !snap.Facts.CanExport(provider) {
		writeError(w, http.StatusNotFound, fmt.Sprintf("cannot export a %q chat — %s cannot export chats", provider, provider))
		return
	}

	//exhaustive:enforce
	switch format {
	case ChatExportMarkdown:
		res, err := s.runChatExport(r.Context(), refStr, "")
		if err != nil {
			writeChatExportError(w, err)
			return
		}
		rendered, err := s.runChatExportRender(r.Context(), res.ID)
		if err != nil {
			writeChatExportError(w, err)
			return
		}
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Header().Set("X-Gig-Export-Id", res.ID)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(rendered.Markdown))
	case ChatExportBundle:
		tmpDir, err := os.MkdirTemp("", "hexokit-chat-export-*")
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to prepare export workspace")
			return
		}
		defer os.RemoveAll(tmpDir)

		outPath := filepath.Join(tmpDir, "chat-export.tar.gz")
		res, err := s.runChatExport(r.Context(), refStr, outPath)
		if err != nil {
			writeChatExportError(w, err)
			return
		}
		data, err := boundedfile.Read(outPath, chatExportArchiveMaxBytes)
		if err != nil {
			writeError(w, http.StatusBadGateway, "failed to read exported chat archive")
			return
		}
		w.Header().Set("Content-Type", "application/gzip")
		w.Header().Set("X-Gig-Export-Id", res.ID)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	}
}
