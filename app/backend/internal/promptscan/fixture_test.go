package promptscan

import (
	"os"
	"testing"

	"rk/internal/gigfacts"
	"rk/internal/gigfacts/gigfactstest"
)

// TestMain installs gig's v0.5.3 composer glyphs — the same set the daemon and
// the CLI verbs apply — so the scan corpora run with production glyphs.
func TestMain(m *testing.M) {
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

// TestNoComposerGlyphs pins the no-fallback rule: until the loader applies
// facts, no composer or menu cursor is found — and nothing panics.
func TestNoComposerGlyphs(t *testing.T) {
	SetComposerGlyphs(nil)
	t.Cleanup(applyFixtureGlyphs)

	if got := ScanComposerAtCursor("❯ typed\n", 0, 0); got.Found {
		t.Errorf("composer found with no glyphs: %+v", got)
	}
	menu := "❯ 1. Yes\n  2. No\nEnter to select · ↑/↓ to navigate\n"
	if got := Scan(menu); got.Indicator == IndicatorSelectMenu {
		t.Errorf("select menu found with no glyphs: %+v", got)
	}
}
