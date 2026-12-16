package termqr

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestRenderUTF8_TailscaleLoginURL(t *testing.T) {
	url := "https://login.tailscale.com/a/1234567890abcdef"
	out, err := RenderUTF8(url)
	if err != nil {
		t.Fatalf("RenderUTF8(%q) error = %v", url, err)
	}
	if out == "" {
		t.Fatal("RenderUTF8 returned empty output")
	}
	if strings.Contains(out, "\x1b") {
		t.Error("RenderUTF8 output must not contain ANSI escape sequences")
	}

	lines := strings.Split(out, "\n")
	if len(lines) == 0 || len(lines) > 25 {
		t.Fatalf("line count = %d, want 1..25", len(lines))
	}

	wantWidth := utf8.RuneCountInString(lines[0])
	if wantWidth == 0 {
		t.Fatal("first line has zero rune width")
	}
	for i, line := range lines {
		if w := utf8.RuneCountInString(line); w != wantWidth {
			t.Errorf("line %d rune width = %d, want %d", i, w, wantWidth)
		}
		for _, r := range line {
			switch r {
			case '▀', '▄', '█', ' ':
			default:
				t.Errorf("line %d contains unexpected rune %q", i, r)
			}
		}
	}

	// Verify 2-module light quiet zone on all four sides:
	// - top line packs rows 0 and 1 (both quiet zone -> all '█')
	// - left 2 columns and right 2 columns on every inner line are all '█'
	// - bottom line: since QR matrix side is odd (21 + 4*n), totalH = side + 4 is odd,
	//   so row totalH-2 is '█' and row totalH-1 is '█' on top / background on bottom -> all '▀'.
	if lines[0] != strings.Repeat("█", wantWidth) {
		t.Errorf("top quiet zone line = %q, want all '█'", lines[0])
	}
	last := lines[len(lines)-1]
	if last != strings.Repeat("▀", wantWidth) && last != strings.Repeat("█", wantWidth) {
		t.Errorf("bottom quiet zone line = %q, want uniform quiet-zone blocks", last)
	}
	for i, line := range lines[:len(lines)-1] {
		runes := []rune(line)
		if runes[0] != '█' || runes[1] != '█' || runes[wantWidth-2] != '█' || runes[wantWidth-1] != '█' {
			t.Errorf("line %d missing 2-module left/right quiet zone: %q", i, line)
		}
	}
}

func TestRenderUTF8_EmptyInputError(t *testing.T) {
	if _, err := RenderUTF8(""); err == nil {
		t.Fatal("RenderUTF8(\"\") = nil error, want non-nil error")
	}
}
