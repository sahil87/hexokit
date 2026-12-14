package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hexokit/internal/gigfacts"
	"hexokit/internal/shellq"
)

// Every operator-skill test runs against a t.TempDir() home and a stubbed
// `gig skills dirs`, so the host's gig and PATH never decide placements.

// skillCLI is one CLI the stubbed `gig skills dirs` knows.
type skillCLI struct {
	name      string
	dirs      []string
	installed bool
}

// stubSkillCLIs answers `gig skills dirs [<cli>]` from the given CLIs: the
// no-cli read lists installed ones, a named read lists the CLI whether installed
// or not.
func stubSkillCLIs(t *testing.T, clis ...skillCLI) {
	t.Helper()
	orig := gigSkillDirsFn
	gigSkillDirsFn = func(_ context.Context, cli string) ([]gigfacts.SkillDirs, error) {
		rows := []gigfacts.SkillDirs{}
		for _, c := range clis {
			if cli != "" && c.name != cli {
				continue
			}
			if cli == "" && !c.installed {
				continue
			}
			rows = append(rows, gigfacts.SkillDirs{CLI: c.name, Dirs: c.dirs})
		}
		// A CLI gig defines always answers a directory read; one this stub does
		// not model answers an empty list, like a definition without `skills`.
		return rows, nil
	}
	t.Cleanup(func() { gigSkillDirsFn = orig })
}

// claudeAndCodex is the v0.5.3 shape: claude reads only its own directory,
// codex also reads the neutral root.
func claudeAndCodex(home string) []skillCLI {
	return []skillCLI{
		{name: "claude", dirs: []string{filepath.Join(home, ".claude", "skills")}, installed: true},
		{name: "codex", dirs: []string{filepath.Join(home, ".codex", "skills"), filepath.Join(home, ".agents", "skills")}, installed: true},
	}
}

// runOperatorSkill runs one applyOperatorSkill pass and returns its output.
func runOperatorSkill(t *testing.T, home string, uninstall bool, cons consent) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := applyOperatorSkill(newSinkWriters(&out, &out), bufio.NewReader(strings.NewReader("")), home, uninstall, cons)
	return out.String(), err
}

func perCLIPath(home, dir string) string {
	return filepath.Join(dir, operatorSkillName, operatorSkillFile)
}

func TestOperatorSkillInstallBothPlacements(t *testing.T) {
	home := t.TempDir()
	stubSkillCLIs(t, claudeAndCodex(home)...)
	if _, err := runOperatorSkill(t, home, false, consent{yes: true}); err != nil {
		t.Fatal(err)
	}
	neutral := operatorSkillNeutralPath(home)
	if got := readFileOrEmpty(t, neutral); got != operatorSkillContent(false) {
		t.Errorf("%s =\n%s\nwant\n%s", neutral, got, operatorSkillContent(false))
	}
	claude := perCLIPath(home, filepath.Join(home, ".claude", "skills"))
	if got := readFileOrEmpty(t, claude); got != operatorSkillContent(true) {
		t.Errorf("%s =\n%s\nwant\n%s", claude, got, operatorSkillContent(true))
	}
	if !strings.Contains(operatorSkillContent(true), "disable-model-invocation: true") {
		t.Error("the per-CLI copy must disable model invocation")
	}
	if strings.Contains(operatorSkillContent(false), "disable-model-invocation") {
		t.Error("the harness-neutral copy must keep to the portable frontmatter fields")
	}
	// codex's directories already include the neutral root: no second copy.
	if _, err := os.Stat(perCLIPath(home, filepath.Join(home, ".codex", "skills"))); !os.IsNotExist(err) {
		t.Errorf("a CLI reading the neutral root got an extra copy (stat err %v)", err)
	}
}

func TestOperatorSkillNeutralOnlyWhenNoCLIInstalled(t *testing.T) {
	home := t.TempDir()
	stubSkillCLIs(t, skillCLI{name: "claude", dirs: []string{filepath.Join(home, ".claude", "skills")}})
	if _, err := runOperatorSkill(t, home, false, consent{yes: true}); err != nil {
		t.Fatal(err)
	}
	if readFileOrEmpty(t, operatorSkillNeutralPath(home)) == "" {
		t.Error("the ~/.agents copy is unconditional")
	}
	if _, err := os.Stat(filepath.Join(home, ".claude")); !os.IsNotExist(err) {
		t.Errorf("no claude skills dir may be created for an uninstalled CLI (stat err %v)", err)
	}
}

func TestOperatorSkillDuplicateTargetsWrittenOnce(t *testing.T) {
	home := t.TempDir()
	shared := filepath.Join(home, ".shared", "skills")
	stubSkillCLIs(t,
		skillCLI{name: "one", dirs: []string{shared}, installed: true},
		skillCLI{name: "two", dirs: []string{shared}, installed: true},
	)
	out, err := runOperatorSkill(t, home, false, consent{yes: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(out, "wrote"); got != 2 {
		t.Errorf("writes = %d, want 2 (neutral + one shared target): %s", got, out)
	}
}

func TestOperatorSkillCLAUDEConfigDirHonored(t *testing.T) {
	home := t.TempDir()
	configDir := filepath.Join(t.TempDir(), "claude-config")
	stubSkillCLIs(t, skillCLI{name: "claude", dirs: []string{filepath.Join(configDir, "skills")}, installed: true})
	if _, err := runOperatorSkill(t, home, false, consent{yes: true}); err != nil {
		t.Fatal(err)
	}
	if readFileOrEmpty(t, perCLIPath(home, filepath.Join(configDir, "skills"))) == "" {
		t.Error("the claude copy did not follow CLAUDE_CONFIG_DIR")
	}
}

func TestOperatorSkillIdempotent(t *testing.T) {
	home := t.TempDir()
	stubSkillCLIs(t, claudeAndCodex(home)...)
	if _, err := runOperatorSkill(t, home, false, consent{yes: true}); err != nil {
		t.Fatal(err)
	}
	out, err := runOperatorSkill(t, home, false, consent{yes: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(out, "already installed") != 2 || strings.Contains(out, "wrote") {
		t.Errorf("re-run output = %q, want two no-op lines and no writes", out)
	}
}

func TestOperatorSkillDryRunWritesNothing(t *testing.T) {
	home := t.TempDir()
	stubSkillCLIs(t, claudeAndCodex(home)...)
	out, err := runOperatorSkill(t, home, false, consent{yes: true, dryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		operatorSkillNeutralPath(home),
		perCLIPath(home, filepath.Join(home, ".claude", "skills")),
	} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("dry run wrote %s (stat err %v)", path, err)
		}
	}
	if !strings.Contains(out, "+++ proposed") {
		t.Errorf("dry run output = %q, want the proposed body", out)
	}
}

func TestOperatorSkillNonInteractiveRefuses(t *testing.T) {
	home := t.TempDir()
	stubSkillCLIs(t, claudeAndCodex(home)...)
	_, err := runOperatorSkill(t, home, false, consent{})
	if !errors.Is(err, errNonInteractiveConsent) {
		t.Errorf("err = %v, want errNonInteractiveConsent", err)
	}
}

// A file at the placement path without the marker is the user's: never
// overwritten on install, never removed on uninstall.
func TestOperatorSkillForeignFileUntouched(t *testing.T) {
	home := t.TempDir()
	stubSkillCLIs(t, claudeAndCodex(home)...)
	stubGigFactsRead(t, "claude", "codex")
	path := operatorSkillNeutralPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	const mine = "---\nname: operator\n---\nmy own skill\n"
	if err := os.WriteFile(path, []byte(mine), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, uninstall := range []bool{false, true} {
		if _, err := runOperatorSkill(t, home, uninstall, consent{yes: true}); err != nil {
			t.Fatal(err)
		}
		if got := readFileOrEmpty(t, path); got != mine {
			t.Errorf("uninstall=%v rewrote the user's file: %q", uninstall, got)
		}
	}
}

// stubGigFactsRead answers the uninstall enumeration (a fresh `gig clis
// --json --full` read) with the named CLIs.
func stubGigFactsRead(t *testing.T, names ...string) {
	t.Helper()
	orig := gigFactsReadFn
	gigFactsReadFn = func(context.Context) (gigfacts.Facts, error) {
		clis := make([]gigfacts.CLI, 0, len(names))
		for _, name := range names {
			clis = append(clis, gigfacts.CLI{Name: name})
		}
		return gigfacts.Facts{CLIs: clis}, nil
	}
	t.Cleanup(func() { gigFactsReadFn = orig })
}

// Uninstall removes both placements even when the CLI is no longer installed,
// removes only SKILL.md, and prunes the directory only when nothing else is in
// it.
func TestOperatorSkillUninstall(t *testing.T) {
	home := t.TempDir()
	stubSkillCLIs(t, claudeAndCodex(home)...)
	stubGigFactsRead(t, "claude", "codex")
	if _, err := runOperatorSkill(t, home, false, consent{yes: true}); err != nil {
		t.Fatal(err)
	}
	claudePath := perCLIPath(home, filepath.Join(home, ".claude", "skills"))
	extra := filepath.Join(filepath.Dir(claudePath), "notes.md")
	if err := os.WriteFile(extra, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	// claude is no longer installed; uninstall still computes its target.
	stubSkillCLIs(t, claudeAndCodex(home)...)
	if _, err := runOperatorSkill(t, home, true, consent{yes: true}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{operatorSkillNeutralPath(home), claudePath} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s survived uninstall (stat err %v)", path, err)
		}
	}
	if _, err := os.Stat(filepath.Dir(operatorSkillNeutralPath(home))); !os.IsNotExist(err) {
		t.Errorf("empty ~/.agents operator dir not pruned (stat err %v)", err)
	}
	if readFileOrEmpty(t, extra) != "mine" {
		t.Error("a user file beside the claude SKILL.md was removed")
	}
}

func TestOperatorSkillPlacementFollowsGigDirs(t *testing.T) {
	home := t.TempDir()
	stubSkillCLIs(t, claudeAndCodex(home)...)
	if got, ok := operatorSkillPlacement(home, "claude"); !ok || got != perCLIPath(home, filepath.Join(home, ".claude", "skills")) {
		t.Errorf("claude placement = %s, %v, want its per-CLI copy", got, ok)
	}
	if got, ok := operatorSkillPlacement(home, "codex"); !ok || got != operatorSkillNeutralPath(home) {
		t.Errorf("codex placement = %s, %v, want the neutral copy", got, ok)
	}
	// A CLI gig cannot resolve has no placement to trust.
	if got, ok := operatorSkillPlacement(home, "no-such-cli"); ok {
		t.Errorf("unknown CLI placement = %s, %v, want no placement", got, ok)
	}
	// A resolved CLI with no user directory reads nothing: no placement.
	stubSkillCLIs(t, skillCLI{name: "bare", installed: true})
	if got, ok := operatorSkillPlacement(home, "bare"); ok {
		t.Errorf("dir-less CLI placement = %s, %v, want no placement", got, ok)
	}
}

// TestOperatorSkillUninstallReportsLookupErrors: a failed skill-directory read
// must fail the uninstall naming the CLI, not silently leave a skill behind.
func TestOperatorSkillUninstallReportsLookupErrors(t *testing.T) {
	home := t.TempDir()
	stubGigFactsRead(t, "claude", "codex")
	orig := gigSkillDirsFn
	gigSkillDirsFn = func(_ context.Context, cli string) ([]gigfacts.SkillDirs, error) {
		if cli == "codex" {
			return nil, fmt.Errorf("gig exploded")
		}
		return []gigfacts.SkillDirs{{CLI: cli, Dirs: []string{filepath.Join(home, "."+cli, "skills")}}}, nil
	}
	t.Cleanup(func() { gigSkillDirsFn = orig })

	_, err := runOperatorSkill(t, home, true, consent{yes: true})
	if err == nil || !strings.Contains(err.Error(), "codex") || !strings.Contains(err.Error(), "gig exploded") {
		t.Fatalf("uninstall error = %v, want the failing CLI named", err)
	}
}

// TestOperatorSkillUninstallUsesCurrentDefinitions: uninstall enumerates gig's
// CURRENT definitions — a fresh `gig clis --json --full` read, not the identity
// cache — so a CLI added after the cache was written is still cleaned up. The
// stub gig answers from data files beside it, so the definitions change without
// the gig executable (and the cache's recorded identity) changing.
func TestOperatorSkillUninstallUsesCurrentDefinitions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	dir := t.TempDir()
	clisJSON := func(withNew bool) string {
		rows := `[{"name":"claude","installed":true,"process":{"binary":"claude"}}]`
		if withNew {
			rows = strings.TrimSuffix(rows, "]") + `,{"name":"newcli","installed":true,"process":{"binary":"newcli"}}]`
		}
		return `{"schema":1,"result":` + rows + `}`
	}
	claudeDirs := filepath.Join(home, ".claude", "skills")
	newDirs := filepath.Join(home, ".newcli", "skills")
	row := func(cli, dir string) string {
		return fmt.Sprintf(`{"cli":%q,"dirs":[%q]}`, cli, dir)
	}
	// answers.sh is the stub's data file. Shell builtins only — PATH holds
	// nothing but the stub dir, so no external command (cat included) may run.
	writeGigData := func(withNew bool) {
		perCLI := map[string]string{
			"claude": `{"schema":1,"result":[` + row("claude", claudeDirs) + `]}`,
		}
		all := `{"schema":1,"result":[` + row("claude", claudeDirs)
		if withNew {
			perCLI["newcli"] = `{"schema":1,"result":[` + row("newcli", newDirs) + `]}`
			all += "," + row("newcli", newDirs)
		}
		all += `]}`
		var b strings.Builder
		fmt.Fprintf(&b, "CLIS_JSON=%s\n", shellq.Quote(clisJSON(withNew)))
		fmt.Fprintf(&b, "SKILLS_ALL=%s\n", shellq.Quote(all))
		for name, body := range perCLI {
			fmt.Fprintf(&b, "SKILLS_%s=%s\n", strings.ToUpper(name), shellq.Quote(body))
		}
		b.WriteString("skill_dirs() {\n  case \"$1\" in\n")
		b.WriteString("    \"\"|--json) printf '%s\\n' \"$SKILLS_ALL\" ;;\n")
		for name := range perCLI {
			fmt.Fprintf(&b, "    %s) printf '%%s\\n' \"$SKILLS_%s\" ;;\n", name, strings.ToUpper(name))
		}
		b.WriteString("    *) return 1 ;;\n  esac\n}\n")
		if err := os.WriteFile(filepath.Join(dir, "answers.sh"), []byte(b.String()), 0o644); err != nil {
			t.Fatalf("write answers.sh: %v", err)
		}
	}
	// The gig executable itself is written once and never rewritten; only the
	// data file changes, so the seed cache's identity stays valid.
	script := `#!/bin/sh
. "${0%/*}/answers.sh"
case "$1" in
  clis) printf '%s\n' "$CLIS_JSON"; exit 0 ;;
  skills) case "$2" in dirs)
    if skill_dirs "$3"; then exit 0; fi
    printf '%s\n' '{"schema":1,"error":{"code":"operational","message":"unknown CLI"}}'; exit 1 ;;
  esac ;;
  who) printf '%s\n' '{"schema":1,"result":{}}'; exit 0 ;;
esac
exit 0
`
	if err := os.WriteFile(filepath.Join(dir, "gig"), []byte(script), 0o755); err != nil {
		t.Fatalf("write gig stub: %v", err)
	}
	writeGigData(false)
	t.Setenv("PATH", dir)
	// The cache-first load path and the skill-directory read must be the real
	// ones for this test (TestMain stubs both to the fixture).
	origLoad, origDirs := gigFactsLoadFn, gigSkillDirsFn
	gigFactsLoadFn = gigfacts.Load
	gigSkillDirsFn = gigfacts.ReadSkillDirs
	t.Cleanup(func() { gigFactsLoadFn, gigSkillDirsFn = origLoad, origDirs })

	// Prime the identity cache with the one-CLI definitions.
	seeded, err := gigfacts.Load(context.Background())
	if err != nil {
		t.Fatalf("prime cache: %v", err)
	}
	if len(seeded.CLIs) != 1 {
		t.Fatalf("seeded CLIs = %d, want 1", len(seeded.CLIs))
	}

	// gig now defines newcli too (a config change — the executable, and so the
	// cached identity, is unchanged). The stale cache still answers Load with
	// the old definitions; uninstall must not trust it.
	writeGigData(true)
	stale, err := gigfacts.Load(context.Background())
	if err != nil {
		t.Fatalf("load through the cache: %v", err)
	}
	if len(stale.CLIs) != 1 {
		t.Fatalf("cache unexpectedly fresh: %d CLIs, want the stale 1", len(stale.CLIs))
	}

	// Install writes the neutral copy plus both per-CLI targets.
	out, err := runOperatorSkill(t, home, false, consent{yes: true})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	newPath := perCLIPath(home, newDirs)
	if readFileOrEmpty(t, newPath) == "" {
		t.Fatalf("%s was not installed (install output: %s)", newPath, out)
	}

	// Uninstall enumerates the CURRENT definitions and removes every copy.
	if _, err := runOperatorSkill(t, home, true, consent{yes: true}); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	for _, path := range []string{operatorSkillNeutralPath(home), perCLIPath(home, claudeDirs), newPath} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s survived uninstall (stat err %v)", path, err)
		}
	}
}
