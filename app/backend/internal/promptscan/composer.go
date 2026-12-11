package promptscan

import (
	"encoding/json"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rivo/uniseg"
)

// Composer describes the visible input region in an attribute-preserving
// capture. Ghost identifies a renderer's suggestion or placeholder. Found
// distinguishes an empty input from a capture with no identified composer.
type Composer struct {
	Text      string `json:"text"`
	Ghost     bool   `json:"ghost"`
	Found     bool   `json:"-"`
	layout    composerLayout
	inputRows []string
	// rawRows keeps each input row untrimmed: blank cells tmux preserves
	// at the right edge are observable input unless the renderer pads.
	rawRows   []string
	inputRow  int
	inputCol  int
	wrapWidth int
	lastRow   int
}

// LastInputRow is the final row of an identified composer in the capture.
func (c Composer) LastInputRow() int { return c.lastRow }

// SameLayout reports whether both captures identify the same form of input.
func (c Composer) SameLayout(other Composer) bool {
	return c.Found && other.Found && c.layout == other.layout
}

type composerLayout uint8

const (
	glyphComposer composerLayout = iota
	boxComposer
	dividerComposer
	openCodeComposer
	codexComposer
)

// MarshalJSON renders an unfound composer as null.
func (c Composer) MarshalJSON() ([]byte, error) {
	if !c.Found {
		return []byte("null"), nil
	}
	type plain Composer
	return json.Marshal(plain(c))
}

// ScanComposer reads the bottom-most input region in an attribute-preserving
// capture. Bordered regions include continuation rows, even if a line of
// pasted text starts with a prompt glyph of its own.
func ScanComposer(escaped string) Composer {
	return ScanComposerAtCursor(escaped, 0, -1)
}

// ScanComposerAtCursor uses tmux's visible-row and cursor positions to
// distinguish the current input from prompt-like text elsewhere in the frame.
// A negative cursor row allows scanning frames without cursor metadata.
func ScanComposerAtCursor(escaped string, visibleStart, cursorRow int) Composer {
	// No fact set applied → no composer, whatever the layout parsers would
	// find. A set WITH glyphs absent (OpenCode only) still parses: the layout
	// parsers are engine structure, not glyph facts.
	if !composerFactsInstalled() {
		return Composer{}
	}
	lines := strings.Split(strings.TrimSuffix(escaped, "\n"), "\n")
	if visibleStart < 0 || visibleStart >= len(lines) || cursorRow >= len(lines) ||
		(cursorRow >= 0 && cursorRow < visibleStart) {
		return Composer{}
	}
	fills := lineFills(lines)[visibleStart:]
	lines = lines[visibleStart:]
	if cursorRow >= 0 {
		cursorRow -= visibleStart
	}
	rows := make([]composerRow, len(lines))
	for i, line := range lines {
		cells, attrs := stripEscapes(line)
		rows[i] = composerRow{text: string(cells), cells: cells, attrs: attrs, row: visibleStart + i, filled: fills[i]}
	}

	dialogEnd := lastDialogRow(rows)
	// A Kimi box whose first row is a prompt owns its continuation rows,
	// even when one of them quotes a dialog title.
	if dialogEnd >= 0 {
		for bottom := len(rows) - 1; bottom >= dialogEnd && bottom > 0; bottom-- {
			line := strings.TrimSpace(rows[bottom].text)
			if strings.HasPrefix(line, "╰─") {
				if c := scanBorderedComposer(rows[:bottom], true, false, false, cursorRow, utf8.RuneCountInString(line)); c.Found {
					c.lastRow += visibleStart
					return c
				}
			}
		}
		rows = rows[dialogEnd+1:]
		visibleStart += dialogEnd + 1
		if cursorRow >= 0 {
			if cursorRow <= dialogEnd {
				return Composer{}
			}
			cursorRow -= dialogEnd + 1
		}
	}
	for bottom := len(rows) - 1; bottom >= 0; bottom-- {
		switch line := strings.TrimSpace(rows[bottom].text); {
		case strings.HasPrefix(line, "╹▀"):
			if c := scanOpenCode(rows[:bottom], cursorRow, utf8.RuneCountInString(line)); c.Found {
				c.lastRow += visibleStart
				return c
			}
		case composerBottomDivider(line) || strings.HasPrefix(line, "╰─"):
			// At narrower widths Copilot truncates the files/sessions
			// shortcut in its composer footer.
			copilot := bottom+1 < len(rows) && strings.Contains(rows[bottom+1].text, " · @ files/ses")
			nearBottom := bottom >= len(rows)-3
			if c := scanBorderedComposer(rows[:bottom], strings.HasPrefix(line, "╰"), copilot, nearBottom, cursorRow, utf8.RuneCountInString(line)); c.Found {
				c.lastRow += visibleStart
				return c
			}
		}
	}

	for i := len(rows) - 1; i >= 0; i-- {
		row := rows[i]
		if strings.HasPrefix(row.text, "›") && !row.attrs[0].dim {
			if start, ok := row.prompt(); ok {
				rest := codexContinuation(row, rows[i+1:], cursorRow-(i+1))
				if cursorRow >= 0 && (cursorRow < i || cursorRow > i+len(rest)) {
					continue
				}
				contents := []composerRow{row.afterPrompt(start)}
				for _, continuation := range rest {
					contents = append(contents, continuation.afterIndent(2))
				}
				c := readComposer(contents)
				c.layout = codexComposer
				c.lastRow = visibleStart + i + len(rest)
				return c
			}
		}
	}
	for i := len(rows) - 1; i >= 0; i-- {
		if cursorRow >= 0 && i != cursorRow {
			continue
		}
		row := rows[i]
		if start, ok := row.prompt(); ok {
			line := strings.TrimSpace(row.text)
			// Gemini also draws a single row with two side borders.
			sideBorders := strings.HasPrefix(line, "│") && strings.HasSuffix(line, "│")
			glyph := row.cells[start-1]
			if glyph == '›' && row.attrs[start-1].dim {
				continue
			}
			content := row.afterPrompt(start)
			if glyph == '>' && !sideBorders {
				// A bare > is also the shell continuation prompt. Typed text on
				// the cursor row is a draft for every sender, but an empty or
				// dim one is no evidence of an agent input, so it stays
				// unrecognized (unattended senders hold).
				c := readComposer([]composerRow{content})
				if cursorRow < 0 || c.Text == "" || c.Ghost {
					continue
				}
				c.lastRow = visibleStart + i
				return c
			}
			if strings.HasPrefix(line, "│") {
				content = content.withoutRightBorder()
			}
			c := readComposer([]composerRow{content})
			c.lastRow = visibleStart + i
			return c
		}
	}
	return Composer{}
}

// A dialog title can also appear in the transcript. Treat it as a dialog
// only when it belongs to a bordered region or has visible menu controls.
func lastDialogRow(rows []composerRow) int {
	for i := len(rows) - 1; i >= 0; i-- {
		line := strings.TrimSpace(rows[i].text)
		switch strings.TrimSpace(strings.Trim(line, "│")) {
		case "Copilot needs information.", "Confirm folder trust",
			"Welcome back! You are currently not signed in.", "Trust this project?":
		default:
			continue
		}
		loginTitle := strings.Contains(line, "You are currently not signed in.")
		loginPicker := false
		bordered := strings.HasPrefix(line, "│") ||
			(i > 0 && composerDivider(strings.TrimSpace(rows[i-1].text)))
		for j := i + 1; j < len(rows); j++ {
			content := strings.TrimSpace(strings.Trim(strings.TrimSpace(rows[j].text), "│"))
			if bordered && (composerDivider(content) || strings.HasPrefix(content, "╰─")) {
				return j
			}
			if selectorHint(content) {
				return j
			}
			if loginTitle && content == "Select login method:" {
				loginPicker = true
			}
			if start, ok := rows[j].prompt(); ok && !bordered {
				option := strings.TrimSpace(rows[j].after(start).text)
				if loginPicker && len(option) > 2 && option[0] >= '0' && option[0] <= '9' &&
					(option[1] == '.' || option[1] == ')') {
					return j
				}
				break
			}
			if composerDivider(content) || strings.HasPrefix(content, "╭─") {
				break
			}
		}
	}
	return -1
}

type composerRow struct {
	text  string
	cells []rune
	attrs []cellAttr
	row   int
	col   int
	// filled reports a background fill on the row (see lineFills).
	filled bool
}

func (r composerRow) after(start int) composerRow {
	return r.slice(start, len(r.cells))
}

func (r composerRow) afterPrompt(start int) composerRow {
	if start < len(r.cells) && unicode.IsSpace(r.cells[start]) {
		start++
	}
	return r.after(start)
}

func (r composerRow) afterIndent(width int) composerRow {
	for n := 0; n < width && n < len(r.cells); n++ {
		if r.cells[n] != ' ' {
			return r
		}
	}
	return r.after(min(width, len(r.cells)))
}

func (r composerRow) slice(start, end int) composerRow {
	return composerRow{
		text: string(r.cells[start:end]), cells: r.cells[start:end], attrs: r.attrs[start:end],
		row: r.row, col: r.col + uniseg.StringWidth(string(r.cells[:start])),
	}
}

func (r composerRow) withoutRightBorder() composerRow {
	for i := len(r.cells) - 1; i >= 0; i-- {
		if unicode.IsSpace(r.cells[i]) {
			continue
		}
		if r.cells[i] == '│' {
			return r.slice(0, i)
		}
		break
	}
	return r
}

func (r composerRow) insideLeftBorder() composerRow {
	for i, ch := range r.cells {
		if unicode.IsSpace(ch) {
			continue
		}
		if ch == '│' || ch == '┃' {
			return r.after(i + 1)
		}
		break
	}
	return r
}

func (r composerRow) prompt() (int, bool) {
	for i, ch := range r.cells {
		if composerPadding(ch) {
			continue
		}
		if isComposerGlyph(ch) && (i+1 == len(r.cells) || unicode.IsSpace(r.cells[i+1])) {
			return i + 1, true
		}
		break
	}
	return 0, false
}

// leftBorderDim reports whether a boxed row's left border glyph is dim.
func leftBorderDim(r composerRow) bool {
	for i, ch := range r.cells {
		if ch == '│' || ch == '┃' {
			return r.attrs[i].dim
		}
		if !unicode.IsSpace(ch) {
			return false
		}
	}
	return false
}

func composerDivider(s string) bool {
	return len(s) >= 24 && strings.Trim(s, "─") == ""
}

func composerBottomDivider(s string) bool {
	return composerDivider(s) || scrollDivider(s, "↓")
}

func composerTopDivider(s string, width int) bool {
	return composerDivider(s) || scrollDivider(s, "↑") || statusDivider(s, width)
}

func scrollDivider(s, arrow string) bool {
	if len(s) < 24 || !strings.HasPrefix(s, "───") || !strings.HasSuffix(s, "───") {
		return false
	}
	before, after, ok := strings.Cut(s, " "+arrow+" ")
	if !ok || strings.Trim(before, "─") != "" {
		return false
	}
	digits, tail, ok := strings.Cut(after, " more ")
	if !ok || digits == "" || strings.Trim(tail, "─") != "" {
		return false
	}
	for _, r := range digits {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func statusDivider(s string, width int) bool {
	return width >= 8 && utf8.RuneCountInString(s) == width &&
		strings.HasPrefix(s, "── ") && strings.HasSuffix(s, "───")
}

func selectorHint(s string) bool {
	return (strings.Contains(s, "↑/↓") || strings.Contains(s, "↑↓")) &&
		(strings.Contains(s, "select") || strings.Contains(s, "navigate"))
}

func selectorRows(rows []composerRow) bool {
	for _, row := range rows {
		if selectorHint(row.text) {
			return true
		}
	}
	return false
}

func scanBorderedComposer(rows []composerRow, boxed, copilot, nearBottom bool, cursorRow, width int) Composer {
	if cursorRow >= len(rows) {
		return Composer{}
	}
	for top := len(rows) - 2; top >= 0; top-- {
		line := strings.TrimSpace(rows[top].text)
		if (boxed && strings.HasPrefix(line, "╭─")) || (!boxed && composerTopDivider(line, width)) {
			if cursorRow >= 0 && cursorRow <= top {
				break
			}
			first := rows[top+1]
			if start, ok := first.prompt(); ok && (boxed || composerDivider(line)) {
				contents := []composerRow{first.afterPrompt(start)}
				if boxed {
					contents[0] = contents[0].withoutRightBorder()
					for _, row := range rows[top+2:] {
						contents = append(contents, row.insideLeftBorder().withoutRightBorder().afterIndent(3))
					}
					c := readComposer(contents)
					if c.Ghost && leftBorderDim(first) {
						// Kimi dims its whole box (border and text) while the
						// pane is unfocused, so dim text inside a dim border
						// says nothing about a placeholder. Read it as typed:
						// at worst a placeholder is refused, never a draft sent.
						c.Ghost = false
					}
					c.layout = boxComposer
					c.wrapWidth = width - 5
					c.lastRow = len(rows) - 1
					return c
				}
				for _, row := range rows[top+2:] {
					contents = append(contents, row.afterIndent(2))
				}
				c := readComposer(contents)
				c.layout = dividerComposer
				c.wrapWidth = width - 2
				c.lastRow = len(rows) - 1
				switch {
				case first.cells[start-1] == '›':
					// Bordered Codex leaves one column for the cursor.
					c.wrapWidth--
				case copilot || (top > 0 && strings.Contains(rows[top-1].text, "Run on: ")):
					// Copilot reserves four more columns inside the dividers.
					c.wrapWidth -= 4
				}
				return c
			}
			if !boxed && !selectorRows(rows[top+1:]) && (cursorRow >= 0 || nearBottom || !composerDivider(line)) {
				c := readComposer(rows[top+1:])
				c.layout = dividerComposer
				c.wrapWidth = width - 1
				c.lastRow = len(rows) - 1
				return c
			}
			break
		}
	}
	return Composer{}
}

func scanOpenCode(rows []composerRow, cursorRow, width int) Composer {
	// OpenCode uses a heavy left border and a half-block bottom border.
	// The last bordered row is its mode/model footer. The default theme uses
	// a grey placeholder, while typed text uses the normal foreground.
	if len(rows) < 2 || !strings.HasPrefix(strings.TrimSpace(rows[len(rows)-1].text), "┃") {
		return Composer{}
	}
	end := len(rows) - 1
	start := end
	for start > 0 && strings.HasPrefix(strings.TrimSpace(rows[start-1].text), "┃") {
		start--
	}
	if start == end || (cursorRow >= 0 && (cursorRow < start || cursorRow >= end)) {
		return Composer{}
	}
	contents := make([]composerRow, 0, end-start)
	for i, row := range rows[start:end] {
		input := row.insideLeftBorder().afterIndent(2)
		if (i == 0 || i == end-start-1) && strings.TrimSpace(input.text) == "" {
			continue // the OpenCode input has an empty padding row on either side
		}
		contents = append(contents, input)
	}
	c := readComposer(contents)
	c.layout = openCodeComposer
	// Measured live (opencode 2.4.4, panes 80/100/120 wide): text wraps at
	// the bottom border's width minus 5 — the ┃, two padding cells on the
	// left and two on the right.
	c.wrapWidth = width - 5
	c.lastRow = end - 1
	if c.Text != "" && !c.Ghost {
		c.Ghost = openCodeGhost(contents)
	}
	return c
}

func openCodeGhost(rows []composerRow) bool {
	for _, row := range rows {
		for i, ch := range row.cells {
			if !unicode.IsSpace(ch) && !row.attrs[i].openCodePlaceholder {
				return false
			}
		}
	}
	return true
}

// codexContinuation returns the rows that continue a Codex input. Codex
// shades its whole input area with a background fill, so when the prompt row
// is filled the input ends at the first unfilled row (the status footer) and
// extends to the cursor's editing row (cursor is relative to rows; negative
// when unknown). Without a fill the footer is delimited by position alone —
// the trailing group of non-empty rows after the last blank row, whatever it
// says — and the input is everything above that blank row. With no blank row
// every indented row is input (reading more as input only makes a draft more
// likely to be refused). Without the fill the cursor extends the input only
// to the empty row directly below it and above a found footer, never across
// blank rows: a stray › in a plain terminal is not an input.
func codexContinuation(prompt composerRow, rows []composerRow, cursor int) []composerRow {
	end := 0
	if prompt.filled {
		for i, row := range rows {
			if !row.filled {
				break
			}
			if strings.TrimSpace(row.text) != "" || i == cursor {
				end = i + 1
			}
		}
		return rows[:end]
	}
	block := len(rows)
	for i, row := range rows {
		if row.text != "" && !strings.HasPrefix(row.text, "  ") {
			block = i
			break
		}
	}
	last := -1
	for i := block - 1; i >= 0; i-- {
		if strings.TrimSpace(rows[i].text) != "" {
			last = i
			break
		}
	}
	input := last + 1
	for i := last - 1; i >= 0; i-- {
		if strings.TrimSpace(rows[i].text) == "" {
			input = i
			break
		}
	}
	for i := 0; i < input; i++ {
		if strings.TrimSpace(rows[i].text) != "" {
			end = i + 1
		}
	}
	// A draft ending in a newline leaves the cursor on the empty row right
	// below it; that row is input only when a footer was found below it.
	if cursor == end && cursor < input {
		end++
	}
	return rows[:end]
}

func readComposer(rows []composerRow) Composer {
	var lines []string
	var attrs []cellAttr
	var cells []rune
	input := make([]string, 0, len(rows))
	raw := make([]string, 0, len(rows))
	for _, row := range rows {
		input = append(input, strings.TrimRight(row.text, " "))
		raw = append(raw, row.text)
		start, end := 0, len(row.cells)
		for start < end && unicode.IsSpace(row.cells[start]) {
			start++
		}
		for end > start && unicode.IsSpace(row.cells[end-1]) {
			end--
		}
		lines = append(lines, string(row.cells[start:end]))
		cells = append(cells, row.cells[start:end]...)
		attrs = append(attrs, row.attrs[start:end]...)
	}
	text := strings.TrimSpace(strings.Join(lines, "\n"))
	composer := Composer{Text: text, Ghost: text != "" && allDim(attrs, cells), Found: true, inputRows: input, rawRows: raw}
	if len(rows) == 1 {
		composer.inputRow = rows[0].row
		composer.inputCol = rows[0].col
	}
	return composer
}

// PadsInput reports that this single-row input carries blank cells tmux
// keeps at its right edge (a fill colour or a right border). Padding is the
// ASCII space only: any other blank (U+3000, NBSP) is typed input. Read it from a
// frame with no staged text: only there is a trailing blank known to be the
// renderer's rather than typed input.
func (c Composer) PadsInput() bool {
	return c.Found && len(c.rawRows) == 1 && strings.HasSuffix(c.rawRows[0], " ")
}

// MatchesSingleLineAtCursor checks that the input holds exactly source with
// the cursor right after it. A cursor beyond source detects typed spaces tmux
// trims; trailing blanks it keeps are typed input unless pads (PadsInput of
// the pre-paste frame) says the renderer draws them.
func (c Composer) MatchesSingleLineAtCursor(source string, cursorRow, cursorColumn int, pads bool) bool {
	if !c.Found || c.Ghost || len(c.rawRows) != 1 {
		return false
	}
	rest, ok := strings.CutPrefix(c.rawRows[0], source)
	if !ok || (rest != "" && !(pads && strings.Trim(rest, " ") == "")) {
		return false
	}
	return cursorRow == c.inputRow && cursorColumn == c.inputCol+uniseg.StringWidth(source)
}

// EmptyAtCursor checks that a single-row input is empty (or shows only the
// renderer's placeholder) with the cursor at its start, so a space typed into
// it is never mistaken for an empty input.
func (c Composer) EmptyAtCursor(cursorRow, cursorColumn int, pads bool) bool {
	if !c.Found || len(c.rawRows) != 1 || cursorRow != c.inputRow || cursorColumn != c.inputCol {
		return false
	}
	return c.Ghost || c.rawRows[0] == "" || (pads && strings.Trim(c.rawRows[0], " ") == "")
}

// MatchesInput compares the input cells with the source, accounting for a
// renderer's right padding and for line breaks introduced by wrapping.
func (c Composer) MatchesInput(source string, paneWidth int) bool {
	if !c.Found || c.Ghost || c.Text == "" {
		return false
	}
	width := c.wrapWidth
	if c.layout == codexComposer {
		width = paneWidth - 2
	}
	offsets := map[int]bool{0: true}
	for i, row := range c.inputRows {
		next := make(map[int]bool)
		for offset := range offsets {
			rest, ok := strings.CutPrefix(source[offset:], row)
			if !ok {
				continue
			}
			if i == len(c.inputRows)-1 {
				// tmux strips right-edge blank cells, including trailing spaces.
				if strings.TrimRight(rest, " ") == "" {
					return true
				}
				continue
			}
			at := offset + len(row)
			word := strings.TrimLeft(rest, " ")
			gap := len(rest) - len(word)
			if strings.HasPrefix(word, "\n") {
				// tmux also drops right-edge blanks before a hard break.
				next[at+gap+1] = true
			}
			if width <= 0 || rest == "" {
				continue
			}
			room := width - uniseg.StringWidth(row)
			_, _, cells, _ := uniseg.FirstGraphemeClusterInString(rest, -1)
			if room <= 0 || cells > room {
				next[at] = true
			}
			if gap > 0 && len(word) > 0 {
				end := strings.IndexFunc(word, unicode.IsSpace)
				if end >= 0 {
					word = word[:end]
				}
				// Word wrap omits the inter-word spacing only when the
				// next word and its separator cannot fit on this row.
				if gap+uniseg.StringWidth(word) > room {
					next[at+gap] = true
				}
			}
		}
		offsets = next
	}
	return false
}

// composerPadding is whitespace or a box-drawing border rune.
func composerPadding(r rune) bool {
	return unicode.IsSpace(r) || (r >= 0x2500 && r <= 0x257F)
}

// allDim reports that at least one rune is dim and every non-space rune is,
// allowing one non-dim rune that carries the inverse attribute — the
// harness's drawn cursor, which tmux renders as an inverse cell over the
// first suggestion character. A lone typed character under that cursor has
// no dim rune at all and is not ghost.
func allDim(attrs []cellAttr, text []rune) bool {
	cursorSeen, dimSeen := false, false
	for i, r := range text {
		if unicode.IsSpace(r) {
			continue
		}
		if attrs[i].dim {
			dimSeen = true
			continue
		}
		if attrs[i].inverse && !cursorSeen {
			cursorSeen = true
			continue
		}
		return false
	}
	return dimSeen
}

// cellAttr is the attribute state under one visible rune.
type cellAttr struct{ dim, inverse, openCodePlaceholder bool }

// stripEscapes removes escape sequences from one line, returning its visible
// runes and the attribute state under each. A CSI sequence (`ESC [`,
// parameter bytes 0x30–0x3F, intermediate bytes 0x20–0x2F, one final byte
// 0x40–0x7E) is consumed whole and applied only when its final byte is `m`;
// an OSC (`ESC ]` … BEL or `ESC \`) is consumed whole; a charset designation
// (`ESC ( x`, `ESC ) x`) is consumed and `ESC ( 0` / SO select the
// line-drawing set, under which visible runes are dropped until `ESC ( B` /
// SI (tmux emits box borders as `SO lqk SI`); other control characters are
// dropped; any other ESC pair is dropped. SGR parameters: 0 resets, 2 sets dim, 22 clears it, 7 sets
// inverse, 27 clears it; a 38/48/58 colour selector consumes its
// sub-parameters (5;n or 2;r;g;b, or the colon form inside one parameter) so a
// colour index never reads as an attribute.
func stripEscapes(line string) (plain []rune, attrs []cellAttr) {
	runes := []rune(line)
	var state cellAttr
	lineDrawing := false
	for i := 0; i < len(runes); i++ {
		if runes[i] != 0x1b || i+1 >= len(runes) {
			switch {
			case runes[i] == 0x0e:
				lineDrawing = true
			case runes[i] == 0x0f:
				lineDrawing = false
			case runes[i] < 0x20 || runes[i] == 0x7f || lineDrawing:
			default:
				plain = append(plain, runes[i])
				attrs = append(attrs, state)
			}
			continue
		}
		switch runes[i+1] {
		case '(', ')':
			if i+2 < len(runes) {
				lineDrawing = runes[i+2] == '0'
			}
			i += 2
		case '[':
			j := i + 2
			for j < len(runes) && runes[j] >= 0x30 && runes[j] <= 0x3F {
				j++
			}
			params := string(runes[i+2 : j])
			for j < len(runes) && runes[j] >= 0x20 && runes[j] <= 0x2F {
				j++
			}
			if j < len(runes) && runes[j] == 'm' {
				state = applySGR(params, state)
			}
			i = j
		case ']':
			j := i + 2
			for j < len(runes) && runes[j] != 0x07 && !(runes[j] == 0x1b && j+1 < len(runes) && runes[j+1] == '\\') {
				j++
			}
			if j < len(runes) && runes[j] == 0x1b {
				j++
			}
			i = j
		default:
			i++
		}
	}
	return plain, attrs
}

// lineFills tracks the SGR background across the whole capture — tmux's
// capture -e emits attribute changes only, so a fill set on one line carries
// into the next — and reports per line whether it is drawn on a fill: any
// visible cell on a background colour, or for a line without visible cells,
// a fill still in effect at its end.
func lineFills(lines []string) []bool {
	fills := make([]bool, len(lines))
	fill := false
	for i, line := range lines {
		runes := []rune(line)
		visible, filledCell := false, false
		for j := 0; j < len(runes); j++ {
			if runes[j] == 0x1b && j+1 < len(runes) && runes[j+1] == '[' {
				k := j + 2
				for k < len(runes) && runes[k] >= 0x30 && runes[k] <= 0x3F {
					k++
				}
				params := string(runes[j+2 : k])
				for k < len(runes) && runes[k] >= 0x20 && runes[k] <= 0x2F {
					k++
				}
				if k < len(runes) && runes[k] == 'm' {
					fill = applyFill(params, fill)
				}
				j = k
				continue
			}
			if runes[j] < 0x20 || runes[j] == 0x7f {
				continue
			}
			visible = true
			filledCell = filledCell || fill
		}
		fills[i] = filledCell || (!visible && fill)
	}
	return fills
}

// applyFill folds one SGR parameter list into the background-fill state.
func applyFill(params string, fill bool) bool {
	parts := strings.Split(params, ";")
	for k := 0; k < len(parts); k++ {
		head, _, colon := strings.Cut(parts[k], ":")
		switch head {
		case "", "0", "49":
			fill = false
		case "38", "58":
			if !colon && k+1 < len(parts) {
				switch parts[k+1] {
				case "5":
					k += 2
				case "2":
					k += 4
				}
			}
		case "48":
			fill = true
			if !colon && k+1 < len(parts) {
				switch parts[k+1] {
				case "5":
					k += 2
				case "2":
					k += 4
				}
			}
		default:
			if n, err := strconv.Atoi(head); err == nil && ((n >= 40 && n <= 47) || (n >= 100 && n <= 107)) {
				fill = true
			}
		}
	}
	return fill
}

// applySGR folds one SGR parameter list into the attribute state.
func applySGR(params string, state cellAttr) cellAttr {
	parts := strings.Split(params, ";")
	for k := 0; k < len(parts); k++ {
		head, sub, colon := strings.Cut(parts[k], ":")
		switch head {
		case "", "0":
			state = cellAttr{}
		case "2":
			state.dim = true
		case "22":
			state.dim = false
		case "7":
			state.inverse = true
		case "27":
			state.inverse = false
		case "39":
			state.openCodePlaceholder = false
		case "38", "48", "58":
			if head == "38" {
				state.openCodePlaceholder = !colon && k+4 < len(parts) &&
					parts[k+1] == "2" && parts[k+2] == "128" && parts[k+3] == "128" && parts[k+4] == "128"
			}
			if colon {
				_ = sub // colon form carries its sub-parameters in this token
				continue
			}
			if k+1 < len(parts) {
				switch parts[k+1] {
				case "5":
					k += 2
				case "2":
					k += 4
				}
			}
		}
	}
	return state
}
