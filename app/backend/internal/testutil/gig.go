package testutil

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"hexokit/internal/gigfacts/gigfactstest"
)

// GigWho describes the `result` of a canned `gig who --json` envelope.
// Zero values give a plain Claude session: start `claude`, run `claude -p`,
// stdin prompt, skill prefix "/", registered and headless capable.
type GigWho struct {
	Start       []string
	Run         []string
	NoRun       bool
	Prompt      string
	Env         map[string]string
	SkillPrefix string
	// StartPrompt is the row's start_prompt key, rendered only when non-empty
	// (gig omits it for CLIs whose start command takes no opening prompt, so
	// a kimi or gemini stub stays unset).
	StartPrompt string
	// CLI is gig's resolved definition name; empty derives the basename of
	// Start's first element.
	CLI          string
	Unregistered bool
	// Raw replaces the whole stdout when non-empty (malformed-envelope cases).
	Raw string
}

// JSON renders the schema-1 envelope `gig who --json` prints.
func (w GigWho) JSON() string {
	if w.Raw != "" {
		return w.Raw
	}
	start, run, prompt, prefix, cli := w.Start, w.Run, w.Prompt, w.SkillPrefix, w.CLI
	startPrompt := w.StartPrompt
	if start == nil {
		start = []string{"claude", "--dangerously-skip-permissions"}
	}
	if run == nil && !w.NoRun {
		run = []string{"claude", "-p", "--dangerously-skip-permissions"}
	}
	if prompt == "" {
		prompt = "stdin"
	}
	if prefix == "" {
		prefix = "/"
	}
	env := w.Env
	if env == nil {
		env = map[string]string{}
	}
	if cli == "" && len(start) > 0 {
		cli = filepath.Base(start[0])
	}
	if cli == "" {
		cli = "claude"
	}
	result := map[string]any{
		"cli":          cli,
		"command":      map[string]any{"start": start, "run": run, "prompt": prompt},
		"env":          env,
		"can":          map[string]any{"run": !w.NoRun},
		"skill_prefix": prefix,
		"registered":   !w.Unregistered,
	}
	if startPrompt != "" {
		result["start_prompt"] = startPrompt
	}
	doc := map[string]any{
		"schema":   1,
		"result":   result,
		"sources":  []any{},
		"warnings": []any{},
	}
	out, _ := json.Marshal(doc)
	return string(out)
}

// GigChatPath is one scripted `gig chat path <ref> --json` answer.
type GigChatPath struct {
	// Path is result.path. Ignored when Exit is non-zero.
	Path string
	// Export marks kind "export" (opencode's materialized file) instead of
	// "file".
	Export bool
	// CLI overrides result.cli; "" derives the ref's provider half.
	CLI string
	// Chat / ID override result.chat / result.id; "" derives them from the
	// requested ref. Used to script an answer that names ANOTHER chat.
	Chat string
	ID   string
	// Exit scripts a non-zero exit — 1 (not found / cannot locate) or 2
	// (invalid ref / unknown CLI) — with Message on stderr (default wording
	// mirrors gig's).
	Exit    int
	Message string
}

// GigChatStats is one scripted `gig chat stats <ref> --json` answer.
type GigChatStats struct {
	Chat           string
	CLI            string
	ID             string
	Model          *string
	Effort         *string
	UsedTokens     int
	CapacityTokens *int
	OutputTokens   *int
	TPS            *float64
	ObservedAt     string
	Exit           int
	Message        string
}

// JSON renders the schema-1 envelope for one `gig chat stats` answer.
func (a GigChatStats) JSON(ref string) string {
	cli := a.CLI
	if cli == "" {
		cli, _, _ = strings.Cut(ref, ":")
	}
	id := a.ID
	if id == "" {
		id = ref[strings.IndexByte(ref, ':')+1:]
	}
	chat := a.Chat
	if chat == "" {
		chat = ref
	}
	observedAt := a.ObservedAt
	if observedAt == "" {
		observedAt = "2026-12-12T05:07:46Z"
	}
	return GigResult(map[string]any{
		"chat":            chat,
		"cli":             cli,
		"id":              id,
		"model":           a.Model,
		"effort":          a.Effort,
		"used_tokens":     a.UsedTokens,
		"capacity_tokens": a.CapacityTokens,
		"output_tokens":   a.OutputTokens,
		"tps":             a.TPS,
		"observed_at":     observedAt,
	})
}

// GigChatExport is one scripted `gig chat export <ref> [--out <path>] --json` answer.
type GigChatExport struct {
	ID             string
	Path           string
	Archive        string
	TurnCount      int
	Digest         string
	Redacted       bool
	HasNative      bool
	HasSummary     bool
	ExportedAt     string
	ArchiveContent string
	Exit           int
	Message        string
}

// JSON renders the schema-1 envelope for one `gig chat export` answer.
func (e GigChatExport) JSON() string {
	id := e.ID
	if id == "" {
		id = "261215-abc123"
	}
	path := e.Path
	if path == "" {
		path = "/state/gig/exports/" + id
	}
	digest := e.Digest
	if digest == "" {
		digest = "sha256:deadbeef"
	}
	exportedAt := e.ExportedAt
	if exportedAt == "" {
		exportedAt = "2026-12-15T10:00:00Z"
	}
	return GigResult(map[string]any{
		"id":          id,
		"path":        path,
		"archive":     e.Archive,
		"turn_count":  e.TurnCount,
		"digest":      digest,
		"redacted":    e.Redacted,
		"has_native":  e.HasNative,
		"has_summary": e.HasSummary,
		"exported_at": exportedAt,
	})
}

// GigChatExportRender is one scripted `gig chat export render <id> --format md --json` answer.
type GigChatExportRender struct {
	ID       string
	Format   string
	Markdown string
	Out      string
	Exit     int
	Message  string
}

// JSON renders the schema-1 envelope for one `gig chat export render` answer.
func (r GigChatExportRender) JSON(exportID string) string {
	id := r.ID
	if id == "" {
		id = exportID
	}
	format := r.Format
	if format == "" {
		format = "md"
	}
	return GigResult(map[string]any{
		"id":       id,
		"format":   format,
		"markdown": r.Markdown,
		"out":      r.Out,
	})
}

// GigSwitch is one scripted `gig switch <source> ... --prepare --json` answer.
type GigSwitch struct {
	Mode        string
	ExportID    string
	CLI         string
	Model       string
	Effort      string
	Chat        string
	Path        string
	Cwd         string
	Argv        []string
	Env         map[string]string
	StartPrompt string
	Prompt      string
	Exit        int
	Message     string
	// Raw replaces stdout verbatim when non-empty.
	Raw string
}

// JSON renders the schema-1 envelope `gig switch --prepare --json` prints.
// When Cwd is empty, cwdToken is placed in result.cwd for runtime --cwd
// substitution by writeGig.
func (s GigSwitch) JSON(src string) string {
	if s.Raw != "" {
		return s.Raw
	}
	mode := s.Mode
	if mode == "" {
		mode = "canonical"
	}
	exportID := s.ExportID
	if exportID == "" {
		exportID = "261216-stub01"
	}
	cli := s.CLI
	if cli == "" && len(s.Argv) > 0 {
		cli = filepath.Base(s.Argv[0])
	}
	if cli == "" {
		cli = "codex"
	}
	argv := s.Argv
	if argv == nil {
		argv = []string{cli}
	}
	env := s.Env
	if env == nil {
		env = map[string]string{}
	}
	cwd := s.Cwd
	if cwd == "" {
		cwd = cwdToken
	}
	originCLI, originID, _ := strings.Cut(src, ":")
	var chatVal any
	if s.Chat != "" {
		chatVal = s.Chat
	}
	var promptVal any
	if s.Prompt != "" {
		promptVal = s.Prompt
	}
	return GigResult(map[string]any{
		"mode":            mode,
		"export_id":       exportID,
		"origin":          map[string]any{"cli": originCLI, "id": originID, "cwd": cwd},
		"cli":             cli,
		"model":           s.Model,
		"effort":          s.Effort,
		"chat":            chatVal,
		"path":            s.Path,
		"cwd":             cwd,
		"argv":            argv,
		"env":             env,
		"start_prompt":    s.StartPrompt,
		"prompt":          promptVal,
		"transcript_path": "",
		"summary_path":    nil,
	})
}

const cwdToken = "⟦cwd⟧"

func writeSwitchArm(b *strings.Builder, key, src string, s GigSwitch) {
	b.WriteString("        " + shQuote(key) + ")\n")
	if s.Exit != 0 {
		if s.Raw != "" {
			b.WriteString("          printf '%s\\n' " + shQuote(s.Raw) + "\n")
			if s.Message != "" {
				b.WriteString("          echo " + shQuote(s.Message) + " >&2\n")
			}
			b.WriteString("          exit " + itoa(s.Exit) + " ;;\n")
			return
		}
		code := "operational"
		if s.Exit == 2 {
			code = "usage"
		}
		msg := s.Message
		if msg == "" {
			msg = "gig: switch refused"
		}
		b.WriteString("          printf '%s\\n' " + shQuote(GigRefusal(code, msg)) + "\n")
		b.WriteString("          echo " + shQuote(msg) + " >&2; exit " + itoa(s.Exit) + " ;;\n")
		return
	}
	doc := s.JSON(src)
	if count := strings.Count(doc, cwdToken); count > 0 {
		format := strings.ReplaceAll(doc, "%", "%%")
		format = strings.ReplaceAll(format, cwdToken, "%s")
		b.WriteString("          printf " + shQuote(format+`\n`) + strings.Repeat(" \"$sw_cwd\"", count) + "; exit 0 ;;\n")
		return
	}
	b.WriteString("          printf '%s\\n' " + shQuote(doc) + "; exit 0 ;;\n")
}

// GigWhoChat is one scripted `gig who <role> --resume|--fork <ref> --json`
// answer. Zero values derive from the fixture row of the ref's provider: the
// start argv plus its chat.resume/chat.fork arguments ({id} substituted, the
// definition's other placeholders dropped), skill_prefix and start_prompt.
type GigWhoChat struct {
	Start       []string
	SkillPrefix string
	StartPrompt string
	// Exit scripts a non-zero exit — 1 (the CLI lacks the capability) or 2
	// (bad id / unknown CLI) — with Message on stderr (default wording
	// mirrors gig's).
	Exit    int
	Message string
}

// chatPathJSON renders the schema-1 envelope for one `gig chat path` answer.
func (a GigChatPath) JSON(ref string) string {
	cli := a.CLI
	if cli == "" {
		cli, _, _ = strings.Cut(ref, ":")
	}
	kind := "file"
	if a.Export {
		kind = "export"
	}
	id := a.ID
	if id == "" {
		id = ref[strings.IndexByte(ref, ':')+1:]
	}
	chat := a.Chat
	if chat == "" {
		chat = ref
	}
	return GigResult(map[string]any{
		"chat": chat, "cli": cli, "id": id, "path": a.Path, "kind": kind,
	})
}

// deriveWhoChat builds the default resume/fork answer for a ref whose
// provider the fixture defines: the row's start argv (placeholder-free form)
// plus its chat resume/fork arguments with {id} substituted. ok is false when
// the provider is unknown or lacks the capability — the caller emits gig's
// refusal instead.
func deriveWhoChat(clis []gigfactstest.FactCLI, ref string, fork bool) (GigWhoChat, bool) {
	provider, _, _ := strings.Cut(ref, ":")
	for _, c := range clis {
		if c.Name != provider {
			continue
		}
		argv, capable := c.ChatResume, c.CanResume
		if fork {
			argv, capable = c.ChatFork, c.CanFork
		}
		if !capable || len(argv) == 0 {
			return GigWhoChat{}, false
		}
		resumed := make([]string, 0, len(c.Start)+len(argv))
		resumed = append(resumed, dropPlaceholders(c.Start)...)
		for _, arg := range argv {
			resumed = append(resumed, strings.ReplaceAll(arg, "{id}", ref[strings.IndexByte(ref, ':')+1:]))
		}
		return GigWhoChat{Start: resumed, SkillPrefix: c.SkillPrefix, StartPrompt: c.StartPrompt}, true
	}
	return GigWhoChat{}, false
}

// dropPlaceholders removes arguments carrying {model}/{effort}/{dir}/{role}
// and a preceding valueless flag, mirroring gig's empty-placeholder drop rule
// for a stub that resolves no role inputs.
func dropPlaceholders(argv []string) []string {
	out := make([]string, 0, len(argv))
	for _, arg := range argv {
		if strings.Contains(arg, "{") {
			if len(out) > 0 && strings.HasPrefix(out[len(out)-1], "-") && !strings.Contains(out[len(out)-1], "{") {
				out = out[:len(out)-1]
			}
			continue
		}
		out = append(out, arg)
	}
	return out
}

// sortedKeys lists a map's keys in sorted order so the generated script's case
// arms are deterministic.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// writeChatPathCase emits one `gig chat path` case arm for a scripted ref.
func writeChatPathCase(b *strings.Builder, ref string, a GigChatPath) {
	b.WriteString("          " + shQuote(ref) + ")\n")
	if a.Exit != 0 {
		msg := a.Message
		if msg == "" {
			if a.Exit == 2 {
				msg = "invalid chat id"
			} else {
				msg = "chat " + ref + " not found"
			}
		}
		writeRefusal(b, msg, a.Exit)
		return
	}
	b.WriteString("            printf '%s\\n' " + shQuote(a.JSON(ref)) + "; exit 0 ;;\n")
}

// writeChatStatsCase emits one `gig chat stats` case arm for a scripted ref.
func writeChatStatsCase(b *strings.Builder, ref string, a GigChatStats) {
	b.WriteString("          " + shQuote(ref) + ")\n")
	if a.Exit != 0 {
		msg := a.Message
		if msg == "" {
			if a.Exit == 2 {
				msg = "invalid chat id"
			} else {
				msg = "no current-window usage measurement yet"
			}
		}
		writeRefusal(b, msg, a.Exit)
		return
	}
	b.WriteString("            printf '%s\\n' " + shQuote(a.JSON(ref)) + "; exit 0 ;;\n")
}

func toOctalEscape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		fmt.Fprintf(&b, "\\%03o", s[i])
	}
	return b.String()
}

func writeChatExportCase(b *strings.Builder, ref string, e GigChatExport) {
	b.WriteString("              " + shQuote(ref) + ")\n")
	if e.Exit != 0 {
		msg := e.Message
		if msg == "" {
			if e.Exit == 2 {
				msg = "invalid chat id"
			} else {
				msg = "chat " + ref + " not found"
			}
		}
		b.WriteString("                printf '%s\\n' " + shQuote(GigRefusal("operational", msg)) + "\n")
		b.WriteString("                echo " + shQuote(msg) + " >&2; exit " + itoa(e.Exit) + " ;;\n")
		return
	}
	if e.ArchiveContent != "" {
		b.WriteString("                if [ -n \"$out_path\" ]; then printf '" + toOctalEscape(e.ArchiveContent) + "' > \"$out_path\"; fi\n")
	}
	b.WriteString("                printf '%s\\n' " + shQuote(e.JSON()) + "; exit 0 ;;\n")
}

func writeChatExportRenderCase(b *strings.Builder, exportID string, r GigChatExportRender) {
	b.WriteString("              " + shQuote(exportID) + ")\n")
	if r.Exit != 0 {
		msg := r.Message
		if msg == "" {
			if r.Exit == 2 {
				msg = "invalid export id"
			} else {
				msg = "export " + exportID + " not found"
			}
		}
		b.WriteString("                printf '%s\\n' " + shQuote(GigRefusal("operational", msg)) + "\n")
		b.WriteString("                echo " + shQuote(msg) + " >&2; exit " + itoa(r.Exit) + " ;;\n")
		return
	}
	b.WriteString("                printf '%s\\n' " + shQuote(r.JSON(exportID)) + "; exit 0 ;;\n")
}

// writeRefusal emits a non-zero exit the way real gig refuses: the schema-1
// error envelope on stdout (gigsettings.classify reads it) and the message on
// stderr.
func writeRefusal(b *strings.Builder, msg string, exit int) {
	b.WriteString("            printf '%s\\n' " + shQuote(GigRefusal("operational", msg)) + "\n")
	b.WriteString("            echo " + shQuote(msg) + " >&2; exit " + itoa(exit) + " ;;\n")
}

// chatIDToken marks where the runtime chat id goes inside a derived who
// answer's JSON; the wildcard case arms interpolate it through printf %s.
const chatIDToken = "⟦id⟧"

// writeWhoChatScan emits the --resume/--fork scan at the head of the who case:
// the first flag wins, then a per-mode case answers scripted refs verbatim,
// fixture providers by derivation (or gig's capability refusal), and anything
// else with gig's unknown-CLI exit 2.
func writeWhoChatScan(b *strings.Builder, g GigStub) {
	b.WriteString("    mode=''; ref=''; prev=''\n")
	b.WriteString("    for a in \"$@\"; do if [ \"$prev\" = '--resume' ] || [ \"$prev\" = '--fork' ]; then mode=\"$prev\"; ref=\"$a\"; break; fi; prev=\"$a\"; done\n")
	b.WriteString("    if [ -n \"$mode\" ]; then\n")
	b.WriteString("      id=\"${ref#*:}\"\n")
	for _, mode := range []string{"--resume", "--fork"} {
		scripted := g.WhoResume
		if mode == "--fork" {
			scripted = g.WhoFork
		}
		b.WriteString("      if [ \"$mode\" = " + shQuote(mode) + " ]; then\n        case \"$ref\" in\n")
		for _, ref := range sortedKeys(scripted) {
			writeWhoChatCase(b, ref, scripted[ref])
		}
		for _, c := range fixtureCLIs(g) {
			writeDerivedWhoChatCase(b, c, mode == "--fork")
		}
		b.WriteString("          *) echo 'gig: unknown CLI' >&2; exit 2 ;;\n")
		b.WriteString("        esac\n      fi\n")
	}
	b.WriteString("      echo 'gig: unscripted chat mode' >&2; exit 2\n    fi\n")
}

// writeWhoChatCase emits one scripted `gig who --resume|--fork` case arm. The
// ref is quoted whole — a scripted arm matches one literal reference.
func writeWhoChatCase(b *strings.Builder, ref string, a GigWhoChat) {
	b.WriteString("          " + shQuote(ref) + ")\n")
	if a.Exit != 0 {
		msg := a.Message
		if msg == "" {
			msg = "gig: chat refused"
		}
		writeRefusal(b, msg, a.Exit)
		return
	}
	b.WriteString("            printf '%s\\n' " + shQuote(a.JSON(ref)) + "; exit 0 ;;\n")
}

// writeDerivedWhoChatCase emits the wildcard arm for one fixture CLI: the
// capable answer with the runtime id interpolated, or gig's capability
// refusal. The CLI name is quoted and the trailing * stays a glob.
func writeDerivedWhoChatCase(b *strings.Builder, c gigfactstest.FactCLI, fork bool) {
	word := "resume"
	capable := c.CanResume && len(c.ChatResume) > 0
	if fork {
		word = "fork"
		capable = c.CanFork && len(c.ChatFork) > 0
	}
	b.WriteString("          " + shQuote(c.Name) + ":*)\n")
	if !capable {
		msg := fmt.Sprintf("%s cannot %s a chat (no chat.%s in its definition)", c.Name, word, word)
		writeRefusal(b, msg, 1)
		return
	}
	answer, _ := deriveWhoChat([]gigfactstest.FactCLI{c}, c.Name+":"+chatIDToken, fork)
	doc := answer.JSON(c.Name + ":" + chatIDToken)
	count := strings.Count(doc, chatIDToken)
	// The JSON is printf's FORMAT (the token marks the %s the runtime id
	// fills); every other literal % doubles so the format keeps its shape.
	format := strings.ReplaceAll(doc, "%", "%%")
	format = strings.ReplaceAll(format, chatIDToken, "%s")
	b.WriteString("            printf " + shQuote(format+`\n`) + strings.Repeat(" \"$id\"", count) + "; exit 0 ;;\n")
}

// whoChatJSON renders the schema-1 envelope for one `gig who --resume|--fork`
// answer.
func (a GigWhoChat) JSON(ref string) string {
	cli, _, _ := strings.Cut(ref, ":")
	start, prefix, startPrompt := a.Start, a.SkillPrefix, a.StartPrompt
	if prefix == "" {
		prefix = "/"
	}
	result := map[string]any{
		"cli":          cli,
		"command":      map[string]any{"start": start},
		"skill_prefix": prefix,
		"chat":         ref,
	}
	if startPrompt != "" {
		result["start_prompt"] = startPrompt
	}
	return GigResult(result)
}

// GigStub configures the fake `gig` binary WriteGig installs.
type GigStub struct {
	// Who is the stdout of `gig who`; a zero GigWho prints a plain Claude session.
	Who GigWho
	// WhoExit makes `gig who` exit with this code (stdout empty) when non-zero.
	WhoExit int
	// CLIsFull is the stdout of `gig clis --json --full`; empty answers with the
	// committed v0.5.3 fixture. CLIsFullExit makes it fail (stderr, no stdout).
	CLIsFull     string
	CLIsFullExit int
	// SkillsDirs is the stdout of `gig skills dirs --json` (installed CLIs);
	// empty derives the rows from CLIsFull's definitions. SkillsDirsByCLI holds
	// per-CLI answers for `gig skills dirs <cli> --json`; a CLI absent from the
	// map derives from CLIsFull, and a CLI the definitions do not name exits 1
	// with gig's unknown-CLI error envelope. SkillsDirsExit fails every row read.
	SkillsDirs      string
	SkillsDirsByCLI map[string]string
	SkillsDirsExit  int
	// FailPreset makes `gig who` exit 1 with gig's error envelope whenever
	// `--preset <FailPreset>` is among its arguments.
	FailPreset string
	// RoleLs is the stdout of `gig role ls`; RoleLsExit makes it fail.
	RoleLs     string
	RoleLsExit int
	// PresetLs is the stdout of `gig preset ls`; PresetLsExit makes it fail.
	PresetLs     string
	PresetLsExit int
	// HookLs is the stdout of `gig hook ls`; HookLsExit makes it fail.
	HookLs     string
	HookLsExit int
	// EventsInstall and EventsRemove are the stdout of `gig events install` and
	// `gig events rm`; empty derives an envelope from the fixture's installed
	// CLIs (would-write/would-remove under --dry-run, written/removed
	// otherwise). The *Exit fields print the configured document and then exit
	// with that code, so a `failed` row and gig's exit-1-with-envelope contract
	// are both reachable.
	EventsInstall     string
	EventsInstallExit int
	EventsRemove      string
	EventsRemoveExit  int
	// EventsStatus is the stdout of `gig events status --json`; empty derives
	// one current hexokit row per fixture CLI. EventsStatusExit prints the rows
	// and exits with that code (gig exits 1 when a row is stale or dangling).
	EventsStatus     string
	EventsStatusExit int
	// HookAddExit and HookRmExit make `gig hook add` / `gig hook rm` fail with a
	// message on stderr.
	HookAddExit int
	HookRmExit  int
	// ChatPaths scripts `gig chat path <ref> --json` per ref. A ref with no
	// scripted answer exits 1 with gig's not-found wording, so a test controls
	// exactly which chats exist.
	ChatPaths map[string]GigChatPath
	// ChatStats scripts `gig chat stats <ref> --json` per ref. A ref with no
	// scripted answer exits 1 with gig's no-measurement wording.
	ChatStats map[string]GigChatStats
	// ChatExports scripts `gig chat export <ref> [--out <path>] --json` per ref.
	ChatExports map[string]GigChatExport
	// ChatExportRenders scripts `gig chat export render <id> --format md --json` per export ID.
	ChatExportRenders map[string]GigChatExportRender
	// WhoResume / WhoFork script `gig who <role> --resume|--fork <ref> --json`
	// per ref. A ref with no scripted answer derives from the fixture row of
	// its provider: the capable answer (start argv + chat.resume/fork
	// arguments, {id} substituted, definition placeholders dropped), or exit
	// 1 with gig's capability message when the row lacks it; an unknown
	// provider exits 2.
	WhoResume map[string]GigWhoChat
	WhoFork   map[string]GigWhoChat
	// Switch scripts `gig switch <source> [--preset <p> | --cli <c>] --cwd <dir> --prepare --json`.
	// Keys may be "<source>|<preset>", "<source>|--cli:<cli>", or "<source>" (fallback).
	Switch map[string]GigSwitch
}

// GigCall is one recorded invocation of the fake gig.
type GigCall struct {
	Argv []string
	Cwd  string
	// Stdin is the first line the process read from stdin (scripted stubs only).
	Stdin string
	// Env holds TMUX_PANE, TMUX and FAB_AGENT_PRESET as the process saw them;
	// a variable that was unset is absent.
	Env map[string]string
}

var gigRecordedEnv = []string{"TMUX_PANE", "TMUX", "FAB_AGENT_PRESET"}

// WriteGig writes an executable fake `gig` into dir and returns the path of
// the log it appends one block per invocation to (read it with ReadGigCalls).
// The script uses only shell builtins, so it runs with PATH holding nothing but
// its own directory, and never touches the real ~/.config/gig.
func WriteGig(t *testing.T, dir string, g GigStub) string {
	t.Helper()
	log, err := writeGig(dir, g)
	if err != nil {
		t.Fatalf("write gig stub: %v", err)
	}
	return log
}

// WriteGigMain is WriteGig for a TestMain, where there is no *testing.T. It
// panics on a write failure.
func WriteGigMain(dir string, g GigStub) string {
	log, err := writeGig(dir, g)
	if err != nil {
		panic(err)
	}
	return log
}

func writeGig(dir string, g GigStub) (string, error) {
	log := filepath.Join(dir, "gig-calls.log")

	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("{\n  echo '--CALL--'\n  for a in \"$@\"; do printf 'A:%s\\n' \"$a\"; done\n  printf 'CWD:%s\\n' \"$(pwd)\"\n")
	for _, name := range gigRecordedEnv {
		b.WriteString("  [ -n \"${" + name + "+x}\" ] && printf 'E:" + name + "=%s\\n' \"$" + name + "\"\n")
	}
	b.WriteString("} >> " + shQuote(log) + "\n")
	b.WriteString("case \"$1\" in\n")
	b.WriteString("  chat)\n    case \"$2\" in\n      path)\n")
	b.WriteString("        case \"$3\" in\n")
	for _, ref := range sortedKeys(g.ChatPaths) {
		writeChatPathCase(&b, ref, g.ChatPaths[ref])
	}
	b.WriteString("          *) printf '{\"schema\":1,\"error\":{\"code\":\"operational\",\"message\":\"chat %s not found\"}}\\n' \"$3\"; echo \"chat $3 not found\" >&2; exit 1 ;;\n")
	b.WriteString("        esac ;;\n      stats)\n")
	b.WriteString("        case \"$3\" in\n")
	for _, ref := range sortedKeys(g.ChatStats) {
		writeChatStatsCase(&b, ref, g.ChatStats[ref])
	}
	b.WriteString("          *) printf '{\"schema\":1,\"error\":{\"code\":\"operational\",\"message\":\"no current-window usage measurement yet\"}}\\n'; echo \"no current-window usage measurement yet\" >&2; exit 1 ;;\n")
	b.WriteString("        esac ;;\n      export)\n")
	b.WriteString("        case \"$3\" in\n          render)\n")
	b.WriteString("            case \"$4\" in\n")
	for _, id := range sortedKeys(g.ChatExportRenders) {
		writeChatExportRenderCase(&b, id, g.ChatExportRenders[id])
	}
	b.WriteString("              *) printf '{\"schema\":1,\"error\":{\"code\":\"operational\",\"message\":\"export %s not found\"}}\\n' \"$4\"; echo \"export $4 not found\" >&2; exit 1 ;;\n")
	b.WriteString("            esac ;;\n          *)\n")
	b.WriteString("            out_path=''; prev=''\n")
	b.WriteString("            for a in \"$@\"; do if [ \"$prev\" = '--out' ]; then out_path=\"$a\"; break; fi; prev=\"$a\"; done\n")
	b.WriteString("            case \"$3\" in\n")
	for _, ref := range sortedKeys(g.ChatExports) {
		writeChatExportCase(&b, ref, g.ChatExports[ref])
	}
	b.WriteString("              *) printf '{\"schema\":1,\"error\":{\"code\":\"operational\",\"message\":\"chat %s not found\"}}\\n' \"$3\"; echo \"chat $3 not found\" >&2; exit 1 ;;\n")
	b.WriteString("            esac ;;\n        esac ;;\n    esac ;;\n")
	b.WriteString("  switch)\n")
	b.WriteString("    sw_src=\"$2\"; sw_preset=''; sw_cli=''; sw_cwd=''\n")
	b.WriteString("    shift 2\n")
	b.WriteString("    while [ $# -gt 0 ]; do\n")
	b.WriteString("      case \"$1\" in\n")
	b.WriteString("        --preset) sw_preset=\"$2\"; shift 2 ;;\n")
	b.WriteString("        --cli) sw_cli=\"$2\"; shift 2 ;;\n")
	b.WriteString("        --cwd) sw_cwd=\"$2\"; shift 2 ;;\n")
	b.WriteString("        *) shift ;;\n")
	b.WriteString("      esac\n")
	b.WriteString("    done\n")
	var presetKeys, cliKeys, bareKeys []string
	for _, k := range sortedKeys(g.Switch) {
		switch {
		case strings.Contains(k, "|--cli:"):
			cliKeys = append(cliKeys, k)
		case strings.Contains(k, "|"):
			presetKeys = append(presetKeys, k)
		default:
			bareKeys = append(bareKeys, k)
		}
	}
	if len(presetKeys) > 0 {
		b.WriteString("    if [ -n \"$sw_preset\" ]; then\n      case \"$sw_src|$sw_preset\" in\n")
		for _, k := range presetKeys {
			src, _, _ := strings.Cut(k, "|")
			writeSwitchArm(&b, k, src, g.Switch[k])
		}
		b.WriteString("      esac\n    fi\n")
	}
	if len(cliKeys) > 0 {
		b.WriteString("    if [ -n \"$sw_cli\" ]; then\n      case \"$sw_src|--cli:$sw_cli\" in\n")
		for _, k := range cliKeys {
			src, _, _ := strings.Cut(k, "|")
			writeSwitchArm(&b, k, src, g.Switch[k])
		}
		b.WriteString("      esac\n    fi\n")
	}
	b.WriteString("    case \"$sw_src\" in\n")
	for _, k := range bareKeys {
		writeSwitchArm(&b, k, k, g.Switch[k])
	}
	b.WriteString("      *) printf '{\"schema\":1,\"error\":{\"code\":\"operational\",\"message\":\"switch source %s not found\"}}\\n' \"$sw_src\"; echo \"gig: switch source $sw_src not found\" >&2; exit 1 ;;\n")
	b.WriteString("    esac ;;\n")
	b.WriteString("  who)\n")
	writeWhoChatScan(&b, g)
	if g.FailPreset != "" {
		b.WriteString("    prev=''; for a in \"$@\"; do if [ \"$prev\" = '--preset' ] && [ \"$a\" = " + shQuote(g.FailPreset) + " ]; then\n")
		b.WriteString("      printf '%s\\n' '{\"schema\":1,\"error\":{\"code\":\"operational\",\"message\":\"unknown preset\"}}'; echo 'unknown preset' >&2; exit 1; fi; prev=\"$a\"; done\n")
	}
	if g.WhoExit != 0 {
		b.WriteString("    echo 'gig: who failed' >&2; exit " + itoa(g.WhoExit) + " ;;\n")
	} else {
		b.WriteString("    printf '%s\\n' " + shQuote(g.Who.JSON()) + "; exit 0 ;;\n")
	}
	b.WriteString("  clis)\n")
	if g.CLIsFullExit != 0 {
		b.WriteString("    echo 'gig: clis failed' >&2; exit " + itoa(g.CLIsFullExit) + " ;;\n")
	} else {
		b.WriteString("    printf '%s\\n' " + shQuote(fixtureCLIsFull(g)) + "; exit 0 ;;\n")
	}
	b.WriteString("  skills)\n    case \"$2\" in\n      dirs)\n")
	b.WriteString("        case \"$3\" in\n")
	if g.SkillsDirsExit != 0 {
		b.WriteString("          *) echo 'gig: skills dirs failed' >&2; exit " + itoa(g.SkillsDirsExit) + " ;;\n")
	} else {
		b.WriteString("          ''|--json) printf '%s\\n' " + shQuote(fixtureSkillsDirs(g, "")) + "; exit 0 ;;\n")
		for _, name := range fixtureCLINames(g) {
			body, exit := fixtureSkillsDirs(g, name), 0
			if body == "" {
				body, exit = fixtureUnknownCLI(name)
			}
			b.WriteString("          " + shQuote(name) + ")\n")
			if exit != 0 {
				b.WriteString("            printf '%s\\n' " + shQuote(body) + "; echo 'gig: unknown CLI' >&2; exit " + itoa(exit) + " ;;\n")
			} else {
				b.WriteString("            printf '%s\\n' " + shQuote(body) + "; exit 0 ;;\n")
			}
		}
		b.WriteString("          *) printf '%s\\n' " + shQuote(GigRefusal("operational", `unknown CLI`)) + "; echo 'gig: unknown CLI' >&2; exit 1 ;;\n")
	}
	b.WriteString("        esac ;;\n    esac ;;\n")
	b.WriteString("  events)\n    case \"$2\" in\n")
	b.WriteString("      install)\n")
	b.WriteString("        case \"$*\" in\n")
	b.WriteString("          *--dry-run*) printf '%s\\n' " + shQuote(fixtureEvents(g, true, true)) + " ;;\n")
	b.WriteString("          *) printf '%s\\n' " + shQuote(fixtureEvents(g, true, false)) + " ;;\n")
	b.WriteString("        esac\n")
	b.WriteString("        exit " + itoa(g.EventsInstallExit) + " ;;\n")
	b.WriteString("      rm)\n")
	b.WriteString("        case \"$*\" in\n")
	b.WriteString("          *--dry-run*) printf '%s\\n' " + shQuote(fixtureEvents(g, false, true)) + " ;;\n")
	b.WriteString("          *) printf '%s\\n' " + shQuote(fixtureEvents(g, false, false)) + " ;;\n")
	b.WriteString("        esac\n")
	b.WriteString("        exit " + itoa(g.EventsRemoveExit) + " ;;\n")
	b.WriteString("      status)\n")
	b.WriteString("        printf '%s\\n' " + shQuote(fixtureEventsStatus(g)) + "; exit " + itoa(g.EventsStatusExit) + " ;;\n")
	b.WriteString("    esac ;;\n")
	b.WriteString("  role)\n")
	if g.RoleLsExit != 0 {
		b.WriteString("    echo 'gig: role ls failed' >&2; exit " + itoa(g.RoleLsExit) + " ;;\n")
	} else {
		b.WriteString("    printf '%s\\n' " + shQuote(g.RoleLs) + "; exit 0 ;;\n")
	}
	b.WriteString("  preset)\n")
	if g.PresetLsExit != 0 {
		b.WriteString("    echo 'gig: preset ls failed' >&2; exit " + itoa(g.PresetLsExit) + " ;;\n")
	} else {
		b.WriteString("    printf '%s\\n' " + shQuote(g.PresetLs) + "; exit 0 ;;\n")
	}
	b.WriteString("  hook)\n    case \"$2\" in\n")
	if g.HookLsExit != 0 {
		b.WriteString("      ls) echo 'gig: hook ls failed' >&2; exit " + itoa(g.HookLsExit) + " ;;\n")
	} else {
		b.WriteString("      ls) printf '%s\\n' " + shQuote(g.HookLs) + "; exit 0 ;;\n")
	}
	b.WriteString("      add) echo 'gig: hook add refused' >&2; exit " + itoa(g.HookAddExit) + " ;;\n")
	b.WriteString("      rm) echo 'gig: hook rm refused' >&2; exit " + itoa(g.HookRmExit) + " ;;\n")
	b.WriteString("    esac ;;\n")
	b.WriteString("esac\nexit 0\n")
	return log, os.WriteFile(filepath.Join(dir, "gig"), []byte(b.String()), 0o755)
}

// ReadGigCalls parses the log WriteGig returned, in call order. A missing log
// is zero calls.
func ReadGigCalls(t *testing.T, log string) []GigCall {
	t.Helper()
	data, err := os.ReadFile(log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatalf("read gig log: %v", err)
	}
	var calls []GigCall
	var cur *GigCall
	for _, line := range strings.Split(string(data), "\n") {
		switch {
		case line == "--CALL--":
			calls = append(calls, GigCall{Env: map[string]string{}})
			cur = &calls[len(calls)-1]
		case cur == nil:
		case strings.HasPrefix(line, "A:"):
			cur.Argv = append(cur.Argv, strings.TrimPrefix(line, "A:"))
		case strings.HasPrefix(line, "CWD:"):
			cur.Cwd = strings.TrimPrefix(line, "CWD:")
		case strings.HasPrefix(line, "I:"):
			cur.Stdin = strings.TrimPrefix(line, "I:")
		case strings.HasPrefix(line, "E:"):
			k, v, _ := strings.Cut(strings.TrimPrefix(line, "E:"), "=")
			cur.Env[k] = v
		}
	}
	return calls
}

// GigOnPath installs the fake gig in a fresh temp dir that REPLACES PATH, so
// nothing else (including a real gig) is reachable, and returns its call log.
// Callers that also need tmux or wt stubs write them into the returned dir.
func GigOnPath(t *testing.T, g GigStub) (dir, log string) {
	t.Helper()
	dir = t.TempDir()
	log = WriteGig(t, dir, g)
	t.Setenv("PATH", dir)
	return dir, log
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// fixtureCLIs decodes the fake's effective `clis --json --full` response (the
// configured CLIsFull, else the committed fixture) into skill facts with the
// directory templates expanded at call time.
func fixtureCLIs(g GigStub) []gigfactstest.FactCLI {
	clis, err := gigfactstest.FactCLIs([]byte(fixtureCLIsFull(g)))
	if err != nil {
		return nil
	}
	return clis
}

func fixtureCLIsFull(g GigStub) string {
	if g.CLIsFull != "" {
		return g.CLIsFull
	}
	raw, err := gigfactstest.ClisFull()
	if err != nil {
		return GigRefusal("operational", "gig fixture unreadable")
	}
	return string(raw)
}

// fixtureCLINames lists every CLI the configured response defines plus every
// CLI named by a scripted skills answer, sorted.
func fixtureCLINames(g GigStub) []string {
	seen := map[string]bool{}
	for _, c := range fixtureCLIs(g) {
		seen[c.Name] = true
	}
	for name := range g.SkillsDirsByCLI {
		seen[name] = true
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func fixtureSkillsDirs(g GigStub, cli string) string {
	if cli == "" {
		return orGigDocument(g.SkillsDirs, installedSkillsDirs(fixtureCLIs(g)))
	}
	if body, ok := g.SkillsDirsByCLI[cli]; ok {
		return body
	}
	for _, c := range fixtureCLIs(g) {
		if c.Name == cli {
			return skillsDirsDocument([]gigfactstest.FactCLI{c})
		}
	}
	return ""
}

// fixtureEvents derives the fake's `gig events install|rm` answer from the
// fixture's CLIs: a written/would-write row per installed CLI on install, a
// removed/would-remove row on rm, and a skipped/absent row for a CLI that is
// not installed. A configured EventsInstall/EventsRemove replaces the whole
// document.
func fixtureEvents(g GigStub, install, dryRun bool) string {
	if install && g.EventsInstall != "" {
		return g.EventsInstall
	}
	if !install && g.EventsRemove != "" {
		return g.EventsRemove
	}
	actions := make([]map[string]any, 0)
	for _, c := range fixtureCLIs(g) {
		if !c.Installed {
			if install {
				actions = append(actions, map[string]any{"cli": c.Name, "action": "skipped", "reason": "not installed"})
			} else {
				actions = append(actions, map[string]any{"cli": c.Name, "action": "absent"})
			}
			continue
		}
		row := map[string]any{"cli": c.Name, "path": "~/" + c.Name + "/hooks.json"}
		if install {
			row["action"] = pick(dryRun, "would-write", "written")
			row["entries"] = []map[string]any{{"moment": "session_start", "event": "SessionStart"}}
		} else {
			row["action"] = pick(dryRun, "would-remove", "removed")
			row["removed"] = 1
		}
		actions = append(actions, row)
	}
	return GigResult(map[string]any{"by": "hexokit", "dry_run": dryRun, "clis": actions})
}

// fixtureEventsStatus derives a current hexokit row per installed fixture CLI.
// A configured EventsStatus replaces the whole document.
func fixtureEventsStatus(g GigStub) string {
	if g.EventsStatus != "" {
		return g.EventsStatus
	}
	rows := make([]map[string]any, 0)
	for _, c := range fixtureCLIs(g) {
		if !c.Installed {
			continue
		}
		rows = append(rows, map[string]any{
			"cli": c.Name, "tool": "hexokit", "path": "~/" + c.Name + "/hooks.json",
			"present": true, "current": true, "runnable": true, "detail": "",
		})
	}
	return GigResult(rows)
}

func pick(cond bool, yes, no string) string {
	if cond {
		return yes
	}
	return no
}

func fixtureUnknownCLI(name string) (string, int) {
	return GigRefusal("operational", fmt.Sprintf("unknown CLI %q", name)), 1
}

func installedSkillsDirs(clis []gigfactstest.FactCLI) string {
	var installed []gigfactstest.FactCLI
	for _, c := range clis {
		if c.Installed {
			installed = append(installed, c)
		}
	}
	return skillsDirsDocument(installed)
}

func skillsDirsDocument(clis []gigfactstest.FactCLI) string {
	rows := make([]map[string]any, 0, len(clis))
	for _, c := range clis {
		rows = append(rows, map[string]any{
			"cli":     c.Name,
			"dirs":    c.Dirs,
			"project": c.Project,
		})
	}
	return GigResult(rows)
}

func orGigDocument(configured, derived string) string {
	if configured != "" {
		return configured
	}
	return derived
}

// GigPresets renders a `gig preset ls --json` document for the given preset
// names with no row marked built-in.
func GigPresets(names ...string) string {
	return GigPresetsWithBuiltin("", names...)
}

// GigPresetsWithBuiltin marks the named row as gig's built-in preset.
func GigPresetsWithBuiltin(builtin string, names ...string) string {
	rows := make([]map[string]any, 0, len(names))
	for _, n := range names {
		rows = append(rows, map[string]any{"name": n, "source": "shipped", "description": n + " preset", "default": false, "builtin": n == builtin && builtin != ""})
	}
	out, _ := json.Marshal(map[string]any{"schema": 1, "result": rows})
	return string(out)
}

// GigRule is one scripted response of WriteGigScript: the first rule whose
// Match is a prefix of the space-joined argv answers the call.
type GigRule struct {
	// Match is the argv prefix, space-joined ("preset put mine").
	Match string
	// Stdout and Stderr are printed verbatim; Exit is the exit code.
	Stdout string
	Stderr string
	Exit   int
	// Hang makes the call spin until the caller's timeout kills it.
	Hang bool
}

// GigRefusal renders the error envelope gig prints on stdout when it refuses
// a write (exit 1) or rejects its usage (exit 2).
func GigRefusal(code, message string) string {
	out, _ := json.Marshal(map[string]any{"schema": 1, "error": map[string]any{"code": code, "message": message}})
	return string(out)
}

// GigResult renders a schema-1 envelope around result.
func GigResult(result any, warnings ...string) string {
	if warnings == nil {
		warnings = []string{}
	}
	out, _ := json.Marshal(map[string]any{"schema": 1, "result": result, "warnings": warnings})
	return string(out)
}

const GigModelsFetchedAt = "2026-12-03T08:00:00Z"
const GigModelsWarning = "codex: model discovery failed: boom; using models cached at " + GigModelsFetchedAt

func GigCachedModels() GigRule {
	return GigRule{Match: "models --json --cached", Stdout: gigModels("claude", "cache")}
}

func GigRefreshedModels() GigRule {
	return GigRule{Match: "models --json --refresh", Stdout: gigModels("codex", "stale-cache", GigModelsWarning)}
}

func GigFailedRefresh(message string) GigRule {
	return GigRule{Match: "models --json --refresh", Stdout: GigRefusal("operational", message), Exit: 1}
}

func gigModels(cli, from string, warnings ...string) string {
	return GigResult([]map[string]any{{
		"cli": cli, "discovery": cli, "from": from, "fetched_at": GigModelsFetchedAt,
		"models": []map[string]any{{"id": "opus", "label": "Opus", "efforts": []string{"low", "high"}, "default": true, "source": "discovered"}},
	}}, warnings...)
}

// WriteGigScript writes a fake `gig` that records every call (argv, cwd,
// recorded env, first stdin line) and answers from rules, in order. An
// unmatched call exits 2 with "unscripted gig call" on stderr, so a command
// the code under test was never expected to issue fails loudly. Builtins only,
// like WriteGig. Returns the call log (read it with ReadGigCalls).
func WriteGigScript(t *testing.T, dir string, rules []GigRule) string {
	t.Helper()
	log := filepath.Join(dir, "gig-calls.log")
	var b strings.Builder
	// One printf per call: concurrent invocations append whole blocks, never
	// interleaved lines.
	b.WriteString("#!/bin/sh\nline=''\nIFS= read -r line || true\nnl='\n'\n")
	b.WriteString("blk=\"--CALL--$nl\"\nfor a in \"$@\"; do blk=\"${blk}A:$a$nl\"; done\n")
	b.WriteString("blk=\"${blk}CWD:$(pwd)$nl\"\nblk=\"${blk}I:$line$nl\"\n")
	for _, name := range gigRecordedEnv {
		b.WriteString("[ -n \"${" + name + "+x}\" ] && blk=\"${blk}E:" + name + "=$" + name + "$nl\"\n")
	}
	b.WriteString("printf '%s' \"$blk\" >> " + shQuote(log) + "\n")
	b.WriteString("case \"$*\" in\n")
	for _, r := range rules {
		b.WriteString("  " + shQuote(r.Match) + "*)\n")
		if r.Hang {
			b.WriteString("    while :; do :; done ;;\n")
			continue
		}
		if r.Stderr != "" {
			b.WriteString("    printf '%s\\n' " + shQuote(r.Stderr) + " >&2\n")
		}
		if r.Stdout != "" {
			b.WriteString("    printf '%s\\n' " + shQuote(r.Stdout) + "\n")
		}
		b.WriteString("    exit " + itoa(r.Exit) + " ;;\n")
	}
	b.WriteString("  *) echo 'unscripted gig call' >&2; exit 2 ;;\nesac\n")
	if err := os.WriteFile(filepath.Join(dir, "gig"), []byte(b.String()), 0o755); err != nil {
		t.Fatalf("write gig script: %v", err)
	}
	return log
}

// GigScriptOnPath installs WriteGigScript in a fresh temp dir that REPLACES
// PATH (nothing else, including a real gig, is reachable) and points HOME at
// another temp dir, so no scripted run can read the real ~/.config/gig.
func GigScriptOnPath(t *testing.T, rules []GigRule) (home, log string) {
	t.Helper()
	dir := t.TempDir()
	log = WriteGigScript(t, dir, rules)
	t.Setenv("PATH", dir)
	home = t.TempDir()
	t.Setenv("HOME", home)
	return home, log
}

// PrependGigOnPath is WriteGig plus a PATH PREPEND (not replacement): the fake
// gig shadows a real one while everything else on PATH — tmux, the test's own
// tools — stays reachable. For tests that must also keep tmux.
func PrependGigOnPath(t *testing.T, g GigStub) {
	t.Helper()
	dir := t.TempDir()
	WriteGig(t, dir, g)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}
