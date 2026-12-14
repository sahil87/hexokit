package agentcontext

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestContextID(t *testing.T) {
	for _, id := range []string{"261205-ab9z", "261205-0000"} {
		if !ValidID(id) {
			t.Errorf("rejected id %q", id)
		}
	}
	for _, id := range []string{"261205-AB9Z", "261205-123", "261205-ab9z.md", "a/b", "ab9z"} {
		if ValidID(id) {
			t.Errorf("accepted id %q", id)
		}
	}
	now := time.Date(2026, 12, 6, 0, 10, 0, 0, time.FixedZone("east", 3600))
	for range 32 {
		id, err := newID(now)
		if err != nil || !ValidID(id) || !strings.HasPrefix(id, "261205-") {
			t.Fatalf("newID() = %q, %v", id, err)
		}
	}
}

func TestContextSaveFormat(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "contexts")
	body := []byte("---\ntitle: body\n---\n# Handoff")
	facts := Facts{CWD: "/work/[repo]: #draft\nmore", Branch: "topic: [draft] #two"}
	receipt, err := Save(dir, "work_2", body, facts)
	if err != nil {
		t.Fatal(err)
	}
	if !ValidID(receipt.ID) || receipt.Path != filepath.Join(dir, receipt.ID+".md") ||
		receipt.Name != "work_2" || receipt.Bytes != len(body) {
		t.Fatalf("receipt = %+v", receipt)
	}
	for path, want := range map[string]os.FileMode{dir: dirMode, receipt.Path: fileMode} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != want {
			t.Errorf("%s mode = %o, want %o", path, info.Mode().Perm(), want)
		}
	}
	data, err := os.ReadFile(receipt.Path)
	if err != nil {
		t.Fatal(err)
	}
	header, size, err := parseHeader(bytes.NewReader(data), receipt.ID)
	if err != nil || header.SchemaVersion != 1 || header.Name != "work_2" || header.Facts != facts {
		t.Fatalf("parsed header = %+v, %v", header, err)
	}
	if !bytes.Equal(data[size:], append(slices.Clone(body), '\n')) {
		t.Errorf("stored body = %q", data[size:])
	}
	for _, key := range []string{"agent:", "agent_session:", "transcript:", "tab_url:", "repo:", "head:"} {
		if bytes.Contains(data[:size], []byte(key)) {
			t.Errorf("underivable %s is present in %q", key, data[:size])
		}
	}

	// TabURL round-trips cleanly through YAML frontmatter while keeping schema_version 1.
	withTab := Facts{
		TabURL: "https://hk-loom2.tail1234.ts.net/hexokit/12",
		CWD:    "/work/repo",
	}
	tabReceipt, err := Save(dir, "with_tab", []byte("handoff"), withTab)
	if err != nil {
		t.Fatal(err)
	}
	tabData, err := os.ReadFile(tabReceipt.Path)
	if err != nil {
		t.Fatal(err)
	}
	tabHeader, _, err := parseHeader(bytes.NewReader(tabData), tabReceipt.ID)
	if err != nil || tabHeader.SchemaVersion != 1 || tabHeader.Facts != withTab {
		t.Fatalf("tab_url round-trip = %+v, %v", tabHeader, err)
	}
	if !bytes.Contains(tabData, []byte("tab_url: https://hk-loom2.tail1234.ts.net/hexokit/12\n")) {
		t.Errorf("missing tab_url line in frontmatter:\n%s", tabData)
	}
}

func TestContextSaveCollision(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 5, 3, 2, 1, 0, time.UTC)
	const taken, next = "261205-aaaa", "261205-bbbb"
	path := filepath.Join(dir, taken+".md")
	if err := os.WriteFile(path, []byte("existing"), fileMode); err != nil {
		t.Fatal(err)
	}
	ids := []string{taken, next}
	generate := func(time.Time) (string, error) {
		id := ids[0]
		ids = ids[1:]
		return id, nil
	}
	got, err := save(dir, "", []byte("new"), Facts{}, now, generate)
	if err != nil || got.ID != next {
		t.Fatalf("save() = %+v, %v", got, err)
	}
	attempts := 0
	_, err = save(dir, "", []byte("third"), Facts{}, now, func(time.Time) (string, error) {
		attempts++
		return taken, nil
	})
	if err == nil || attempts != idAttempts {
		t.Errorf("collision exhaustion = %v after %d attempts", err, attempts)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "existing" {
		t.Errorf("previous file = %q, %v", data, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 2 {
		t.Errorf("expected only two published files: %v, %v", entries, err)
	}
}

func TestContextSaveConcurrentExclusive(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 5, 3, 2, 1, 0, time.UTC)
	type result struct {
		receipt Receipt
		err     error
	}
	results := make(chan result, 2)
	var writers sync.WaitGroup
	for _, body := range []string{"first\n", "second\n"} {
		writers.Go(func() {
			receipt, err := save(dir, "", []byte(body), Facts{}, now, func(time.Time) (string, error) {
				return "261205-race", nil
			})
			results <- result{receipt, err}
		})
	}
	writers.Wait()
	close(results)
	var winner Receipt
	successes := 0
	for outcome := range results {
		if outcome.err == nil {
			winner = outcome.receipt
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("successful saves = %d, want 1", successes)
	}
	data, err := os.ReadFile(winner.Path)
	if err != nil || (!bytes.HasSuffix(data, []byte("first\n")) && !bytes.HasSuffix(data, []byte("second\n"))) {
		t.Errorf("published file = %q, %v", data, err)
	}
}

func TestContextBodyValidation(t *testing.T) {
	for name, body := range map[string][]byte{
		"blank": {}, "whitespace": []byte(" \t\n\u2003"), "nul": []byte("x\x00"),
		"invalid UTF-8": {0xff}, "over cap": bytes.Repeat([]byte("x"), BodyLimit+1),
	} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "contexts")
			_, err := Save(dir, "", body, Facts{})
			var input InputError
			if !errors.As(err, &input) {
				t.Errorf("save validation = %v, want InputError", err)
			}
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Errorf("invalid body created the directory: %v", err)
			}
		})
	}
	body := bytes.Repeat([]byte("x"), BodyLimit)
	receipt, err := Save(t.TempDir(), "", body, Facts{})
	if err != nil || receipt.Bytes != BodyLimit {
		t.Errorf("save at cap = %+v, %v", receipt, err)
	}
	reader := bytes.NewReader(bytes.Repeat([]byte("x"), BodyLimit+20))
	_, err = ReadBody(reader)
	if err == nil || reader.Len() != 19 {
		t.Errorf("bounded read = %v, unread bytes = %d", err, reader.Len())
	}
}

func TestContextNameValidation(t *testing.T) {
	for _, name := range []string{"x", "_project", "a-B_2", strings.Repeat("a", 64)} {
		if err := ValidateName(name); err != nil {
			t.Errorf("valid name %q: %v", name, err)
		}
	}
	for _, name := range []string{"", "261205-abcd", "../x", "-x", "a b", strings.Repeat("a", 65)} {
		dir := filepath.Join(t.TempDir(), "contexts")
		if err := ValidateName(name); err == nil {
			t.Errorf("accepted name %q", name)
		}
		if name != "" {
			if _, err := Save(dir, name, []byte("note"), Facts{}); err == nil {
				t.Errorf("save accepted name %q", name)
			}
		}
	}
}
