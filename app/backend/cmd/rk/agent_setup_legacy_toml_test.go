package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// kimiOldTables is the five old [[hooks]] tables without their markers — what
// Kimi leaves at the top of its config after rewriting it.
func kimiOldTables() string {
	block := testKimiBlock()
	block = strings.TrimPrefix(block, kimiHooksBlockBegin+"\n")
	return strings.TrimSuffix(block, kimiHooksBlockEnd+"\n")
}

// kimiGigBlock is gig's own Kimi block: never an old entry.
func kimiGigBlock() string {
	cmd := "/bin/sh -c '( '\\''/x/xk'\\'' '\\''agent'\\'' '\\''hook'\\'' '\\''--agent'\\'' '\\''kimi'\\'' ) >/dev/null 2>&1; exit 0' gig-events:hexokit"
	return "# >>> gig events: hexokit >>>\n[[hooks]]\nevent = \"SessionStart\"\ncommand = " + tomlBasicString(cmd) + "\n\n# <<< gig events: hexokit <<<\n"
}

const kimiProviders = "[providers.openrouter]\napi_key = \"sk-x\"\nbase_url = \"https://openrouter.ai/api/v1\"\n\n"

// kimiUserShape is the config seen on a real machine: Kimi hoisted one copy of
// the old tables to the top (dropping their markers), then the old installer
// appended a fresh marked block; gig's block follows.
func kimiUserShape() string {
	return "default_model = \"kimi-k2\"\n\n" + kimiOldTables() + kimiProviders + testKimiBlock() + kimiGigBlock()
}

// Both copies of the old tables go, with the markers; everything else —
// gig's block included — is byte-identical.
func TestStripKimiLegacyUserShape(t *testing.T) {
	next, n, err := stripKimiLegacy(kimiUserShape())
	if err != nil {
		t.Fatal(err)
	}
	want := "default_model = \"kimi-k2\"\n\n" + kimiProviders + kimiGigBlock()
	if next != want || n != 10 {
		t.Errorf("after removal (%d tables):\n%s\nwant (10 tables):\n%s", n, next, want)
	}
}

// Teardown's real path (inspect, single-link check, atomic write) cleans the
// user's shape on disk, and doctor's findings go from a removal to nothing.
func TestTeardownKimiUserShapeAndDoctor(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("COPILOT_HOME", "")
	t.Setenv("KIMI_CODE_HOME", "")
	path := filepath.Join(home, ".kimi-code", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(kimiUserShape()), 0o600); err != nil {
		t.Fatal(err)
	}
	findings := legacyFindings(home)
	if len(findings) != 1 || findings[0].problem != "" || findings[0].count != 10 || findings[0].path != path {
		t.Fatalf("findings before = %+v, want one removal of 10 entries", findings)
	}
	if row := hooksRow(t, home, nil, nil); row.OK || strings.Contains(row.Hint, "by hand") || !strings.Contains(row.Hint, "10 entries") {
		t.Errorf("doctor before = %+v, want the legacy removal hint", row)
	}

	target := legacyTarget{provider: "kimi", kind: legacyMarkerBlock, blockPath: path}
	if changed, err := removeLegacyTarget(target); err != nil || !changed {
		t.Fatalf("remove = %v, %v", changed, err)
	}
	got, _ := os.ReadFile(path)
	if want := "default_model = \"kimi-k2\"\n\n" + kimiProviders + kimiGigBlock(); string(got) != want {
		t.Errorf("file after teardown:\n%s", got)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600 kept", info.Mode().Perm())
	}
	if findings := legacyFindings(home); len(findings) != 0 {
		t.Errorf("findings after = %+v, want none", findings)
	}
	if row := hooksRow(t, home, nil, nil); !row.OK || row.Hint != "" {
		t.Errorf("doctor after = %+v, want a clean row", row)
	}
}

// What the content-based cleanup removes, keeps and refuses.
func TestStripKimiLegacy(t *testing.T) {
	tables := kimiOldTables()
	block := testKimiBlock()
	plainCmd := legacyAgentStateHookCommand("", testStable, agentStateIdle, "kimi")
	// A legacy command with no single quote, so it can be a TOML literal string.
	unquoted := `"/x/rk" agent hook --agent kimi idle 2>/dev/null || true`
	inline := asMap(asSlice(legacyRkEntry("active")["hooks"])[0])["command"].(string)
	own := "[[hooks]]\nevent = \"Stop\"\ncommand = \"notify-send 'run-kit done'\"\n"
	cases := []struct {
		name    string
		content string
		want    string // "" when the content is refused or untouched
		count   int
		err     error
	}{
		{"no old entries", "theme = \"dark\"\n" + own, "", 0, nil},
		{"the old block", "theme = \"dark\"\n" + block, "theme = \"dark\"\n", 5, nil},
		{"only unmarked tables", "theme = \"dark\"\n\n" + tables + "[ui]\nmode = 1\n", "theme = \"dark\"\n\n[ui]\nmode = 1\n", 5, nil},
		{"a person's comment inside the block stays", strings.Replace(block, "[[hooks]]", "# mine\n[[hooks]]", 1), "# mine\n", 5, nil},
		{"a person's own hook stays", own + "\n" + tables, own + "\n", 5, nil},
		{"a person's hook inside the block stays", kimiHooksBlockBegin + "\n" + own + "\n" + tables + kimiHooksBlockEnd + "\n", own + "\n", 5, nil},
		{"an extra key Kimi added", "[[hooks]]\nevent = \"Stop\"\ntimeout = 30\ncommand = " + tomlBasicString(plainCmd) + "\nmatcher = \"\"\n\n[ui]\n", "[ui]\n", 1, nil},
		{"not a released shape, in a literal string", "[[hooks]]\nevent = \"Stop\"\ncommand = '" + unquoted + "'\n", "", 0, errLegacyByHand},
		{"a notification naming the invocation", "[[hooks]]\ncommand = \"notify-send 'usage: agent hook --agent kimi'\"\n", "", 0, errLegacyByHand},
		{"unicode escapes", "[[hooks]]\ncommand = " + strings.ReplaceAll(tomlBasicString(plainCmd), `\"`, `\u0022`) + "\n", "", 1, nil},
		{"a multiline basic string", "[[hooks]]\ncommand = \"\"\"\n" + strings.ReplaceAll(plainCmd, `"`, `\"`) + "\"\"\"\n", "", 1, nil},
		{"a multiline literal string", "[[hooks]]\ncommand = '''" + plainCmd + "'''\n", "", 1, nil},
		{"the inline write Kimi never got", "[[hooks]]\ncommand = " + tomlBasicString(inline) + "\n", "", 0, errLegacyByHand},
		{"the one-rung release", "[[hooks]]\ncommand = " + tomlBasicString(plainCmd) + "\n", "", 1, nil},
		{"the two-rung release", "[[hooks]]\ncommand = " + tomlBasicString(legacyAgentStateHookCommand(testLauncherPath, testStable, agentHookStampToken, "kimi")) + "\n", "", 1, nil},
		{"a variable executable", "[[hooks]]\ncommand = " + tomlBasicString(strings.Replace(plainCmd, testStable, "$TEAM_TOOL", 1)) + "\n", "", 0, errLegacyByHand},
		{"a custom action", "[[hooks]]\ncommand = " + tomlBasicString(strings.Replace(strings.Replace(plainCmd, testStable, "/opt/tasks/notify", 1), " idle ", " archive ", 1)) + "\n", "", 0, errLegacyByHand},
		{"another provider", "[[hooks]]\ncommand = " + tomlBasicString(strings.Replace(plainCmd, "--agent kimi", "--agent claude", 1)) + "\n", "", 0, errLegacyByHand},
		{"a first rung that is not the launcher", "[[hooks]]\ncommand = " + tomlBasicString(legacyAgentStateHookCommand("/opt/team/bin/log-hook", testStable, agentStateIdle, "kimi")) + "\n", "", 0, errLegacyByHand},
		{"a control character in a path", "[[hooks]]\ncommand = " + tomlBasicString(legacyAgentStateHookCommand(testLauncherPath, "/opt/home\tbrew/bin/rk", agentStateIdle, "kimi")) + "\n", "", 0, errLegacyByHand},
		{"gig's mark inside a path", "[[hooks]]\ncommand = " + tomlBasicString(strings.Replace(plainCmd, testStable, "/opt/gig-events:hexokit/run-kit", 1)) + "\n", "", 0, nil},
		{"rungs with different states", "[[hooks]]\ncommand = " + tomlBasicString(strings.Replace(legacyAgentStateHookCommand(testLauncherPath, testStable, agentStateIdle, "kimi"), "kimi idle", "kimi active", 1)) + "\n", "", 0, errLegacyByHand},
		{"a quoted header key naming the invocation", "[labels.\"example agent hook --agent text\"]\nx = 1\n[[hooks]]\ncommand = " + tomlBasicString(plainCmd) + "\n", "[labels.\"example agent hook --agent text\"]\nx = 1\n", 1, nil},
		{"a quoted array header key naming the invocation", "[[labels.\"example agent hook --agent text\"]]\nx = 1\n[[hooks]]\ncommand = " + tomlBasicString(plainCmd) + "\n", "[[labels.\"example agent hook --agent text\"]]\nx = 1\n", 1, nil},
		{"a comment that only starts like a marker", "[[hooks]]\ncommand = " + tomlBasicString(plainCmd) + "\nargs = [\n# >>> rk agent hooks >>> was the former marker\n\"x\",\n]\n", "", 1, nil},
		{"a quoted key", "[[hooks]]\n\"command\" = " + tomlBasicString(plainCmd) + "\n", "", 1, nil},
		{"a multiline string elsewhere", "prompt = \"\"\"\n# >>> rk agent hooks >>>\n[[hooks]]\n\"\"\"\n" + tables, "prompt = \"\"\"\n# >>> rk agent hooks >>>\n[[hooks]]\n\"\"\"\n", 5, nil},
		{"markers inside a string value only", "note = \"\"\"\n" + kimiHooksBlockBegin + "\n[[hooks]]\n" + kimiHooksBlockEnd + "\n\"\"\"\n", "", 0, nil},
		{"an old block pasted into a string value", "note = \"\"\"\n" + block + "\"\"\"\n", "", 0, errLegacyByHand},
		{"a multi-line array before the tables", "args = [\n  [\"a\"],\n  \"b\",\n]\n" + tables, "args = [\n  [\"a\"],\n  \"b\",\n]\n", 5, nil},
		{"two sequential blocks", block + block, "", 10, nil},
		{"a comment after the last key stays", "[[hooks]]\ncommand = " + tomlBasicString(plainCmd) + "\n\n# providers\n[p]\n", "# providers\n[p]\n", 1, nil},
		{"the gig block alone", kimiGigBlock(), "", 0, nil},
		{"no trailing newline", "a = 1\n[[hooks]]\ncommand = " + tomlBasicString(plainCmd), "a = 1\n", 1, nil},
		{"CRLF line endings", "a = 1\r\n[[hooks]]\r\ncommand = " + tomlBasicString(plainCmd) + "\r\n\r\n[ui]\r\n", "a = 1\r\n[ui]\r\n", 1, nil},
		{"a quoted array header", "[[\"hooks\"]]\ncommand = " + tomlBasicString(plainCmd) + "\n", "", 1, nil},
		{"an escaped quoted key", "[[hooks]]\n\"c\\u006fmmand\" = " + tomlBasicString(plainCmd) + "\n", "", 1, nil},
		{"a quoted key naming the invocation", "\"example agent hook --agent text\" = 42\n" + "[[hooks]]\ncommand = " + tomlBasicString(plainCmd) + "\n", "\"example agent hook --agent text\" = 42\n", 1, nil},
		{"an empty block and an unmarked table", kimiHooksBlockBegin + "\n" + kimiHooksBlockEnd + "\n[[hooks]]\ncommand = " + tomlBasicString(plainCmd) + "\n", "", 2, nil},
		{"a sub-table of a person's hook stays theirs", "[[hooks]]\ncommand = " + tomlBasicString(plainCmd) + "\n[[hooks]]\ncommand = \"true\"\n[hooks.env]\nA = 1\n", "[[hooks]]\ncommand = \"true\"\n[hooks.env]\nA = 1\n", 1, nil},

		{"an unterminated block", kimiHooksBlockBegin + "\n", "", 0, errLegacyMarkerBlock},
		{"a nested block", kimiHooksBlockBegin + "\n" + block + kimiHooksBlockEnd + "\n", "", 0, errLegacyMarkerBlock},
		{"end before begin", kimiHooksBlockEnd + "\n" + kimiHooksBlockBegin + "\n", "", 0, errLegacyMarkerBlock},
		{"an unterminated multiline string", tables + "x = \"\"\"\nopen\n", "", 0, errLegacyTOML},
		{"an unterminated string", tables + "x = \"open\n", "", 0, errLegacyTOML},
		{"an invalid escape", tables + "x = \"a\\qb\"\n", "", 0, errLegacyTOML},
		{"an unclosed array", tables + "x = [1,\n", "", 0, errLegacyTOML},
		{"an old command in an inline table", "hooks = [{ event = \"Stop\", command = " + tomlBasicString(plainCmd) + " }]\n", "", 0, errLegacyByHand},
		{"an old command under another table", "[tools]\ncommand = " + tomlBasicString(plainCmd) + "\n", "", 0, errLegacyByHand},
		{"keys past the end marker", kimiHooksBlockBegin + "\n[[hooks]]\ncommand = " + tomlBasicString(plainCmd) + "\n" + kimiHooksBlockEnd + "\nevent = \"Stop\"\n", "", 0, errLegacyByHand},
		{"a sub-table follows", "[[hooks]]\ncommand = " + tomlBasicString(plainCmd) + "\n[hooks.env]\nA = 1\n", "", 0, errLegacyByHand},
		{"a repeated command", "[[hooks]]\ncommand = \"true\"\ncommand = " + tomlBasicString(plainCmd) + "\n", "", 0, errLegacyTOML},
		{"a repeated quoted command", "[[hooks]]\ncommand = " + tomlBasicString(plainCmd) + "\n\"c\\u006fmmand\" = \"true\"\n", "", 0, errLegacyTOML},
		{"a person's table repeating command", "[[hooks]]\ncommand = \"a\"\ncommand = \"b\"\n" + tables, "", 0, errLegacyTOML},
		{"a quoted sub-table follows", "[[hooks]]\ncommand = " + tomlBasicString(plainCmd) + "\n[\"hooks\".env]\nA = 1\n", "", 0, errLegacyByHand},
		{"a sub-table after another table", "[[hooks]]\ncommand = " + tomlBasicString(plainCmd) + "\n[ui]\nx = 1\n[hooks.env]\nA = 1\n", "", 0, errLegacyByHand},
		{"a gig marker inside an old hook's array", "[[hooks]]\ncommand = " + tomlBasicString(plainCmd) + "\nargs = [\n# >>> gig events: hexokit >>>\n\"x\",\n]\n", "", 0, errLegacyByHand},
		{"a mismatched closer", "[[hooks]]\ncommand = " + tomlBasicString(plainCmd) + "\nargs = [}\n", "", 0, errLegacyTOML},
		{"a backslash before a bare CR", "[[hooks]]\ncommand = \"\"\"\\\r \n" + strings.ReplaceAll(plainCmd, `"`, `\"`) + "\"\"\"\n", "", 0, errLegacyTOML},
	}
	for _, tc := range cases {
		next, n, err := stripKimiLegacy(tc.content)
		if n != tc.count || !errors.Is(err, tc.err) || (tc.err == nil && err != nil) {
			t.Errorf("%s: count = %d, %v; want %d, %v", tc.name, n, err, tc.count, tc.err)
			continue
		}
		switch {
		case err != nil:
		case n == 0 && next != tc.content:
			t.Errorf("%s: untouched content changed:\n%s", tc.name, next)
		case n > 0 && next != tc.want:
			t.Errorf("%s: after removal\n%q\nwant\n%q", tc.name, next, tc.want)
		}
	}
}

// Every TOML basic-string escape decodes, and an invalid one is refused.
func TestDecodeTOMLBasic(t *testing.T) {
	for in, want := range map[string]string{
		`a\"b\\c`:       `a"b\c`,
		`\b\t\n\f\r\e`:  "\b\t\n\f\r\x1b",
		`\u0022x\u00e9`: `"xé`,
		`\U0001F600`:    "😀",
		`\x41`:          "A",
	} {
		if got, err := decodeTOMLBasic(in, false); err != nil || got != want {
			t.Errorf("decode %q = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{`\q`, `\u12`, `\uD800`, `trailing\`} {
		if _, err := decodeTOMLBasic(in, false); err == nil {
			t.Errorf("decode %q: want an error", in)
		}
	}
	if got, err := decodeTOMLMultiline("\na \\\n   b\"\"", true); err != nil || got != `a b""` {
		t.Errorf("multiline = %q, %v", got, err)
	}
}

// Repair advice names the command under the name hexokit was run by.
func TestTeardownCommandName(t *testing.T) {
	saved := os.Args[0]
	t.Cleanup(func() { os.Args[0] = saved })
	for arg0, want := range map[string]string{
		"/opt/homebrew/bin/xk":  "xk agent teardown",
		"rk":                    "rk agent teardown",
		"/usr/bin/hexokit":      "hexokit agent teardown",
		"/tmp/go-build/rk.test": "hexokit agent teardown",
	} {
		os.Args[0] = arg0
		if got := teardownCommand(); got != want {
			t.Errorf("%s: %q, want %q", arg0, got, want)
		}
	}
	os.Args[0] = "xk"
	if got := legacyProblemAdvice(legacyProblem{err: errLegacyTOML}); !strings.HasSuffix(got, "re-run `xk agent teardown`") || !strings.Contains(got, "TOML") {
		t.Errorf("advice = %q", got)
	}
}
