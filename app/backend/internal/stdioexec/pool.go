package stdioexec

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Options configures a Pool. Zero values select defaults.
type Options struct {
	MaxWorkersPerBinary int           // default 2
	IdleTimeout         time.Duration // default 5 * time.Minute
	HandshakeTimeout    time.Duration // default 2 * time.Second
	WaitDelay           time.Duration // default 1 * time.Second
}

func (o Options) withDefaults() Options {
	if o.MaxWorkersPerBinary <= 0 {
		o.MaxWorkersPerBinary = defaultMaxWorkersPerBinary
	}
	if o.IdleTimeout <= 0 {
		o.IdleTimeout = defaultIdleTimeout
	}
	if o.HandshakeTimeout <= 0 {
		o.HandshakeTimeout = defaultHandshakeTimeout
	}
	if o.WaitDelay <= 0 {
		o.WaitDelay = defaultWaitDelay
	}
	return o
}

type bucket struct {
	mu          sync.Mutex
	identity    Identity
	hasIdentity bool
	unsupported bool
	idle        []*worker
	inFlight    map[*worker]struct{}
	active      int
	waitCh      chan struct{}
}

func newBucket() *bucket {
	return &bucket{
		inFlight: make(map[*worker]struct{}),
	}
}

func (b *bucket) notifyWaitersLocked() {
	if b.waitCh != nil {
		close(b.waitCh)
		b.waitCh = nil
	}
}

func (b *bucket) waitChanLocked() <-chan struct{} {
	if b.waitCh == nil {
		b.waitCh = make(chan struct{})
	}
	return b.waitCh
}

// Pool manages persistent `--stdio` worker processes keyed by binary name and
// on-disk Identity.
type Pool struct {
	opts Options

	mu          sync.Mutex
	enabled     bool
	closed      bool
	buckets     map[string]*bucket
	closeCtx    context.Context
	closeCancel context.CancelFunc
	reapRunning bool
	reapStop    chan struct{}
	reapDone    chan struct{}

	wg sync.WaitGroup
}

// NewPool creates an enabled Pool with the given options.
func NewPool(opts Options) *Pool {
	ctx, cancel := context.WithCancel(context.Background())
	return &Pool{
		opts:        opts.withDefaults(),
		enabled:     true,
		buckets:     make(map[string]*bucket),
		closeCtx:    ctx,
		closeCancel: cancel,
	}
}

func newDefaultPool() *Pool {
	return &Pool{
		opts:    Options{}.withDefaults(),
		enabled: false,
		buckets: make(map[string]*bucket),
	}
}

// DefaultPool is the process-wide pool used by shll binary wrappers.
// It starts disabled so short-lived CLI commands and unit tests default to
// direct cold exec.CommandContext without worker-spawn overhead.
var DefaultPool = newDefaultPool()

// EnableDefaultPool enables warm worker pooling on DefaultPool (called by `xk serve`).
func EnableDefaultPool() {
	DefaultPool.enable()
}

// CloseDefaultPool closes all warm workers in DefaultPool and disables pooling
// (called by `xk serve` on graceful shutdown).
func CloseDefaultPool() error {
	return DefaultPool.Close()
}

func (p *Pool) enable() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.enabled = true
	p.closed = false
	if p.closeCtx == nil || p.closeCtx.Err() != nil {
		p.closeCtx, p.closeCancel = context.WithCancel(context.Background())
	}
	p.ensureReaperLocked()
}

func (p *Pool) isActive() bool {
	p.mu.Lock()
	active := p.enabled && !p.closed
	p.mu.Unlock()
	return active
}

func (p *Pool) getBucket(binary string) (*bucket, context.Context, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.enabled || p.closed {
		return nil, nil, false
	}
	p.ensureReaperLocked()
	b, ok := p.buckets[binary]
	if !ok {
		b = newBucket()
		p.buckets[binary] = b
	}
	return b, p.closeCtx, true
}

func (p *Pool) ensureReaperLocked() {
	if p.reapRunning {
		return
	}
	interval := p.opts.IdleTimeout / 2
	if interval > 30*time.Second {
		interval = 30 * time.Second
	}
	if interval < 10*time.Millisecond {
		interval = 10 * time.Millisecond
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	p.reapStop = stop
	p.reapDone = done
	p.reapRunning = true
	go p.reapLoop(interval, stop, done)
}

func (p *Pool) reapLoop(interval time.Duration, stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case now := <-ticker.C:
			p.reapIdle(now)
		}
	}
}

func (p *Pool) reapIdle(now time.Time) {
	p.mu.Lock()
	buckets := make([]*bucket, 0, len(p.buckets))
	for _, b := range p.buckets {
		buckets = append(buckets, b)
	}
	p.mu.Unlock()

	var expired []*worker
	for _, b := range buckets {
		b.mu.Lock()
		if len(b.idle) > 0 {
			keep := b.idle[:0]
			bucketExpired := false
			for _, w := range b.idle {
				if now.Sub(w.idleSince()) >= p.opts.IdleTimeout {
					expired = append(expired, w)
					b.active--
					bucketExpired = true
				} else {
					keep = append(keep, w)
				}
			}
			for i := len(keep); i < len(b.idle); i++ {
				b.idle[i] = nil
			}
			b.idle = keep
			if bucketExpired {
				b.notifyWaitersLocked()
			}
		}
		b.mu.Unlock()
	}

	for _, w := range expired {
		w.closeGraceful(p.opts.WaitDelay)
		p.wg.Done()
	}
}

// Run executes Call using a warm `--stdio` worker when available, or falls
// back to cold `exec.CommandContext` when the pool is disabled/closed, Call.Env
// is non-empty, the command invokes `serve`, or the binary does not support
// `serve --stdio`.
func (p *Pool) Run(parent context.Context, c Call) (Result, error) {
	resolvedPath, id, err := resolveBinary(c.Binary)
	if err != nil {
		return Result{}, err
	}

	reqCtx := parent
	var reqCancel context.CancelFunc
	if c.Timeout > 0 {
		reqCtx, reqCancel = context.WithTimeout(parent, c.Timeout)
		defer reqCancel()
	}
	coldCall := c
	coldCall.Timeout = 0

	if len(c.Env) > 0 || (len(c.Args) > 0 && c.Args[0] == "serve") {
		return runCold(reqCtx, resolvedPath, coldCall, p.opts.WaitDelay)
	}

	for {
		b, closeCtx, active := p.getBucket(c.Binary)
		if !active {
			return runCold(reqCtx, resolvedPath, coldCall, p.opts.WaitDelay)
		}

		w, shouldSpawn, coldFallback, waitCh := p.acquireSlot(b, id)
		if coldFallback {
			return runCold(reqCtx, resolvedPath, coldCall, p.opts.WaitDelay)
		}

		if w != nil {
			res, healthy, runErr := w.run(reqCtx, c)
			p.releaseWorker(b, w, healthy)
			return res, runErr
		}

		if shouldSpawn {
			spawnCtx, spawnCancel := mergeCancel(reqCtx, closeCtx)
			newW, spawnErr := spawnWorker(spawnCtx, resolvedPath, id, p.opts.HandshakeTimeout, p.opts.WaitDelay)
			spawnCancel()
			if spawnErr != nil {
				p.wg.Done()
				p.finishFailedSpawn(b, id, errors.Is(spawnErr, errHandshakeFailed))
				if reqCtx.Err() == nil && (errors.Is(spawnErr, errHandshakeFailed) || !p.isActive()) {
					return runCold(reqCtx, resolvedPath, coldCall, p.opts.WaitDelay)
				}
				return Result{}, spawnErr
			}

			usable := p.registerSpawnedWorker(b, newW, id)
			if !usable {
				newW.closeGraceful(p.opts.WaitDelay)
				p.wg.Done()
				p.decrementActive(b)
				// Re-evaluate against the latest pool/identity state (cold fallback if closed, or respawn for new identity).
				if !p.isActive() {
					return runCold(reqCtx, resolvedPath, coldCall, p.opts.WaitDelay)
				}
				resolvedPath, id, err = resolveBinary(c.Binary)
				if err != nil {
					return Result{}, err
				}
				continue
			}

			res, healthy, runErr := newW.run(reqCtx, c)
			p.releaseWorker(b, newW, healthy)
			return res, runErr
		}

		// All MaxWorkersPerBinary slots are busy; wait for a freed slot or cancellation.
		select {
		case <-waitCh:
			if err := reqCtx.Err(); err != nil {
				return Result{}, err
			}
		case <-reqCtx.Done():
			return Result{}, reqCtx.Err()
		}
	}
}

func (p *Pool) acquireSlot(b *bucket, id Identity) (w *worker, shouldSpawn bool, coldFallback bool, waitCh <-chan struct{}) {
	// Lock pool briefly when reserving a spawn slot so Pool.Close's wg.Wait
	// cannot race with wg.Add(1).
	var staleIdle []*worker

	b.mu.Lock()
	if b.hasIdentity && !b.identity.Equal(id) {
		staleIdle = append(staleIdle, b.idle...)
		b.active -= len(b.idle)
		b.idle = nil
		for inW := range b.inFlight {
			inW.markStale()
		}
		b.unsupported = false
		b.identity = id
		b.notifyWaitersLocked()
	} else if !b.hasIdentity {
		b.identity = id
		b.hasIdentity = true
	}

	if b.unsupported {
		b.mu.Unlock()
		p.closeStaleWorkers(staleIdle)
		return nil, false, true, nil
	}

	if n := len(b.idle); n > 0 {
		if !p.isActive() {
			b.mu.Unlock()
			p.closeStaleWorkers(staleIdle)
			return nil, false, true, nil
		}
		w = b.idle[n-1]
		b.idle[n-1] = nil
		b.idle = b.idle[:n-1]
		b.inFlight[w] = struct{}{}
		b.mu.Unlock()
		p.closeStaleWorkers(staleIdle)
		return w, false, false, nil
	}

	if b.active < p.opts.MaxWorkersPerBinary {
		p.mu.Lock()
		if !p.enabled || p.closed {
			p.mu.Unlock()
			b.mu.Unlock()
			p.closeStaleWorkers(staleIdle)
			return nil, false, true, nil
		}
		p.wg.Add(1)
		p.mu.Unlock()
		b.active++
		b.mu.Unlock()
		p.closeStaleWorkers(staleIdle)
		return nil, true, false, nil
	}

	waitCh = b.waitChanLocked()
	b.mu.Unlock()
	p.closeStaleWorkers(staleIdle)
	return nil, false, false, waitCh
}

func (p *Pool) closeStaleWorkers(workers []*worker) {
	for _, w := range workers {
		w.closeGraceful(p.opts.WaitDelay)
		p.wg.Done()
	}
}

func (p *Pool) finishFailedSpawn(b *bucket, id Identity, markUnsupported bool) {
	b.mu.Lock()
	b.active--
	if markUnsupported && b.hasIdentity && b.identity.Equal(id) {
		b.unsupported = true
	}
	b.notifyWaitersLocked()
	b.mu.Unlock()
}

func (p *Pool) registerSpawnedWorker(b *bucket, w *worker, id Identity) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !p.isActive() || !b.identity.Equal(id) {
		return false
	}
	b.inFlight[w] = struct{}{}
	return true
}

func (p *Pool) decrementActive(b *bucket) {
	b.mu.Lock()
	b.active--
	b.notifyWaitersLocked()
	b.mu.Unlock()
}

func (p *Pool) releaseWorker(b *bucket, w *worker, healthy bool) {
	if !healthy {
		// w.run already called killAndWait() on unhealthy workers.
		p.wg.Done()
		b.mu.Lock()
		delete(b.inFlight, w)
		b.active--
		b.notifyWaitersLocked()
		b.mu.Unlock()
		return
	}

	b.mu.Lock()
	delete(b.inFlight, w)
	discard := w.isStale() || !b.identity.Equal(w.identity) || !p.isActive()
	if discard {
		b.active--
		b.notifyWaitersLocked()
		b.mu.Unlock()
		w.closeGraceful(p.opts.WaitDelay)
		p.wg.Done()
		return
	}
	b.idle = append(b.idle, w)
	b.notifyWaitersLocked()
	b.mu.Unlock()
}

// Close stops the idle reaper, closes all idle workers, terminates any
// in-flight workers, and waits until all worker subprocesses have exited.
func (p *Pool) Close() error {
	p.mu.Lock()
	p.enabled = false
	p.closed = true
	if p.closeCancel != nil {
		p.closeCancel()
	}
	reapRunning := p.reapRunning
	reapStop := p.reapStop
	reapDone := p.reapDone
	p.reapRunning = false
	p.reapStop = nil
	p.reapDone = nil

	buckets := make([]*bucket, 0, len(p.buckets))
	for _, b := range p.buckets {
		buckets = append(buckets, b)
	}
	p.buckets = make(map[string]*bucket)
	p.mu.Unlock()

	if reapRunning && reapStop != nil {
		close(reapStop)
		<-reapDone
	}

	var idleToClose []*worker
	for _, b := range buckets {
		b.mu.Lock()
		idleToClose = append(idleToClose, b.idle...)
		b.active -= len(b.idle)
		b.idle = nil
		for w := range b.inFlight {
			w.markStale()
			w.abort()
		}
		b.notifyWaitersLocked()
		b.mu.Unlock()
	}

	for _, w := range idleToClose {
		w.closeGraceful(p.opts.WaitDelay)
		p.wg.Done()
	}

	p.wg.Wait()
	return nil
}

func mergeCancel(parent context.Context, stopCtx context.Context) (context.Context, context.CancelFunc) {
	if stopCtx == nil {
		return context.WithCancel(parent)
	}
	ctx, cancel := context.WithCancel(parent)
	stop := context.AfterFunc(stopCtx, cancel)
	return ctx, func() {
		stop()
		cancel()
	}
}
