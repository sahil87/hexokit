package stdioexec

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"
)

var errHandshakeFailed = errors.New("stdioexec: worker failed NDJSON v1 handshake")

type worker struct {
	binary   string
	identity Identity
	cmd      *exec.Cmd
	cancel   context.CancelFunc
	stdin    io.WriteCloser
	stdout   io.ReadCloser
	reader   *bufio.Reader

	nextID atomic.Uint64

	mu       sync.Mutex
	lastUsed time.Time
	stale    bool // set when binary identity changed while this worker was in-flight

	waitOnce sync.Once
	waitErr  error
}

func spawnWorker(parent context.Context, binary, resolvedPath string, id Identity, handshakeTimeout, waitDelay time.Duration) (*worker, error) {
	workerCtx, workerCancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(workerCtx, resolvedPath, "serve", "--stdio")
	cmd.WaitDelay = waitDelay
	// Isolate worker stderr from the daemon's stderr during probing so
	// pre-serve binaries emitting "unknown command: serve" fail silently.
	cmd.Stderr = io.Discard

	stdin, err := cmd.StdinPipe()
	if err != nil {
		workerCancel()
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		workerCancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		workerCancel()
		return nil, err
	}

	w := &worker{
		binary:   binary,
		identity: id,
		cmd:      cmd,
		cancel:   workerCancel,
		stdin:    stdin,
		stdout:   stdout,
		reader:   bufio.NewReaderSize(stdout, readBufSize),
		lastUsed: time.Now(),
	}

	type bannerRes struct {
		banner wireBanner
		err    error
	}
	bannerCh := make(chan bannerRes, 1)
	go func() {
		line, rerr := readBoundedLine(w.reader, maxLineBytes)
		if rerr != nil {
			bannerCh <- bannerRes{err: rerr}
			return
		}
		var b wireBanner
		if jerr := json.Unmarshal(line, &b); jerr != nil {
			bannerCh <- bannerRes{err: jerr}
			return
		}
		bannerCh <- bannerRes{banner: b}
	}()

	hsCtx, hsCancel := context.WithTimeout(parent, handshakeTimeout)
	defer hsCancel()

	select {
	case br := <-bannerCh:
		if br.err != nil || br.banner.Protocol != supportedProtocolVersion {
			w.abort()
			_ = w.wait()
			if parent.Err() != nil {
				return nil, parent.Err()
			}
			return nil, errHandshakeFailed
		}
		return w, nil
	case <-hsCtx.Done():
		w.abort()
		<-bannerCh
		_ = w.wait()
		if parent.Err() != nil {
			return nil, parent.Err()
		}
		return nil, errHandshakeFailed
	}
}

func (w *worker) run(reqCtx context.Context, c Call) (Result, bool, error) {
	if err := reqCtx.Err(); err != nil {
		return Result{}, true, err
	}

	args := c.Args
	if args == nil {
		args = []string{}
	}
	timeoutMS := 0
	if deadline, ok := reqCtx.Deadline(); ok {
		ms := int(time.Until(deadline).Milliseconds())
		if ms < 1 {
			ms = 1
		}
		timeoutMS = ms
	}

	req := wireRequest{
		ID:        w.nextID.Add(1),
		Args:      args,
		Dir:       c.Dir,
		Stdin:     c.Stdin,
		EnvUnset:  c.EnvUnset,
		TimeoutMS: timeoutMS,
	}
	line, err := json.Marshal(req)
	if err != nil {
		return Result{}, true, err
	}
	line = append(line, '\n')

	type respRes struct {
		resp wireResponse
		err  error
	}
	doneCh := make(chan respRes, 1)
	go func() {
		if _, werr := w.stdin.Write(line); werr != nil {
			doneCh <- respRes{err: werr}
			return
		}
		raw, rerr := readBoundedLine(w.reader, maxLineBytes)
		if rerr != nil {
			doneCh <- respRes{err: rerr}
			return
		}
		var resp wireResponse
		if jerr := json.Unmarshal(raw, &resp); jerr != nil {
			doneCh <- respRes{err: fmt.Errorf("stdioexec: invalid response JSON: %w", jerr)}
			return
		}
		if resp.ID != req.ID {
			doneCh <- respRes{err: fmt.Errorf("stdioexec: mismatched response id %d (want %d)", resp.ID, req.ID)}
			return
		}
		doneCh <- respRes{resp: resp}
	}()

	select {
	case rr := <-doneCh:
		if rr.err != nil {
			w.killAndWait()
			return Result{}, false, rr.err
		}
		w.touch()
		res := Result{
			Stdout:   rr.resp.Stdout,
			Stderr:   rr.resp.Stderr,
			ExitCode: rr.resp.ExitCode,
		}
		if rr.resp.ExitCode != 0 {
			return res, true, &ExitError{
				Binary:   c.Binary,
				ExitCode: rr.resp.ExitCode,
				Stderr:   rr.resp.Stderr,
			}
		}
		return res, true, nil
	case <-reqCtx.Done():
		w.abort()
		<-doneCh
		_ = w.wait()
		return Result{}, false, reqCtx.Err()
	}
}

func (w *worker) touch() {
	w.mu.Lock()
	w.lastUsed = time.Now()
	w.mu.Unlock()
}

func (w *worker) idleSince() time.Time {
	w.mu.Lock()
	t := w.lastUsed
	w.mu.Unlock()
	return t
}

func (w *worker) markStale() {
	w.mu.Lock()
	w.stale = true
	w.mu.Unlock()
}

func (w *worker) isStale() bool {
	w.mu.Lock()
	s := w.stale
	w.mu.Unlock()
	return s
}

func (w *worker) abort() {
	w.cancel()
	if w.cmd.Process != nil {
		_ = w.cmd.Process.Kill()
	}
	_ = w.stdin.Close()
	_ = w.stdout.Close()
}

func (w *worker) wait() error {
	w.waitOnce.Do(func() {
		w.waitErr = w.cmd.Wait()
	})
	return w.waitErr
}

func (w *worker) killAndWait() {
	w.abort()
	_ = w.wait()
}

// closeGraceful signals EOF on stdin so a healthy idle worker exits 0,
// falling back to Process.Kill after waitDelay.
func (w *worker) closeGraceful(waitDelay time.Duration) {
	_ = w.stdin.Close()
	waitCh := make(chan struct{})
	go func() {
		_ = w.wait()
		close(waitCh)
	}()
	timer := time.NewTimer(waitDelay)
	defer timer.Stop()
	select {
	case <-waitCh:
		w.cancel()
	case <-timer.C:
		w.abort()
		<-waitCh
	}
}
