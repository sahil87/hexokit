package tmuxmux

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	"hexokit/internal/tmux"
)

// DefaultPool is the process-wide persistent stream-mux pool. Disabled by
// default so short-lived CLI commands never keep persistent mux children;
// enabled by `xk serve` via Enable().
var DefaultPool = NewPool()

func init() {
	tmux.RegisterKillServerHook(Evict)
}

// Enable activates DefaultPool.
func Enable() {
	DefaultPool.Enable()
}

// Disable disables DefaultPool and closes all active mux connections.
func Disable() {
	DefaultPool.Disable()
}

// CloseAll closes all active mux connections on DefaultPool and disables it.
func CloseAll() {
	DefaultPool.CloseAll()
}

// Evict closes and removes the persistent mux connection for server on DefaultPool.
func Evict(server string) {
	DefaultPool.Evict(server)
}

// IsEnabled reports whether DefaultPool is currently enabled.
func IsEnabled() bool {
	return DefaultPool.IsEnabled()
}

// PoolOption configures a Pool created by NewPool.
type PoolOption func(*Pool)

// WithDialer overrides the transport dialer (for unit tests using io.Pipe).
func WithDialer(fn DialFunc) PoolOption {
	return func(p *Pool) {
		if fn != nil {
			p.dialFn = fn
		}
	}
}

// WithHelloTimeout overrides the OP_HELLO handshake timeout (defaults to HelloTimeout).
func WithHelloTimeout(d time.Duration) PoolOption {
	return func(p *Pool) {
		if d > 0 {
			p.helloTimeout = d
		}
	}
}

// Pool manages one persistent `tmux -L <server> stream-mux` connection per server.
type Pool struct {
	enabled atomic.Bool

	dialFn       DialFunc
	helloTimeout time.Duration

	mu    sync.Mutex
	slots map[string]*serverSlot
}

// NewPool constructs an isolated stream-mux Pool (disabled by default until Enable is called).
func NewPool(opts ...PoolOption) *Pool {
	p := &Pool{
		dialFn:       spawnStreamMux,
		helloTimeout: HelloTimeout,
		slots:        make(map[string]*serverSlot),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// Enable activates the pool for subsequent Open calls.
func (p *Pool) Enable() {
	p.enabled.Store(true)
}

// Disable disables the pool and closes all open mux connections.
func (p *Pool) Disable() {
	p.CloseAll()
}

// IsEnabled reports whether the pool is enabled.
func (p *Pool) IsEnabled() bool {
	return p.enabled.Load()
}

// CloseAll disables the pool and closes all open mux connections, waiting for
// their reader goroutines and child processes to exit cleanly.
func (p *Pool) CloseAll() {
	p.enabled.Store(false)
	p.mu.Lock()
	slots := make([]*serverSlot, 0, len(p.slots))
	for name, slot := range p.slots {
		slots = append(slots, slot)
		delete(p.slots, name)
	}
	p.mu.Unlock()

	for _, slot := range slots {
		slot.close()
	}
}

// Evict closes and removes the mux connection for a single server.
func (p *Pool) Evict(server string) {
	if server == "" {
		return
	}
	p.mu.Lock()
	slot, ok := p.slots[server]
	if ok {
		delete(p.slots, server)
	}
	p.mu.Unlock()
	if ok {
		slot.close()
	}
}

// Open opens a virtual-client stream on server, lazily dialing the server's
// persistent stream-mux connection if needed.
func (p *Pool) Open(ctx context.Context, server string, req OpenReq) (*StreamHandle, error) {
	if !p.IsEnabled() {
		return nil, ErrPoolDisabled
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if server == "" {
		server = "default"
	}

	slot := p.getOrCreateSlot(server)
	conn, err := p.ensureConn(ctx, slot)
	if err != nil {
		return nil, err
	}

	st := newStreamHandle(conn)
	sid, err := conn.allocStream(st)
	if err != nil {
		_ = st.Close()
		return nil, err
	}

	term := req.Term
	if term == "" {
		term = "xterm-256color"
	}
	credit := req.InitialCredit
	if credit == 0 {
		credit = DefaultInitialCredit
	}
	payload, err := json.Marshal(openPayloadJSON{
		WindowID:      req.WindowID,
		Cols:          req.Cols,
		Rows:          req.Rows,
		Isolate:       req.Isolate,
		NoSelect:      req.NoSelect,
		Term:          term,
		InitialCredit: credit,
	})
	if err != nil {
		conn.removeStream(sid, st)
		_ = st.Close()
		return nil, err
	}

	if err := conn.writeFrame(OpOpen, sid, payload); err != nil {
		conn.removeStream(sid, st)
		_ = st.Close()
		return nil, err
	}

	select {
	case res := <-st.openCh:
		if res.err != nil {
			_ = st.Close()
			return nil, res.err
		}
		return st, nil
	case <-ctx.Done():
		_ = st.Close()
		return nil, ctx.Err()
	}
}

// Ping sends an OP_PING on the server's active (or newly dialed) mux connection
// and waits for the echoed OP_PONG.
func (p *Pool) Ping(ctx context.Context, server string) error {
	if !p.IsEnabled() {
		return ErrPoolDisabled
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if server == "" {
		server = "default"
	}
	slot := p.getOrCreateSlot(server)
	conn, err := p.ensureConn(ctx, slot)
	if err != nil {
		return err
	}
	return conn.ping(ctx)
}

func (p *Pool) getOrCreateSlot(server string) *serverSlot {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s, ok := p.slots[server]; ok {
		return s
	}
	s := &serverSlot{server: server, pool: p}
	p.slots[server] = s
	return s
}

func (p *Pool) ensureConn(ctx context.Context, slot *serverSlot) (*muxConn, error) {
	if c := slot.liveConn(); c != nil {
		return c, nil
	}

	slot.dialMu.Lock()
	defer slot.dialMu.Unlock()

	if !p.IsEnabled() || slot.isClosed() {
		return nil, ErrConnClosed
	}
	if c := slot.liveConn(); c != nil {
		return c, nil
	}

	tr, err := p.dialFn(ctx, slot.server)
	if err != nil {
		return nil, err
	}

	conn := newMuxConn(slot.server, p, slot, tr)
	if err := conn.handshake(ctx, p.helloTimeout); err != nil {
		conn.shutdown(1000, "handshake failed")
		return nil, err
	}

	if !p.IsEnabled() || !slot.setConn(conn) {
		conn.shutdown(1000, "pool closing")
		return nil, ErrConnClosed
	}

	conn.startReader()
	return conn, nil
}

type serverSlot struct {
	server string
	pool   *Pool

	dialMu sync.Mutex
	mu     sync.Mutex
	closed bool
	conn   *muxConn
}

func (s *serverSlot) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

func (s *serverSlot) liveConn() *muxConn {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.conn == nil || s.conn.isDead() {
		return nil
	}
	return s.conn
}

func (s *serverSlot) setConn(c *muxConn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	s.conn = c
	return true
}

func (s *serverSlot) evictConn(c *muxConn) {
	s.mu.Lock()
	if s.conn == c {
		s.conn = nil
	}
	s.mu.Unlock()
}

func (s *serverSlot) close() {
	s.mu.Lock()
	s.closed = true
	c := s.conn
	s.conn = nil
	s.mu.Unlock()

	if c != nil {
		c.shutdown(1000, "evicted")
		c.waitReader()
	}

	// Synchronize with any concurrent ensureConn dialing this slot.
	s.dialMu.Lock()
	s.mu.Lock()
	c2 := s.conn
	s.conn = nil
	s.mu.Unlock()
	s.dialMu.Unlock()

	if c2 != nil {
		c2.shutdown(1000, "evicted")
		c2.waitReader()
	}
}
