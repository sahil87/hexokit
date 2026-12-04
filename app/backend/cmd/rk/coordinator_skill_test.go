package main

import (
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
