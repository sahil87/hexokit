package coordinator

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

const (
	grantsFile  = "grants.jsonl"
	journalFile = "assignments.jsonl"
	streamLimit = 32 << 20
)

type event struct {
	TimeUncertain bool            `json:"time_uncertain,omitempty"`
	ModeChange    *temporaryMode  `json:"mode_change,omitempty"`
	Priority      *priorityRecord `json:"priority,omitempty"`
	Kind          verb            `json:"kind"`
	Binding       string          `json:"binding"`
	At            time.Time       `json:"at"`
	UID           int             `json:"uid"`
	*Grant
	Grantor   string       `json:"grantor,omitempty"`
	GrantID   string       `json:"grant_id,omitempty"`
	RevokedAt string       `json:"revoked_at,omitempty"`
	Owner     string       `json:"owner,omitempty"`
	Reason    string       `json:"reason,omitempty"`
	Shift     *Shift       `json:"shift,omitempty"`
	Close     *stopRequest `json:"close,omitempty"`
	Operation *Operation   `json:"operation,omitempty"`
}

type state struct {
	override         *temporaryMode
	modeIDs          map[string]bool
	priorities       map[string]priorityRecord
	grants           map[string]Grant
	revoked          map[string]string
	gen              uint64
	shift            *Shift
	closed           stopRequest
	usedShifts       map[string]bool
	ops              map[string]assignment
	usage            map[string]int
	last             time.Time
	legacyReceiptGen uint64
}

func (r runtime) load() (*state, error) {
	s := &state{modeIDs: map[string]bool{}, priorities: map[string]priorityRecord{}, gen: 1, grants: map[string]Grant{}, revoked: map[string]string{}, ops: map[string]assignment{}, usage: map[string]int{}, usedShifts: map[string]bool{}}
	for _, name := range []string{grantsFile, journalFile} {
		if err := r.readStream(name, s); err != nil {
			return nil, fmt.Errorf("private %s: %w", name, err)
		}
	}
	return s, nil
}

func (r runtime) stream(name string, flags int) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(r.dir, name), flags|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err == nil {
		err = checkPrivateFile(st, r.policy.Service)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func checkPrivateFile(st os.FileInfo, uid int) error {
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok || !st.Mode().IsRegular() || st.Mode().Perm() != 0o600 || int(sys.Uid) != uid || sys.Nlink != 1 {
		return errors.New("expected a private, single-link regular file owned by the designated account (0600)")
	}
	return nil
}

func (r runtime) readStream(name string, s *state) error {
	f, err := r.stream(name, os.O_RDONLY)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := readLimited(f, streamLimit)
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}
	if data[len(data)-1] != '\n' {
		return errors.New("partial final event; reconcile private journal")
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 4096), 2*inputLimit)
	binding := r.policy.binding()
	var prev time.Time
	for sc.Scan() {
		var e event
		if err = decode(sc.Bytes(), &e); err != nil {
			return err
		}
		if e.Binding != binding || e.At.IsZero() || e.At.Before(prev) || (name == grantsFile) != (e.Kind == issue || e.Kind == revoke) {
			return errors.New("deployment, time or stream mismatch")
		}
		if err = s.fold(e, r.policy); err != nil {
			return err
		}
		prev = e.At
	}
	if err := sc.Err(); err != nil {
		return err
	}
	// A retry may see a complete append whose earlier fsync was interrupted.
	return f.Sync()
}

func (s *state) fold(e event, p Policy) error {
	if e.At.After(s.last) {
		s.last = e.At
	}
	switch e.Kind {
	case setMode:
		m := e.ModeChange
		if e.UID != p.Owner || m == nil || !token.MatchString(m.ID) || s.modeIDs[m.ID] || modeRank(m.Mode) < 0 {
			return errors.New("invalid owner mode event")
		}
		if end, err := deadline(m.Expires); err != nil || !e.At.Before(end) {
			return errors.New("invalid mode deadline")
		}
		s.modeIDs[m.ID] = true
		s.override = m
	case openQuestion, choosePriority, undoDecision:
		if err := s.foldPriority(e, p); err != nil {
			return err
		}
	case issue:
		if e.Grant == nil || e.Grantor != ownerActor || e.UID != p.Owner || e.Grant.validate(p) != nil {
			return errors.New("invalid grant event")
		}
		if _, ok := s.grants[e.ID]; ok {
			return errors.New("duplicate grant")
		}
		s.grants[e.ID] = *e.Grant
	case revoke:
		if _, ok := s.grants[e.GrantID]; !ok || e.UID != p.Owner || e.Owner != ownerActor || e.RevokedAt != e.At.Format(time.RFC3339Nano) || e.Reason == "" || s.revoked[e.GrantID] != "" {
			return errors.New("invalid revocation event")
		}
		s.revoked[e.GrantID] = e.Reason
	case handoff:
		if e.Shift == nil || s.shift != nil || e.Shift.Generation != s.gen || s.usedShifts[e.Shift.ID] || e.UID != p.Owner || s.grants[e.Shift.GrantID].Actor != deputyActor {
			return errors.New("invalid transfer event")
		}
		s.gen++
		s.shift = e.Shift
		s.usedShifts[e.Shift.ID] = true
	case cancel, handback:
		if e.Close == nil || s.shift == nil || e.Close.ID != s.shift.ID || e.Close.Generation != s.gen || e.UID != p.Owner && (e.Kind != handback || e.UID != p.Deputy) {
			return errors.New("invalid shift closure")
		}
		s.gen++
		s.closed = *e.Close
		s.shift = nil
	case "reconcile":
		// Earlier journals contain a receipt after cron setup or cleanup. It
		// has no effect on authority. Only its original empty shape can replay.
		receipt := event{Kind: e.Kind, UID: e.UID, At: e.At, Binding: e.Binding, TimeUncertain: e.TimeUncertain}
		if e != receipt || e.UID != p.Owner && e.UID != p.Deputy || s.gen == 1 || s.gen == s.legacyReceiptGen {
			return errors.New("invalid legacy reminder receipt")
		}
		s.legacyReceiptGen = s.gen
	case assign, ack:
		if e.Operation == nil || e.Operation.Generation != s.gen {
			return errors.New("invalid operation generation")
		}
		x := *e.Operation
		g, ok := s.grants[x.GrantID]
		if !ok || x.Task != g.Task || x.Repo != g.Repo || x.Destination != g.Destination || x.Revision != g.Revision || !token.MatchString(x.ID) || x.Attempt <= 0 {
			return errors.New("invalid operation scope")
		}
		old, exists := s.ops[x.ID]
		if e.Kind == assign {
			if exists || s.usage[g.ID] >= g.Limits.MaxAssignments || s.shift == nil && (e.UID != p.Owner || g.Actor != ownerActor) || s.shift != nil && (e.UID != p.Deputy || s.shift.GrantID != g.ID) {
				return errors.New("invalid assignment")
			}
			s.usage[g.ID]++
			s.ops[x.ID] = assignment{Operation: x}
		} else {
			if !exists || old.Acknowledged || old.Operation != x || e.UID != p.Workers[x.Destination] {
				return errors.New("invalid acknowledgment")
			}
			old.Acknowledged = true
			s.ops[x.ID] = old
		}
	default:
		return errors.New("unknown journal event")
	}
	return nil
}

func (r runtime) record(s *state, e event) error {
	name := journalFile
	if e.Kind == issue || e.Kind == revoke {
		name = grantsFile
	}
	f, err := r.stream(name, os.O_WRONLY|os.O_APPEND)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	e.UID, e.Binding = r.uid, r.policy.binding()
	switch e.Kind {
	case setMode:
		if e.At, err = r.trustedTime(s); err != nil {
			return err
		}
	case choosePriority, openQuestion:
		prior, exists := s.priorities[e.Priority.ID]
		a, err := r.decisionAuthority(s, e.Priority.decisionRequest, e.Kind == choosePriority && exists && !e.Priority.Automatic)
		if err != nil {
			return err
		}
		e.At = a.at
		if e.Priority.Automatic && (!a.fallbackReady(prior) || e.Priority.Choice != a.grant.Decision.Fallback) {
			return errors.New("timed default unavailable at commit")
		}
		if a.mode != e.Priority.Mode {
			return errors.New("mode changed before commit")
		}
		if e.Kind == openQuestion {
			e.Priority.Boot, e.Priority.ElapsedNS = a.boot.id, a.boot.ns
		}
	case issue, assign, ack, handoff:
		var g Grant
		var shift *Shift
		switch {
		case e.Grant != nil:
			g = *e.Grant
		case e.Operation != nil:
			g = s.grants[e.Operation.GrantID]
			shift = s.shift
		case e.Shift != nil:
			g = s.grants[e.Shift.GrantID]
			shift = e.Shift
		}
		if e.At, err = r.liveTime(s, g, shift); err != nil {
			return err
		}
	default:
		// A reducing event remains ordered at the last trusted instant when
		// the current clock cannot attest its time, including a future jump.
		if e.At, err = r.trustedTime(s); err != nil {
			e.At = s.last
			e.TimeUncertain = true
		}
	}
	e.At = e.At.UTC()
	if e.Kind == issue {
		e.Grantor = ownerActor
	}
	if e.Kind == revoke {
		e.Owner = ownerActor
		e.RevokedAt = e.At.Format(time.RFC3339Nano)
	}
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if st.Size()+int64(len(data))+1 > streamLimit {
		return errors.New("private journal at capacity; owner reconciliation required")
	}
	if err = s.fold(e, r.policy); err != nil {
		return err
	}
	data = append(data, '\n')
	n, err := f.Write(data)
	if err != nil {
		return err
	}
	if n != len(data) {
		return io.ErrShortWrite
	}
	return f.Sync()
}
