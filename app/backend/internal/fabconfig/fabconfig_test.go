package fabconfig

import (
	"os"
	"path/filepath"
	"testing"
)

// writeFabConfig writes content to <root>/fab/project/config.yaml, creating
// parent directories as needed. Fails the test on any filesystem error.
func writeFabConfig(t *testing.T, root, content string) {
	t.Helper()
	dir := filepath.Join(root, "fab", "project")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

func TestHasTopLevelKey(t *testing.T) {
	t.Run("key present → true", func(t *testing.T) {
		root := t.TempDir()
		writeFabConfig(t, root, "riff:\n    presets: {}\n")
		if !HasTopLevelKey(root, "riff") {
			t.Error("HasTopLevelKey(riff) = false, want true")
		}
	})
	t.Run("key absent → false", func(t *testing.T) {
		root := t.TempDir()
		writeFabConfig(t, root, "agent:\n    tiers:\n        custom: {model: b}\n")
		if HasTopLevelKey(root, "riff") {
			t.Error("HasTopLevelKey(riff) = true, want false")
		}
	})
	t.Run("nested key does not count", func(t *testing.T) {
		root := t.TempDir()
		writeFabConfig(t, root, "agent:\n    riff:\n        presets: {}\n")
		if HasTopLevelKey(root, "riff") {
			t.Error("HasTopLevelKey(riff) = true for a nested agent.riff, want false")
		}
	})
	t.Run("malformed yaml → false", func(t *testing.T) {
		root := t.TempDir()
		writeFabConfig(t, root, "this: is: not: valid: yaml: [\n")
		if HasTopLevelKey(root, "riff") {
			t.Error("HasTopLevelKey on malformed yaml = true, want false")
		}
	})
	t.Run("missing file → false", func(t *testing.T) {
		if HasTopLevelKey(t.TempDir(), "riff") {
			t.Error("HasTopLevelKey with no config = true, want false")
		}
	})
	t.Run("empty root → false", func(t *testing.T) {
		if HasTopLevelKey("", "riff") {
			t.Error("HasTopLevelKey(\"\") = true, want false")
		}
	})
}

func TestIsFabProject(t *testing.T) {
	t.Run("present config → true", func(t *testing.T) {
		root := t.TempDir()
		writeFabConfig(t, root, "project:\n    name: x\n")
		if !IsFabProject(root) {
			t.Error("IsFabProject with a present config.yaml = false, want true")
		}
	})
	t.Run("even a malformed-but-present config → true", func(t *testing.T) {
		root := t.TempDir()
		writeFabConfig(t, root, "this: is: not: valid: yaml: [\n")
		// Presence, not validity, is the question — a fab project with a broken
		// config is still a fab project.
		if !IsFabProject(root) {
			t.Error("IsFabProject with a malformed-but-present config.yaml = false, want true")
		}
	})
	t.Run("absent config → false", func(t *testing.T) {
		root := t.TempDir() // no fab/project/config.yaml
		if IsFabProject(root) {
			t.Error("IsFabProject with no config.yaml = true, want false")
		}
	})
	t.Run("empty root → false", func(t *testing.T) {
		if IsFabProject("") {
			t.Error("IsFabProject(\"\") = true, want false")
		}
	})
}
