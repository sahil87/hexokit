// Package gigfacts is hexokit's one client for gig's agent-CLI facts: the
// `process`, `skills` and `screen` definitions gig publishes through
// `gig clis --json --full` and `gig skills dirs`. Every gig run goes through
// the shared runner in internal/gigsettings; nothing else in hexokit builds a
// facts argv.
//
// Facts are read once and cached (Plan Rule 1): the daemon holds them in
// memory and keeps a seed cache under the state home, and hook fires read only
// the cache file. The cache is never authoritative — a missing, unreadable or
// stale file falls through to a gig read — so deleting it changes nothing but
// the next read (Constitution II).
package gigfacts

import (
	"context"
	"encoding/json"
	"path"
	"regexp"
	"sort"
	"strings"

	"hexokit/internal/gigsettings"
)

// CLI is the subset of one `gig clis --json --full` row hexokit reads. Unknown
// keys are ignored, so a newer gig never breaks the decode.
type CLI struct {
	Name      string  `json:"name"`
	Installed bool    `json:"installed"`
	Process   Process `json:"process"`
	Skills    Skills  `json:"skills"`
	Screen    Screen  `json:"screen"`
	Can       Can     `json:"can"`
	Chat      Chat    `json:"chat"`
	// StartPrompt is the raw `start_prompt` key ("" when unset, else
	// "argument" or "flag:<name>"). Consumers that branch on it parse through
	// riff.ParseStartPrompt; the raw form stays on the row so a cache round
	// trip loses nothing.
	StartPrompt string `json:"start_prompt"`
	Events      Events `json:"events"`
}

// Can is a CLI's conversation capabilities, derived by gig from its chat
// definition: true exactly when the chat key behind it is set.
type Can struct {
	Resume bool `json:"resume"`
	Fork   bool `json:"fork"`
	Export bool `json:"export"`
	Import bool `json:"import"`
}

// Chat is a CLI's chat facts: the id grammar (an RE2 pattern gig wraps as a
// full-string match), how a chat is located — a named file reader, or an
// export argv whose {id} gig materializes (opencode; the file lives an hour) —
// and the argv templates gig uses to resume or fork a chat.
type Chat struct {
	ID     string     `json:"id"`
	Locate ChatLocate `json:"locate"`
	Resume []string   `json:"resume,omitempty"`
	Fork   []string   `json:"fork,omitempty"`
}

// ChatLocate is exactly one of a reader name or an export argv (gig's
// validation); a CLI with neither (copilot) has no locatable chats.
type ChatLocate struct {
	Reader string   `json:"reader"`
	Export []string `json:"export"`
}

// Events is the CLI's lifecycle-events definition subset hexokit reads: the
// config path, moments map (to identify events-capable CLIs), and payload
// facts a hook fire needs.
type Events struct {
	Path    string                     `json:"path,omitempty"`
	Moments map[string]json.RawMessage `json:"moments,omitempty"`
	Payload EventPayload               `json:"payload"`
}

// EventPayload names the hook payload fields a CLI uses. ChatField is the
// field carrying the session identity, MidTurnSources are the SessionStart
// sources that fire mid-turn (the boot idle write is withheld for them), and
// IdleField is a boolean that must be true before an idle write.
type EventPayload struct {
	ChatField      string   `json:"chat_field"`
	MidTurnSources []string `json:"mid_turn_sources"`
	IdleField      string   `json:"idle_field"`
}

// Process is the process a CLI runs as. Comm defaults to [Binary] when gig
// omits it; Host is the interpreter a script CLI runs under (gemini → node), so
// a process whose comm equals Host is this CLI only when its first argument's
// basename equals Binary.
type Process struct {
	Binary string   `json:"binary"`
	Comm   []string `json:"comm"`
	Host   string   `json:"host"`
}

// Skills is where a CLI loads skills from, unexpanded — path expansion is
// gig's (see ReadSkillDirs).
type Skills struct {
	Dirs    []string `json:"dirs"`
	Project []string `json:"project"`
}

// Wall is a screen notice that blocks a healthy boot (claude's login wall).
type Wall struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// ScreenLayout describes one composer layout a CLI renders on screen.
type ScreenLayout struct {
	Frame              string `json:"frame"`
	Glyph              string `json:"glyph,omitempty"`
	Indent             int    `json:"indent,omitempty"`
	WrapMargin         int    `json:"wrap_margin,omitempty"`
	TopMarker          string `json:"top_marker,omitempty"`
	BottomMarker       string `json:"bottom_marker,omitempty"`
	StatusTop          bool   `json:"status_top,omitempty"`
	ScrollBorders      bool   `json:"scroll_borders,omitempty"`
	DimBorderKeepsText bool   `json:"dim_border_keeps_text,omitempty"`
	PlaceholderRGB     []int  `json:"placeholder_rgb,omitempty"`
}

// Screen is a CLI's screen patterns. Chip patterns are RE2 expressions matched
// against the whitespace-stripped capture; popups are literal row prefixes.
type Screen struct {
	Composer   []string       `json:"composer"`
	Layouts    []ScreenLayout `json:"layouts"`
	Dialogs    []string       `json:"dialogs"`
	Walls      []Wall         `json:"walls"`
	PasteChips []string       `json:"paste_chips"`
	ImageChips []string       `json:"image_chips"`
	Popups     []string       `json:"popups"`
}

// Facts is every decoded CLI definition.
type Facts struct {
	CLIs []CLI `json:"clis"`
}

// SkillDirs is one `gig skills dirs` row: a CLI's user and project skill
// directories, with dirs already expanded to absolute paths by gig.
type SkillDirs struct {
	CLI     string   `json:"cli"`
	Dirs    []string `json:"dirs"`
	Project []string `json:"project"`
}

// parseArgs names the command in decode errors.
var parseArgs = []string{"clis", "--json", "--full"}

// Parse decodes a raw `gig clis --json --full` envelope (as the committed
// fixture holds it), through the same envelope decoder the live read uses.
func Parse(raw []byte) (Facts, error) {
	env, err := gigsettings.DecodeEnvelope(raw, parseArgs)
	if err != nil {
		return Facts{}, err
	}
	var clis *[]CLI
	if err := gigsettings.DecodeResult(env, parseArgs, &clis); err != nil {
		return Facts{}, err
	}
	facts, err := factsFromPtr(clis)
	if err != nil {
		return Facts{}, err
	}
	return newFacts(facts), nil
}

// Read runs `gig clis --json --full` and returns the decoded facts. A missing
// gig is gigsettings.ErrNotInstalled.
func Read(ctx context.Context) (Facts, error) {
	var clis *[]CLI
	if _, err := gigsettings.ReadJSON(ctx, gigsettings.Timeout, &clis, "clis", "--json", "--full"); err != nil {
		return Facts{}, err
	}
	facts, err := factsFromPtr(clis)
	if err != nil {
		return Facts{}, err
	}
	return newFacts(facts), nil
}

// factsFromPtr rejects a null result at the decode boundary. gig's clis
// contract is an array: decoding null into a []CLI silently yields zero
// definitions, which a refresh would swap into the store and the seed cache
// as if gig had answered. An explicit empty array stays valid. The decode
// targets a *[]CLI so null (pointer stays nil) is distinguishable from [].
func factsFromPtr(clis *[]CLI) ([]CLI, error) {
	if clis == nil {
		return nil, &gigsettings.UnavailableError{Msg: "gig clis --json --full: null result"}
	}
	return *clis, nil
}

// ReadSkillDirs runs `gig skills dirs [<cli>] --json`. With no cli gig lists
// only installed CLIs; with a cli it lists that CLI whether installed or not
// (an unknown CLI is an error).
func ReadSkillDirs(ctx context.Context, cli string) ([]SkillDirs, error) {
	args := []string{"skills", "dirs"}
	if cli != "" {
		args = append(args, cli)
	}
	args = append(args, "--json")
	rows := []SkillDirs{}
	if _, err := gigsettings.ReadJSON(ctx, gigsettings.Timeout, &rows, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

// newFacts normalizes the decoded rows: an absent process.comm defaults to
// [binary], so lookups never miss a CLI that only names its binary.
func newFacts(clis []CLI) Facts {
	for i := range clis {
		if len(clis[i].Process.Comm) == 0 && clis[i].Process.Binary != "" {
			clis[i].Process.Comm = []string{clis[i].Process.Binary}
		}
	}
	if clis == nil {
		clis = []CLI{}
	}
	return Facts{CLIs: clis}
}

// CommNames is the lowercase union of every CLI's process.binary and
// process.comm entries, minus every host interpreter any definition names.
// `node` says nothing about which agent is running, so a host is excluded
// across the whole set — even when another CLI lists it as a comm.
func (f Facts) CommNames() map[string]bool {
	hosts := f.hosts()
	names := map[string]bool{}
	for _, cli := range f.CLIs {
		for _, name := range append([]string{cli.Process.Binary}, cli.Process.Comm...) {
			name = strings.ToLower(strings.TrimSpace(name))
			if name != "" && !hosts[name] {
				names[name] = true
			}
		}
	}
	return names
}

// hosts is the lowercase set of every host interpreter the definitions name.
func (f Facts) hosts() map[string]bool {
	hosts := map[string]bool{}
	for _, cli := range f.CLIs {
		if host := strings.ToLower(strings.TrimSpace(cli.Process.Host)); host != "" {
			hosts[host] = true
		}
	}
	return hosts
}

// lookupKey normalizes a process name for matching and reports false for an
// empty name or a host interpreter, which never resolves a CLI — matching
// `node` would name whichever script CLI runs first.
func (f Facts) lookupKey(name string) (string, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	return name, name != "" && !f.hosts()[name]
}

// runsAs reports whether the CLI's binary or one of its comm aliases is the
// normalized process name.
func (cli CLI) runsAs(name string) bool {
	if strings.ToLower(cli.Process.Binary) == name {
		return true
	}
	for _, comm := range cli.Process.Comm {
		if strings.ToLower(strings.TrimSpace(comm)) == name {
			return true
		}
	}
	return false
}

// LookupComm maps a process name to the first CLI whose binary or comm holds
// it (case-insensitively). Host interpreters are never matched.
func (f Facts) LookupComm(name string) (CLI, bool) {
	key, ok := f.lookupKey(name)
	if !ok {
		return CLI{}, false
	}
	for _, cli := range f.CLIs {
		if cli.runsAs(key) {
			return cli, true
		}
	}
	return CLI{}, false
}

// LookupComms is the multi-candidate form of LookupComm: every CLI whose name,
// binary or comm holds the given process name, in definition order (CLI-name
// matches first). Resolvers that must try each candidate — a custom definition
// extending a provider lists the provider's comms too — use this so the first
// candidate cannot hide a later one.
func (f Facts) LookupComms(name string) []CLI {
	key, ok := f.lookupKey(name)
	if !ok {
		return nil
	}
	var named, running []CLI
	for _, cli := range f.CLIs {
		switch {
		case strings.EqualFold(cli.Name, key):
			named = append(named, cli)
		case cli.runsAs(key):
			running = append(running, cli)
		}
	}
	return append(named, running...)
}

// CLI returns the named definition. A name gig does not know is (zero, false);
// every derived view degrades the same way, never an error.
func (f Facts) CLI(name string) (CLI, bool) {
	for _, cli := range f.CLIs {
		if cli.Name == name {
			return cli, true
		}
	}
	return CLI{}, false
}

// CanResume reports whether the named CLI can resume a chat (can.resume).
func (f Facts) CanResume(name string) bool {
	cli, ok := f.CLI(name)
	return ok && cli.Can.Resume
}

// CanFork reports whether the named CLI can fork a chat (can.fork).
func (f Facts) CanFork(name string) bool {
	cli, ok := f.CLI(name)
	return ok && cli.Can.Fork
}

// CanExport reports whether the named CLI can export a chat (can.export).
func (f Facts) CanExport(name string) bool {
	cli, ok := f.CLI(name)
	return ok && cli.Can.Export
}

// CanImport reports whether the named CLI can import a chat natively/canonically (can.import).
func (f Facts) CanImport(name string) bool {
	cli, ok := f.CLI(name)
	return ok && cli.Can.Import
}

// Locates reports how the named CLI's chats are located: a file reader, an
// export argv, or neither (an identity-only CLI such as copilot).
func (f Facts) Locates(name string) (reader, export bool) {
	cli, ok := f.CLI(name)
	if !ok {
		return false, false
	}
	return cli.Chat.Locate.Reader != "", len(cli.Chat.Locate.Export) > 0
}

// ResumableComm reports whether a pane's recorded command runs a CLI that can
// resume a chat: the first word's basename resolves through process facts
// (LookupComm, comm aliases included, host interpreters excluded) to a CLI with
// can.resume. Snapshot offers and other command-name gates map through this.
func (f Facts) ResumableComm(command string) bool {
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return false
	}
	cli, ok := f.LookupComm(path.Base(fields[0]))
	return ok && cli.Can.Resume
}

// RecoverResumedChat extracts a directly resumed (cli, sessionID) pair from a
// foreground process's argv using gig's process and chat.resume facts. Launches
// carrying a distinct chat.fork token (e.g. --fork-session, --fork, fork) are
// rejected because a fork creates a new session rather than owning the parent's
// id. Every extracted id is checked against both ValidChatRef and the CLI's
// chat.id grammar.
func (f Facts) RecoverResumedChat(argv []string) (string, string) {
	if len(argv) < 2 {
		return "", ""
	}
	exe := strings.ToLower(strings.TrimSpace(path.Base(argv[0])))
	if exe == "" {
		return "", ""
	}
	for _, cli := range f.CLIs {
		if len(cli.Chat.Resume) == 0 {
			continue
		}
		args, ok := cliArgsForArgv(cli.Process, exe, argv)
		if !ok || len(args) == 0 {
			continue
		}
		if hasDistinctForkToken(args, cli.Chat.Resume, cli.Chat.Fork) {
			continue
		}
		id := extractResumeID(args, cli.Chat.Resume)
		if id == "" || !ValidChatRef(cli.Name+":"+id) {
			continue
		}
		if cli.Chat.ID != "" {
			re, err := regexp.Compile(cli.Chat.ID)
			if err != nil || !re.MatchString(id) {
				continue
			}
		}
		return cli.Name, id
	}
	return "", ""
}

// cliArgsForArgv returns the CLI's argument slice after matching argv[0] (and,
// for interpreter-hosted CLIs such as node-hosted scripts, argv[1]) against the
// CLI's process facts.
func cliArgsForArgv(proc Process, exe string, argv []string) ([]string, bool) {
	if proc.Host != "" && strings.EqualFold(exe, proc.Host) {
		if len(argv) < 3 {
			return nil, false
		}
		script := strings.ToLower(strings.TrimSpace(path.Base(argv[1])))
		if script != "" && strings.EqualFold(script, proc.Binary) {
			return argv[2:], true
		}
		return nil, false
	}
	if (CLI{Process: proc}).runsAs(exe) {
		return argv[1:], true
	}
	return nil, false
}

// hasDistinctForkToken reports whether args (before `--`) carry any literal
// token from chat.fork that does not also appear in chat.resume (for example
// claude's `--fork-session`, pi's `--fork`, or codex's `fork` subcommand).
// Subcommand tokens (without a leading `-`) are matched only at the first
// positional slot so prompt text containing the word "fork" never suppresses
// resume recovery.
func hasDistinctForkToken(args, resumeTmpl, forkTmpl []string) bool {
	if len(forkTmpl) == 0 {
		return false
	}
	resumeLiterals := make(map[string]bool, len(resumeTmpl))
	for _, tok := range resumeTmpl {
		if !strings.Contains(tok, "{id}") {
			resumeLiterals[tok] = true
		}
	}
	var forkFlags, forkSubcmds []string
	for _, tok := range forkTmpl {
		if strings.Contains(tok, "{id}") || resumeLiterals[tok] {
			continue
		}
		if strings.HasPrefix(tok, "-") {
			forkFlags = append(forkFlags, tok)
		} else {
			forkSubcmds = append(forkSubcmds, tok)
		}
	}
	if len(forkFlags) > 0 {
		for _, arg := range args {
			if arg == "--" {
				break
			}
			for _, flag := range forkFlags {
				if arg == flag || strings.HasPrefix(arg, flag+"=") {
					return true
				}
			}
		}
	}
	if len(forkSubcmds) > 0 {
		if pos := skipOptions(args); len(pos) > 0 {
			for _, sub := range forkSubcmds {
				if pos[0] == sub {
					return true
				}
			}
		}
	}
	return false
}

// extractResumeID extracts the `{id}` capture from args using a gig chat.resume
// template:
//   - Single inline token (`--resume={id}`)
//   - Flag + separate value (`--resume {id}`, `--session {id}`, `--conversation {id}`,
//     also accepting `--flag=value`)
//   - Subcommand + positional value (`resume {id}`, skipping leading and
//     subcommand options while requiring the first positional to be the subcommand)
func extractResumeID(args, tmpl []string) string {
	switch len(tmpl) {
	case 1:
		prefix, suffix, ok := strings.Cut(tmpl[0], "{id}")
		if !ok {
			return ""
		}
		for _, arg := range args {
			if arg == "--" {
				break
			}
			if strings.HasPrefix(arg, prefix) && strings.HasSuffix(arg, suffix) && len(arg) > len(prefix)+len(suffix) {
				return arg[len(prefix) : len(arg)-len(suffix)]
			}
		}
	case 2:
		if tmpl[1] != "{id}" {
			return ""
		}
		head := tmpl[0]
		if strings.HasPrefix(head, "-") {
			for i := 0; i < len(args); i++ {
				if args[i] == "--" {
					break
				}
				if args[i] == head && i+1 < len(args) {
					return args[i+1]
				}
				if strings.HasPrefix(args[i], head+"=") {
					return strings.TrimPrefix(args[i], head+"=")
				}
			}
			return ""
		}
		// Subcommand form (`resume {id}`): skip leading options before the
		// subcommand and subcommand options after it. The first non-option
		// positional MUST be head so unrelated subcommands (`codex exec resume
		// <id>`) never match.
		rest := skipOptions(args)
		if len(rest) < 2 || rest[0] != head {
			return ""
		}
		pos := skipOptions(rest[1:])
		if len(pos) == 0 || strings.HasPrefix(pos[0], "-") {
			return ""
		}
		return pos[0]
	}
	return ""
}

// valueOptionNames are option flags that take a separate following argument in
// subcommand-based agent CLIs (codex's global and resume options). Unknown
// `--flag` tokens without `=` are treated as boolean flags.
var valueOptionNames = map[string]bool{
	"-a": true, "--ask-for-approval": true,
	"-c": true, "--config": true,
	"-C": true, "--cd": true,
	"-i": true, "--image": true,
	"-m": true, "--model": true,
	"-p": true, "--profile": true,
	"-s": true, "--sandbox": true,
	"--add-dir":               true,
	"--disable":               true,
	"--enable":                true,
	"--env":                   true,
	"--local-provider":        true,
	"--remote":                true,
	"--remote-auth-token-env": true,
}

// skipOptions advances past leading CLI options before a positional token.
func skipOptions(args []string) []string {
	for len(args) > 0 {
		a := args[0]
		if a == "--" {
			return args[1:]
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			return args
		}
		args = args[1:]
		if !strings.Contains(a, "=") && valueOptionNames[a] && len(args) > 0 && !strings.HasPrefix(args[0], "-") {
			args = args[1:]
		}
	}
	return args
}

// ScreenSet is the deduplicated union of every CLI's screen facts, ready for
// the engine packages' setters.
type ScreenSet struct {
	Composer   []rune
	Layouts    []ScreenLayout
	Dialogs    []string
	Walls      []Wall
	PasteChips []*regexp.Regexp
	ImageChips []*regexp.Regexp
	Popups     []string
}

// WallTexts returns the wall texts in order.
func (s ScreenSet) WallTexts() []string {
	out := make([]string, 0, len(s.Walls))
	for _, wall := range s.Walls {
		out = append(out, wall.Text)
	}
	return out
}

func screenLayoutKey(l ScreenLayout) string {
	var rgb string
	for i, v := range l.PlaceholderRGB {
		if i > 0 {
			rgb += ","
		}
		rgb += string(rune(v))
	}
	return strings.Join([]string{
		l.Frame, l.Glyph,
		string(rune(l.Indent)), string(rune(l.WrapMargin)),
		l.TopMarker, l.BottomMarker,
		boolKey(l.StatusTop), boolKey(l.ScrollBorders), boolKey(l.DimBorderKeepsText),
		rgb,
	}, "\x00")
}

func boolKey(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// ScreenSet builds the union across CLIs. Multi-rune composer entries are
// skipped (the composer engine is rune-based) and a chip pattern that fails to
// compile is skipped (gig validates them; this is defensive only).
func (f Facts) ScreenSet() ScreenSet {
	var set ScreenSet
	glyphs := map[rune]bool{}
	layouts := map[string]bool{}
	dialogs := map[string]bool{}
	walls := map[string]bool{}
	popups := map[string]bool{}
	pasteSeen := map[string]bool{}
	imageSeen := map[string]bool{}
	for _, cli := range f.CLIs {
		for _, entry := range cli.Screen.Composer {
			if runes := []rune(entry); len(runes) == 1 && !glyphs[runes[0]] {
				glyphs[runes[0]] = true
				set.Composer = append(set.Composer, runes[0])
			}
		}
		for _, layout := range cli.Screen.Layouts {
			if layout.Frame == "" {
				continue
			}
			key := screenLayoutKey(layout)
			if !layouts[key] {
				layouts[key] = true
				copied := layout
				if len(layout.PlaceholderRGB) > 0 {
					copied.PlaceholderRGB = append([]int(nil), layout.PlaceholderRGB...)
				}
				set.Layouts = append(set.Layouts, copied)
			}
		}
		for _, dialog := range cli.Screen.Dialogs {
			if dialog != "" && !dialogs[dialog] {
				dialogs[dialog] = true
				set.Dialogs = append(set.Dialogs, dialog)
			}
		}
		for _, wall := range cli.Screen.Walls {
			key := wall.Kind + "\x00" + wall.Text
			if wall.Text != "" && !walls[key] {
				walls[key] = true
				set.Walls = append(set.Walls, wall)
			}
		}
		for _, pattern := range cli.Screen.PasteChips {
			if pasteSeen[pattern] {
				continue
			}
			pasteSeen[pattern] = true
			if re, err := regexp.Compile(pattern); err == nil {
				set.PasteChips = append(set.PasteChips, re)
			}
		}
		for _, pattern := range cli.Screen.ImageChips {
			if imageSeen[pattern] {
				continue
			}
			imageSeen[pattern] = true
			if re, err := regexp.Compile(pattern); err == nil {
				set.ImageChips = append(set.ImageChips, re)
			}
		}
		for _, popup := range cli.Screen.Popups {
			if popup != "" && !popups[popup] {
				popups[popup] = true
				set.Popups = append(set.Popups, popup)
			}
		}
	}
	for _, layout := range set.Layouts {
		if runes := []rune(layout.Glyph); len(runes) == 1 && !glyphs[runes[0]] {
			glyphs[runes[0]] = true
			set.Composer = append(set.Composer, runes[0])
		}
	}
	sort.Strings(set.Popups)
	return set
}
