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

	"rk/internal/gigfacts"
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
		if cli != "" && len(rows) == 0 {
			return nil, fmt.Errorf("unknown CLI %q", cli)
		}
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

// Uninstall removes both placements even when the CLI is no longer installed,
// removes only SKILL.md, and prunes the directory only when nothing else is in
// it.
func TestOperatorSkillUninstall(t *testing.T) {
	home := t.TempDir()
	stubSkillCLIs(t, claudeAndCodex(home)...)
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
	if got, want := operatorSkillPlacement(home, "claude"), perCLIPath(home, filepath.Join(home, ".claude", "skills")); got != want {
		t.Errorf("claude placement = %s, want %s", got, want)
	}
	if got, want := operatorSkillPlacement(home, "codex"), operatorSkillNeutralPath(home); got != want {
		t.Errorf("codex placement = %s, want %s", got, want)
	}
	if got := operatorSkillPlacement(home, "no-such-cli"); got != operatorSkillNeutralPath(home) {
		t.Errorf("unknown CLI placement = %s, want the neutral copy", got)
	}
}
