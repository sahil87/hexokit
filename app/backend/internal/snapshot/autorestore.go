package snapshot

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"hexokit/internal/fsatomic"
)

const (
	// Dot-prefixed so Store.List skips it and valid tmux server names
	// (which forbid dots) can never collide with it.
	autorestoreStateFile            = ".autorestore.json"
	defaultAutorestoreServerTimeout = 45 * time.Second
)

// AutorestoreState records the most recent boot on which RunAutorestoreOnBoot
// ran, written before any restores start so a mid-restore crash never loops
// on the same boot.
type AutorestoreState struct {
	BootID      string    `json:"bootId"`
	AttemptedAt time.Time `json:"attemptedAt"`
	Restored    []string  `json:"restored,omitempty"`
	Failed      []string  `json:"failed,omitempty"`
}

// AutorestoreOptions configures RunAutorestoreOnBoot.
type AutorestoreOptions struct {
	Enabled          bool
	AutostartEnabled bool
	CurrentBootID    string
	Store            *Store
	LiveServers      []string
	PerServerTimeout time.Duration // defaults to 45s when <= 0
	RestoreFn        func(ctx context.Context, server string, snap *Snapshot, ropts RestoreOptions) (*Report, error)
	Logger           *slog.Logger
}

// AutorestoreSummary reports whether boot autorestore ran or why it skipped,
// plus which cohort servers succeeded or failed.
type AutorestoreSummary struct {
	Skipped  string
	Restored []string
	Failed   []string
}

func (s *Store) autorestoreStatePath() string {
	return filepath.Join(s.dir, autorestoreStateFile)
}

// LoadAutorestoreState reads .autorestore.json. Missing file returns (nil, nil).
func (s *Store) LoadAutorestoreState() (*AutorestoreState, error) {
	data, err := os.ReadFile(s.autorestoreStatePath())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var st AutorestoreState
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, fmt.Errorf("decode %s: %w", autorestoreStateFile, err)
	}
	return &st, nil
}

// WriteAutorestoreState atomically persists .autorestore.json.
func (s *Store) WriteAutorestoreState(state AutorestoreState) error {
	if err := os.MkdirAll(s.dir, dirMode); err != nil {
		return fmt.Errorf("write autorestore state: %w", err)
	}
	state.AttemptedAt = state.AttemptedAt.UTC()
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal autorestore state: %w", err)
	}
	if err := fsatomic.WriteFile(s.autorestoreStatePath(), data, fileMode); err != nil {
		return fmt.Errorf("write autorestore state: %w", err)
	}
	return nil
}

// RunAutorestoreOnBoot restores pre-shutdown cohort servers from
// .last-shutdown.json once per genuine OS reboot when both daemon.autorestore
// and OS autostart are enabled.
func RunAutorestoreOnBoot(ctx context.Context, opts AutorestoreOptions) AutorestoreSummary {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	restoreFn := opts.RestoreFn
	if restoreFn == nil {
		restoreFn = RestoreWithOptions
	}
	perServerTimeout := opts.PerServerTimeout
	if perServerTimeout <= 0 {
		perServerTimeout = defaultAutorestoreServerTimeout
	}

	if !opts.Enabled || !opts.AutostartEnabled {
		return AutorestoreSummary{Skipped: "disabled"}
	}
	if opts.Store == nil {
		return AutorestoreSummary{Skipped: "no-store"}
	}
	if strings.TrimSpace(opts.CurrentBootID) == "" {
		return AutorestoreSummary{Skipped: "unknown-boot-id"}
	}

	cohort, err := opts.Store.LoadShutdownCohort()
	if err != nil {
		logger.Warn("snapshot: load shutdown cohort for autorestore failed", "err", err)
		return AutorestoreSummary{Skipped: "empty-cohort"}
	}
	if cohort == nil || len(cohort.Servers) == 0 {
		return AutorestoreSummary{Skipped: "empty-cohort"}
	}
	if strings.TrimSpace(cohort.BootID) == "" || cohort.BootID == opts.CurrentBootID {
		return AutorestoreSummary{Skipped: "same-boot"}
	}

	prevState, err := opts.Store.LoadAutorestoreState()
	if err != nil {
		logger.Warn("snapshot: corrupt autorestore state ignored", "err", err)
		prevState = nil
	}
	if prevState != nil && prevState.BootID == opts.CurrentBootID {
		return AutorestoreSummary{Skipped: "already-attempted"}
	}

	// Persist the per-boot attempt marker before starting any restore so a
	// crash or daemon restart mid-restore never retries on the same boot.
	attemptedAt := time.Now().UTC()
	if err := opts.Store.WriteAutorestoreState(AutorestoreState{
		BootID:      opts.CurrentBootID,
		AttemptedAt: attemptedAt,
	}); err != nil {
		logger.Warn("snapshot: write pre-restore boot marker failed", "err", err)
	}

	liveSet := make(map[string]bool, len(opts.LiveServers))
	for _, srv := range opts.LiveServers {
		liveSet[srv] = true
	}

	var restored []string
	var failed []string
	for i, server := range cohort.Servers {
		if ctx.Err() != nil {
			failed = append(failed, cohort.Servers[i:]...)
			break
		}
		if liveSet[server] {
			if rerr := opts.Store.RemoveFromShutdownCohort(server); rerr != nil {
				logger.Warn("snapshot: remove live server from shutdown cohort failed", "server", server, "err", rerr)
			}
			continue
		}
		snap, lerr := opts.Store.LoadLatest(server)
		if lerr != nil || snap == nil {
			logger.Warn("snapshot: autorestore snapshot unavailable", "server", server, "err", lerr)
			failed = append(failed, server)
			continue
		}

		srvCtx, cancel := context.WithTimeout(ctx, perServerTimeout)
		_, rerr := restoreFn(srvCtx, server, snap, RestoreOptions{ResumeAgents: true})
		cancel()
		if rerr != nil {
			// Retain server in .last-shutdown.json so Host Overview RECOVERY
			// still offers manual inspection/retry.
			logger.Warn("snapshot: autorestore workspace failed", "server", server, "err", rerr)
			failed = append(failed, server)
			continue
		}

		if rmErr := opts.Store.RemoveFromShutdownCohort(server); rmErr != nil {
			logger.Warn("snapshot: remove autorestored server from shutdown cohort failed", "server", server, "err", rmErr)
		}
		restored = append(restored, server)
		logger.Info("snapshot: autorestored workspace on boot", "server", server)
	}

	if err := opts.Store.WriteAutorestoreState(AutorestoreState{
		BootID:      opts.CurrentBootID,
		AttemptedAt: attemptedAt,
		Restored:    restored,
		Failed:      failed,
	}); err != nil {
		logger.Warn("snapshot: write final autorestore state failed", "err", err)
	}

	return AutorestoreSummary{
		Restored: restored,
		Failed:   failed,
	}
}
