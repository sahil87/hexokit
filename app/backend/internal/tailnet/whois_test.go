package tailnet

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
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
}
