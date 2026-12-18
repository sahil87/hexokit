package tmuxmux

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"hexokit/internal/testutil"
	"hexokit/internal/tmux"
)

func testSocketName(role string) string {
	return fmt.Sprintf("rk-test-%s-%d-%d", role, os.Getpid(), time.Now().UnixNano())
}

func requireStreamMuxTmux(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not available — skipping live stream-mux test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if !tmux.ProbeFeatures(ctx).StreamMux {
		t.Skip("tmux binary does not advertise stream-mux — skipping live stream-mux test")
	}
}

func waitForStreamDataContains(t *testing.T, h *StreamHandle, needle string, timeout time.Duration) string {
	t.Helper()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	var buf bytes.Buffer
	for {
		select {
		case ev, ok := <-h.Events():
			if !ok {
				t.Fatalf("stream %d closed before observing %q (got %q)", h.ID(), needle, buf.String())
			}
			if ev.Closed != nil {
				t.Fatalf("stream %d received Closed(%d, %q) before observing %q (got %q)",
					h.ID(), ev.Closed.Code, ev.Closed.Reason, needle, buf.String())
			}
			if len(ev.Data) > 0 {
				buf.Write(ev.Data)
				h.AckBytes(uint32(len(ev.Data)))
				if bytes.Contains(buf.Bytes(), []byte(needle)) {
					return buf.String()
				}
			}
		case <-deadline.C:
			t.Fatalf("timed out waiting for %q on stream %d (got %q)", needle, h.ID(), buf.String())
		}
	}
}

func TestIntegration_StreamMux_LifecycleIsolateSwitchAndClients(t *testing.T) {
	requireStreamMuxTmux(t)

	server := testSocketName("mux-life")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Session "home" with win0 (active) and win1.
	if out, err := exec.CommandContext(ctx, tmux.Binary(), "-L", server,
		"new-session", "-d", "-s", "home", "-x", "80", "-y", "24", "-n", "win0",
		"sh", "-c", "printf 'HOME_WIN0\\n'; cat").CombinedOutput(); err != nil {
		t.Fatalf("new-session home: %v\n%s", err, out)
	}
	t.Cleanup(func() {
		_ = tmux.KillServer(server)
	})

	if out, err := exec.CommandContext(ctx, tmux.Binary(), "-L", server,
		"new-window", "-d", "-t", "home", "-n", "win1",
		"sh", "-c", "printf 'HOME_WIN1\\n'; sleep 30").CombinedOutput(); err != nil {
		t.Fatalf("new-window win1: %v\n%s", err, out)
	}
	if out, err := exec.CommandContext(ctx, tmux.Binary(), "-L", server,
		"new-session", "-d", "-s", "other", "-x", "80", "-y", "24", "-n", "win2",
		"sh", "-c", "printf 'OTHER_WIN2\\n'; sleep 30").CombinedOutput(); err != nil {
		t.Fatalf("new-session other: %v\n%s", err, out)
	}

	homeWins, err := tmux.ListWindows(ctx, "home", server)
	if err != nil || len(homeWins) < 2 {
		t.Fatalf("ListWindows(home) = (%+v, %v)", homeWins, err)
	}
	win0ID, win1ID := homeWins[0].WindowID, homeWins[1].WindowID

	otherWins, err := tmux.ListWindows(ctx, "other", server)
	if err != nil || len(otherWins) < 1 {
		t.Fatalf("ListWindows(other) = (%+v, %v)", otherWins, err)
	}
	win2ID := otherWins[0].WindowID

	p := NewPool()
	p.Enable()
	defer p.CloseAll()

	// 1. Open win0 via stream-mux.
	h0, err := p.Open(ctx, server, OpenReq{WindowID: win0ID, Cols: 100, Rows: 30})
	if err != nil {
		t.Fatalf("Open(win0): %v", err)
	}
	defer h0.Close()

	if !strings.HasPrefix(h0.ClientName(), "mux-") {
		t.Errorf("ClientName = %q, want mux-* prefix", h0.ClientName())
	}
	waitForStreamDataContains(t, h0, "HOME_WIN0", 5*time.Second)

	// 2. Write input and verify echo.
	if err := h0.Write([]byte("MUX_ECHO_OK\r")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	waitForStreamDataContains(t, h0, "MUX_ECHO_OK", 5*time.Second)

	// 3. Resize and verify tmux window size updates.
	if err := h0.Resize(120, 40); err != nil {
		t.Fatalf("Resize: %v", err)
	}
	testutil.WaitUntil(t, 3*time.Second, func() bool {
		qctx, qcancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer qcancel()
		out, err := exec.CommandContext(qctx, tmux.Binary(), "-L", server,
			"display-message", "-p", "-t", win0ID, "#{window_width}x#{window_height}").Output()
		return err == nil && strings.TrimSpace(string(out)) == "120x40"
	})

	// 4. Open win1 with Isolate:true — must not create _rk-iso-* or yank home's active window.
	h1, err := p.Open(ctx, server, OpenReq{WindowID: win1ID, Cols: 90, Rows: 28, Isolate: true})
	if err != nil {
		t.Fatalf("Open(win1, isolate): %v", err)
	}
	defer h1.Close()
	waitForStreamDataContains(t, h1, "HOME_WIN1", 5*time.Second)

	out, err := exec.CommandContext(ctx, tmux.Binary(), "-L", server,
		"list-sessions", "-F", "#{session_name}").CombinedOutput()
	if err != nil {
		t.Fatalf("list-sessions: %v", err)
	}
	if strings.Contains(string(out), tmux.IsoSessionPrefix) {
		t.Errorf("unexpected _rk-iso-* session created under stream-mux:\n%s", out)
	}
	activeID, err := tmux.ActiveWindowID(ctx, server, "home")
	if err != nil || activeID != win0ID {
		t.Errorf("home active window = %q (err=%v), want %q (isolate must not yank home)", activeID, err, win0ID)
	}

	// 5. Verify list-clients reports both virtual clients with distinct ClientInfo.Name sharing one PID.
	clients, err := tmux.ListClients(ctx, server)
	if err != nil {
		t.Fatalf("ListClients: %v", err)
	}
	found := map[string]int{}
	for _, c := range clients {
		found[c.Name] = c.PID
	}
	if found[h0.ClientName()] == 0 || found[h1.ClientName()] == 0 {
		t.Fatalf("ListClients missing virtual clients (%q, %q) in %+v", h0.ClientName(), h1.ClientName(), clients)
	}
	if found[h0.ClientName()] != found[h1.ClientName()] {
		t.Errorf("virtual clients have different PIDs (%d vs %d), expected shared mux_pid",
			found[h0.ClientName()], found[h1.ClientName()])
	}

	// Drain any pending pre-switch win0 redraw bytes emitted by Resize(120, 40).
	drainQuiet := time.NewTimer(100 * time.Millisecond)
	for draining := true; draining; {
		select {
		case ev, ok := <-h0.Events():
			if !ok {
				t.Fatal("h0 closed unexpectedly after resize")
			}
			if len(ev.Data) > 0 {
				h0.AckBytes(uint32(len(ev.Data)))
			}
			if !drainQuiet.Stop() {
				select {
				case <-drainQuiet.C:
				default:
				}
			}
			drainQuiet.Reset(100 * time.Millisecond)
		case <-drainQuiet.C:
			draining = false
		}
	}

	// 6. Cross-session OP_SWITCH on h0 -> win2 in "other" session.
	if err := h0.SwitchAsync(SwitchReq{WindowID: win2ID, Cols: 110, Rows: 32}); err != nil {
		t.Fatalf("SwitchAsync: %v", err)
	}
	// Expect Opened event strictly before OTHER_WIN2 data.
	sawOpened := false
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	var swBuf bytes.Buffer
	for {
		select {
		case ev, ok := <-h0.Events():
			if !ok {
				t.Fatal("h0 closed during switch")
			}
			if ev.Opened != nil {
				sawOpened = true
				if ev.Opened.Session != "other" || ev.Opened.WindowID != win2ID {
					t.Fatalf("switch Opened = %+v, want session=other window=%s", ev.Opened, win2ID)
				}
				continue
			}
			if len(ev.Data) > 0 {
				if !sawOpened {
					t.Fatalf("received switch data %q before OP_OPENED", ev.Data)
				}
				swBuf.Write(ev.Data)
				h0.AckBytes(uint32(len(ev.Data)))
				if bytes.Contains(swBuf.Bytes(), []byte("OTHER_WIN2")) {
					return
				}
			}
		case <-deadline.C:
			t.Fatalf("timed out waiting for post-switch OTHER_WIN2 (sawOpened=%v buf=%q)", sawOpened, swBuf.String())
		}
	}
}

func TestIntegration_StreamMux_CreditAntiHOL(t *testing.T) {
	requireStreamMuxTmux(t)

	server := testSocketName("mux-hol")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if out, err := exec.CommandContext(ctx, tmux.Binary(), "-L", server,
		"new-session", "-d", "-s", "work", "-x", "80", "-y", "24", "-n", "flood",
		"sh", "-c", "yes 'FLOOD_LINE_0123456789ABCDEF'").CombinedOutput(); err != nil {
		t.Fatalf("new-session flood: %v\n%s", err, out)
	}
	t.Cleanup(func() {
		_ = tmux.KillServer(server)
	})

	if out, err := exec.CommandContext(ctx, tmux.Binary(), "-L", server,
		"new-window", "-d", "-t", "work", "-n", "interactive",
		"sh", "-c", "cat").CombinedOutput(); err != nil {
		t.Fatalf("new-window interactive: %v\n%s", err, out)
	}

	wins, err := tmux.ListWindows(ctx, "work", server)
	if err != nil || len(wins) < 2 {
		t.Fatalf("ListWindows = (%+v, %v)", wins, err)
	}
	floodID, interID := wins[0].WindowID, wins[1].WindowID

	p := NewPool()
	p.Enable()
	defer p.CloseAll()

	// Open flood stream and intentionally withhold OP_CREDIT (no AckBytes).
	floodH, err := p.Open(ctx, server, OpenReq{WindowID: floodID, Cols: 80, Rows: 24})
	if err != nil {
		t.Fatalf("Open flood: %v", err)
	}
	defer floodH.Close()

	// Let initial 64 KiB credit fill without reading or acking.
	time.Sleep(150 * time.Millisecond)

	// Open interactive sibling stream on the same mux pipe and verify prompt echo.
	interH, err := p.Open(ctx, server, OpenReq{WindowID: interID, Cols: 80, Rows: 24, Isolate: true})
	if err != nil {
		t.Fatalf("Open interactive: %v", err)
	}
	defer interH.Close()

	if err := interH.Write([]byte("INTERACTIVE_OK\r")); err != nil {
		t.Fatalf("Write interactive: %v", err)
	}
	waitForStreamDataContains(t, interH, "INTERACTIVE_OK", 2*time.Second)

	// Draining floodH and calling AckBytes must resume output without blocking.
	var drained int
	drainDeadline := time.NewTimer(2 * time.Second)
	defer drainDeadline.Stop()
	for drained < int(DefaultInitialCredit) {
		select {
		case ev, ok := <-floodH.Events():
			if !ok {
				t.Fatal("flood stream closed unexpectedly")
			}
			if len(ev.Data) > 0 {
				drained += len(ev.Data)
				floodH.AckBytes(uint32(len(ev.Data)))
			}
		case <-drainDeadline.C:
			t.Fatalf("timed out draining flood stream (drained=%d)", drained)
		}
	}
}

func TestIntegration_StreamMux_KillServerEvictsCleanly(t *testing.T) {
	requireStreamMuxTmux(t)

	server := testSocketName("mux-kill")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if out, err := exec.CommandContext(ctx, tmux.Binary(), "-L", server,
		"new-session", "-d", "-s", "main", "-x", "80", "-y", "24",
		"sh", "-c", "sleep 30").CombinedOutput(); err != nil {
		t.Fatalf("new-session: %v\n%s", err, out)
	}
	t.Cleanup(func() {
		_ = tmux.KillServer(server)
	})

	wins, err := tmux.ListWindows(ctx, "main", server)
	if err != nil || len(wins) == 0 {
		t.Fatalf("ListWindows = (%+v, %v)", wins, err)
	}

	DefaultPool.Enable()
	t.Cleanup(DefaultPool.Disable)

	h, err := DefaultPool.Open(ctx, server, OpenReq{WindowID: wins[0].WindowID, Cols: 80, Rows: 24})
	if err != nil {
		t.Fatalf("DefaultPool.Open: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		done <- tmux.KillServer(server)
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("KillServer: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("KillServer hung with active stream-mux connection")
	}

	// Stream events channel must terminate cleanly after KillServer eviction.
	closedDeadline := time.NewTimer(2 * time.Second)
	defer closedDeadline.Stop()
	for {
		select {
		case _, ok := <-h.Events():
			if !ok {
				return
			}
		case <-closedDeadline.C:
			t.Fatal("stream handle Events() did not close after KillServer")
		}
	}
}
