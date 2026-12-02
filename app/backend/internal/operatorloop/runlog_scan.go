package operatorloop

import (
	"regexp"
	"strings"
)

// runlog_scan.go — reads back the self-log (runlog.go) to learn which items a
// run acted on outside the ledger: an `rk notify --title <id>` that was
// delivered, or an `rk operator autopilot …` call naming the id. The quiet
// streak treats either as the run having done something for the item.

const (
	argvPrefix          = "argv: "
	notifyVerb          = "notify"
	titleFlag           = "--title"
	autopilotVerbs      = "operator autopilot"
	commandWordsScanned = 5
)

// suppressedLine matches the line `rk notify` appends for a deduped send.
var suppressedLine = regexp.MustCompile(`^` + NotifySuppressedPrefix + `(.*) \(\d+×\)$`)

// runLogSignals is what a run log says the run did per item id.
type runLogSignals struct {
	notified  map[string]int
	autopilot map[string]bool
}

// touched reports that the run notified (net of suppressed sends) or ran
// autopilot for the id.
func (s runLogSignals) touched(id string) bool {
	return s.notified[id] > 0 || s.autopilot[id]
}

// scanRunLog extracts the signals from a run log's text. Every argv line is
// shellq-quoted by formatInvocation; a quoted word may span lines, so words are
// tokenised from the text rather than split by line.
func scanRunLog(text string) runLogSignals {
	sig := runLogSignals{notified: map[string]int{}, autopilot: map[string]bool{}}
	for pos := 0; pos < len(text); {
		line, next := nextLine(text, pos)
		switch {
		case strings.HasPrefix(line, argvPrefix):
			words, end := splitWords(text[pos+len(argvPrefix):])
			sig.addInvocation(words)
			next = pos + len(argvPrefix) + end
			if next < len(text) && text[next] == '\n' {
				next++
			}
		default:
			if m := suppressedLine.FindStringSubmatch(line); m != nil {
				sig.notified[m[1]]--
			}
		}
		pos = next
	}
	return sig
}

func nextLine(text string, pos int) (line string, next int) {
	end := strings.IndexByte(text[pos:], '\n')
	if end < 0 {
		return text[pos:], len(text)
	}
	return text[pos : pos+end], pos + end + 1
}

func (s *runLogSignals) addInvocation(words []string) {
	if len(words) < 2 || words[0] != recordBinary {
		return
	}
	head := words[1:min(len(words), commandWordsScanned)]
	switch {
	case contains(head, notifyVerb):
		if title := flagValue(words[1:], titleFlag); title != "" {
			s.notified[title]++
		}
	case containsRun(head, strings.Fields(autopilotVerbs)):
		for _, w := range words[1:] {
			s.autopilot[w] = true
		}
	}
}

func contains(words []string, want string) bool {
	for _, w := range words {
		if w == want {
			return true
		}
	}
	return false
}

// containsRun reports that want appears as consecutive words.
func containsRun(words, want []string) bool {
	for i := 0; i+len(want) <= len(words); i++ {
		match := true
		for j, w := range want {
			if words[i+j] != w {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// flagValue is the value of `--flag value` or `--flag=value` in words.
func flagValue(words []string, flag string) string {
	for i, w := range words {
		if w == flag && i+1 < len(words) {
			return words[i+1]
		}
		if v, ok := strings.CutPrefix(w, flag+"="); ok {
			return v
		}
	}
	return ""
}

// splitWords tokenises one POSIX-quoted command line (single quotes, backslash
// escapes outside quotes) up to the first unquoted newline; end is the offset
// of that newline, or len(s).
func splitWords(s string) (words []string, end int) {
	var cur strings.Builder
	inWord, quoted := false, false
	flush := func() {
		if inWord {
			words = append(words, cur.String())
			cur.Reset()
			inWord = false
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quoted:
			if c == '\'' {
				quoted = false
			} else {
				cur.WriteByte(c)
			}
		case c == '\'':
			quoted, inWord = true, true
		case c == '\\' && i+1 < len(s):
			i++
			cur.WriteByte(s[i])
			inWord = true
		case c == '\n':
			flush()
			return words, i
		case c == ' ' || c == '\t':
			flush()
		default:
			cur.WriteByte(c)
			inWord = true
		}
	}
	flush()
	return words, len(s)
}
