package testutil

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"rk/internal/gigfacts/gigfactstest"
)

// GigWho describes the `result` of a canned `gig who --json` envelope.
// Zero values give a plain Claude session: start `claude`, run `claude -p`,
// stdin prompt, skill prefix "/", registered and headless capable.
type GigWho struct {
	Start        []string
	Run          []string
	NoRun        bool
	Prompt       string
	Env          map[string]string
	SkillPrefix  string
	Unregistered bool
	// Raw replaces the whole stdout when non-empty (malformed-envelope cases).
	Raw string
}

// JSON renders the schema-1 envelope `gig who --json` prints.
func (w GigWho) JSON() string {
	if w.Raw != "" {
		return w.Raw
	}
	start, run, prompt, prefix := w.Start, w.Run, w.Prompt, w.SkillPrefix
	if start == nil {
		start = []string{"claude", "--dangerously-skip-permissions"}
	}
	if run == nil && !w.NoRun {
		run = []string{"claude", "-p", "--dangerously-skip-permissions"}
	}
	if prompt == "" {
		prompt = "stdin"
	}
	if prefix == "" {
		prefix = "/"
	}
	env := w.Env
	if env == nil {
		env = map[string]string{}
	}
	doc := map[string]any{
		"schema": 1,
		"result": map[string]any{
			"cli":          "claude",
			"command":      map[string]any{"start": start, "run": run, "prompt": prompt},
			"env":          env,
			"can":          map[string]any{"run": !w.NoRun},
			"skill_prefix": prefix,
			"registered":   !w.Unregistered,
		},
		"sources":  []any{},
		"warnings": []any{},
	}
	out, _ := json.Marshal(doc)
	return string(out)
}

// GigStub configures the fake `gig` binary WriteGig installs.
type GigStub struct {
	// Who is the stdout of `gig who`; a zero GigWho prints a plain Claude session.
	Who GigWho
	// WhoExit makes `gig who` exit with this code (stdout empty) when non-zero.
	WhoExit int
	// CLIsFull is the stdout of `gig clis --json --full`; empty answers with the
	// committed v0.5.3 fixture. CLIsFullExit makes it fail (stderr, no stdout).
	CLIsFull     string
	CLIsFullExit int
	// SkillsDirs is the stdout of `gig skills dirs --json` (installed CLIs);
	// empty derives the rows from CLIsFull's definitions. SkillsDirsByCLI holds
	// per-CLI answers for `gig skills dirs <cli> --json`; a CLI absent from the
	// map derives from CLIsFull, and a CLI the definitions do not name exits 1
	// with gig's unknown-CLI error envelope. SkillsDirsExit fails every row read.
	SkillsDirs      string
	SkillsDirsByCLI map[string]string
	SkillsDirsExit  int
	// FailPreset makes `gig who` exit 1 with gig's error envelope whenever
	// `--preset <FailPreset>` is among its arguments.
	FailPreset string
	// RoleLs is the stdout of `gig role ls`; RoleLsExit makes it fail.
	RoleLs     string
	RoleLsExit int
	// PresetLs is the stdout of `gig preset ls`; PresetLsExit makes it fail.
	PresetLs     string
	PresetLsExit int
	// HookLs is the stdout of `gig hook ls`; HookLsExit makes it fail.
	HookLs     string
	HookLsExit int
	// HookAddExit and HookRmExit make `gig hook add` / `gig hook rm` fail with a
	// message on stderr.
	HookAddExit int
	HookRmExit  int
}

// GigCall is one recorded invocation of the fake gig.
type GigCall struct {
	Argv []string
	Cwd  string
	// Stdin is the first line the process read from stdin (scripted stubs only).
	Stdin string
	// Env holds TMUX_PANE, TMUX and FAB_AGENT_PRESET as the process saw them;
	// a variable that was unset is absent.
	Env map[string]string
}

var gigRecordedEnv = []string{"TMUX_PANE", "TMUX", "FAB_AGENT_PRESET"}

// WriteGig writes an executable fake `gig` into dir and returns the path of
// the log it appends one block per invocation to (read it with ReadGigCalls).
// The script uses only shell builtins, so it runs with PATH holding nothing but
// its own directory, and never touches the real ~/.config/gig.
func WriteGig(t *testing.T, dir string, g GigStub) string {
	t.Helper()
	log, err := writeGig(dir, g)
	if err != nil {
		t.Fatalf("write gig stub: %v", err)
	}
	return log
}

// WriteGigMain is WriteGig for a TestMain, where there is no *testing.T. It
// panics on a write failure.
func WriteGigMain(dir string, g GigStub) string {
	log, err := writeGig(dir, g)
	if err != nil {
		panic(err)
	}
	return log
}

func writeGig(dir string, g GigStub) (string, error) {
	log := filepath.Join(dir, "gig-calls.log")

	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("{\n  echo '--CALL--'\n  for a in \"$@\"; do printf 'A:%s\\n' \"$a\"; done\n  printf 'CWD:%s\\n' \"$(pwd)\"\n")
	for _, name := range gigRecordedEnv {
		b.WriteString("  [ -n \"${" + name + "+x}\" ] && printf 'E:" + name + "=%s\\n' \"$" + name + "\"\n")
	}
	b.WriteString("} >> " + shQuote(log) + "\n")
	b.WriteString("case \"$1\" in\n")
	b.WriteString("  who)\n")
	if g.FailPreset != "" {
		b.WriteString("    prev=''; for a in \"$@\"; do if [ \"$prev\" = '--preset' ] && [ \"$a\" = " + shQuote(g.FailPreset) + " ]; then\n")
		b.WriteString("      printf '%s\\n' '{\"schema\":1,\"error\":{\"code\":\"operational\",\"message\":\"unknown preset\"}}'; echo 'unknown preset' >&2; exit 1; fi; prev=\"$a\"; done\n")
	}
	if g.WhoExit != 0 {
		b.WriteString("    echo 'gig: who failed' >&2; exit " + itoa(g.WhoExit) + " ;;\n")
	} else {
		b.WriteString("    printf '%s\\n' " + shQuote(g.Who.JSON()) + "; exit 0 ;;\n")
	}
	b.WriteString("  clis)\n")
	if g.CLIsFullExit != 0 {
		b.WriteString("    echo 'gig: clis failed' >&2; exit " + itoa(g.CLIsFullExit) + " ;;\n")
	} else {
		b.WriteString("    printf '%s\\n' " + shQuote(fixtureCLIsFull(g)) + "; exit 0 ;;\n")
	}
	b.WriteString("  skills)\n    case \"$2\" in\n      dirs)\n")
	b.WriteString("        case \"$3\" in\n")
	if g.SkillsDirsExit != 0 {
		b.WriteString("          *) echo 'gig: skills dirs failed' >&2; exit " + itoa(g.SkillsDirsExit) + " ;;\n")
	} else {
		b.WriteString("          ''|--json) printf '%s\\n' " + shQuote(fixtureSkillsDirs(g, "")) + "; exit 0 ;;\n")
		for _, name := range fixtureCLINames(g) {
			body, exit := fixtureSkillsDirs(g, name), 0
			if body == "" {
				body, exit = fixtureUnknownCLI(name)
			}
			b.WriteString("          " + shQuote(name) + ")\n")
			if exit != 0 {
				b.WriteString("            printf '%s\\n' " + shQuote(body) + "; echo 'gig: unknown CLI' >&2; exit " + itoa(exit) + " ;;\n")
			} else {
				b.WriteString("            printf '%s\\n' " + shQuote(body) + "; exit 0 ;;\n")
			}
		}
		b.WriteString("          *) printf '%s\\n' " + shQuote(GigRefusal("operational", `unknown CLI`)) + "; echo 'gig: unknown CLI' >&2; exit 1 ;;\n")
	}
	b.WriteString("        esac ;;\n    esac ;;\n")
	b.WriteString("  role)\n")
	if g.RoleLsExit != 0 {
		b.WriteString("    echo 'gig: role ls failed' >&2; exit " + itoa(g.RoleLsExit) + " ;;\n")
	} else {
		b.WriteString("    printf '%s\\n' " + shQuote(g.RoleLs) + "; exit 0 ;;\n")
	}
	b.WriteString("  preset)\n")
	if g.PresetLsExit != 0 {
		b.WriteString("    echo 'gig: preset ls failed' >&2; exit " + itoa(g.PresetLsExit) + " ;;\n")
	} else {
		b.WriteString("    printf '%s\\n' " + shQuote(g.PresetLs) + "; exit 0 ;;\n")
	}
	b.WriteString("  hook)\n    case \"$2\" in\n")
	if g.HookLsExit != 0 {
		b.WriteString("      ls) echo 'gig: hook ls failed' >&2; exit " + itoa(g.HookLsExit) + " ;;\n")
	} else {
		b.WriteString("      ls) printf '%s\\n' " + shQuote(g.HookLs) + "; exit 0 ;;\n")
	}
	b.WriteString("      add) echo 'gig: hook add refused' >&2; exit " + itoa(g.HookAddExit) + " ;;\n")
	b.WriteString("      rm) echo 'gig: hook rm refused' >&2; exit " + itoa(g.HookRmExit) + " ;;\n")
	b.WriteString("    esac ;;\n")
	b.WriteString("esac\nexit 0\n")
	return log, os.WriteFile(filepath.Join(dir, "gig"), []byte(b.String()), 0o755)
}

// ReadGigCalls parses the log WriteGig returned, in call order. A missing log
// is zero calls.
func ReadGigCalls(t *testing.T, log string) []GigCall {
	t.Helper()
	data, err := os.ReadFile(log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatalf("read gig log: %v", err)
	}
	var calls []GigCall
	var cur *GigCall
	for _, line := range strings.Split(string(data), "\n") {
		switch {
		case line == "--CALL--":
			calls = append(calls, GigCall{Env: map[string]string{}})
			cur = &calls[len(calls)-1]
		case cur == nil:
		case strings.HasPrefix(line, "A:"):
			cur.Argv = append(cur.Argv, strings.TrimPrefix(line, "A:"))
		case strings.HasPrefix(line, "CWD:"):
			cur.Cwd = strings.TrimPrefix(line, "CWD:")
		case strings.HasPrefix(line, "I:"):
			cur.Stdin = strings.TrimPrefix(line, "I:")
		case strings.HasPrefix(line, "E:"):
			k, v, _ := strings.Cut(strings.TrimPrefix(line, "E:"), "=")
			cur.Env[k] = v
		}
	}
	return calls
}

// GigOnPath installs the fake gig in a fresh temp dir that REPLACES PATH, so
// nothing else (including a real gig) is reachable, and returns its call log.
// Callers that also need tmux or wt stubs write them into the returned dir.
func GigOnPath(t *testing.T, g GigStub) (dir, log string) {
	t.Helper()
	dir = t.TempDir()
	log = WriteGig(t, dir, g)
	t.Setenv("PATH", dir)
	return dir, log
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// fixtureCLI is the subset of one `gig clis --json --full` row the fake gig
// needs to derive `skills dirs` answers.
type fixtureCLI struct {
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
	Skills    struct {
		Dirs    []string `json:"dirs"`
		Project []string `json:"project"`
	} `json:"skills"`
}

// fixtureCLIs decodes the committed fixture's rows; a read or decode failure
// yields no rows (the derived answers then say so).
func fixtureCLIs() []fixtureCLI {
	raw, err := gigfactstest.ClisFull()
	if err != nil {
		return nil
	}
	var env struct {
		Result []fixtureCLI `json:"result"`
	}
	if json.Unmarshal(raw, &env) != nil {
		return nil
	}
	return env.Result
}

func fixtureCLIsFull(g GigStub) string {
	if g.CLIsFull != "" {
		return g.CLIsFull
	}
	raw, err := gigfactstest.ClisFull()
	if err != nil {
		return GigRefusal("operational", "gig fixture unreadable")
	}
	return string(raw)
}

// fixtureCLINames lists every CLI the fixture defines plus every CLI named by a
// scripted skills answer, sorted.
func fixtureCLINames(g GigStub) []string {
	seen := map[string]bool{}
	for _, c := range fixtureCLIs() {
		seen[c.Name] = true
	}
	for name := range g.SkillsDirsByCLI {
		seen[name] = true
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func fixtureSkillsDirs(g GigStub, cli string) string {
	if cli == "" {
		return orGigDocument(g.SkillsDirs, installedSkillsDirs(fixtureCLIs()))
	}
	if body, ok := g.SkillsDirsByCLI[cli]; ok {
		return body
	}
	for _, c := range fixtureCLIs() {
		if c.Name == cli {
			return skillsDirsDocument([]fixtureCLI{c})
		}
	}
	return ""
}

func fixtureUnknownCLI(name string) (string, int) {
	return GigRefusal("operational", fmt.Sprintf("unknown CLI %q", name)), 1
}

func installedSkillsDirs(clis []fixtureCLI) string {
	var installed []fixtureCLI
	for _, c := range clis {
		if c.Installed {
			installed = append(installed, c)
		}
	}
	return skillsDirsDocument(installed)
}

func skillsDirsDocument(clis []fixtureCLI) string {
	rows := make([]map[string]any, 0, len(clis))
	for _, c := range clis {
		rows = append(rows, map[string]any{
			"cli":     c.Name,
			"dirs":    expandGigDirs(c.Skills.Dirs),
			"project": c.Skills.Project,
		})
	}
	return GigResult(rows)
}

func orGigDocument(configured, derived string) string {
	if configured != "" {
		return configured
	}
	return derived
}

// expandGigDirs resolves the definition grammar `~/…`, `/…` and
// `${NAME:-default}/…` against the test process's environment, which is what
// the fake gig inherits.
func expandGigDirs(dirs []string) []string {
	out := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		out = append(out, expandGigDir(dir))
	}
	return out
}

func expandGigDir(dir string) string {
	if rest, ok := strings.CutPrefix(dir, "${"); ok {
		if end := strings.Index(rest, "}"); end > 0 {
			if name, def, ok := strings.Cut(rest[:end], ":-"); ok {
				if v := os.Getenv(name); v != "" && filepath.IsAbs(v) {
					return v + rest[end+1:]
				}
				return expandTilde(def) + rest[end+1:]
			}
		}
	}
	return expandTilde(dir)
}

func expandTilde(p string) string {
	if p == "~" {
		return os.Getenv("HOME")
	}
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		return filepath.Join(os.Getenv("HOME"), rest)
	}
	return p
}

// GigPresets renders a `gig preset ls --json` document for the given preset
// names with no row marked built-in.
func GigPresets(names ...string) string {
	return GigPresetsWithBuiltin("", names...)
}

// GigPresetsWithBuiltin marks the named row as gig's built-in preset.
func GigPresetsWithBuiltin(builtin string, names ...string) string {
	rows := make([]map[string]any, 0, len(names))
	for _, n := range names {
		rows = append(rows, map[string]any{"name": n, "source": "shipped", "description": n + " preset", "default": false, "builtin": n == builtin && builtin != ""})
	}
	out, _ := json.Marshal(map[string]any{"schema": 1, "result": rows})
	return string(out)
}

// GigRule is one scripted response of WriteGigScript: the first rule whose
// Match is a prefix of the space-joined argv answers the call.
type GigRule struct {
	// Match is the argv prefix, space-joined ("preset put mine").
	Match string
	// Stdout and Stderr are printed verbatim; Exit is the exit code.
	Stdout string
	Stderr string
	Exit   int
	// Hang makes the call spin until the caller's timeout kills it.
	Hang bool
}

// GigRefusal renders the error envelope gig prints on stdout when it refuses
// a write (exit 1) or rejects its usage (exit 2).
func GigRefusal(code, message string) string {
	out, _ := json.Marshal(map[string]any{"schema": 1, "error": map[string]any{"code": code, "message": message}})
	return string(out)
}

// GigResult renders a schema-1 envelope around result.
func GigResult(result any, warnings ...string) string {
	if warnings == nil {
		warnings = []string{}
	}
	out, _ := json.Marshal(map[string]any{"schema": 1, "result": result, "warnings": warnings})
	return string(out)
}

const GigModelsFetchedAt = "2026-12-03T08:00:00Z"
const GigModelsWarning = "codex: model discovery failed: boom; using models cached at " + GigModelsFetchedAt

func GigCachedModels() GigRule {
	return GigRule{Match: "models --json --cached", Stdout: gigModels("claude", "cache")}
}

func GigRefreshedModels() GigRule {
	return GigRule{Match: "models --json --refresh", Stdout: gigModels("codex", "stale-cache", GigModelsWarning)}
}

func GigFailedRefresh(message string) GigRule {
	return GigRule{Match: "models --json --refresh", Stdout: GigRefusal("operational", message), Exit: 1}
}

func gigModels(cli, from string, warnings ...string) string {
	return GigResult([]map[string]any{{
		"cli": cli, "discovery": cli, "from": from, "fetched_at": GigModelsFetchedAt,
		"models": []map[string]any{{"id": "opus", "label": "Opus", "efforts": []string{"low", "high"}, "default": true, "source": "discovered"}},
	}}, warnings...)
}

// WriteGigScript writes a fake `gig` that records every call (argv, cwd,
// recorded env, first stdin line) and answers from rules, in order. An
// unmatched call exits 2 with "unscripted gig call" on stderr, so a command
// the code under test was never expected to issue fails loudly. Builtins only,
// like WriteGig. Returns the call log (read it with ReadGigCalls).
func WriteGigScript(t *testing.T, dir string, rules []GigRule) string {
	t.Helper()
	log := filepath.Join(dir, "gig-calls.log")
	var b strings.Builder
	// One printf per call: concurrent invocations append whole blocks, never
	// interleaved lines.
	b.WriteString("#!/bin/sh\nline=''\nIFS= read -r line || true\nnl='\n'\n")
	b.WriteString("blk=\"--CALL--$nl\"\nfor a in \"$@\"; do blk=\"${blk}A:$a$nl\"; done\n")
	b.WriteString("blk=\"${blk}CWD:$(pwd)$nl\"\nblk=\"${blk}I:$line$nl\"\n")
	for _, name := range gigRecordedEnv {
		b.WriteString("[ -n \"${" + name + "+x}\" ] && blk=\"${blk}E:" + name + "=$" + name + "$nl\"\n")
	}
	b.WriteString("printf '%s' \"$blk\" >> " + shQuote(log) + "\n")
	b.WriteString("case \"$*\" in\n")
	for _, r := range rules {
		b.WriteString("  " + shQuote(r.Match) + "*)\n")
		if r.Hang {
			b.WriteString("    while :; do :; done ;;\n")
			continue
		}
		if r.Stderr != "" {
			b.WriteString("    printf '%s\\n' " + shQuote(r.Stderr) + " >&2\n")
		}
		if r.Stdout != "" {
			b.WriteString("    printf '%s\\n' " + shQuote(r.Stdout) + "\n")
		}
		b.WriteString("    exit " + itoa(r.Exit) + " ;;\n")
	}
	b.WriteString("  *) echo 'unscripted gig call' >&2; exit 2 ;;\nesac\n")
	if err := os.WriteFile(filepath.Join(dir, "gig"), []byte(b.String()), 0o755); err != nil {
		t.Fatalf("write gig script: %v", err)
	}
	return log
}

// GigScriptOnPath installs WriteGigScript in a fresh temp dir that REPLACES
// PATH (nothing else, including a real gig, is reachable) and points HOME at
// another temp dir, so no scripted run can read the real ~/.config/gig.
func GigScriptOnPath(t *testing.T, rules []GigRule) (home, log string) {
	t.Helper()
	dir := t.TempDir()
	log = WriteGigScript(t, dir, rules)
	t.Setenv("PATH", dir)
	home = t.TempDir()
	t.Setenv("HOME", home)
	return home, log
}
