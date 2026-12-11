package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unicode/utf8"

	"rk/internal/fsatomic"
	"rk/internal/tmux"
)

// agent_setup_legacy.go — finding and removing the hook entries an older xk
// installed itself, under the run-kit mark, before hooks moved to gig. gig
// shipped no --adopt flag (its Constitution IV keeps gig caller-neutral), so
// hexokit removes its own old entries: `xk agent teardown` (and `xk agent
// setup --uninstall`) remove them after a preview and consent; `xk agent
// setup` never edits them — it reports them and points at teardown, and
// doctor does the same. This file is deleted one release after 261207-nwno.
//
// Old entries are found by what the old installers wrote (legacyHookCommand
// and the run-kit file names, Kimi markers and agy key) — a pattern, shown in
// the preview before anything is removed. Every change goes through one safe
// writer: writeLegacyFile (an atomic replace of the real file behind any
// symlink, mode kept) or deleteLegacyFile (a plain regular file only, parent
// never pruned).

const (
	// rkHookMarker names the option the gen-1 inline hook wrote.
	rkHookMarker = tmux.LegacyAgentStateOption
	// rkNamedHookKey is the top-level key the old agy installer owned.
	rkNamedHookKey = "run-kit"
	// kimiHooksBlockBegin/End delimit the old kimi TOML block.
	kimiHooksBlockBegin = "# >>> rk agent hooks >>>"
	kimiHooksBlockEnd   = "# <<< rk agent hooks <<<"
	// skillManagedByMarker is the marker the old opencode plugin's first line
	// carried.
	skillManagedByMarker = "managed-by: rk agent-setup"
	// gigEventsMark ends every command gig installs; such a command is gig's,
	// never an old entry.
	gigEventsMark = "gig-events:"
)

// legacyInlineCommands is every inline hook a release wrote, exactly: three
// forms (plain, with the parent pid, with the ancestor walk to the Claude
// process) for each of the three states. Only an exact command is claimed —
// a person's hook that adds, reorders or quotes any part of it is theirs.
var legacyInlineCommands = func() map[string]bool {
	const (
		guard = `sh -c '[ -n "$TMUX_PANE" ] || exit 0; `
		walk  = `p=$PPID; i=0; while [ $i -lt 3 ] && [ -n "$p" ] && [ "$(ps -o comm= -p "$p" 2>/dev/null)" != "claude" ]; do p=$(ps -o ppid= -p "$p" 2>/dev/null | tr -d " "); i=$((i+1)); done; [ "$(ps -o comm= -p "$p" 2>/dev/null)" = "claude" ] || p=""; `
		end   = `" 2>/dev/null || true'`
	)
	set := map[string]bool{}
	for _, state := range []string{"active", "waiting", "idle"} {
		write := `tmux set-option -pt "$TMUX_PANE" ` + rkHookMarker + ` "` + state + `:$(date +%s)`
		set[guard+write+end] = true
		set[guard+write+":$PPID"+end] = true
		set[guard+walk+write+"${p:+:$p}"+end] = true
	}
	return set
}()

// legacyInlineWrite reports one of the released inline hooks, which wrote the
// retired option themselves.
func legacyInlineWrite(cmd string) bool {
	return legacyInlineCommands[cmd]
}

// legacyHookCommand reports a hook command an older xk installed: it calls the
// xk hook invocation (`agent hook --agent`, or the older `agent-hook
// --agent`), or it is the oldest inline form that wrote the retired
// @rk_agent_state option itself — and it is not one gig installed.
func legacyHookCommand(cmd string) bool {
	if strings.Contains(cmd, gigEventsMark) {
		return false
	}
	return strings.Contains(cmd, " agent hook --agent ") ||
		strings.Contains(cmd, " agent-hook --agent ") ||
		legacyInlineWrite(cmd)
}

// legacyInstaller is how an older xk wrote a CLI's hooks.
type legacyInstaller int

const (
	legacyJSONHooks legacyInstaller = iota
	legacyNamedJSON
	// legacyHookFile is a whole JSON hooks file (copilot's hooks/run-kit.json).
	legacyHookFile
	// legacyPluginFile is a whole JS plugin (opencode's plugins/run-kit.js).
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

// path is the file a target names.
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

// legacyRemoval is one target with old entries to remove.
type legacyRemoval struct {
	target legacyTarget
	count  int
}

// legacyProblem is a legacy target whose old entries cannot be removed
// automatically. Its bytes are never touched; the path and the reason are
// surfaced instead.
type legacyProblem struct {
	path string
	err  error
	kind legacyInstaller
}

var (
	// errLegacyMarkerBlock marks a Kimi config whose old run-kit marker block
	// cannot be located unambiguously.
	errLegacyMarkerBlock = errors.New("the run-kit marker block is malformed")
	// errLegacyMalformedJSON marks a legacy JSON hooks file that does not parse.
	errLegacyMalformedJSON = errors.New("the hooks file is not valid JSON")
	// errLegacyDuplicateKeys marks a JSON document with a repeated member name:
	// rewriting it would silently drop one, so it is left for the person.
	errLegacyDuplicateKeys = errors.New("the file repeats a JSON member name, so it cannot be rewritten safely")
	// errLegacySymlinkedFile marks a whole legacy file that is itself a symlink.
	errLegacySymlinkedFile = errors.New("the file is a symlink")
	// errLegacyHardLinked marks a file with more than one name: replacing or
	// removing one name would leave the old entries under the others.
	errLegacyHardLinked = errors.New("the file has more than one hard link")
	// errLegacyNotUTF8 marks a JSON file holding bytes that are not UTF-8: a
	// rewrite would replace them with U+FFFD.
	errLegacyNotUTF8 = errors.New("the file is not valid UTF-8, so it cannot be rewritten safely")
	// errLegacyByHand marks old entries in a place the cleanup does not edit: an
	// edited OpenCode plugin, or a Kimi old command that whole-table removal
	// cannot take cleanly (outside a [[hooks]] table's command, in a table whose
	// keys run past a marker line, followed by its own sub-table, or beside a
	// second command key).
	errLegacyByHand = errors.New("old run-kit hook entries sit where they cannot be removed automatically")
)

// invokedName is the name the person ran hexokit by when it is one of its
// installed names, else hexokit (a test binary, a renamed copy), so suggested
// commands read as the person types them.
func invokedName() string {
	switch name := filepath.Base(os.Args[0]); name {
	case "hexokit", "rk", "xk":
		return name
	}
	return "hexokit"
}

// teardownCommand is the teardown command line repair advice suggests.
func teardownCommand() string { return invokedName() + " agent teardown" }

// legacyProblemAdvice names the repair for the problem's error class. Every
// branch ends with the retry: a hand repair alone does not hand the file to
// gig.
func legacyProblemAdvice(p legacyProblem) string {
	var fix string
	switch {
	case errors.Is(p.err, errLegacySymlinkedFile):
		fix = "it is a symlink — remove the run-kit file (or its link) by hand"
	case errors.Is(p.err, errLegacyHardLinked):
		fix = "it has several hard links — remove the run-kit entries by hand"
	case errors.Is(p.err, errLegacyByHand):
		fix = "remove the run-kit entries by hand"
	case errors.Is(p.err, errNotRegularFile), errors.Is(p.err, errFileTooLarge):
		fix = "replace it with a readable regular file (or remove it) by hand"
	case errors.Is(p.err, errLegacyMalformedJSON), errors.Is(p.err, errLegacyDuplicateKeys), errors.Is(p.err, errLegacyNotUTF8):
		fix = "fix the file's JSON (or remove the run-kit entries by hand)"
	case errors.Is(p.err, errLegacyTOML):
		fix = "fix the file's TOML (or remove the run-kit entries by hand)"
	case errors.Is(p.err, errLegacyMarkerBlock):
		fix = "repair or remove the run-kit marker block by hand"
	default:
		fix = "make the file readable (or remove it) by hand"
	}
	return fix + ", then re-run `" + teardownCommand() + "`"
}

// scanLegacy walks the legacy targets, from file reads only, splitting them
// into removals and problems. A real file reached by several targets (a
// symlinked or hard-linked settings file) is inspected once.
func scanLegacy(home string) ([]legacyRemoval, []legacyProblem) {
	var removals []legacyRemoval
	var problems []legacyProblem
	var seen []fileIdentity
	for _, t := range legacyTargets(home) {
		id := identifyFile(t.path())
		if containsIdentity(seen, id) {
			continue
		}
		seen = append(seen, id)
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

// legacyFinding is one legacy file, for doctor: either old entries to remove
// or a problem that stopped the scan (count 0, problem set), with the repair
// advice decided at scan time.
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
	for _, r := range removals {
		out = append(out, legacyFinding{provider: r.target.provider, path: r.target.path(), count: r.count})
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
	for _, r := range plan {
		changed, err := removeLegacyTarget(r.target)
		if err != nil {
			errs = append(errs, fmt.Errorf("agent hooks: remove old entries from %s: %w", r.target.path(), err))
			continue
		}
		if changed {
			sink.Notef("%s: removed %d run-kit entries from %s.\n", r.target.provider, r.count, r.target.path())
		}
	}
	return errors.Join(errs...)
}

// legacyInspection is what one read of a legacy target found: how many old
// entries it holds and what removing them means — deleting the whole file, or
// the file's content once they are gone. Counting (preview, doctor) and
// removal share it, so both judge the same bytes the same way.
type legacyInspection struct {
	count  int
	remove bool
	next   []byte
}

// inspectLegacyTarget reads one legacy target once and finds its old entries.
func inspectLegacyTarget(t legacyTarget) (legacyInspection, error) {
	//exhaustive:enforce
	switch t.kind {
	case legacyJSONHooks, legacyNamedJSON:
		data, exists, err := readLegacyFile(t.settingsPath)
		if err != nil || !exists || strings.TrimSpace(data) == "" {
			return legacyInspection{}, err
		}
		doc, err := decodeJSONObject([]byte(data))
		if err != nil {
			return legacyInspection{}, fmt.Errorf("%w: %v", errLegacyMalformedJSON, err)
		}
		var n int
		if t.kind == legacyJSONHooks {
			n = stripNestedHooks(doc)
		} else if _, ok := doc[rkNamedHookKey]; ok {
			delete(doc, rkNamedHookKey)
			n = 1
		}
		if n == 0 {
			return legacyInspection{}, nil
		}
		if err := rewritable(t.settingsPath, data); err != nil {
			return legacyInspection{}, err
		}
		next, err := marshalSettings(doc)
		return legacyInspection{count: n, next: next}, err
	case legacyHookFile:
		data, exists, err := readLegacyFile(t.filePath)
		if err != nil || !exists {
			return legacyInspection{}, err
		}
		return inspectCopilotFile(t.filePath, data)
	case legacyPluginFile:
		data, exists, err := readLegacyFile(t.filePath)
		if err != nil || !exists {
			return legacyInspection{}, err
		}
		first, _, _ := strings.Cut(data, "\n")
		if strings.HasPrefix(first, "// "+skillManagedByMarker+" —") {
			if err := requirePlainFile(t.filePath); err != nil {
				return legacyInspection{}, err
			}
			return legacyInspection{count: 1, remove: true}, nil
		}
		if legacyHookCommand(data) || opencodeHookCall.MatchString(data) {
			return legacyInspection{}, errLegacyByHand
		}
		return legacyInspection{}, nil
	case legacyMarkerBlock:
		data, exists, err := readLegacyFile(t.blockPath)
		if err != nil || !exists {
			return legacyInspection{}, err
		}
		next, n, err := stripKimiLegacy(data)
		if err != nil || n == 0 {
			return legacyInspection{}, err
		}
		if err := singleLinked(t.blockPath); err != nil {
			return legacyInspection{}, err
		}
		return legacyInspection{count: n, next: []byte(next)}, nil
	}
	return legacyInspection{}, nil
}

// countLegacyEntries counts the old entries in one target.
func countLegacyEntries(t legacyTarget) (int, error) {
	in, err := inspectLegacyTarget(t)
	return in.count, err
}

// removeLegacyTarget removes the old entries from one target and reports
// whether anything changed. Callers invoke it only after consent. It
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

// stripHandlers drops the old hook handlers from a handler list, returning
// what is left and how many were dropped.
func stripHandlers(handlers []any) ([]any, int) {
	kept := make([]any, 0, len(handlers))
	n := 0
	for _, h := range handlers {
		if cmd, ok := asMap(h)["command"].(string); ok && legacyHookCommand(cmd) {
			n++
			continue
		}
		kept = append(kept, h)
	}
	return kept, n
}

// stripNestedHooks removes the old handlers from a claude/codex/gemini
// settings document ({"hooks": {event: [{matcher?, hooks: [handler]}]}}),
// dropping a group left with no handlers, then an event and the hooks object
// it emptied. Shapes it cannot walk are left as they are. It returns the
// number of handlers removed.
func stripNestedHooks(doc map[string]any) int {
	events, ok := doc["hooks"].(map[string]any)
	if !ok {
		return 0
	}
	removed := 0
	for event, v := range events {
		groups, ok := v.([]any)
		if !ok {
			continue
		}
		kept := make([]any, 0, len(groups))
		changed := false
		for _, g := range groups {
			group, ok := g.(map[string]any)
			handlers, isList := group["hooks"].([]any)
			if !ok || !isList {
				kept = append(kept, g)
				continue
			}
			left, n := stripHandlers(handlers)
			if n == 0 {
				kept = append(kept, g)
				continue
			}
			removed += n
			changed = true
			if len(left) > 0 {
				group["hooks"] = left
				kept = append(kept, group)
			}
		}
		switch {
		case !changed:
		case len(kept) == 0:
			delete(events, event)
		default:
			events[event] = kept
		}
	}
	if removed > 0 && len(events) == 0 {
		delete(doc, "hooks")
	}
	return removed
}

// inspectCopilotFile finds the old handlers in Copilot's run-kit.json
// ({"version": 1, "hooks": {event: [handler]}}). The whole file is deleted when
// nothing else would remain; otherwise only the old handlers are removed. A
// file that does not parse — whitespace-only included — is
// errLegacyMalformedJSON.
func inspectCopilotFile(path, data string) (legacyInspection, error) {
	doc, err := decodeJSONObject([]byte(data))
	if err != nil {
		return legacyInspection{}, fmt.Errorf("%w: %v", errLegacyMalformedJSON, err)
	}
	// The decoded map keeps only the last of a repeated member and replaces
	// invalid UTF-8, so the original bytes are judged before the map decides
	// anything — deletion included.
	if !utf8.ValidString(data) {
		return legacyInspection{}, errLegacyNotUTF8
	}
	if hasDuplicateKeys([]byte(data)) {
		return legacyInspection{}, errLegacyDuplicateKeys
	}
	events, _ := doc["hooks"].(map[string]any)
	removed := 0
	for event, v := range events {
		handlers, ok := v.([]any)
		if !ok {
			continue
		}
		left, n := stripHandlers(handlers)
		if n == 0 {
			continue
		}
		removed += n
		if len(left) == 0 {
			delete(events, event)
		} else {
			events[event] = left
		}
	}
	if removed == 0 {
		return legacyInspection{}, nil
	}
	onlyOurs := len(events) == 0
	for key := range doc {
		if key != "version" && key != "hooks" {
			onlyOurs = false
		}
	}
	if onlyOurs {
		if err := requirePlainFile(path); err != nil {
			return legacyInspection{}, err
		}
		return legacyInspection{count: removed, remove: true}, nil
	}
	if err := singleLinked(path); err != nil {
		return legacyInspection{}, err
	}
	next, err := marshalSettings(doc)
	return legacyInspection{count: removed, next: next}, err
}

// opencodeHookCall matches a JS plugin spawning the old invocation as an argv,
// in any quote style: "agent", "hook", "--agent" or the permanent alias
// "agent-hook", "--agent".
var opencodeHookCall = regexp.MustCompile("[\"'`](?:agent[\"'`]\\s*,\\s*[\"'`]hook|agent-hook)[\"'`]\\s*,\\s*[\"'`]--agent[\"'`]")

// tomlMarkerPrefixes start the marker comment lines of the old run-kit block
// and of gig's blocks.
var tomlMarkerPrefixes = []string{kimiHooksBlockBegin, kimiHooksBlockEnd, "# >>> gig events:", "# <<< gig events:"}

// stripKimiLegacy removes the old hexokit hooks from a Kimi config, judged by
// content: every [[hooks]] table whose command decodes to an old hook command
// (legacyHookCommand), wherever it sits, plus the run-kit marker lines. Kimi
// rewrites its own config — dropping comments and hoisting [[hooks]] — so the
// old block's markers are no boundary. Whole lines are removed and every other
// byte is kept. count is the number of tables removed; a marker block holding
// none counts one, so its markers still go. The file is refused, untouched,
// when its TOML cannot be followed (errLegacyTOML), its run-kit markers do not
// pair up (errLegacyMarkerBlock), or an old command sits where removing whole
// tables cannot take it cleanly (errLegacyByHand).
func stripKimiLegacy(content string) (string, int, error) {
	lines := strings.Split(content, "\n")
	sc, err := scanTOML(lines)
	if err != nil {
		return "", 0, err
	}
	markers, err := kimiMarkerLines(lines, sc)
	if err != nil {
		return "", 0, err
	}
	drop := make([]bool, len(lines))
	for _, i := range markers {
		drop[i] = true
	}
	tables := 0
	headers := tomlHeaders(lines, sc)
	for h, start := range headers {
		if tomlHeaderName(lines[start]) != "[[hooks]]" {
			continue
		}
		next := len(lines)
		if h+1 < len(headers) {
			next = headers[h+1]
		}
		stop, legacy, err := legacyKimiTable(lines, sc, start, next)
		if err != nil {
			return "", 0, err
		}
		if !legacy {
			continue
		}
		if next < len(lines) {
			// A sub-table of this array element would re-attach to the
			// element before it once the table is gone.
			if name := tomlHeaderName(lines[next]); strings.HasPrefix(name, "[hooks.") || strings.HasPrefix(name, "[[hooks.") {
				return "", 0, fmt.Errorf("%w: line %d: a sub-table follows an old run-kit hook", errLegacyByHand, next+1)
			}
		}
		for i := start; i <= stop; i++ {
			drop[i] = true
		}
		tables++
	}
	for _, s := range sc.strings {
		if !drop[s.line] && legacyHookCommand(s.value) {
			return "", 0, fmt.Errorf("%w: line %d: an old hook command outside a [[hooks]] table's command", errLegacyByHand, s.line+1)
		}
	}
	count := tables
	if count == 0 && len(markers) > 0 {
		count = 1
	}
	if count == 0 {
		return content, 0, nil
	}
	kept := make([]string, 0, len(lines))
	for i, line := range lines {
		if !drop[i] {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n"), count, nil
}

// kimiMarkerLines finds the run-kit marker lines, which must pair up into
// well-formed, non-nested blocks; any other arrangement is
// errLegacyMarkerBlock. A marker-shaped line inside a multiline string is the
// string's text, not a marker.
func kimiMarkerLines(lines []string, sc tomlScan) ([]int, error) {
	var out []int
	open := -1
	for i, line := range lines {
		if sc.lines[i].inString {
			continue
		}
		switch strings.TrimSpace(line) {
		case kimiHooksBlockBegin:
			if open >= 0 {
				return nil, fmt.Errorf("%w: line %d: a begin marker inside the block begun on line %d", errLegacyMarkerBlock, i+1, open+1)
			}
			open = i
		case kimiHooksBlockEnd:
			if open < 0 {
				return nil, fmt.Errorf("%w: line %d: a stray end marker without a begin marker", errLegacyMarkerBlock, i+1)
			}
			open = -1
		default:
			continue
		}
		out = append(out, i)
	}
	if open >= 0 {
		return nil, fmt.Errorf("%w: line %d: a block has no end marker", errLegacyMarkerBlock, open+1)
	}
	return out, nil
}

// tomlHeaders lists the table header lines: outside any string, array or
// inline table, starting with "[".
func tomlHeaders(lines []string, sc tomlScan) []int {
	var out []int
	for i, line := range lines {
		if !sc.lines[i].continuation() && strings.HasPrefix(strings.TrimSpace(line), "[") {
			out = append(out, i)
		}
	}
	return out
}

// tomlHeaderName is a header line without its comment and whitespace, e.g.
// "[[hooks]]".
func tomlHeaderName(line string) string {
	head, _, _ := strings.Cut(line, "#")
	return strings.Join(strings.Fields(head), "")
}

// legacyKimiTable judges the [[hooks]] table whose header is at start and
// whose TOML extent ends before next: legacy when its command decodes to an
// old hook command, whatever other keys it holds. stop is the last line to
// remove — its last key/value line, then the blank lines after it; comments
// after the last key stay. An old table whose keys run past a marker line
// (its ownership is mixed) or that repeats its command is errLegacyByHand.
func legacyKimiTable(lines []string, sc tomlScan, start, next int) (stop int, legacy bool, err error) {
	last, commands := start, 0
	var marks []int
	for i := start + 1; i < next; i++ {
		t := strings.TrimSpace(lines[i])
		switch {
		case sc.lines[i].continuation():
			last = i
		case t == "":
		case strings.HasPrefix(t, "#"):
			for _, p := range tomlMarkerPrefixes {
				if strings.HasPrefix(t, p) {
					marks = append(marks, i)
					break
				}
			}
		default:
			key, eq, ok := tomlKey(lines[i])
			if !ok {
				return 0, false, fmt.Errorf("%w: line %d: neither a key, a table header nor a comment", errLegacyTOML, i+1)
			}
			last = i
			if key != "command" {
				continue
			}
			commands++
			if s, ok := sc.stringAt(i, skipTOMLSpace(lines[i], eq)); ok && legacyHookCommand(s.value) {
				legacy = true
			}
		}
	}
	if !legacy {
		return 0, false, nil
	}
	if commands > 1 {
		return 0, false, fmt.Errorf("%w: line %d: a hooks table repeats its command key", errLegacyByHand, start+1)
	}
	for _, m := range marks {
		if m < last {
			return 0, false, fmt.Errorf("%w: line %d: an old run-kit hook's keys run past a marker line", errLegacyByHand, m+1)
		}
	}
	// The final element of a file ending in a newline is the empty text after
	// it; removing that would drop the file's last newline.
	for last+1 < next && last+1 < len(lines)-1 && strings.TrimSpace(lines[last+1]) == "" {
		last++
	}
	return last, true, nil
}

// hasDuplicateKeys reports a JSON document in which some object repeats a
// member name. Decoding into a map keeps only the last, so a rewrite would
// drop the others.
func hasDuplicateKeys(data []byte) bool {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	// A frame is an open object (keys set) or array (keys nil). An object
	// alternates: a member name, then its value.
	type frame struct {
		keys    map[string]bool
		wantKey bool
	}
	var stack []*frame
	valueDone := func() {
		if n := len(stack); n > 0 && stack[n-1].keys != nil {
			stack[n-1].wantKey = true
		}
	}
	for {
		tok, err := dec.Token()
		if err != nil {
			return false // io.EOF, or a document the caller already decoded
		}
		if n := len(stack); n > 0 && stack[n-1].keys != nil && stack[n-1].wantKey {
			if d, ok := tok.(json.Delim); ok && d == '}' {
				stack = stack[:n-1]
				valueDone()
				continue
			}
			name, _ := tok.(string)
			if stack[n-1].keys[name] {
				return true
			}
			stack[n-1].keys[name] = true
			stack[n-1].wantKey = false
			continue
		}
		switch d, _ := tok.(json.Delim); d {
		case '{':
			stack = append(stack, &frame{keys: map[string]bool{}, wantKey: true})
		case '[':
			stack = append(stack, &frame{})
		case ']':
			stack = stack[:len(stack)-1]
			valueDone()
		default:
			valueDone()
		}
	}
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

// requirePlainFile refuses a whole legacy file that is not a regular file at
// its own path (a symlink included): deleting it would remove the link or a
// file outside the CLI's directory, so the person decides.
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
	return singleLinked(path)
}

// singleLinked refuses a file with more than one hard link: the atomic
// replace and the delete each act on one name, so the old entries would
// survive under the others.
func singleLinked(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && uint64(st.Nlink) > 1 {
		return fmt.Errorf("%s: %w", path, errLegacyHardLinked)
	}
	return nil
}

// rewritable is the check every JSON rewrite passes before the decoded map is
// written back: valid UTF-8 (a rewrite would replace other bytes with U+FFFD),
// no repeated member (decoding keeps only the last), and one hard link.
func rewritable(path, data string) error {
	if !utf8.ValidString(data) {
		return errLegacyNotUTF8
	}
	if hasDuplicateKeys([]byte(data)) {
		return errLegacyDuplicateKeys
	}
	return singleLinked(path)
}

// deleteLegacyFile removes a whole old file: only a regular file at the path
// itself, re-checked at the moment of removal. The parent directory is never
// pruned — it may be a symlink into a dotfiles tree, or hold another tool's
// files, and removing a symlinked directory removes the link.
func deleteLegacyFile(path string) error {
	if err := requirePlainFile(path); err != nil {
		return err
	}
	return os.Remove(path)
}

// writeLegacyFile replaces a legacy config's content atomically: symlinks are
// followed to the real file, a temp file is written in that file's own
// directory and renamed over it, and the file's mode is restored afterwards
// (the temp file's creation mode passes through the umask). A failed write
// leaves the original bytes in place, and a dotfiles symlink stays a symlink.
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
	return os.Chmod(target, perm)
}

// fileIdentity names one real config file across every alias: the fully
// resolved path (symlinks, including a symlinked parent) plus the file's
// os.FileInfo, so two hard links — which resolve to different paths — still
// compare equal.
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

// containsIdentity reports whether ids already holds id.
func containsIdentity(ids []fileIdentity, id fileIdentity) bool {
	for _, seen := range ids {
		if seen.same(id) {
			return true
		}
	}
	return false
}

// sameConfigFile reports whether two paths name the same real file.
func sameConfigFile(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return identifyFile(a).same(identifyFile(b))
}
