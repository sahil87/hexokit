package coordinator

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

const decisionConfigFixture = "features: {smart: true, auto: true, deputy: true}\nautonomy: {default: auto, night: auto, auto_timeout: 10m}\nowner: {timezone: Etc/UTC, working_hours: '08:00-18:00'}\n"

func decisionRig(t *testing.T) (*rig, *bootObservation) {
	t.Helper()
	h := newRig(t)
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.r.policy.Repo, h.op.Repo, h.g.Repo = repo, repo, repo
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "coordinator.yaml"), []byte(decisionConfigFixture), 0600); err != nil {
		t.Fatal(err)
	}
	h.g.Decision = DecisionGrant{Operation: h.op.ID, ConfigSHA: fmt.Sprintf("%x", sha256.Sum256([]byte(decisionConfigFixture))), Fallback: "later", Deadline: h.now.Add(8 * time.Minute).Format(time.RFC3339)}
	boot := &bootObservation{"test-boot", int64(time.Hour)}
	h.r.elapsed = func() (bootObservation, error) { return *boot, nil }
	h.start(t)
	h.must(t, h.r.policy.Deputy, assign, h.op)
	return h, boot
}

func TestDecisionExpiryRestoresConfiguredPolicy(t *testing.T) {
	h, _ := decisionRig(t)
	p := h.r.policy
	m := temporaryMode{"owner-mode", "ask", h.now.Add(time.Minute).Format(time.RFC3339)}
	h.denied(t, p.Deputy, setMode, m)
	h.must(t, p.Owner, setMode, m)
	req := decisionRequest{ID: h.op.ID, Generation: h.op.Generation, Choice: "first"}
	h.denied(t, p.Deputy, choosePriority, req)
	h.now = h.now.Add(time.Minute)
	decision := h.must(t, p.Deputy, choosePriority, req).(priorityRecord)
	if decision.Mode != "auto" || decision.Choice != "first" {
		t.Fatal(decision)
	}
	h.must(t, p.Deputy, choosePriority, req)
	req.Choice = "later"
	h.denied(t, p.Deputy, choosePriority, req)
	req.Choice = ""
	h.must(t, p.Owner, undoDecision, req)
	req.Choice = "first"
	h.denied(t, p.Deputy, choosePriority, req)
}

func TestDecisionFallbackRequiresBothClocksAndSameBoot(t *testing.T) {
	h, b := decisionRig(t)
	p := h.r.policy
	q := decisionRequest{ID: h.op.ID, Generation: h.op.Generation}
	h.must(t, p.Deputy, openQuestion, q)
	q.Choice = "first"
	h.denied(t, p.Deputy, choosePriority, q)
	q.Choice = "fallback"
	b.ns += int64(11 * time.Minute)
	h.denied(t, p.Deputy, choosePriority, q)
	h.now = h.now.Add(8 * time.Minute)
	b.ns -= int64(2 * time.Minute)
	h.denied(t, p.Deputy, choosePriority, q)
	b.ns += int64(time.Minute)
	b.id = "other-boot"
	h.denied(t, p.Deputy, choosePriority, q)
	b.id = "test-boot"
	result := h.must(t, p.Deputy, choosePriority, q).(priorityRecord)
	if !result.Automatic || result.Choice != "later" {
		t.Fatal(result)
	}
	h.must(t, p.Deputy, choosePriority, q)
	h.must(t, p.Owner, revoke, revocation{h.g.ID, "stop"})
	h.denied(t, p.Deputy, choosePriority, q)
}

func TestDecisionOwnerAnswerAndUntrustedConfig(t *testing.T) {
	h, _ := decisionRig(t)
	p := h.r.policy
	q := decisionRequest{ID: h.op.ID, Generation: h.op.Generation}
	h.must(t, p.Deputy, openQuestion, q)
	q.Choice = "later"
	h.denied(t, p.Workers[h.g.Destination], choosePriority, q)
	h.must(t, p.Owner, choosePriority, q)
	if err := os.WriteFile(filepath.Join(p.Repo, "coordinator.yaml"), []byte(decisionConfigFixture+"# changed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	h.denied(t, p.Deputy, choosePriority, q)
}

func TestDecisionNightGateAndQueueUndo(t *testing.T) {
	h, _ := decisionRig(t)
	cfg, err := h.r.decisionConfig(h.g)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Autonomy.Night = "smart"
	m, _, err := cfg.effective(h.now, nil)
	if err != nil || m != "smart" {
		t.Fatalf("night %s: %v", m, err)
	}
	cfg.Features.Smart = false
	m, _, err = cfg.effective(h.now, nil)
	if err != nil || m != "ask" {
		t.Fatalf("disabled %s: %v", m, err)
	}
	ops := map[string]assignment{"a": {}, "b": {}, "c": {}, "d": {Acknowledged: true}}
	priority := map[string]priorityRecord{"c": {decisionRequest: decisionRequest{Choice: "first"}}, "a": {decisionRequest: decisionRequest{Choice: "later"}}}
	if got := orderedQueue(ops, priority); !reflect.DeepEqual(got, []string{"c", "b", "a"}) {
		t.Fatal(got)
	}
	r := priority["a"]
	r.Undone = true
	priority["a"] = r
	if got := orderedQueue(ops, priority); !reflect.DeepEqual(got, []string{"c", "a", "b"}) {
		t.Fatal(got)
	}
}
