package transcript

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

type slowTranscriptLocator struct {
	release <-chan struct{}
}

func (slowTranscriptLocator) Provider() string { return "slow-test" }

func (a slowTranscriptLocator) TranscriptPath(string) (string, error) {
	<-a.release
	return "too late", nil
}

func TestFileBackedPathHonorsDeadline(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	adapter := slowTranscriptLocator{release: release}
	Register(adapter)
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		delete(registry, adapter.Provider())
	})
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
	defer cancel()
	if path, err := FileBackedPath(ctx, adapter.Provider(), "ref"); path != "" || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("FileBackedPath = %q, %v, want deadline error", path, err)
	}
}

func TestFileBackedPathSkipsPipes(t *testing.T) {
	const geminiRef = "6f0d9e2a-1c3b-4f7e-9a2d-8b5c4e1f0a37"
	const kimiRef = "session_test"
	root := t.TempDir()
	geminiRootBefore := geminiRootFn
	geminiRootFn = func() string { return root }
	t.Cleanup(func() { geminiRootFn = geminiRootBefore })
	t.Setenv("KIMI_CODE_HOME", root)
	geminiCandidate := filepath.Join(root, "tmp", "project", "chats", "session-a-"+geminiRef[:8]+".jsonl")
	kimiFallback := filepath.Join(root, "sessions", "project", kimiRef, "agents", "main", kimiWireName)
	for _, path := range []string{geminiCandidate, kimiFallback} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{geminiCandidate, filepath.Join(root, "session_index.jsonl")} {
		if err := syscall.Mkfifo(path, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(kimiFallback, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if path, err := FileBackedPath(ctx, "gemini", geminiRef); path != "" || !errors.Is(err, ErrTranscriptNotFound) {
		t.Errorf("Gemini lookup = %q, %v, want prompt not-found", path, err)
	}
	if path, err := FileBackedPath(ctx, "kimi", kimiRef); path != kimiFallback || err != nil {
		t.Errorf("Kimi lookup = %q, %v, want glob fallback", path, err)
	}
}
