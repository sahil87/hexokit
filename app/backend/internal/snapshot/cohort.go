package snapshot

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"hexokit/internal/fsatomic"
)

const (
	// Dot-prefixed cohort manifests live inside Store.dir alongside {server}.json.
	// validate.ValidateServerName forbids dots, so these filenames can never
	// collide with any tmux server name, and Store.List skips dot-prefixed files.
	activeCohortFile   = ".active.json"
	shutdownCohortFile = ".last-shutdown.json"
)

// ActiveCohort records the set of covered, non-infra, non-ephemeral tmux
// servers currently holding >= 1 user-facing session.
type ActiveCohort struct {
	BootID    string    `json:"bootId"`
	UpdatedAt time.Time `json:"updatedAt"`
	Servers   []string  `json:"servers"`
}

// ShutdownCohort records the sealed cohort of servers that were active right
// before the most recent shutdown / mass server death.
type ShutdownCohort struct {
	BootID     string    `json:"bootId"`
	ShutdownAt time.Time `json:"shutdownAt"`
	Servers    []string  `json:"servers"`
}

func (s *Store) activeCohortPath() string {
	return filepath.Join(s.dir, activeCohortFile)
}

func (s *Store) shutdownCohortPath() string {
	return filepath.Join(s.dir, shutdownCohortFile)
}

func normalizeCohortServers(servers []string) []string {
	seen := make(map[string]bool, len(servers))
	out := make([]string, 0, len(servers))
	for _, srv := range servers {
		srv = strings.TrimSpace(srv)
		if srv == "" || infraServerName(srv) || seen[srv] {
			continue
		}
		seen[srv] = true
		out = append(out, srv)
	}
	sort.Strings(out)
	return out
}

// HasActiveCohort reports whether .active.json exists on disk.
func (s *Store) HasActiveCohort() bool {
	_, err := os.Stat(s.activeCohortPath())
	return err == nil
}

// LoadActiveCohort reads .active.json. Missing file returns (nil, nil).
func (s *Store) LoadActiveCohort() (*ActiveCohort, error) {
	data, err := os.ReadFile(s.activeCohortPath())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var c ActiveCohort
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("decode %s: %w", activeCohortFile, err)
	}
	c.Servers = normalizeCohortServers(c.Servers)
	return &c, nil
}

// WriteActiveCohort atomically writes .active.json.
func (s *Store) WriteActiveCohort(bootID string, updatedAt time.Time, servers []string) error {
	if err := os.MkdirAll(s.dir, dirMode); err != nil {
		return fmt.Errorf("write active cohort: %w", err)
	}
	c := ActiveCohort{
		BootID:    bootID,
		UpdatedAt: updatedAt.UTC(),
		Servers:   normalizeCohortServers(servers),
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal active cohort: %w", err)
	}
	if err := fsatomic.WriteFile(s.activeCohortPath(), data, fileMode); err != nil {
		return fmt.Errorf("write active cohort: %w", err)
	}
	return nil
}

// LoadShutdownCohort reads .last-shutdown.json. Missing file returns (nil, nil).
func (s *Store) LoadShutdownCohort() (*ShutdownCohort, error) {
	data, err := os.ReadFile(s.shutdownCohortPath())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var c ShutdownCohort
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("decode %s: %w", shutdownCohortFile, err)
	}
	c.Servers = normalizeCohortServers(c.Servers)
	return &c, nil
}

// WriteShutdownCohort atomically writes .last-shutdown.json, or removes it
// when c is nil or has zero servers.
func (s *Store) WriteShutdownCohort(c *ShutdownCohort) error {
	if c == nil || len(normalizeCohortServers(c.Servers)) == 0 {
		if err := os.Remove(s.shutdownCohortPath()); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove shutdown cohort: %w", err)
		}
		return nil
	}
	if err := os.MkdirAll(s.dir, dirMode); err != nil {
		return fmt.Errorf("write shutdown cohort: %w", err)
	}
	clean := ShutdownCohort{
		BootID:     c.BootID,
		ShutdownAt: c.ShutdownAt.UTC(),
		Servers:    normalizeCohortServers(c.Servers),
	}
	data, err := json.MarshalIndent(clean, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal shutdown cohort: %w", err)
	}
	if err := fsatomic.WriteFile(s.shutdownCohortPath(), data, fileMode); err != nil {
		return fmt.Errorf("write shutdown cohort: %w", err)
	}
	return nil
}

// RemoveFromShutdownCohort removes server from .last-shutdown.json, deleting
// the manifest when no servers remain. Idempotent.
func (s *Store) RemoveFromShutdownCohort(server string) error {
	c, err := s.LoadShutdownCohort()
	if err != nil {
		return err
	}
	if c == nil {
		return nil
	}
	next := make([]string, 0, len(c.Servers))
	removed := false
	for _, srv := range c.Servers {
		if srv == server {
			removed = true
			continue
		}
		next = append(next, srv)
	}
	if !removed {
		return nil
	}
	c.Servers = next
	return s.WriteShutdownCohort(c)
}

// HasLegacyLingeringOffers reports whether the store holds any non-infra,
// non-tombstoned latest snapshot ({server}.json) — used to avoid dropping
// pre-upgrade reboot offers before .active.json tracking has been initialized.
func (s *Store) HasLegacyLingeringOffers() bool {
	entries, err := s.List("")
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.DiedAt == nil && !infraServerName(e.Server) {
			return true
		}
	}
	return false
}

// ReconcileOnStartup reconciles .active.json and .last-shutdown.json once at
// daemon startup right after initial socket enumeration and before Snapshotter
// starts ticking.
//
// When .active.json exists from the previous run:
//   - Every server in prevActive that is NOT in liveServers, not infra, and
//     still has a non-tombstoned {server}.json snapshot is sealed into
//     .last-shutdown.json.
//   - An existing non-empty .last-shutdown.json is preserved across subsequent
//     empty reboots when prevActive had no newly departed servers.
//   - Any other lingering non-live, non-tombstoned {server}.json absent from
//     the resulting .last-shutdown.json cohort is auto-tombstoned
//     (auditedKill: true) so closed workspaces and strays never resurface.
//   - .active.json is reset to the subset of prevActive still live on this boot.
func (s *Store) ReconcileOnStartup(liveServers []string, currentBootID string) error {
	now := time.Now().UTC()
	liveSet := make(map[string]bool, len(liveServers))
	for _, srv := range liveServers {
		liveSet[srv] = true
	}

	prevActive, err := s.LoadActiveCohort()
	if err != nil {
		slog.Warn("snapshot: corrupt active cohort ignored on startup", "err", err)
		prevActive = nil
	}
	if prevActive == nil {
		// Cohort tracking has not been initialized yet (brand-new install or
		// first boot after upgrading from an older binary). Do not tombstone
		// pre-upgrade snapshots or write an empty .active.json that would hide
		// pre-upgrade reboot offers.
		return nil
	}

	prevShutdown, err := s.LoadShutdownCohort()
	if err != nil {
		slog.Warn("snapshot: corrupt shutdown cohort ignored on startup", "err", err)
		prevShutdown = nil
	}

	var deadActive []string
	var stillLive []string
	for _, srv := range prevActive.Servers {
		if infraServerName(srv) {
			continue
		}
		if liveSet[srv] {
			stillLive = append(stillLive, srv)
			continue
		}
		latest, lerr := s.LoadLatest(srv)
		if lerr != nil {
			slog.Warn("snapshot: load latest during startup reconcile failed", "server", srv, "err", lerr)
			continue
		}
		if latest != nil && latest.DiedAt == nil {
			deadActive = append(deadActive, srv)
		}
	}

	var effectiveShutdown *ShutdownCohort
	if len(deadActive) > 0 {
		shutdownAt := prevActive.UpdatedAt
		if shutdownAt.IsZero() {
			shutdownAt = now
		}
		effectiveShutdown = &ShutdownCohort{
			BootID:     prevActive.BootID,
			ShutdownAt: shutdownAt,
			Servers:    deadActive,
		}
		if err := s.WriteShutdownCohort(effectiveShutdown); err != nil {
			return err
		}
	} else if prevShutdown != nil {
		// Preserve existing non-empty .last-shutdown.json across subsequent
		// reboots before any workspace becomes active, dropping only members
		// that are now live, infra, or no longer have a non-tombstoned latest.
		origLen := len(prevShutdown.Servers)
		var kept []string
		for _, srv := range prevShutdown.Servers {
			if liveSet[srv] || infraServerName(srv) {
				continue
			}
			latest, lerr := s.LoadLatest(srv)
			if lerr == nil && latest != nil && latest.DiedAt == nil {
				kept = append(kept, srv)
			}
		}
		if len(kept) > 0 {
			prevShutdown.Servers = kept
			effectiveShutdown = prevShutdown
		}
		if len(kept) != origLen || len(kept) == 0 {
			if err := s.WriteShutdownCohort(effectiveShutdown); err != nil {
				return err
			}
		}
	}

	cohortSet := map[string]bool{}
	if effectiveShutdown != nil {
		for _, srv := range effectiveShutdown.Servers {
			cohortSet[srv] = true
		}
	}

	// Auto-tombstone any lingering non-live {server}.json absent from the
	// resulting shutdown cohort.
	entries, err := s.List("")
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.DiedAt != nil || liveSet[e.Server] || infraServerName(e.Server) || cohortSet[e.Server] {
			continue
		}
		if _, terr := s.Tombstone(e.Server, now, true); terr != nil {
			slog.Warn("snapshot: auto-tombstone stray failed", "server", e.Server, "err", terr)
		}
	}

	// Reset .active.json for the current boot to only the still-live active
	// servers; Snapshotter will update it on its first tick.
	return s.WriteActiveCohort(currentBootID, now, stillLive)
}
