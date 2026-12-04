package coordinator

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const decisionConfigFixture = "features: {smart: true, auto: true, deputy: true}\nautonomy: {default: auto, night: auto, auto_timeout: 10m}\nowner: {timezone: Etc/UTC, working_hours: '08:00-18:00'}\n"

func decisionRig(t *testing.T) (*rig, *bootObservation) {
	t.Helper()
	return configuredDecisionRig(t, decisionConfigFixture, newRig(t))
}

func configuredDecisionRig(t *testing.T, config string, h *rig) (*rig, *bootObservation) {
	t.Helper()
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.r.policy.Repo, h.op.Repo, h.g.Repo = repo, repo, repo
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "coordinator.yaml"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	h.g.Decision = DecisionGrant{Operation: h.op.ID, ConfigSHA: fmt.Sprintf("%x", sha256.Sum256([]byte(config))), Fallback: "later", Deadline: h.now.Add(8 * time.Minute).Format(time.RFC3339)}
	boot := &bootObservation{"test-boot", int64(time.Hour)}
	h.r.elapsed = func() (bootObservation, error) { return *boot, nil }
	h.r.eligible = func(bool, string) ([]byte, error) { return h.r.policy.readProjectConfig() }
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
	cfg, err := decisionConfig(h.g, []byte(decisionConfigFixture))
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

func TestDecisionReportsAvailableUnresolvedEffects(t *testing.T) {
	h, boot := decisionRig(t)
	p := h.r.policy
	verify := func(want string) {
		t.Helper()
		for _, uid := range []int{p.Owner, p.Deputy} {
			status := h.must(t, uid, status, struct{}{}).(map[string]any)
			caps := status["capabilities"].(map[string]bool)
			if status["policy_mode"] != "auto" || status["mode"] != want || caps["auto"] != (want == "auto") || caps["smart"] != (want != "ask") {
				t.Fatalf("policy=%v live=%v capabilities=%v want %s", status["policy_mode"], status["mode"], caps, want)
			}
		}
	}
	clock := h.r.elapsed
	h.r.elapsed = func() (bootObservation, error) { return bootObservation{}, errors.New("unavailable") }
	verify("smart")
	h.r.elapsed = clock
	verify("smart")
	q := decisionRequest{ID: h.op.ID, Generation: h.op.Generation}
	h.must(t, p.Deputy, openQuestion, q)
	verify("ask")
	h.now = h.now.Add(11 * time.Minute)
	boot.ns += int64(11 * time.Minute)
	verify("auto")
	boot.id = "new-boot"
	verify("ask")
	boot.id = "test-boot"
	q.Choice = "fallback"
	h.must(t, p.Deputy, choosePriority, q)
	verify("ask")
	q.Choice = ""
	h.must(t, p.Owner, undoDecision, q)
	verify("ask")
}

func TestDecisionChecksNightAtCommit(t *testing.T) {
	h := newRig(t)
	h.now = h.now.Add(17*time.Hour + 59*time.Minute + 59*time.Second)
	h.shift.Expires = h.now.Add(time.Hour).Format(time.RFC3339)
	h.g.Expires = h.now.Add(2 * time.Hour).Format(time.RFC3339)
	configuredDecisionRig(t, strings.Replace(decisionConfigFixture, "night: auto", "night: ask", 1), h)
	rechecks := 0
	h.r.eligible = func(bool, string) ([]byte, error) {
		rechecks++
		if rechecks == 2 {
			h.now = h.now.Add(time.Second)
		}
		return h.r.policy.readProjectConfig()
	}
	h.denied(t, h.r.policy.Deputy, choosePriority, decisionRequest{ID: h.op.ID, Generation: h.op.Generation, Choice: "first"})
	state, err := h.r.load()
	if err != nil || len(state.priorities) != 0 || rechecks != 2 {
		t.Fatalf("commit crossed into night: state=%v err=%v checks=%d", state, err, rechecks)
	}
}

func TestGrantRevocationUncertainFuturePreservesTrustedTime(t *testing.T) {
	h := newRig(t)
	h.start(t)
	trusted := h.now
	h.now = trusted.AddDate(5, 0, 0)
	h.clockErr = errors.New("unsynchronized")
	p := h.r.policy
	h.must(t, p.Owner, revoke, revocation{h.g.ID, "stop"})
	h.must(t, p.Deputy, handback, stopRequest{h.shift.ID, 2})
	s, err := h.r.load()
	if err != nil {
		t.Fatal(err)
	}
	if !s.last.Equal(trusted) {
		t.Fatalf("last trusted instant = %v, want %v", s.last, trusted)
	}
	h.now = trusted.Add(time.Second)
	h.clockErr = nil
	h.g.ID = "new-grant"
	h.must(t, p.Owner, issue, h.g)
}

func TestDecisionUnopenedQuestionNeverAdvertisesTimedDefault(t *testing.T) {
	for _, remaining := range []time.Duration{5 * time.Minute, 10 * time.Minute, 30 * time.Minute} {
		t.Run(remaining.String(), func(t *testing.T) {
			h, _ := decisionRig(t)
			h.now = h.now.Add(time.Hour - remaining)
			view := h.must(t, h.r.policy.Deputy, status, struct{}{}).(map[string]any)
			if view["mode"] != "smart" || view["policy_mode"] != "auto" || view["capabilities"].(map[string]bool)["auto"] {
				t.Fatalf("fresh question with %v remaining: mode=%v policy=%v", remaining, view["mode"], view["policy_mode"])
			}
		})
	}
}
