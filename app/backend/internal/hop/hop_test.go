package hop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestParseStatus(t *testing.T) {
	for _, want := range []Status{StatusMissing, StatusUnconfigured, StatusReady} {
		got, err := ParseStatus(string(want))
		if err != nil {
			t.Fatalf("ParseStatus(%q) error = %v", want, err)
		}
		if got != want {
			t.Errorf("ParseStatus(%q) = %q, want %q", want, got, want)
		}
	}
	if _, err := ParseStatus("bogus"); err == nil {
		t.Error("ParseStatus(bogus) = nil error, want error")
	}
}

func TestList_MissingBinary(t *testing.T) {
	c := &Client{
		LookPath: func(string) (string, error) { return "", errors.New("not found") },
		Runner: func(context.Context, string, ...string) ([]byte, []byte, error) {
			t.Fatal("runner should not be called when hop is missing")
			return nil, nil, nil
		},
	}

	res, err := c.List(context.Background())
	if err != nil {
		t.Fatalf("List() error = %v, want nil", err)
	}
	if res.Status != StatusMissing {
		t.Errorf("Status = %q, want %q", res.Status, StatusMissing)
	}
	if len(res.Repos) != 0 {
		t.Errorf("Repos = %+v, want empty", res.Repos)
	}
}

func TestList_UnconfiguredMissingYAML(t *testing.T) {
	c := &Client{
		LookPath: func(string) (string, error) { return "/usr/local/bin/hop", nil },
		Runner: func(_ context.Context, _ string, args ...string) ([]byte, []byte, error) {
			switch {
			case slices.Equal(args, []string{"config", "where"}):
				return []byte("/home/u/.config/hop/hop.yaml\n"), nil, nil
			case slices.Equal(args, []string{"ls", "--json"}):
				return nil, []byte("hop: no hop.yaml found at /home/u/.config/hop/hop.yaml\n"), errors.New("exit status 1")
			default:
				t.Fatalf("unexpected args: %v", args)
				return nil, nil, nil
			}
		},
	}

	res, err := c.List(context.Background())
	if err != nil {
		t.Fatalf("List() error = %v, want nil", err)
	}
	if res.Status != StatusUnconfigured {
		t.Errorf("Status = %q, want %q", res.Status, StatusUnconfigured)
	}
	if res.ConfigPath != "/home/u/.config/hop/hop.yaml" {
		t.Errorf("ConfigPath = %q, want /home/u/.config/hop/hop.yaml", res.ConfigPath)
	}
	if len(res.Repos) != 0 {
		t.Errorf("Repos = %+v, want empty", res.Repos)
	}
}

func TestList_UnconfiguredEmptyArray(t *testing.T) {
	c := &Client{
		LookPath: func(string) (string, error) { return "/usr/local/bin/hop", nil },
		Runner: func(_ context.Context, _ string, args ...string) ([]byte, []byte, error) {
			if slices.Equal(args, []string{"config", "where"}) {
				return []byte("/home/u/.config/hop/hop.yaml\n"), nil, nil
			}
			return []byte("[]\n"), nil, nil
		},
	}

	res, err := c.List(context.Background())
	if err != nil {
		t.Fatalf("List() error = %v, want nil", err)
	}
	if res.Status != StatusUnconfigured {
		t.Errorf("Status = %q, want %q", res.Status, StatusUnconfigured)
	}
	if len(res.Repos) != 0 {
		t.Errorf("Repos = %+v, want empty", res.Repos)
	}
}

func TestList_ReadyWithClonedStatusAndYAMLOrder(t *testing.T) {
	tmp := t.TempDir()
	clonedDir := filepath.Join(tmp, "repo-a")
	if err := os.MkdirAll(filepath.Join(clonedDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	unclonedDir := filepath.Join(tmp, "repo-b")

	c := &Client{
		LookPath: func(string) (string, error) { return "/usr/local/bin/hop", nil },
		Runner: func(_ context.Context, _ string, args ...string) ([]byte, []byte, error) {
			if slices.Equal(args, []string{"config", "where"}) {
				return []byte("/tmp/hop.yaml\n"), nil, nil
			}
			payload := `[{"name":"repo-a","path":"` + clonedDir + `","url":"git@gh:u/a.git","group":"sahil87"},{"name":"repo-b","path":"` + unclonedDir + `","url":"git@gh:u/b.git","group":"wvrdz"}]`
			return []byte(payload), nil, nil
		},
	}

	res, err := c.List(context.Background())
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if res.Status != StatusReady {
		t.Errorf("Status = %q, want %q", res.Status, StatusReady)
	}
	if len(res.Repos) != 2 {
		t.Fatalf("len(Repos) = %d, want 2", len(res.Repos))
	}
	if res.Repos[0].Name != "repo-a" || !res.Repos[0].Cloned {
		t.Errorf("Repos[0] = %+v, want repo-a Cloned=true", res.Repos[0])
	}
	if res.Repos[1].Name != "repo-b" || res.Repos[1].Cloned {
		t.Errorf("Repos[1] = %+v, want repo-b Cloned=false", res.Repos[1])
	}
}

func TestScan_ValidationAndExec(t *testing.T) {
	home := t.TempDir()
	codeDir := filepath.Join(home, "code")
	if err := os.MkdirAll(codeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	notDir := filepath.Join(home, "file.txt")
	if err := os.WriteFile(notDir, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}

	var calls [][]string
	c := &Client{
		LookPath: func(string) (string, error) { return "/bin/hop", nil },
		HomeDir:  func() (string, error) { return home, nil },
		Runner: func(_ context.Context, _ string, args ...string) ([]byte, []byte, error) {
			calls = append(calls, args)
			if slices.Equal(args, []string{"config", "where"}) {
				return []byte(filepath.Join(home, ".config/hop/hop.yaml")), nil, nil
			}
			if slices.Equal(args, []string{"ls", "--json"}) {
				return []byte(`[{"name":"demo","path":"` + codeDir + `","url":"git@gh:u/demo.git","group":"default"}]`), nil, nil
			}
			return []byte("registered 1 repo\n"), nil, nil
		},
	}

	for _, tc := range []struct {
		name  string
		dir   string
		depth int
	}{
		{"empty dir", "", 3},
		{"missing dir", filepath.Join(home, "missing"), 3},
		{"file not dir", notDir, 3},
		{"depth too small", "~/code", -1},
		{"depth too large", "~/code", 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := c.Scan(context.Background(), tc.dir, tc.depth); !errors.Is(err, ErrInvalidInput) {
				t.Errorf("Scan(%q, %d) err = %v, want ErrInvalidInput", tc.dir, tc.depth, err)
			}
		})
	}
	if len(calls) != 0 {
		t.Fatalf("runner invoked on invalid input: %v", calls)
	}

	res, err := c.Scan(context.Background(), "~/code", 0)
	if err != nil {
		t.Fatalf("Scan(~/code, 0) error = %v", err)
	}
	if len(calls) == 0 || !slices.Equal(calls[0], []string{"add", "-r", "--depth", "3", codeDir}) {
		t.Errorf("first runner call = %v, want [add -r --depth 3 %s]", calls, codeDir)
	}
	if res.Status != StatusReady || len(res.Repos) != 1 {
		t.Errorf("Scan result = %+v, want StatusReady with 1 repo", res)
	}
	if res.Output != "registered 1 repo" {
		t.Errorf("Output = %q, want %q", res.Output, "registered 1 repo")
	}
}

func TestAdd_ValidationAndExec(t *testing.T) {
	home := t.TempDir()
	repoDir := filepath.Join(home, "code", "proj")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}

	var calls [][]string
	c := &Client{
		LookPath: func(string) (string, error) { return "/bin/hop", nil },
		HomeDir:  func() (string, error) { return home, nil },
		Runner: func(_ context.Context, _ string, args ...string) ([]byte, []byte, error) {
			calls = append(calls, args)
			if slices.Equal(args, []string{"ls", "--json"}) {
				return []byte(`[{"name":"proj","path":"` + repoDir + `","url":"git@gh:u/proj.git","group":"tools"}]`), nil, nil
			}
			return []byte("added proj\n"), nil, nil
		},
	}

	for _, badGroup := range []string{"Upper", "-flag", "bad group", "1num"} {
		if _, err := c.Add(context.Background(), repoDir, badGroup); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("Add with group %q err = %v, want ErrInvalidInput", badGroup, err)
		}
	}
	if len(calls) != 0 {
		t.Fatalf("runner called on invalid group: %v", calls)
	}

	if _, err := c.Add(context.Background(), "~/code/proj", "tools"); err != nil {
		t.Fatalf("Add() error = %v", err)
	}
	if !slices.Equal(calls[0], []string{"add", "-g", "tools", repoDir}) {
		t.Errorf("Add args = %v, want [add -g tools %s]", calls[0], repoDir)
	}

	calls = nil
	if _, err := c.Add(context.Background(), repoDir, ""); err != nil {
		t.Fatalf("Add() without group error = %v", err)
	}
	if !slices.Equal(calls[0], []string{"add", repoDir}) {
		t.Errorf("Add without group args = %v, want [add %s]", calls[0], repoDir)
	}
}

func TestClone_RegistryAllowlistAndClonedRefresh(t *testing.T) {
	tmp := t.TempDir()
	repoPath := filepath.Join(tmp, "planner")

	var clonedInvoked []string
	c := &Client{
		LookPath: func(string) (string, error) { return "/bin/hop", nil },
		Runner: func(_ context.Context, _ string, args ...string) ([]byte, []byte, error) {
			if slices.Equal(args, []string{"config", "where"}) {
				return []byte("/tmp/hop.yaml"), nil, nil
			}
			if slices.Equal(args, []string{"ls", "--json"}) {
				return []byte(`[{"name":"planner","path":"` + repoPath + `","url":"git@gh:u/planner.git","group":"sahil87"}]`), nil, nil
			}
			if len(args) == 2 && args[0] == "clone" {
				clonedInvoked = append(clonedInvoked, args[1])
				if err := os.MkdirAll(filepath.Join(repoPath, ".git"), 0o755); err != nil {
					return nil, nil, err
				}
				return []byte("cloned\n"), nil, nil
			}
			t.Fatalf("unexpected args: %v", args)
			return nil, nil, nil
		},
	}

	if _, err := c.Clone(context.Background(), ""); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("Clone('') err = %v, want ErrInvalidInput", err)
	}
	for _, unknown := range []string{"not-in-registry", "git@evil/repo", "--all"} {
		if _, err := c.Clone(context.Background(), unknown); !errors.Is(err, ErrRepoNotFound) {
			t.Errorf("Clone(%q) err = %v, want ErrRepoNotFound", unknown, err)
		}
	}
	if len(clonedInvoked) != 0 {
		t.Fatalf("hop clone executed for unregistered name: %v", clonedInvoked)
	}

	res, err := c.Clone(context.Background(), "planner")
	if err != nil {
		t.Fatalf("Clone(planner) error = %v", err)
	}
	if !slices.Equal(clonedInvoked, []string{"planner"}) {
		t.Errorf("clonedInvoked = %v, want [planner]", clonedInvoked)
	}
	if !res.OK || !res.Repo.Cloned || res.Repo.Name != "planner" {
		t.Errorf("Clone result = %+v, want OK=true Cloned=true", res)
	}
}
