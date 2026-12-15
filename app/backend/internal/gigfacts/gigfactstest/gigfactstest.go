// Package gigfactstest loads the committed fixture of gig v0.5.3's
// `gig clis --json --full` output. It imports no hexokit package, so engine
// package tests can load the fixture without an import cycle; the raw envelope
// is decoded with gigfacts.Parse.
package gigfactstest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const fixtureName = "clis-full.json"

// Path is the absolute path of the committed fixture.
func Path() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "testdata", fixtureName)
}

// ClisFull returns the fixture's raw bytes (the schema-1 envelope).
func ClisFull() ([]byte, error) {
	return os.ReadFile(Path())
}

// ClisFullT returns the fixture's raw bytes, failing the test on a read error.
func ClisFullT(t testing.TB) []byte {
	t.Helper()
	raw, err := ClisFull()
	if err != nil {
		t.Fatalf("read gig fixture: %v", err)
	}
	return raw
}

// ClisFullMain returns the fixture's raw bytes for a TestMain, where there is
// no *testing.T. It panics on a read error.
func ClisFullMain() []byte {
	raw, err := ClisFull()
	if err != nil {
		panic(err)
	}
	return raw
}

// FactCLI is one `gig clis --json --full` row's facts, with the directory
// templates expanded against the process environment at decode time (what a
// real gig answers at call time). The chat-facing fields (Start, CanResume,
// ChatResume…) let a fake gig derive `who --resume|--fork` answers from the
// same fixture the definitions came from.
type FactCLI struct {
	Name      string
	Installed bool
	Dirs      []string
	Project   []string

	Start       []string
	Run         []string
	SkillPrefix string
	StartPrompt string
	CanResume   bool
	CanFork     bool
	CanExport   bool
	CanImport   bool
	// LocateReader is the chat.locate reader name; LocateExport the export
	// argv. Both empty means the CLI's chats cannot be located.
	LocateReader string
	LocateExport []string
	ChatResume   []string
	ChatFork     []string
}

// cliRow is the decoded subset of one full-response row.
type cliRow struct {
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
	Skills    struct {
		Dirs    []string `json:"dirs"`
		Project []string `json:"project"`
	} `json:"skills"`
	Start       []string `json:"start"`
	Run         []string `json:"run"`
	SkillPrefix string   `json:"skill_prefix"`
	StartPrompt string   `json:"start_prompt"`
	Can         struct {
		Resume bool `json:"resume"`
		Fork   bool `json:"fork"`
		Export bool `json:"export"`
		Import bool `json:"import"`
	} `json:"can"`
	Chat struct {
		Locate struct {
			Reader string   `json:"reader"`
			Export []string `json:"export"`
		} `json:"locate"`
		Resume []string `json:"resume"`
		Fork   []string `json:"fork"`
	} `json:"chat"`
}

// FactCLIs decodes a raw `gig clis --json --full` envelope and expands each
// definition's skill directories. A caller may supply its own response (a test
// stub's CLIsFull); FactCLIsFixture decodes the committed one.
func FactCLIs(raw []byte) ([]FactCLI, error) {
	var env struct {
		Result []cliRow `json:"result"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, err
	}
	rows := make([]FactCLI, 0, len(env.Result))
	for _, row := range env.Result {
		rows = append(rows, FactCLI{
			Name:      row.Name,
			Installed: row.Installed,
			Dirs:      ExpandDirs(row.Skills.Dirs),
			Project:   row.Skills.Project,

			Start:        row.Start,
			Run:          row.Run,
			SkillPrefix:  row.SkillPrefix,
			StartPrompt:  row.StartPrompt,
			CanResume:    row.Can.Resume,
			CanFork:      row.Can.Fork,
			CanExport:    row.Can.Export,
			CanImport:    row.Can.Import,
			LocateReader: row.Chat.Locate.Reader,
			LocateExport: row.Chat.Locate.Export,
			ChatResume:   row.Chat.Resume,
			ChatFork:     row.Chat.Fork,
		})
	}
	return rows, nil
}

// FactCLIsFixture decodes the committed fixture.
func FactCLIsFixture() ([]FactCLI, error) {
	raw, err := ClisFull()
	if err != nil {
		return nil, err
	}
	return FactCLIs(raw)
}

// ExpandDirs resolves gig's `~/…`, `/…` and `${NAME:-default}/…` directory
// grammar against the process environment at call time.
func ExpandDirs(dirs []string) []string {
	out := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		out = append(out, ExpandDir(dir))
	}
	return out
}

// ExpandDir resolves one directory template.
func ExpandDir(dir string) string {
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
