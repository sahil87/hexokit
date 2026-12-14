package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"hexokit/internal/gigfacts"
)

// The operator pointer skill — the one Agent Skill rk agent setup places. Its
// body is a pointer: it tells the agent to run `rk skill operator` and follow
// that output, so the operator chat skill itself stays embedded in the rk
// binary (version-locked with the verbs it documents) and the placed file has
// nothing that can go stale. `rk operator` types `/operator` into the agent it
// launches when the copy that agent's CLI reads is rk-owned (see
// operatorKickoff), and falls back to typing the pointer instruction itself.
//
// Placement follows the toolkit's two-tier rule: the harness-neutral copy at
// ~/.agents/skills is always written, and a per-CLI copy goes only to a CLI
// whose skill directories do NOT already include the neutral root. Where each
// CLI reads skills from is gig's fact (`gig skills dirs`); this file knows only
// the toolkit's neutral root. Uninstall removes both, ungated. A file at any
// target without the ownership marker is the user's and is never written or
// removed.

const (
	// operatorSkillName is the skill's directory, frontmatter name, and slash
	// command.
	operatorSkillName = "operator"
	operatorSkillFile = "SKILL.md"
	// operatorSkillMarker is the ownership marker in the skill's metadata
	// frontmatter; a file without it is never touched.
	operatorSkillMarker = "managed-by: rk agent setup"
	// operatorSkillLabel prefixes every status line.
	operatorSkillLabel = "operator skill"
	// operatorSkillNeutralDir is the toolkit's harness-neutral skill root under
	// $HOME. It is a toolkit convention, not a per-CLI fact, so it stays a
	// constant while the per-CLI directories come from gig.
	operatorSkillNeutralDir = ".agents/skills"
)

// gigSkillDirsFn reads `gig skills dirs [<cli>] --json`; a seam so tests supply
// rows without the host's gig.
var gigSkillDirsFn = gigfacts.ReadSkillDirs

// operatorSkillDescription is the frontmatter description: activation text for
// a skill that should only ever run when typed explicitly.
const operatorSkillDescription = "HexoKit operator chat: coordinate agents across tmux panes, keep the operator's tracked items and notes, and run autopilot queues. Use only when invoked as /operator in a HexoKit operator window (`xk operator` opens one); loads the chat skill from `xk skill operator`."

// operatorSkillBody is the shared Markdown body below the frontmatter.
const operatorSkillBody = `# /operator

Pointer written by ` + "`xk agent setup`" + `. The operator chat skill ships inside the HexoKit binary, so it always matches the installed version.

Run:

` + "```sh\nrk skill operator\n```" + `

Follow its output as your operator skill for the rest of this session. If ` + "`rk`" + ` is not on PATH or the command fails, tell the user and stop: do not improvise the operator role.
`

// operatorSkillContent renders the placed SKILL.md. A per-CLI copy adds
// disable-model-invocation so the harness never auto-activates it; the
// harness-neutral copy keeps to the agentskills.io portable fields.
func operatorSkillContent(perCLI bool) string {
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("name: " + operatorSkillName + "\n")
	fmt.Fprintf(&b, "description: %q\n", operatorSkillDescription)
	if perCLI {
		b.WriteString("disable-model-invocation: true\n")
	}
	b.WriteString("metadata:\n  " + operatorSkillMarker + "\n")
	b.WriteString("---\n\n")
	b.WriteString(operatorSkillBody)
	return b.String()
}

// operatorSkillNeutralPath is the harness-neutral placement's SKILL.md.
func operatorSkillNeutralPath(home string) string {
	return filepath.Join(home, operatorSkillNeutralDir, operatorSkillName, operatorSkillFile)
}

// operatorSkillNeutralRoot is the harness-neutral skill root for this home.
func operatorSkillNeutralRoot(home string) string {
	return filepath.Join(home, operatorSkillNeutralDir)
}

// operatorSkillTarget returns the file a CLI reads the operator skill from
// when its skill directories do not already include the neutral root, or "" when
// the CLI reads the neutral copy itself. The first user directory is the
// placement — gig orders a CLI's directories by priority.
func operatorSkillTarget(home string, dirs []string) string {
	neutral := operatorSkillNeutralRoot(home)
	for _, dir := range dirs {
		if sameDir(dir, neutral) {
			return ""
		}
	}
	if len(dirs) == 0 {
		return ""
	}
	return filepath.Join(dirs[0], operatorSkillName, operatorSkillFile)
}

// sameDir compares two paths after cleaning, so gig's expanded absolute path
// and the locally joined neutral root agree.
func sameDir(a, b string) bool {
	return filepath.Clean(a) == filepath.Clean(b)
}

// operatorSkillOwned reports whether the file at path exists and carries the
// ownership marker. An unreadable file reads as not owned.
func operatorSkillOwned(path string) bool {
	content, exists, err := readFileIfExists(path)
	return err == nil && exists && strings.Contains(content, operatorSkillMarker)
}

// operatorSkillPlacement is the file the agent's CLI reads: its per-CLI copy, or
// the neutral copy when its directories include the neutral root. ok is false
// when gig cannot name a usable directory for the CLI — an error or an empty
// list means there is no placement to trust, never an assumed neutral copy.
func operatorSkillPlacement(home, cli string) (string, bool) {
	rows, err := gigSkillDirsFn(context.Background(), cli)
	if err != nil || len(rows) == 0 || len(rows[0].Dirs) == 0 {
		return "", false
	}
	if target := operatorSkillTarget(home, rows[0].Dirs); target != "" {
		return target, true
	}
	return operatorSkillNeutralPath(home), true
}

// applyOperatorSkill installs (or --uninstall removes) every placement. Install
// writes the neutral copy unconditionally and a per-CLI copy for each installed
// CLI whose directories lack the neutral root; duplicate targets are written
// once. Uninstall is not gated, so removal works after a CLI is gone.
func applyOperatorSkill(sink outputSink, reader *bufio.Reader, home string, uninstall bool, cons consent) error {
	if uninstall {
		return uninstallOperatorSkills(sink, reader, home, cons)
	}
	rows, err := gigSkillDirsFn(context.Background(), "")
	if err != nil {
		return fmt.Errorf("%s: read CLI skill directories: %w", operatorSkillLabel, err)
	}
	placements := []struct {
		path    string
		content string
	}{{operatorSkillNeutralPath(home), operatorSkillContent(false)}}
	seen := map[string]bool{operatorSkillNeutralPath(home): true}
	for _, row := range rows {
		target := operatorSkillTarget(home, row.Dirs)
		if target == "" || seen[target] {
			continue
		}
		seen[target] = true
		placements = append(placements, struct {
			path    string
			content string
		}{target, operatorSkillContent(true)})
	}
	for _, p := range placements {
		if err := installOperatorSkill(sink, reader, p.path, p.content, cons); err != nil {
			return err
		}
	}
	return nil
}

// uninstallOperatorSkills removes the neutral copy and the per-CLI target of
// every CLI gig CURRENTLY defines — installed or not — computed the same way
// as install. The enumeration is a fresh `gig clis --json --full` read, never
// the identity cache: a definition added after the cache was written must
// still be cleaned up. A failed lookup is reported: silently skipping it could
// leave an owned skill installed while the command claimed success.
func uninstallOperatorSkills(sink outputSink, reader *bufio.Reader, home string, cons consent) error {
	paths := []string{operatorSkillNeutralPath(home)}
	facts, err := gigFactsReadFn(context.Background())
	if err != nil {
		return fmt.Errorf("%s: read gig's CLI list: %w", operatorSkillLabel, err)
	}
	for _, cli := range facts.CLIs {
		rows, err := gigSkillDirsFn(context.Background(), cli.Name)
		if err != nil {
			return fmt.Errorf("%s: read skill directories for %s: %w", operatorSkillLabel, cli.Name, err)
		}
		if len(rows) == 0 {
			continue
		}
		if target := operatorSkillTarget(home, rows[0].Dirs); target != "" {
			paths = append(paths, target)
		}
	}
	seen := map[string]bool{}
	for _, path := range paths {
		if seen[path] {
			continue
		}
		seen[path] = true
		if err := removeOperatorSkill(sink, reader, path, cons); err != nil {
			return err
		}
	}
	return nil
}

// installOperatorSkill writes one placement (0644, parents 0755). A
// marker-less file at the path, including a zero-byte one, is left untouched;
// an identical rk-owned file is a reported no-op.
func installOperatorSkill(sink outputSink, reader *bufio.Reader, path, desired string, cons consent) error {
	current, exists, err := readFileIfExists(path)
	if err != nil {
		return fmt.Errorf("%s: read %s: %w", operatorSkillLabel, path, err)
	}
	if exists && !strings.Contains(current, operatorSkillMarker) {
		sink.Notef("%s: %s exists without the %q marker — leaving it untouched (rk only overwrites files it owns).\n", operatorSkillLabel, path, operatorSkillMarker)
		return nil
	}
	if current == desired {
		sink.Notef("%s: already installed at %s — nothing to do.\n", operatorSkillLabel, path)
		return nil
	}

	if cons.dryRun {
		header := fmt.Sprintf("%s: will install the /%s pointer skill at %s", operatorSkillLabel, operatorSkillName, path)
		renderArtifactDiff(cons.diffWriter(sink), header, strings.TrimSuffix(current, "\n"), strings.TrimSuffix(desired, "\n"))
	} else if exists {
		fmt.Fprintf(cons.diffWriter(sink), "%s: will update the rk-owned /%s skill at %s.\n", operatorSkillLabel, operatorSkillName, path)
	} else {
		fmt.Fprintf(cons.diffWriter(sink), "%s: will install the /%s skill at %s (a pointer to `xk skill operator`).\n", operatorSkillLabel, operatorSkillName, path)
	}
	ok, err := cons.authorizeWrite(sink.data, reader, operatorSkillLabel+": dry run — no skill written.", "\nWrite the operator skill? [y/N] ")
	if err != nil {
		return err
	}
	if !ok {
		if !cons.dryRun {
			sink.Notef("%s: skipped (no skill written).\n", operatorSkillLabel)
		}
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("%s: create %s: %w", operatorSkillLabel, filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(desired), 0o644); err != nil {
		return fmt.Errorf("%s: write %s: %w", operatorSkillLabel, path, err)
	}
	sink.Notef("%s: wrote %s.\n", operatorSkillLabel, path)
	return nil
}

// removeOperatorSkill removes one rk-owned placement on --uninstall: absent is
// silent, marker-less or unreadable is skipped with a note, and an owned file
// is removed on consent. Only SKILL.md is deleted; its directory is pruned
// only when empty, so files a user added beside it survive.
func removeOperatorSkill(sink outputSink, reader *bufio.Reader, path string, cons consent) error {
	current, exists, err := readFileIfExists(path)
	if err != nil {
		sink.Notef("%s: %s: cannot read (%v) — leaving it untouched.\n", operatorSkillLabel, path, err)
		return nil
	}
	if !exists {
		return nil
	}
	if !strings.Contains(current, operatorSkillMarker) {
		sink.Notef("%s: %s was rewritten without the %q marker — leaving it untouched (rk only removes files it owns).\n", operatorSkillLabel, path, operatorSkillMarker)
		return nil
	}

	sink.Notef("%s: found the /%s skill at %s.\n\n", operatorSkillLabel, operatorSkillName, path)
	ok, err := cons.authorizeWrite(sink.data, reader, operatorSkillLabel+": dry run — skill left in place (nothing removed).", fmt.Sprintf("Remove %s? [y/N] ", path))
	if err != nil {
		return err
	}
	if !ok {
		if !cons.dryRun {
			sink.Notef("%s: left in place (nothing removed).\n", operatorSkillLabel)
		}
		return nil
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("%s: remove %s: %w", operatorSkillLabel, path, err)
	}
	// os.Remove refuses a non-empty directory, so this never deletes anything
	// else (best effort).
	_ = os.Remove(filepath.Dir(path))
	sink.Notef("%s: removed %s.\n", operatorSkillLabel, path)
	return nil
}
