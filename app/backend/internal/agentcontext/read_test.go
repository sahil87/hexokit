package agentcontext

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func seedContext(t *testing.T, dir, id, name string, second int, body []byte) string {
	t.Helper()
	now := time.Date(2026, 12, 5, 0, 0, second, 0, time.UTC)
	receipt, err := save(dir, name, body, Facts{}, now, func(time.Time) (string, error) {
		return id, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return receipt.Path
}

func TestContextListAndLoad(t *testing.T) {
	dir := t.TempDir()
	older := seedContext(t, dir, "261205-zzzz", "repeat", 0, []byte("older\n"))
	seedContext(t, dir, "261205-aaaa", "repeat", 1, []byte("same time\n"))
	newest := seedContext(t, dir, "261205-bbbb", "repeat", 1, []byte("newest\n\n"))
	seedContext(t, dir, "261205-cccc", "other", 2, []byte("other"))
	for _, file := range []string{"261205-bad0.md", "261205-bbbb.md.tmp-123", "notes.md"} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte("not a context"), fileMode); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(older, filepath.Join(dir, "261205-link.md")); err != nil {
		t.Fatal(err)
	}
	var reports []string
	report := func(path string, err error) {
		reports = append(reports, filepath.Base(path)+": "+err.Error())
	}
	rows, err := List(dir, "", report)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"261205-cccc", "261205-bbbb", "261205-aaaa", "261205-zzzz"}
	var ids []string
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	if !slices.Equal(ids, want) || len(reports) != 1 || !strings.Contains(reports[0], "261205-bad0.md") {
		t.Fatalf("list = %v, diagnostics = %v", ids, reports)
	}
	if rows[0].Bytes != len("other\n") {
		t.Errorf("list bytes = %d, want stored body size", rows[0].Bytes)
	}
	rows, err = List(dir, "repeat", nil)
	if err != nil || len(rows) != 3 || rows[0].ID != "261205-bbbb" {
		t.Errorf("filtered rows = %v, %v", rows, err)
	}
	for _, tc := range []struct {
		selector, id, path string
		matches            int
	}{
		{"repeat", "261205-bbbb", newest, 3}, {"261205-zzzz", "261205-zzzz", older, 1},
		{"other", "261205-cccc", filepath.Join(dir, "261205-cccc.md"), 1},
	} {
		got, err := Load(dir, tc.selector, nil)
		data, readErr := os.ReadFile(tc.path)
		if err != nil || readErr != nil || got.ID != tc.id || got.Matches != tc.matches || !bytes.Equal(got.Data, data) {
			t.Errorf("load %s = %+v, %v, separate read error = %v", tc.selector, got, err, readErr)
		}
	}
	for selector, wantErr := range map[string]string{
		"missing": "no context named", "Repeat": "no context named",
		"261205-miss": "no context with id", "261205-bad0": "missing context header",
		"261205-link": "load context 261205-link",
	} {
		if _, err := Load(dir, selector, nil); err == nil || !strings.Contains(err.Error(), wantErr) {
			t.Errorf("load %q = %v, want %q", selector, err, wantErr)
		}
	}
}

func TestContextMissingDirectoryAndTraversal(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "absent")
	rows, err := List(dir, "", nil)
	if err != nil || rows == nil || len(rows) != 0 {
		t.Errorf("list absent directory = %#v, %v", rows, err)
	}
	// A non-directory path would fail any lookup that got as far as disk.
	badDir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(badDir, nil, fileMode); err != nil {
		t.Fatal(err)
	}
	for _, selector := range []string{"../x", "a/b", "/etc/passwd"} {
		_, err := Load(badDir, selector, nil)
		var input InputError
		if !errors.As(err, &input) {
			t.Errorf("load invalid selector %q = %v, want InputError", selector, err)
		}
	}
}

func TestContextLoadAtBodyCap(t *testing.T) {
	dir := t.TempDir()
	body := bytes.Repeat([]byte("x"), BodyLimit)
	receipt, err := Save(dir, "", body, Facts{})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Load(dir, receipt.ID, nil)
	if err != nil || !bytes.HasSuffix(doc.Data, append(body, '\n')) {
		t.Errorf("load body at cap failed: %v", err)
	}
	rows, err := List(dir, "", nil)
	if err != nil || len(rows) != 1 || rows[0].Bytes != BodyLimit+1 {
		t.Errorf("list at body cap = %v, %v", rows, err)
	}
}

func TestContextCorruptBodyIsSkipped(t *testing.T) {
	for _, tc := range []struct {
		name string
		body []byte
	}{
		{"NUL", []byte("corrupt\x00\n")},
		{"invalid UTF-8", []byte{0xff, '\n'}},
		{"blank", []byte(" \t\n")},
		{"oversized", append(bytes.Repeat([]byte("x"), BodyLimit+1), '\n')},
		{"truncated mid-word", []byte("replace th")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			const olderID, newerID = "261205-aaaa", "261205-bbbb"
			seedContext(t, dir, olderID, "topic", 0, []byte("keep this\n"))
			newer := seedContext(t, dir, newerID, "topic", 1, []byte("replace this\n"))
			saved, err := os.ReadFile(newer)
			if err != nil {
				t.Fatal(err)
			}
			_, headerBytes, err := parseHeader(bytes.NewReader(saved), newerID)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(newer, append(saved[:headerBytes], tc.body...), fileMode); err != nil {
				t.Fatal(err)
			}

			var skipped []string
			report := func(path string, err error) {
				skipped = append(skipped, path)
				if !strings.Contains(err.Error(), "invalid stored context body") {
					t.Errorf("diagnostic = %v", err)
				}
			}
			rows, err := List(dir, "", report)
			if err != nil || len(rows) != 1 || rows[0].ID != olderID || !slices.Equal(skipped, []string{newer}) {
				t.Fatalf("list = %v, %v, skipped %v", rows, err, skipped)
			}
			if _, err := Load(dir, newerID, nil); err == nil || !strings.Contains(err.Error(), "invalid stored context body") {
				t.Errorf("load by id = %v, want invalid stored context body error", err)
			}
			doc, err := Load(dir, "topic", report)
			if err != nil || doc.ID != olderID || doc.Matches != 1 || !slices.Equal(skipped, []string{newer, newer}) {
				t.Fatalf("load by name = %s (%d matches), %v, skipped %v", doc.ID, doc.Matches, err, skipped)
			}
		})
	}
}

func TestContextLoadV1WithoutTabURL(t *testing.T) {
	dir := t.TempDir()
	const id = "261205-v1ok"
	legacy := "---\nschema_version: 1\nid: " + id + "\nsaved_at: 2026-12-05T00:00:00Z\ncwd: /work/repo\n---\nLegacy v1 body\n"
	if err := os.WriteFile(filepath.Join(dir, id+".md"), []byte(legacy), fileMode); err != nil {
		t.Fatal(err)
	}
	rows, err := List(dir, "", nil)
	if err != nil || len(rows) != 1 || rows[0].TabURL != "" || rows[0].CWD != "/work/repo" {
		t.Fatalf("list legacy v1 = %+v, %v", rows, err)
	}
	doc, err := Load(dir, id, nil)
	if err != nil || doc.ID != id {
		t.Fatalf("load legacy v1 = %+v, %v", doc, err)
	}
}
