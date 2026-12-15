package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hexokit/internal/gigfacts"
	"hexokit/internal/gigsettings"
	"hexokit/internal/sessions"
	"hexokit/internal/testutil"
	"hexokit/internal/tmux"
)

const testChatExportRef = "5d80479e-8f25-46cd-a0d4-e51435508a37"

func postChatExport(t *testing.T, router http.Handler, windowID, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(
		http.MethodPost,
		"/api/windows/"+strings.Replace(windowID, "@", "%40", 1)+"/chat-export?server=work",
		reader,
	)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestParseChatExportFormat(t *testing.T) {
	cases := map[string]ChatExportFormat{
		"":       ChatExportMarkdown,
		"md":     ChatExportMarkdown,
		"tar.gz": ChatExportBundle,
	}
	for raw, want := range cases {
		got, err := ParseChatExportFormat(raw)
		if err != nil || got != want {
			t.Errorf("ParseChatExportFormat(%q) = (%q, %v), want (%q, nil)", raw, got, err, want)
		}
	}
	for _, bad := range []string{"txt", "json", "zip", "MD"} {
		if _, err := ParseChatExportFormat(bad); err == nil {
			t.Errorf("ParseChatExportFormat(%q) succeeded, want error", bad)
		}
	}
}

func TestChatExportMarkdownSuccess(t *testing.T) {
	for _, body := range []string{"", `{"format":"md"}`} {
		sf := &mockSessionFetcher{result: forkSessions("dev", "@5", "claude", "claude", testChatExportRef, "/repo")}
		router, s := newChatTestRouter(t, sf, &mockTmuxOps{})
		var gotRef, gotOut string
		var gotRenderID string
		s.chatExportFn = func(_ context.Context, ref, outArchive string) (gigfacts.ChatExportResult, error) {
			gotRef = ref
			gotOut = outArchive
			return gigfacts.ChatExportResult{ID: "261215-k8m2p4"}, nil
		}
		s.chatExportRenderFn = func(_ context.Context, exportID string) (gigfacts.ChatExportRenderResult, error) {
			gotRenderID = exportID
			return gigfacts.ChatExportRenderResult{ID: exportID, Format: "md", Markdown: "# Export\n\nHi"}, nil
		}

		rec := postChatExport(t, router, "@5", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("body=%q status = %d, want 200; resp=%s", body, rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Content-Type"); got != "text/markdown; charset=utf-8" {
			t.Errorf("Content-Type = %q", got)
		}
		if got := rec.Header().Get("X-Gig-Export-Id"); got != "261215-k8m2p4" {
			t.Errorf("X-Gig-Export-Id = %q", got)
		}
		if rec.Body.String() != "# Export\n\nHi" {
			t.Errorf("Body = %q", rec.Body.String())
		}
		if gotRef != "claude:"+testChatExportRef || gotOut != "" || gotRenderID != "261215-k8m2p4" {
			t.Errorf("calls = (%q, %q, %q)", gotRef, gotOut, gotRenderID)
		}
	}
}

func TestChatExportBundleSuccessAndTempCleanup(t *testing.T) {
	sf := &mockSessionFetcher{result: forkSessions("dev", "@5", "claude", "claude", testChatExportRef, "/repo")}
	router, s := newChatTestRouter(t, sf, &mockTmuxOps{})
	var createdArchivePath string
	payload := []byte("\x1f\x8b\x08\x00bundle-bytes")
	s.chatExportFn = func(_ context.Context, ref, outArchive string) (gigfacts.ChatExportResult, error) {
		if ref != "claude:"+testChatExportRef {
			return gigfacts.ChatExportResult{}, fmt.Errorf("unexpected ref %q", ref)
		}
		if outArchive == "" {
			return gigfacts.ChatExportResult{}, fmt.Errorf("expected outArchive path")
		}
		createdArchivePath = outArchive
		if err := os.WriteFile(outArchive, payload, 0o600); err != nil {
			return gigfacts.ChatExportResult{}, err
		}
		return gigfacts.ChatExportResult{ID: "261215-b1c2d3", Archive: outArchive}, nil
	}

	rec := postChatExport(t, router, "@5", `{"format":"tar.gz"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "application/gzip" {
		t.Errorf("Content-Type = %q", got)
	}
	if got := rec.Header().Get("X-Gig-Export-Id"); got != "261215-b1c2d3" {
		t.Errorf("X-Gig-Export-Id = %q", got)
	}
	if rec.Body.String() != string(payload) {
		t.Errorf("Body = %q, want %q", rec.Body.String(), payload)
	}
	if _, err := os.Stat(filepath.Dir(createdArchivePath)); !os.IsNotExist(err) {
		t.Errorf("temp dir %q was not cleaned up: %v", filepath.Dir(createdArchivePath), err)
	}
}

func TestChatExportRealGigStubSubprocess(t *testing.T) {
	ref := "claude:" + testChatExportRef
	_, log := testutil.GigOnPath(t, testutil.GigStub{
		ChatExports: map[string]testutil.GigChatExport{
			ref: {
				ID:             "261215-sub123",
				ArchiveContent: "\x1f\x8b\x08\x00real-stub-tgz",
			},
		},
		ChatExportRenders: map[string]testutil.GigChatExportRender{
			"261215-sub123": {Markdown: "# Stubbed MD\n\nOK"},
		},
	})
	sf := &mockSessionFetcher{result: forkSessions("dev", "@5", "claude", "claude", testChatExportRef, "/repo")}
	router, _ := newChatTestRouter(t, sf, &mockTmuxOps{})

	recMD := postChatExport(t, router, "@5", `{"format":"md"}`)
	if recMD.Code != http.StatusOK || recMD.Header().Get("X-Gig-Export-Id") != "261215-sub123" || recMD.Body.String() != "# Stubbed MD\n\nOK" {
		t.Fatalf("md response = %d %q %q", recMD.Code, recMD.Header().Get("X-Gig-Export-Id"), recMD.Body.String())
	}

	recTGZ := postChatExport(t, router, "@5", `{"format":"tar.gz"}`)
	if recTGZ.Code != http.StatusOK || recTGZ.Header().Get("X-Gig-Export-Id") != "261215-sub123" || recTGZ.Body.String() != "\x1f\x8b\x08\x00real-stub-tgz" {
		t.Fatalf("tar.gz response = %d %q %q", recTGZ.Code, recTGZ.Header().Get("X-Gig-Export-Id"), recTGZ.Body.String())
	}

	calls := testutil.ReadGigCalls(t, log)
	if len(calls) != 3 {
		t.Fatalf("gig calls = %d, want 3 (export md + render + export tar.gz)", len(calls))
	}
}

func TestChatExportValidationAndErrorMapping(t *testing.T) {
	validSF := &mockSessionFetcher{result: forkSessions("dev", "@5", "claude", "claude", testChatExportRef, "/repo")}

	t.Run("invalid windowId", func(t *testing.T) {
		router, _ := newChatTestRouter(t, validSF, &mockTmuxOps{})
		rec := postChatExport(t, router, "bad", "")
		if rec.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want 400", rec.Code)
		}
	})

	t.Run("malformed JSON", func(t *testing.T) {
		router, _ := newChatTestRouter(t, validSF, &mockTmuxOps{})
		rec := postChatExport(t, router, "@5", "{not-json")
		if rec.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want 400", rec.Code)
		}
	})

	t.Run("unknown format", func(t *testing.T) {
		router, _ := newChatTestRouter(t, validSF, &mockTmuxOps{})
		rec := postChatExport(t, router, "@5", `{"format":"zip"}`)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want 400", rec.Code)
		}
	})

	t.Run("fetch sessions error", func(t *testing.T) {
		router, _ := newChatTestRouter(t, &mockSessionFetcher{err: errors.New("tmux down")}, &mockTmuxOps{})
		rec := postChatExport(t, router, "@5", "")
		if rec.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want 500", rec.Code)
		}
	})

	t.Run("window not found", func(t *testing.T) {
		router, _ := newChatTestRouter(t, validSF, &mockTmuxOps{})
		rec := postChatExport(t, router, "@99", "")
		if rec.Code != http.StatusNotFound {
			t.Errorf("status = %d, want 404", rec.Code)
		}
	})

	t.Run("no agent session", func(t *testing.T) {
		sf := &mockSessionFetcher{result: forkSessions("dev", "@5", "shell", "", "", "/repo")}
		router, _ := newChatTestRouter(t, sf, &mockTmuxOps{})
		rec := postChatExport(t, router, "@5", "")
		if rec.Code != http.StatusNotFound {
			t.Errorf("status = %d, want 404", rec.Code)
		}
	})

	t.Run("malformed agent session ref", func(t *testing.T) {
		sf := &mockSessionFetcher{result: []sessions.ProjectSession{{
			Name: "dev",
			Windows: []tmux.WindowInfo{{
				WindowID: "@5", AgentProvider: "claude", AgentSessionRef: "../escape",
				Panes: []tmux.PaneInfo{{PaneID: "%1", IsActive: true, AgentProvider: "claude", AgentSessionRef: "../escape"}},
			}},
		}}}
		router, _ := newChatTestRouter(t, sf, &mockTmuxOps{})
		rec := postChatExport(t, router, "@5", "")
		if rec.Code != http.StatusNotFound {
			t.Errorf("status = %d, want 404", rec.Code)
		}
	})

	t.Run("facts snapshot missing gig", func(t *testing.T) {
		router, s := NewTestRouterAndServer(nil, validSF, &mockTmuxOps{}, "host")
		s.SetGigFactsSnapshot(func() gigfacts.Snapshot {
			return gigfacts.Snapshot{Err: gigsettings.ErrNotInstalled}
		})
		rec := postChatExport(t, router, "@5", "")
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("status = %d, want 503", rec.Code)
		}
	})

	t.Run("facts snapshot load error", func(t *testing.T) {
		router, s := NewTestRouterAndServer(nil, validSF, &mockTmuxOps{}, "host")
		s.SetGigFactsSnapshot(func() gigfacts.Snapshot {
			return gigfacts.Snapshot{Err: errors.New("corrupt")}
		})
		rec := postChatExport(t, router, "@5", "")
		if rec.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want 500", rec.Code)
		}
	})

	t.Run("non-exportable CLI gemini", func(t *testing.T) {
		sf := &mockSessionFetcher{result: forkSessions("dev", "@5", "gemini", "gemini", testChatExportRef, "/repo")}
		router, _ := newChatTestRouter(t, sf, &mockTmuxOps{})
		rec := postChatExport(t, router, "@5", "")
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "gemini") {
			t.Errorf("status = %d body=%s, want 404 naming gemini", rec.Code, rec.Body.String())
		}
	})

	t.Run("gig error mappings", func(t *testing.T) {
		cases := []struct {
			name string
			err  error
			want int
		}{
			{"not installed", gigsettings.ErrNotInstalled, http.StatusServiceUnavailable},
			{"invalid chat", fmt.Errorf("%w: bad id", gigfacts.ErrInvalidChat), http.StatusBadRequest},
			{"not found", fmt.Errorf("%w: missing", gigfacts.ErrChatNotFound), http.StatusNotFound},
			{"other", errors.New("/secret/tmp/path boom"), http.StatusBadGateway},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				router, s := newChatTestRouter(t, validSF, &mockTmuxOps{})
				s.chatExportFn = func(context.Context, string, string) (gigfacts.ChatExportResult, error) {
					return gigfacts.ChatExportResult{}, tc.err
				}
				rec := postChatExport(t, router, "@5", "")
				if rec.Code != tc.want {
					t.Errorf("status = %d, want %d; body=%s", rec.Code, tc.want, rec.Body.String())
				}
				if tc.want == http.StatusBadGateway && strings.Contains(rec.Body.String(), "/secret/tmp/path") {
					t.Errorf("502 leaked internal path: %s", rec.Body.String())
				}
			})
		}
	})

	t.Run("render failure maps cleanly", func(t *testing.T) {
		router, s := newChatTestRouter(t, validSF, &mockTmuxOps{})
		s.chatExportFn = func(context.Context, string, string) (gigfacts.ChatExportResult, error) {
			return gigfacts.ChatExportResult{ID: "261215-k8m2p4"}, nil
		}
		s.chatExportRenderFn = func(context.Context, string) (gigfacts.ChatExportRenderResult, error) {
			return gigfacts.ChatExportRenderResult{}, fmt.Errorf("%w: gone", gigfacts.ErrChatNotFound)
		}
		rec := postChatExport(t, router, "@5", `{"format":"md"}`)
		if rec.Code != http.StatusNotFound {
			t.Errorf("status = %d, want 404", rec.Code)
		}
	})

	t.Run("missing archive file in bundle mode cleans temp dir and returns 502", func(t *testing.T) {
		router, s := newChatTestRouter(t, validSF, &mockTmuxOps{})
		var dir string
		s.chatExportFn = func(_ context.Context, _, outArchive string) (gigfacts.ChatExportResult, error) {
			dir = filepath.Dir(outArchive)
			return gigfacts.ChatExportResult{ID: "261215-k8m2p4"}, nil
		}
		rec := postChatExport(t, router, "@5", `{"format":"tar.gz"}`)
		if rec.Code != http.StatusBadGateway {
			t.Errorf("status = %d, want 502", rec.Code)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("temp dir %q not cleaned up on read error: %v", dir, err)
		}
	})
}
