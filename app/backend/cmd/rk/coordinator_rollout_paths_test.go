package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rk/internal/shellq"
)

func TestRolloutUsesWorktreeRootAndHomeRelativeRecords(t *testing.T) {
	home, project := rolloutSandbox(t)
	sub := filepath.Join(project, "sub")
	for _, dir := range []string{sub, filepath.Join(project, ".git")} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(sub)
	out, err := rolloutCommand(t, "--coordinator", "paired", "--yes")
	if err != nil || !strings.Contains(out, "model families") {
		t.Fatalf("starter guidance missing: %v", err)
	}
	cfg := filepath.Join(project, "coordinator.yaml")
	data := readFileOrEmpty(t, cfg)
	if !strings.Contains(data, `records_dir: "~/`) || strings.Contains(data, home) {
		t.Fatal("starter must use the private, home-relative records path")
	}
	if _, err := os.Lstat(filepath.Join(sub, "coordinator.yaml")); !os.IsNotExist(err) {
		t.Fatal("unexpected nested config")
	}
	if err := os.WriteFile(cfg, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err = rolloutCommand(t, "--coordinator", "single", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := prepareRollout(singleStarter, "")
	if err != nil || !strings.Contains(out, recordsConfigLine(plan.records)) || readFileOrEmpty(t, cfg) != "{}\n" {
		t.Fatal("an existing config without records_dir needs its exact suggested line")
	}
}

func TestRolloutRejectsGroupWritableAncestorWithRemedy(t *testing.T) {
	home, project := rolloutSandbox(t)
	local := filepath.Join(home, ".local")
	if err := os.MkdirAll(local, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(local, 0o775); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_STATE_HOME", filepath.Join(local, "state"))
	_, err := rolloutCommand(t, "--coordinator", "paired", "--yes")
	if err == nil || !strings.Contains(err.Error(), "chmod go-w "+shellq.Quote(local)) {
		t.Fatalf("missing actionable permission diagnostic: %v", err)
	}
	if st, err := os.Stat(local); err != nil || st.Mode().Perm() != 0o775 {
		t.Fatal("setup changed permissions without consent")
	}
	if _, err := os.Stat(filepath.Join(project, "coordinator.yaml")); !os.IsNotExist(err) {
		t.Fatal("refused bootstrap wrote project config")
	}
}

func TestRolloutPrivateStorageChecks(t *testing.T) {
	t.Run("home is a worktree", func(t *testing.T) {
		home, _ := rolloutSandbox(t)
		if err := os.Mkdir(filepath.Join(home, ".git"), 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := rolloutCommand(t, "--coordinator", "single", "--yes"); err == nil {
			t.Fatal("accepted private state inside a tracked home")
		}
	})
	t.Run("linked state directory", func(t *testing.T) {
		home, _ := rolloutSandbox(t)
		target := filepath.Join(home, "other")
		if err := os.Mkdir(target, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(home, "state")); err != nil {
			t.Fatal(err)
		}
		if _, err := rolloutCommand(t, "--coordinator", "single", "--yes"); err == nil {
			t.Fatal("followed linked state home")
		}
	})
	t.Run("readable record", func(t *testing.T) {
		rolloutSandbox(t)
		if _, err := rolloutCommand(t, "--coordinator", "single", "--yes"); err != nil {
			t.Fatal(err)
		}
		plan, err := prepareRollout(singleStarter, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(plan.records, "WAITING.md"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := rolloutCommand(t, "--coordinator", "single", "--yes"); err == nil {
			t.Fatal("accepted group-readable records")
		}
	})
}
