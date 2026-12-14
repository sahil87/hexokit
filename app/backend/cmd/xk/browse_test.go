package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestBrowseRoutesUsingCallingSocket(t *testing.T) {
	t.Setenv("TMUX_PANE", "%12")
	t.Setenv("RK_PORT", "1")
	t.Setenv("DISPLAY", ":10")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		err := json.NewDecoder(r.Body).Decode(&body)
		if err != nil || r.Method != "POST" || r.URL.Path != "/api/windows/@9/open-url" ||
			body["pane"] != "%12" || body["server"] != "work" || body["url"] != "http://localhost:4321/" {
			t.Errorf("request = %s %s %v, error %v", r.Method, r.URL.Path, body, err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	stubBrowsePane(t, srv.URL)
	if err := runBrowse(&cobra.Command{}, []string{"http://localhost:4321/"}); err != nil {
		t.Fatal(err)
	}
}

func stubBrowsePane(t *testing.T, origin string) {
	t.Helper()
	oldTMUX, oldOrigin, oldOwn := ownTabOriginalTMUXFn, originRunOutputFn, ownTabRunOutputFn
	t.Cleanup(func() { ownTabOriginalTMUXFn, originRunOutputFn, ownTabRunOutputFn = oldTMUX, oldOrigin, oldOwn })
	ownTabOriginalTMUXFn = func() string { return "/tmp/tmux-1000/work,123,1" }
	originRunOutputFn = func(_ context.Context, args []string) ([]byte, error) {
		if !slices.Equal(args, []string{"-S", "/tmp/tmux-1000/work", "show-option", "-sv", "@rk_srv_origin"}) {
			t.Errorf("origin argv = %v", args)
		}
		return []byte(origin), nil
	}
	ownTabRunOutputFn = func(_ context.Context, args []string) ([]byte, error) {
		if !slices.Equal(args, []string{"-S", "/tmp/tmux-1000/work", "display-message", "-pt", "%12", "#{window_id}"}) {
			t.Errorf("pane argv = %v", args)
		}
		return []byte("@9"), nil
	}
}

func TestBrowsePassThroughSkipsShims(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("Linux PATH lookup")
	}
	home := t.TempDir()
	dir, moved := rkShimsDir(home), t.TempDir()
	writeStub(t, dir, xdgOpenName, browserShimScript("/bin/rk", xdgOpenMarker, false), 0o755)
	writeStub(t, moved, xdgOpenName, browserShimScript("/bin/rk", browserMarker, false), 0o755)
	real := writeStub(t, t.TempDir(), xdgOpenName, "#!/bin/sh\n", 0o755)
	t.Setenv("HOME", home)
	t.Setenv("PATH", strings.Join([]string{"", dir + "//", moved, filepath.Dir(real)}, string(os.PathListSeparator)))
	t.Setenv("BROWSER", browserShimName)
	oldExec := browseExec
	t.Cleanup(func() { browseExec = oldExec })
	var calls [][]string
	browseExec = func(path string, argv, env []string) error {
		if path != real || argv[0] != real || slices.Contains(env, "BROWSER="+browserShimName) {
			t.Errorf("pass-through argv = %v, opener = %q", argv, path)
		}
		calls = append(calls, argv[1:])
		return nil
	}

	t.Setenv("TMUX_PANE", "")
	for _, args := range [][]string{{"--help"}, {"a file.html"}, {"mailto:person@example.test"}, {"https://example.test"}, {"http://"}} {
		if err := runBrowse(&cobra.Command{}, args); err != nil || !slices.Equal(calls[len(calls)-1], args) {
			t.Fatalf("pass-through for %q: calls %v, err %v", args, calls, err)
		}
	}
	t.Setenv("TMUX_PANE", "%12")
	stubBrowsePane(t, "")
	if err := runBrowse(&cobra.Command{}, []string{"https://example.test"}); err != nil || len(calls) != 6 {
		t.Fatalf("uncovered pane: calls %v, err %v", calls, err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.Close()
	stubBrowsePane(t, srv.URL)
	if err := runBrowse(&cobra.Command{}, []string{"https://example.test"}); err != nil || len(calls) != 7 {
		t.Fatalf("unreachable daemon: calls %v, err %v", calls, err)
	}
	for _, arg := range []string{"JaVaScript:alert(1)", " \tDaTa:text/html,test", "java\nscript:alert(1)"} {
		if err := runBrowse(&cobra.Command{}, []string{arg}); err == nil || len(calls) != 7 {
			t.Errorf("dangerous argument %q: calls %v, err %v", arg, calls, err)
		}
	}
}

func TestBrowsePrintsCompleteFullStripTarget(t *testing.T) {
	t.Setenv("TMUX_PANE", "%12")
	target := "https://example.test/" + strings.Repeat("a", 5<<10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "shown": false, "url": target})
	}))
	defer srv.Close()
	stubBrowsePane(t, srv.URL)
	var stderr strings.Builder
	cmd := &cobra.Command{}
	cmd.SetErr(&stderr)
	if err := runBrowse(cmd, []string{target}); err != nil {
		t.Fatal(err)
	}
	if got := stderr.String(); got != "Web strip is full. Agent link: "+target+"\n" {
		t.Fatalf("stderr length = %d, missing full target", len(got))
	}
}
