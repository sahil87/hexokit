package daemon

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"hexokit/internal/tmux"
)

// envNameRe is the set of variable names the tmux config parser can carry in a
// `set-environment` line. Names outside it (bash's exported functions,
// `BASH_FUNC_x%%`) are skipped.
var envNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// tmuxInternalEnv are keys tmux itself manages; they are never unset from the
// global environment.
var tmuxInternalEnv = map[string]bool{"TMUX": true, "TMUX_PANE": true}

// envFileDir resolves where the temporary tmux command file lives: the
// per-user runtime dir when the session has one, else the OS temp dir.
// A seam so tests pin it to a temp dir they can inspect.
var envFileDir = func() string { return os.Getenv("XDG_RUNTIME_DIR") }

// tmuxQuote renders value as one double-quoted word for tmux's config parser.
// Inside double quotes tmux expands `$VAR` and honors backslash escapes, so
// `\`, `"` and `$` are escaped and control bytes are written as escapes —
// which also keeps every command on one physical line. ok is false for a
// value tmux cannot carry faithfully (invalid UTF-8 would be rewritten).
func tmuxQuote(value string) (string, bool) {
	if !utf8.ValidString(value) {
		return "", false
	}
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range value {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '$':
			b.WriteString(`\$`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\%03o`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String(), true
}

// envSyncPlan is the minimal change set that turns a server's global
// environment into the desired one.
type envSyncPlan struct {
	set   [][2]string // name, value — sorted by name
	unset []string    // sorted
}

// planEnvSync diffs desired (KEY=VALUE entries) against current (the server's
// global env). A key is set when absent or different; a key in current but not
// desired is unset unless tmux manages it. A multi-line desired value is
// always set: show-environment's one-line-per-variable output cannot confirm
// it is unchanged.
func planEnvSync(current map[string]string, desired []string) envSyncPlan {
	want := make(map[string]string, len(desired))
	for _, kv := range desired {
		name, value, ok := strings.Cut(kv, "=")
		if !ok || name == "" {
			continue
		}
		want[name] = value
	}
	var plan envSyncPlan
	for name, value := range want {
		if !envNameRe.MatchString(name) {
			slog.Debug("daemon env sync skipped an unrepresentable name", "name", name)
			continue
		}
		if _, ok := tmuxQuote(value); !ok {
			slog.Debug("daemon env sync skipped an unrepresentable value", "key", name)
			continue
		}
		if cur, have := current[name]; !have || cur != value || strings.ContainsAny(value, "\n\r") {
			plan.set = append(plan.set, [2]string{name, value})
		}
	}
	for name := range current {
		if _, keep := want[name]; keep || tmuxInternalEnv[name] || !envNameRe.MatchString(name) {
			continue
		}
		plan.unset = append(plan.unset, name)
	}
	sort.Slice(plan.set, func(i, j int) bool { return plan.set[i][0] < plan.set[j][0] })
	sort.Strings(plan.unset)
	return plan
}

// render writes the plan as tmux config lines, one command per line.
func (p envSyncPlan) render() string {
	var b strings.Builder
	for _, kv := range p.set {
		quoted, _ := tmuxQuote(kv[1])
		fmt.Fprintf(&b, "set-environment -g %s %s\n", kv[0], quoted)
	}
	for _, name := range p.unset {
		fmt.Fprintf(&b, "set-environment -gu %s\n", name)
	}
	return b.String()
}

// syncServerGlobalEnv replaces the live rk-daemon server's global environment
// with desired. Values reach tmux through a 0600 temp file and `source-file`,
// never argv, so secrets stay out of `ps`; the file is removed before
// returning. Returns an error for the caller to log — the sync is best-effort.
func syncServerGlobalEnv(ctx context.Context, desired []string) error {
	current, err := tmux.ServerGlobalEnv(ctx, serverSocket)
	if err != nil {
		return fmt.Errorf("reading the server environment: %w", err)
	}
	if current == nil {
		return nil
	}
	plan := planEnvSync(current, desired)
	if len(plan.set) == 0 && len(plan.unset) == 0 {
		return nil
	}
	path, err := writeEnvFile(plan.render())
	if err != nil {
		return err
	}
	defer os.Remove(path)
	if err := runTmux(ctx, "source-file", path); err != nil {
		return fmt.Errorf("applying the environment file: %w", err)
	}
	return nil
}

// writeEnvFile writes content to a new owner-only (0600) temp file and returns
// its path; the caller removes it.
func writeEnvFile(content string) (string, error) {
	f, err := os.CreateTemp(envFileDir(), "rk-daemon-env-*.conf")
	if err != nil && envFileDir() != "" {
		f, err = os.CreateTemp("", "rk-daemon-env-*.conf")
	}
	if err != nil {
		return "", fmt.Errorf("creating the environment file: %w", err)
	}
	fail := func(step string, err error) (string, error) {
		f.Close()
		os.Remove(f.Name())
		return "", fmt.Errorf("%s the environment file: %w", step, err)
	}
	if err := f.Chmod(0o600); err != nil {
		return fail("restricting", err)
	}
	if _, err := f.WriteString(content); err != nil {
		return fail("writing", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(f.Name())
		return "", fmt.Errorf("closing the environment file: %w", err)
	}
	return f.Name(), nil
}
