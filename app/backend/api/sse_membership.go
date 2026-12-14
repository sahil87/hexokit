package api

import (
	"context"
	"log/slog"
	"maps"
	"time"

	"hexokit/internal/tmux"
	"hexokit/internal/validate"
)

type socketInventory interface {
	SocketInventory() (names, changedNames map[string]bool, changed <-chan struct{})
}

type managedSocketCheck func(context.Context, string) (bool, error)

// A periodic tick refreshes every name. Socket events and explicit requests
// only probe affected names so a stale file waits for the periodic check.
func (h *sseHub) watchManagedSockets(ctx context.Context, source socketInventory, isManaged managedSocketCheck, interval time.Duration) {
	h.mu.Lock()
	h.managedProbeRequests = make(map[string]bool)
	h.mu.Unlock()

	names, changedNames, changed := source.SocketInventory()
	managed := make(map[string]bool)
	full := true
	var ticker *time.Ticker
	var tick <-chan time.Time
	defer func() {
		if ticker != nil {
			ticker.Stop()
		}
	}()
	for ctx.Err() == nil {
		if len(names) != 0 || changed == nil {
			if ticker == nil {
				ticker = time.NewTicker(interval)
				tick = ticker.C
			}
		} else if ticker != nil {
			ticker.Stop()
			ticker, tick = nil, nil
		}

		awaiting, requested := h.takeManagedProbeRequests()
		probed := names
		next := maps.Clone(managed)
		for name := range names {
			if full || changedNames[name] || requested[name] || awaiting[name] {
				if probeManagedServer(ctx, name, managed[name], isManaged) {
					next[name] = true
				} else {
					delete(next, name)
				}
			}
		}
		if ctx.Err() != nil {
			return
		}

		// Keep completed probes for names still present. Save the new
		// notifications for the next pass even if they arrived during a probe.
		resampled := false
		select {
		case <-changed:
			names, changedNames, changed = source.SocketInventory()
			resampled = true
		default:
		}
		for name := range next {
			if !names[name] {
				delete(next, name)
			}
		}
		for name := range awaiting {
			if names[name] && !probed[name] {
				delete(awaiting, name) // A newly appeared name still needs its probe.
			}
		}
		h.updateManagedServers(next, awaiting)
		managed = next
		full = false
		if resampled {
			select {
			case <-tick:
				full = true
			default:
			}
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-changed:
		case <-h.managedRefresh:
		case <-tick:
			full = true
		}
		names, changedNames, changed = source.SocketInventory()
	}
}

func probeManagedServer(ctx context.Context, name string, previouslyManaged bool, isManaged managedSocketCheck) bool {
	if tmux.IsTestServerName(name) || validate.ValidateServerName(name) != "" || !tmux.ServerAllowed(name) {
		return false
	}
	ok, err := isManaged(ctx, name)
	if err != nil {
		slog.Debug("SSE: read managed server mark", "server", name, "err", err)
		return !tmux.IsServerGone(err) && previouslyManaged
	}
	return ok
}

func (h *sseHub) takeManagedProbeRequests() (awaiting, requested map[string]bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	select {
	case <-h.managedRefresh:
	default:
	}
	awaiting = maps.Clone(h.awaitingManagedProbe)
	requested = h.managedProbeRequests
	h.managedProbeRequests = make(map[string]bool)
	return awaiting, requested
}

func (h *sseHub) refreshManagedSocket(server string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.managedProbeRequests != nil {
		h.managedProbeRequests[server] = true
		h.signalManagedRefresh()
	}
}

func (h *sseHub) signalManagedRefresh() {
	select {
	case h.managedRefresh <- struct{}{}:
	default:
	}
}

// updateManagedServers publishes the watcher's classification and releases
// the names that were waiting for this pass to recheck them.
func (h *sseHub) updateManagedServers(managed, checked map[string]bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	previous := h.managedServers
	h.managedServers = managed
	for name := range h.departedManagedServers {
		if managed[name] {
			delete(h.departedManagedServers, name)
		}
	}
	for name := range previous {
		if !managed[name] {
			h.departedManagedServers[name] = true
			h.reapDepartedServerLocked(name)
		}
	}
	for name := range checked {
		delete(h.awaitingManagedProbe, name)
	}
	if !maps.Equal(previous, managed) || len(checked) != 0 {
		h.wakeMembership()
	}
}

func (h *sseHub) inPollSetLocked(server string) bool {
	return !h.awaitingManagedProbe[server] && (h.managedServers[server] || len(h.clients[server]) != 0)
}

func (h *sseHub) pollSet() map[string]bool {
	h.mu.RLock()
	defer h.mu.RUnlock()

	servers := make(map[string]bool, len(h.clients)+len(h.managedServers))
	for server := range h.clients {
		if h.inPollSetLocked(server) {
			servers[server] = true
		}
	}
	for server := range h.managedServers {
		if h.inPollSetLocked(server) {
			servers[server] = true
		}
	}
	return servers
}
