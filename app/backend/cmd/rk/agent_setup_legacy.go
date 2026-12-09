package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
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

// legacyProblemAdvice names the repair appropriate to the problem: a marker
// file mixing the older xk's entries with other handlers is repaired by
// removing only those entries, a target that is not a readable regular file by
// replacing the file itself, a TOML marker block by hand, and a settings file
// that failed to parse by fixing its JSON. Every branch ends with the retry —
// a hand repair alone does not hand the file to gig.
func legacyProblemAdvice(p legacyProblem) string {
	switch {
	case errors.Is(p.err, errLegacySymlinkedFile):
		return "it is a symlink — remove the run-kit file (or its link) by hand, then re-run `rk agent setup`"
	case errors.Is(p.err, errLegacyMixedFile), errors.Is(p.err, errLegacyUnrecognized):
		return "remove the run-kit entries by hand (other handlers share the file), then re-run `rk agent setup`"
	case errors.Is(p.err, errNotRegularFile), errors.Is(p.err, errFileTooLarge):
		return "replace it with a readable regular file (or remove it) by hand, then re-run `rk agent setup`"
	case p.kind == legacyMarkerBlock:
		return "repair or remove the run-kit marker block by hand, then re-run `rk agent setup`"
	case p.kind == legacyPluginFile:
		return "make the plugin file readable (or remove it) by hand, then re-run `rk agent setup`"
	default:
		return "fix the file's JSON, then re-run `rk agent setup`"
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

// markerSequence validates the WHOLE legacy marker sequence in lines, the way
// gig validates its own toml-block files: every begin marker must be closed by
// the next end marker, no begin may nest, no end may appear outside a block,
// and the file may hold at most one block (the old installer wrote exactly
// one; two are ambiguous). It returns the number of well-formed blocks —
// anything else is an error, so the file is never touched on a partial read of
// its markers (a complete first block must not approve a file whose second
// block is unterminated).
func markerSequence(lines []string, begin, end string) (int, error) {
	blocks := 0
	inside := false
	for i, line := range lines {
		switch strings.TrimSpace(line) {
		case begin:
			if inside {
				return 0, fmt.Errorf("marker %q begins again before its end marker %q (line %d) — the block is malformed", begin, end, i+1)
			}
			inside = true
		case end:
			if !inside {
				return 0, fmt.Errorf("stray end marker %q without a begin marker %q (line %d) — the block is malformed", end, begin, i+1)
			}
			inside = false
			blocks++
		}
	}
	if inside {
		return 0, fmt.Errorf("marker block %q has no end marker %q — the block is malformed", begin, end)
	}
	if blocks > 1 {
		return 0, fmt.Errorf("the file holds %d marker blocks %q — at most one is unambiguous", blocks, begin)
	}
	return blocks, nil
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
		// The entire marker sequence must be well-formed: a malformed sequence
		// (unterminated, nested, stray or duplicated markers) is a problem, not
		// a silent miss, and the file's bytes are not touched.
		blocks, err := markerSequence(strings.Split(content, "\n"), kimiHooksBlockBegin, kimiHooksBlockEnd)
		if err != nil || blocks == 0 {
			return legacyInspection{}, err
		}
		next, err := removeMarkerBlock(content, kimiHooksBlockBegin, kimiHooksBlockEnd)
		if err != nil {
			return legacyInspection{}, err
		}
		return legacyInspection{count: blocks, next: []byte(next)}, nil
	case legacyJSONHooks:
		settings, err := readSettings(t.settingsPath)
		if err != nil {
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
	return fsatomic.WriteFile(target, data, info.Mode().Perm())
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

// historicalHandler reports whether h is exactly a handler an old installer
// wrote: an object holding only the allowed keys, type "command", and a
// command that is a complete historical wrapper (rkHookGeneration — never a
// substring or marker match).
func historicalHandler(h any, allowed ...string) bool {
	handler, ok := h.(map[string]any)
	if !ok {
		return false
	}
	for key := range handler {
		if !slices.Contains(allowed, key) {
			return false
		}
	}
	if handler["type"] != "command" {
		return false
	}
	cmd, ok := handler["command"].(string)
	return ok && rkHookGeneration(cmd) != 0
}

// handlerTable walks an {event: [handler, …]} object — the shape both the
// Copilot hook file and agy's named hook use — and counts the historical
// handlers and the others. A value that is not that shape is
// errLegacyUnrecognized.
func handlerTable(v any, allowed ...string) (owned, other int, err error) {
	events, ok := v.(map[string]any)
	if !ok {
		return 0, 0, errLegacyUnrecognized
	}
	for _, raw := range events {
		handlers, ok := raw.([]any)
		if !ok {
			return 0, 0, errLegacyUnrecognized
		}
		for _, h := range handlers {
			if historicalHandler(h, allowed...) {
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
// [handler, …]}} with handlers of type, command and an optional matcher. A
// file that does not parse is errLegacyMalformedJSON; any other shape or key
// is errLegacyUnrecognized; a valid file mixing old wrappers with other
// handlers is errLegacyMixedFile. An empty file, or a valid file holding none
// of the old wrappers, is simply not ours and no problem.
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
	owned, other, err := handlerTable(top["hooks"], "type", "command", "matcher")
	if err != nil {
		return false, err
	}
	if owned == 0 {
		return false, nil
	}
	for key, value := range top {
		switch {
		case key == "hooks":
		case key == "version" && value == float64(1):
		default:
			return false, errLegacyUnrecognized
		}
	}
	if other > 0 {
		return false, errLegacyMixedFile
	}
	return true, nil
}

// namedHookOwnership checks the value under agy's "run-kit" key: the old
// installer wrote exactly {event: [handler, …]} with handlers of type, command
// and timeout. The key is only removed when every handler is the old xk's.
func namedHookOwnership(value any) error {
	owned, other, err := handlerTable(value, "type", "command", "timeout")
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
