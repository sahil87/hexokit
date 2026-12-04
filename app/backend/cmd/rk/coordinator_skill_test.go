package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"gopkg.in/yaml.v3"
)

func TestCoordinatorSetupLifecycle(t *testing.T) {
	home, _ := setupSandbox(t, nil)
	stubClaudeOnPath(t, true)
	var out bytes.Buffer
	setup := func(uninstall bool, c consent) {
		t.Helper()
		if err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), uninstall, c); err != nil {
			t.Fatal(err)
		}
	}
	portable := filepath.Join(home, ".agents", "skills", "coordinator", "SKILL.md")
	harness := filepath.Join(home, ".claude", "skills", "coordinator", "SKILL.md")
	setup(false, consent{dryRun: true})
	if _, err := os.Stat(portable); !os.IsNotExist(err) {
		t.Fatalf("dry-run placement: %v", err)
	}
	setup(false, consent{yes: true})
	for _, path := range []string{portable, harness} {
		content := readFileOrEmpty(t, path)
		if !strings.Contains(content, "name: coordinator\n") || !strings.Contains(content, "rk skill coordinator") {
			t.Fatalf("missing coordinator pointer at %s", path)
		}
	}
	const local = "local instructions\n"
	if err := os.WriteFile(portable, []byte(local), 0o644); err != nil {
		t.Fatal(err)
	}
	setup(false, consent{yes: true})
	stubClaudeOnPath(t, false)
	setup(true, consent{yes: true})
	if readFileOrEmpty(t, portable) != local {
		t.Fatal("setup changed the owner-managed pointer")
	}
	if _, err := os.Stat(harness); !os.IsNotExist(err) {
		t.Fatalf("owned harness pointer after uninstall: %v", err)
	}
}

func TestCoordinatorConfigSchema(t *testing.T) {
	page, _, err := runSkill(t, "coordinator-config")
	if err != nil {
		t.Fatal(err)
	}
	fence := func(language string) string {
		t.Helper()
		_, rest, ok := strings.Cut(page, "```"+language+"\n")
		body, _, closed := strings.Cut(rest, "\n```")
		if !ok || !closed {
			t.Fatalf("missing %s block", language)
		}
		return body
	}
	var example struct {
		Autonomy struct{ Default string }
		Features map[string]bool
	}
	if err := yaml.Unmarshal([]byte(fence("yaml")), &example); err != nil {
		t.Fatal(err)
	}
	features := []string{"smart", "auto", "deputy", "automatic_retirement", "tier3_writes", "failover"}
	if example.Autonomy.Default != "ask" || len(example.Features) != len(features) {
		t.Fatal("expected attended ask with six explicit switches")
	}
	for _, name := range features {
		if enabled, present := example.Features[name]; !present || enabled {
			t.Errorf("example must explicitly disable %s", name)
		}
	}
	var schema jsonschema.Schema
	if err := json.Unmarshal([]byte(fence("json")), &schema); err != nil {
		t.Fatal(err)
	}
	compiled, err := schema.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, input string
		valid       bool
	}{
		{"shipped example", fence("yaml"), true},
		{"empty defaults", "{}", true},
		{"named seat with areas", "workers: [{name: 'bench / α', role: builder, areas: [tests], machine: desk, target: work, agent: harness-a}]", true},
		{"legacy seat", "workers: [{name: original, role: builder, machine: desk, target: work, agent: harness-a}]", true},
		{"invalid seat areas", "workers: [{name: a, role: builder, areas: tests, machine: desk, target: work, agent: harness-a}]", false},
		{"grant reference", "standing_oks: [review-push]", true},
		{"inline grant", "standing_oks: [{action: push}]", false},
		{"unknown mode", "autonomy: {default: unattended}", false},
		{"negative budget", "budgets: {paid_cap_usd: -1}", false},
		{"unbounded percentage", "context: {stop_new_at: 120%}", false},
		{"unset SSH destination", "machines: {worker: {reach: ssh}}", false},
		{"unknown feature", "features: {answer_prompts: true}", false},
		{"ledger outside records", "ledgers: [{file: ../log.md, purpose: work, closes_when: done}]", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var cfg map[string]any
			if err := yaml.Unmarshal([]byte(tc.input), &cfg); err != nil {
				t.Fatal(err)
			}
			if err := compiled.Validate(cfg); (err == nil) != tc.valid {
				t.Errorf("validation error = %v, want valid = %t", err, tc.valid)
			}
		})
	}
}

func TestCoordinatorSetupPreservesLinkedOperator(t *testing.T) {
	for _, linkDir := range []bool{false, true} {
		name := "file"
		if linkDir {
			name = "directory"
		}
		t.Run(name, func(t *testing.T) {
			home, _ := setupSandbox(t, nil)
			source := operatorPointer.path(home, false)
			target := coordinatorPointer.path(home, false)
			if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
				t.Fatal(err)
			}
			want := operatorPointer.content(false)
			if err := os.WriteFile(source, []byte(want), 0o644); err != nil {
				t.Fatal(err)
			}
			link, dest := target, source
			if linkDir {
				link, dest = filepath.Dir(target), filepath.Dir(source)
			} else if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(dest, link); err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			for _, uninstall := range []bool{false, true} {
				if err := coordinatorPointer.apply(newSinkWriters(&out, &out), bufio.NewReader(strings.NewReader("")), home, uninstall, consent{yes: true}); err != nil {
					t.Fatal(err)
				}
				if readFileOrEmpty(t, source) != want {
					t.Fatal("modified the operator pointer through coordinator alias")
				}
				if _, err := os.Readlink(link); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestCoordinatorInstallIgnoresAbsentHarnessPath(t *testing.T) {
	home, _ := setupSandbox(t, nil)
	stubClaudeOnPath(t, false)
	if err := os.WriteFile(filepath.Join(home, ".claude"), []byte("unused"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := runAgentSetup(newSinkWriters(&out, &out), strings.NewReader(""), false, consent{yes: true}); err != nil {
		t.Fatal(err)
	}
	if readFileOrEmpty(t, coordinatorPointer.path(home, false)) != coordinatorPointer.content(false) {
		t.Fatal("portable coordinator pointer missing")
	}
}

func TestCoordinatorHardRules(t *testing.T) {
	page, _, err := runSkill(t, "coordinator")
	if err != nil {
		t.Fatal(err)
	}
	_, after, found := strings.Cut(page, "## Hard rules\n")
	rules, _, _ := strings.Cut(after, "\n## ")
	if !found {
		t.Fatal("missing hard rules")
	}
	for _, forbidden := range []string{"`--key`", "`rk mux send --force`", "`rk mux kill --force`"} {
		if !strings.Contains(rules, forbidden) {
			t.Errorf("missing explicit prohibition for %s", forbidden)
		}
	}
	for _, policy := range []string{"temporary ask returns to a configured smart default", "minimum pane lines needed for a current indicator, transiently and read-only", "Never forward raw text to another model or write it to any record"} {
		if !strings.Contains(page, policy) {
			t.Errorf("missing owner policy %q", policy)
		}
	}
	if !strings.Contains(page, "If a protected question times out in auto, the deputy parks it.") {
		t.Error("the auto-mode timeout must park a protected question")
	}
}

func TestCoordinatorProvisionedBriefsRequireLiveAcknowledgment(t *testing.T) {
	forms, _, err := runSkill(t, "coordinator-templates")
	if err != nil {
		t.Fatal(err)
	}
	for _, heading := range []string{"Worker brief", "Reviewer brief", "Deputy handoff"} {
		_, rest, found := strings.Cut(forms, "## "+heading+"\n")
		if !found {
			t.Fatalf("missing %s", heading)
		}
		body, _, _ := strings.Cut(rest, "\n## ")
		want := []string{"status through the fixed sudo command", "live unacknowledged operation in queue_order",
			"seat, task, attempt, operation ID, generation and exact brief revision", "Refuse and report",
			"ack through the same command", "Start only after a successful receipt"}
		if heading == "Deputy handoff" {
			want = []string{"dispatch only through assign", "without a matching assignment carries no dispatch authority"}
		}
		for _, rule := range want {
			if !strings.Contains(body, rule) {
				t.Errorf("%s lacks %q", heading, rule)
			}
		}
	}
}

func TestCoordinatorHandoverArchive(t *testing.T) {
	page, _, err := runSkill(t, "coordinator")
	if err != nil {
		t.Fatal(err)
	}
	for _, phrase := range []string{"Every handover or session switch", "rk skill restore", "full transcript file", "Never push them to a results branch, sync them, or feed them to another model automatically"} {
		if !strings.Contains(page, phrase) {
			t.Errorf("missing installed archive instruction %q", phrase)
		}
	}
	forms, _, err := runSkill(t, "coordinator-templates")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(forms, "## Handover\n")
	handover, _, _ := strings.Cut(rest, "\n## ")
	if !strings.Contains(handover, "You are <seat>, continuing\nSeat card → latest handover → project context (/fab-discuss in fab)") {
		t.Error("replacement brief must preserve seat continuity and project startup order")
	}
	if !strings.Contains(forms, "## Seat card") || !strings.Contains(forms, "<seat> session N | handover ID | handover path | archived transcript path") {
		t.Error("missing chronological seat history in the seat card")
	}
	if !strings.Contains(handover, "\nTranscript: <path>\n") {
		t.Error("missing archive link in the handover form")
	}
}
