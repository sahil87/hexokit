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
	"fmt"
	"regexp"
	"sort"
	"strings"

	"rk/internal/gigsettings"
)

// CLI is the subset of one `gig clis --json --full` row hexokit reads. Unknown
// keys are ignored, so a newer gig never breaks the decode.
type CLI struct {
	Name      string  `json:"name"`
	Installed bool    `json:"installed"`
	Process   Process `json:"process"`
	Skills    Skills  `json:"skills"`
	Screen    Screen  `json:"screen"`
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

// Screen is a CLI's screen patterns. Chip patterns are RE2 expressions matched
// against the whitespace-stripped capture; popups are literal row prefixes.
type Screen struct {
	Composer   []string `json:"composer"`
	Walls      []Wall   `json:"walls"`
	PasteChips []string `json:"paste_chips"`
	ImageChips []string `json:"image_chips"`
	Popups     []string `json:"popups"`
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

// factsEnvelope is the schema-1 document gig prints with --json.
type factsEnvelope struct {
	Schema int             `json:"schema"`
	Result json.RawMessage `json:"result"`
}

// Parse decodes a raw `gig clis --json --full` envelope (as the committed
// fixture holds it). A schema other than gigsettings.Schema is an error.
func Parse(raw []byte) (Facts, error) {
	var env factsEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return Facts{}, fmt.Errorf("gig clis: unreadable output: %w", err)
	}
	if env.Schema != gigsettings.Schema {
		return Facts{}, fmt.Errorf("gig clis: unsupported schema %d", env.Schema)
	}
	var clis []CLI
	if err := json.Unmarshal(env.Result, &clis); err != nil {
		return Facts{}, fmt.Errorf("gig clis: unreadable result: %w", err)
	}
	return newFacts(clis), nil
}

// Read runs `gig clis --json --full` and returns the decoded facts. A missing
// gig is gigsettings.ErrNotInstalled.
func Read(ctx context.Context) (Facts, error) {
	var clis []CLI
	if _, err := gigsettings.ReadJSON(ctx, gigsettings.Timeout, &clis, "clis", "--json", "--full"); err != nil {
		return Facts{}, err
	}
	return newFacts(clis), nil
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
// process.comm entries. Host interpreters are never included: `node` says
// nothing about which agent is running.
func (f Facts) CommNames() map[string]bool {
	names := map[string]bool{}
	for _, cli := range f.CLIs {
		host := strings.ToLower(cli.Process.Host)
		for _, name := range append([]string{cli.Process.Binary}, cli.Process.Comm...) {
			name = strings.ToLower(strings.TrimSpace(name))
			if name != "" && name != host {
				names[name] = true
			}
		}
	}
	return names
}

// LookupComm maps a process name to the CLI whose binary or comm holds it
// (case-insensitively). Host interpreters are never matched — matching `node`
// would name whichever script CLI runs first.
func (f Facts) LookupComm(name string) (CLI, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return CLI{}, false
	}
	for _, cli := range f.CLIs {
		host := strings.ToLower(cli.Process.Host)
		if name == host {
			continue
		}
		if strings.ToLower(cli.Process.Binary) == name {
			return cli, true
		}
		for _, comm := range cli.Process.Comm {
			if strings.ToLower(strings.TrimSpace(comm)) == name {
				return cli, true
			}
		}
	}
	return CLI{}, false
}

// ScreenSet is the deduplicated union of every CLI's screen facts, ready for
// the engine packages' setters.
type ScreenSet struct {
	Composer   []rune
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

// ScreenSet builds the union across CLIs. Multi-rune composer entries are
// skipped (the composer engine is rune-based) and a chip pattern that fails to
// compile is skipped (gig validates them; this is defensive only).
func (f Facts) ScreenSet() ScreenSet {
	var set ScreenSet
	glyphs := map[rune]bool{}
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
	sort.Strings(set.Popups)
	return set
}
