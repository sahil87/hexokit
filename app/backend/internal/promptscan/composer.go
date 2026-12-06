package promptscan

import (
	"encoding/json"
	"strings"
	"unicode"
)

// Composer describes the visible input region in an attribute-preserving
// capture. Ghost identifies a renderer's suggestion or placeholder. Found
// distinguishes an empty input from a capture with no identified composer.
type Composer struct {
	Text   string `json:"text"`
	Ghost  bool   `json:"ghost"`
	Found  bool   `json:"-"`
	layout composerLayout
}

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
	lines := strings.Split(strings.TrimSuffix(escaped, "\n"), "\n")
	if visibleStart < 0 || visibleStart >= len(lines) || cursorRow >= len(lines) ||
		(cursorRow >= 0 && cursorRow < visibleStart) {
		return Composer{}
	}
	lines = lines[visibleStart:]
	if cursorRow >= 0 {
		cursorRow -= visibleStart
	}
	rows := make([]composerRow, len(lines))
	for i, line := range lines {
		cells, attrs := stripEscapes(line)
		rows[i] = composerRow{string(cells), cells, attrs}
	}

	for bottom := len(rows) - 1; bottom >= 0; bottom-- {
		line := strings.TrimSpace(rows[bottom].text)
		switch strings.TrimSpace(strings.Trim(line, "│")) {
		case "Copilot needs information.", "Confirm folder trust",
			"Welcome back! You are currently not signed in.", "Trust this project?":
			return Composer{}
		}
		switch {
		case strings.HasPrefix(line, "╹▀"):
			if c := scanOpenCode(rows[:bottom], cursorRow); c.Found {
				return c
			}
		case composerDivider(line) || strings.HasPrefix(line, "╰─"):
			if c := scanBorderedComposer(rows[:bottom], strings.HasPrefix(line, "╰"), cursorRow); c.Found {
				return c
			}
		}
	}

	for i := len(rows) - 1; i >= 0; i-- {
		row := rows[i]
		if strings.HasPrefix(row.text, "›") && !row.attrs[0].dim {
			if start, ok := row.prompt(); ok {
				rest := codexContinuation(rows[i+1:])
				if cursorRow >= 0 && (cursorRow < i || cursorRow > i+len(rest)) {
					continue
				}
				c := readComposer(append([]composerRow{row.after(start)}, rest...))
				c.layout = codexComposer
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
			if row.cells[start-1] == '›' && row.attrs[start-1].dim {
				continue
			}
			content := row.after(start)
			if strings.HasPrefix(strings.TrimSpace(row.text), "│") {
				content = content.withoutRightBorder()
			}
			return readComposer([]composerRow{content})
		}
	}
	return Composer{}
}

type composerRow struct {
	text  string
	cells []rune
	attrs []cellAttr
}

func (r composerRow) after(start int) composerRow {
	return r.slice(start, len(r.cells))
}

func (r composerRow) slice(start, end int) composerRow {
	return composerRow{string(r.cells[start:end]), r.cells[start:end], r.attrs[start:end]}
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
		if strings.ContainsRune("❯›>", ch) && (i+1 == len(r.cells) || unicode.IsSpace(r.cells[i+1])) {
			return i + 1, true
		}
		break
	}
	return 0, false
}

func composerDivider(s string) bool {
	return len(s) >= 24 && strings.Trim(s, "─") == ""
}

func scanBorderedComposer(rows []composerRow, boxed bool, cursorRow int) Composer {
	if cursorRow >= len(rows) {
		return Composer{}
	}
	for top := len(rows) - 2; top >= 0; top-- {
		line := strings.TrimSpace(rows[top].text)
		if (boxed && strings.HasPrefix(line, "╭─")) || (!boxed && composerDivider(line)) {
			if cursorRow >= 0 && cursorRow <= top {
				break
			}
			first := rows[top+1]
			if start, ok := first.prompt(); ok {
				contents := []composerRow{first.after(start)}
				if boxed {
					contents[0] = contents[0].withoutRightBorder()
					for _, row := range rows[top+2:] {
						contents = append(contents, row.insideLeftBorder().withoutRightBorder())
					}
					c := readComposer(contents)
					c.layout = boxComposer
					return c
				}
				c := readComposer(append(contents, rows[top+2:]...))
				c.layout = dividerComposer
				return c
			}
			break
		}
	}
	return Composer{}
}

func scanOpenCode(rows []composerRow, cursorRow int) Composer {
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
	for _, row := range rows[start:end] {
		contents = append(contents, row.insideLeftBorder())
	}
	c := readComposer(contents)
	c.layout = openCodeComposer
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

func codexContinuation(rows []composerRow) []composerRow {
	end := 0
	for i, row := range rows {
		if row.text == "" {
			continue
		}
		if !strings.HasPrefix(row.text, "  ") || strings.Contains(row.text, " · /") ||
			strings.HasPrefix(row.text, "  ← for agents") {
			break
		}
		end = i + 1
	}
	return rows[:end]
}

func readComposer(rows []composerRow) Composer {
	var lines []string
	var attrs []cellAttr
	var cells []rune
	for _, row := range rows {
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
	return Composer{Text: text, Ghost: text != "" && allDim(attrs, cells), Found: true}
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
