package coordinator

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

type verb string

const (
	setMode        verb = "set-mode"
	openQuestion   verb = "open-question"
	choosePriority verb = "choose-priority"
	undoDecision   verb = "undo-decision"
	issue          verb = "grant"
	revoke         verb = "revoke"
	handoff        verb = "handoff"
	handback       verb = "handback"
	cancel         verb = "cancel"
	assign         verb = "assign"
	ack            verb = "ack"
	status         verb = "status"
	reconcile      verb = "reconcile"
)

func parseVerb(s string) (verb, error) {
	v := verb(s)
	switch v {
	case issue, revoke, handoff, handback, cancel, assign, ack, status, reconcile, setMode, openQuestion, choosePriority, undoDecision:
		return v, nil
	default:
		return "", errors.New("unknown coordinator verb")
	}
}

type request struct {
	Verb string          `json:"verb"`
	Body json.RawMessage `json:"body"`
}

const (
	ownerActor   = "owner"
	deputyActor  = "deputy"
	assignAction = "assign"
)

var token = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,95}$`)
var revision = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

type Limits struct {
	MaxAssignments int `json:"max_assignments"`
}
type Grant struct {
	Decision    DecisionGrant `json:"decision,omitzero"`
	ID          string        `json:"id"`
	Actor       string        `json:"actor"`
	Action      string        `json:"action"`
	Repo        string        `json:"repo"`
	Destination string        `json:"destination"`
	Revision    string        `json:"revision_rule"`
	Task        string        `json:"task"`
	Limits      Limits        `json:"limits"`
	Expires     string        `json:"expires_at"`
}
type Shift struct {
	ID         string `json:"id"`
	GrantID    string `json:"grant_id"`
	Generation uint64 `json:"generation"` // expected predecessor
	Expires    string `json:"expires_at"`
}
type Operation struct {
	ID          string `json:"id"`
	Task        string `json:"task"`
	Attempt     int    `json:"attempt"`
	GrantID     string `json:"grant_id"`
	Generation  uint64 `json:"generation"`
	Repo        string `json:"repo"`
	Destination string `json:"destination"`
	Revision    string `json:"revision"`
}
type stopRequest struct {
	ID         string `json:"id"`
	Generation uint64 `json:"generation"`
}
type revocation struct {
	GrantID string `json:"grant_id"`
	Reason  string `json:"reason"`
}
type assignment struct {
	Operation
	Acknowledged bool `json:"acknowledged"`
}

func deadline(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil || !strings.HasSuffix(s, "Z") {
		return time.Time{}, errors.New("deadline must be RFC 3339 UTC ending in Z")
	}
	return t, nil
}
func (g Grant) validate(p Policy) error {
	if err := g.Decision.validate(); err != nil {
		return err
	}
	_, seat := p.Workers[g.Destination]
	if !token.MatchString(g.ID) || !token.MatchString(g.Task) || !seat || g.Repo != p.Repo || g.Action != assignAction || !revision.MatchString(g.Revision) || g.Actor != ownerActor && g.Actor != deputyActor || g.Limits.MaxAssignments <= 0 {
		return errors.New("incomplete or out-of-scope assignment grant")
	}
	_, err := deadline(g.Expires)
	return err
}

func (r runtime) permit(v verb) error {
	isOwner := r.uid == r.policy.Owner
	isDeputy := r.uid == r.policy.Deputy
	switch v {
	case issue, revoke, handoff, cancel, reconcile, setMode, undoDecision:
		if isOwner {
			return nil
		}
	case handback, assign, openQuestion, choosePriority:
		if isOwner || isDeputy {
			return nil
		}
	case ack, status:
		if v == status && (isOwner || isDeputy) {
			return nil
		}
		for _, uid := range r.policy.Workers {
			if r.uid == uid {
				return nil
			}
		}
	}
	return errors.New("caller is not authorized for this verb")
}

func (r runtime) apply(v verb, body json.RawMessage, s *state) (any, error) {
	if len(body) == 0 || body[0] != '{' {
		return nil, errors.New("body object required")
	}
	switch v {
	case setMode:
		return r.setMode(s, body)
	case openQuestion, choosePriority, undoDecision:
		return r.privateDecision(s, v, body)
	case status, reconcile:
		if err := decode(body, &struct{}{}); err != nil {
			return nil, err
		}
		if v == reconcile {
			if err := r.syncReminder(s); err != nil {
				return nil, err
			}
		}
		return r.view(s), nil
	case issue:
		var g Grant
		if err := decode(body, &g); err != nil {
			return nil, err
		}
		return r.issue(s, g)
	case revoke:
		var x revocation
		if err := decode(body, &x); err != nil {
			return nil, err
		}
		if _, ok := s.grants[x.GrantID]; !ok || strings.TrimSpace(x.Reason) == "" || len(x.Reason) > 512 {
			return nil, errors.New("known grant and a short reason required")
		}
		if old, ok := s.revoked[x.GrantID]; ok && old != x.Reason {
			return nil, errors.New("grant permanently revoked under another reason")
		}
		if _, ok := s.revoked[x.GrantID]; !ok {
			if err := r.record(s, event{Kind: revoke, GrantID: x.GrantID, Reason: x.Reason}); err != nil {
				return nil, err
			}
		}
		return r.view(s), nil
	case handoff:
		var x Shift
		if err := decode(body, &x); err != nil {
			return nil, err
		}
		return r.transfer(s, x)
	case handback, cancel:
		var x stopRequest
		if err := decode(body, &x); err != nil {
			return nil, err
		}
		return r.endShift(s, x, v)
	case assign, ack:
		var x Operation
		if err := decode(body, &x); err != nil {
			return nil, err
		}
		return r.work(s, x, v)
	default:
		return nil, errors.New("unsupported verb")
	}
}

func (r runtime) issue(s *state, g Grant) (any, error) {
	if err := g.validate(r.policy); err != nil {
		return nil, err
	}
	if _, ok := s.revoked[g.ID]; ok {
		return nil, errors.New("grant ID permanently revoked")
	}
	if err := r.live(s, g, nil); err != nil {
		return nil, err
	}
	if old, ok := s.grants[g.ID]; ok {
		if old != g {
			return nil, errors.New("grant ID already bound")
		}
	} else if err := r.record(s, event{Kind: issue, Grant: &g}); err != nil {
		return nil, err
	}
	return g, nil
}

func (r runtime) live(s *state, g Grant, shift *Shift) error {
	_, err := r.liveTime(s, g, shift)
	return err
}

func (r runtime) liveTime(s *state, g Grant, shift *Shift) (time.Time, error) {
	if _, err := r.liveConfig(s, g); err != nil {
		return time.Time{}, err
	}
	return r.liveDeadline(s, g, shift)
}

func (r runtime) liveConfig(s *state, g Grant) ([]byte, error) {
	if _, ok := s.revoked[g.ID]; ok {
		return nil, errors.New("grant revoked")
	}
	return r.eligible(g.Actor == deputyActor, g.Destination)
}

func (r runtime) liveDeadline(s *state, g Grant, shift *Shift) (time.Time, error) {
	now, err := r.trustedTime(s)
	if err != nil {
		return time.Time{}, err
	}
	end, err := deadline(g.Expires)
	if err != nil || !now.Before(end) {
		return time.Time{}, errors.New("grant expired")
	}
	if shift != nil {
		stop, err := deadline(shift.Expires)
		if err != nil || stop.After(end) || !now.Before(stop) {
			return time.Time{}, errors.New("shift expired or outside grant deadline")
		}
	}
	return now.UTC(), nil
}

func (r runtime) trustedTime(s *state) (time.Time, error) {
	now, err := r.clock()
	if err != nil || now.IsZero() || now.Before(s.last) {
		return now, errors.New("clock unsynchronized or earlier than durable journal; dispatch parked")
	}
	return now, nil
}

func (r runtime) transfer(s *state, x Shift) (any, error) {
	g, ok := s.grants[x.GrantID]
	if !ok || g.Actor != deputyActor || !token.MatchString(x.ID) {
		return nil, errors.New("deputy grant and shift ID required")
	}
	if err := r.live(s, g, &x); err != nil {
		return nil, err
	}
	if s.shift == nil {
		if !s.reminderReady {
			return nil, errors.New("previous reminder cleanup pending; reconcile before transferring")
		}
		if x.Generation != s.gen || s.usedShifts[x.ID] {
			return nil, errors.New("stale generation or reused shift ID")
		}
		if err := r.record(s, event{Kind: handoff, Shift: &x}); err != nil {
			return nil, err
		}
	} else if *s.shift != x {
		return nil, errors.New("another shift holds the dispatcher")
	}
	if err := r.syncReminder(s); err != nil {
		return nil, err
	}
	return r.view(s), nil
}

func (r runtime) endShift(s *state, x stopRequest, v verb) (any, error) {
	if s.shift == nil {
		if s.closed != x || x.Generation == 0 {
			return nil, errors.New("no matching shift to close")
		}
	} else {
		if s.shift.ID != x.ID || s.gen != x.Generation {
			return nil, errors.New("stale shift or generation")
		}
		if err := r.record(s, event{Kind: v, Close: &x}); err != nil {
			return nil, err
		}
	}
	if err := r.syncReminder(s); err != nil {
		return nil, err
	}
	return r.view(s), nil
}

func (r runtime) work(s *state, x Operation, v verb) (any, error) {
	g, ok := s.grants[x.GrantID]
	if !ok || x.Task != g.Task || x.Repo != g.Repo || x.Destination != g.Destination || x.Revision != g.Revision || x.Attempt <= 0 || !token.MatchString(x.ID) || x.Generation != s.gen {
		return nil, errors.New("assignment scope or generation mismatch")
	}
	actor := ownerActor
	if s.shift != nil {
		actor = deputyActor
		if s.shift.GrantID != x.GrantID || !s.reminderReady {
			return nil, errors.New("shift grant mismatch or reminder reconciliation pending")
		}
	}
	if g.Actor != actor || v == assign && (actor == deputyActor) != (r.uid == r.policy.Deputy) {
		return nil, errors.New("caller or grant is not the acting dispatcher")
	}
	if v == ack && r.policy.Workers[x.Destination] != r.uid {
		return nil, errors.New("only intended worker may acknowledge")
	}
	if err := r.live(s, g, s.shift); err != nil {
		return nil, err
	}
	old, exists := s.ops[x.ID]
	if exists && old.Operation != x || v == ack && !exists {
		return nil, errors.New("operation ID is missing or bound differently")
	}
	if !exists {
		if s.usage[g.ID] >= g.Limits.MaxAssignments {
			return nil, errors.New("grant limit exhausted")
		}
		for _, a := range s.ops {
			if a.Task == x.Task && a.Attempt == x.Attempt && a.Destination == x.Destination {
				return nil, errors.New("seat task attempt already assigned")
			}
		}
	}
	if !exists || v == ack && !old.Acknowledged {
		if err := r.record(s, event{Kind: v, Operation: &x}); err != nil {
			return nil, err
		}
	}
	return s.ops[x.ID], nil
}

func (r runtime) syncReminder(s *state) error {
	shift := s.closedShift
	if s.shift != nil {
		shift = *s.shift
	}
	if err := r.reminder(shift, s.shift != nil); err != nil {
		return fmt.Errorf("shift generation %d recorded; reminder reconciliation required: %w", s.gen, err)
	}
	if !s.reminderReady {
		return r.record(s, event{Kind: reconcile})
	}
	return nil
}

func (r runtime) view(s *state) any {
	now, clockErr := r.trustedTime(s)
	dispatcher := ownerActor
	var parked string
	if clockErr != nil {
		parked = clockErr.Error()
	}
	if s.shift != nil {
		dispatcher = deputyActor
		if err := r.live(s, s.grants[s.shift.GrantID], s.shift); err != nil {
			parked = err.Error()
		}
		if !s.reminderReady {
			parked = "reminder reconciliation pending"
		}
	}
	if parked != "" {
		dispatcher = "parked"
	}
	result := map[string]any{"mode": "ask", "generation": s.gen, "dispatcher": dispatcher, "time": now, "parked": parked, "reminder_reconciled": s.reminderReady}
	if r.uid == r.policy.Owner || r.uid == r.policy.Deputy {
		result["shift"] = s.shift
		result["last_closed"] = s.closed
		if r.uid == r.policy.Owner {
			result["grants"] = s.grants
			result["revocations"] = s.revoked
		}
	}
	ops := map[string]assignment{}
	for id, a := range s.ops {
		if r.uid == r.policy.Owner || r.uid == r.policy.Deputy && s.grants[a.GrantID].Actor == deputyActor || r.policy.Workers[a.Destination] == r.uid {
			ops[id] = a
		}
	}
	result["assignments"] = ops
	priorities := map[string]priorityRecord{}
	effective, policyMode := askMode, askMode
	liveOps := make(map[string]assignment)
	validGrants := make(map[string]bool)
	for id, a := range ops {
		if p, ok := s.priorities[id]; ok {
			priorities[id] = p
		}
		if parked != "" || a.Acknowledged || a.Generation != s.gen {
			continue
		}
		g := s.grants[a.GrantID]
		if s.shift == nil && g.Actor != ownerActor || s.shift != nil && s.shift.GrantID != g.ID {
			continue
		}
		valid, checked := validGrants[g.ID]
		if !checked {
			valid = r.live(s, g, s.shift) == nil
			validGrants[g.ID] = valid
		}
		if !valid {
			continue
		}
		liveOps[id] = a
		if g.Decision.Operation != id {
			continue
		}
		admission, err := r.decisionAdmission(s, g)
		if err != nil {
			continue
		}
		if modeRank(admission.mode) > modeRank(policyMode) {
			policyMode = admission.mode
		}
		p, exists := s.priorities[id]
		m := admission.available(p, exists)
		if modeRank(m) > modeRank(effective) {
			effective = m
		}
	}
	result["policy_mode"] = string(policyMode)
	result["mode"] = string(effective)
	result["priorities"] = priorities
	result["queue_order"] = orderedQueue(liveOps, priorities)
	result["capabilities"] = map[string]bool{"smart": modeRank(effective) >= 1, "auto": effective == autoMode, "deputy": s.shift != nil && parked == "", "automatic_retirement": false, "tier3_writes": false, "failover": false}
	return result
}
