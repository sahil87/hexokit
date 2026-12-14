package inject

import (
	"os"
	"testing"

	"hexokit/internal/gigfacts"
	"hexokit/internal/gigfacts/gigfactstest"
	"hexokit/internal/promptscan"
	"hexokit/internal/tmux"
)

// The literal screen strings the corpora were written against; the fixture
// supplies them as gig facts, so a test can still name the rendered text.
const (
	testLoginWallText = "Not logged in · Run /login"
	testPopupFooter   = "Press enter to insert or esc to close"
)

// TestMain installs gig's v0.5.3 screen facts — the same set the daemon and the
// CLI verbs apply — so the injection corpora run with production patterns.
func TestMain(m *testing.M) {
	applyFixtureScreen()
	os.Exit(m.Run())
}

func applyFixtureScreen() {
	facts, err := gigfacts.Parse(gigfactstest.ClisFullMain())
	if err != nil {
		panic(err)
	}
	set := facts.ScreenSet()
	SetScreenPatterns(set.PasteChips, set.ImageChips, set.WallTexts(), set.Popups)
	// The composer scan inside the engine reads promptscan's installed glyphs and layouts.
	promptscan.SetComposerGlyphs(set.Composer)
	layouts := make([]promptscan.Layout, len(set.Layouts))
	for i, l := range set.Layouts {
		layouts[i] = promptscan.Layout(l)
	}
	promptscan.SetScreenLayouts(layouts, set.Dialogs)
}

// TestPopupNewlyOpenStaleMatchDoesNotHideNew: a stale footer already in the
// floor must not stop the scan from finding a newly opened one below it.
func TestPopupNewlyOpenStaleMatchDoesNotHideNew(t *testing.T) {
	SetScreenPatterns(nil, nil, nil, []string{"Press enter to insert", "Choose an option"})
	t.Cleanup(applyFixtureScreen)

	floor := tmux.PaneCapture{Text: "❯ typed\nPress enter to insert\n"}
	frame := tmux.PaneCapture{Text: "❯ typed\nPress enter to insert\nChoose an option\n"}
	if !popupNewlyOpen(frame, floor) {
		t.Error("popupNewlyOpen = false, want the newly opened popup found past the stale match")
	}
	if popupNewlyOpen(floor, floor) {
		t.Error("popupNewlyOpen = true for an unchanged frame")
	}
}

// TestNoScreenFacts pins the no-fallback rule: until the loader applies facts,
// no chip counts as an echo and no wall or popup matches — and nothing panics.
func TestNoScreenFacts(t *testing.T) {
	SetScreenPatterns(nil, nil, nil, nil)
	t.Cleanup(applyFixtureScreen)

	if got := CountOccurrences("[Pastedtext#1+2lines] [Image#1]", "needle", true, true); got != 0 {
		t.Errorf("CountOccurrences with no facts = %d, want 0", got)
	}
	if got, ok := hasLoginWall(testLoginWallText); ok {
		t.Errorf("hasLoginWall with no facts = %q, %v, want no match", got, ok)
	}
	if popupNewlyOpen(tmux.PaneCapture{Text: "❯\n" + testPopupFooter}, tmux.PaneCapture{Text: "❯\n"}) {
		t.Error("popupNewlyOpen with no facts matched")
	}
}
