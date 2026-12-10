package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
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

// legacyProblemAdvice names the repair for the problem's error class, never
// for the file's format alone — an unreadable file gets access advice, not
// advice to edit content nobody could read. Every branch ends with the retry:
// a hand repair alone does not hand the file to gig.
func legacyProblemAdvice(p legacyProblem) string {
	switch {
	case errors.Is(p.err, errLegacySymlinkedFile):
		return "it is a symlink — remove the run-kit file (or its link) by hand, then re-run `rk agent setup`"
	case errors.Is(p.err, errLegacyChanged):
		return "remove the run-kit entries by hand (they no longer match what the old installer wrote), then re-run `rk agent setup`"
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

// --- the cleanup's two rules --------------------------------------------------
//
// 1. Exact regeneration. A unit — one nested hook group, agy's named key, the
//    Copilot file, the Kimi block, the OpenCode plugin — is the old xk's only
//    when it is exactly what an old installer generates for the paths,
//    provider and state parsed from it. And every old wrapper in a file must
//    sit inside such a unit: a wrapper anywhere else (an entry someone edited,
//    moved or copied) makes the whole file a named problem, left
//    byte-identical. The rest of a config file is not judged here — gig
//    refuses what it cannot parse.
// 2. One safe writer. Every change goes through writeLegacyFile (an atomic
//    replace of the real file behind any symlink, mode kept) or
//    deleteLegacyFile (a plain regular file only, parent never pruned) — the
//    same rules gig's installers follow for other tools' config.

// legacyInspection is what one read of a legacy target found: how many of the
// old xk's units it holds and what removing them means — deleting the whole
// file, or the file's content once the units are gone. Counting (preview,
// doctor) and removal share it, so both judge the same bytes the same way.
type legacyInspection struct {
	count  int
	remove bool
	next   []byte
}

// inspectLegacyTarget reads one legacy target once and applies the exact
// regeneration rule for its format.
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
		next, found, err := removeExactKimiBlock(content)
		if err != nil || !found {
			return legacyInspection{}, err
		}
		return legacyInspection{count: 1, next: []byte(next)}, nil
	case legacyJSONHooks:
		settings, err := readSettings(t.settingsPath)
		if err != nil {
			return legacyInspection{}, err
		}
		next, n, err := removeExactNestedGroups(settings)
		if err != nil || n == 0 {
			return legacyInspection{}, err
		}
		data, err := marshalSettings(next)
		return legacyInspection{count: n, next: data}, err
	case legacyNamedJSON:
		settings, err := readSettings(t.settingsPath)
		if err != nil {
			return legacyInspection{}, err
		}
		next, found, err := removeExactAgyKey(settings)
		if err != nil || !found {
			return legacyInspection{}, err
		}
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

// legacyInlineState reports the state an exact gen-1 inline wrapper writes.
func legacyInlineState(cmd string) (string, bool) {
	const guard = `sh -c '[ -n "$TMUX_PANE" ] || exit 0; `
	body, wrapped := strings.CutPrefix(cmd, guard)
	if !wrapped {
		return "", false
	}
	// Match each historical wrapper including its state payload and closing
	// quote. A command before or after the tmux write makes it user-authored.
	for _, state := range []string{agentStateActive, agentStateWaiting, agentStateIdle} {
		set := `tmux set-option -pt "$TMUX_PANE" ` + rkHookMarker + ` "` + state + `:$(date +%s)`
		end := `" 2>/dev/null || true'`
		switch body {
		case set + end, set + ":$PPID" + end, legacyPIDWalk + set + "${p:+:$p}" + end:
			return state, true
		}
	}
	return "", false
}

// legacyOwnedHook reports an exact gen-1 inline wrapper.
func legacyOwnedHook(cmd string) bool {
	_, ok := legacyInlineState(cmd)
	return ok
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

// --- exact regeneration --------------------------------------------------------

// errLegacyChanged marks a legacy file holding an old wrapper outside any unit
// an old installer would generate — an entry someone edited, moved or copied.
// It is never removed automatically.
var errLegacyChanged = errors.New("an old run-kit hook entry was changed, moved or copied")

// errLegacyMalformedJSON marks a legacy JSON hooks file that does not parse:
// whether it holds an older xk's entries cannot be decided, so the CLI is kept
// out of gig's write and the file is surfaced untouched.
var errLegacyMalformedJSON = errors.New("the hooks file is not valid JSON")

// historicalRow is one hook an old installer registered: the native event, its
// matcher ("" for none) and the state token the wrapper passes.
type historicalRow struct {
	event, matcher, state string
}

// historicalRows is the union of every hook table any release wrote, per
// provider, in each table's order (the Copilot and Kimi orders are the files'
// byte order). Rows were only ever added; none changed meaning.
var historicalRows = map[string][]historicalRow{
	"claude": {
		{"UserPromptSubmit", "", agentStateActive},
		{"PreToolUse", "", agentStateActive},
		{"Notification", "permission_prompt|elicitation_dialog|agent_needs_input", agentStateWaiting},
		{"Notification", "idle_prompt", agentStateIdle},
		{"Stop", "", agentStateIdle},
		{"SessionStart", "", agentHookStampToken},
	},
	"codex": {
		{"UserPromptSubmit", "", agentStateActive},
		{"PreToolUse", "", agentStateActive},
		{"PermissionRequest", "", agentStateWaiting},
		{"PostToolUse", "", agentStateActive},
		{"Interrupt", "", agentStateIdle},
		{"Stop", "", agentStateIdle},
		{"SessionEnd", "", agentStateIdle},
		{"SessionStart", "", agentHookStampToken},
	},
	"gemini": {
		{"BeforeAgent", "", agentStateActive},
		{"BeforeTool", "", agentStateActive},
		{"Notification", "ToolPermission", agentStateWaiting},
		{"AfterAgent", "", agentStateIdle},
		{"SessionEnd", "", agentStateIdle},
		{"SessionStart", "", agentHookStampToken},
	},
	"copilot": {
		{"sessionStart", "", agentHookStampToken},
		{"userPromptSubmitted", "", agentStateActive},
		{"preToolUse", "", agentStateActive},
		{"permissionRequest", "", agentStateWaiting},
		{"notification", "permission_prompt|elicitation_dialog", agentStateWaiting},
		{"notification", "agent_idle", agentStateIdle},
		{"agentStop", "", agentStateIdle},
	},
	"kimi": {
		{"SessionStart", "", agentHookStampToken},
		{"TurnStarted", "", agentStateActive},
		{"PreToolUse", "", agentStateActive},
		{"PermissionRequest", "", agentStateWaiting},
		{"Stop", "", agentStateIdle},
	},
}

// wrapperFacts is what a historical wrapper encodes: the provider and state it
// reports and the binary paths it execs (launcher empty for a single path).
type wrapperFacts struct {
	provider, state, launcher, stable string
}

// parseWrapper reads a complete historical wrapper's facts; ok is false for
// anything rkHookGeneration does not recognize exactly.
func parseWrapper(cmd string) (wrapperFacts, bool) {
	if state, ok := legacyInlineState(cmd); ok {
		return wrapperFacts{provider: "claude", state: state}, true
	}
	if delegatedHookGeneration(cmd) == 0 {
		return wrapperFacts{}, false
	}
	calls := hookInvocation.FindAllStringSubmatch(cmd, 3)
	f := wrapperFacts{provider: calls[0][3], state: calls[0][4], stable: calls[len(calls)-1][1]}
	if len(calls) == 2 {
		f.launcher = calls[0][1]
	}
	return f, true
}

// countWrappers counts the complete historical wrappers anywhere in a decoded
// JSON value — every string, at any depth.
func countWrappers(v any) int {
	switch x := v.(type) {
	case string:
		if rkHookGeneration(x) != 0 {
			return 1
		}
	case map[string]any:
		n := 0
		for _, e := range x {
			n += countWrappers(e)
		}
		return n
	case []any:
		n := 0
		for _, e := range x {
			n += countWrappers(e)
		}
		return n
	}
	return 0
}

// firstWrapper finds the first complete historical wrapper for provider in a
// decoded JSON value, depth first in key order.
func firstWrapper(v any, provider string) (wrapperFacts, bool) {
	switch x := v.(type) {
	case string:
		if f, ok := parseWrapper(x); ok && f.provider == provider {
			return f, true
		}
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if f, ok := firstWrapper(x[k], provider); ok {
				return f, true
			}
		}
	case []any:
		for _, e := range x {
			if f, ok := firstWrapper(e, provider); ok {
				return f, true
			}
		}
	}
	return wrapperFacts{}, false
}

// sameJSON compares two JSON values by their canonical encoding (sorted keys;
// a json.Number and the int it spells encode alike).
func sameJSON(a, b any) bool {
	x, errA := json.Marshal(a)
	y, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(x, y)
}

// legacyNestedGroup is the group the old installer merged for one row: one
// command handler, plus the row's matcher when it has one.
func legacyNestedGroup(row historicalRow, cmd string) map[string]any {
	group := map[string]any{"hooks": []any{map[string]any{"type": "command", "command": cmd}}}
	if row.matcher != "" {
		group["matcher"] = row.matcher
	}
	return group
}

// nestedProviders are the CLIs whose old installer merged groups into a nested
// settings document. A group is judged by its own wrapper's provider, not by
// which CLI's path reached the file: a symlinked or hard-linked settings file
// legitimately holds another nested CLI's groups.
var nestedProviders = map[string]bool{"claude": true, "codex": true, "gemini": true}

// exactNestedGroup reports whether g, under event, is exactly a group an old
// installer wrote: its one handler's command is a historical wrapper for a
// nested CLI, and the group equals the regenerated group of that CLI's
// historical row with this event and the wrapper's state.
func exactNestedGroup(event string, g any) bool {
	group, ok := g.(map[string]any)
	if !ok {
		return false
	}
	handlers, ok := group["hooks"].([]any)
	if !ok || len(handlers) != 1 {
		return false
	}
	cmd, _ := asMap(handlers[0])["command"].(string)
	f, ok := parseWrapper(cmd)
	if !ok || !nestedProviders[f.provider] {
		return false
	}
	for _, row := range historicalRows[f.provider] {
		if row.event == event && row.state == f.state && sameJSON(group, legacyNestedGroup(row, cmd)) {
			return true
		}
	}
	return false
}

// removeExactNestedGroups removes every exact old group from a
// claude/codex/gemini settings document, dropping an event (and the hooks
// object) left empty. Every old wrapper in the document must be inside an
// exact group, or the document is errLegacyChanged and untouched.
func removeExactNestedGroups(settings map[string]any) (map[string]any, int, error) {
	total := countWrappers(settings)
	if total == 0 {
		return nil, 0, nil
	}
	next := cloneJSONMap(settings)
	events, _ := next["hooks"].(map[string]any)
	removed := 0
	for event, v := range events {
		groups, ok := v.([]any)
		if !ok {
			continue
		}
		kept := make([]any, 0, len(groups))
		for _, g := range groups {
			if exactNestedGroup(event, g) {
				removed++
			} else {
				kept = append(kept, g)
			}
		}
		switch {
		case len(kept) == len(groups):
			// Nothing of ours here; an event array the person left empty stays.
		case len(kept) == 0:
			delete(events, event)
		default:
			events[event] = kept
		}
	}
	if removed != total {
		return nil, 0, errLegacyChanged
	}
	if len(events) == 0 {
		delete(next, "hooks")
	}
	return next, removed, nil
}

// removeExactAgyKey removes agy's "run-kit" key when its value is exactly the
// old installer's and it holds every old wrapper in the document.
func removeExactAgyKey(settings map[string]any) (map[string]any, bool, error) {
	total := countWrappers(settings)
	value, ok := settings[rkNamedHookKey]
	if !ok {
		if total > 0 {
			return nil, false, errLegacyChanged
		}
		return nil, false, nil
	}
	f, found := firstWrapper(value, "agy")
	if !found || !sameJSON(value, legacyAgyEntry(f.launcher, f.stable)) || countWrappers(value) != total {
		return nil, false, errLegacyChanged
	}
	next := cloneJSONMap(settings)
	delete(next, rkNamedHookKey)
	return next, true, nil
}

// legacyAgyEntry is the value the old agy installer wrote under "run-kit".
func legacyAgyEntry(launcherPath, rkPath string) map[string]any {
	handler := func(state string) map[string]any {
		return map[string]any{
			"type":    "command",
			"command": legacyAgentStateHookCommandJSON(launcherPath, rkPath, state, "agy"),
			"timeout": 30,
		}
	}
	return map[string]any{
		"PreInvocation": []any{handler(agentStateActive)},
		"Stop":          []any{handler(agentStateIdle)},
	}
}

// markerFileOwnership reports whether a whole marker file is byte-for-byte the
// old installer's, and names a file that holds its wrapper otherwise.
func markerFileOwnership(kind legacyInstaller, content string) (bool, error) {
	//exhaustive:enforce
	switch kind {
	case legacyHookFile:
		return copilotFileOwnership(content)
	case legacyPluginFile:
		return opencodePluginOwnership(content)
	case legacyJSONHooks, legacyNamedJSON, legacyMarkerBlock:
		// Not whole-file formats: their units are judged inside the file.
	}
	return false, nil
}

// copilotFileOwnership: the file is the old xk's only when it equals the file
// the old installer generates for the paths its first wrapper names. A file
// that does not parse is errLegacyMalformedJSON; any other file holding an old
// wrapper is errLegacyChanged; a file without one is not ours.
func copilotFileOwnership(content string) (bool, error) {
	if strings.TrimSpace(content) == "" {
		return false, nil
	}
	var doc any
	if err := json.Unmarshal([]byte(content), &doc); err != nil {
		return false, fmt.Errorf("%w: %v", errLegacyMalformedJSON, err)
	}
	if countWrappers(doc) == 0 {
		return false, nil
	}
	if f, ok := firstWrapper(doc, "copilot"); ok && content == legacyCopilotFile(f.launcher, f.stable) {
		return true, nil
	}
	return false, errLegacyChanged
}

// legacyCopilotFile is the hooks file the old Copilot installer wrote.
func legacyCopilotFile(launcherPath, rkPath string) string {
	hooks := map[string]any{}
	for _, row := range historicalRows["copilot"] {
		entry := map[string]any{
			"type":    "command",
			"command": legacyAgentStateHookCommand(launcherPath, rkPath, row.state, "copilot"),
		}
		if row.matcher != "" {
			entry["matcher"] = row.matcher
		}
		hooks[row.event] = append(asSlice(hooks[row.event]), entry)
	}
	data, err := json.MarshalIndent(map[string]any{"version": 1, "hooks": hooks}, "", "  ")
	if err != nil {
		return ""
	}
	return string(append(data, '\n'))
}

var (
	opencodeRK         = regexp.MustCompile(`(?m)^const RK = "([^"]*)";$`)
	opencodeRKFallback = regexp.MustCompile(`(?m)^const RK_FALLBACK = "([^"]*)";$`)
)

// opencodePluginOwnership: the plugin is the old xk's only when it equals one
// of the two plugin versions the old installer generated, regenerated for the
// paths it names. A plugin carrying the old header or an `agent hook` call
// otherwise is errLegacyChanged; anything else is not ours.
func opencodePluginOwnership(content string) (bool, error) {
	if rk := opencodeRK.FindStringSubmatch(content); rk != nil {
		want := legacyOpencodePluginSinglePath(rk[1])
		if fb := opencodeRKFallback.FindStringSubmatch(content); fb != nil {
			want = legacyOpencodePlugin(rk[1], fb[1])
		}
		if content == want {
			return true, nil
		}
	}
	if strings.Contains(content, skillManagedByMarker) || strings.Contains(content, `"agent", "hook", "--agent", "opencode"`) {
		return false, errLegacyChanged
	}
	return false, nil
}

// removeExactKimiBlock removes the old run-kit block from a Kimi config when
// it is exactly the block the old installer generated for the paths it names.
// The file must hold exactly one begin and one end marker, in order; any other
// marker arrangement is errLegacyMarkerBlock, and a block that differs from
// the regenerated one is errLegacyChanged — either way the file is untouched.
func removeExactKimiBlock(content string) (string, bool, error) {
	lines := strings.Split(content, "\n")
	var begins, ends []int
	for i, line := range lines {
		switch strings.TrimSpace(line) {
		case kimiHooksBlockBegin:
			begins = append(begins, i)
		case kimiHooksBlockEnd:
			ends = append(ends, i)
		}
	}
	if len(begins) == 0 && len(ends) == 0 {
		return "", false, nil
	}
	switch {
	case len(begins) > len(ends):
		return "", false, fmt.Errorf("%w: a block has no end marker", errLegacyMarkerBlock)
	case len(ends) > len(begins):
		return "", false, fmt.Errorf("%w: a stray end marker without a begin marker", errLegacyMarkerBlock)
	case len(begins) > 1:
		return "", false, fmt.Errorf("%w: the file holds more than one block", errLegacyMarkerBlock)
	case ends[0] < begins[0]:
		return "", false, fmt.Errorf("%w: the end marker comes before the begin marker", errLegacyMarkerBlock)
	}
	block := strings.Join(lines[begins[0]:ends[0]+1], "\n") + "\n"
	f, ok := kimiBlockWrapper(lines[begins[0]:ends[0]])
	if !ok || block != legacyKimiBlock(f.launcher, f.stable) {
		return "", false, errLegacyChanged
	}
	kept := append(append(make([]string, 0, len(lines)), lines[:begins[0]]...), lines[ends[0]+1:]...)
	return strings.Join(kept, "\n"), true, nil
}

// kimiBlockWrapper reads the wrapper from the block's first command line.
func kimiBlockWrapper(lines []string) (wrapperFacts, bool) {
	for _, line := range lines {
		value, ok := strings.CutPrefix(line, "command = ")
		if !ok {
			continue
		}
		cmd, ok := tomlBasicUnquote(value)
		if !ok {
			return wrapperFacts{}, false
		}
		f, ok := parseWrapper(cmd)
		return f, ok && f.provider == "kimi"
	}
	return wrapperFacts{}, false
}

// legacyKimiBlock is the marker block the old Kimi installer wrote.
func legacyKimiBlock(launcherPath, rkPath string) string {
	var b strings.Builder
	b.WriteString(kimiHooksBlockBegin + "\n")
	for _, row := range historicalRows["kimi"] {
		b.WriteString("[[hooks]]\n")
		fmt.Fprintf(&b, "event = %s\n", tomlBasicString(row.event))
		if row.matcher != "" {
			fmt.Fprintf(&b, "matcher = %s\n", tomlBasicString(row.matcher))
		}
		fmt.Fprintf(&b, "command = %s\n", tomlBasicString(legacyAgentStateHookCommand(launcherPath, rkPath, row.state, "kimi")))
		b.WriteString("\n")
	}
	b.WriteString(kimiHooksBlockEnd + "\n")
	return b.String()
}

// tomlBasicString quotes s the way the old Kimi installer did.
func tomlBasicString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}

// tomlBasicUnquote reverses tomlBasicString exactly; any other escape or shape
// is not a value the old installer wrote.
func tomlBasicUnquote(s string) (string, bool) {
	inner, ok := strings.CutPrefix(s, `"`)
	if !ok {
		return "", false
	}
	inner, ok = strings.CutSuffix(inner, `"`)
	if !ok {
		return "", false
	}
	var b strings.Builder
	for i := 0; i < len(inner); i++ {
		switch c := inner[i]; {
		case c == '\\' && i+1 < len(inner) && (inner[i+1] == '\\' || inner[i+1] == '"'):
			b.WriteByte(inner[i+1])
			i++
		case c == '\\' || c == '"':
			return "", false
		default:
			b.WriteByte(c)
		}
	}
	return b.String(), true
}

// legacyOpencodePlugin is the two-path OpenCode plugin the old installer wrote
// (every release from the launcher's introduction on).
func legacyOpencodePlugin(launcherPath, rkPath string) string {
	if launcherPath == "" {
		// No rk-owned launcher to exec (see runAgentSetup): both rungs carry the
		// stable path so the plugin's fallback chain stays well-formed.
		launcherPath = rkPath
	}
	return `// ` + skillManagedByMarker + ` — installed by ` + "`rk agent setup`" + `; do not edit
// (re-running setup replaces this file in place; --uninstall removes it).
//
// Reports OpenCode ROOT-session lifecycle events to run-kit through the stable
// ` + "`rk agent hook`" + ` interface (the same binary entry point the other harnesses'
// installed wrappers call). Child/subagent sessions (Session.parentID set) and
// unresolvable session ids are ignored, so a subagent can never replace the
// pane's root identity or complete its turn. Never fails the agent: no-ops
// outside tmux and swallows every error.
//
// Two binary paths, each covering the other's upgrade hole: RK is the rk-owned
// launcher symlink (live through Homebrew's unlink→install→link window),
// RK_FALLBACK is the brew-prefix stable symlink (live again after link).
const RK = "` + launcherPath + `";
const RK_FALLBACK = "` + rkPath + `";

const EVENT_TOKEN = {
  "session.created": "stamp",
  "session.idle": "idle",
  "permission.updated": "waiting",
};

// rootCache memoizes sessionID → isRoot for the life of the opencode process:
// one parentage lookup per session, not per event.
const rootCache = new Map();

async function isRootSession(client, id) {
  if (!id || !client || !client.session || typeof client.session.get !== "function") return false;
  if (rootCache.has(id)) return rootCache.get(id);
  let root = false;
  try {
    const res = await client.session.get({ path: { id } });
    root = !!(res && res.data && !res.data.parentID);
  } catch {
    root = false; // unresolvable session: fail closed (never stamp a maybe-child)
  }
  rootCache.set(id, root);
  return root;
}

function sessionIDOf(event) {
  const p = event.properties || {};
  return p.sessionID || (p.info && p.info.id) || "";
}

// report invokes the stable rk hook interface with the payload on stdin,
// via node:child_process (Bun-compatible; also runs under plain node, which is
// how the isolated test drives this file). Never throws. The launcher is tried
// first; ONLY a spawn-level exec failure (ENOENT — the binary missing
// mid-upgrade) falls back to the stable path, never a non-zero exit from a
// binary that ran.
async function report(token, id) {
  try {
    const { spawn } = await import("node:child_process");
    const run = (bin) => new Promise((resolve) => {
      let settled = false;
      const done = (spawned) => { if (!settled) { settled = true; resolve(spawned); } };
      const child = spawn(bin, ["agent", "hook", "--agent", "opencode", token], { stdio: ["pipe", "ignore", "ignore"] });
      child.on("error", () => done(false));
      child.on("close", () => done(true));
      child.stdin.on("error", () => {});
      child.stdin.end(JSON.stringify({ session_id: id }));
    });
    if (!(await run(RK))) {
      await run(RK_FALLBACK);
    }
  } catch {
    // never-fail: a hook error must never break the agent
  }
}

export const runKit = async ({ client }) => ({
  event: async ({ event }) => {
    try {
      if (!process.env.TMUX_PANE) return;
      let token = EVENT_TOKEN[event.type];
      const status = event.properties && event.properties.status;
      if (event.type === "session.status" && status && status.type === "busy") {
        token = "active";
      }
      if (!token) return;
      const id = sessionIDOf(event);
      if (!(await isRootSession(client, id))) return;
      await report(token, id);
    } catch {
      // never-fail
    }
  },
});
`
}

// legacyOpencodePluginSinglePath is the first OpenCode plugin release, before
// the launcher.
func legacyOpencodePluginSinglePath(rkPath string) string {
	return `// ` + skillManagedByMarker + ` — installed by ` + "`rk agent setup`" + `; do not edit
// (re-running setup replaces this file in place; --uninstall removes it).
//
// Reports OpenCode ROOT-session lifecycle events to run-kit through the stable
// ` + "`rk agent hook`" + ` interface (the same binary entry point the other harnesses'
// installed wrappers call). Child/subagent sessions (Session.parentID set) and
// unresolvable session ids are ignored, so a subagent can never replace the
// pane's root identity or complete its turn. Never fails the agent: no-ops
// outside tmux and swallows every error.
const RK = "` + rkPath + `";

const EVENT_TOKEN = {
  "session.created": "stamp",
  "session.idle": "idle",
  "permission.updated": "waiting",
};

// rootCache memoizes sessionID → isRoot for the life of the opencode process:
// one parentage lookup per session, not per event.
const rootCache = new Map();

async function isRootSession(client, id) {
  if (!id || !client || !client.session || typeof client.session.get !== "function") return false;
  if (rootCache.has(id)) return rootCache.get(id);
  let root = false;
  try {
    const res = await client.session.get({ path: { id } });
    root = !!(res && res.data && !res.data.parentID);
  } catch {
    root = false; // unresolvable session: fail closed (never stamp a maybe-child)
  }
  rootCache.set(id, root);
  return root;
}

function sessionIDOf(event) {
  const p = event.properties || {};
  return p.sessionID || (p.info && p.info.id) || "";
}

// report invokes the stable rk hook interface with the payload on stdin,
// via node:child_process (Bun-compatible; also runs under plain node, which is
// how the isolated test drives this file). Never throws.
async function report(token, id) {
  try {
    const { spawn } = await import("node:child_process");
    await new Promise((resolve) => {
      const child = spawn(RK, ["agent", "hook", "--agent", "opencode", token], { stdio: ["pipe", "ignore", "ignore"] });
      child.on("error", () => resolve());
      child.on("close", () => resolve());
      child.stdin.on("error", () => {});
      child.stdin.end(JSON.stringify({ session_id: id }));
    });
  } catch {
    // never-fail: a hook error must never break the agent
  }
}

export const runKit = async ({ client }) => ({
  event: async ({ event }) => {
    try {
      if (!process.env.TMUX_PANE) return;
      let token = EVENT_TOKEN[event.type];
      const status = event.properties && event.properties.status;
      if (event.type === "session.status" && status && status.type === "busy") {
        token = "active";
      }
      if (!token) return;
      const id = sessionIDOf(event);
      if (!(await isRootSession(client, id))) return;
      await report(token, id);
    } catch {
      // never-fail
    }
  },
});
`
}
