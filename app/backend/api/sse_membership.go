package api

import (
	"context"
	"log/slog"
	"maps"
	"time"

	"rk/internal/tmux"
	"rk/internal/validate"
)

type socketInventory interface {
	SocketInventory() (map[string]uint64, <-chan struct{})
}

type managedSocketCheck func(context.Context, string) (bool, error)

// The tmux managed mark can change without a control-mode event. Recheck on
// the safety interval while candidates exist, and on socket changes or adoption.
func (h *sseHub) watchManagedSockets(ctx context.Context, source socketInventory, isManaged managedSocketCheck, interval time.Duration) {
	var managed map[string]uint64
	for ctx.Err() == nil {
		live, changed := source.SocketInventory()
		// Retire missing identities before probing other sockets.
		h.updateManagedSockets(live, nil)
		h.mu.RLock()
		gone := maps.Clone(h.goneSockets)
		h.mu.RUnlock()
		next := classifyManagedSockets(ctx, live, managed, gone, isManaged)
		select {
		case <-ctx.Done():
			return
		case <-changed:
			continue // The checks may have spanned a socket replacement.
		default:
		}
		h.updateManagedSockets(live, next)
		managed = next

		var timer *time.Timer
		var retry <-chan time.Time
		if len(live) != 0 || changed == nil {
			timer = time.NewTimer(interval)
			retry = timer.C
		}
		select {
		case <-ctx.Done():
		case <-changed:
		case <-h.managedRefresh:
		case <-retry:
		}
		if timer != nil {
			timer.Stop()
		}
	}
}

func classifyManagedSockets(ctx context.Context, live, previous, gone map[string]uint64, isManaged managedSocketCheck) map[string]uint64 {
	managed := make(map[string]uint64)
	for name, id := range live {
		if gone[name] == id || tmux.IsTestServerName(name) || validate.ValidateServerName(name) != "" || !tmux.ServerAllowed(name) {
			continue
		}
		ok, err := isManaged(ctx, name)
		if err != nil {
			slog.Debug("SSE: read managed server mark", "server", name, "err", err)
			ok = previous[name] == id
		}
		if ok {
			managed[name] = id
		}
	}
	return managed
}

func (h *sseHub) refreshManagedSockets() {
	select {
	case h.managedRefresh <- struct{}{}:
	default:
	}
}

func (h *sseHub) updateManagedSockets(live, managed map[string]uint64) {
	h.mu.Lock()
	defer h.mu.Unlock()

	changed := false
	for name, id := range h.managedSocketIDs {
		if live[name] != id {
			delete(h.managedSocketIDs, name)
			delete(h.managedSockets, name)
			delete(h.goneSockets, name)
			h.retiringSockets[name] = true
			changed = true
		}
	}
	if managed != nil && !maps.Equal(h.managedSockets, managed) {
		h.managedSockets = maps.Clone(managed)
		maps.Copy(h.managedSocketIDs, managed)
		changed = true
	}
	if changed {
		h.wakeMembership()
	}
}

// h.mu protects the union, and retiring names stay out until the poll loop
// has folded the old unit and cleared its per-server state.
func (h *sseHub) inPollSetLocked(server string) bool {
	return !h.retiringSockets[server] && h.goneSockets[server] == 0 &&
		(h.managedSockets[server] != 0 || len(h.clients[server]) != 0)
}

func (h *sseHub) pollSet() map[string]bool {
	h.mu.RLock()
	defer h.mu.RUnlock()

	servers := make(map[string]bool, len(h.clients)+len(h.managedSockets))
	for server := range h.clients {
		if h.inPollSetLocked(server) {
			servers[server] = true
		}
	}
	for server := range h.managedSockets {
		if h.inPollSetLocked(server) {
			servers[server] = true
		}
	}
	return servers
}
