package snapshot

import (
	"context"
	"errors"
	"runtime"
	"testing"
)

func TestHostBootIDForOS(t *testing.T) {
	t.Run("linux reads proc boot_id trimmed", func(t *testing.T) {
		fn := hostBootIDForOS(
			"linux",
			func(path string) ([]byte, error) {
				if path != linuxBootIDPath {
					t.Fatalf("unexpected path %q", path)
				}
				return []byte("123e4567-e89b-12d3-a456-426614174000\n"), nil
			},
			nil,
		)
		if got := fn(t.Context()); got != "123e4567-e89b-12d3-a456-426614174000" {
			t.Errorf("got %q, want trimmed UUID", got)
		}
	})

	t.Run("linux read error degrades to empty", func(t *testing.T) {
		fn := hostBootIDForOS(
			"linux",
			func(string) ([]byte, error) { return nil, errors.New("no proc") },
			nil,
		)
		if got := fn(t.Context()); got != "" {
			t.Errorf("got %q, want empty", got)
		}
	})

	t.Run("darwin parses kern.boottime sec", func(t *testing.T) {
		fn := hostBootIDForOS(
			"darwin",
			nil,
			func(context.Context) (string, error) {
				return "{ sec = 1712345678, usec = 123456 } Thu Apr 10 12:34:56 2025\n", nil
			},
		)
		if got := fn(t.Context()); got != "boot:1712345678" {
			t.Errorf("got %q, want boot:1712345678", got)
		}
	})

	t.Run("darwin error degrades to empty", func(t *testing.T) {
		fn := hostBootIDForOS(
			"darwin",
			nil,
			func(context.Context) (string, error) { return "", errors.New("boom") },
		)
		if got := fn(t.Context()); got != "" {
			t.Errorf("got %q, want empty", got)
		}
	})

	t.Run("unsupported OS returns empty", func(t *testing.T) {
		fn := hostBootIDForOS("plan9", nil, nil)
		if got := fn(t.Context()); got != "" {
			t.Errorf("got %q, want empty", got)
		}
	})

	t.Run("HostBootID respects readBootID seam", func(t *testing.T) {
		orig := readBootID
		t.Cleanup(func() { readBootID = orig })
		readBootID = func(context.Context) string { return "test-boot-42" }
		if got := HostBootID(t.Context()); got != "test-boot-42" {
			t.Errorf("HostBootID() = %q, want test-boot-42", got)
		}
	})

	if runtime.GOOS == "linux" {
		if got := defaultHostBootID(t.Context()); got == "" {
			t.Log("warning: /proc/sys/kernel/random/boot_id empty in this container")
		}
	}
}
