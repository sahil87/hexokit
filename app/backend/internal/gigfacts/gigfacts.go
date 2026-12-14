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
}

// Chat is a CLI's chat facts: the id grammar (an RE2 pattern gig wraps as a
// full-string match) and how a chat is located — a named file reader, or an
// export argv whose {id} gig materializes (opencode; the file lives an hour).
type Chat struct {
	ID     string     `json:"id"`
	Locate ChatLocate `json:"locate"`
}

// ChatLocate is exactly one of a reader name or an export argv (gig's
// validation); a CLI with neither (copilot) has no locatable chats.
type ChatLocate struct {
	Reader string   `json:"reader"`
	Export []string `json:"export"`
}

// Events is the CLI's lifecycle-events definition subset hexokit reads: the
// payload facts a hook fire needs. The moments, installer and native-event
// mapping are gig's and never arrive in hexokit.
type Events struct {
	Payload EventPayload `json:"payload"`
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
