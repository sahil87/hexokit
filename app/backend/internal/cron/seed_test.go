package cron

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSeedOperatorLoopKeepsForeignOperatorTickUnmuted(t *testing.T) {
	dir := t.TempDir()
	body := strings.Replace(legacyTickYAML, "role: operator }", "role: operator, server: home }", 1)
	writeEntryFile(t, dir, "work", body)

	if seeded, err := SeedOperatorLoop(dir, "work", backoffBase); err != nil || !seeded {
		t.Fatalf("SeedOperatorLoop = %v, %v", seeded, err)
	}
	entries, diags := LoadEntries(filepath.Join(dir, "work.yaml"))
	if len(entries) != 3 || len(diags) != 0 || entries[0].ID != "a3f9" {
		t.Fatalf("entries = %+v, diagnostics = %+v", entries, diags)
	}
	if got := entries[0]; got.Muted || !got.Pinned || got.Target.Server != "home" {
		t.Fatalf("foreign entry after seeding = %+v", got)
	}
}
