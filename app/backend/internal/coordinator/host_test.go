package coordinator

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
)

func TestProjectGateReadsLiveMachineAndSeat(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p := Policy{Repo: dir, Machine: "desk"}
	if err = os.Mkdir(filepath.Join(dir, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	topic, err := os.ReadFile(filepath.Join("..", "..", "cmd", "rk", "skill", "coordinator-config.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := bytes.Cut(topic, []byte("```json\n"))
	raw, _, _ := bytes.Cut(rest, []byte("\n```"))
	var schema jsonschema.Schema
	if err = json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	compiled, err := schema.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	work := "workers: [{name: builder, machine: desk, target: work, agent: harness, role: builder}]\n"
	on := "features: {deputy: true}\n"
	local := "machines: {desk: {reach: local, always_on: true}}\n"
	path := filepath.Join(dir, "coordinator.yaml")
	for _, tc := range []struct {
		cfg        string
		deputy, ok bool
	}{
		{on + local + work, true, true}, {local + work, false, true}, {local + work, true, false},
		{on + "machines: {desk: {reach: local, always_on: true, sleeps: true}}\n" + work, true, false},
		{on + "machines: {desk: {reach: ssh, host: remote, always_on: true}}\n" + work, true, false},
		{on + local, true, false}, {on + local + work + "\n---\n{}", true, false},
		{on + local + work + "unknown: true", true, false},
	} {
		if err = os.WriteFile(path, []byte(tc.cfg), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err = p.checkProject(compiled, tc.deputy, "builder"); (err == nil) != tc.ok {
			t.Fatalf("gate result %v for %s", err, tc.cfg)
		}
	}
	if err = os.Rename(path, path+".other"); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(path+".other", path); err != nil {
		t.Fatal(err)
	}
	if _, err = p.readProjectConfig(); err == nil {
		t.Fatal("followed config link")
	}
}

func TestAmbiguousRequestDoesNotSelectOneBound(t *testing.T) {
	for _, data := range []string{`{"verb":"grant","verb":"status","body":{}}`, `{"verb":"grant","body":{"limits":{"max_assignments":1,"MAX_ASSIGNMENTS":2}}}`} {
		var r request
		if err := decode([]byte(data), &r); err == nil {
			t.Fatal("accepted repeated bound")
		}
	}
}
