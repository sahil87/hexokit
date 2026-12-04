package testutil

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
