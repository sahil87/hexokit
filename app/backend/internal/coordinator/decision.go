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
	Operation string   `json:"operation"`
	ConfigSHA string   `json:"config_sha256"`
	Fallback  priority `json:"fallback,omitempty"`
	Deadline  string   `json:"deadline,omitempty"`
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
	if !d.Fallback.valid() {
		return errors.New("auto fallback must be first or later")
	}
	_, err = deadline(d.Deadline)
	return err
}

type priority string

const (
	priorityFirst priority = "first"
	priorityLater priority = "later"
	useFallback   priority = "fallback"
)

func (p priority) valid() bool { return p == priorityFirst || p == priorityLater }

type autonomyMode string

const (
	askMode   autonomyMode = "ask"
	smartMode autonomyMode = "smart"
	autoMode  autonomyMode = "auto"
)

type temporaryMode struct {
	ID      string       `json:"id"`
	Mode    autonomyMode `json:"mode"`
	Expires string       `json:"expires_at"`
}

type decisionRequest struct {
	ID         string   `json:"id"`
	Generation uint64   `json:"generation"`
	Choice     priority `json:"choice,omitempty"`
}

type priorityRecord struct {
	decisionRequest
	Mode      autonomyMode `json:"mode"`
	Boot      string       `json:"boot,omitempty"`
	ElapsedNS int64        `json:"elapsed_ns,omitempty"`
	Automatic bool         `json:"automatic,omitempty"`
	Undone    bool         `json:"undone,omitempty"`
}

// A local monotonic observation survives process restarts on the same boot.
// A resumed or replaced host must never guess time elapsed on an earlier boot.
type bootObservation struct {
	id string
	ns int64
}

type modeConfig struct {
	zone  *time.Location
	wait  time.Duration
	Owner struct {
		Timezone string
		Hours    string `yaml:"working_hours"`
	}
	Autonomy struct {
		Default autonomyMode
		Night   autonomyMode
		Timeout string `yaml:"auto_timeout"`
	}
	Features struct{ Smart, Auto bool }
}

func modeRank(s autonomyMode) int {
	switch s {
	case askMode:
		return 0
	case smartMode:
		return 1
	case autoMode:
		return 2
	default:
		return -1
	}
}

var hoursPattern = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]-([01][0-9]|2[0-3]):[0-5][0-9]$`)

func decisionConfig(g Grant, data []byte) (modeConfig, error) {
	var cfg modeConfig
	var err error
	if fmt.Sprintf("%x", sha256.Sum256(data)) != g.Decision.ConfigSHA {
		return cfg, errors.New("project configuration differs from the owner's decision grant")
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cfg, err
	}
	if cfg.Autonomy.Default == "" {
		cfg.Autonomy.Default = askMode
	}
	if cfg.Autonomy.Night == "" {
		cfg.Autonomy.Night = askMode
	}
	if cfg.Autonomy.Timeout == "" {
		cfg.Autonomy.Timeout = "30m"
	}
	if modeRank(cfg.Autonomy.Default) < 0 || modeRank(cfg.Autonomy.Night) < 0 || !hoursPattern.MatchString(cfg.Owner.Hours) || cfg.Owner.Timezone == "" {
		return cfg, errors.New("decision configuration requires valid modes, owner hours and timezone")
	}
	cfg.zone, err = time.LoadLocation(cfg.Owner.Timezone)
	if err != nil || cfg.Owner.Timezone == "Local" {
		return cfg, errors.New("unknown owner timezone")
	}
	cfg.wait, err = time.ParseDuration(cfg.Autonomy.Timeout)
	if err != nil || cfg.wait <= 0 {
		return cfg, errors.New("invalid auto timeout")
	}
	return cfg, nil
}

func (c modeConfig) effective(now time.Time, override *temporaryMode) (autonomyMode, time.Duration, error) {
	mode := c.Autonomy.Default
	if override != nil {
		until, err := deadline(override.Expires)
		if err != nil {
			return askMode, 0, err
		}
		if now.Before(until) {
			mode = override.Mode
		}
	}
	start, end, _ := strings.Cut(c.Owner.Hours, "-")
	hhmm := now.In(c.zone).Format("15:04")
	if start == end {
		return askMode, 0, errors.New("ambiguous working hours")
	}
	day := hhmm >= start && hhmm < end
	if start > end {
		day = hhmm >= start || hhmm < end
	}
	if !day && modeRank(mode) > modeRank(c.Autonomy.Night) {
		mode = c.Autonomy.Night
	}
	if !c.Features.Smart {
		mode = askMode
	}
	if mode == autoMode && !c.Features.Auto {
		mode = smartMode
	}
	return mode, c.wait, nil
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
func (r runtime) decisionAuthority(s *state, x decisionRequest, ownerAnswer bool) (decisionAdmission, error) {
	a, ok := s.ops[x.ID]
	if !ok || a.Acknowledged || x.Generation != s.gen || a.Generation != s.gen {
		return decisionAdmission{}, errors.New("decision needs an existing current-generation assignment")
	}
	g := s.grants[a.GrantID]
	if g.Decision.Operation != x.ID {
		return decisionAdmission{}, errors.New("grant does not authorize this decision")
	}
	allowedDeputy := r.uid == r.policy.Deputy || ownerAnswer && r.uid == r.policy.Owner
	if s.shift == nil && (r.uid != r.policy.Owner || g.Actor != ownerActor) || s.shift != nil && (!allowedDeputy || g.Actor != deputyActor || s.shift.GrantID != g.ID || !s.reminderReady) {
		return decisionAdmission{}, errors.New("caller is not the active dispatcher")
	}
	return r.decisionAdmission(s, g)
}

type decisionAdmission struct {
	grant Grant
	at    time.Time
	boot  bootObservation
	mode  autonomyMode
	wait  time.Duration
}

func (r runtime) decisionAdmission(s *state, g Grant) (decisionAdmission, error) {
	data, err := r.liveConfig(s, g)
	if err != nil {
		return decisionAdmission{}, err
	}
	cfg, err := decisionConfig(g, data)
	if err != nil {
		return decisionAdmission{}, err
	}
	b, err := r.bootTime()
	if err != nil || b.ns < 0 {
		b = bootObservation{}
	}
	// Sample UTC after configuration, elapsed clock and live eligibility reads.
	now, err := r.liveDeadline(s, g, s.shift)
	if err != nil {
		return decisionAdmission{}, err
	}
	mode, wait, err := cfg.effective(now, s.override)
	if mode == autoMode && g.Decision.Fallback == "" {
		mode = smartMode
	}
	return decisionAdmission{g, now, b, mode, wait}, err
}

func (a decisionAdmission) fallbackReady(prior priorityRecord) bool {
	end, err := deadline(a.grant.Decision.Deadline)
	return a.mode == autoMode && err == nil && !a.at.Before(end) && prior.Boot != "" &&
		a.boot.id == prior.Boot && a.boot.ns >= prior.ElapsedNS && time.Duration(a.boot.ns-prior.ElapsedNS) >= a.wait
}

func (a decisionAdmission) available(prior priorityRecord, exists bool) autonomyMode {
	if exists {
		if prior.Choice == "" && a.fallbackReady(prior) {
			return autoMode
		}
		return askMode
	}
	// An unopened question can be parked or decided directly. A timed
	// default becomes available only on an existing, eligible question.
	if a.mode == autoMode {
		return smartMode
	}
	return a.mode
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
	a, err := r.decisionAuthority(s, x, v == choosePriority && exists && x.Choice.valid())
	if err != nil {
		return nil, err
	}
	rec := priorityRecord{decisionRequest: x, Mode: a.mode}
	if v == openQuestion {
		if x.Choice != "" {
			return nil, errors.New("opening a question does not select an answer")
		}
		if exists {
			return prior, nil
		}
		// A question can always be parked, even without an elapsed clock.
		rec.Boot, rec.ElapsedNS = a.boot.id, a.boot.ns
	} else {
		if prior.Undone {
			return nil, errors.New("owner reversed this decision")
		}
		if x.Choice == useFallback {
			if a.mode != autoMode || !exists || !a.grant.Decision.Fallback.valid() {
				return nil, errors.New("fallback requires auto and an owner-eligible open question")
			}
			if !a.fallbackReady(prior) {
				return nil, errors.New("fallback deadline or elapsed timeout not reached on this boot")
			}
			rec.Choice = a.grant.Decision.Fallback
			rec.Automatic = true
		} else if !x.Choice.valid() || a.mode == askMode && r.uid != r.policy.Owner || exists && prior.Choice == "" && r.uid != r.policy.Owner {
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
	if e.Kind == openQuestion && (exists || rec.Choice != "") || e.Kind == choosePriority && (old.Choice != "" || !rec.Choice.valid()) {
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
		if !p.Undone && p.Choice == priorityFirst {
			return -1
		}
		if !p.Undone && p.Choice == priorityLater {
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
