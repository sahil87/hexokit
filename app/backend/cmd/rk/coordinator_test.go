package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"rk/internal/riff"
	"rk/internal/tmux"
)

func TestCoordinatorConcurrentLaunchPreservesSeat(t *testing.T) {
	stubOperatorSeams(t, "")
	dir := t.TempDir()
	var mu sync.Mutex
	rows := "@1\toperator\toperator\n"
	created := 0
	fake := func(ctx context.Context, args, env []string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		switch args[0] {
		case "display-message":
			return []byte(filepath.Join(dir, "socket")), nil
		case "list-windows":
			return []byte(rows), nil
		case "new-window":
			created++
			return []byte("@2\t%2"), nil
		case "set-option":
			if strings.Join(args, " ") != "set-option -w -t @2 @rk_win_role coordinator" {
				return nil, fmt.Errorf("unexpected stamp %q", args)
			}
			rows += "@2\tcoordinator\tcoordinator\n"
			return nil, nil
		default:
			return nil, fmt.Errorf("unexpected command %q", args)
		}
	}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			receipt, pane, kickoff, err := ensureCoordinator(context.Background(), "work", dir, "", false, fake)
			if err != nil || receipt.Window != "@2" || receipt.Created != (pane != "" && kickoff != "") {
				t.Errorf("receipt = %+v, %q, %q, %v", receipt, pane, kickoff, err)
			}
		}()
	}
	wg.Wait()
	if created != 1 || !strings.Contains(rows, "@1\toperator\toperator") {
		t.Fatal("singleton creation affected operator or repeated")
	}
}
func TestCoordinatorProviderKickoffAndAmbiguousSeat(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	path := coordinatorPointer.path(dir, false)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(coordinatorPointer.content(false)), 0o600); err != nil {
		t.Fatal(err)
	}
	agent := riff.ResolvedAgent{Provider: "codex", SkillPrefix: "$"}
	if got := coordinatorKickoff(dir, agent); got != "$coordinator" {
		t.Fatal(got)
	}
	fab := filepath.Join(dir, "fab", "project")
	if err := os.MkdirAll(fab, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fab, "config.yaml"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	got := coordinatorKickoff(dir, agent)
	if !strings.Contains(got, "$fab-discuss") || strings.Index(got, "$fab-discuss") >= strings.Index(got, "$coordinator") {
		t.Fatal(got)
	}
	for _, rows := range []string{"@1\t\tcoordinator", "@1\tcoordinator\ta\n@2\tcoordinator\tb", "malformed"} {
		if _, err := coordinatorWindow(rows); err == nil {
			t.Fatalf("accepted ambiguous inventory %q", rows)
		}
	}
}

func TestCoordinatorDoesNotInvokeLinkedOperatorPointer(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	target := coordinatorPointer.path(home, false)
	source := operatorPointer.path(home, false)
	for _, path := range []string{target, source} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(source, []byte(operatorPointer.content(false)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(source, target); err != nil {
		t.Fatal(err)
	}
	if got := coordinatorKickoff(home, riff.ResolvedAgent{Provider: "codex", SkillPrefix: "$"}); !strings.Contains(got, "rk skill coordinator") {
		t.Fatal(got)
	}
	if id := findOperatorWindowID("@1\tcoordinator\toperator"); id != "" {
		t.Fatal("renamed coordinator claimed as an operator")
	}
}

func TestCoordinatorRejectsDistinctSocketWithSameServerLabel(t *testing.T) {
	base, err := os.MkdirTemp("", "rk-sock-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(base) })
	t.Setenv("TMUX_TMPDIR", base)
	const server = "work"
	named := filepath.Join(tmux.SocketDir(), server)
	custom := filepath.Join(base, "other", server)
	for _, path := range []string{named, custom} {
		if err = os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		l, err := net.Listen("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
	}
	for _, socket := range []string{custom, named} {
		lookups := 0
		run := func(_ context.Context, args, _ []string) ([]byte, error) {
			switch args[0] {
			case "display-message":
				return []byte(socket), nil
			case "list-windows":
				lookups++
				return []byte("@1\tcoordinator\tcoordinator"), nil
			case "switch-client":
				return nil, nil
			default:
				t.Fatalf("unexpected creation/delivery on %s: %q", socket, args)
				return nil, nil
			}
		}
		r, pane, kickoff, err := ensureCoordinator(context.Background(), server, base, socket+",1,0", true, run)
		if socket == custom {
			if err == nil || lookups != 0 || r.Created || pane != "" || kickoff != "" {
				t.Fatalf("custom socket admitted: %+v %v", r, err)
			}
		} else if err != nil || r.Window != "@1" || lookups != 1 {
			t.Fatalf("named socket lookup: %+v %v", r, err)
		}
	}
}
