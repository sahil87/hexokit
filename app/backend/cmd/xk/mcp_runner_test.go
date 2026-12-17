package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"hexokit/internal/gigfacts"
	"hexokit/internal/gigfacts/gigfactstest"
	"hexokit/internal/hosts"
	"hexokit/internal/inject"
	"hexokit/internal/mcp"
	"hexokit/internal/tmux"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func connectInProcessMCP(t *testing.T) *mcpsdk.ClientSession {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	s, err := mcp.New(mcp.Config{
		Root:         newRootCmd(),
		Runner:       inProcessMCPRunner{},
		Version:      "v-test",
		Instructions: "test instructions",
		Logger:       logger,
	})
	if err != nil {
		t.Fatalf("mcp.New: %v", err)
	}
	srv := httptest.NewServer(s.HTTPHandler(mcp.NewOriginPolicy(nil), logger))
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "concurrent-test"}, nil)
	cs, err := client.Connect(ctx, &mcpsdk.StreamableClientTransport{Endpoint: srv.URL}, nil)
	if err != nil {
		t.Fatalf("client Connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// TestMCPConcurrentInProcess exercises 24 concurrent MCP tool calls across
// mixed read and write verbs with distinct flags, arguments, and stdin
// payloads under -race, verifying zero races, zero flag bleeding, zero
// stdout/stderr cross-talk, and unique per-call paste buffer names.
func TestMCPConcurrentInProcess(t *testing.T) {
	facts, err := gigfacts.Parse(gigfactstest.ClisFullT(t))
	if err != nil {
		t.Fatal(err)
	}
	origGigLoad := gigFactsLoadFn
	gigFactsLoadFn = func(context.Context) (gigfacts.Facts, error) { return facts, nil }
	t.Cleanup(func() { gigFactsLoadFn = origGigLoad })

	cronRoot := t.TempDir()
	origCronDir := cronDirFn
	cronDirFn = func() (string, error) { return cronRoot, nil }
	t.Cleanup(func() { cronDirFn = origCronDir })

	origSessionsFacts, origSessionsAlive := muxSessionsFactsFn, muxSessionsAliveFn
	origCapturePane, origCaptureFacts := muxCapturePaneFn, muxCaptureFactsFn
	origSendFacts, origSendClear, origSendEngine := muxSendFactsFn, muxSendClearModeFn, muxSendEngineSendFn
	t.Cleanup(func() {
		muxSessionsFactsFn, muxSessionsAliveFn = origSessionsFacts, origSessionsAlive
		muxCapturePaneFn, muxCaptureFactsFn = origCapturePane, origCaptureFacts
		muxSendFactsFn, muxSendClearModeFn, muxSendEngineSendFn = origSendFacts, origSendClear, origSendEngine
	})

	muxSessionsFactsFn = func(_ context.Context, server string) ([]tmux.SessionFacts, error) {
		return []tmux.SessionFacts{
			{Name: "work-" + server, Role: tmux.SessionRoleUser, Windows: 1},
			{Name: "_rk-ctl", Role: tmux.SessionRoleControl, Windows: 1},
		}, nil
	}
	muxSessionsAliveFn = func(context.Context, string) error { return nil }

	muxCapturePaneFn = func(_ context.Context, paneID string, lines int, server string) (string, error) {
		return fmt.Sprintf("capture:%s:%s:%d\n", server, paneID, lines), nil
	}
	muxCaptureFactsFn = func(_ context.Context, paneID, server string) (tmux.PaneFacts, error) {
		return tmux.PaneFacts{
			CWD:        "/tmp/" + server + "/" + paneID,
			AgentState: tmux.AgentStateIdle,
		}, nil
	}

	var sendMu sync.Mutex
	seenBuffers := make(map[string]bool)
	seenPayloads := make(map[string]string)

	muxSendFactsFn = func(context.Context, string, string) (tmux.PaneFacts, error) {
		return tmux.PaneFacts{AgentState: tmux.AgentStateIdle}, nil
	}
	muxSendClearModeFn = func(context.Context, string, string) error { return nil }
	muxSendEngineSendFn = func(_ context.Context, engine *inject.Engine, _ inject.Tmux, server, paneID, text string, opts inject.SendOpts) error {
		sendMu.Lock()
		defer sendMu.Unlock()
		buf := engine.Buffer()
		if seenBuffers[buf] {
			return fmt.Errorf("duplicate paste buffer name %q", buf)
		}
		seenBuffers[buf] = true
		seenPayloads[server+":"+paneID] = text
		return nil
	}

	cs := connectInProcessMCP(t)

	const workers = 24
	var wg sync.WaitGroup
	errs := make(chan error, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ctx := context.Background()
			switch i % 4 {
			case 0:
				srv := fmt.Sprintf("srv-%d", i)
				all := i%8 == 0
				res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
					Name:      "sessions",
					Arguments: map[string]any{"server": srv, "all": all},
				})
				if err != nil {
					errs <- fmt.Errorf("worker %d sessions: %w", i, err)
					return
				}
				if res.IsError {
					errs <- fmt.Errorf("worker %d sessions IsError: %v", i, res.Content)
					return
				}
				text := res.Content[0].(*mcpsdk.TextContent).Text
				var rows []tmux.SessionFacts
				if err := json.Unmarshal([]byte(text), &rows); err != nil {
					errs <- fmt.Errorf("worker %d sessions json: %w (%s)", i, err, text)
					return
				}
				wantCount := 1
				if all {
					wantCount = 2
				}
				if len(rows) != wantCount || rows[0].Name != "work-"+srv {
					errs <- fmt.Errorf("worker %d sessions got %+v, want %d rows for %s", i, rows, wantCount, srv)
				}

			case 1:
				srv := fmt.Sprintf("cap-%d", i)
				pane := fmt.Sprintf("%%%d", 10+i)
				lines := 10 + i
				res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
					Name:      "capture",
					Arguments: map[string]any{"server": srv, "target": pane, "lines": lines},
				})
				if err != nil {
					errs <- fmt.Errorf("worker %d capture: %w", i, err)
					return
				}
				if res.IsError {
					errs <- fmt.Errorf("worker %d capture IsError: %v", i, res.Content)
					return
				}
				text := res.Content[0].(*mcpsdk.TextContent).Text
				var doc muxCaptureJSON
				if err := json.Unmarshal([]byte(text), &doc); err != nil {
					errs <- fmt.Errorf("worker %d capture json: %w (%s)", i, err, text)
					return
				}
				wantContent := fmt.Sprintf("capture:%s:%s:%d\n", srv, pane, lines)
				if doc.Pane != pane || doc.Lines != lines || doc.Content != wantContent {
					errs <- fmt.Errorf("worker %d capture = %+v, want pane=%s lines=%d content=%q", i, doc, pane, lines, wantContent)
				}

			case 2:
				srv := fmt.Sprintf("snd-%d", i)
				pane := fmt.Sprintf("%%%d", 100+i)
				msg := fmt.Sprintf("payload-for-%d", i)
				res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
					Name:      "send",
					Arguments: map[string]any{"server": srv, "target": pane, "message": msg},
				})
				if err != nil {
					errs <- fmt.Errorf("worker %d send: %w", i, err)
					return
				}
				if res.IsError {
					errs <- fmt.Errorf("worker %d send IsError: %v", i, res.Content)
					return
				}
				text := res.Content[0].(*mcpsdk.TextContent).Text
				var rec sendReceipt
				if err := json.Unmarshal([]byte(text), &rec); err != nil {
					errs <- fmt.Errorf("worker %d send json: %w (%s)", i, err, text)
					return
				}
				if rec.Report != "delivered" || rec.Target != pane || rec.Server != srv || !rec.Enter {
					errs <- fmt.Errorf("worker %d send receipt = %+v", i, rec)
				}

			case 3:
				srv := fmt.Sprintf("crn-%d", i)
				prompt := fmt.Sprintf("check-%d", i)
				addRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
					Name: "cron_add",
					Arguments: map[string]any{
						"server": srv,
						"prompt": prompt,
						"every":  "5m",
						"role":   "operator",
					},
				})
				if err != nil || addRes.IsError {
					errs <- fmt.Errorf("worker %d cron_add: err=%v res=%v", i, err, addRes)
					return
				}
				listRes, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
					Name:      "cron_list",
					Arguments: map[string]any{"server": srv},
				})
				if err != nil || listRes.IsError {
					errs <- fmt.Errorf("worker %d cron_list: err=%v res=%v", i, err, listRes)
					return
				}
				text := listRes.Content[0].(*mcpsdk.TextContent).Text
				if !strings.Contains(text, prompt) {
					errs <- fmt.Errorf("worker %d cron_list = %s, missing %q", i, text, prompt)
				}
			}
		}(i)
	}

	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	sendMu.Lock()
	defer sendMu.Unlock()
	for i := 2; i < workers; i += 4 {
		key := fmt.Sprintf("snd-%d:%%%d", i, 100+i)
		want := fmt.Sprintf("payload-for-%d", i)
		if got := seenPayloads[key]; got != want {
			t.Errorf("send payload for %s = %q, want %q", key, got, want)
		}
	}
}

// TestMCPInProcessRunnerIsolation verifies that inProcessMCPRunner blocks
// --host pivots and cross-host targets with exit 2 and suppresses ambient
// $TMUX / $TMUX_PANE across all MCP-reachable readers.
func TestMCPInProcessRunnerIsolation(t *testing.T) {
	origMuxTMUX := muxOriginalTMUXFn
	origCronTMUX := cronOriginalTMUXFn
	origOwnTMUX := ownTabOriginalTMUXFn
	origOpTMUX := operatorOriginalTMUXFn
	origOriginTMUX := originOriginalTMUXFn
	origTmuxOrig := tmux.OriginalTMUX
	t.Cleanup(func() {
		muxOriginalTMUXFn = origMuxTMUX
		cronOriginalTMUXFn = origCronTMUX
		ownTabOriginalTMUXFn = origOwnTMUX
		operatorOriginalTMUXFn = origOpTMUX
		originOriginalTMUXFn = origOriginTMUX
		tmux.OriginalTMUX = origTmuxOrig
	})

	ambient := "/tmp/tmux-1000/ambient-srv,123,0"
	muxOriginalTMUXFn = func() string { return ambient }
	cronOriginalTMUXFn = func() string { return ambient }
	ownTabOriginalTMUXFn = func() string { return ambient }
	operatorOriginalTMUXFn = func() string { return ambient }
	originOriginalTMUXFn = func() string { return ambient }
	tmux.OriginalTMUX = ambient
	t.Setenv("TMUX_PANE", "%99")
	t.Setenv("RK_HOST", "")
	t.Setenv("RK_PORT", "")

	runner := inProcessMCPRunner{}

	t.Run("host flag refused with exit 2", func(t *testing.T) {
		out := runner.Run(context.Background(), []string{"status", "--host", "http://127.0.0.1:9999", "--json"}, "", 5*time.Second)
		if out.ExitCode != 2 {
			t.Fatalf("exit = %d, want 2 (stdout=%s stderr=%s)", out.ExitCode, out.Stdout, out.Stderr)
		}
		if !strings.Contains(string(out.Stdout)+string(out.Stderr), "--host is not available inside an MCP tool call") {
			t.Errorf("unexpected output: stdout=%s stderr=%s", out.Stdout, out.Stderr)
		}
	})

	t.Run("cross-host canonical target refused with exit 2", func(t *testing.T) {
		stubLocalSelfIdentity(t, "http://127.0.0.1:6123", hosts.HealthInfo{}, false, "self", "")
		out := runner.Run(context.Background(), []string{"mux", "capture", "http://other-host:6123/work/@1", "--json"}, "", 5*time.Second)
		if out.ExitCode != 2 {
			t.Fatalf("exit = %d, want 2 (stdout=%s stderr=%s)", out.ExitCode, out.Stdout, out.Stderr)
		}
		if !strings.Contains(string(out.Stdout)+string(out.Stderr), "cross-host tab targets are not available inside an MCP tool call") {
			t.Errorf("unexpected output: stdout=%s stderr=%s", out.Stdout, out.Stderr)
		}
	})

	t.Run("mux ignores ambient $TMUX and uses default", func(t *testing.T) {
		origFacts, origAlive := muxSessionsFactsFn, muxSessionsAliveFn
		t.Cleanup(func() { muxSessionsFactsFn, muxSessionsAliveFn = origFacts, origAlive })
		var gotServer string
		muxSessionsFactsFn = func(_ context.Context, server string) ([]tmux.SessionFacts, error) {
			gotServer = server
			return []tmux.SessionFacts{}, nil
		}
		muxSessionsAliveFn = func(context.Context, string) error { return nil }

		out := runner.Run(context.Background(), []string{"mux", "sessions", "--json"}, "", 5*time.Second)
		if out.ExitCode != 0 {
			t.Fatalf("exit = %d (stdout=%s stderr=%s)", out.ExitCode, out.Stdout, out.Stderr)
		}
		if gotServer != "default" {
			t.Errorf("server = %q, want \"default\" (ambient $TMUX %q leaked)", gotServer, ambient)
		}
	})

	t.Run("tab ignores ambient $TMUX_PANE", func(t *testing.T) {
		out := runner.Run(context.Background(), []string{"tab", "show", "--json"}, "", 5*time.Second)
		if out.ExitCode != 1 {
			t.Fatalf("exit = %d, want 1 (stdout=%s stderr=%s)", out.ExitCode, out.Stdout, out.Stderr)
		}
		if !strings.Contains(string(out.Stdout)+string(out.Stderr), "$TMUX_PANE is unset") {
			t.Errorf("output = stdout=%s stderr=%s, want $TMUX_PANE unset error", out.Stdout, out.Stderr)
		}
	})

	t.Run("cron add ignores ambient $TMUX_PANE", func(t *testing.T) {
		cronRoot := t.TempDir()
		origCronDir := cronDirFn
		cronDirFn = func() (string, error) { return cronRoot, nil }
		t.Cleanup(func() { cronDirFn = origCronDir })

		out := runner.Run(context.Background(), []string{"cron", "add", "hello", "--every", "5m", "--json"}, "", 5*time.Second)
		if out.ExitCode != 2 {
			t.Fatalf("exit = %d, want 2 (stdout=%s stderr=%s)", out.ExitCode, out.Stdout, out.Stderr)
		}
		if !strings.Contains(string(out.Stdout)+string(out.Stderr), "$TMUX_PANE is unset") {
			t.Errorf("output = stdout=%s stderr=%s, want $TMUX_PANE unset error", out.Stdout, out.Stderr)
		}
	})

	t.Run("operator ignores ambient $TMUX", func(t *testing.T) {
		facts, err := gigfacts.Parse(gigfactstest.ClisFullT(t))
		if err != nil {
			t.Fatal(err)
		}
		origGigLoad := gigFactsLoadFn
		gigFactsLoadFn = func(context.Context) (gigfacts.Facts, error) { return facts, nil }
		t.Cleanup(func() { gigFactsLoadFn = origGigLoad })

		out := runner.Run(context.Background(), []string{"operator", "--json"}, "", 5*time.Second)
		if out.ExitCode != 1 {
			t.Fatalf("exit = %d, want 1 (stdout=%s stderr=%s)", out.ExitCode, out.Stdout, out.Stderr)
		}
		if !strings.Contains(string(out.Stdout), `"code": "operational"`) || !strings.Contains(string(out.Stdout), "$TMUX unset") {
			t.Errorf("stdout = %s, want operational envelope naming $TMUX unset", out.Stdout)
		}
	})

	t.Run("resolveOrigin ignores ambient $TMUX under ToolChild", func(t *testing.T) {
		origOriginRun := originRunOutputFn
		originRunOutputFn = func(context.Context, []string) ([]byte, error) {
			t.Fatal("originRunOutputFn must not be called under mcp.WithToolChild")
			return nil, nil
		}
		t.Cleanup(func() { originRunOutputFn = origOriginRun })

		got := resolveOrigin(mcp.WithToolChild(context.Background()))
		if got != "http://127.0.0.1:6123" {
			t.Errorf("resolveOrigin = %q, want http://127.0.0.1:6123", got)
		}
	})
}

// TestMCPInProcessRunnerTimeoutAndPanic verifies deadline cancellation and
// panic containment inside inProcessMCPRunner.
func TestMCPInProcessRunnerTimeoutAndPanic(t *testing.T) {
	runner := inProcessMCPRunner{}

	t.Run("timeout sets TimedOut", func(t *testing.T) {
		origSessionsFacts := muxSessionsFactsFn
		t.Cleanup(func() { muxSessionsFactsFn = origSessionsFacts })
		muxSessionsFactsFn = func(ctx context.Context, _ string) ([]tmux.SessionFacts, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}

		start := time.Now()
		out := runner.Run(context.Background(), []string{"mux", "sessions", "--json"}, "", 80*time.Millisecond)
		if !out.TimedOut {
			t.Errorf("TimedOut = false, want true (exit=%d stdout=%s stderr=%s)", out.ExitCode, out.Stdout, out.Stderr)
		}
		if out.ExitCode == 0 {
			t.Errorf("ExitCode = 0, want non-zero on timeout")
		}
		if time.Since(start) > time.Second {
			t.Errorf("timeout took %s, want < 1s", time.Since(start))
		}
	})

	t.Run("panic contained with ExitCode 1", func(t *testing.T) {
		origSessionsFacts := muxSessionsFactsFn
		t.Cleanup(func() { muxSessionsFactsFn = origSessionsFacts })
		muxSessionsFactsFn = func(context.Context, string) ([]tmux.SessionFacts, error) {
			panic("boom inside verb")
		}

		out := runner.Run(context.Background(), []string{"mux", "sessions", "--json"}, "", 5*time.Second)
		if out.ExitCode != 1 {
			t.Errorf("ExitCode = %d, want 1", out.ExitCode)
		}
		if !strings.Contains(string(out.Stderr), "boom inside verb") {
			t.Errorf("stderr = %q, want panic diagnostic", out.Stderr)
		}
	})

	t.Run("riff exit code 2 preserved without os.Exit", func(t *testing.T) {
		out := runner.Run(context.Background(), []string{"riff", "--repo", "/nonexistent/rk-mcp-runner-test", "--json"}, "", 5*time.Second)
		if out.ExitCode != 2 {
			t.Errorf("ExitCode = %d, want 2 (stdout=%s stderr=%s)", out.ExitCode, out.Stdout, out.Stderr)
		}
	})

	t.Run("send with empty stdin never touches os.Stdin", func(t *testing.T) {
		origStdin := os.Stdin
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.WriteString("should-never-be-read")
		_ = w.Close()
		os.Stdin = r
		t.Cleanup(func() {
			os.Stdin = origStdin
			_ = r.Close()
		})

		out := runner.Run(context.Background(), []string{"mux", "send", "%5", "-", "--json"}, "", 5*time.Second)
		if out.ExitCode != 2 {
			t.Errorf("ExitCode = %d, want 2 (empty message rejected; stdout=%s stderr=%s)", out.ExitCode, out.Stdout, out.Stderr)
		}
	})
}

// Compile-time check that inProcessMCPRunner satisfies mcp.Runner and does not
// satisfy any unexpected errors.
var _ mcp.Runner = inProcessMCPRunner{}
var _ = errors.New
