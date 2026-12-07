package promptscan

import (
	"fmt"
	"os"
	"testing"

	"rk/internal/gigfacts"
	"rk/internal/gigfacts/gigfactstest"
)

// TestMain runs the cold-start check FIRST, in the package's true initial
// state — before any setter has run — then installs gig's v0.5.3 composer
// glyphs (the same set the daemon and the CLI verbs apply) so the scan corpora
// run with production glyphs.
func TestMain(m *testing.M) {
	if err := coldStartScan(); err != nil {
		fmt.Fprintln(os.Stderr, "cold-start scan before facts:", err)
		os.Exit(1)
	}
	applyFixtureGlyphs()
	os.Exit(m.Run())
}

func applyFixtureGlyphs() {
	facts, err := gigfacts.Parse(gigfactstest.ClisFullMain())
	if err != nil {
		panic(err)
	}
	SetComposerGlyphs(facts.ScreenSet().Composer)
}

// coldStartScan exercises ordinary scans in the package's initial state: no
// fact set applied. Removing the pattern initializers (or the facts gate)
// makes this panic or find a phantom composer, and TestMain fails the run.
func coldStartScan() (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	if got := Scan("plain output line\n"); got.Indicator != IndicatorNone {
		return fmt.Errorf("indicator = %q, want none", got.Indicator)
	}
	menu := "❯ 1. Yes\n  2. No\nEnter to select · ↑/↓ to navigate\n"
	if got := Scan(menu); got.Indicator == IndicatorSelectMenu {
		return fmt.Errorf("select menu found with no facts")
	}
	if got := ScanComposerAtCursor("❯ typed\n", 0, 0); got.Found {
		return fmt.Errorf("glyph composer found with no facts")
	}
	openCode := "┃\n┃ draft\n┃\n┃ Build · Model\n╹▀▀"
	if got := ScanComposerAtCursor(openCode, 0, 1); got.Found {
		return fmt.Errorf("OpenCode composer found with no facts")
	}
	return nil
}

// TestGlyphlessFactsStillParseLayouts: an applied fact set with no composer
// entry (OpenCode only) owes the layout parsers a run — its own draft is found
// — while a glyph-led composer is not, because no glyph fact names one.
func TestGlyphlessFactsStillParseLayouts(t *testing.T) {
	SetComposerGlyphs(nil)
	t.Cleanup(applyFixtureGlyphs)

	openCode := "┃\n┃ draft\n┃\n┃ Build · Model\n╹▀▀"
	if got := ScanComposerAtCursor(openCode, 0, 1); !got.Found || got.Text != "draft" {
		t.Errorf("OpenCode composer with glyphless facts = %+v, want draft", got)
	}
	if got := ScanComposerAtCursor("❯ typed\n", 0, 0); got.Found {
		t.Errorf("glyph composer found with glyphless facts: %+v", got)
	}
}

// TestGlyphClassEscapesEveryRune: punctuation — especially the hyphen, which
// forms a class range — cannot break the built patterns.
func TestGlyphClassEscapesEveryRune(t *testing.T) {
	SetComposerGlyphs([]rune{'-', '^', ']', '❯'})
	t.Cleanup(applyFixtureGlyphs)

	if class := glyphClass([]rune{'-', 'a'}); class != `[\x{2D}\x{61}]` {
		t.Errorf("glyphClass = %s, want [\\x{2D}\\x{61}]", class)
	}
	if got := ScanComposerAtCursor("❯ typed\n", 0, 0); !got.Found || got.Text != "typed" {
		t.Errorf("composer after a punctuated set = %+v", got)
	}
	if got := ScanComposerAtCursor("- anything\n", 0, 0); !got.Found {
		t.Errorf("hyphen glyph composer = %+v, want found", got)
	}
}
