package coordinator

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// DecisionGrant binds exactly one reversible private scheduling decision.
// The digest is supplied by the owner when issuing the containing grant.
type DecisionGrant struct {
	Operation string `json:"operation"`
	ConfigSHA string `json:"config_sha256"`
	Fallback  string `json:"fallback,omitempty"`
	Deadline  string `json:"deadline,omitempty"`
}

func (d DecisionGrant) validate() error {
	if d == (DecisionGrant{}) {
		return nil
	}
	hash, err := hex.DecodeString(d.ConfigSHA)
	if !token.MatchString(d.Operation) || err != nil || len(hash) != sha256.Size || strings.ToLower(d.ConfigSHA) != d.ConfigSHA {
		return errors.New("decision requires an exact operation and owner-approved configuration SHA-256")
	}
	if d.Fallback == "" && d.Deadline == "" {
		return nil
	}
	if !priorityChoice(d.Fallback) {
		return errors.New("auto fallback must be first or later")
	}
	_, err = deadline(d.Deadline)
	return err
}

func priorityChoice(s string) bool { return s == "first" || s == "later" }

type temporaryMode struct {
	ID      string `json:"id"`
	Mode    string `json:"mode"`
	Expires string `json:"expires_at"`
}

type decisionRequest struct {
	ID         string `json:"id"`
	Generation uint64 `json:"generation"`
	Choice     string `json:"choice,omitempty"`
}

type priorityRecord struct {
	decisionRequest
	Mode      string `json:"mode"`
	Boot      string `json:"boot,omitempty"`
	ElapsedNS int64  `json:"elapsed_ns,omitempty"`
	Automatic bool   `json:"automatic,omitempty"`
	Undone    bool   `json:"undone,omitempty"`
}

// A local monotonic observation survives process restarts on the same boot.
// A resumed or replaced host must never guess time elapsed on an earlier boot.
type bootObservation struct {
	id string
	ns int64
}

type modeConfig struct {
	Owner struct {
		Timezone string
		Hours    string `yaml:"working_hours"`
	}
	Autonomy struct {
		Default string
		Night   string
		Timeout string `yaml:"auto_timeout"`
	}
	Features struct{ Smart, Auto bool }
}

func modeRank(s string) int {
	switch s {
	case "ask":
		return 0
	case "smart":
		return 1
	case "auto":
		return 2
	default:
		return -1
	}
}

var hoursPattern = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]-([01][0-9]|2[0-3]):[0-5][0-9]$`)

func (r runtime) decisionConfig(g Grant) (modeConfig, error) {
	var cfg modeConfig
	data, err := r.policy.readProjectConfig()
	if err != nil {
		return cfg, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != g.Decision.ConfigSHA {
		return cfg, errors.New("project configuration differs from the owner's decision grant")
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cfg, err
	}
	if cfg.Autonomy.Default == "" {
		cfg.Autonomy.Default = "ask"
	}
	if cfg.Autonomy.Night == "" {
		cfg.Autonomy.Night = "ask"
	}
	if cfg.Autonomy.Timeout == "" {
		cfg.Autonomy.Timeout = "30m"
	}
	if modeRank(cfg.Autonomy.Default) < 0 || modeRank(cfg.Autonomy.Night) < 0 || !hoursPattern.MatchString(cfg.Owner.Hours) || cfg.Owner.Timezone == "" {
		return cfg, errors.New("decision configuration requires valid modes, owner hours and timezone")
	}
	return cfg, nil
}

func (c modeConfig) effective(now time.Time, override *temporaryMode) (string, time.Duration, error) {
	zone, err := time.LoadLocation(c.Owner.Timezone)
	if err != nil || c.Owner.Timezone == "Local" {
		return "ask", 0, errors.New("unknown owner timezone")
	}
	wait, err := time.ParseDuration(c.Autonomy.Timeout)
	if err != nil || wait <= 0 {
		return "ask", 0, errors.New("invalid auto timeout")
	}
	mode := c.Autonomy.Default
	if override != nil {
		until, err := deadline(override.Expires)
		if err != nil {
			return "ask", 0, err
		}
		if now.Before(until) {
			mode = override.Mode
		}
	}
	start, end, _ := strings.Cut(c.Owner.Hours, "-")
	hhmm := now.In(zone).Format("15:04")
	if start == end {
		return "ask", 0, errors.New("ambiguous working hours")
	}
	day := hhmm >= start && hhmm < end
	if start > end {
		day = hhmm >= start || hhmm < end
	}
	if !day && modeRank(mode) > modeRank(c.Autonomy.Night) {
		mode = c.Autonomy.Night
	}
	if !c.Features.Smart {
		mode = "ask"
	}
	if mode == "auto" && !c.Features.Auto {
		mode = "smart"
	}
	return mode, wait, nil
}

func (r runtime) setMode(s *state, raw json.RawMessage) (any, error) {
	var m temporaryMode
	if err := decode(raw, &m); err != nil {
		return nil, err
	}
	now, err := r.trustedTime(s)
	if err != nil {
		return nil, err
	}
	end, err := deadline(m.Expires)
	if err != nil || !end.After(now) || !token.MatchString(m.ID) || modeRank(m.Mode) < 0 {
		return nil, errors.New("temporary mode needs a unique ID, known mode and future UTC expiry")
	}
	if s.override != nil && *s.override == m {
		return m, nil
	}
	if s.modeIDs[m.ID] {
		return nil, errors.New("mode change ID already used")
	}
	if err := r.record(s, event{Kind: setMode, ModeChange: &m}); err != nil {
		return nil, err
	}
	return m, nil
}

// Require a live queued operation even for a retry. Naming a seat or decision
// cannot transfer dispatch, create an assignment or authorize an outside effect.
func (r runtime) decisionAuthority(s *state, x decisionRequest, now time.Time, ownerAnswer bool) (Grant, string, time.Duration, error) {
	a, ok := s.ops[x.ID]
	if !ok || a.Acknowledged || x.Generation != s.gen || a.Generation != s.gen {
		return Grant{}, "ask", 0, errors.New("decision needs an existing current-generation assignment")
	}
	g := s.grants[a.GrantID]
	if g.Decision.Operation != x.ID {
		return Grant{}, "ask", 0, errors.New("grant does not authorize this decision")
	}
	allowedDeputy := r.uid == r.policy.Deputy || ownerAnswer && r.uid == r.policy.Owner
	if s.shift == nil && (r.uid != r.policy.Owner || g.Actor != ownerActor) || s.shift != nil && (!allowedDeputy || g.Actor != deputyActor || s.shift.GrantID != g.ID || !s.reminderReady) {
		return Grant{}, "ask", 0, errors.New("caller is not the active dispatcher")
	}
	if err := r.live(s, g, s.shift); err != nil {
		return Grant{}, "ask", 0, err
	}
	m, wait, err := r.grantMode(s, g, now)
	return g, m, wait, err
}

func (r runtime) grantMode(s *state, g Grant, now time.Time) (string, time.Duration, error) {
	cfg, err := r.decisionConfig(g)
	if err != nil {
		return "ask", 0, err
	}
	mode, wait, err := cfg.effective(now, s.override)
	if mode == "auto" && g.Decision.Fallback == "" {
		mode = "smart"
	}
	return mode, wait, err
}

func (r runtime) privateDecision(s *state, v verb, raw json.RawMessage) (any, error) {
	var x decisionRequest
	if err := decode(raw, &x); err != nil {
		return nil, err
	}
	prior, exists := s.priorities[x.ID]
	if v == undoDecision {
		if x.Choice != "" || !exists || prior.Choice == "" || x.Generation != prior.Generation {
			return nil, errors.New("identify the exact recorded decision to undo")
		}
		if !prior.Undone {
			if err := r.record(s, event{Kind: v, Priority: &prior}); err != nil {
				return nil, err
			}
		}
		return s.priorities[x.ID], nil
	}
	now, err := r.trustedTime(s)
	if err != nil {
		return nil, err
	}
	g, mode, wait, err := r.decisionAuthority(s, x, now, v == choosePriority && exists && priorityChoice(x.Choice))
	if err != nil {
		return nil, err
	}
	rec := priorityRecord{decisionRequest: x, Mode: mode}
	if v == openQuestion {
		if x.Choice != "" {
			return nil, errors.New("opening a question does not select an answer")
		}
		if exists {
			return prior, nil
		}
		// A question can always be parked, even without an elapsed clock.
		if b, err := r.bootTime(); err == nil {
			rec.Boot, rec.ElapsedNS = b.id, b.ns
		}
	} else {
		if prior.Undone {
			return nil, errors.New("owner reversed this decision")
		}
		if x.Choice == "fallback" {
			if mode != "auto" || !exists || !priorityChoice(g.Decision.Fallback) {
				return nil, errors.New("fallback requires auto and an owner-eligible open question")
			}
			at, err := deadline(g.Decision.Deadline)
			b, bootErr := r.bootTime()
			if err != nil || bootErr != nil || now.Before(at) || prior.Boot == "" || b.id != prior.Boot || b.ns < prior.ElapsedNS || time.Duration(b.ns-prior.ElapsedNS) < wait {
				return nil, errors.New("fallback deadline or elapsed timeout not reached on this boot")
			}
			rec.Choice = g.Decision.Fallback
			rec.Automatic = true
		} else if !priorityChoice(x.Choice) || mode == "ask" && r.uid != r.policy.Owner || exists && prior.Choice == "" && r.uid != r.policy.Owner {
			return nil, errors.New("a parked question needs the owner or its eligible timed fallback")
		}
		if exists && prior.Choice != "" {
			if prior.Choice != rec.Choice {
				return nil, errors.New("decision already recorded differently")
			}
			return prior, nil
		}
		rec.Boot, rec.ElapsedNS = prior.Boot, prior.ElapsedNS
	}
	if err := r.record(s, event{Kind: v, Priority: &rec}); err != nil {
		return nil, err
	}
	return s.priorities[x.ID], nil
}

func (r runtime) bootTime() (bootObservation, error) {
	if r.elapsed != nil {
		return r.elapsed()
	}
	return currentBoot()
}

func (s *state) foldPriority(e event, p Policy) error {
	rec := e.Priority
	if rec == nil {
		return errors.New("missing decision record")
	}
	op, ok := s.ops[rec.ID]
	if !ok || s.grants[op.GrantID].Decision.Operation != rec.ID || rec.Generation != op.Generation {
		return errors.New("decision outside its bound assignment")
	}
	old, exists := s.priorities[rec.ID]
	if e.Kind == undoDecision {
		if !exists || old.Choice == "" || old.Undone || e.UID != p.Owner {
			return errors.New("invalid owner reversal")
		}
		old.Undone = true
		s.priorities[rec.ID] = old
		return nil
	}
	if s.gen != rec.Generation || modeRank(rec.Mode) < 0 || (s.shift == nil && e.UID != p.Owner) || (s.shift != nil && (e.UID != p.Deputy && !(e.Kind == choosePriority && exists && old.Choice == "" && e.UID == p.Owner) || !s.reminderReady || s.shift.GrantID != op.GrantID)) {
		return errors.New("invalid decision generation or dispatcher")
	}
	if e.Kind == openQuestion && (exists || rec.Choice != "") || e.Kind == choosePriority && (old.Choice != "" || !priorityChoice(rec.Choice)) {
		return errors.New("invalid scheduling decision")
	}
	s.priorities[rec.ID] = *rec
	return nil
}

// Order the caller's unacknowledged queue. Stable IDs resolve equal priorities.
func orderedQueue(ops map[string]assignment, priorities map[string]priorityRecord) []string {
	ids := make([]string, 0, len(ops))
	for id, op := range ops {
		if !op.Acknowledged {
			ids = append(ids, id)
		}
	}
	rank := func(id string) int {
		p := priorities[id]
		if !p.Undone && p.Choice == "first" {
			return -1
		}
		if !p.Undone && p.Choice == "later" {
			return 1
		}
		return 0
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := rank(ids[i]), rank(ids[j])
		if a != b {
			return a < b
		}
		return ids[i] < ids[j]
	})
	return ids
}
