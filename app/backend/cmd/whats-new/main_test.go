package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const cliPost = `<!doctype html>
<html><head>
<title>%s</title>
<meta name="description" content="A teaser">
<meta name="robots" content="noindex">
<link rel="stylesheet" href="../_shared/banner.css">
<script src="../_shared/banner.js" defer></script>
</head><body>Release notes</body></html>`

// cliSource writes a source tree whose release posts straddle 3.29 so a
// public build and an upcoming build differ.
func cliSource(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write := func(name, data string) {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("_shared/banner.css", "body { color: CanvasText; }")
	write("_shared/banner.js", "'use strict';")
	write("3.29/index.html", fmt.Sprintf(cliPost, "Release 3.29"))
	write("3.30/index.html", fmt.Sprintf(cliPost, "Release 3.30"))
	write("welcome/index.html", fmt.Sprintf(cliPost, "Welcome"))
	write("_templates/demo/index.html", fmt.Sprintf(cliPost, "Template"))
	return root
}

func TestRunBuilds(t *testing.T) {
	source := cliSource(t)

	public := filepath.Join(t.TempDir(), "_site")
	if err := run([]string{"--source", source, "--output", public, "--released-through", "v3.29.0"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if ids := cliFeedIDs(t, public); !slices.Equal(ids, []string{"3.29", "welcome"}) {
		t.Errorf("public feed = %v, want [3.29 welcome]", ids)
	}

	upcoming := filepath.Join(t.TempDir(), "_site")
	if err := run([]string{"--source", source, "--output", upcoming, "--upcoming"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if ids := cliFeedIDs(t, upcoming); !slices.Equal(ids, []string{"3.30", "3.29", "0.0-template1", "welcome"}) {
		t.Errorf("upcoming feed = %v, want [3.30 3.29 0.0-template1 welcome]", ids)
	}
}

func TestRunCheckPost(t *testing.T) {
	source := cliSource(t)
	for _, tc := range []struct {
		minor string
		want  string
	}{
		{"3.29", "present"},
		{"3.31", "missing"},
	} {
		var stdout bytes.Buffer
		if err := run([]string{"--source", source, "--check-post", tc.minor}, &stdout); err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(stdout.String()); got != tc.want {
			t.Errorf("--check-post %s = %q, want %q", tc.minor, got, tc.want)
		}
	}
	if err := run([]string{"--source", source, "--check-post", "3.29-foo"}, io.Discard); err == nil {
		t.Error("expected --check-post to reject a non-minor ID")
	}
}

func TestRunRequiresReleasedThrough(t *testing.T) {
	source := cliSource(t)

	missing := filepath.Join(t.TempDir(), "_site")
	err := run([]string{"--source", source, "--output", missing}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "--released-through is required") {
		t.Fatalf("error = %v, want the released-through requirement", err)
	}
	if _, statErr := os.Stat(missing); !os.IsNotExist(statErr) {
		t.Errorf("output was created without a released version: %v", statErr)
	}

	invalid := filepath.Join(t.TempDir(), "_site")
	err = run([]string{"--source", source, "--output", invalid, "--released-through", "latest"}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "must be MAJOR.MINOR.PATCH") {
		t.Fatalf("error = %v, want an invalid released version", err)
	}
	if _, statErr := os.Stat(invalid); !os.IsNotExist(statErr) {
		t.Errorf("output was created for an invalid released version: %v", statErr)
	}
}

// TestMainUsageErrors proves the executable keeps the flag package's usage
// contract: an unknown flag and an unexpected positional argument each exit 2,
// print their diagnostic once, and print usage.
func TestMainUsageErrors(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not available — skipping the executable boundary test")
	}
	bin := filepath.Join(t.TempDir(), "whats-new")
	buildCtx, cancelBuild := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancelBuild()
	if out, err := exec.CommandContext(buildCtx, "go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, string(out))
	}

	const usageLine = "Usage of whats-new:"
	tests := []struct {
		name string
		args []string
	}{
		{"unknown flag", []string{"--nope"}},
		{"unexpected argument", []string{"extra"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.CommandContext(context.Background(), bin, tc.args...)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			err := cmd.Run()
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ExitCode() != 2 {
				t.Fatalf("exit = %v, want code 2 (stderr: %s)", err, stderr.String())
			}
			if got := strings.Count(stderr.String(), usageLine); got != 1 {
				t.Errorf("stderr prints usage %d times, want once:\n%s", got, stderr.String())
			}
		})
	}

	t.Run("unknown flag diagnostic once", func(t *testing.T) {
		cmd := exec.CommandContext(context.Background(), bin, "--nope")
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		_ = cmd.Run()
		if got := strings.Count(stderr.String(), "flag provided but not defined: -nope"); got != 1 {
			t.Errorf("diagnostic printed %d times, want once:\n%s", got, stderr.String())
		}
	})
}

func cliFeedIDs(t *testing.T, output string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(output, "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var feed struct {
		Posts []struct {
			ID string `json:"id"`
		} `json:"posts"`
	}
	if err := json.Unmarshal(data, &feed); err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(feed.Posts))
	for _, post := range feed.Posts {
		ids = append(ids, post.ID)
	}
	return ids
}
