// Package hop wraps the `hop` personal repo-registry CLI (Constitution III
// — wrap, don't reinvent). It never parses `~/.config/hop/hop.yaml` directly;
// all registry reads and writes go through `hop` subprocesses invoked via
// exec.CommandContext with explicit argument slices and bounded timeouts
// (Constitution I).
package hop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"hexokit/internal/stdioexec"
)

const (
	configWhereTimeout = 5 * time.Second
	listTimeout        = 5 * time.Second
	treesListTimeout   = 15 * time.Second
	scanTimeout        = 30 * time.Second
	addTimeout         = 10 * time.Second
	rmTimeout          = 10 * time.Second
	cloneTimeout       = 5 * time.Minute

	defaultScanDepth = 3
	minScanDepth     = 1
	maxScanDepth     = 5
	maxPathLength    = 1024
)

var (
	// ErrHopMissing indicates the `hop` binary is not installed on PATH.
	ErrHopMissing = errors.New("hop binary not found on PATH")
	// ErrInvalidInput indicates a caller-supplied argument failed validation.
	ErrInvalidInput = errors.New("invalid hop input")
	// ErrRepoNotFound indicates the requested repo name is not registered in hop.yaml.
	ErrRepoNotFound = errors.New("repo not found in hop registry")
)

var (
	groupNamePattern    = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
	overrideNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	scpURLPattern       = regexp.MustCompile(`^[A-Za-z0-9._-]+@[A-Za-z0-9._-]+:[A-Za-z0-9._~/-]+$`)
)

// Status is the closed set of hop registry availability states.
type Status string

const (
	StatusMissing      Status = "missing"
	StatusUnconfigured Status = "unconfigured"
	StatusReady        Status = "ready"
)

// String returns the status string value.
func (s Status) String() string { return string(s) }

// ParseStatus parses a raw status string into the closed Status enum.
func ParseStatus(raw string) (Status, error) {
	switch raw {
	case string(StatusMissing):
		return StatusMissing, nil
	case string(StatusUnconfigured):
		return StatusUnconfigured, nil
	case string(StatusReady):
		return StatusReady, nil
	default:
		return "", fmt.Errorf("hop status must be one of: missing, unconfigured, ready (got %q)", raw)
	}
}

// Worktree is one worktree entry emitted by `hop ls --json --trees`.
type Worktree struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Dirty    bool   `json:"dirty"`
	Unpushed int    `json:"unpushed"`
}

// Repo is one entry from `hop ls --json`, enriched with on-disk clone status
// and optional worktree entries when `--trees` is requested.
type Repo struct {
	Name      string     `json:"name"`
	Path      string     `json:"path"`
	URL       string     `json:"url"`
	Group     string     `json:"group"`
	Cloned    bool       `json:"cloned"`
	Worktrees []Worktree `json:"worktrees,omitempty"`
}

// ListOptions controls optional flags on Client.ListWithOptions.
type ListOptions struct {
	Trees bool
}

// ListResult is the structured result of Client.List.
type ListResult struct {
	Status     Status `json:"status"`
	ConfigPath string `json:"configPath,omitempty"`
	Repos      []Repo `json:"repos"`
}

// ScanOptions configures Client.ScanWithOptions.
type ScanOptions struct {
	Dir    string
	Depth  int
	Group  string
	DryRun bool
}

// ScanResult is the structured result of Client.Scan, Client.ScanWithOptions,
// and Client.Add.
type ScanResult struct {
	ListResult
	Output string `json:"output,omitempty"`
	DryRun bool   `json:"dryRun,omitempty"`
}

// CloneResult is the structured result of Client.Clone.
type CloneResult struct {
	OK   bool `json:"ok"`
	Repo Repo `json:"repo"`
}

// Runner executes a command with explicit argument slices and returns stdout,
// stderr, and any execution error.
type Runner func(ctx context.Context, name string, args ...string) (stdout, stderr []byte, err error)

// Client wraps the `hop` CLI with injectable seams for testing.
type Client struct {
	LookPath func(file string) (string, error)
	Runner   Runner
	Stat     func(name string) (os.FileInfo, error)
	HomeDir  func() (string, error)
}

// NewClient constructs a production Client backed by os/exec and os.Stat.
func NewClient() *Client {
	return &Client{
		LookPath: exec.LookPath,
		Runner:   runExec,
		Stat:     os.Stat,
		HomeDir:  os.UserHomeDir,
	}
}

func runExec(ctx context.Context, name string, args ...string) ([]byte, []byte, error) {
	res, err := stdioexec.DefaultPool.Run(ctx, stdioexec.Call{
		Binary: name,
		Args:   args,
	})
	return res.Stdout, res.Stderr, err
}

func (c *Client) lookPathFn() func(string) (string, error) {
	if c != nil && c.LookPath != nil {
		return c.LookPath
	}
	return exec.LookPath
}

func (c *Client) runnerFn() Runner {
	if c != nil && c.Runner != nil {
		return c.Runner
	}
	return runExec
}

func (c *Client) statFn() func(string) (os.FileInfo, error) {
	if c != nil && c.Stat != nil {
		return c.Stat
	}
	return os.Stat
}

func (c *Client) homeDirFn() func() (string, error) {
	if c != nil && c.HomeDir != nil {
		return c.HomeDir
	}
	return os.UserHomeDir
}

func (c *Client) findHop() (string, error) {
	bin, err := c.lookPathFn()("hop")
	if err != nil {
		return "", ErrHopMissing
	}
	if bin == "" {
		return "hop", nil
	}
	return bin, nil
}

// FindBinary returns the resolved `hop` executable path on PATH, or
// ErrHopMissing if `hop` is not installed.
func (c *Client) FindBinary() (string, error) {
	return c.findHop()
}

// ValidateGroupName validates a hop group name against `^[a-z][a-z0-9_-]*$`.
func ValidateGroupName(group string) error {
	if !groupNamePattern.MatchString(group) {
		return fmt.Errorf("%w: group must match ^[a-z][a-z0-9_-]*$", ErrInvalidInput)
	}
	return nil
}

// ValidateOverrideName validates a hop `--name` override against
// `^[A-Za-z0-9][A-Za-z0-9._-]*$`.
func ValidateOverrideName(name string) error {
	if !overrideNamePattern.MatchString(name) {
		return fmt.Errorf("%w: overrideName must match ^[A-Za-z0-9][A-Za-z0-9._-]*$", ErrInvalidInput)
	}
	return nil
}

// ValidateCloneURL strictly validates an ad-hoc git remote URL before passing
// it to `hop clone`. Allows https://, http://, ssh://, and SCP-style
// user@host:owner/repo[.git] forms; rejects leading '-', whitespace, control
// chars, file://, ext::, and path traversal segments.
func ValidateCloneURL(raw string) error {
	if raw == "" {
		return fmt.Errorf("%w: url cannot be empty", ErrInvalidInput)
	}
	if len(raw) > maxPathLength {
		return fmt.Errorf("%w: url exceeds maximum length", ErrInvalidInput)
	}
	if strings.HasPrefix(raw, "-") {
		return fmt.Errorf("%w: url must not start with '-'", ErrInvalidInput)
	}
	for _, r := range raw {
		if r <= ' ' || r == 0x7f {
			return fmt.Errorf("%w: url contains invalid whitespace or control characters", ErrInvalidInput)
		}
	}
	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "file://") || strings.HasPrefix(lower, "ext::") {
		return fmt.Errorf("%w: unsupported git URL scheme", ErrInvalidInput)
	}
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil {
			return fmt.Errorf("%w: invalid git URL", ErrInvalidInput)
		}
		if u.Scheme != "https" && u.Scheme != "http" && u.Scheme != "ssh" {
			return fmt.Errorf("%w: url scheme must be https, http, or ssh", ErrInvalidInput)
		}
		if u.Host == "" || strings.Trim(u.Path, "/") == "" {
			return fmt.Errorf("%w: url must include host and repository path", ErrInvalidInput)
		}
		if strings.Contains(u.Path, "..") {
			return fmt.Errorf("%w: url path must not contain '..'", ErrInvalidInput)
		}
		return nil
	}
	if !scpURLPattern.MatchString(raw) {
		return fmt.Errorf("%w: url must be https://, http://, ssh://, or user@host:owner/repo", ErrInvalidInput)
	}
	colon := strings.IndexByte(raw, ':')
	repoPath := raw[colon+1:]
	if strings.HasPrefix(repoPath, "-") || strings.Contains(repoPath, "..") || strings.Trim(repoPath, "/") == "" {
		return fmt.Errorf("%w: invalid repository path in scp URL", ErrInvalidInput)
	}
	return nil
}

// DeriveRepoNameFromURL extracts the repository basename from a validated git
// URL (stripping any trailing `/` and `.git` suffix).
func DeriveRepoNameFromURL(rawURL string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(rawURL), "/")
	trimmed = strings.TrimSuffix(trimmed, ".git")
	if idx := strings.LastIndexAny(trimmed, "/:"); idx >= 0 && idx+1 < len(trimmed) {
		return trimmed[idx+1:]
	}
	return trimmed
}

// List inspects the local `hop` installation and returns all registered repos
// in YAML order without worktree lookups.
func (c *Client) List(ctx context.Context) (ListResult, error) {
	return c.ListWithOptions(ctx, ListOptions{})
}

// ListWithOptions inspects the local `hop` installation and returns all
// registered repos in YAML order, optionally invoking `--trees` for worktrees.
func (c *Client) ListWithOptions(ctx context.Context, opts ListOptions) (ListResult, error) {
	bin, err := c.findHop()
	if err != nil {
		return ListResult{Status: StatusMissing, Repos: []Repo{}}, nil
	}

	runner := c.runnerFn()

	var configPath string
	whereCtx, whereCancel := context.WithTimeout(ctx, configWhereTimeout)
	if out, _, whereErr := runner(whereCtx, bin, "config", "where"); whereErr == nil {
		configPath = strings.TrimSpace(string(out))
	}
	whereCancel()

	timeout := listTimeout
	args := []string{"ls", "--json"}
	if opts.Trees {
		timeout = treesListTimeout
		args = append(args, "--trees")
	}

	lsCtx, lsCancel := context.WithTimeout(ctx, timeout)
	defer lsCancel()
	out, stderr, lsErr := runner(lsCtx, bin, args...)
	if lsErr != nil {
		errText := strings.ToLower(string(stderr))
		if strings.Contains(errText, "no hop.yaml found") {
			return ListResult{
				Status:     StatusUnconfigured,
				ConfigPath: configPath,
				Repos:      []Repo{},
			}, nil
		}
		detail := strings.TrimSpace(string(stderr))
		if detail == "" {
			return ListResult{}, fmt.Errorf("%s: %w", strings.Join(args, " "), lsErr)
		}
		return ListResult{}, fmt.Errorf("%s: %w: %s", strings.Join(args, " "), lsErr, detail)
	}

	var raw []struct {
		Name      string     `json:"name"`
		Path      string     `json:"path"`
		URL       string     `json:"url"`
		Group     string     `json:"group"`
		Worktrees []Worktree `json:"worktrees"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return ListResult{}, fmt.Errorf("parse hop ls --json: %w", err)
	}
	if len(raw) == 0 {
		return ListResult{
			Status:     StatusUnconfigured,
			ConfigPath: configPath,
			Repos:      []Repo{},
		}, nil
	}

	stat := c.statFn()
	repos := make([]Repo, 0, len(raw))
	for _, r := range raw {
		cloned := false
		if r.Path != "" {
			if _, statErr := stat(filepath.Join(r.Path, ".git")); statErr == nil {
				cloned = true
			}
		}
		repos = append(repos, Repo{
			Name:      r.Name,
			Path:      r.Path,
			URL:       r.URL,
			Group:     r.Group,
			Cloned:    cloned,
			Worktrees: r.Worktrees,
		})
	}

	return ListResult{
		Status:     StatusReady,
		ConfigPath: configPath,
		Repos:      repos,
	}, nil
}

// Scan runs `hop add -r --depth <depth> <absDir>` on an existing directory and
// returns the refreshed repo list.
func (c *Client) Scan(ctx context.Context, dir string, depth int) (ScanResult, error) {
	return c.ScanWithOptions(ctx, ScanOptions{Dir: dir, Depth: depth})
}

// ScanWithOptions runs `hop add -r --depth <depth> [-g <group>] [-p] <absDir>`
// on an existing directory. When DryRun is true (`-p`), hop.yaml is not
// modified and DryRun=true is set on the returned ScanResult.
func (c *Client) ScanWithOptions(ctx context.Context, opts ScanOptions) (ScanResult, error) {
	bin, err := c.findHop()
	if err != nil {
		return ScanResult{}, err
	}
	absDir, err := c.resolveExistingDir(opts.Dir)
	if err != nil {
		return ScanResult{}, err
	}
	depth := opts.Depth
	if depth == 0 {
		depth = defaultScanDepth
	}
	if depth < minScanDepth || depth > maxScanDepth {
		return ScanResult{}, fmt.Errorf("%w: depth must be between %d and %d", ErrInvalidInput, minScanDepth, maxScanDepth)
	}
	if opts.Group != "" {
		if err := ValidateGroupName(opts.Group); err != nil {
			return ScanResult{}, err
		}
	}

	args := []string{"add", "-r", "--depth", strconv.Itoa(depth)}
	if opts.Group != "" {
		args = append(args, "-g", opts.Group)
	}
	if opts.DryRun {
		args = append(args, "-p")
	}
	args = append(args, absDir)

	scanCtx, cancel := context.WithTimeout(ctx, scanTimeout)
	defer cancel()
	stdout, stderr, runErr := c.runnerFn()(scanCtx, bin, args...)
	output := combineTrimmedOutput(stdout, stderr)
	if runErr != nil {
		if output != "" {
			return ScanResult{}, fmt.Errorf("hop add -r: %w: %s", runErr, output)
		}
		return ScanResult{}, fmt.Errorf("hop add -r: %w", runErr)
	}

	list, listErr := c.List(ctx)
	if listErr != nil {
		return ScanResult{}, listErr
	}
	return ScanResult{
		ListResult: list,
		Output:     output,
		DryRun:     opts.DryRun,
	}, nil
}

// Add registers a single existing directory via `hop add [-g <group>] <absDir>`
// and returns the refreshed repo list.
func (c *Client) Add(ctx context.Context, dir, group string) (ScanResult, error) {
	bin, err := c.findHop()
	if err != nil {
		return ScanResult{}, err
	}
	absDir, err := c.resolveExistingDir(dir)
	if err != nil {
		return ScanResult{}, err
	}
	if group != "" {
		if err := ValidateGroupName(group); err != nil {
			return ScanResult{}, err
		}
	}

	args := []string{"add"}
	if group != "" {
		args = append(args, "-g", group)
	}
	args = append(args, absDir)

	addCtx, cancel := context.WithTimeout(ctx, addTimeout)
	defer cancel()
	stdout, stderr, runErr := c.runnerFn()(addCtx, bin, args...)
	output := combineTrimmedOutput(stdout, stderr)
	if runErr != nil {
		if output != "" {
			return ScanResult{}, fmt.Errorf("hop add: %w: %s", runErr, output)
		}
		return ScanResult{}, fmt.Errorf("hop add: %w", runErr)
	}

	list, listErr := c.List(ctx)
	if listErr != nil {
		return ScanResult{}, listErr
	}
	return ScanResult{
		ListResult: list,
		Output:     output,
	}, nil
}

// Clone clones a registered repository by exact registry name via
// `hop clone <name>` after confirming the name exists in `hop ls --json`.
func (c *Client) Clone(ctx context.Context, name string) (CloneResult, error) {
	if strings.TrimSpace(name) == "" {
		return CloneResult{}, fmt.Errorf("%w: repo name cannot be empty", ErrInvalidInput)
	}
	bin, err := c.findHop()
	if err != nil {
		return CloneResult{}, err
	}

	list, err := c.List(ctx)
	if err != nil {
		return CloneResult{}, err
	}

	var matched *Repo
	for i := range list.Repos {
		if list.Repos[i].Name == name {
			matched = &list.Repos[i]
			break
		}
	}
	if matched == nil {
		return CloneResult{}, fmt.Errorf("%w: %q", ErrRepoNotFound, name)
	}

	cloneCtx, cancel := context.WithTimeout(ctx, cloneTimeout)
	defer cancel()
	stdout, stderr, runErr := c.runnerFn()(cloneCtx, bin, "clone", name)
	if runErr != nil {
		detail := combineTrimmedOutput(stdout, stderr)
		if detail != "" {
			return CloneResult{}, fmt.Errorf("hop clone %s: %w: %s", name, runErr, detail)
		}
		return CloneResult{}, fmt.Errorf("hop clone %s: %w", name, runErr)
	}

	repo := *matched
	if repo.Path != "" {
		_, statErr := c.statFn()(filepath.Join(repo.Path, ".git"))
		repo.Cloned = statErr == nil
	}
	return CloneResult{
		OK:   true,
		Repo: repo,
	}, nil
}

// CloneURL clones and registers an ad-hoc git URL via
// `hop clone <url> [--group <g>] [--name <n>] --no-cd` and returns the newly
// registered Repo entry.
func (c *Client) CloneURL(ctx context.Context, rawURL, group, overrideName string) (CloneResult, error) {
	if err := ValidateCloneURL(rawURL); err != nil {
		return CloneResult{}, err
	}
	if group != "" {
		if err := ValidateGroupName(group); err != nil {
			return CloneResult{}, err
		}
	}
	if overrideName != "" {
		if err := ValidateOverrideName(overrideName); err != nil {
			return CloneResult{}, err
		}
	}
	bin, err := c.findHop()
	if err != nil {
		return CloneResult{}, err
	}

	args := []string{"clone", rawURL}
	if group != "" {
		args = append(args, "--group", group)
	}
	if overrideName != "" {
		args = append(args, "--name", overrideName)
	}
	args = append(args, "--no-cd")

	cloneCtx, cancel := context.WithTimeout(ctx, cloneTimeout)
	defer cancel()
	stdout, stderr, runErr := c.runnerFn()(cloneCtx, bin, args...)
	if runErr != nil {
		detail := combineTrimmedOutput(stdout, stderr)
		if detail != "" {
			return CloneResult{}, fmt.Errorf("hop clone url: %w: %s", runErr, detail)
		}
		return CloneResult{}, fmt.Errorf("hop clone url: %w", runErr)
	}

	targetName := overrideName
	if targetName == "" {
		targetName = DeriveRepoNameFromURL(rawURL)
	}
	list, err := c.List(ctx)
	if err == nil {
		for i := range list.Repos {
			if list.Repos[i].Name == targetName {
				return CloneResult{OK: true, Repo: list.Repos[i]}, nil
			}
		}
		for i := range list.Repos {
			if list.Repos[i].URL == rawURL {
				return CloneResult{OK: true, Repo: list.Repos[i]}, nil
			}
		}
	}

	return CloneResult{
		OK: true,
		Repo: Repo{
			Name:   targetName,
			URL:    rawURL,
			Group:  group,
			Cloned: true,
		},
	}, nil
}

// Remove unregisters a repository by exact registry name via
// `hop rm <name> --yes` after confirming the name exists in `hop ls --json`.
func (c *Client) Remove(ctx context.Context, name string) (ListResult, error) {
	if strings.TrimSpace(name) == "" {
		return ListResult{}, fmt.Errorf("%w: repo name cannot be empty", ErrInvalidInput)
	}
	bin, err := c.findHop()
	if err != nil {
		return ListResult{}, err
	}

	list, err := c.List(ctx)
	if err != nil {
		return ListResult{}, err
	}
	found := false
	for i := range list.Repos {
		if list.Repos[i].Name == name {
			found = true
			break
		}
	}
	if !found {
		return ListResult{}, fmt.Errorf("%w: %q", ErrRepoNotFound, name)
	}

	rmCtx, cancel := context.WithTimeout(ctx, rmTimeout)
	defer cancel()
	stdout, stderr, runErr := c.runnerFn()(rmCtx, bin, "rm", name, "--yes")
	if runErr != nil {
		detail := combineTrimmedOutput(stdout, stderr)
		if detail != "" {
			return ListResult{}, fmt.Errorf("hop rm %s: %w: %s", name, runErr, detail)
		}
		return ListResult{}, fmt.Errorf("hop rm %s: %w", name, runErr)
	}

	return c.List(ctx)
}

func (c *Client) resolveExistingDir(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%w: directory cannot be empty", ErrInvalidInput)
	}
	if len(trimmed) > maxPathLength {
		return "", fmt.Errorf("%w: directory exceeds maximum length", ErrInvalidInput)
	}
	if strings.ContainsAny(trimmed, "\x00\n\r") {
		return "", fmt.Errorf("%w: directory contains invalid characters", ErrInvalidInput)
	}

	expanded := trimmed
	if trimmed == "~" || strings.HasPrefix(trimmed, "~/") {
		home, err := c.homeDirFn()()
		if err != nil || home == "" {
			return "", fmt.Errorf("%w: cannot determine home directory", ErrInvalidInput)
		}
		if trimmed == "~" {
			expanded = home
		} else {
			expanded = filepath.Join(home, trimmed[2:])
		}
	} else if strings.HasPrefix(trimmed, "~") {
		return "", fmt.Errorf("%w: ~user expansion is not supported; use ~/path", ErrInvalidInput)
	}

	abs, err := filepath.Abs(expanded)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	abs = filepath.Clean(abs)
	if strings.HasPrefix(abs, "-") {
		return "", fmt.Errorf("%w: resolved path must not start with '-'", ErrInvalidInput)
	}

	info, err := c.statFn()(abs)
	if err != nil {
		return "", fmt.Errorf("%w: directory does not exist: %s", ErrInvalidInput, trimmed)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%w: path is not a directory: %s", ErrInvalidInput, trimmed)
	}
	return abs, nil
}

func combineTrimmedOutput(stdout, stderr []byte) string {
	outStr := strings.TrimSpace(string(stdout))
	errStr := strings.TrimSpace(string(stderr))
	switch {
	case outStr != "" && errStr != "":
		return outStr + "\n" + errStr
	case outStr != "":
		return outStr
	default:
		return errStr
	}
}
