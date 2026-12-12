package promptscan

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestScanComposer(t *testing.T) {
	cases := []struct {
		name, escaped string
		want          Composer
	}{
		{"claude ghost suggestion", "output line\n\x1b[39m❯\u00a0 \x1b[2m/fab-ff\x1b[0m\n  status bar\n", Composer{Text: "/fab-ff", Ghost: true, Found: true}},
		{"typed text", "output\n❯ /fab-fff 2611-ab12\n", Composer{Text: "/fab-fff 2611-ab12", Found: true}},
		{"empty composer", "output\n❯ \n", Composer{Found: true}},
		{"codex glyph", "› \x1b[2msuggested\x1b[22m\n", Composer{Text: "suggested", Ghost: true, Found: true}},
		{"boxed gemini composer", "│ > typed here   │\n", Composer{Text: "typed here", Found: true}},
		{"quoted line above the composer is ignored", "> a markdown quote\n❯ typed\n", Composer{Text: "typed", Found: true}},
		{"colour index 2 is not dim", "❯ \x1b[38;5;2mgreen text\x1b[0m\n", Composer{Text: "green text", Found: true}},
		{"truecolour is not dim", "❯ \x1b[38;2;2;2;2mgrey\x1b[0m\n", Composer{Text: "grey", Found: true}},
		{"colon-form colour is not dim", "❯ \x1b[38:5:2mx\x1b[0m\n", Composer{Text: "x", Found: true}},
		{"colon-form underline is dropped", "❯ \x1b[4:3mcurly\x1b[0m\n", Composer{Text: "curly", Found: true}},
		{"dim with colour in one sequence", "❯ \x1b[2;37m/fab-ff\x1b[0m\n", Composer{Text: "/fab-ff", Ghost: true, Found: true}},
		{"bold is not dim", "❯ \x1b[1mloud\x1b[0m\n", Composer{Text: "loud", Found: true}},
		{"dim then 22 before text", "❯ \x1b[2m\x1b[22mnormal\n", Composer{Text: "normal", Found: true}},
		{"inverse cursor over the first suggestion character", "❯ \x1b[7m/\x1b[0;2mfab-ff\x1b[0m\n", Composer{Text: "/fab-ff", Ghost: true, Found: true}},
		{"a lone typed character under the cursor is not ghost", "❯ \x1b[7mx\x1b[0m\n", Composer{Text: "x", Found: true}},
		{"tmux line-drawing bytes are dropped", "\x0elqk\x0f❯ typed\x0eq\x0f\n", Composer{Text: "typed", Found: true}},
		{"charset designations are dropped with their line-drawing text", "\x1b(0lqk\x1b(B❯ hello\n", Composer{Text: "hello", Found: true}},
		{"other control characters are dropped", "❯ hel\x07lo\r\n", Composer{Text: "hello", Found: true}},
		{"typed prefix with a dim completion is not ghost", "❯ fo\x1b[2mo\x1b[0m\n", Composer{Text: "foo", Found: true}},
		{"cursor-visibility sequence is consumed", "❯ \x1b[?25lhello\x1b[?25h\n", Composer{Text: "hello", Found: true}},
		{"erase sequences are consumed", "❯ \x1b[Khello\x1b[2J\n", Composer{Text: "hello", Found: true}},
		{"OSC hyperlink is consumed", "❯ \x1b]8;;http://x\x1b\\link\x1b]8;;\x1b\\\n", Composer{Text: "link", Found: true}},
		{"OSC before the glyph does not hide the line", "\x1b]0;title\x07❯ typed\n", Composer{Text: "typed", Found: true}},
		{"a quote in the footer is opaque", "❯ /fab-ff\n> quoted in footer\n", Composer{Text: "/fab-ff", Found: true}},
		{"no composer", "just output\nmore output\n", Composer{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ScanComposer(tc.escaped); got.Text != tc.want.Text || got.Found != tc.want.Found || got.Ghost != tc.want.Ghost {
				t.Errorf("ScanComposer() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestComposerJSON(t *testing.T) {
	for _, tc := range []struct {
		c    Composer
		want string
	}{
		{Composer{}, "null"},
		{Composer{Found: true}, `{"text":"","ghost":false}`},
		{Composer{Text: "/fab-ff", Ghost: true, Found: true}, `{"text":"/fab-ff","ghost":true}`},
	} {
		b, err := json.Marshal(tc.c)
		if err != nil || string(b) != tc.want {
			t.Errorf("marshal %+v = %s err %v, want %s", tc.c, b, err, tc.want)
		}
	}
}

func TestScanComposerRegions(t *testing.T) {
	const line = "────────────────────"
	for _, tc := range []struct {
		name, frame, text string
		found, ghost      bool
	}{
		{"draft begins on continuation", line + "\n❯\n  > second line\n" + line, "> second line", true, false},
		{"drawing characters in a draft", line + "\n❯ └───┘\n" + line, "└───┘", true, false},
		{"framed greater-than composer", line + "\n> \n" + line, "", true, false},
		{"boxed wrap", "╭──────╮\n│ > ab │\n│   cd │\n╰──────╯", "ab\ncd", true, false},
		{"codex continuation", "› first\n\n  > quoted\n\n  model · /work", "first\n\n> quoted", true, false},
		{"codex home-relative footer", "› \x1b[2mAsk Codex to do anything\x1b[0m\n\n  GPT-6.2-Sol default · ~/code/repo\n  ← for agents · ? for shortcuts", "Ask Codex to do anything", true, true},
		{"only a submitted codex line", "\x1b[1;2m› \x1b[0mtranscript", "", false, false},
		{"opencode ghost", "┃\n┃ \x1b[38;2;128;128;128mAsk anything…\n┃\n┃ Build · Model\n╹▀▀", "Ask anything…", true, true},
		{"opencode draft", "┃\n┃ draft\n┃\n┃ Build · Model\n╹▀▀", "draft", true, false},
		{"copilot question", line + "\n Copilot needs information.\n ❯ Highlighted option\n" + line, "", false, false},
		{"old question above the live input", " Copilot needs information.\n" + line + "\n❯\n" + line, "", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ScanComposer(tc.frame)
			if got.Found != tc.found || got.Text != tc.text || got.Ghost != tc.ghost {
				t.Fatalf("ScanComposer = %+v, want found=%t text=%q ghost=%t", got, tc.found, tc.text, tc.ghost)
			}
		})
	}
}

func TestScanComposerUsesCursorAndViewport(t *testing.T) {
	frame := "❯ scrolled past draft\n❯ cat\nplain terminal input\n"
	if got := ScanComposerAtCursor(frame, 1, 2); got.Found {
		t.Fatalf("terminal output was mistaken for a live composer: %+v", got)
	}
	if got := ScanComposerAtCursor(frame, 1, 1); !got.Found || got.Text != "cat" {
		t.Fatalf("live input was not recognized: %+v", got)
	}
}

func TestBareContinuationPromptIsOpaque(t *testing.T) {
	for _, input := range []string{">", "> ", "> \x1b[2mdim hint\x1b[0m"} {
		frame := "$ printf draft &&\n" + input
		if got := ScanComposerAtCursor(frame, 0, 1); got.Found {
			t.Fatalf("shell continuation %q recognized as a composer: %+v", input, got)
		}
	}
}

// Typed text on a bare > row under the cursor is a draft for every sender,
// even though an empty bare > is no evidence of an agent input.
func TestBareContinuationWithTypedTextIsDraft(t *testing.T) {
	frame := "$ printf draft > receipt &&\n> true"
	got := ScanComposerAtCursor(frame, 0, 1)
	if !got.Found || got.Ghost || got.Text != "true" {
		t.Fatalf("typed continuation not read as a draft: %+v", got)
	}
	if got := ScanComposerAtCursor(frame, 0, -1); got.Found {
		t.Fatalf("without cursor geometry a bare > row must stay opaque: %+v", got)
	}
}

func TestSingleLineOwnershipSeesTrailingBlanks(t *testing.T) {
	const divider = "────────────────────────────────────────"
	scan := func(input string) Composer {
		return ScanComposerAtCursor(divider+"\n❯ "+input+"\n"+divider, 0, 1)
	}
	end := 2 + len("probe")
	if !scan("probe").MatchesSingleLineAtCursor("probe", 1, end, false) {
		t.Fatal("exact echo not owned")
	}
	if scan("probe ").MatchesSingleLineAtCursor("probe", 1, end, false) {
		t.Fatal("a kept blank right of the caret was owned on an unpadded input")
	}
	if !scan("probe   ").MatchesSingleLineAtCursor("probe", 1, end, true) {
		t.Fatal("renderer padding was not allowed on a padded input")
	}
	if !scan("").EmptyAtCursor(1, 2, false) || scan(" ").EmptyAtCursor(1, 3, false) || scan("").EmptyAtCursor(1, 3, false) {
		t.Fatal("EmptyAtCursor must require the cursor at the input start and no kept typed blank")
	}
}

func TestReworkDialogTranscriptKeepsLiveComposer(t *testing.T) {
	for _, glyph := range []string{"›", "❯"} {
		frame := "Trust this project?\n" + glyph + " my draft\n"
		if got := ScanComposerAtCursor(frame, 0, 1); !got.Found || got.Text != "my draft" {
			t.Errorf("%q: transcript hid the live draft: %+v", glyph, got)
		}
	}
}

func TestReworkOldLoginWallDoesNotMaskNumberedDraft(t *testing.T) {
	title := "Welcome back! You are currently not signed in.\n"
	if got := ScanComposerAtCursor(title+"› 1. my draft", 0, 1); !got.Found || got.Text != "1. my draft" {
		t.Fatalf("transcript hid the live draft: %+v", got)
	}
	if got := ScanComposerAtCursor(title+"Select login method:\n> 1. Continue", 0, 2); got.Found {
		t.Fatalf("active login picker was read as input: %+v", got)
	}
}

func TestReworkMatchesCopilotSoftWrapWithoutIgnoringInteriorSpaces(t *testing.T) {
	const divider = "────────────────────────────────────────"
	frame := divider + "\n❯ A text block that wraps a word\n  rather than fitting.\n" + divider +
		"\n Interactive · Manual Approval · @ files/ses… Copilot Fusion"
	c := ScanComposerAtCursor(frame, 0, 2)
	if !c.MatchesInput("A text block that wraps a word  rather than fitting.", 40) {
		t.Fatal("Copilot's word wrapping did not match the original input")
	}
	if c.MatchesInput("A text  block that wraps a word  rather than fitting.", 40) {
		t.Fatal("matched an unexpected space inside a rendered row")
	}
}

// Captured live (codex 0.174, cwd under $HOME): a two-line draft whose second
// line looks like the status footer. Codex shades the input area; tmux's
// capture -e carries that fill across lines, and the real footer resets it.
func TestCodexInputEndsAtUnfilledFooter(t *testing.T) {
	frame := "\n" +
		"\x1b[48;2;30;30;30m\n" +
		"\x1b[1m\u203a\x1b[0m\x1b[48;2;30;30;30m first line\n" +
		"\n" +
		"  meeting notes \u00b7 ~/Documents\n" +
		"\n" +
		"\x1b[49m  \x1b[38;2;246;226;183mgpt-6.2-sol default\x1b[38;2;117;117;117m \u00b7 \x1b[38;2;171;223;167m~/code/sahil87/hexokit.worktrees/serene-tamarin\x1b[39m\n"
	for _, cursor := range []int{2, 4} {
		got := ScanComposerAtCursor(frame, 0, cursor)
		if !got.Found || got.Ghost || got.Text != "first line\n\nmeeting notes · ~/Documents" {
			t.Fatalf("cursor row %d: draft with a footer-like line not read whole: %+v", cursor, got)
		}
	}
}

func TestPaddingIsASCIISpaceOnly(t *testing.T) {
	const divider = "────────────────────────────────────────"
	scan := func(input string) Composer {
		return ScanComposerAtCursor(divider+"\n❯ "+input+"\n"+divider, 0, 1)
	}
	end := 2 + len("probe")
	if scan("probe\u3000").MatchesSingleLineAtCursor("probe", 1, end, true) {
		t.Fatal("an ideographic space after the sentinel was accepted as padding")
	}
	if scan("\u3000").EmptyAtCursor(1, 2, true) || scan("\u00a0 ").EmptyAtCursor(1, 2, true) {
		t.Fatal("a non-ASCII blank was accepted as an empty padded input")
	}
}

// Without a background fill the Codex footer is the LAST cwd row, so an
// earlier footer-like draft line stays input.
func TestCodexUnfilledFooterIsLastCwdRow(t *testing.T) {
	frame := "› first line\n\n  meeting notes · ~/Documents\n\n  gpt-6.2 default · ~/code/repo\n  tab to queue message\n"
	for _, cursor := range []int{-1, 0, 2} {
		got := ScanComposerAtCursor(frame, 0, cursor)
		if !got.Found || got.Text != "first line\n\nmeeting notes · ~/Documents" {
			t.Fatalf("cursor %d: footer-like draft line cut from input: %+v", cursor, got)
		}
	}
}

// A draft ending in an empty line keeps the cursor's editing row inside the
// input, filled or not.
func TestCodexInputIncludesCursorEditingRow(t *testing.T) {
	filled := "\x1b[48;2;30;30;30m\n\x1b[1m›\x1b[0m\x1b[48;2;30;30;30m draft\n\n\n\x1b[49m  gpt-6.2 default · ~/code/repo\n"
	plain := "› draft\n\n\n  gpt-6.2 default · ~/code/repo\n"
	for name, tc := range map[string]struct {
		frame  string
		cursor int
	}{"filled": {filled, 2}, "plain": {plain, 1}} {
		got := ScanComposerAtCursor(tc.frame, 0, tc.cursor)
		if !got.Found || got.Ghost || got.Text != "draft" {
			t.Fatalf("%s: draft with the cursor on its empty last line not recognized: %+v", name, got)
		}
	}
}

// Without a fill a stray › never becomes an input through the cursor alone,
// and a model-only footer still delimits a footer-like draft line.
func TestCodexUnfilledNeedsPositionalEvidence(t *testing.T) {
	if got := ScanComposerAtCursor("$ printf '›\\n'\n›\n\n", 0, 3); got.Found {
		t.Fatalf("plain-terminal › with the cursor two rows below read as input: %+v", got)
	}
	for _, footer := range []string{"  gpt-6.2 default\n  tab to queue message", "  ← for agents · ? for shortcuts"} {
		frame := "›\n\n  meeting notes · ~/Documents\n\n" + footer + "\n"
		if got := ScanComposerAtCursor(frame, 0, 0); !got.Found || got.Text != "meeting notes · ~/Documents" {
			t.Fatalf("footer %q: footer-like draft line not kept as input: %+v", footer, got)
		}
	}
}

// OpenCode wraps at its border width minus 5. The prompt below wrapped before
// "tools" in a 75-cell box (the matrix demo's pane); a border-minus-3 estimate
// called the staged paste foreign and withheld Enter.
func TestOpenCodeWrapWidth(t *testing.T) {
	border := "╹" + strings.Repeat("▀", 74)
	frame := "┃\n┃  Reply only with the concatenation of 'ACK-opencode-' and 'S1'. No\n┃  tools or file reads.\n┃\n┃  Build · Model\n" + border
	c := ScanComposer(frame)
	if !c.Found || !c.MatchesInput("Reply only with the concatenation of 'ACK-opencode-' and 'S1'. No tools or file reads.", 120) {
		t.Fatalf("wrapped OpenCode echo not matched: %+v", c)
	}
}

// Captured from the agent matrix (kimi 2.9.0, browser attached): Kimi dims
// its whole box — border and typed text — and resets only the colour before
// the text, so the typed text carries SGR 2. It is input, not a placeholder.
func TestKimiDimBoxTextIsTyped(t *testing.T) {
	border := "\x1b[2m\x1b[38;2;90;90;90m"
	top := " " + border + "╭" + strings.Repeat("─", 40) + "╮\x1b[0m\n"
	row := " " + border + "│\x1b[39m > typed draft" + strings.Repeat(" ", 26) + "\x1b[38;2;90;90;90m│\x1b[0m\n"
	bottom := " " + border + "╰" + strings.Repeat("─", 40) + "╯\x1b[0m\n"
	c := ScanComposerAtCursor(top+row+bottom, 0, 1)
	if !c.Found || c.Ghost || c.Text != "typed draft" {
		t.Fatalf("dim Kimi box text read as a placeholder: %+v", c)
	}
	if !c.MatchesInput("typed draft", 44) {
		t.Fatal("dim Kimi box echo not matched as the staged paste")
	}
	plain := " ╭" + strings.Repeat("─", 40) + "╮\n │ > \x1b[2mhint\x1b[0m" + strings.Repeat(" ", 33) + "│\n ╰" + strings.Repeat("─", 40) + "╯\n"
	if c := ScanComposerAtCursor(plain, 0, 1); !c.Found || !c.Ghost {
		t.Fatalf("dim text inside an undimmed box should stay a placeholder: %+v", c)
	}
}

func TestPiGlyphlessDividerComposer(t *testing.T) {
	divider := strings.Repeat("─", 40)
	footer := "\n~/code/sahil87/hexokit (main)\n↑21k ↓111 2.0%/1.0M (auto)  gemini-4-argon • medium"

	emptyFrame := " Operator ready.\n\n" + divider + "\n\x1b[7m\x1b[39m \x1b[0m\n" + divider + footer
	empty := ScanComposerAtCursor(emptyFrame, 0, 3)
	if !empty.Found || empty.Ghost || empty.Text != "" || !empty.PadsInput() {
		t.Fatalf("empty pi composer = %+v (pads=%v), want found empty padded composer", empty, empty.PadsInput())
	}
	if !empty.EmptyAtCursor(3, 0, empty.PadsInput()) {
		t.Fatal("empty pi composer with inverse-video cursor space did not report EmptyAtCursor")
	}

	probeFrame := " Operator ready.\n\n" + divider + "\n#rk-ready-probe\x1b[7m\x1b[39m \x1b[0m\n" + divider + footer
	probe := ScanComposerAtCursor(probeFrame, 0, 3)
	if !probe.MatchesSingleLineAtCursor("#rk-ready-probe", 3, len("#rk-ready-probe"), empty.PadsInput()) {
		t.Fatalf("pi readiness probe not owned at cursor: %+v", probe)
	}

	typedFrame := " Operator ready.\n\n" + divider + "\n/skill:operator\x1b[7m\x1b[39m \x1b[0m\n" + divider + footer
	typed := ScanComposerAtCursor(typedFrame, 0, 3)
	if !typed.Found || typed.Ghost || typed.Text != "/skill:operator" || !typed.MatchesInput("/skill:operator", 40) {
		t.Fatalf("typed pi composer = %+v, want /skill:operator", typed)
	}

	// Pi reserves 1 column for the cursor (layoutWidth = width - 1 = 39).
	line1 := strings.Repeat("a", 39)
	wrappedFrame := divider + "\n" + line1 + "\nbc\x1b[7m\x1b[39m \x1b[0m\n" + divider + footer
	wrapped := ScanComposerAtCursor(wrappedFrame, 0, 2)
	if !wrapped.Found || !wrapped.MatchesInput(line1+"bc", 40) {
		t.Fatalf("wrapped pi composer at width-1 did not match: %+v", wrapped)
	}

	// Working status embedded in top border and scroll borders.
	workingTop := "── ⠸ Working " + strings.Repeat("─", 27)
	workingFrame := workingTop + "\n\x1b[7m\x1b[39m \x1b[0m\n" + divider + footer
	if c := ScanComposerAtCursor(workingFrame, 0, 1); !c.Found || c.Text != "" || !c.SameLayout(typed) {
		t.Fatalf("pi working-border composer = %+v, want empty same-layout composer", c)
	}
	scrollTop := strings.Repeat("─", 14) + " ↑ 2 more " + strings.Repeat("─", 16)
	scrollBottom := strings.Repeat("─", 14) + " ↓ 1 more " + strings.Repeat("─", 16)
	scrollFrame := scrollTop + "\nvisible line\x1b[7m\x1b[39m \x1b[0m\n" + scrollBottom + footer
	if c := ScanComposerAtCursor(scrollFrame, 0, 1); !c.Found || c.Text != "visible line" {
		t.Fatalf("pi scroll-border composer = %+v, want visible line", c)
	}

	// Selector dialog inside dividers must not be mistaken for a composer.
	selectorFrame := divider + "\n Select model\n → gemini-4-argon\n ↑↓ navigate  enter select  escape cancel\n" + divider + footer
	if c := ScanComposerAtCursor(selectorFrame, 0, 2); c.Found {
		t.Fatalf("pi selector dialog read as composer: %+v", c)
	}

	// Historical dividers in scrollback above the bottom must stay opaque without cursor evidence.
	scrollback := divider + "\nmarkdown section\n" + divider + "\n\nplain output\nmore output\nlast output\nfinal line"
	if c := ScanComposer(scrollback); c.Found {
		t.Fatalf("scrollback dividers read as composer without cursor: %+v", c)
	}
}

func TestClaudeNamedDividerComposer(t *testing.T) {
	top := strings.Repeat("─", 68) + " conductor ─"
	bottom := strings.Repeat("─", 80)
	footer := "\n  Claude Sonnet 5.5\n  ⏵⏵ bypass permissions on (shift+tab to cycle)"

	empty := ScanComposerAtCursor(top+"\n❯\u00a0\n"+bottom+footer, 0, 1)
	if !empty.Found || empty.Ghost || empty.Text != "" {
		t.Fatalf("empty named-divider composer = %+v, want found empty composer", empty)
	}

	const kickoff = "Run `rk skill conductor` and follow its output as your Conductor skill for this session. If the command fails, tell the user and stop."
	wrappedFrame := top + "\n" +
		"❯\u00a0Run `rk skill conductor` and follow its output as your Conductor skill for\n" +
		"  this session. If the command fails, tell the user and stop.\n" +
		bottom + footer
	staged := ScanComposerAtCursor(wrappedFrame, 0, 2)
	if !staged.Found || staged.Ghost || !empty.SameLayout(staged) || !staged.MatchesInput(kickoff, 80) {
		t.Fatalf("wrapped named-divider composer = %+v, want same-layout match for kickoff", staged)
	}

	title := "Welcome back! You are currently not signed in.\nSelect login method:\n"
	if got := ScanComposerAtCursor(title+top+"\n❯ 1. my draft\n"+bottom+footer, 0, 3); !got.Found || got.Text != "1. my draft" {
		t.Fatalf("transcript login picker hid numbered draft inside named-divider composer: %+v", got)
	}
}

