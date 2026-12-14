package snapshot

import (
	"log/slog"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"rk/internal/gigfacts"
)

// Offer is one restorable server: a member of the pre-shutdown active cohort
// (or, before cohort tracking is initialized, a lingering live-latest
// snapshot) whose server has no live tmux socket. The JSON shape is a shared
// contract with the frontend recovery section — it carries the full stored
// layout tree inline so a row expansion needs no second request.
type Offer struct {
	Server         string         `json:"server"`
	TakenAt        time.Time      `json:"takenAt"`
	ShutdownAt     *time.Time     `json:"shutdownAt,omitempty"`
	SessionCount   int            `json:"sessionCount"`
	WindowCount    int            `json:"windowCount"`
	ResumableCount int            `json:"resumableCount"`
	Sessions       []OfferSession `json:"sessions"`
}

// OfferSession is one stored session inside an Offer.
type OfferSession struct {
	Name    string        `json:"name"`
	Color   string        `json:"color,omitempty"`
	Windows []OfferWindow `json:"windows"`
}

// OfferAgentSession describes a captured agent conversation on a pane inside
// an OfferWindow.
type OfferAgentSession struct {
	CLI       string `json:"cli"`
	Ref       string `json:"ref"`
	Resumable bool   `json:"resumable"`
}

// OfferWindow is one stored window inside an Offer.
type OfferWindow struct {
	Index     int    `json:"index"`
	Name      string `json:"name"`
	PaneCount int    `json:"paneCount"`
	// Commands lists the recorded per-pane former commands in pane-index order
	// (empty commands omitted). Informational only — never relaunched.
	Commands []string `json:"commands"`
	// AgentSessions lists valid captured @rk_pane_agent_session references in
	// pane-index order.
	AgentSessions []OfferAgentSession `json:"agentSessions,omitempty"`
	// Resumable is true when any pane carries a resumable AgentSession (or,
	// for pre-upgrade snapshots without AgentSessions, a resumable Command).
	Resumable bool `json:"resumable"`
}

// infraServerName mirrors the frontend isInfraServer idiom (exact `rk-daemon`,
// any `rk-test-` prefix) plus the daemon-sibling session names, excluded
// defensively as names: infrastructure servers never produce recovery offers.
// `rk-test-*` sockets never snapshot at all (snapshotter scope), so the prefix
// rule is a second line of defense.
func infraServerName(name string) bool {
	switch name {
	case "rk-daemon", "rk-jobs", "rk-code-server", "rk-remotes":
		return true
	}
	return strings.HasPrefix(name, "rk-test-")
}

// resumableCommand is the daemon-applied predicate behind OfferWindow.Resumable
// for legacy command-only snapshots: whether a recorded pane command names a
// CLI that can resume a chat.
var resumableCommand atomic.Pointer[func(string) bool]

// resumableCLI is the daemon/CLI-applied predicate (from gigfacts.CanResume)
// reporting whether a CLI name (the prefix before `:` in AgentSession) can
// resume a chat.
var resumableCLI atomic.Pointer[func(string) bool]

// SetResumableCommand installs the resumable-command predicate. Passing nil
// uninstalls it. Safe to call concurrently with offer builds.
func SetResumableCommand(f func(string) bool) {
	if f == nil {
		resumableCommand.Store(nil)
		return
	}
	resumableCommand.Store(&f)
}

// SetResumableCLI installs the resumable-CLI predicate (gigfacts.CanResume).
// Passing nil uninstalls it. Safe to call concurrently with offer builds and
// restores.
func SetResumableCLI(f func(string) bool) {
	if f == nil {
		resumableCLI.Store(nil)
		return
	}
	resumableCLI.Store(&f)
}

// offersResumable reports whether the installed predicate names command
// resumable; an uninstalled predicate names nothing.
func offersResumable(command string) bool {
	if p := resumableCommand.Load(); p != nil {
		return (*p)(command)
	}
	return false
}

// cliResumable reports whether the installed CLI predicate names cli
// resumable; an uninstalled predicate names nothing.
func cliResumable(cli string) bool {
	if p := resumableCLI.Load(); p != nil {
		return (*p)(cli)
	}
	return false
}

// RestorableOffers derives the restorable-offer set:
//   - When .last-shutdown.json exists, returns ONLY its non-live, non-infra
//     members (carrying ShutdownAt).
//   - When .last-shutdown.json is absent and .active.json exists, returns []
//     (no shutdown cohort pending).
//   - When neither cohort manifest exists (bare Store or pre-upgrade first
//     boot), preserves the legacy lingering-live-latest behavior.
func (s *Store) RestorableOffers(liveServers []string) ([]Offer, error) {
	live := make(map[string]bool, len(liveServers))
	for _, name := range liveServers {
		live[name] = true
	}

	shutdown, err := s.LoadShutdownCohort()
	if err != nil {
		slog.Warn("snapshot: corrupt shutdown cohort ignored in RestorableOffers", "err", err)
		shutdown = nil
	}
	if shutdown != nil && len(shutdown.Servers) > 0 {
		offers := []Offer{}
		for _, srv := range shutdown.Servers {
			if live[srv] || infraServerName(srv) {
				continue
			}
			snap, err := s.LoadLatest(srv)
			if err != nil {
				return nil, err
			}
			if snap == nil || snap.DiedAt != nil {
				continue
			}
			shutdownAt := shutdown.ShutdownAt
			if shutdownAt.IsZero() {
				shutdownAt = snap.TakenAt
			}
			offers = append(offers, buildOffer(snap, &shutdownAt))
		}
		sort.Slice(offers, func(i, j int) bool {
			if !offers[i].TakenAt.Equal(offers[j].TakenAt) {
				return offers[i].TakenAt.After(offers[j].TakenAt)
			}
			return offers[i].Server < offers[j].Server
		})
		return offers, nil
	}

	if s.HasActiveCohort() {
		return []Offer{}, nil
	}

	entries, err := s.List("")
	if err != nil {
		return nil, err
	}

	offers := []Offer{}
	for _, e := range entries {
		if e.DiedAt != nil || live[e.Server] || infraServerName(e.Server) {
			continue
		}
		snap, err := s.LoadLatest(e.Server)
		if err != nil {
			return nil, err
		}
		if snap == nil {
			// Raced removal between List and Load (a concurrent tombstone) —
			// the server no longer qualifies.
			continue
		}
		offers = append(offers, buildOffer(snap, nil))
	}
	return offers, nil
}

// buildOffer renders a snapshot into the offer payload, including the full
// layout tree. Slices are always non-nil so the wire form is `[]`, never null.
func buildOffer(snap *Snapshot, shutdownAt *time.Time) Offer {
	offer := Offer{
		Server:       snap.Server,
		TakenAt:      snap.TakenAt,
		ShutdownAt:   shutdownAt,
		SessionCount: snap.SessionCount(),
		WindowCount:  snap.WindowCount(),
		Sessions:     []OfferSession{},
	}
	for _, sess := range snap.Sessions {
		offerSess := OfferSession{Name: sess.Name, Color: sess.Color, Windows: []OfferWindow{}}
		windows := append([]Window(nil), sess.Windows...)
		sort.Slice(windows, func(i, j int) bool { return windows[i].Index < windows[j].Index })
		for _, win := range windows {
			ow := OfferWindow{
				Index:     win.Index,
				Name:      win.Name,
				PaneCount: len(win.Panes),
				Commands:  []string{},
			}
			for _, p := range win.Panes {
				if p.Command != "" {
					ow.Commands = append(ow.Commands, p.Command)
					if offersResumable(p.Command) {
						ow.Resumable = true
					}
				}
				if p.AgentSession != "" && gigfacts.ValidChatRef(p.AgentSession) {
					cli, _, _ := strings.Cut(p.AgentSession, ":")
					resumable := cliResumable(cli)
					ow.AgentSessions = append(ow.AgentSessions, OfferAgentSession{
						CLI:       cli,
						Ref:       p.AgentSession,
						Resumable: resumable,
					})
					if resumable {
						ow.Resumable = true
						offer.ResumableCount++
					}
				}
			}
			offerSess.Windows = append(offerSess.Windows, ow)
		}
		offer.Sessions = append(offer.Sessions, offerSess)
	}
	return offer
}
