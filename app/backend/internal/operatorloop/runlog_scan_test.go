package operatorloop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func logOf(t *testing.T, invs ...Invocation) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "run.log")
	for _, inv := range invs {
		AppendInvocation(path, inv)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestScanRunLogFindsNotifyAndAutopilotFromFormattedInvocations(t *testing.T) {
	text := logOf(t,
		Invocation{Time: runLogTestTime, PID: 1, Argv: []string{"notify", "waiting on #12 it's stuck", "--title", "item-a"}},
		Invocation{Time: runLogTestTime, PID: 2, Argv: []string{"notify", "multi\nline message", "--title=item-b"}, Stdout: "ok"},
		Invocation{Time: runLogTestTime, PID: 3, Argv: []string{"operator", "autopilot", "-L", "dev", "advance", "item-c"}},
		Invocation{Time: runLogTestTime, PID: 4, Argv: []string{"-L", "dev", "operator", "autopilot", "item-d"}},
		Invocation{Time: runLogTestTime, PID: 5, Argv: []string{"mux", "send", "%1", "item-e"}},
		Invocation{Time: runLogTestTime, PID: 6, Argv: []string{"operator", "track", "note", "item-f", "notify --title item-f"}},
		Invocation{Time: runLogTestTime, PID: 7, Argv: []string{"notify", "no title"}},
	)
	sig := scanRunLog(text)
	for _, id := range []string{"item-a", "item-b", "item-c", "item-d"} {
		if !sig.touched(id) {
			t.Errorf("%s not detected as acted on", id)
		}
	}
	for _, id := range []string{"item-e", "item-f", "item-g", ""} {
		if sig.touched(id) {
			t.Errorf("%q wrongly detected as acted on", id)
		}
	}
}

// A multi-line quoted word must not hide the invocations after it or leak
// words into the next record.
func TestScanRunLogHandlesQuotedNewlinesAndNoise(t *testing.T) {
	text := "launcher chatter\nargv: not an rk line\n" + logOf(t,
		Invocation{Time: runLogTestTime, PID: 1, Argv: []string{"notify", "line1\n--title\nline3", "--title", "real"}},
	) + "outcome: done\n"
	sig := scanRunLog(text)
	if !sig.touched("real") || sig.touched("line3") || sig.touched("--title") {
		t.Errorf("signals = %+v", sig)
	}
	if scanRunLog("").touched("a") {
		t.Error("an empty log touched an item")
	}
}

// A send `rk notify` suppressed is logged twice (its own line, then the
// invocation record); the pair nets to nothing, a delivered send does not.
func TestScanRunLogSuppressedNotifyIsNotActivity(t *testing.T) {
	notify := Invocation{Time: runLogTestTime, PID: 1, Argv: []string{"notify", "waiting 1h", "--title", "a"}}
	text := "notify suppressed: a (2×)\n" + logOf(t, notify)
	if scanRunLog(text).touched("a") {
		t.Error("a suppressed notify counted as activity")
	}
	delivered := text + logOf(t, notify)
	if !scanRunLog(delivered).touched("a") {
		t.Error("a delivered notify next to a suppressed one was lost")
	}
	titled := "notify suppressed: item with spaces (1×)\n" + logOf(t,
		Invocation{Time: runLogTestTime, PID: 1, Argv: []string{"notify", "m", "--title", "item with spaces"}})
	if scanRunLog(titled).touched("item with spaces") {
		t.Error("a suppressed notify with a spaced title counted as activity")
	}
}

func TestSplitWords(t *testing.T) {
	cases := []struct {
		in   string
		want []string
		end  int
	}{
		{`'a' 'b c' 'd'\''e'` + "\nrest", []string{"a", "b c", "d'e"}, len(`'a' 'b c' 'd'\''e'`)},
		{"bare words 'q'", []string{"bare", "words", "q"}, len("bare words 'q'")},
		{`'' 'x'`, []string{"", "x"}, len(`'' 'x'`)},
		{`'unterminated`, []string{"unterminated"}, len(`'unterminated`)},
	}
	for _, tc := range cases {
		got, end := splitWords(tc.in)
		if strings.Join(got, "\x00") != strings.Join(tc.want, "\x00") || len(got) != len(tc.want) || end != tc.end {
			t.Errorf("splitWords(%q) = %q, %d; want %q, %d", tc.in, got, end, tc.want, tc.end)
		}
	}
}
