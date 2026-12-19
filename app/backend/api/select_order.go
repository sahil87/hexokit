package api

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// maxTrackedSelectClients bounds per-server client sequence tracking memory.
	maxTrackedSelectClients = 256
	// maxSelectClientIDLen caps untrusted clientId length from POST /select bodies.
	maxSelectClientIDLen = 128
)

type serverSelectState struct {
	mu           sync.Mutex
	rev          atomic.Uint64
	clientSeq    map[string]uint64
	clientOrder  []string
}

// selectCoordinator serializes per-server window-selection mutations, drops
// out-of-order delayed POST /select requests from the same browser tab, and
// issues a monotonic per-server selection revision scoped to this daemon boot
// (`epoch`). Pure in-memory coordination — zero disk state (Constitution §II).
type selectCoordinator struct {
	epoch string

	mu      sync.RWMutex
	servers map[string]*serverSelectState
}

func newSelectCoordinator() *selectCoordinator {
	var raw [8]byte
	epoch := ""
	if _, err := rand.Read(raw[:]); err == nil {
		epoch = hex.EncodeToString(raw[:])
	} else {
		epoch = fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return &selectCoordinator{
		epoch:   epoch,
		servers: make(map[string]*serverSelectState),
	}
}

func (c *selectCoordinator) Epoch() string {
	return c.epoch
}

func (c *selectCoordinator) serverState(server string) *serverSelectState {
	c.mu.RLock()
	st := c.servers[server]
	c.mu.RUnlock()
	if st != nil {
		return st
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if st = c.servers[server]; st != nil {
		return st
	}
	st = &serverSelectState{
		clientSeq: make(map[string]uint64),
	}
	c.servers[server] = st
	return st
}

// CurrentRev returns the latest committed selection revision for server.
// Lock-free on the hot poll path so SSE snapshot capture never blocks on an
// in-flight selectWindow mutation.
func (c *selectCoordinator) CurrentRev(server string) uint64 {
	c.mu.RLock()
	st := c.servers[server]
	c.mu.RUnlock()
	if st == nil {
		return 0
	}
	return st.rev.Load()
}

// DeleteServer removes per-server selection tracking state when a tmux server
// is reaped so ephemeral servers do not accumulate over long daemon lifetimes.
func (c *selectCoordinator) DeleteServer(server string) {
	c.mu.Lock()
	delete(c.servers, server)
	c.mu.Unlock()
}

// Run executes fn under the server's selection mutex unless (clientID, clientSeq)
// is strictly older than a request already processed for that client. On success,
// the server's selection revision advances AFTER fn completes so any SSE poll
// that started before fn finished carries a strictly smaller revision.
func (c *selectCoordinator) Run(
	server, clientID string,
	clientSeq uint64,
	fn func() (string, error),
) (activeWindow string, rev uint64, epoch string, superseded bool, err error) {
	if len(clientID) > maxSelectClientIDLen {
		clientID = clientID[:maxSelectClientIDLen]
	}
	st := c.serverState(server)
	st.mu.Lock()
	defer st.mu.Unlock()

	if clientID != "" && clientSeq > 0 {
		if prev, ok := st.clientSeq[clientID]; ok && clientSeq < prev {
			return "", st.rev.Load(), c.epoch, true, nil
		}
	}

	activeWindow, err = fn()
	if err != nil {
		return "", st.rev.Load(), c.epoch, false, err
	}

	if clientID != "" && clientSeq > 0 {
		if _, exists := st.clientSeq[clientID]; !exists {
			if len(st.clientOrder) >= maxTrackedSelectClients {
				evict := st.clientOrder[0]
				st.clientOrder = st.clientOrder[1:]
				delete(st.clientSeq, evict)
			}
			st.clientOrder = append(st.clientOrder, clientID)
		}
		st.clientSeq[clientID] = clientSeq
	}

	rev = st.rev.Add(1)
	return activeWindow, rev, c.epoch, false, nil
}
