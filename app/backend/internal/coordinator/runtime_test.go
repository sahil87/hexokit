package coordinator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type rig struct {
	r        runtime
	now      time.Time
	clockErr error
	g        Grant
	shift    Shift
	op       Operation
}

func newRig(t *testing.T) *rig {
	t.Helper()
	h := &rig{now: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)}
	dir := t.TempDir()
	for _, name := range []string{grantsFile, journalFile} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p := Policy{Isolated: true, Host: "dispatch", Repo: "/srv/project", Machine: "local", Server: "project", Owner: 11001, Deputy: 11002, Workers: map[string]int{"builder / α": 11003, "reviewer": 11004}, Service: os.Getuid()}
	h.r = runtime{policy: p, dir: dir, clock: func() (time.Time, error) { return h.now, h.clockErr }, eligible: func(bool, string) ([]byte, error) { return nil, nil }}
	h.g = Grant{ID: "g", Actor: deputyActor, Action: assignAction, Repo: p.Repo, Destination: "builder / α", Revision: strings.Repeat("a", 40), Task: "task", Limits: Limits{MaxAssignments: 1}, Expires: h.now.Add(2 * time.Hour).Format(time.RFC3339)}
	h.shift = Shift{ID: "shift", GrantID: "g", Generation: 1, Expires: h.now.Add(time.Hour).Format(time.RFC3339)}
	h.op = Operation{ID: "op", Task: "task", Attempt: 1, GrantID: "g", Generation: 2, Repo: p.Repo, Destination: h.g.Destination, Revision: h.g.Revision}
	return h
}

func (h *rig) call(uid int, v verb, body any) (any, error) {
	r := h.r
	r.uid = uid
	data, err := json.Marshal(map[string]any{"verb": v, "body": body})
	if err != nil {
		return nil, err
	}
	return r.run(context.Background(), bytes.NewReader(data))
}
func (h *rig) must(t *testing.T, uid int, v verb, body any) any {
	t.Helper()
	out, err := h.call(uid, v, body)
	if err != nil {
		t.Fatalf("%s: %v", v, err)
	}
	return out
}
func (h *rig) denied(t *testing.T, uid int, v verb, body any) {
	t.Helper()
	if _, err := h.call(uid, v, body); err == nil {
		t.Fatalf("unexpectedly allowed %s by %d", v, uid)
	}
}
func (h *rig) start(t *testing.T) {
	t.Helper()
	h.must(t, h.r.policy.Owner, issue, h.g)
	h.must(t, h.r.policy.Owner, handoff, h.shift)
}
func TestPrivateAssignmentRoundTrip(t *testing.T) {
	h := newRig(t)
	p := h.r.policy
	h.start(t)
	h.must(t, p.Owner, handoff, h.shift)
	h.must(t, p.Deputy, assign, h.op)
	h.must(t, p.Deputy, assign, h.op)
	h.denied(t, p.Owner, assign, h.op)
	h.denied(t, p.Workers["reviewer"], ack, h.op)
	h.must(t, p.Workers[h.g.Destination], ack, h.op)
	h.must(t, p.Workers[h.g.Destination], ack, h.op)
	h.denied(t, p.Workers[h.g.Destination], issue, h.g)
	receipt := h.must(t, p.Owner, status, struct{}{}).(map[string]any)
	ops := receipt["assignments"].(map[string]assignment)
	if len(ops) != 1 || !ops["op"].Acknowledged || receipt["generation"] != uint64(2) {
		t.Fatalf("incomplete receipt: %v", receipt)
	}
	worker := h.must(t, p.Workers["reviewer"], status, struct{}{}).(map[string]any)
	if len(worker["assignments"].(map[string]assignment)) != 0 || worker["grants"] != nil {
		t.Fatal("another worker's scope leaked")
	}
	h.must(t, p.Deputy, handback, stopRequest{"shift", 2})
	h.must(t, p.Deputy, handback, stopRequest{"shift", 2})
	h.denied(t, p.Deputy, assign, h.op)
	h.denied(t, p.Owner, handoff, h.shift)
	g := h.g
	g.Actor = ownerActor
	g.ID = "owner-grant"
	h.must(t, p.Owner, issue, g)
	op := h.op
	op.ID = "owner-op"
	op.GrantID = g.ID
	op.Generation = 3
	op.Attempt++
	h.must(t, p.Owner, assign, op)
	h.denied(t, p.Deputy, assign, op)
	h.must(t, p.Workers[g.Destination], ack, op)
}

func TestLiveScopeOnRetriesAndExpiry(t *testing.T) {
	h := newRig(t)
	p := h.r.policy
	h.start(t)
	h.must(t, p.Deputy, assign, h.op)
	for _, edit := range []func(*Operation){
		func(x *Operation) { x.ID = "another"; x.Attempt++ }, func(x *Operation) { x.Repo += "/other" },
		func(x *Operation) { x.Task = "other" }, func(x *Operation) { x.Revision = strings.Repeat("b", 40) },
		func(x *Operation) { x.Destination = "reviewer" }, func(x *Operation) { x.Attempt++ }, func(x *Operation) { x.Generation-- }, func(x *Operation) { x.GrantID = "other" },
	} {
		x := h.op
		edit(&x)
		h.denied(t, p.Deputy, assign, x)
		h.denied(t, p.Workers[h.g.Destination], ack, x)
	}
	h.clockErr = errors.New("unsynced")
	h.denied(t, p.Deputy, assign, h.op)
	h.clockErr = nil
	h.now = h.now.Add(-time.Hour)
	h.denied(t, p.Deputy, assign, h.op)
	h.now = h.now.Add(2 * time.Hour)
	h.denied(t, p.Deputy, assign, h.op)
	h.denied(t, p.Workers[h.g.Destination], ack, h.op)
	h.must(t, p.Owner, cancel, stopRequest{"shift", 2})
	h.now = h.now.Add(time.Hour)
	h.denied(t, p.Owner, issue, h.g)
}
func TestGrantRevocationTerminalAndScopeBound(t *testing.T) {
	h := newRig(t)
	p := h.r.policy
	for _, edit := range []func(*Grant){func(g *Grant) { g.Actor = "self" }, func(g *Grant) { g.Action = "exec" }, func(g *Grant) { g.Repo = "/tmp" }, func(g *Grant) { g.Destination = "missing" }, func(g *Grant) { g.Revision = "HEAD" }, func(g *Grant) { g.Expires = "tomorrow" }, func(g *Grant) { g.Limits.MaxAssignments = 0 }} {
		g := h.g
		edit(&g)
		h.denied(t, p.Owner, issue, g)
	}
	h.start(t)
	g := h.g
	g.Limits.MaxAssignments++
	h.denied(t, p.Owner, issue, g)
	h.denied(t, p.Deputy, revoke, revocation{"g", "stop"})
	h.must(t, p.Owner, revoke, revocation{"g", "stop"})
	h.must(t, p.Owner, revoke, revocation{"g", "stop"})
	h.denied(t, p.Owner, issue, h.g)
	h.denied(t, p.Deputy, assign, h.op)
	h.clockErr = errors.New("unreliable")
	h.must(t, p.Owner, cancel, stopRequest{"shift", 2})
}
func TestConcurrentTransferAndAssignment(t *testing.T) {
	h := newRig(t)
	p := h.r.policy
	h.must(t, p.Owner, issue, h.g)
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, id := range []string{"a", "b"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			x := h.shift
			x.ID = id
			_, err := h.call(p.Owner, handoff, x)
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	ok := 0
	for err := range results {
		if err == nil {
			ok++
		}
	}
	if ok != 1 {
		t.Fatalf("transfers succeeded: %d", ok)
	}
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := h.call(p.Deputy, assign, h.op)
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	s, err := h.r.load()
	if err != nil || s.usage["g"] != 1 || len(s.ops) != 1 {
		t.Fatalf("state: %v %v", s, err)
	}
}

func TestShiftAuthorityIndependentOfCron(t *testing.T) {
	h := newRig(t)
	// The service has no cron store. An ordinary file in its place also
	// catches accidental provisioning or access by a privileged request.
	h.r.policy.StateHome = t.TempDir()
	marker := filepath.Join(h.r.policy.StateHome, "cron")
	if err := os.WriteFile(marker, []byte("unavailable"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.start(t)
	p := h.r.policy
	h.must(t, p.Deputy, assign, h.op)
	h.now = h.now.Add(time.Hour)
	h.denied(t, p.Deputy, assign, h.op)
	h.must(t, p.Owner, cancel, stopRequest{h.shift.ID, 2})
	h.denied(t, p.Deputy, assign, h.op)
	h.denied(t, p.Owner, verb("reconcile"), struct{}{})
	data, err := os.ReadFile(marker)
	if err != nil || string(data) != "unavailable" {
		t.Fatal("executor modified cron")
	}
}

func TestLegacyReminderReceiptReplay(t *testing.T) {
	h := newRig(t)
	h.start(t)
	r := event{Kind: "reconcile", UID: h.r.policy.Owner, At: h.now, Binding: h.r.policy.binding()}
	appendRow := func(e event) {
		f, err := os.OpenFile(filepath.Join(h.r.dir, journalFile), os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = json.NewEncoder(f).Encode(e); err != nil {
			t.Fatal(err)
		}
	}
	appendRow(r)
	h.must(t, h.r.policy.Deputy, assign, h.op)
	h.must(t, h.r.policy.Deputy, handback, stopRequest{h.shift.ID, 2})
	r.UID = h.r.policy.Deputy
	path := filepath.Join(h.r.dir, journalFile)
	verified, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		alter func(*event)
	}{
		{"unknown event", func(e *event) { e.Kind = "unknown" }},
		{"unexpected operation", func(e *event) { e.Operation = &h.op }},
		{"unbound caller", func(e *event) { e.UID = h.r.policy.Workers[h.op.Destination] }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := r
			tc.alter(&bad)
			appendRow(bad)
			h.denied(t, h.r.policy.Owner, status, struct{}{})
			if err := os.WriteFile(path, verified, 0o600); err != nil {
				t.Fatal(err)
			}
		})
	}
	appendRow(r)
	h.must(t, h.r.policy.Owner, status, struct{}{})
	appendRow(r)
	h.denied(t, h.r.policy.Owner, status, struct{}{})
}

func TestStoreAndPolicyFailClosed(t *testing.T) {
	for _, mutate := range []func(*testing.T, *rig){
		func(t *testing.T, h *rig) {
			if err := os.Chmod(filepath.Join(h.r.dir, grantsFile), 0o644); err != nil {
				t.Fatal(err)
			}
		},
		func(t *testing.T, h *rig) {
			path := filepath.Join(h.r.dir, journalFile)
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(h.r.dir, grantsFile), path); err != nil {
				t.Fatal(err)
			}
		},
		func(t *testing.T, h *rig) {
			if err := os.Link(filepath.Join(h.r.dir, journalFile), filepath.Join(h.r.dir, "alias")); err != nil {
				t.Fatal(err)
			}
		},
		func(t *testing.T, h *rig) {
			if err := os.WriteFile(filepath.Join(h.r.dir, journalFile), []byte("{"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		func(t *testing.T, h *rig) { h.r.policy.Host = "changed-binding" },
	} {
		h := newRig(t)
		h.start(t)
		mutate(t, h)
		h.denied(t, h.r.policy.Deputy, assign, h.op)
	}
	h := newRig(t)
	p := h.r.policy
	r := h.r
	r.uid = p.Workers[h.g.Destination]
	for _, raw := range []string{`{"verb":"grant","body":{}}`, `{"verb":"exec","body":{}}`, `{"verb":"status","actor":"owner","body":{}}`, `{"verb":"status","body":{},"command":"id"}`, `{"verb":"status","body":{}} {}`} {
		if _, err := r.run(context.Background(), strings.NewReader(raw)); err == nil {
			t.Fatal("malformed/unauthorized request accepted")
		}
	}
}

func TestPolicyBinding(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p := Policy{Isolated: true, Host: "local", Server: "work", Machine: "desk", Repo: filepath.Join(dir, "repo"), StateHome: filepath.Join(dir, "hexokit"), Owner: 201, Service: 202, Deputy: 203, Workers: map[string]int{"seat": 204}}
	for _, path := range []string{p.StateHome, filepath.Join(p.Repo, ".git")} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.validate("local", 204); err != nil {
		t.Fatal(err)
	}
	for _, uid := range []int{0, 202, 999} {
		if err := p.validate("local", uid); err == nil {
			t.Fatalf("accepted uid %d", uid)
		}
	}
	if err := p.validate("other", 201); err == nil {
		t.Fatal("foreign dispatch host accepted")
	}
	for _, uid := range []int{201, 202, 203, 0} {
		p.Workers["seat"] = uid
		if err := p.validate("local", 201); err == nil {
			t.Fatal("shared principal accepted")
		}
	}
}
