package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"rk/internal/fsatomic"
	"rk/internal/tmux"
)

// agent_setup_legacy.go — the one-release hand-over of hook entries an older
// xk installed under the run-kit mark. gig shipped no --adopt flag (its
// Constitution IV keeps gig caller-neutral), so hexokit removes its own old
// entries itself: on install only after `gig events install` accepted every
// CLI sharing the file (install first, so a refused or failed write leaves the
// working run-kit hook in place), and on uninstall ahead of `gig events rm`
// (the halves are independent — a gig rm failure never undoes the removal).
// This file is deleted one release after 261207-nwno: when it goes, `xk agent
// setup` stops recognizing the run-kit generations, and `legacyFindings`
// disappears from doctor.

// What an older xk wrote: claude/codex/gemini nested JSON hooks, agy's named
// hook, copilot/opencode whole marker-owned files, and kimi's TOML block.
const (
	// rkHookMarker names the option the gen-1 inline hook wrote.
	rkHookMarker = tmux.LegacyAgentStateOption
	// rkNamedHookKey is the top-level key the old agy installer owned.
	rkNamedHookKey = "run-kit"
	// kimiHooksBlockBegin/End delimit the old kimi TOML block.
	kimiHooksBlockBegin = "# >>> rk agent hooks >>>"
	kimiHooksBlockEnd   = "# <<< rk agent hooks <<<"
	// skillManagedByMarker is the marker the old opencode plugin carried.
	skillManagedByMarker = "managed-by: rk agent-setup"
)

// legacyInstaller is how an older xk wrote a CLI's hooks.
type legacyInstaller int

const (
	legacyJSONHooks legacyInstaller = iota
	legacyNamedJSON
	// legacyHookFile is a whole JSON hooks file (copilot's hooks/run-kit.json),
	// owned only when every handler is a complete historical wrapper.
	legacyHookFile
	// legacyPluginFile is a whole JS plugin (opencode's plugins/run-kit.js),
	// owned only when its first line is the historical managed-by header.
	legacyPluginFile
	legacyMarkerBlock
)

// legacyTarget is one CLI the old installers wrote to.
type legacyTarget struct {
	provider     string
	kind         legacyInstaller
	settingsPath string
	filePath     string
	blockPath    string
}

// legacyTargets is the old install table's paths, unchanged.
func legacyTargets(home string) []legacyTarget {
	codexHome := os.Getenv("CODEX_HOME")
	if codexHome == "" {
		codexHome = filepath.Join(home, ".codex")
	}
	copilotHome := os.Getenv("COPILOT_HOME")
	if copilotHome == "" {
		copilotHome = filepath.Join(home, ".copilot")
	}
	kimiHome := os.Getenv("KIMI_CODE_HOME")
	if kimiHome == "" {
		kimiHome = filepath.Join(home, ".kimi-code")
	}
	return []legacyTarget{
		{provider: "claude", kind: legacyJSONHooks, settingsPath: filepath.Join(home, claudeSettingsRelPath)},
		{provider: "codex", kind: legacyJSONHooks, settingsPath: filepath.Join(codexHome, "hooks.json")},
		{provider: "gemini", kind: legacyJSONHooks, settingsPath: filepath.Join(home, ".gemini", "settings.json")},
		{provider: "copilot", kind: legacyHookFile, filePath: filepath.Join(copilotHome, "hooks", "run-kit.json")},
		{provider: "kimi", kind: legacyMarkerBlock, blockPath: filepath.Join(kimiHome, "config.toml")},
		{provider: "opencode", kind: legacyPluginFile, filePath: filepath.Join(home, ".config", "opencode", "plugins", "run-kit.js")},
		{provider: "agy", kind: legacyNamedJSON, settingsPath: filepath.Join(home, ".gemini", "config", "hooks.json")},
	}
}

// legacyRemoval is one target with entries to remove.
type legacyRemoval struct {
	target legacyTarget
	count  int
}

// legacyProblem is a legacy target whose file could not be understood — a
// malformed marker block, an unparseable settings file, a marker file mixing
// the older xk's entries with other handlers, or a target that is not a
// readable regular file. Its bytes are never touched; the path and the reason
// are surfaced instead.
type legacyProblem struct {
	path string
	err  error
	kind legacyInstaller
}

// errLegacyMixedFile marks a marker file that holds both an older xk's wrapper
// and another handler: the whole-file removal would delete the user's handler,
// so the file is left intact and surfaced instead.
var errLegacyMixedFile = errors.New("the file mixes run-kit hook entries with other handlers")

// legacyProblemAdvice names the repair for the problem's error class, never
// for the file's format alone — an unreadable file gets access advice, not
// advice to edit content nobody could read. Every branch ends with the retry:
// a hand repair alone does not hand the file to gig.
func legacyProblemAdvice(p legacyProblem) string {
	switch {
	case errors.Is(p.err, errLegacySymlinkedFile):
		return "it is a symlink — remove the run-kit file (or its link) by hand, then re-run `rk agent setup`"
	case errors.Is(p.err, errLegacyMixedFile), errors.Is(p.err, errLegacyUnrecognized):
		return "remove the run-kit entries by hand (the file holds other content too), then re-run `rk agent setup`"
	case errors.Is(p.err, errNotRegularFile), errors.Is(p.err, errFileTooLarge):
		return "replace it with a readable regular file (or remove it) by hand, then re-run `rk agent setup`"
	case errors.Is(p.err, errLegacyMalformedJSON):
		return "fix the file's JSON, then re-run `rk agent setup`"
	case errors.Is(p.err, errLegacyMarkerBlock):
		return "repair or remove the run-kit marker block by hand, then re-run `rk agent setup`"
	default:
		return "make the file readable (or remove it) by hand, then re-run `rk agent setup`"
	}
}

// scanLegacy walks the legacy targets, from file reads only, splitting them
// into removals (owned entries to remove) and problems (files that could not
// be understood).
func scanLegacy(home string) ([]legacyRemoval, []legacyProblem) {
	var removals []legacyRemoval
	var problems []legacyProblem
	for _, t := range legacyTargets(home) {
		n, err := countLegacyEntries(t)
		switch {
		case err != nil:
			problems = append(problems, legacyProblem{path: t.path(), err: err, kind: t.kind})
		case n > 0:
			removals = append(removals, legacyRemoval{target: t, count: n})
		}
	}
	return removals, problems
}

// legacyFinding is one legacy file, for doctor: either entries to hand over or
// a problem that stopped the scan (count 0, problem set). advice carries the
// format-appropriate repair computed at scan time — the problem travels as
// text, so the error class behind it (a mixed marker file, a non-regular
// target) must be decided before the string is rendered.
type legacyFinding struct {
	provider string
	path     string
	count    int
	problem  string
	kind     legacyInstaller
	advice   string
}

// legacyFindings is the doctor view of scanLegacy.
func legacyFindings(home string) []legacyFinding {
	removals, problems := scanLegacy(home)
	var out []legacyFinding
	for _, p := range removals {
		out = append(out, legacyFinding{provider: p.target.provider, path: p.target.path(), count: p.count})
	}
	for _, p := range problems {
		out = append(out, legacyFinding{path: p.path, problem: p.err.Error(), kind: p.kind, advice: legacyProblemAdvice(p)})
	}
	return out
}

// removeLegacyPlan writes every planned removal, reporting each file changed.
// The files are independent, so a failure on one never leaves the later ones
// untouched: every removal is attempted and the failures are joined.
func removeLegacyPlan(sink outputSink, plan []legacyRemoval) error {
	var errs []error
	for _, p := range plan {
		changed, err := removeLegacyTarget(p.target)
		if err != nil {
			errs = append(errs, fmt.Errorf("agent hooks: remove legacy entries from %s: %w", p.target.path(), err))
			continue
		}
		if changed {
			sink.Notef("%s: removed %d run-kit entries from %s.\n", p.target.provider, p.count, p.target.path())
		}
	}
	return errors.Join(errs...)
}

// path is the file a finding names.
func (t legacyTarget) path() string {
	switch t.kind {
	case legacyHookFile, legacyPluginFile:
		return t.filePath
	case legacyMarkerBlock:
		return t.blockPath
	case legacyJSONHooks, legacyNamedJSON:
		return t.settingsPath
	}
	return ""
}

// errLegacyMarkerBlock marks a Kimi config whose old run-kit marker block
// cannot be located unambiguously; the file is left untouched.
var errLegacyMarkerBlock = errors.New("the run-kit marker block is malformed")

// tomlCommentLines reports, per line, whether the line starts outside a TOML
// multiline string — the only place a marker line can be a comment. It tracks
// basic and literal strings (single-line and multiline, escapes in basic
// strings) and comments; an unterminated single-line string or a multiline
// string still open at the end of the file is errLegacyMarkerBlock, since the
// file's comment positions cannot then be known.
func tomlCommentLines(lines []string) ([]bool, error) {
	eligible := make([]bool, len(lines))
	inMulti := "" // the closing delimiter of the open multiline string, if any
	for n, line := range lines {
		eligible[n] = inMulti == ""
		for i := 0; i < len(line); {
			if inMulti != "" {
				if inMulti == `"""` && line[i] == '\\' {
					i += 2
					continue
				}
				if strings.HasPrefix(line[i:], inMulti) {
					i += len(inMulti)
					inMulti = ""
					continue
				}
				i++
				continue
			}
			switch {
			case line[i] == '#':
				i = len(line)
			case strings.HasPrefix(line[i:], `"""`), strings.HasPrefix(line[i:], "'''"):
				inMulti = line[i : i+3]
				i += 3
			case line[i] == '"' || line[i] == '\'':
				quote := line[i]
				j := i + 1
				for ; j < len(line) && line[j] != quote; j++ {
					if quote == '"' && line[j] == '\\' {
						j++
					}
				}
				if j >= len(line) {
					return nil, fmt.Errorf("%w: an unterminated string on line %d", errLegacyMarkerBlock, n+1)
				}
				i = j + 1
			default:
				i++
			}
		}
	}
	if inMulti != "" {
		return nil, fmt.Errorf("%w: a multiline string is never closed", errLegacyMarkerBlock)
	}
	return eligible, nil
}

// kimiLegacyBlock locates the old run-kit block in a Kimi config, validating
// the WHOLE marker sequence the way gig validates its own toml-block files:
// markers count only as comment lines outside TOML strings (marker-shaped text
// inside a string value is the person's data), every begin is closed by the
// next end, no begin nests, no end stands alone, and at most one block exists
// (the old installer wrote exactly one). Anything else is errLegacyMarkerBlock,
// so a block whose extent is uncertain is never removed.
func kimiLegacyBlock(lines []string) (start, stop int, found bool, err error) {
	eligible, err := tomlCommentLines(lines)
	if err != nil {
		return 0, 0, false, err
	}
	start = -1
	for i, line := range lines {
		if !eligible[i] {
			continue
		}
		switch strings.TrimSpace(line) {
		case kimiHooksBlockBegin:
			if start >= 0 && !found {
				return 0, 0, false, fmt.Errorf("%w: it begins again before its end marker (line %d)", errLegacyMarkerBlock, i+1)
			}
			if found {
				for j := i + 1; j < len(lines); j++ {
					if eligible[j] && strings.TrimSpace(lines[j]) == kimiHooksBlockEnd {
						return 0, 0, false, fmt.Errorf("%w: the file holds more than one block", errLegacyMarkerBlock)
					}
				}
				return 0, 0, false, fmt.Errorf("%w: a second block on line %d has no end marker", errLegacyMarkerBlock, i+1)
			}
			start = i
		case kimiHooksBlockEnd:
			if start < 0 || found {
				return 0, 0, false, fmt.Errorf("%w: a stray end marker on line %d", errLegacyMarkerBlock, i+1)
			}
			stop, found = i, true
		}
	}
	if start >= 0 && !found {
		return 0, 0, false, fmt.Errorf("%w: the block has no end marker", errLegacyMarkerBlock)
	}
	return start, stop, found, nil
}

// --- the cleanup's two rules --------------------------------------------------
//
// 1. Fail closed. An entry, key or whole file is the old xk's only when it
//    exactly matches what a historical installer wrote. Anything the cleanup
//    does not fully understand is a legacy problem: the file is named and left
//    byte-identical, never guessed at.
// 2. One safe writer. Every change goes through writeLegacyFile (an atomic
//    replace of the real file behind any symlink, mode kept) or
//    deleteLegacyFile (a plain regular file only, parent never pruned) — the
//    same rules gig's installers follow for other tools' config.

// legacyInspection is what one read of a legacy target found: how many of the
// old xk's entries it holds and what removing them means — deleting the whole
// file, or the file's content once the entries are gone. Counting (preview,
// doctor) and removal share it, so both judge the same bytes the same way.
type legacyInspection struct {
	count  int
	remove bool
	next   []byte
}

// inspectLegacyTarget reads one legacy target once and applies the
// fail-closed ownership rule for its format.
func inspectLegacyTarget(t legacyTarget) (legacyInspection, error) {
	//exhaustive:enforce
	switch t.kind {
	case legacyHookFile, legacyPluginFile:
		content, exists, err := readLegacyFile(t.filePath)
		if err != nil || !exists {
			return legacyInspection{}, err
		}
		owned, err := markerFileOwnership(t.kind, content)
		if err != nil || !owned {
			return legacyInspection{}, err
		}
		if err := requirePlainFile(t.filePath); err != nil {
			return legacyInspection{}, err
		}
		return legacyInspection{count: 1, remove: true}, nil
	case legacyMarkerBlock:
		content, exists, err := readLegacyFile(t.blockPath)
		if err != nil || !exists {
			return legacyInspection{}, err
		}
		lines := strings.Split(content, "\n")
		start, stop, found, err := kimiLegacyBlock(lines)
		if err != nil || !found {
			return legacyInspection{}, err
		}
		kept := append(append(make([]string, 0, len(lines)), lines[:start]...), lines[stop+1:]...)
		return legacyInspection{count: 1, next: []byte(strings.Join(kept, "\n"))}, nil
	case legacyJSONHooks:
		settings, err := readSettings(t.settingsPath)
		if err != nil {
			return legacyInspection{}, err
		}
		if err := validateNestedHooks(settings); err != nil {
			return legacyInspection{}, err
		}
		n := countLegacyRkEntries(settings)
		if n == 0 {
			return legacyInspection{}, nil
		}
		next := cloneJSONMap(settings)
		unmergeHooks(next)
		data, err := marshalSettings(next)
		return legacyInspection{count: n, next: data}, err
	case legacyNamedJSON:
		settings, err := readSettings(t.settingsPath)
		if err != nil {
			return legacyInspection{}, err
		}
		value, ok := settings[rkNamedHookKey]
		if !ok {
			return legacyInspection{}, nil
		}
		if err := namedHookOwnership(value); err != nil {
			return legacyInspection{}, err
		}
		next := cloneJSONMap(settings)
		delete(next, rkNamedHookKey)
		data, err := marshalSettings(next)
		return legacyInspection{count: 1, next: data}, err
	}
	return legacyInspection{}, nil
}

// countLegacyEntries counts the older xk's entries in one target.
func countLegacyEntries(t legacyTarget) (int, error) {
	in, err := inspectLegacyTarget(t)
	return in.count, err
}

// removeLegacyTarget removes the older xk's entries from one target and
// reports whether anything changed. Callers invoke it only after consent. It
// re-inspects the file, so it acts on what is there now.
func removeLegacyTarget(t legacyTarget) (bool, error) {
	in, err := inspectLegacyTarget(t)
	if err != nil || in.count == 0 {
		return false, err
	}
	if in.remove {
		return true, deleteLegacyFile(t.path())
	}
	return true, writeLegacyFile(t.path(), in.next)
}

// marshalSettings renders a settings document the way the old installers did:
// two-space indent and a trailing newline.
func marshalSettings(m map[string]any) ([]byte, error) {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// errLegacySymlinkedFile marks a whole legacy file that is itself a symlink:
// deleting it would remove the link or a file outside the CLI's directory, so
// the person decides.
var errLegacySymlinkedFile = errors.New("the file is a symlink")

// requirePlainFile refuses a whole legacy file that is not a regular file at
// its own path (a symlink included).
func requirePlainFile(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s: %w", path, errLegacySymlinkedFile)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s: %w", path, errNotRegularFile)
	}
	return nil
}

// deleteLegacyFile removes a whole owned legacy file: only a regular file at
// the path itself, re-checked at the moment of removal. The parent directory
// is never pruned — it may be a symlink into a dotfiles tree, or hold another
// tool's files, and removing a symlinked directory removes the link.
func deleteLegacyFile(path string) error {
	if err := requirePlainFile(path); err != nil {
		return err
	}
	return os.Remove(path)
}

// writeLegacyFile replaces a legacy config's content atomically: symlinks are
// followed to the real file, a temp file is written in that file's own
// directory and renamed over it, and the file's mode is kept. A failed write
// leaves the original bytes in place — never a truncated document — and a
// dotfiles symlink stays a symlink.
func writeLegacyFile(path string, data []byte) error {
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(target)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s: %w", target, errNotRegularFile)
	}
	perm := info.Mode().Perm()
	if err := fsatomic.WriteFile(target, data, perm); err != nil {
		return err
	}
	// The temp file's creation mode passes through the umask; restore the
	// original mode on the published file (it can only have been stricter).
	return os.Chmod(target, perm)
}

// --- file identity -------------------------------------------------------------

// fileIdentity names one real config file across every alias: the fully
// resolved path (symlinks, including a symlinked parent) plus the file's
// os.FileInfo, so two hard links — which resolve to different paths — still
// compare equal. It is the single identity rule the hand-over uses for
// grouping, protection and execution: a CLI's legacy target, gig's reported
// path and a second CLI's alias are all compared this way.
type fileIdentity struct {
	resolved string
	info     os.FileInfo // nil when the file does not exist
}

// identifyFile resolves path's identity. A path that does not resolve (a
// missing file) is identified by its cleaned, directory-resolved form.
func identifyFile(path string) fileIdentity {
	resolved := path
	if real, err := filepath.EvalSymlinks(path); err == nil {
		resolved = real
	} else if dir, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		resolved = filepath.Join(dir, filepath.Base(path))
	}
	info, _ := os.Stat(path)
	return fileIdentity{resolved: filepath.Clean(resolved), info: info}
}

// same reports whether two identities name the same real file: an equal
// resolved path (symlinked aliases) or os.SameFile (hard links).
func (a fileIdentity) same(b fileIdentity) bool {
	if a.resolved == b.resolved {
		return true
	}
	return a.info != nil && b.info != nil && os.SameFile(a.info, b.info)
}

// sameConfigFile reports whether two paths name the same real file.
func sameConfigFile(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return identifyFile(a).same(identifyFile(b))
}

// legacyFile is the hand-over's view of one real config file: every legacy
// target that resolves to it (aliases and hard links included), and the owned
// entries the scan found among them.
type legacyFile struct {
	path    string
	targets []legacyTarget
	counts  map[legacyTarget]int
	entries int
}

// groupLegacyFiles groups every legacy target by file identity, attaching the
// counts scanLegacy found. A file appears once however many CLIs alias it.
func groupLegacyFiles(home string, removals []legacyRemoval) []legacyFile {
	counts := make(map[legacyTarget]int, len(removals))
	for _, r := range removals {
		counts[r.target] = r.count
	}
	var files []legacyFile
	var ids []fileIdentity
	for _, t := range legacyTargets(home) {
		id := identifyFile(t.path())
		idx := -1
		for i := range ids {
			if ids[i].same(id) {
				idx = i
				break
			}
		}
		if idx < 0 {
			files = append(files, legacyFile{path: t.path(), counts: map[legacyTarget]int{}})
			ids = append(ids, id)
			idx = len(files) - 1
		}
		files[idx].targets = append(files[idx].targets, t)
		if n := counts[t]; n > 0 {
			files[idx].counts[t] = n
			files[idx].entries += n
		}
	}
	return files
}

// providers names the CLIs whose legacy target resolves to this file, in the
// legacy table's order.
func (f legacyFile) providers() string {
	names := make([]string, 0, len(f.targets))
	for _, t := range f.targets {
		names = append(names, t.provider)
	}
	return strings.Join(names, ", ")
}

// removeLegacyFile removes every owned entry from the file, reporting the
// change. Callers gate the call: install only for a file whose every CLI gig
// accepted, uninstall for every file the scan found.
func removeLegacyFile(sink outputSink, f legacyFile) error {
	changed := false
	for _, t := range f.targets {
		if f.counts[t] == 0 {
			continue
		}
		did, err := removeLegacyTarget(t)
		if err != nil {
			return fmt.Errorf("agent hooks: remove legacy entries from %s: %w", t.path(), err)
		}
		changed = changed || did
	}
	if changed {
		sink.Notef("%s: removed %d run-kit entries from %s.\n", f.providers(), f.entries, f.path)
	}
	return nil
}

// --- ownership -----------------------------------------------------------------

// The generation of an installer wrapper. Zero means the command is not a
// wrapper.
const (
	hookGenInline    = 1 // writes the retired option itself
	hookGenAgentHook = 2 // delegates through the `agent-hook` root alias
	hookGenFamily    = 3 // delegates through `agent hook`
)

// The final inline installer walked up to the Claude process before stamping
// its pid.
const legacyPIDWalk = `p=$PPID; i=0; while [ $i -lt 3 ] && [ -n "$p" ] && [ "$(ps -o comm= -p "$p" 2>/dev/null)" != "claude" ]; do p=$(ps -o ppid= -p "$p" 2>/dev/null | tr -d " "); i=$((i+1)); done; [ "$(ps -o comm= -p "$p" 2>/dev/null)" = "claude" ] || p=""; `

func legacyOwnedHook(cmd string) bool {
	const guard = `sh -c '[ -n "$TMUX_PANE" ] || exit 0; `
	body, wrapped := strings.CutPrefix(cmd, guard)
	if !wrapped {
		return false
	}
	// Match each historical wrapper including its state payload and closing
	// quote. A command before or after the tmux write makes it user-authored.
	for _, state := range []string{agentStateActive, agentStateWaiting, agentStateIdle} {
		set := `tmux set-option -pt "$TMUX_PANE" ` + rkHookMarker + ` "` + state + `:$(date +%s)`
		end := `" 2>/dev/null || true'`
		switch body {
		case set + end, set + ":$PPID" + end, legacyPIDWalk + set + "${p:+:$p}" + end:
			return true
		}
	}
	return false
}

var hookInvocation = regexp.MustCompile(`"(/[^"]+)" (agent-hook|agent hook) --agent ([a-z][a-z0-9-]*) (active|idle|waiting|stamp) `)

// singlePathHookPath reports whether a release that wrote single-path wrappers
// would have embedded path.
func singlePathHookPath(path string) bool {
	return filepath.IsAbs(path) && !strings.ContainsAny(path, hookUnsafePathChars)
}

// legacyProviderSet is the set of provider tokens the old installers emitted —
// the legacy target table's providers.
var legacyProviderSet = func() map[string]bool {
	set := map[string]bool{}
	for _, t := range legacyTargets("") {
		set[t.provider] = true
	}
	return set
}()

// delegatedHookGeneration regenerates the whole wrapper from the parameters it
// parses, so a prefix, suffix or extra shell operation belongs to the user.
func delegatedHookGeneration(cmd string) int {
	calls := hookInvocation.FindAllStringSubmatch(cmd, 3)
	if len(calls) < 1 || len(calls) > 2 {
		return 0
	}
	first := calls[0]
	stable := calls[len(calls)-1][1]
	if len(calls) == 2 {
		if validateHookPath(first[1]) != nil || validateHookPath(stable) != nil {
			return 0
		}
	} else if !singlePathHookPath(stable) {
		return 0
	}
	provider, state := first[3], first[4]
	// Only the provider tokens the old installers actually emitted count: the
	// wrapper regenerates byte-for-byte from the parsed provider, so the table's
	// tokens are what separates our wrapper from a user's look-alike naming a
	// process or an unknown CLI.
	if !legacyProviderSet[provider] {
		return 0
	}
	if first[2] == "agent-hook" {
		body := fmt.Sprintf(`sh -c '[ -n "$TMUX_PANE" ] || exit 0; "%s" agent-hook --agent %s %s 2>/dev/null || true'`, stable, provider, state)
		if len(calls) == 1 && (cmd == body || cmd == "/bin/"+body) {
			return hookGenAgentHook
		}
		return 0
	}
	launcher := ""
	if len(calls) == 2 {
		launcher = first[1]
	}
	if cmd == legacyAgentStateHookCommand(launcher, stable, state, provider) ||
		cmd == legacyAgentStateHookCommandJSON(launcher, stable, state, provider) {
		return hookGenFamily
	}
	return 0
}

// rkHookGeneration reports which installer generation wrote cmd, or zero.
func rkHookGeneration(cmd string) int {
	if legacyOwnedHook(cmd) {
		return hookGenInline
	}
	return delegatedHookGeneration(cmd)
}

func rkHandlerCommand(value any) (string, bool) {
	handler := asMap(value)
	cmd, ok := handler["command"].(string)
	if !ok || (handler["type"] != nil && handler["type"] != "command") {
		return "", false
	}
	return cmd, rkHookGeneration(cmd) != 0
}

// legacyAgentStateHookCommand is the gen-3 wrapper format, kept only so the
// recognizer can regenerate it. The installers no longer write it.
func legacyAgentStateHookCommand(launcherPath, stablePath, state, provider string) string {
	if launcherPath == "" {
		return fmt.Sprintf(
			`/bin/sh -c '[ -n "$TMUX_PANE" ] || exit 0; "%s" agent hook --agent %s %s 2>/dev/null || true'`,
			stablePath, provider, state,
		)
	}
	return fmt.Sprintf(
		`/bin/sh -c '[ -n "$TMUX_PANE" ] || exit 0; "%s" agent hook --agent %s %s 2>/dev/null || "%s" agent hook --agent %s %s 2>/dev/null || true'`,
		launcherPath, provider, state, stablePath, provider, state,
	)
}

// legacyAgentStateHookCommandJSON is the gen-3 JSON-result variant, kept only
// for recognition (agy's old named hook).
func legacyAgentStateHookCommandJSON(launcherPath, stablePath, state, provider string) string {
	if launcherPath == "" {
		return fmt.Sprintf(
			`/bin/sh -c '[ -n "$TMUX_PANE" ] && "%s" agent hook --agent %s %s 2>/dev/null; echo "{}"'`,
			stablePath, provider, state,
		)
	}
	return fmt.Sprintf(
		`/bin/sh -c '[ -n "$TMUX_PANE" ] && { "%s" agent hook --agent %s %s 2>/dev/null || "%s" agent hook --agent %s %s 2>/dev/null; }; echo "{}"'`,
		launcherPath, provider, state, stablePath, provider, state,
	)
}

// --- removal -------------------------------------------------------------------

// unmergeHooks removes exactly the owned hook entries from every event array,
// leaving non-owned entries and all other config untouched.
func unmergeHooks(settings map[string]any) {
	hooksRoot := asMap(settings["hooks"])
	if hooksRoot == nil {
		return
	}
	for event, v := range hooksRoot {
		groups := asSlice(v)
		if len(groups) == 0 {
			continue
		}
		arr := removeRkEntries(groups)
		if len(arr) == 0 {
			delete(hooksRoot, event)
		} else {
			hooksRoot[event] = arr
		}
	}
	if len(hooksRoot) == 0 {
		delete(settings, "hooks")
	} else {
		settings["hooks"] = hooksRoot
	}
}

// removeRkEntries keeps a matcher group's other handlers in order; a group
// left with no handlers is dropped.
func removeRkEntries(arr []any) []any {
	var out []any
	for _, raw := range arr {
		entry := asMap(raw)
		handlers := asSlice(entry["hooks"])
		var user []any
		for _, h := range handlers {
			if _, owned := rkHandlerCommand(h); !owned {
				user = append(user, h)
			}
		}
		switch {
		case len(user) == len(handlers):
			out = append(out, raw)
		case len(user) > 0:
			entry["hooks"] = user
			out = append(out, entry)
		}
	}
	return out
}

// countLegacyRkEntries counts hook groups holding an owned handler.
func countLegacyRkEntries(settings map[string]any) int {
	n := 0
	for _, v := range asMap(settings["hooks"]) {
		for _, e := range asSlice(v) {
			for _, h := range asSlice(asMap(e)["hooks"]) {
				if _, owned := rkHandlerCommand(h); owned {
					n++
					break
				}
			}
		}
	}
	return n
}

// unmergeNamedHook removes exactly the old agy named entry.
func unmergeNamedHook(settings map[string]any) {
	delete(settings, rkNamedHookKey)
}

// errLegacyUnrecognized marks a legacy file or key holding content the old
// installers never wrote (an unexpected shape or key): whether it carries the
// old xk's entries cannot be decided safely, so it is left untouched.
var errLegacyUnrecognized = errors.New("the file holds content the old installer never wrote")

// errLegacyMalformedJSON marks a legacy JSON hooks file that does not parse:
// whether it holds an older xk's entries cannot be decided, so the CLI is kept
// out of gig's write and the file is surfaced untouched.
var errLegacyMalformedJSON = errors.New("the hooks file is not valid JSON")

// legacyPluginHeader is the first two lines every historical OpenCode plugin
// carried, verbatim (unchanged across every release that wrote the file).
const legacyPluginHeader = "// " + skillManagedByMarker + " — installed by `rk agent setup`; do not edit\n" +
	"// (re-running setup replaces this file in place; --uninstall removes it).\n"

// markerFileOwnership reports whether a whole marker file is an older xk's,
// dispatched by the file's historical format, and why a file holding its
// entries is not.
func markerFileOwnership(kind legacyInstaller, content string) (bool, error) {
	//exhaustive:enforce
	switch kind {
	case legacyHookFile:
		return hookFileOwnership(content)
	case legacyPluginFile:
		return strings.HasPrefix(content, legacyPluginHeader), nil
	case legacyJSONHooks, legacyNamedJSON, legacyMarkerBlock:
		// Not whole-file formats: their entries are judged inside the file.
	}
	return false, nil
}

// handlerShape decides whether one handler, under one event, is exactly what an
// old installer wrote for that format: required keys present with their
// historical values, no other keys, and a command that is a complete
// historical wrapper (rkHookGeneration — never a substring or marker match).
type handlerShape func(event string, handler map[string]any) bool

// copilotHandler is the old Copilot writer's handler: {type: "command",
// command} plus, on "notification" only, one of its two matchers.
func copilotHandler(event string, h map[string]any) bool {
	for key := range h {
		switch key {
		case "type", "command":
		case "matcher":
			m, ok := h[key].(string)
			if !ok || event != "notification" || (m != "permission_prompt|elicitation_dialog" && m != "agent_idle") {
				return false
			}
		default:
			return false
		}
	}
	return historicalCommand(h)
}

// agyHandler is the old agy writer's handler: exactly {type: "command",
// command, timeout: 30} under PreInvocation or Stop.
func agyHandler(event string, h map[string]any) bool {
	if event != "PreInvocation" && event != "Stop" || len(h) != 3 || h["timeout"] != float64(30) {
		return false
	}
	return historicalCommand(h)
}

// historicalCommand reports a handler of type "command" whose command is a
// complete historical wrapper.
func historicalCommand(h map[string]any) bool {
	if h["type"] != "command" {
		return false
	}
	cmd, ok := h["command"].(string)
	return ok && rkHookGeneration(cmd) != 0
}

// handlerTable walks an {event: [handler, …]} object — the shape both the
// Copilot hook file and agy's named hook use — counting the handlers that are
// exactly historical and the others. A value, event list or handler that is
// not that shape is errLegacyUnrecognized.
func handlerTable(v any, shape handlerShape) (owned, other int, err error) {
	events, ok := v.(map[string]any)
	if !ok {
		return 0, 0, errLegacyUnrecognized
	}
	for event, raw := range events {
		handlers, ok := raw.([]any)
		if !ok {
			return 0, 0, errLegacyUnrecognized
		}
		for _, h := range handlers {
			handler, ok := h.(map[string]any)
			if !ok {
				return 0, 0, errLegacyUnrecognized
			}
			if shape(event, handler) {
				owned++
			} else {
				other++
			}
		}
	}
	return owned, other, nil
}

// hookFileOwnership reports whether a Copilot hooks file is wholly an older
// xk's. The historical writer produced exactly {"version": 1, "hooks": {event:
// [handler, …]}}. A file that does not parse is errLegacyMalformedJSON; any
// other shape, key or value is errLegacyUnrecognized; a valid file mixing old
// wrappers with other handlers is errLegacyMixedFile. An empty file, or a
// valid file holding none of the old wrappers, is simply not ours and no
// problem.
func hookFileOwnership(content string) (bool, error) {
	if strings.TrimSpace(content) == "" {
		return false, nil
	}
	var doc any
	if err := json.Unmarshal([]byte(content), &doc); err != nil {
		return false, fmt.Errorf("%w: %v", errLegacyMalformedJSON, err)
	}
	top, ok := doc.(map[string]any)
	if !ok {
		return false, errLegacyUnrecognized
	}
	owned, other, err := handlerTable(top["hooks"], copilotHandler)
	if err != nil {
		return false, err
	}
	if owned == 0 {
		return false, nil
	}
	if len(top) != 2 || top["version"] != float64(1) {
		return false, errLegacyUnrecognized
	}
	if other > 0 {
		return false, errLegacyMixedFile
	}
	return true, nil
}

// namedHookOwnership checks the value under agy's "run-kit" key. The key is
// only removed when every handler under it is exactly the old xk's.
func namedHookOwnership(value any) error {
	owned, other, err := handlerTable(value, agyHandler)
	switch {
	case err != nil:
		return err
	case owned == 0:
		return errLegacyUnrecognized
	case other > 0:
		return errLegacyMixedFile
	}
	return nil
}

// validateNestedHooks checks the claude/codex/gemini document shape the old
// installer merged into — {"hooks": {event: [{matcher?: string, hooks:
// [handler-object, …]}, …]}} — before its entries are counted. A shape the
// cleanup cannot walk (a hooks array, a non-list event, a non-object group or
// handler) is errLegacyUnrecognized, never "no old entries".
func validateNestedHooks(settings map[string]any) error {
	raw, ok := settings["hooks"]
	if !ok {
		return nil
	}
	events, ok := raw.(map[string]any)
	if !ok {
		return errLegacyUnrecognized
	}
	for _, v := range events {
		groups, ok := v.([]any)
		if !ok {
			return errLegacyUnrecognized
		}
		for _, g := range groups {
			group, ok := g.(map[string]any)
			if !ok {
				return errLegacyUnrecognized
			}
			if m, has := group["matcher"]; has {
				if _, ok := m.(string); !ok {
					return errLegacyUnrecognized
				}
			}
			handlers, ok := group["hooks"].([]any)
			if !ok {
				return errLegacyUnrecognized
			}
			for _, h := range handlers {
				if _, ok := h.(map[string]any); !ok {
					return errLegacyUnrecognized
				}
			}
		}
	}
	return nil
}
