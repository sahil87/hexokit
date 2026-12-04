package main

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Exercise the exact renderer and example an installed skill gives the coordinator.
func TestCoordinatorOwnerProjection(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal("testing the installed renderer requires python3")
	}
	block := func(language string) string {
		t.Helper()
		_, body, found := strings.Cut(string(skillCoordinatorViewTopic), "```"+language+"\n")
		code, _, closed := strings.Cut(body, "\n```")
		if !found || !closed {
			t.Fatalf("missing %s block", language)
		}
		return code
	}
	var awkProgram string
	for line := range strings.SplitSeq(block("sh"), "\n") {
		if program, ok := strings.CutPrefix(line, "awk '"); ok {
			awkProgram, _, _ = strings.Cut(program, "' ")
		}
	}
	if awkProgram == "" {
		t.Fatal("missing documented extraction command")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	extract := exec.CommandContext(ctx, "awk", awkProgram)
	extract.Stdin = strings.NewReader(string(skillCoordinatorViewTopic))
	source, err := extract.Output()
	if err != nil || string(source) != block("python")+"\n" {
		t.Fatalf("shipped awk did not extract the complete renderer: %v", err)
	}
	render := func(sample string) (string, error) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, python, "-c", string(source))
		cmd.Stdin = strings.NewReader(sample)
		out, err := cmd.Output()
		return string(out), err
	}
	sample := block("json")
	if !json.Valid([]byte(sample)) {
		t.Fatal("invalid documented snapshot")
	}
	altered := strings.NewReplacer(`["D1"]`, `["D1","D1"]`, "testing the build", "<testing>").Replace(sample)
	out, err := render(altered)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"&lt;testing&gt;", "Q1", "Build · Docs", "Restore the prior queue order",
		"Decisions: 1", "Review rounds: 0", "Switches: unknown", "Tier 1: 20m", "Tier 2: 10m", "As of 2026-01-01 06:01:00 -0500 · America/New_York", "Tier 3: 0s", "Unobserved: 30m"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	duplicate := strings.Replace(sample, `"waiting":[`, `"waiting":[{"id":"Q1","question":"Which target?","options":["Build"],"recommend":"Build"},`, 1)
	if out, err := render(duplicate); err == nil || out != "" {
		t.Fatal("two open questions shared an answer ID")
	}
	for _, tc := range []struct{ old, replacement string }{
		{`"id":"Q1"`, `"id":" Q1"`},
		{`"recommend":"Build"`, `"recommend":"Skip"`},
		{`10:30:00Z",2]`, `10:30:00Z",5]`},
		{`10:30:00Z",2]`, `12:30:00Z",2]`},
		{`"seats":[`, `"seats":[{"name":"builder-a","decisions":[],"rounds":[],"switches":[],"intervals":[]},`},
	} {
		if html, err := render(strings.Replace(sample, tc.old, tc.replacement, 1)); err == nil || html != "" {
			t.Errorf("accepted invalid field %q", tc.replacement)
		}
	}
	empty := strings.Split(sample, `"waiting":`)[0] + `"waiting":[],"recent":[],"seats":[]}`
	if html, err := render(empty); err != nil || !strings.Contains(html, "No open questions.") || !strings.Contains(html, "No recent decisions.") {
		t.Fatal("verified empty collections did not render")
	}
	overlap := strings.Replace(sample, `00Z",1],["2026-01-01T10:20:00Z`, `00Z",1],["2026-01-01T10:10:00Z`, 1)
	if partial, err := render(overlap); err == nil || partial != "" {
		t.Fatal("overlapping measurements produced a report")
	}
}
