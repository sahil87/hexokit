package tmuxmux

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	"hexokit/internal/tmux"
)

const (
	childExitWait  = 2 * time.Second
	muxReadBufSize = 64 * 1024
)

// Transport abstracts the plain-pipe I/O of a stream-mux peer so tests can
// inject an in-process pipe peer without spawning tmux.
type Transport struct {
	Stdin  io.WriteCloser
	Stdout io.ReadCloser
	Close  func() error
}

// DialFunc opens a stream-mux Transport for the named tmux server.
type DialFunc func(ctx context.Context, server string) (*Transport, error)

// spawnStreamMux starts `tmux -L <server> stream-mux` with plain stdin/stdout
// pipes, scrubbed client env, and zero PTY. Never resurrects a dead server.
func spawnStreamMux(_ context.Context, server string) (*Transport, error) {
	if server == "" {
		server = "default"
	}
	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		return nil, err
	}

	procCtx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(procCtx, tmux.Binary(), "-L", server, "stream-mux")
	cmd.Env = tmux.ScrubClientEnv()
	cmd.Stdin = stdinR
	cmd.Stdout = stdoutW
	cmd.Stderr = io.Discard

	if err := cmd.Start(); err != nil {
		cancel()
		_ = stdinR.Close()
		_ = stdinW.Close()
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		return nil, err
	}

	// Close child-side pipe ends in parent so EOF propagates cleanly.
	_ = stdinR.Close()
	_ = stdoutW.Close()

	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()

	var closeOnce sync.Once
	return &Transport{
		Stdin:  stdinW,
		Stdout: stdoutR,
		Close: func() error {
			closeOnce.Do(func() {
				cancel()
				if cmd.Process != nil {
					_ = cmd.Process.Kill()
				}
				_ = stdinW.Close()
				_ = stdoutR.Close()
				select {
				case <-exited:
				case <-time.After(childExitWait):
				}
			})
			return nil
		},
	}, nil
}

type muxConn struct {
	server  string
	slot    *serverSlot
	tr      *Transport
	reader  *bufio.Reader
	hello   HelloInfo
	writeMu sync.Mutex

	streamsMu sync.Mutex
	nextID    uint32
	streams   map[uint32]*StreamHandle

	pingMu      sync.Mutex
	pingWaiters map[uint64]chan struct{}
	pingSeq     atomic.Uint64

	dead      atomic.Bool
	closeOnce sync.Once
	closedCh  chan struct{}
	readerEnd chan struct{}
}

func newMuxConn(server string, slot *serverSlot, tr *Transport) *muxConn {
	return &muxConn{
		server:      server,
		slot:        slot,
		tr:          tr,
		reader:      bufio.NewReaderSize(tr.Stdout, muxReadBufSize),
		nextID:      1,
		streams:     make(map[uint32]*StreamHandle),
		pingWaiters: make(map[uint64]chan struct{}),
		closedCh:    make(chan struct{}),
		readerEnd:   make(chan struct{}),
	}
}

func (c *muxConn) isDead() bool {
	return c.dead.Load()
}

func (c *muxConn) handshake(ctx context.Context, timeout time.Duration) error {
	hctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Unblock readFrame promptly if handshake times out or ctx is cancelled.
	stopWatch := context.AfterFunc(hctx, func() {
		c.shutdown(1000, "handshake timeout")
	})
	op, sid, payload, err := readFrame(c.reader)
	if !stopWatch() {
		// Context cancelled or timed out before read completed.
		if hctx.Err() != nil {
			return fmt.Errorf("%w: %v", ErrInvalidHello, hctx.Err())
		}
	}
	if err != nil {
		c.shutdown(1000, "handshake read failed")
		return fmt.Errorf("%w: %v", ErrInvalidHello, err)
	}
	if op != OpHello || sid != 0 {
		c.shutdown(1000, "unexpected initial frame")
		return fmt.Errorf("%w: expected OP_HELLO on stream 0, got op=0x%02x sid=%d", ErrInvalidHello, op, sid)
	}
	var hello HelloInfo
	if err := json.Unmarshal(payload, &hello); err != nil {
		c.shutdown(1000, "malformed OP_HELLO")
		return fmt.Errorf("%w: %v", ErrInvalidHello, err)
	}
	if hello.V != 1 {
		c.shutdown(1000, "unsupported mux version")
		return fmt.Errorf("%w: unsupported version %d", ErrInvalidHello, hello.V)
	}
	c.hello = hello
	return nil
}

func (c *muxConn) startReader() {
	go c.readLoop()
}

func (c *muxConn) readLoop() {
	defer close(c.readerEnd)
	for {
		op, sid, payload, err := readFrame(c.reader)
		if err != nil {
			c.shutdown(1000, "mux disconnected")
			if c.slot != nil {
				c.slot.evictConn(c)
			}
			return
		}
		c.dispatchFrame(op, sid, payload)
	}
}

func (c *muxConn) dispatchFrame(op uint8, sid uint32, payload []byte) {
	if sid == 0 {
		if op == OpPong {
			c.handlePong(payload)
		}
		return
	}

	c.streamsMu.Lock()
	st := c.streams[sid]
	c.streamsMu.Unlock()
	if st == nil {
		return
	}

	switch op {
	case OpOpened:
		var info OpenedInfo
		if err := json.Unmarshal(payload, &info); err != nil {
			c.removeStream(sid, st)
			st.deliverClosed(ClosedInfo{Code: 4001, Reason: "malformed OP_OPENED"})
			return
		}
		st.deliverOpened(info)
	case OpDataOut:
		if len(payload) > 0 {
			st.deliverData(payload)
		}
	case OpClosed:
		info := ClosedInfo{Code: 1000, Reason: "closed"}
		if len(payload) > 0 {
			_ = json.Unmarshal(payload, &info)
		}
		if info.Code == 0 {
			info.Code = 1000
		}
		c.removeStream(sid, st)
		st.deliverClosed(info)
	default:
		// Ignore unknown server opcodes for forward compatibility.
	}
}

func (c *muxConn) handlePong(payload []byte) {
	if len(payload) != 8 {
		return
	}
	seq := binary.BigEndian.Uint64(payload)
	c.pingMu.Lock()
	ch, ok := c.pingWaiters[seq]
	if ok {
		delete(c.pingWaiters, seq)
	}
	c.pingMu.Unlock()
	if ok {
		close(ch)
	}
}

func (c *muxConn) ping(ctx context.Context) error {
	if c.isDead() {
		return ErrConnClosed
	}
	seq := c.pingSeq.Add(1)
	ch := make(chan struct{})
	c.pingMu.Lock()
	if c.isDead() {
		c.pingMu.Unlock()
		return ErrConnClosed
	}
	c.pingWaiters[seq] = ch
	c.pingMu.Unlock()

	defer func() {
		c.pingMu.Lock()
		delete(c.pingWaiters, seq)
		c.pingMu.Unlock()
	}()

	var payload [8]byte
	binary.BigEndian.PutUint64(payload[:], seq)
	if err := c.writeFrame(OpPing, 0, payload[:]); err != nil {
		return err
	}

	select {
	case <-ch:
		return nil
	case <-c.closedCh:
		return ErrConnClosed
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *muxConn) allocStream(st *StreamHandle) (uint32, error) {
	c.streamsMu.Lock()
	defer c.streamsMu.Unlock()
	if c.isDead() {
		return 0, ErrConnClosed
	}
	for range len(c.streams) + 1 {
		id := c.nextID
		c.nextID++
		if c.nextID == 0 {
			c.nextID = 1
		}
		if id == 0 {
			continue
		}
		if _, exists := c.streams[id]; !exists {
			st.id = id
			c.streams[id] = st
			return id, nil
		}
	}
	return 0, errors.New("tmuxmux: stream ID space exhausted")
}

func (c *muxConn) removeStream(sid uint32, st *StreamHandle) {
	c.streamsMu.Lock()
	if cur, ok := c.streams[sid]; ok && cur == st {
		delete(c.streams, sid)
	}
	c.streamsMu.Unlock()
}

func (c *muxConn) writeFrame(op uint8, sid uint32, payload []byte) error {
	if c.isDead() {
		return ErrConnClosed
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.isDead() {
		return ErrConnClosed
	}
	if err := writeFrame(c.tr.Stdin, op, sid, payload); err != nil {
		go func() {
			c.shutdown(1000, "mux write failed")
			if c.slot != nil {
				c.slot.evictConn(c)
			}
		}()
		return err
	}
	return nil
}

func (c *muxConn) shutdown(code int, reason string) {
	c.closeOnce.Do(func() {
		c.dead.Store(true)
		close(c.closedCh)

		if c.tr.Close != nil {
			_ = c.tr.Close()
		} else {
			if c.tr.Stdin != nil {
				_ = c.tr.Stdin.Close()
			}
			if c.tr.Stdout != nil {
				_ = c.tr.Stdout.Close()
			}
		}

		c.streamsMu.Lock()
		active := make([]*StreamHandle, 0, len(c.streams))
		for sid, st := range c.streams {
			active = append(active, st)
			delete(c.streams, sid)
		}
		c.streamsMu.Unlock()

		for _, st := range active {
			st.deliverClosed(ClosedInfo{Code: code, Reason: reason})
		}
	})
}

func (c *muxConn) waitReader() {
	<-c.readerEnd
}
