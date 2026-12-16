package tailnet

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestWhoIsMiddleware(t *testing.T) {
	discardLogger := slog.New(slog.NewTextHandler(io.Discard, nil))

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("allowed"))
	})

	t.Run("owner allowed by default", func(t *testing.T) {
		mw := WhoIsMiddleware(
			func(ctx context.Context, addr string) (*CallerIdentity, error) {
				return &CallerIdentity{UserID: 100, LoginName: "alice@example.com"}, nil
			},
			func() SelfIdentity { return SelfIdentity{UserID: 100, LoginName: "alice@example.com"} },
			func() bool { return false },
			discardLogger,
			okHandler,
		)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
		req.RemoteAddr = "100.64.0.2:12345"
		mw.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
	})

	t.Run("non-owner denied when allowMembers is false, then allowed when flipped true", func(t *testing.T) {
		var allow atomic.Bool
		mw := WhoIsMiddleware(
			func(ctx context.Context, addr string) (*CallerIdentity, error) {
				return &CallerIdentity{UserID: 200, LoginName: "bob@example.com"}, nil
			},
			func() SelfIdentity { return SelfIdentity{UserID: 100, LoginName: "alice@example.com"} },
			allow.Load,
			discardLogger,
			okHandler,
		)

		rec := httptest.NewRecorder()
		mw.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", rec.Code)
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode error body: %v", err)
		}
		if body["error"] != "forbidden: tailscale access restricted to node owner" {
			t.Errorf("error = %q", body["error"])
		}

		allow.Store(true)
		rec2 := httptest.NewRecorder()
		mw.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec2.Code != http.StatusOK {
			t.Fatalf("after allowMembers=true: status = %d, want 200", rec2.Code)
		}
	})

	t.Run("tagged self node admits any tailnet-identified caller", func(t *testing.T) {
		mw := WhoIsMiddleware(
			func(ctx context.Context, addr string) (*CallerIdentity, error) {
				return &CallerIdentity{UserID: 999, LoginName: "colleague@example.com"}, nil
			},
			func() SelfIdentity { return SelfIdentity{UserID: 0, Tagged: true} },
			func() bool { return false },
			discardLogger,
			okHandler,
		)
		rec := httptest.NewRecorder()
		mw.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
	})

	t.Run("tagged caller admitted when allowMembers is true", func(t *testing.T) {
		mw := WhoIsMiddleware(
			func(ctx context.Context, addr string) (*CallerIdentity, error) {
				return &CallerIdentity{Tagged: true, LoginName: "tagged-node"}, nil
			},
			func() SelfIdentity { return SelfIdentity{UserID: 100} },
			func() bool { return true },
			discardLogger,
			okHandler,
		)
		rec := httptest.NewRecorder()
		mw.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
	})

	t.Run("lookup error fails closed with 403", func(t *testing.T) {
		calledNext := false
		mw := WhoIsMiddleware(
			func(ctx context.Context, addr string) (*CallerIdentity, error) {
				return nil, errors.New("whois timeout")
			},
			func() SelfIdentity { return SelfIdentity{UserID: 100} },
			func() bool { return true },
			discardLogger,
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calledNext = true
			}),
		)
		rec := httptest.NewRecorder()
		mw.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", rec.Code)
		}
		if calledNext {
			t.Fatal("next handler was called on lookup failure")
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode error body: %v", err)
		}
		if body["error"] != "tailnet identity unavailable" {
			t.Errorf("error = %q", body["error"])
		}
	})

	t.Run("nil lookup or nil caller or zero identity fails closed", func(t *testing.T) {
		cases := []struct {
			name   string
			lookup WhoIsLookup
		}{
			{"nil lookup", nil},
			{"nil caller", func(context.Context, string) (*CallerIdentity, error) { return nil, nil }},
			{"zero caller", func(context.Context, string) (*CallerIdentity, error) { return &CallerIdentity{}, nil }},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				mw := WhoIsMiddleware(tc.lookup, func() SelfIdentity { return SelfIdentity{UserID: 100} }, func() bool { return true }, nil, okHandler)
				rec := httptest.NewRecorder()
				mw.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
				if rec.Code != http.StatusForbidden {
					t.Errorf("status = %d, want 403", rec.Code)
				}
			})
		}
	})

	t.Run("zero self UserID non-tagged fails closed", func(t *testing.T) {
		mw := WhoIsMiddleware(
			func(context.Context, string) (*CallerIdentity, error) {
				return &CallerIdentity{UserID: 100}, nil
			},
			func() SelfIdentity { return SelfIdentity{} },
			func() bool { return false },
			discardLogger,
			okHandler,
		)
		rec := httptest.NewRecorder()
		mw.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", rec.Code)
		}
	})

	t.Run("attaches CallerIdentity with ComputedName and NodeName to request context", func(t *testing.T) {
		var got *CallerIdentity
		var ok bool
		mw := WhoIsMiddleware(
			func(context.Context, string) (*CallerIdentity, error) {
				return &CallerIdentity{
					UserID:       100,
					LoginName:    "alice@example.com",
					ComputedName: "macbook-pro",
					NodeName:     "macbook-pro.bat-ordinal.ts.net",
				}, nil
			},
			func() SelfIdentity { return SelfIdentity{UserID: 100} },
			func() bool { return false },
			discardLogger,
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got, ok = CallerIdentityFromContext(r.Context())
				w.WriteHeader(http.StatusOK)
			}),
		)
		rec := httptest.NewRecorder()
		mw.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ws/terminals", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if !ok || got == nil {
			t.Fatal("CallerIdentityFromContext returned absent")
		}
		if got.ComputedName != "macbook-pro" || got.NodeName != "macbook-pro.bat-ordinal.ts.net" {
			t.Errorf("caller = %+v, want ComputedName=macbook-pro NodeName=macbook-pro.bat-ordinal.ts.net", got)
		}
	})

	t.Run("CallerIdentityFromContext returns false when absent", func(t *testing.T) {
		var nilCtx context.Context
		if id, ok := CallerIdentityFromContext(nilCtx); ok || id != nil {
			t.Errorf("nil ctx: got (%v, %v), want (nil, false)", id, ok)
		}
		if id, ok := CallerIdentityFromContext(context.Background()); ok || id != nil {
			t.Errorf("empty ctx: got (%v, %v), want (nil, false)", id, ok)
		}
	})

	t.Run("non-owner JSON response includes additive hint for untagged and tagged callers", func(t *testing.T) {
		t.Run("untagged caller", func(t *testing.T) {
			mw := WhoIsMiddleware(
				func(context.Context, string) (*CallerIdentity, error) {
					return &CallerIdentity{UserID: 200, LoginName: "bob@example.com"}, nil
				},
				func() SelfIdentity { return SelfIdentity{UserID: 100, LoginName: "alice@example.com"} },
				func() bool { return false },
				discardLogger,
				okHandler,
			)
			rec := httptest.NewRecorder()
			mw.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", rec.Code)
			}
			var body map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode JSON: %v", err)
			}
			if body["error"] != whoIsForbiddenErrMsg {
				t.Errorf("error = %q, want %q", body["error"], whoIsForbiddenErrMsg)
			}
			if !strings.Contains(body["hint"], allowMembersCommand) {
				t.Errorf("hint = %q, want %q", body["hint"], allowMembersCommand)
			}
		})

		t.Run("tagged caller", func(t *testing.T) {
			mw := WhoIsMiddleware(
				func(context.Context, string) (*CallerIdentity, error) {
					return &CallerIdentity{
						Tagged:       true,
						LoginName:    "tagged-devices",
						NodeName:     "devbox.bat-ordinal.ts.net",
						ComputedName: "devbox",
					}, nil
				},
				func() SelfIdentity { return SelfIdentity{UserID: 100, LoginName: "alice@example.com"} },
				func() bool { return false },
				discardLogger,
				okHandler,
			)
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/api/hosts/add", nil)
			req.Header.Set("Accept", "application/json")
			mw.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", rec.Code)
			}
			var body map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode JSON: %v", err)
			}
			if body["error"] != whoIsForbiddenErrMsg {
				t.Errorf("error = %q, want %q", body["error"], whoIsForbiddenErrMsg)
			}
			for _, want := range []string{"tagged Tailscale device", tailscaleAdminMachines, allowMembersCommand} {
				if !strings.Contains(body["hint"], want) {
					t.Errorf("hint = %q, want substring %q", body["hint"], want)
				}
			}
		})
	})

	t.Run("HTML 403 for browser navigations escapes caller/owner names and shows both fixes", func(t *testing.T) {
		t.Run("tagged caller with hostile names", func(t *testing.T) {
			mw := WhoIsMiddleware(
				func(context.Context, string) (*CallerIdentity, error) {
					return &CallerIdentity{
						Tagged:   true,
						NodeName: `<script>alert("x")</script>.ts.net`,
					}, nil
				},
				func() SelfIdentity {
					return SelfIdentity{UserID: 100, LoginName: `<b>alice@example.com</b>`}
				},
				func() bool { return false },
				discardLogger,
				okHandler,
			)
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
			mw.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", rec.Code)
			}
			if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
				t.Errorf("Content-Type = %q, want text/html; charset=utf-8", ct)
			}
			if nosniff := rec.Header().Get("X-Content-Type-Options"); nosniff != "nosniff" {
				t.Errorf("X-Content-Type-Options = %q, want nosniff", nosniff)
			}
			html := rec.Body.String()
			if strings.Contains(html, "<script>") || strings.Contains(html, "<b>alice@example.com</b>") {
				t.Fatalf("unescaped HTML rendered in body: %s", html)
			}
			for _, want := range []string{
				"Tailscale access restricted to node owner",
				"Connected from tagged device",
				"&lt;script&gt;alert(&#34;x&#34;)&lt;/script&gt;.ts.net",
				"&lt;b&gt;alice@example.com&lt;/b&gt;",
				tailscaleAdminMachines,
				allowMembersCommand,
				"Tailnet ACLs",
			} {
				if !strings.Contains(html, want) {
					t.Errorf("HTML body missing %q", want)
				}
			}
		})

		t.Run("untagged caller and empty identity fallbacks", func(t *testing.T) {
			mw := WhoIsMiddleware(
				func(context.Context, string) (*CallerIdentity, error) {
					return &CallerIdentity{UserID: 200}, nil
				},
				func() SelfIdentity { return SelfIdentity{UserID: 100} },
				func() bool { return false },
				discardLogger,
				okHandler,
			)
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/home/0", nil)
			req.Header.Set("Accept", "text/html")
			mw.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", rec.Code)
			}
			html := rec.Body.String()
			for _, want := range []string{"Connected as", "unknown account", "node owner", allowMembersCommand} {
				if !strings.Contains(html, want) {
					t.Errorf("HTML body missing %q", want)
				}
			}
		})
	})

	t.Run("API, MCP, WS paths and JSON-preferring Accept headers always receive JSON", func(t *testing.T) {
		mw := WhoIsMiddleware(
			func(context.Context, string) (*CallerIdentity, error) {
				return &CallerIdentity{UserID: 200, LoginName: "bob@example.com"}, nil
			},
			func() SelfIdentity { return SelfIdentity{UserID: 100, LoginName: "alice@example.com"} },
			func() bool { return false },
			discardLogger,
			okHandler,
		)
		cases := []struct {
			name   string
			path   string
			accept string
		}{
			{"api route with text/html", "/api/health", "text/html,application/xhtml+xml,*/*;q=0.8"},
			{"mcp route with text/html", "/mcp", "text/html"},
			{"ws route with text/html", "/ws/state", "text/html"},
			{"root with wildcard only", "/", "*/*"},
			{"root with empty Accept", "/", ""},
			{"root with q=0 html", "/", "text/html;q=0, */*;q=0.8"},
			{"root preferring json by q", "/", "application/json, text/html;q=0.5"},
			{"root preferring json by order", "/", "application/json, text/html"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				rec := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodGet, tc.path, nil)
				if tc.accept != "" {
					req.Header.Set("Accept", tc.accept)
				}
				mw.ServeHTTP(rec, req)
				if rec.Code != http.StatusForbidden {
					t.Fatalf("status = %d, want 403", rec.Code)
				}
				if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
					t.Errorf("Content-Type = %q, want application/json", ct)
				}
				var body map[string]string
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
					t.Fatalf("decode JSON: %v", err)
				}
				if body["error"] != whoIsForbiddenErrMsg {
					t.Errorf("error = %q, want %q", body["error"], whoIsForbiddenErrMsg)
				}
			})
		}
	})
}
