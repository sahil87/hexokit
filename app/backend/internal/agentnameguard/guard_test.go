package agentnameguard

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// allowEntry is one file or directory that may carry agent CLI name literals,
// with the reason the table would otherwise grow there.
type allowEntry struct {
	path   string // slash-separated, relative to app/backend
	dir    bool
	reason string
}

// allowlist is whatever the guard found when KC landed. A stale entry fails the
// test too, so an entry is removed when its site goes away.
var allowlist = []allowEntry{
	// KB deletes these in its own change; the tables there are its removals.
	{path: "internal/transcript", dir: true, reason: "removed by KB"},
	{path: "internal/riff/riff.go", reason: "removed by KB"},
	{path: "internal/riff/shell.go", reason: "removed by KB"},
	{path: "internal/riff/gig.go", reason: "removed by KB"},
	{path: "api/fork.go", reason: "removed by KB"},
	{path: "cmd/rk/cron_respawn_session.go", reason: "removed by KB"},
	{path: "internal/snapshot/restorable.go", reason: "removed by KB"},
	// Parked with gig's chat state.
	{path: "internal/codexstate", dir: true, reason: "parked until gig chat state"},
	{path: "internal/tmux/agent_codex.go", reason: "parked until gig chat state"},
	// The one-release hand-over file.
	{path: "cmd/rk/agent_setup_legacy.go", reason: "the run-kit hand-over, deleted one release on"},
}

// skipNames are directory names never scanned anywhere: a testdata tree holds
// fixtures, not production tables. Everything else under app/backend/ is
// scanned — build output that is compiled in (build/embed.go) included.
var skipNames = map[string]bool{"testdata": true}

// skipPaths are the two test-support trees the intake names.
var skipPaths = []string{"internal/testutil", "internal/gigfacts/gigfactstest"}

// finding is one offending literal.
type finding struct {
	path    string
	line    int
	literal string
}

// fixtureNames reads the agent CLI names from the committed `gig clis` fixture:
// every definition name, process.binary and process.comm.
func fixtureNames() (map[string]bool, error) {
	raw, err := os.ReadFile(filepath.Join("..", "gigfacts", "testdata", "clis-full.json"))
	if err != nil {
		return nil, err
	}
	var env struct {
		Result []struct {
			Name    string `json:"name"`
			Process struct {
				Binary string   `json:"binary"`
				Comm   []string `json:"comm"`
			} `json:"process"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, err
	}
	names := map[string]bool{}
	add := func(s string) {
		if s = strings.ToLower(strings.TrimSpace(s)); s != "" {
			names[s] = true
		}
	}
	for _, cli := range env.Result {
		add(cli.Name)
		add(cli.Process.Binary)
		for _, comm := range cli.Process.Comm {
			add(comm)
		}
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("gig fixture named no CLIs")
	}
	return names, nil
}

// scan parses every non-test .go file under root and collects string literals
// that exactly equal an agent CLI name. Import paths are skipped; a test file
// and a testdata/testutil tree are excluded.
func scan(root string, names map[string]bool) ([]finding, error) {
	var out []finding
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relPath, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		relPath = filepath.ToSlash(relPath)
		if d.IsDir() {
			if skipNames[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		for _, skip := range skipPaths {
			if relPath == skip || strings.HasPrefix(relPath, skip+"/") {
				return nil
			}
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		rel := relPath
		ast.Inspect(file, func(n ast.Node) bool {
			if _, ok := n.(*ast.ImportSpec); ok {
				return false
			}
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			value, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			value = strings.ToLower(strings.TrimSpace(value))
			if names[value] {
				out = append(out, finding{path: rel, line: fset.Position(lit.Pos()).Line, literal: value})
			}
			return true
		})
		return nil
	})
	sort.Slice(out, func(i, j int) bool {
		if out[i].path != out[j].path {
			return out[i].path < out[j].path
		}
		return out[i].line < out[j].line
	})
	return out, err
}

// allowed reports whether path matches an allowlist entry.
func allowed(path string) bool {
	for _, e := range allowlist {
		if e.dir && strings.HasPrefix(path, e.path+"/") {
			return true
		}
		if !e.dir && path == e.path {
			return true
		}
	}
	return false
}

// carried reports whether a finding sits under the entry.
func carried(e allowEntry, findings []finding) bool {
	for _, f := range findings {
		if (e.dir && strings.HasPrefix(f.path, e.path+"/")) || (!e.dir && f.path == e.path) {
			return true
		}
	}
	return false
}

// TestNoAgentCLITables fails when an agent CLI name appears as a string literal
// outside the allowlist, or when an allowlist entry no longer carries one.
func TestNoAgentCLITables(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	names, err := fixtureNames()
	if err != nil {
		t.Fatalf("read the gig fixture: %v", err)
	}
	findings, err := scan(root, names)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	var problems []string
	for _, f := range findings {
		if !allowed(f.path) {
			problems = append(problems, fmt.Sprintf("%s:%d: %q is an agent CLI name — ask gig for the fact (internal/gigfacts) or, if this site is parked, add a reasoned allowlist entry", f.path, f.line, f.literal))
		}
	}
	for _, e := range allowlist {
		if !carried(e, findings) {
			problems = append(problems, fmt.Sprintf("stale allowlist entry %q — it no longer carries an agent CLI literal; remove it", e.path))
		}
	}
	sort.Strings(problems)
	for _, p := range problems {
		t.Error(p)
	}
}

// TestScanFindsExactLiteralsOnly pins the guard's shape: a literal that is
// exactly a CLI name is a finding, while an import path, a test file and a
// testdata tree are not.
func TestScanFindsExactLiteralsOnly(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"a.go":           "package x\n\nimport \"rk/internal/codexstate\"\n\nvar p = \"claude\"\nvar q = \"rk/internal/codexstate\"\n",
		"b_test.go":      "package x\n\nvar p = \"claude\"\n",
		"testdata/c.go":  "package c\n\nvar p = \"claude\"\n",
		"unrelated/d.go": "package d\n\nvar p = \"claude-code\"\nvar q = \"provider claude\"\n",
	}
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	findings, err := scan(dir, map[string]bool{"claude": true, "claude-code": true})
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	var got []string
	for _, f := range findings {
		got = append(got, f.path+":"+f.literal)
	}
	want := []string{"a.go:claude", "unrelated/d.go:claude-code"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("findings = %v, want %v", got, want)
	}
}
