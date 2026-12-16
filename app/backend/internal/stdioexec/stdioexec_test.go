package stdioexec

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if strings.HasPrefix(filepath.Base(os.Args[0]), "fake-") {
		runFakeTool()
		return
	}
	os.Exit(m.Run())
}

func runFakeTool() {
	exe := os.Args[0]
	modeBytes, _ := os.ReadFile(exe + ".mode")
	mode := strings.TrimSpace(string(modeBytes))
	if mode == "" {
		mode = "worker"
	}
	if probeLog := exe + ".probes"; len(os.Args) >= 3 && os.Args[1] == "serve" && os.Args[2] == "--stdio" {
		f, err := os.OpenFile(probeLog, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err == nil {
			_, _ = f.WriteString("probe\n")
			_ = f.Close()
		}
		switch mode {
		case "unsupported-exit":
			fmt.Fprintln(os.Stderr, "unknown command: serve")
			os.Exit(2)
		case "unsupported-garbage":
			fmt.Fprintln(os.Stdout, "this is not ndjson")
			os.Exit(0)
		case "unsupported-wrong-proto":
			fmt.Fprintln(os.Stdout, `{"protocol":99,"tool":"fake","version":"0.0.1"}`)
			os.Exit(0)
		case "unsupported-hang":
			time.Sleep(5 * time.Second)
			os.Exit(0)
		}

		// Worker mode: emit banner and serve NDJSON v1 requests.
		protoOut := os.Stdout
		reader := bufio.NewReaderSize(os.Stdin, readBufSize)
		_, _ = fmt.Fprintln(protoOut, `{"protocol":1,"tool":"fake","version":"1.0.0"}`)

		for {
			line, err := readBoundedLine(reader, maxLineBytes)
			if err != nil {
				if errors.Is(err, io.EOF) {
					os.Exit(0)
				}
				os.Exit(1)
			}
			var req wireRequest
			if err := json.Unmarshal(line, &req); err != nil {
				os.Exit(1)
			}
			if callLog := exe + ".calls"; callLog != "" {
				if f, err := os.OpenFile(callLog, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
					_, _ = f.WriteString(strings.Join(req.Args, " ") + "\n")
					_ = f.Close()
				}
			}

			resp := handleFakeWorkerRequest(req)
			if resp == nil {
				continue
			}
			out, err := json.Marshal(resp)
			if err != nil {
				os.Exit(1)
			}
			out = append(out, '\n')
			if _, err := protoOut.Write(out); err != nil {
				os.Exit(1)
			}
		}
	}

	// Cold execution path.
	args := os.Args[1:]
	if len(args) == 0 {
		os.Exit(0)
	}
	switch args[0] {
	case "pid":
		fmt.Printf("%d", os.Getpid())
	case "echo":
		_, _ = io.Copy(os.Stdout, os.Stdin)
	case "pwd":
		wd, _ := os.Getwd()
		fmt.Print(wd)
	case "env":
		key := args[1]
		if v, ok := os.LookupEnv(key); ok {
			fmt.Print(v)
		} else {
			fmt.Print("<unset>")
		}
	case "exit":
		code, _ := strconv.Atoi(args[1])
		msg := ""
		if len(args) > 2 {
			msg = args[2]
		}
		fmt.Fprint(os.Stdout, "out:"+msg)
		fmt.Fprint(os.Stderr, "err:"+msg)
		os.Exit(code)
	case "serve":
		fmt.Print("cold-serve")
	case "cold-check":
		fmt.Print("cold-ok")
	case "sleep":
		d, _ := time.ParseDuration(args[1])
		time.Sleep(d)
		fmt.Print("woke")
	default:
		fmt.Print(strings.Join(args, " "))
	}
}

func handleFakeWorkerRequest(req wireRequest) *wireResponse {
	if len(req.Args) == 0 {
		return &wireResponse{ID: req.ID, ExitCode: 0}
	}
	switch req.Args[0] {
	case "pid":
		return &wireResponse{ID: req.ID, Stdout: []byte(strconv.Itoa(os.Getpid()))}
	case "echo":
		return &wireResponse{ID: req.ID, Stdout: req.Stdin}
	case "pwd":
		return &wireResponse{ID: req.ID, Stdout: []byte(req.Dir)}
	case "env":
		key := req.Args[1]
		for _, u := range req.EnvUnset {
			if u == key {
				return &wireResponse{ID: req.ID, Stdout: []byte("<unset>")}
			}
		}
		if v, ok := os.LookupEnv(key); ok {
			return &wireResponse{ID: req.ID, Stdout: []byte(v)}
		}
		return &wireResponse{ID: req.ID, Stdout: []byte("<unset>")}
	case "timeout-ms":
		return &wireResponse{ID: req.ID, Stdout: []byte(strconv.Itoa(req.TimeoutMS))}
	case "large":
		n, _ := strconv.Atoi(req.Args[1])
		return &wireResponse{ID: req.ID, Stdout: bytes.Repeat([]byte("A"), n)}
	case "oversized":
		return &wireResponse{ID: req.ID, Stdout: bytes.Repeat([]byte("B"), maxLineBytes+1024)}
	case "bad-json":
		_, _ = fmt.Fprintln(os.Stdout, "{not-valid-json")
		return nil
	case "wrong-id":
		return &wireResponse{ID: req.ID + 999, Stdout: []byte("oops")}
	case "crash":
		os.Exit(42)
		return nil
	case "sleep":
		d, _ := time.ParseDuration(req.Args[1])
		time.Sleep(d)
		return &wireResponse{ID: req.ID, Stdout: []byte("woke")}
	case "exit":
		code, _ := strconv.Atoi(req.Args[1])
		msg := ""
		if len(req.Args) > 2 {
			msg = req.Args[2]
		}
		return &wireResponse{
			ID:       req.ID,
			ExitCode: code,
			Stdout:   []byte("out:" + msg),
			Stderr:   []byte("err:" + msg),
		}
	default:
		return &wireResponse{ID: req.ID, Stdout: []byte(strings.Join(req.Args, " "))}
	}
}

func installFakeBinary(tb testing.TB, dir, name, mode string) string {
	tb.Helper()
	if !strings.HasPrefix(name, "fake-") {
		tb.Fatalf("fake binary name %q must start with fake-", name)
	}
	self, err := os.Executable()
	if err != nil {
		tb.Fatalf("os.Executable: %v", err)
	}
	dst := filepath.Join(dir, name)
	writeBinaryCopy(tb, self, dst)
	setFakeMode(tb, dst, mode)
	return dst
}

func writeBinaryCopy(tb testing.TB, src, dst string) {
	tb.Helper()
	in, err := os.Open(src)
	if err != nil {
		tb.Fatalf("open self: %v", err)
	}
	defer in.Close()

	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		tb.Fatalf("create copy: %v", err)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		tb.Fatalf("copy binary: %v", err)
	}
	if err := out.Close(); err != nil {
		tb.Fatalf("close copy: %v", err)
	}
	if err := os.Rename(tmp, dst); err != nil {
		tb.Fatalf("rename copy: %v", err)
	}
}

func setFakeMode(tb testing.TB, binPath, mode string) {
	tb.Helper()
	if err := os.WriteFile(binPath+".mode", []byte(mode), 0o644); err != nil {
		tb.Fatalf("write mode: %v", err)
	}
}

func processAlive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}

func waitProcessDead(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("process %d still alive after timeout", pid)
}

func TestPool_HandshakeAndWarmPIDReuse(t *testing.T) {
	dir := t.TempDir()
	bin := "fake-worker"
	installFakeBinary(t, dir, bin, "worker")
	t.Setenv("PATH", dir)

	p := NewPool(Options{})
	t.Cleanup(func() { _ = p.Close() })

	var firstPID string
	for i := 0; i < 5; i++ {
		res, err := p.Run(context.Background(), Call{Binary: bin, Args: []string{"pid"}})
		if err != nil {
			t.Fatalf("Run #%d failed: %v", i, err)
		}
		pid := strings.TrimSpace(string(res.Stdout))
		if pid == "" || pid == strconv.Itoa(os.Getpid()) {
			t.Fatalf("unexpected worker pid %q", pid)
		}
		if i == 0 {
			firstPID = pid
		} else if pid != firstPID {
			t.Fatalf("call #%d spawned new pid %q, want reuse of %q", i, pid, firstPID)
		}
	}
}

func TestPool_PayloadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	workDir := t.TempDir()
	bin := "fake-roundtrip"
	installFakeBinary(t, dir, bin, "worker")
	t.Setenv("PATH", dir)
	t.Setenv("TMUX", "/tmp/tmux-1000/default,1,0")
	t.Setenv("TMUX_PANE", "%9")

	p := NewPool(Options{})
	t.Cleanup(func() { _ = p.Close() })

	// Binary stdin including NUL and newlines.
	binaryIn := []byte{0x00, 0x01, '\n', 'h', 'i', 0xff, '\r', '\n'}
	res, err := p.Run(context.Background(), Call{Binary: bin, Args: []string{"echo"}, Stdin: binaryIn})
	if err != nil {
		t.Fatalf("echo failed: %v", err)
	}
	if !bytes.Equal(res.Stdout, binaryIn) {
		t.Fatalf("echo got %x, want %x", res.Stdout, binaryIn)
	}

	// Dir transfer.
	res, err = p.Run(context.Background(), Call{Binary: bin, Args: []string{"pwd"}, Dir: workDir})
	if err != nil {
		t.Fatalf("pwd failed: %v", err)
	}
	if got := string(res.Stdout); got != workDir {
		t.Fatalf("pwd got %q, want %q", got, workDir)
	}

	// EnvUnset transfer.
	res, err = p.Run(context.Background(), Call{
		Binary:   bin,
		Args:     []string{"env", "TMUX"},
		EnvUnset: []string{"TMUX", "TMUX_PANE"},
	})
	if err != nil {
		t.Fatalf("env failed: %v", err)
	}
	if got := string(res.Stdout); got != "<unset>" {
		t.Fatalf("env TMUX got %q, want <unset>", got)
	}

	// TimeoutMS forwarded on request.
	res, err = p.Run(context.Background(), Call{Binary: bin, Args: []string{"timeout-ms"}, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("timeout-ms failed: %v", err)
	}
	if ms, convErr := strconv.Atoi(string(res.Stdout)); convErr != nil || ms <= 0 || ms > 2000 {
		t.Fatalf("timeout_ms = %q (err=%v), want 1..2000", res.Stdout, convErr)
	}

	// Large stdout (>256 KiB, exceeds bufio.Scanner's 64 KiB cap).
	const bigSize = 300 * 1024
	res, err = p.Run(context.Background(), Call{Binary: bin, Args: []string{"large", strconv.Itoa(bigSize)}})
	if err != nil {
		t.Fatalf("large failed: %v", err)
	}
	if len(res.Stdout) != bigSize {
		t.Fatalf("large stdout len = %d, want %d", len(res.Stdout), bigSize)
	}

	// Non-zero exit code returns both Result and *ExitError.
	res, err = p.Run(context.Background(), Call{Binary: bin, Args: []string{"exit", "7", "boom"}})
	var exitErr *ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("err = %v, want *ExitError", err)
	}
	if exitErr.ExitCode != 7 || res.ExitCode != 7 {
		t.Fatalf("exit codes = (%d, %d), want 7", exitErr.ExitCode, res.ExitCode)
	}
	if string(res.Stdout) != "out:boom" || string(res.Stderr) != "err:boom" {
		t.Fatalf("streams = (%q, %q), want (out:boom, err:boom)", res.Stdout, res.Stderr)
	}
}

func TestPool_ConcurrentBoundedWorkersRace(t *testing.T) {
	dir := t.TempDir()
	bin := "fake-conc"
	installFakeBinary(t, dir, bin, "worker")
	t.Setenv("PATH", dir)

	p := NewPool(Options{MaxWorkersPerBinary: 2})
	t.Cleanup(func() { _ = p.Close() })

	const calls = 10
	pids := make(chan string, calls)
	errs := make(chan error, calls)

	var wg sync.WaitGroup
	for i := 0; i < calls; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := p.Run(context.Background(), Call{Binary: bin, Args: []string{"sleep", "15ms"}}); err != nil {
				errs <- err
				return
			}
			res, err := p.Run(context.Background(), Call{Binary: bin, Args: []string{"pid"}})
			if err != nil {
				errs <- err
				return
			}
			pids <- string(res.Stdout)
		}()
	}
	wg.Wait()
	close(pids)
	close(errs)

	for err := range errs {
		t.Fatalf("concurrent Run error: %v", err)
	}
	seen := make(map[string]struct{})
	for pid := range pids {
		seen[pid] = struct{}{}
	}
	if len(seen) == 0 || len(seen) > 2 {
		t.Fatalf("distinct worker PIDs = %v, want 1..2 bounded by MaxWorkersPerBinary=2", seen)
	}
}

func TestPool_IdentityChangeAutoRespawn(t *testing.T) {
	dir := t.TempDir()
	bin := "fake-upgrade"
	binPath := installFakeBinary(t, dir, bin, "worker")
	t.Setenv("PATH", dir)

	p := NewPool(Options{})
	t.Cleanup(func() { _ = p.Close() })

	res1, err := p.Run(context.Background(), Call{Binary: bin, Args: []string{"pid"}})
	if err != nil {
		t.Fatalf("first call failed: %v", err)
	}
	pid1, _ := strconv.Atoi(string(res1.Stdout))

	// Bump mtime to simulate a binary upgrade on disk.
	newTime := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(binPath, newTime, newTime); err != nil {
		t.Fatalf("chtimes: %v", err)
	}

	res2, err := p.Run(context.Background(), Call{Binary: bin, Args: []string{"pid"}})
	if err != nil {
		t.Fatalf("post-upgrade call failed: %v", err)
	}
	pid2, _ := strconv.Atoi(string(res2.Stdout))
	if pid2 == pid1 {
		t.Fatalf("expected new worker pid after mtime bump, got same %d", pid2)
	}
	waitProcessDead(t, pid1)
}

func TestPool_InFlightIdentityChangeDiscardsOldWorker(t *testing.T) {
	dir := t.TempDir()
	bin := "fake-inflight-upgrade"
	binPath := installFakeBinary(t, dir, bin, "worker")
	t.Setenv("PATH", dir)

	p := NewPool(Options{MaxWorkersPerBinary: 1})
	t.Cleanup(func() { _ = p.Close() })

	res1, err := p.Run(context.Background(), Call{Binary: bin, Args: []string{"pid"}})
	if err != nil {
		t.Fatalf("warmup failed: %v", err)
	}
	pid1, _ := strconv.Atoi(string(res1.Stdout))

	// Hold the sole worker slot busy in-flight while changing the binary's mtime.
	inFlightErr := make(chan error, 1)
	go func() {
		_, err := p.Run(context.Background(), Call{Binary: bin, Args: []string{"sleep", "120ms"}})
		inFlightErr <- err
	}()
	time.Sleep(30 * time.Millisecond)

	newTime := time.Now().Add(4 * time.Second)
	if err := os.Chtimes(binPath, newTime, newTime); err != nil {
		t.Fatalf("chtimes: %v", err)
	}

	// Next call sees the new identity and spawns a fresh worker once slot frees.
	res2, err := p.Run(context.Background(), Call{Binary: bin, Args: []string{"pid"}})
	if err != nil {
		t.Fatalf("post-upgrade call failed: %v", err)
	}
	if err := <-inFlightErr; err != nil {
		t.Fatalf("in-flight call failed: %v", err)
	}
	pid2, _ := strconv.Atoi(string(res2.Stdout))
	if pid2 == pid1 {
		t.Fatalf("expected old in-flight worker %d to be discarded, got reused", pid1)
	}
	waitProcessDead(t, pid1)
}

func TestPool_WaitingSlotHonorsContextCancel(t *testing.T) {
	dir := t.TempDir()
	bin := "fake-slot-wait"
	installFakeBinary(t, dir, bin, "worker")
	t.Setenv("PATH", dir)

	p := NewPool(Options{MaxWorkersPerBinary: 1})
	t.Cleanup(func() { _ = p.Close() })

	// Warm up worker 1 so it occupies the only slot cleanly.
	if _, err := p.Run(context.Background(), Call{Binary: bin, Args: []string{"pid"}}); err != nil {
		t.Fatalf("warmup failed: %v", err)
	}

	busyDone := make(chan error, 1)
	go func() {
		_, err := p.Run(context.Background(), Call{Binary: bin, Args: []string{"sleep", "200ms"}})
		busyDone <- err
	}()
	time.Sleep(25 * time.Millisecond)

	_, waitErr := p.Run(context.Background(), Call{
		Binary:  bin,
		Args:    []string{"pid"},
		Timeout: 40 * time.Millisecond,
	})
	if !errors.Is(waitErr, context.DeadlineExceeded) {
		t.Fatalf("waiting caller err = %v, want context.DeadlineExceeded", waitErr)
	}
	if err := <-busyDone; err != nil {
		t.Fatalf("busy caller failed: %v", err)
	}
}

func TestPool_UnsupportedFallbackAndAutoUpgrade(t *testing.T) {
	for _, mode := range []string{"unsupported-exit", "unsupported-garbage", "unsupported-wrong-proto", "unsupported-hang"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			bin := "fake-old"
			binPath := installFakeBinary(t, dir, bin, mode)
			t.Setenv("PATH", dir)

			p := NewPool(Options{HandshakeTimeout: 60 * time.Millisecond})
			t.Cleanup(func() { _ = p.Close() })

			// First call probes, fails handshake, caches unsupported, and falls back to cold exec.
			res, err := p.Run(context.Background(), Call{Binary: bin, Args: []string{"cold-check"}})
			if err != nil {
				t.Fatalf("first fallback call failed: %v", err)
			}
			if string(res.Stdout) != "cold-ok" {
				t.Fatalf("stdout = %q, want cold-ok", res.Stdout)
			}

			// Second call must skip probing because unsupported is cached for this Identity.
			res, err = p.Run(context.Background(), Call{Binary: bin, Args: []string{"cold-check"}})
			if err != nil || string(res.Stdout) != "cold-ok" {
				t.Fatalf("second fallback call = (%q, %v)", res.Stdout, err)
			}
			probes, _ := os.ReadFile(binPath + ".probes")
			if lines := strings.Count(string(probes), "probe\n"); lines != 1 {
				t.Fatalf("probe count = %d, want 1 (cached unsupported)", lines)
			}

			// Upgrade binary on disk to a worker-capable build (new mode + new mtime).
			setFakeMode(t, binPath, "worker")
			newTime := time.Now().Add(3 * time.Second)
			if err := os.Chtimes(binPath, newTime, newTime); err != nil {
				t.Fatalf("chtimes: %v", err)
			}

			res1, err := p.Run(context.Background(), Call{Binary: bin, Args: []string{"pid"}})
			if err != nil {
				t.Fatalf("post-upgrade warm call 1 failed: %v", err)
			}
			res2, err := p.Run(context.Background(), Call{Binary: bin, Args: []string{"pid"}})
			if err != nil {
				t.Fatalf("post-upgrade warm call 2 failed: %v", err)
			}
			if string(res1.Stdout) == "" || string(res1.Stdout) != string(res2.Stdout) {
				t.Fatalf("expected warm worker reuse after upgrade, got pids %q and %q", res1.Stdout, res2.Stdout)
			}
		})
	}
}

func TestPool_BypassCases(t *testing.T) {
	dir := t.TempDir()
	bin := "fake-bypass"
	binPath := installFakeBinary(t, dir, bin, "worker")
	t.Setenv("PATH", dir)

	p := NewPool(Options{})
	t.Cleanup(func() { _ = p.Close() })

	// Custom Call.Env bypasses warm worker and strips EnvUnset.
	res, err := p.Run(context.Background(), Call{
		Binary:   bin,
		Args:     []string{"env", "CUSTOM_KEY"},
		Env:      []string{"CUSTOM_KEY=custom_val", "DROP_ME=x"},
		EnvUnset: []string{"DROP_ME"},
	})
	if err != nil || string(res.Stdout) != "custom_val" {
		t.Fatalf("custom env = (%q, %v), want custom_val", res.Stdout, err)
	}
	res, err = p.Run(context.Background(), Call{
		Binary:   bin,
		Args:     []string{"env", "DROP_ME"},
		Env:      []string{"CUSTOM_KEY=custom_val", "DROP_ME=x"},
		EnvUnset: []string{"DROP_ME"},
	})
	if err != nil || string(res.Stdout) != "<unset>" {
		t.Fatalf("custom env unset = (%q, %v), want <unset>", res.Stdout, err)
	}

	// Recursive "serve" invocation bypasses warm worker.
	res, err = p.Run(context.Background(), Call{Binary: bin, Args: []string{"serve", "sub"}})
	if err != nil || string(res.Stdout) != "cold-serve" {
		t.Fatalf("serve bypass = (%q, %v), want cold-serve", res.Stdout, err)
	}

	// Zero probes so far because both calls bypassed warm pool.
	if _, statErr := os.Stat(binPath + ".probes"); statErr == nil {
		t.Fatal("warm worker was probed on bypass-only calls")
	}

	// Missing binary preserves exec.ErrNotFound.
	_, err = p.Run(context.Background(), Call{Binary: "nonexistent-stdioexec-binary-xyz"})
	if !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("missing binary err = %v, want exec.ErrNotFound", err)
	}
}

func TestPool_TimeoutKillsWedgedWorker(t *testing.T) {
	dir := t.TempDir()
	bin := "fake-timeout"
	installFakeBinary(t, dir, bin, "worker")
	t.Setenv("PATH", dir)

	p := NewPool(Options{})
	t.Cleanup(func() { _ = p.Close() })

	res, err := p.Run(context.Background(), Call{Binary: bin, Args: []string{"pid"}})
	if err != nil {
		t.Fatalf("warmup failed: %v", err)
	}
	pid1, _ := strconv.Atoi(string(res.Stdout))

	_, err = p.Run(context.Background(), Call{
		Binary:  bin,
		Args:    []string{"sleep", "5s"},
		Timeout: 60 * time.Millisecond,
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout err = %v, want context.DeadlineExceeded", err)
	}
	waitProcessDead(t, pid1)

	res2, err := p.Run(context.Background(), Call{Binary: bin, Args: []string{"pid"}})
	if err != nil {
		t.Fatalf("post-timeout call failed: %v", err)
	}
	pid2, _ := strconv.Atoi(string(res2.Stdout))
	if pid2 == pid1 {
		t.Fatalf("expected fresh worker after timeout kill, got same pid %d", pid2)
	}
}

func TestPool_CrashAndProtocolErrorsDoNotRetry(t *testing.T) {
	for _, verb := range []string{"crash", "bad-json", "wrong-id", "oversized"} {
		t.Run(verb, func(t *testing.T) {
			dir := t.TempDir()
			bin := "fake-err"
			binPath := installFakeBinary(t, dir, bin, "worker")
			t.Setenv("PATH", dir)

			p := NewPool(Options{})
			t.Cleanup(func() { _ = p.Close() })

			res1, err := p.Run(context.Background(), Call{Binary: bin, Args: []string{"pid"}})
			if err != nil {
				t.Fatalf("warmup failed: %v", err)
			}
			pid1, _ := strconv.Atoi(string(res1.Stdout))

			_, err = p.Run(context.Background(), Call{Binary: bin, Args: []string{verb}})
			if err == nil {
				t.Fatalf("%s unexpectedly succeeded", verb)
			}
			waitProcessDead(t, pid1)

			// Verify verb was sent only once (no silent retry).
			callsBytes, _ := os.ReadFile(binPath + ".calls")
			if count := strings.Count(string(callsBytes), verb+"\n"); count != 1 {
				t.Fatalf("verb %q executed %d times, want 1 (no retry)", verb, count)
			}

			// Next call spawns a fresh healthy worker.
			res2, err := p.Run(context.Background(), Call{Binary: bin, Args: []string{"pid"}})
			if err != nil {
				t.Fatalf("post-error recovery failed: %v", err)
			}
			pid2, _ := strconv.Atoi(string(res2.Stdout))
			if pid2 == pid1 {
				t.Fatalf("expected fresh worker after %s, got same pid %d", verb, pid2)
			}
		})
	}
}

func TestPool_IdleReaper(t *testing.T) {
	dir := t.TempDir()
	bin := "fake-idle"
	installFakeBinary(t, dir, bin, "worker")
	t.Setenv("PATH", dir)

	p := NewPool(Options{IdleTimeout: 60 * time.Millisecond})
	t.Cleanup(func() { _ = p.Close() })

	res1, err := p.Run(context.Background(), Call{Binary: bin, Args: []string{"pid"}})
	if err != nil {
		t.Fatalf("call 1 failed: %v", err)
	}
	pid1, _ := strconv.Atoi(string(res1.Stdout))

	waitProcessDead(t, pid1)

	res2, err := p.Run(context.Background(), Call{Binary: bin, Args: []string{"pid"}})
	if err != nil {
		t.Fatalf("call 2 failed: %v", err)
	}
	pid2, _ := strconv.Atoi(string(res2.Stdout))
	if pid2 == pid1 {
		t.Fatalf("expected new worker after idle reap, got same pid %d", pid2)
	}
}

func TestPool_CloseTerminatesAllWorkers(t *testing.T) {
	dir := t.TempDir()
	bin := "fake-close"
	installFakeBinary(t, dir, bin, "worker")
	t.Setenv("PATH", dir)

	p := NewPool(Options{MaxWorkersPerBinary: 2})

	// Force 2 concurrent workers into existence.
	var wg sync.WaitGroup
	pidsCh := make(chan int, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = p.Run(context.Background(), Call{Binary: bin, Args: []string{"sleep", "40ms"}})
			res, err := p.Run(context.Background(), Call{Binary: bin, Args: []string{"pid"}})
			if err == nil {
				if pid, convErr := strconv.Atoi(string(res.Stdout)); convErr == nil {
					pidsCh <- pid
				}
			}
		}()
	}
	wg.Wait()
	close(pidsCh)

	var pids []int
	for pid := range pidsCh {
		pids = append(pids, pid)
	}
	if len(pids) == 0 {
		t.Fatal("expected at least 1 worker pid")
	}

	if err := p.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	for _, pid := range pids {
		if processAlive(pid) {
			t.Fatalf("worker pid %d still alive after Pool.Close()", pid)
		}
	}

	// Post-close calls degrade cleanly to cold exec.
	res, err := p.Run(context.Background(), Call{Binary: bin, Args: []string{"cold-check"}})
	if err != nil || string(res.Stdout) != "cold-ok" {
		t.Fatalf("post-close Run = (%q, %v), want cold-ok", res.Stdout, err)
	}
}

func TestPool_CloseAbortsInFlightWorker(t *testing.T) {
	dir := t.TempDir()
	bin := "fake-close-inflight"
	binPath := installFakeBinary(t, dir, bin, "worker")
	t.Setenv("PATH", dir)

	p := NewPool(Options{MaxWorkersPerBinary: 1})

	res, err := p.Run(context.Background(), Call{Binary: bin, Args: []string{"pid"}})
	if err != nil {
		t.Fatalf("warmup failed: %v", err)
	}
	pid, _ := strconv.Atoi(string(res.Stdout))

	inFlightErr := make(chan error, 1)
	go func() {
		_, runErr := p.Run(context.Background(), Call{Binary: bin, Args: []string{"sleep", "5s"}})
		inFlightErr <- runErr
	}()

	// Wait until the worker is actively executing the 5s sleep request.
	started := false
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		calls, _ := os.ReadFile(binPath + ".calls")
		if strings.Contains(string(calls), "sleep 5s") {
			started = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !started {
		t.Fatal("worker never started sleep 5s request")
	}

	start := time.Now()
	if err := p.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if elapsed := time.Since(start); elapsed >= 2*time.Second {
		t.Fatalf("Pool.Close() took %v waiting on in-flight sleeping worker", elapsed)
	}
	if runErr := <-inFlightErr; runErr == nil {
		t.Fatal("expected in-flight Run to fail when Pool.Close() aborted worker")
	}
	if processAlive(pid) {
		t.Fatalf("worker pid %d still alive after Pool.Close()", pid)
	}
}

func TestDefaultPool_EnableAndClose(t *testing.T) {
	dir := t.TempDir()
	bin := "fake-default"
	binPath := installFakeBinary(t, dir, bin, "worker")
	t.Setenv("PATH", dir)

	// Ensure cleanup restores DefaultPool to disabled.
	t.Cleanup(func() { _ = CloseDefaultPool() })
	_ = CloseDefaultPool()

	// Disabled DefaultPool runs cold without probing serve --stdio.
	res, err := DefaultPool.Run(context.Background(), Call{Binary: bin, Args: []string{"cold-check"}})
	if err != nil || string(res.Stdout) != "cold-ok" {
		t.Fatalf("disabled DefaultPool = (%q, %v), want cold-ok", res.Stdout, err)
	}
	if _, statErr := os.Stat(binPath + ".probes"); statErr == nil {
		t.Fatal("disabled DefaultPool probed serve --stdio")
	}

	// Missing binary on disabled DefaultPool still returns exec.ErrNotFound.
	if _, err := DefaultPool.Run(context.Background(), Call{Binary: "nonexistent-default-bin-xyz"}); !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("disabled missing binary err = %v, want exec.ErrNotFound", err)
	}

	// Enabling DefaultPool activates warm worker reuse.
	EnableDefaultPool()
	res1, err := DefaultPool.Run(context.Background(), Call{Binary: bin, Args: []string{"pid"}})
	if err != nil {
		t.Fatalf("enabled DefaultPool call 1: %v", err)
	}
	res2, err := DefaultPool.Run(context.Background(), Call{Binary: bin, Args: []string{"pid"}})
	if err != nil {
		t.Fatalf("enabled DefaultPool call 2: %v", err)
	}
	if string(res1.Stdout) == "" || string(res1.Stdout) != string(res2.Stdout) {
		t.Fatalf("expected warm pid reuse, got %q and %q", res1.Stdout, res2.Stdout)
	}
	pid, _ := strconv.Atoi(string(res1.Stdout))

	if err := CloseDefaultPool(); err != nil {
		t.Fatalf("CloseDefaultPool: %v", err)
	}
	if processAlive(pid) {
		t.Fatalf("worker pid %d survived CloseDefaultPool", pid)
	}
}

func BenchmarkPoolRun(b *testing.B) {
	dir := b.TempDir()
	bin := "fake-bench-warm"
	installFakeBinary(b, dir, bin, "worker")
	b.Setenv("PATH", dir)

	p := NewPool(Options{})
	b.Cleanup(func() { _ = p.Close() })

	payload := []byte("hello-ndjson-v1")
	if _, err := p.Run(context.Background(), Call{Binary: bin, Args: []string{"echo"}, Stdin: payload}); err != nil {
		b.Fatalf("warmup failed: %v", err)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := p.Run(context.Background(), Call{Binary: bin, Args: []string{"echo"}, Stdin: payload})
		if err != nil || !bytes.Equal(res.Stdout, payload) {
			b.Fatalf("Run failed: (%q, %v)", res.Stdout, err)
		}
	}
}

func BenchmarkColdExec(b *testing.B) {
	dir := b.TempDir()
	bin := "fake-bench-cold"
	installFakeBinary(b, dir, bin, "worker")
	b.Setenv("PATH", dir)

	p := newDefaultPool() // disabled -> always cold exec
	payload := []byte("hello-ndjson-v1")

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := p.Run(context.Background(), Call{Binary: bin, Args: []string{"echo"}, Stdin: payload})
		if err != nil || !bytes.Equal(res.Stdout, payload) {
			b.Fatalf("Run failed: (%q, %v)", res.Stdout, err)
		}
	}
}
