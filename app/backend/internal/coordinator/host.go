// Package coordinator implements the host-local, fenced private assignment executor.
package coordinator

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"golang.org/x/sys/unix"
	"gopkg.in/yaml.v3"

	"rk/internal/config"
	"rk/internal/cron"
	"rk/internal/filelock"
)

const policyPath = "/etc/hexokit/coordinator.json"
const inputLimit = 64 << 10

type Policy struct {
	Isolated  bool           `json:"isolated_principals"`
	Host      string         `json:"host"`
	Machine   string         `json:"machine"`
	Server    string         `json:"server"`
	Repo      string         `json:"repo"`
	StateHome string         `json:"state_home"`
	Service   int            `json:"service_uid"`
	Owner     int            `json:"owner_uid"`
	Deputy    int            `json:"deputy_uid"`
	Workers   map[string]int `json:"worker_uids"`
}

// The service account is the trusted writer. Sudo installs SUDO_UID when a
// bound principal runs the single administrator-allowlisted command as it.
func Execute(ctx context.Context, input io.Reader, schema *jsonschema.Resolved) (any, error) {
	if goruntime.GOOS != "linux" {
		return nil, errors.New("the authenticated runtime requires a Linux dispatch host; local ask-mode launch is available")
	}
	if err := securePath(policyPath, 0, false, false); err != nil {
		return nil, fmt.Errorf("coordinator deployment: %w", err)
	}
	var p Policy
	if err := readJSON(policyPath, &p); err != nil {
		return nil, err
	}
	host, err := os.Hostname()
	if err != nil {
		return nil, err
	}
	uid, err := strconv.Atoi(os.Getenv("SUDO_UID"))
	if err != nil || os.Getuid() != p.Service || os.Geteuid() != p.Service {
		return nil, errors.New("the isolated executor must be entered through the fixed sudo rule")
	}
	if err = p.validate(host, uid); err != nil {
		return nil, err
	}
	dir := filepath.Join(p.StateHome, "coordinator")
	if err = securePath(dir, p.Service, true, true); err != nil {
		return nil, err
	}
	if config.FindGitRoot(dir) != "" {
		return nil, errors.New("private state inside a worktree")
	}
	return runtime{policy: p, dir: dir, uid: uid, clock: systemClock, eligible: func(deputy bool, seat string) ([]byte, error) { return p.checkProject(schema, deputy, seat) }, reminder: p.reconcileReminder}.run(ctx, input)
}

func (p Policy) validate(host string, uid int) error {
	if !p.Isolated {
		return errors.New("host administrator has not verified isolation of all service, owner, deputy and worker identities")
	}
	if p.Host == "" || p.Host != host || p.Machine == "" || !cron.ValidSlug(p.Server) || len(p.Workers) == 0 {
		return errors.New("missing or mismatched host, machine, server or workers")
	}
	if !filepath.IsAbs(p.Repo) || filepath.Clean(p.Repo) != p.Repo || !filepath.IsAbs(p.StateHome) || filepath.Clean(p.StateHome) != p.StateHome || filepath.Base(p.StateHome) != "hexokit" {
		return errors.New("deployment needs canonical absolute repository and HexoKit state paths")
	}
	seen := map[int]bool{}
	ids := []int{p.Service, p.Owner, p.Deputy}
	for seat, id := range p.Workers {
		if strings.TrimSpace(seat) == "" {
			return errors.New("empty worker seat")
		}
		ids = append(ids, id)
	}
	for _, id := range ids {
		if id <= 0 || seen[id] {
			return errors.New("all service, owner, deputy and worker principals must be distinct and non-root")
		}
		seen[id] = true
	}
	if uid == p.Service || !seen[uid] {
		return errors.New("unbound caller")
	}
	return nil
}

func (p Policy) binding() string {
	b, _ := json.Marshal(p)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

// Every ancestor is checked before opening its child. A proven non-writable
// directory cannot be raced by a worker. Linux POSIX ACL write rights are
// also bounded by the group-class mask represented in these mode bits.
func securePath(path string, owner int, directory, private bool) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return errors.New("unsafe noncanonical path")
	}
	if parent := filepath.Dir(path); parent != path {
		if err := securePath(parent, owner, true, false); err != nil {
			return err
		}
	}
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || (int(st.Uid) != owner && (private || st.Uid != 0)) || fi.Mode().Perm()&0o022 != 0 || (private && fi.Mode().Perm()&0o077 != 0) {
		return fmt.Errorf("unsafe ownership or permissions on %s", path)
	}
	if directory {
		if !fi.IsDir() {
			return fmt.Errorf("expected protected directory %s", path)
		}
	} else if !fi.Mode().IsRegular() || st.Nlink != 1 {
		return fmt.Errorf("expected unlinked regular file %s", path)
	}
	return nil
}

func readLimited(r io.Reader, max int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, max+1))
	if int64(len(data)) > max {
		return nil, errors.New("input exceeds size limit")
	}
	return data, err
}

func decode(data []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	if err := uniqueKeys(json.NewDecoder(bytes.NewReader(data)), false); err != nil {
		return err
	}
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if err := d.Decode(new(any)); !errors.Is(err, io.EOF) {
		return errors.New("expected exactly one JSON value")
	}
	return nil
}

// encoding/json accepts repeated keys and folds case for struct fields. A
// grant with competing spellings of a bound must have no interpretation.
func uniqueKeys(d *json.Decoder, seatNames bool) error {
	t, err := d.Token()
	if err != nil {
		return err
	}
	delimiter, container := t.(json.Delim)
	if !container {
		return nil
	}
	seen := map[string]bool{}
	for d.More() {
		childSeats := false
		if delimiter == '{' {
			key, err := d.Token()
			if err != nil {
				return err
			}
			k, ok := key.(string)
			if !ok {
				return errors.New("invalid JSON key")
			}
			if !seatNames {
				k = strings.ToLower(k)
				childSeats = k == "worker_uids"
			}
			if seen[k] {
				return errors.New("duplicate JSON key")
			}
			seen[k] = true
		}
		if err := uniqueKeys(d, childSeats); err != nil {
			return err
		}
	}
	_, err = d.Token()
	return err
}

func readJSON(path string, v any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := readLimited(f, inputLimit)
	if err != nil {
		return err
	}
	return decode(b, v)
}

func (p Policy) readProjectConfig() ([]byte, error) {
	// The worktree can change while this privileged reader traverses it.
	// Anchor each lookup on the open parent and disallow links at every step.
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	for _, component := range strings.Split(strings.TrimPrefix(p.Repo, "/"), "/") {
		next, err := unix.Openat(fd, component, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		unix.Close(fd)
		if err != nil {
			return nil, err
		}
		fd = next
	}
	defer unix.Close(fd)
	var git unix.Stat_t
	if err = unix.Fstatat(fd, ".git", &git, unix.AT_SYMLINK_NOFOLLOW); err != nil || (git.Mode&unix.S_IFMT != unix.S_IFDIR && git.Mode&unix.S_IFMT != unix.S_IFREG) {
		return nil, errors.New("bound repository is unavailable")
	}
	n, err := unix.Openat(fd, "coordinator.yaml", unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(n), "coordinator.yaml")
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return nil, errors.New("project configuration must be a regular file")
	}
	return readLimited(f, inputLimit)
}

func (p Policy) checkProject(schema *jsonschema.Resolved, deputy bool, seat string) ([]byte, error) {
	data, err := p.readProjectConfig()
	if err != nil {
		return nil, err
	}
	var cfg struct {
		Features struct{ Deputy bool }
		Machines map[string]struct {
			Reach    string
			AlwaysOn bool `yaml:"always_on"`
			Sleeps   bool
		}
		Workers []struct{ Name, Machine string }
	}
	d := yaml.NewDecoder(bytes.NewReader(data))
	var node yaml.Node
	if err = d.Decode(&node); err != nil {
		return nil, err
	}
	var fields map[string]any
	if err = node.Decode(&fields); err != nil {
		return nil, err
	}
	if err = schema.Validate(fields); err != nil {
		return nil, fmt.Errorf("invalid coordinator project configuration: %w", err)
	}
	if err = node.Decode(&cfg); err != nil {
		return nil, err
	}
	if err = d.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, errors.New("ambiguous project configuration")
	}
	m, ok := cfg.Machines[p.Machine]
	if !ok || m.Reach != "local" || deputy && (!cfg.Features.Deputy || !m.AlwaysOn || m.Sleeps) {
		return nil, errors.New("project has not requested a deputy on this always-on local machine or machine is unresolved")
	}
	matches := 0
	for _, w := range cfg.Workers {
		if w.Name == seat {
			machine, ok := cfg.Machines[w.Machine]
			if !ok || (machine.Reach != "local" && machine.Reach != "ssh") {
				return nil, errors.New("worker machine unresolved")
			}
			matches++
		}
	}
	if matches != 1 {
		return nil, errors.New("project must identify exactly one destination seat")
	}
	return data, nil
}

type runtime struct {
	elapsed  func() (bootObservation, error)
	policy   Policy
	dir      string
	uid      int
	clock    func() (time.Time, error)
	eligible func(bool, string) ([]byte, error)
	reminder func(Shift, bool) error
}

func (r runtime) run(ctx context.Context, input io.Reader) (any, error) {
	data, err := readLimited(input, inputLimit)
	if err != nil {
		return nil, err
	}
	var req request
	if err = decode(data, &req); err != nil {
		return nil, err
	}
	op, err := parseVerb(req.Verb)
	if err != nil {
		return nil, err
	}
	if err = r.permit(op); err != nil {
		return nil, err
	}
	dir, err := os.Open(r.dir)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	if err = filelock.Exclusive(ctx, dir); err != nil {
		return nil, err
	}
	s, err := r.load()
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	return r.apply(op, req.Body, s)
}
