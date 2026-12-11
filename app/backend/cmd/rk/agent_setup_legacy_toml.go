package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// agent_setup_legacy_toml.go — the line-level TOML reading the Kimi legacy
// cleanup needs: which lines start inside a multiline string or an open
// array/inline table, every string value decoded, and key/value lines split
// at their "=". It is no TOML parser: the cleanup removes whole lines and
// keeps every other byte, so it only needs to know what each line is. It goes
// with agent_setup_legacy.go and is deleted with it.

// errLegacyTOML marks a Kimi config whose strings, brackets or lines the scan
// cannot follow: a string with no end, an invalid escape, an unbalanced
// bracket, or a line that is neither a key, a header nor a comment. Kimi
// itself would reject such a file, so nothing in it is judged.
var errLegacyTOML = errors.New("the file's TOML cannot be followed safely")

// TOML string states the scan carries from line to line.
const (
	tomlNoString = iota
	tomlMultilineBasic
	tomlMultilineLiteral
)

// tomlLineState is what the scan knows about where a line starts.
type tomlLineState struct {
	// inString: the line starts inside a multiline string, so it is string
	// content (a continuation of the line that opened it), never a comment,
	// header or key.
	inString bool
	// depth is the count of open [ and { at the line's start, outside strings
	// and comments; a line starting above 0 continues an array or inline table.
	depth int
}

// continuation reports a line that belongs to the key/value line above it.
func (s tomlLineState) continuation() bool { return s.inString || s.depth > 0 }

// tomlString is one decoded string; key marks a quoted key (followed by "="
// or "."), which is a name rather than a value.
type tomlString struct {
	value string
	key   bool
}

// tomlPos is where a string's opening quote sits.
type tomlPos struct{ line, col int }

// tomlScan is one pass over a TOML file's lines.
type tomlScan struct {
	lines   []tomlLineState
	strings map[tomlPos]tomlString
	// order lists every string's position in file order.
	order []tomlPos
}

// stringAt returns the string value whose opening quote is at line, col.
func (sc tomlScan) stringAt(line, col int) (tomlString, bool) {
	s, ok := sc.strings[tomlPos{line, col}]
	return s, ok
}

// scanTOML follows strings, comments and brackets across lines. A string the
// scan cannot close or decode, or a bracket left unbalanced or closed by the
// wrong kind, is errLegacyTOML: the file is refused rather than guessed at.
func scanTOML(lines []string) (tomlScan, error) {
	sc := tomlScan{lines: make([]tomlLineState, len(lines)), strings: map[tomlPos]tomlString{}}
	state := tomlNoString
	var brackets []byte // the closer each open [ or { expects
	var open tomlPos
	var raw strings.Builder
	fail := func(n int, format string, args ...any) (tomlScan, error) {
		return tomlScan{}, fmt.Errorf("%w: line %d: %s", errLegacyTOML, n+1, fmt.Sprintf(format, args...))
	}
	add := func(at tomlPos, s tomlString) {
		sc.strings[at] = s
		sc.order = append(sc.order, at)
	}
	for n, line := range lines {
		sc.lines[n] = tomlLineState{inString: state != tomlNoString, depth: len(brackets)}
		if state != tomlNoString {
			raw.WriteByte('\n')
		}
		for i := 0; i < len(line); {
			if state != tomlNoString {
				basic := state == tomlMultilineBasic
				quote := byte('\'')
				if basic {
					quote = '"'
				}
				end, closed, err := findTOMLMultilineClose(line, i, quote, basic)
				if err != nil {
					return fail(n, "%v", err)
				}
				if !closed {
					raw.WriteString(line[i:])
					break
				}
				raw.WriteString(line[i : end-3])
				v, err := decodeTOMLMultiline(raw.String(), basic)
				if err != nil {
					return fail(open.line, "%v", err)
				}
				add(open, tomlString{value: v})
				state, i = tomlNoString, end
				continue
			}
			switch c := line[i]; c {
			case '#':
				i = len(line)
			case '"', '\'':
				basic := c == '"'
				if strings.HasPrefix(line[i:], strings.Repeat(string(c), 3)) {
					state = tomlMultilineLiteral
					if basic {
						state = tomlMultilineBasic
					}
					open = tomlPos{n, i}
					raw.Reset()
					i += 3
					continue
				}
				end := findTOMLQuote(line, i+1, string(c), basic)
				if end < 0 {
					return fail(n, "a string has no end on its line")
				}
				v := line[i+1 : end]
				if basic {
					var err error
					if v, err = decodeTOMLBasic(v, false); err != nil {
						return fail(n, "%v", err)
					}
				}
				next := skipTOMLSpace(line, end+1)
				key := next < len(line) && (line[next] == '=' || line[next] == '.')
				add(tomlPos{n, i}, tomlString{value: v, key: key})
				i = end + 1
			case '[':
				brackets = append(brackets, ']')
				i++
			case '{':
				brackets = append(brackets, '}')
				i++
			case ']', '}':
				if len(brackets) == 0 || brackets[len(brackets)-1] != c {
					return fail(n, "a closing %q does not match an open bracket", c)
				}
				brackets = brackets[:len(brackets)-1]
				i++
			default:
				i++
			}
		}
	}
	if state != tomlNoString {
		return fail(open.line, "a multiline string has no end")
	}
	if len(brackets) != 0 {
		return fail(len(lines)-1, "an array or inline table is never closed")
	}
	return sc, nil
}

// findTOMLQuote returns the index of the first unescaped delimiter at or after
// start, or -1. A backslash escapes the next byte in a basic string.
func findTOMLQuote(line string, start int, delim string, escapes bool) int {
	for i := start; i+len(delim) <= len(line); i++ {
		if escapes && line[i] == '\\' {
			i++
			continue
		}
		if strings.HasPrefix(line[i:], delim) {
			return i
		}
	}
	return -1
}

// findTOMLMultilineClose scans one line for the close of a multiline string,
// from start. Per TOML the content may end with one or two delimiter
// characters, so the closing run is three, four or five quotes: the last three
// are the delimiter. A run of six or more cannot close a valid string. end is
// the index just past the run. A backslash escapes the next byte in a basic
// string.
func findTOMLMultilineClose(line string, start int, quote byte, escapes bool) (end int, closed bool, err error) {
	for i := start; i < len(line); {
		if escapes && line[i] == '\\' {
			i += 2
			continue
		}
		if line[i] != quote {
			i++
			continue
		}
		j := i
		for j < len(line) && line[j] == quote {
			j++
		}
		switch run := j - i; {
		case run >= 6:
			return 0, false, fmt.Errorf("a multiline string closes with %d quotes; at most five may close it", run)
		case run >= 3:
			return j, true, nil
		default:
			i = j
		}
	}
	return 0, false, nil
}

// decodeTOMLMultiline decodes a multiline string's content: a newline right
// after the opening delimiter is trimmed, and a basic string's escapes and
// line-ending backslashes are applied.
func decodeTOMLMultiline(s string, basic bool) (string, error) {
	if rest, ok := strings.CutPrefix(s, "\r\n"); ok {
		s = rest
	} else {
		s = strings.TrimPrefix(s, "\n")
	}
	if !basic {
		return s, nil
	}
	return decodeTOMLBasic(s, true)
}

// decodeTOMLBasic undoes a basic string's escapes: TOML 1.0's \b \t \n \f \r
// \" \\ \uXXXX \UXXXXXXXX, and TOML 1.1's \e and \xHH. In a multiline string a
// backslash ending a line also trims the newline and the whitespace after it.
// Any other escape is an error — the string cannot be judged.
func decodeTOMLBasic(s string, multiline bool) (string, error) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			continue
		}
		i++
		if i >= len(s) {
			return "", errors.New("a string ends in a lone backslash")
		}
		if multiline {
			if j, ok := tomlLineEndingBackslash(s, i); ok {
				i = j - 1
				continue
			}
		}
		var digits int
		switch s[i] {
		case 'b':
			b.WriteByte('\b')
		case 't':
			b.WriteByte('\t')
		case 'n':
			b.WriteByte('\n')
		case 'f':
			b.WriteByte('\f')
		case 'r':
			b.WriteByte('\r')
		case 'e':
			b.WriteByte(0x1b)
		case '"':
			b.WriteByte('"')
		case '\\':
			b.WriteByte('\\')
		case 'x':
			digits = 2
		case 'u':
			digits = 4
		case 'U':
			digits = 8
		default:
			return "", fmt.Errorf("a string uses the unknown escape \\%c", s[i])
		}
		if digits == 0 {
			continue
		}
		if i+1+digits > len(s) {
			return "", fmt.Errorf("a \\%c escape is cut short", s[i])
		}
		code, err := strconv.ParseUint(s[i+1:i+1+digits], 16, 32)
		if err != nil || !utf8.ValidRune(rune(code)) {
			return "", fmt.Errorf("a \\%c escape is not a valid code point", s[i])
		}
		b.WriteRune(rune(code))
		i += digits
	}
	return b.String(), nil
}

// tomlLineEndingBackslash reports whether the backslash just before i ends a
// line in a multiline basic string — only spaces or tabs, then LF or CRLF —
// and returns the index of the first byte after the whitespace that follows.
// A bare CR is no line ending.
func tomlLineEndingBackslash(s string, i int) (int, bool) {
	j := i
	for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
		j++
	}
	newline := func(j int) int {
		switch {
		case j < len(s) && s[j] == '\n':
			return 1
		case j+1 < len(s) && s[j] == '\r' && s[j+1] == '\n':
			return 2
		}
		return 0
	}
	if newline(j) == 0 {
		return 0, false
	}
	for j < len(s) {
		switch {
		case s[j] == ' ' || s[j] == '\t':
			j++
		case newline(j) > 0:
			j += newline(j)
		default:
			return j, true
		}
	}
	return j, true
}

// tomlKeyPath reads a dotted key starting at i — bare, basic and literal
// parts, quoted parts decoded — returning its parts and the index after it.
func tomlKeyPath(line string, i int) (parts []string, next int, ok bool) {
	i = skipTOMLSpace(line, i)
	for {
		if i >= len(line) {
			return nil, 0, false
		}
		if c := line[i]; c == '"' || c == '\'' {
			end := findTOMLQuote(line, i+1, string(c), c == '"')
			if end < 0 {
				return nil, 0, false
			}
			part := line[i+1 : end]
			if c == '"' {
				var err error
				if part, err = decodeTOMLBasic(part, false); err != nil {
					return nil, 0, false
				}
			}
			parts = append(parts, part)
			i = end + 1
		} else {
			j := i
			for j < len(line) && bareKeyByte(line[j]) {
				j++
			}
			if j == i {
				return nil, 0, false
			}
			parts = append(parts, line[i:j])
			i = j
		}
		i = skipTOMLSpace(line, i)
		if i < len(line) && line[i] == '.' {
			i = skipTOMLSpace(line, i+1)
			continue
		}
		return parts, i, true
	}
}

// tomlKey reads the key of a key/value line and returns the index just past
// its "=". ok is false when the line does not start with a key and "=".
func tomlKey(line string) (key []string, eq int, ok bool) {
	parts, i, ok := tomlKeyPath(line, 0)
	if !ok || i >= len(line) || line[i] != '=' {
		return nil, 0, false
	}
	return parts, i + 1, true
}

// tomlHeader reads a table header line: whether it is an array-of-tables
// element ([[…]]) and its decoded key path. ok is false for a line that is
// not a well-formed header.
func tomlHeader(line string) (array bool, path []string, ok bool) {
	t := strings.TrimSpace(line)
	open, close := "[", "]"
	if strings.HasPrefix(t, "[[") {
		array, open, close = true, "[[", "]]"
	}
	path, i, ok := tomlKeyPath(t, len(open))
	if !ok || !strings.HasPrefix(t[i:], close) {
		return false, nil, false
	}
	rest := strings.TrimSpace(t[i+len(close):])
	if rest != "" && !strings.HasPrefix(rest, "#") {
		return false, nil, false
	}
	return array, path, true
}

// keyIs reports a decoded key path equal to want.
func keyIs(path []string, want ...string) bool {
	if len(path) != len(want) {
		return false
	}
	for i := range path {
		if path[i] != want[i] {
			return false
		}
	}
	return true
}

// bareKeyByte reports a byte a TOML bare key may hold.
func bareKeyByte(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-'
}

// skipTOMLSpace returns the index of the first byte at or after i that is not
// a space or tab.
func skipTOMLSpace(line string, i int) int {
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	return i
}
