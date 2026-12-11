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

// tomlString is one string value, decoded, with where its opening quote sits.
type tomlString struct {
	line, col int
	endLine   int
	value     string
}

// tomlScan is one pass over a TOML file's lines.
type tomlScan struct {
	lines   []tomlLineState
	strings []tomlString
}

// stringAt returns the string value whose opening quote is at line, col.
func (sc tomlScan) stringAt(line, col int) (tomlString, bool) {
	for _, s := range sc.strings {
		if s.line == line && s.col == col {
			return s, true
		}
	}
	return tomlString{}, false
}

// scanTOML follows strings, comments and brackets across lines. A string the
// scan cannot close or decode, or a bracket left unbalanced, is errLegacyTOML:
// the file is refused rather than guessed at.
func scanTOML(lines []string) (tomlScan, error) {
	sc := tomlScan{lines: make([]tomlLineState, len(lines))}
	state, depth := tomlNoString, 0
	var open tomlString
	var raw strings.Builder
	fail := func(n int, format string, args ...any) (tomlScan, error) {
		return tomlScan{}, fmt.Errorf("%w: line %d: %s", errLegacyTOML, n+1, fmt.Sprintf(format, args...))
	}
	for n, line := range lines {
		sc.lines[n] = tomlLineState{inString: state != tomlNoString, depth: depth}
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
				open.endLine, open.value = n, v
				sc.strings = append(sc.strings, open)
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
					open = tomlString{line: n, col: i}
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
				sc.strings = append(sc.strings, tomlString{line: n, col: i, endLine: n, value: v})
				i = end + 1
			case '[', '{':
				depth++
				i++
			case ']', '}':
				if depth--; depth < 0 {
					return fail(n, "a closing bracket has no opening one")
				}
				i++
			default:
				i++
			}
		}
	}
	if state != tomlNoString {
		return fail(open.line, "a multiline string has no end")
	}
	if depth != 0 {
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
			j := i
			for j < len(s) && (s[j] == ' ' || s[j] == '\t' || s[j] == '\r') {
				j++
			}
			if j < len(s) && s[j] == '\n' {
				for j < len(s) && strings.IndexByte(" \t\r\n", s[j]) >= 0 {
					j++
				}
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

// tomlKey reads the key of a key/value line — bare, quoted and dotted parts,
// joined with "." — and returns the index just past its "=". ok is false when
// the line does not start with a key and "=".
func tomlKey(line string) (key string, eq int, ok bool) {
	i := skipTOMLSpace(line, 0)
	var parts []string
	for {
		if i >= len(line) {
			return "", 0, false
		}
		if c := line[i]; c == '"' || c == '\'' {
			end := findTOMLQuote(line, i+1, string(c), c == '"')
			if end < 0 {
				return "", 0, false
			}
			parts = append(parts, line[i+1:end])
			i = end + 1
		} else {
			j := i
			for j < len(line) && bareKeyByte(line[j]) {
				j++
			}
			if j == i {
				return "", 0, false
			}
			parts = append(parts, line[i:j])
			i = j
		}
		i = skipTOMLSpace(line, i)
		if i < len(line) && line[i] == '.' {
			i = skipTOMLSpace(line, i+1)
			continue
		}
		break
	}
	if i >= len(line) || line[i] != '=' {
		return "", 0, false
	}
	return strings.Join(parts, "."), i + 1, true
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
