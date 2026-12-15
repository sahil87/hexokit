package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"hexokit/internal/layoutspec"
	"hexokit/internal/mcp"
)

// skillCoreLineBudget and skillTopicLineBudget are the hard line-count ceilings
// for the core bundle (≤200 lines) and topic pages (≤250 lines) per the shll
// `skill` standard. Agents load the core bundle every session and pull topics
// on demand, so both budgets are contracts, not suggestions.
const (
	skillCoreLineBudget  = 200
	skillTopicLineBudget = 250
)

// skillTopicsOverBudget are topics exempt from skillLineBudget. The operator
// topic is the operator chat's whole operating manual: one session per tmux
// server loads it once, it is never pulled into other agents' conversations,
// and cutting it to the budget removed the plan and status behaviours the
// chat needs. The matching amendment to the shll `skill` standard is
// sahil87/shll#106 (a one-line exemption for a session's operating-manual
// topic).
var skillTopicsOverBudget = map[string]bool{"operator": true}

const tutorialPublicPath = "tutorial/"

// Core and topic invocations print their embedded content byte-for-byte.
func TestSkillTopicsPrintByteIdentical(t *testing.T) {
	cases := []struct {
		name  string
		topic string
		want  []byte
	}{
		{name: "core", want: skillBundle},
		{name: "address", topic: "address", want: skillAddressTopic},
		{name: "change", topic: "change", want: skillChangeTopic},
		{name: "context", topic: "context", want: skillContextTopic},
		{name: "cron", topic: "cron", want: skillCronTopic},
		{name: "display", topic: "display", want: skillDisplayTopic},
		{name: "gui", topic: "gui", want: skillGuiTopic},
		{name: "code", topic: "code", want: skillCodeTopic},
		{name: "conductor", topic: "conductor", want: skillConductorTopic},
		{name: "messaging", topic: "messaging", want: skillMessagingTopic},
		{name: "mux", topic: "mux", want: skillMuxTopic},
		{name: "restore", topic: "restore", want: skillRestoreTopic},
		{name: "operator", topic: "operator", want: skillOperatorTopic},
		{name: tutorialTopicName, topic: tutorialTopicName, want: skillTutorialTopic},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr string
			var err error
			if tc.topic == "" {
				var outBuffer, errBuffer bytes.Buffer
				skillCmd.SetOut(&outBuffer)
				skillCmd.SetErr(&errBuffer)
				t.Cleanup(func() {
					skillCmd.SetOut(nil)
					skillCmd.SetErr(nil)
				})
				err = skillCmd.RunE(skillCmd, nil)
				stdout, stderr = outBuffer.String(), errBuffer.String()
			} else {
				stdout, stderr, err = runSkill(t, tc.topic)
			}
			if err != nil {
				t.Fatalf("skill %s RunE err = %v, want nil", tc.topic, err)
			}
			if !bytes.Equal([]byte(stdout), tc.want) {
				t.Errorf("stdout is not byte-identical (got %d bytes, want %d)", len(stdout), len(tc.want))
			}
			if stderr != "" {
				t.Errorf("skill %s wrote to stderr: %q", tc.topic, stderr)
			}
		})
	}
}

func TestSkillTopicsMatchCanonical(t *testing.T) {
	cases := []struct {
		name      string
		embedded  []byte
		canonical string
	}{
		{name: "core", embedded: skillBundle, canonical: filepath.Join("..", "..", "..", "..", "docs", "site", "skill.md")},
		{name: "address", embedded: skillAddressTopic, canonical: filepath.Join("..", "..", "..", "..", "docs", "site", "skill", "address.md")},
		{name: "change", embedded: skillChangeTopic, canonical: filepath.Join("..", "..", "..", "..", "docs", "site", "skill", "change.md")},
		{name: "context", embedded: skillContextTopic, canonical: filepath.Join("..", "..", "..", "..", "docs", "site", "skill", "context.md")},
		{name: "cron", embedded: skillCronTopic, canonical: filepath.Join("..", "..", "..", "..", "docs", "site", "skill", "cron.md")},
		{name: "display", embedded: skillDisplayTopic, canonical: filepath.Join("..", "..", "..", "..", "docs", "site", "skill", "display.md")},
		{name: "gui", embedded: skillGuiTopic, canonical: filepath.Join("..", "..", "..", "..", "docs", "site", "skill", "gui.md")},
		{name: "code", embedded: skillCodeTopic, canonical: filepath.Join("..", "..", "..", "..", "docs", "site", "skill", "code.md")},
		{name: "conductor", embedded: skillConductorTopic, canonical: filepath.Join("..", "..", "..", "..", "docs", "site", "skill", "conductor.md")},
		{name: "messaging", embedded: skillMessagingTopic, canonical: filepath.Join("..", "..", "..", "..", "docs", "site", "skill", "messaging.md")},
		{name: "mux", embedded: skillMuxTopic, canonical: filepath.Join("..", "..", "..", "..", "docs", "site", "skill", "mux.md")},
		{name: "restore", embedded: skillRestoreTopic, canonical: filepath.Join("..", "..", "..", "..", "docs", "site", "skill", "restore.md")},
		{name: "operator", embedded: skillOperatorTopic, canonical: filepath.Join("..", "..", "..", "..", "docs", "site", "skill", "operator.md")},
		{name: tutorialTopicName, embedded: skillTutorialTopic, canonical: filepath.Join("..", "..", "..", "..", "docs", "site", "skill", tutorialTopicName+".md")},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			canonical, err := os.ReadFile(tc.canonical)
			if err != nil {
				t.Fatalf("read canonical %s: %v", tc.canonical, err)
			}
			if !bytes.Equal(tc.embedded, canonical) {
				t.Errorf("embedded skill content has drifted from canonical %s", tc.canonical)
			}
		})
	}
}

// countLines applies the line-budget definition to content with or without a
// trailing newline.
func countLines(b []byte) int {
	lines := bytes.Count(b, []byte("\n"))
	if len(b) > 0 && !bytes.HasSuffix(b, []byte("\n")) {
		lines++
	}
	return lines
}

// Every embedded skill page has its own line budget (core ≤200, topics ≤250).
func TestSkillTopicsWithinLineBudget(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content []byte
		budget  int
	}{
		{name: "core", content: skillBundle, budget: skillCoreLineBudget},
		{name: "address", content: skillAddressTopic, budget: skillTopicLineBudget},
		{name: "change", content: skillChangeTopic, budget: skillTopicLineBudget},
		{name: "context", content: skillContextTopic, budget: skillTopicLineBudget},
		{name: "cron", content: skillCronTopic, budget: skillTopicLineBudget},
		{name: "display", content: skillDisplayTopic, budget: skillTopicLineBudget},
		{name: "gui", content: skillGuiTopic, budget: skillTopicLineBudget},
		{name: "code", content: skillCodeTopic, budget: skillTopicLineBudget},
		{name: "conductor", content: skillConductorTopic, budget: skillTopicLineBudget},
		{name: "messaging", content: skillMessagingTopic, budget: skillTopicLineBudget},
		{name: "mux", content: skillMuxTopic, budget: skillTopicLineBudget},
		{name: "restore", content: skillRestoreTopic, budget: skillTopicLineBudget},
		{name: "operator", content: skillOperatorTopic, budget: skillTopicLineBudget},
		{name: tutorialTopicName, content: skillTutorialTopic, budget: skillTopicLineBudget},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if lines := countLines(tc.content); lines > tc.budget && !skillTopicsOverBudget[tc.name] {
				t.Errorf("%s skill content is %d lines, over the %d-line budget", tc.name, lines, tc.budget)
			}
		})
	}
}

func TestTutorialPagesMatchTopic(t *testing.T) {
	canonicalPath := filepath.Join("..", "..", "..", "..", "docs", "site", "skill", tutorialTopicName+".md")
	canonical, err := os.ReadFile(canonicalPath)
	if err != nil {
		t.Fatalf("read canonical %s: %v", canonicalPath, err)
	}

	const tutorialPageName = "tutorial.html"
	for _, hash := range []string{"#ch1", "#ch2", "#ch3", "#ch4", "#ch5"} {
		ref := tutorialPublicPath + tutorialPageName + hash
		if !bytes.Contains(canonical, []byte(ref)) {
			t.Errorf("topic does not reference tutorial chapter %s", ref)
		}
	}

	refPattern := regexp.MustCompile(regexp.QuoteMeta(tutorialPublicPath) + `([A-Za-z0-9_.-]+\.html)`)
	for _, match := range refPattern.FindAllSubmatch(canonical, -1) {
		if name := string(match[1]); name != tutorialPageName {
			t.Errorf("topic references unexpected tutorial page %s", name)
		}
	}

	publicDir := filepath.Join("..", "..", "..", "..", "app", "frontend", "public", strings.TrimSuffix(tutorialPublicPath, "/"))
	entries, err := os.ReadDir(publicDir)
	if err != nil {
		t.Fatalf("read tutorial pages %s: %v", publicDir, err)
	}
	seen := false
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".html") {
			continue
		}
		if entry.Name() == tutorialPageName {
			seen = true
			continue
		}
		t.Errorf("tutorial page %s is not referenced by the topic", entry.Name())
	}
	if !seen {
		t.Errorf("tutorial page %s missing from %s", tutorialPageName, publicDir)
	}
}

func TestTutorialLayoutValuesParse(t *testing.T) {
	canonicalPath := filepath.Join("..", "..", "..", "..", "docs", "site", "skill", tutorialTopicName+".md")
	canonical, err := os.ReadFile(canonicalPath)
	if err != nil {
		t.Fatalf("read canonical %s: %v", canonicalPath, err)
	}

	layoutPattern := regexp.MustCompile(`(?:xk|rk) tab layout '?([a-z(),:-]+)'?`)
	layouts := layoutPattern.FindAllSubmatch(canonical, -1)
	if len(layouts) == 0 {
		t.Fatal("tutorial contains no explicit layout values")
	}
	for _, match := range layouts {
		literal := string(match[1])
		if _, err := layoutspec.Parse(literal); err != nil {
			t.Errorf("layout literal %q does not parse: %v", literal, err)
		}
	}

	surfacePattern := regexp.MustCompile(`--(?:promote|add|rm) ([a-z]+)`)
	for _, match := range surfacePattern.FindAllSubmatch(canonical, -1) {
		literal := string(match[1])
		if !layoutspec.IsSurface(literal) {
			t.Errorf("surface literal %q is not registered", literal)
		}
	}
}

// runSkill drives `rk skill [args...]` through the real cobra Execute() seam —
// not skillCmd.RunE directly — so the MaximumNArgs(1)+usageArgs validator and
// cobra's stderr error path are exercised exactly as they are in production. It
// returns (stdout, stderr, err); err is the value Execute() returns, which
// execute() would classify via exitCode. Buffers are attached to the shared
// rootCmd (children inherit its out/err), and root flag/arg state is reset first
// so a prior test's Execute() cannot bleed into this one.
func runSkill(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	resetRootFlagState(t)
	var stdout, stderr bytes.Buffer
	rootCmd.SetOut(&stdout)
	rootCmd.SetErr(&stderr)
	rootCmd.SetArgs(append([]string{"skill"}, args...))
	t.Cleanup(func() {
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		rootCmd.SetArgs(nil)
	})
	err := rootCmd.Execute()
	return stdout.String(), stderr.String(), err
}

// TestSkillBareStillPrintsCoreBundle asserts bare `rk skill` (no arg) still
// prints ONLY the core bundle, byte-identical — never a topic page inlined.
func TestSkillBareStillPrintsCoreBundle(t *testing.T) {
	stdout, stderr, err := runSkill(t)
	if err != nil {
		t.Fatalf("skill RunE err = %v, want nil (exit 0)", err)
	}
	if stdout != string(skillBundle) {
		t.Error("bare `skill` stdout is not the core bundle byte-identical")
	}
	if stderr != "" {
		t.Errorf("skill wrote to stderr: %q", stderr)
	}
}

// TestSkillUnknownTopicFailsFast asserts `rk skill bogus` fails fast: empty
// stdout, the diagnostic emitted on STDERR (cobra's `Error:` line, since the
// command runs through Execute()), a non-nil usage-class error (exit 2) whose
// message names the valid topics — never a silent empty stdout with exit 0.
func TestSkillUnknownTopicFailsFast(t *testing.T) {
	stdout, stderr, err := runSkill(t, "bogus")
	if err == nil {
		t.Fatal("skill bogus err = nil, want a usage error")
	}
	if stdout != "" {
		t.Errorf("skill bogus wrote to stdout: %q, want empty", stdout)
	}
	if exitCode(err) != exitUsage {
		t.Errorf("skill bogus exit code = %d, want %d (usage)", exitCode(err), exitUsage)
	}
	for _, want := range []string{"unknown topic", "address, change, code, conductor, context, cron, display, gui, messaging, mux, operator, restore, " + tutorialTopicName} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("skill bogus error %q missing %q", err.Error(), want)
		}
		if !strings.Contains(stderr, want) {
			t.Errorf("skill bogus stderr %q missing %q", stderr, want)
		}
	}
}

// TestSkillReservedTopicsEnumerates pins the toolkit-standard reserved topic:
// `rk skill topics` prints the content-topic names one per line (sorted, a
// trailing newline, nothing else) to stdout with empty stderr and exit 0 — the
// scriptable enumeration the shll composer reaches as `shll skill rk topics`.
func TestSkillReservedTopicsEnumerates(t *testing.T) {
	stdout, stderr, err := runSkill(t, "topics")
	if err != nil {
		t.Fatalf("skill topics err = %v, want nil (exit 0)", err)
	}
	want := strings.Join(skillTopicNames(), "\n") + "\n"
	if stdout != want {
		t.Errorf("skill topics stdout = %q, want %q", stdout, want)
	}
	if stderr != "" {
		t.Errorf("skill topics wrote to stderr: %q", stderr)
	}
}

// TestSkillReservedTopicsNameStaysReserved guards the reserved-name rule:
// `topics` must never become a content topic (no skillTopics key, no canonical
// page) — a key would leak it into skillTopicNames(), the Topics: help line,
// and the unknown-topic error message.
func TestSkillReservedTopicsNameStaysReserved(t *testing.T) {
	if _, ok := skillTopics[reservedTopicsName]; ok {
		t.Fatalf("skillTopics contains reserved name %q — the standard reserves it in every tool's topic namespace", reservedTopicsName)
	}
}

// TestSkillHelpEnumeratesTopics pins the help-text mandate: the long help
// carries a Topics: line naming every shipped content topic, so a caller
// consulting --help before paying the core bundle's context cost can see what
// exists. The line enumerates content topics only — never the reserved name.
func TestSkillHelpEnumeratesTopics(t *testing.T) {
	var topicsLine string
	for _, line := range strings.Split(skillCmd.Long, "\n") {
		if strings.HasPrefix(line, "Topics: ") {
			topicsLine = line
			break
		}
	}
	if want := "Topics: " + strings.Join(skillTopicNames(), ", "); topicsLine != want {
		t.Errorf("skillCmd.Long Topics: line = %q, want exactly %q", topicsLine, want)
	}
	for _, name := range skillTopicNames() {
		if name == reservedTopicsName {
			t.Errorf("skillTopicNames() includes reserved name %q", reservedTopicsName)
		}
	}
}

// TestSkillTooManyArgsFailsFast pins the MaximumNArgs(1)+usageArgs contract: a
// second positional arg is a usage error (exit 2) with empty stdout and the
// diagnostic on stderr — the validator rejects it before RunE runs, so no bundle
// is ever printed.
func TestSkillTooManyArgsFailsFast(t *testing.T) {
	stdout, stderr, err := runSkill(t, "display", "extra")
	if err == nil {
		t.Fatal("skill display extra err = nil, want a usage error")
	}
	if stdout != "" {
		t.Errorf("skill display extra wrote to stdout: %q, want empty", stdout)
	}
	if exitCode(err) != exitUsage {
		t.Errorf("skill display extra exit code = %d, want %d (usage)", exitCode(err), exitUsage)
	}
	if stderr == "" {
		t.Error("skill display extra wrote nothing to stderr, want the arg-count diagnostic")
	}
}

// TestSkillCoreIndexesEveryTopic pins discoverability: the core bundle is what
// an agent loads every session (and what the MCP server serves as its
// instructions), so a topic page it never names is a page no agent finds. Every
// shipped content topic must appear in the core bundle as `xk skill <topic>`.
func TestSkillCoreIndexesEveryTopic(t *testing.T) {
	for _, name := range skillTopicNames() {
		ref := "`xk skill " + name + "`"
		if !bytes.Contains(skillBundle, []byte(ref)) {
			t.Errorf("core bundle never names topic %q (want %s in its Topics index)", name, ref)
		}
	}
}

// skillTopicQuotedRe matches a quoted shell word. Quoted words are payloads
// (a message for `rk mux send`, a jq filter), never rk flags, so they are
// blanked before an invocation is parsed.
var skillTopicQuotedRe = regexp.MustCompile(`"[^"]*"|'[^']*'`)

// skillTopicPlaceholderRe matches a `<placeholder>` argument such as `<slug>`
// or `<absolute plan path>`. It is blanked like a quoted word so its `<` is not
// read as a redirect; a heredoc (`<<'EOF'`) and a real redirect (`< file`)
// never start with a letter after the `<`, so they still end the invocation.
var skillTopicPlaceholderRe = regexp.MustCompile(`<[A-Za-z][^<>]*>`)

// skillTopicOptionalRe matches an optional flag written in brackets, such as
// `[--mode <mode>]`; the brackets are dropped so the flag is still resolved.
var skillTopicOptionalRe = regexp.MustCompile(`\[(-[^\]]*)\]`)

// skillTopicCommandRe marks where an xk/rk invocation starts in a fenced shell
// line: `xk ` or `rk ` at line start or after whitespace, `(` or `$`.
var skillTopicCommandRe = regexp.MustCompile(`(?:^|[\s($])(?:xk|rk) `)

// skillTopicSeparators end an invocation: a comment, pipe, list operator,
// subshell close, or redirect.
var skillTopicSeparators = []string{" #", " |", "&&", ";", ")", " >", " <"}

// Fenced examples must name commands and flags from the live tree.
func TestSkillTopicCommandsResolve(t *testing.T) {
	for _, topic := range []string{"address", "restore", "context", "code", "conductor", "messaging", "display"} {
		t.Run(topic, func(t *testing.T) {
			assertSkillTopicExamples(t, skillTopics[topic])
		})
	}
}

// The example parser keeps the flags after a placeholder, on a continued
// line and inside optional brackets, so a renamed flag there still fails.
func TestSkillTopicInvocationsKeepEveryFlag(t *testing.T) {
	page := "```sh\n" +
		"rk operator -L <slug> --dir <repo> --json   # comment\n" +
		"rk cron add \"<wake text>\" -L <slug> --once \\\n" +
		"  --role conductor --fresh-after 1h\n" +
		"rk operator request conductor-plan --text <plan path> [--mode <mode>] --json\n" +
		"rk context save --name conductor <<'EOF_NOTE'\n" +
		"```\n"
	want := []string{
		"rk operator -L QUOTED --dir QUOTED --json",
		"rk cron add QUOTED -L QUOTED --once   --role conductor --fresh-after 1h",
		"rk operator request conductor-plan --text QUOTED --mode QUOTED --json",
		"rk context save --name conductor",
	}
	if got := skillTopicInvocations([]byte(page)); !slices.Equal(got, want) {
		t.Errorf("invocations = %q, want %q", got, want)
	}
}

func assertSkillTopicExamples(t *testing.T, content []byte) {
	t.Helper()
	checked := 0
	for _, invocation := range skillTopicInvocations(content) {
		if assertSkillTopicCommand(t, invocation) {
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("topic shows no rk commands in fenced blocks")
	}
}

// skillTopicInvocations returns every rk invocation in the content's fenced
// blocks, with continued lines joined, quoted words and placeholders blanked
// to QUOTED, optional-flag brackets dropped, and each cut at its first
// separator.
func skillTopicInvocations(content []byte) []string {
	var invocations []string
	inFence := false
	pending := ""
	for _, line := range strings.Split(string(content), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inFence = !inFence
			pending = ""
			continue
		}
		if !inFence {
			continue
		}
		if cont, ok := strings.CutSuffix(line, "\\"); ok {
			pending += cont
			continue
		}
		line, pending = pending+line, ""
		line = skillTopicQuotedRe.ReplaceAllString(line, "QUOTED")
		line = skillTopicPlaceholderRe.ReplaceAllString(line, "QUOTED")
		line = skillTopicOptionalRe.ReplaceAllString(line, "$1")
		for _, loc := range skillTopicCommandRe.FindAllStringIndex(line, -1) {
			invocation := line[loc[1]-len("rk "):]
			for _, sep := range skillTopicSeparators {
				if i := strings.Index(invocation, sep); i >= 0 {
					invocation = invocation[:i]
				}
			}
			invocations = append(invocations, strings.TrimSpace(invocation))
		}
	}
	return invocations
}

// assertSkillTopicCommand resolves one rk invocation against rootCmd: the
// leading words must walk to a runnable command (a group command left with a
// non-flag word means a misspelt or removed subcommand), and every --long or
// -s flag token must be a local or inherited flag of that command. A bare
// `rk` with no command word (the `command -v rk` gate) is a mention, not an
// invocation: it reports false and checks nothing.
func assertSkillTopicCommand(t *testing.T, invocation string) bool {
	t.Helper()
	fields := strings.Fields(invocation)[1:]
	var words []string
	for _, f := range fields {
		if strings.HasPrefix(f, "-") || strings.ContainsAny(f, "<>$%=@~/") || f == "QUOTED" {
			break
		}
		words = append(words, f)
	}
	if len(words) == 0 {
		return false
	}
	cmd, rest, err := rootCmd.Find(words)
	if err != nil || cmd == rootCmd {
		t.Errorf("%q: no rk command for %v (err %v)", invocation, words, err)
		return true
	}
	if cmd.HasSubCommands() && len(rest) > 0 {
		t.Errorf("%q: %q has no subcommand %q", invocation, cmd.CommandPath(), rest[0])
	}
	if !cmd.Runnable() {
		t.Errorf("%q: %q is not runnable", invocation, cmd.CommandPath())
	}
	for _, f := range fields {
		var flagFound bool
		switch {
		case strings.HasPrefix(f, "--"):
			name := strings.SplitN(strings.TrimPrefix(f, "--"), "=", 2)[0]
			flagFound = cmd.Flags().Lookup(name) != nil || cmd.InheritedFlags().Lookup(name) != nil
		case len(f) == 2 && f[0] == '-':
			short := f[1:]
			flagFound = cmd.Flags().ShorthandLookup(short) != nil || cmd.InheritedFlags().ShorthandLookup(short) != nil
		default:
			continue
		}
		if !flagFound {
			t.Errorf("%q: %q has no flag %s", invocation, cmd.CommandPath(), f)
		}
	}
	return true
}

// restoreTopicMCPCallRe finds a tool call written as `tool(input, input)` in
// the restore page's MCP section.
var restoreTopicMCPCallRe = regexp.MustCompile("`([a-z_]+)\\(([a-z_, ]*)\\)`")

// TestSkillRestoreTopicMCPToolsResolve is the MCP half of the restore page's
// drift guard: every `tool(input, …)` the page's "Over MCP" section shows must
// be a row of the compiled-in MCP policy table, and every input it names must
// be one of that row's inputs. An MCP-only agent runs the procedure from this
// section, so a renamed tool or input fails here, not mid-recovery.
func TestSkillRestoreTopicMCPToolsResolve(t *testing.T) {
	page := string(skillRestoreTopic)
	start := strings.Index(page, "\n## Over MCP\n")
	if start < 0 {
		t.Fatal("restore topic has no `## Over MCP` section")
	}
	section := page[start+1:]
	if end := strings.Index(section[len("## Over MCP\n"):], "\n## "); end >= 0 {
		section = section[:len("## Over MCP\n")+end]
	}
	inputs := map[string]map[string]bool{}
	for _, row := range mcp.Table {
		names := map[string]bool{}
		for _, arg := range row.Args {
			if arg.Name != "" {
				names[arg.Name] = true
			}
		}
		inputs[row.Tool] = names
	}
	calls := restoreTopicMCPCallRe.FindAllStringSubmatch(section, -1)
	if len(calls) == 0 {
		t.Fatal("restore topic's MCP section shows no tool(input) calls")
	}
	for _, call := range calls {
		tool, args := call[1], call[2]
		names, ok := inputs[tool]
		if !ok {
			t.Errorf("%s: no MCP tool %q", call[0], tool)
			continue
		}
		for _, arg := range strings.Split(args, ",") {
			if arg = strings.TrimSpace(arg); arg != "" && !names[arg] {
				t.Errorf("%s: tool %q has no input %q", call[0], tool, arg)
			}
		}
	}
}

// TestSkillCoreNamesTopicTool pins MCP discovery: the core bundle is the MCP
// server's instructions and its Topics index reads `rk skill <topic>`, which
// an MCP-only agent cannot run, so the bundle must name the tool that serves
// the same pages.
func TestSkillCoreNamesTopicTool(t *testing.T) {
	if !bytes.Contains(skillBundle, []byte("`skill_topic`")) {
		t.Error("core bundle never names the `skill_topic` MCP tool")
	}
}

// The operator topic loads its tool knowledge from the installed bundles,
// deterministically, the way the legacy skill's helper partials did.
func TestOperatorTopicLoadsToolBundles(t *testing.T) {
	topic := string(skillTopics["operator"])
	for _, want := range []string{"## Tools", "`shll skill`", "`xk skill`", "`shll skill fab-kit`", "`shll skill <tool>`"} {
		if !strings.Contains(topic, want) {
			t.Errorf("operator topic missing %q", want)
		}
	}
}

// The operator topic's worktree commands match the run rules: wt makes and
// removes temporary worktrees, hand spawns pass their base through riff, and
// raw git worktree commands never appear.
func TestOperatorTopicWorktreeCommands(t *testing.T) {
	topic := string(skillTopics["operator"])
	for _, want := range []string{
		"xk riff -L <server> -- --base origin/<branch> --fetch", "--kind pane",
		"wt create --temp <observed-head-sha> --fetch --json", "wt delete <tmp-name> --non-interactive",
		"xk riff -L <server> -- --pr <n>", "`wt` refuses `--reuse` together with `--base` or `--fetch`",
	} {
		if !strings.Contains(topic, want) {
			t.Errorf("operator topic missing %q", want)
		}
	}
	if strings.Contains(topic, "git worktree") {
		t.Error("operator topic still carries a raw `git worktree` command")
	}
}

// The conductor topic keeps the commands and rules a Conductor depends on: the
// plan-done subscription that wakes it on its home server, the hand-over lane,
// its note, its notifications and the retire command. It never sets a
// repeating entry (the Conductor is woken, it does not poll) and never types
// into another agent's pane.
func TestConductorTopicRules(t *testing.T) {
	topic := string(skillTopics["conductor"])
	for _, want := range []string{
		"--once --wake-on plan-done --group <slug>",
		"--role conductor --target-server rk-daemon",
		"--if-absent respawn --respawn xk --respawn conductor --fresh-after 1h",
		"xk operator request conductor-plan -L <slug>",
		"**Subscribe before handing over.**",
		"xk operator autopilot status -L <slug> --json",
		"**An old queue blocks the plan.**",
		"`kickoff: undelivered`",
		"xk context load conductor",
		"xk context save --name conductor",
		"--title Conductor",
		"tmux -L <workspace> kill-server",
	} {
		if !strings.Contains(topic, want) {
			t.Errorf("conductor topic missing %q", want)
		}
	}
	for _, banned := range []string{"--every", "--backoff", "--idle-every", "--cron", "xk mux send", "rk mux send"} {
		if strings.Contains(topic, banned) {
			t.Errorf("conductor topic carries %q", banned)
		}
	}
}

func TestSkillCanonicalTabURLCoverage(t *testing.T) {
	checks := []struct {
		name    string
		content []byte
		wants   []string
	}{
		{
			name:    "address",
			content: skillAddressTopic,
			wants:   []string{"xk tab url", "xk whoami", "IsSelf", "RK_MCP_TOOL_CHILD=1", "#web/<n>"},
		},
		{
			name:    "core",
			content: skillBundle,
			wants:   []string{"xk tab url", "[host/]{server}/@N", "IsSelf", "xk skill address"},
		},
		{
			name:    "messaging",
			content: skillMessagingTopic,
			wants:   []string{"## Paste-a-URL handoff pattern", "xk tab url", "xk mux capture https://", "IsSelf"},
		},
		{
			name:    "mux",
			content: skillMuxTopic,
			wants:   []string{"https://…/{server}/{N}[#%P]", "[host/]{server}/@N", "IsSelf"},
		},
		{
			name:    "conductor",
			content: skillConductorTopic,
			wants:   []string{"| Workspace | Operator | Plan |", "canonical tab URL", "canonical tab `url`"},
		},
		{
			name:    "operator",
			content: skillOperatorTopic,
			wants:   []string{"Speak canonical tab URLs natively", "tab_url", "[host/]{server}/@N"},
		},
		{
			name:    "context",
			content: skillContextTopic,
			wants:   []string{"`tab_url`", "<canonicalUrl>/{server}/{N}"},
		},
		{
			name:    "display",
			content: skillDisplayTopic,
			wants:   []string{"xk tab url", "<canonicalUrl>/{server}/{N}", "[host/]{server}/@N"},
		},
	}
	for _, tc := range checks {
		t.Run(tc.name, func(t *testing.T) {
			text := string(tc.content)
			for _, want := range tc.wants {
				if !strings.Contains(text, want) {
					t.Errorf("%s skill content missing %q", tc.name, want)
				}
			}
		})
	}
}
