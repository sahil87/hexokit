package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"rk/internal/fsatomic"
)

// Each slash command points to its versioned rk topic. The operator launcher
// checks ownership before typing /operator (see operatorKickoff).
//
// Placement follows the toolkit's two-tier rule: ~/.agents/skills/ always (the
// harness-neutral directory), ~/.claude/skills/ only when the claude binary is
// on PATH. Uninstall removes both, ungated. A file at either path without the
// ownership marker is the user's and is never written or removed.

const (
	// operatorSkillName is the skill's directory, frontmatter name, and slash
	// command.
	operatorSkillName = "operator"
	operatorSkillFile = "SKILL.md"
	// operatorSkillMarker is the ownership marker in the skill's metadata
	// frontmatter; a file without it is never touched.
	operatorSkillMarker = "managed-by: rk agent setup"
)

// operatorSkillDescription is the frontmatter description: activation text for
// a skill that should only ever run when typed explicitly.
const operatorSkillDescription = "HexoKit operator chat: coordinate agents across tmux panes, keep the operator's tracked items and notes, and run autopilot queues. Use only when invoked as /operator in a HexoKit operator window (`rk operator` opens one); loads the chat skill from `rk skill operator`."

// operatorSkillBody is the shared Markdown body below the frontmatter.
const operatorSkillBody = `# /operator

Pointer written by ` + "`rk agent setup`" + `. The operator chat skill ships inside the rk binary, so it always matches the installed version.

Run:

` + "```sh\nrk skill operator\n```" + `

Follow its output as your operator skill for the rest of this session. If ` + "`rk`" + ` is not on PATH or the command fails, tell the user and stop: do not improvise the operator role.
`

type pointerSkill struct {
	name, description, body string
}

var operatorPointer = pointerSkill{operatorSkillName, operatorSkillDescription, operatorSkillBody}

var coordinatorPointer = pointerSkill{
	name:        "coordinator",
	description: "Coordinate project workers, reviews, handovers and away plans across machines when invoked as /coordinator.",
	body:        "# /coordinator\n\nIn a fab project, run `/fab-discuss` first. Run `rk skill coordinator` and follow the installed procedure. If the binary is unavailable, read the same installed version's coordinator topic from an authorized local copy or the trusted HexoKit MCP skill_topic tool. Park dispatch if the procedure is unavailable.\n",
}

// content renders the placed SKILL.md. The claude copy adds
// disable-model-invocation so Claude Code never auto-activates it; the
// harness-neutral copy keeps to the agentskills.io portable fields.
func (skill pointerSkill) content(claude bool) string {
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("name: " + skill.name + "\n")
	fmt.Fprintf(&b, "description: %q\n", skill.description)
	if claude {
		b.WriteString("disable-model-invocation: true\n")
	}
	b.WriteString("metadata:\n  " + operatorSkillMarker + "\n")
	b.WriteString("---\n\n")
	b.WriteString(skill.body)
	return b.String()
}

// path is the placed skill file for one tier: the claude copy
// under ~/.claude/skills, else the harness-neutral one under ~/.agents/skills.
func (skill pointerSkill) path(home string, claude bool) string {
	root := filepath.Join(home, ".agents", "skills")
	if claude {
		root = filepath.Join(home, ".claude", "skills")
	}
	return filepath.Join(root, skill.name, operatorSkillFile)
}

// operatorSkillOwned reports whether the file at path exists and carries the
// ownership marker. An unreadable file reads as not owned.
func operatorSkillOwned(path string) bool {
	content, exists, err := readFileIfExists(path)
	return err == nil && exists && strings.Contains(content, operatorSkillMarker)
}

// apply installs (or --uninstall removes) both placements. On
// install the claude copy is gated on the claude binary; uninstall is not
// gated, so removal works after the harness is gone.
func (skill pointerSkill) apply(sink outputSink, reader *bufio.Reader, home string, uninstall bool, cons consent) error {
	label := skill.name + " skill"
	for _, claude := range []bool{false, true} {
		path := skill.path(home, claude)
		if !uninstall && claude && !agentBinaryOnPath("claude") {
			sink.Notef("%s: skipped %s (the claude binary is not on PATH).\n", label, path)
			continue
		}
		// A linked skill directory or SKILL.md belongs to whoever placed the
		// link. Following it could replace a different managed skill.
		linked, err := linkedSkillPlacement(path)
		if err != nil && uninstall {
			sink.Notef("%s: cannot inspect %s (%v) — leaving it untouched.\n", label, path, err)
			continue
		}
		if err != nil {
			return err
		}
		if linked {
			sink.Notef("%s: leaving linked placement at %s untouched.\n", label, path)
			continue
		}
		if uninstall {
			err = skill.remove(sink, reader, path, cons)
		} else {
			err = skill.install(sink, reader, path, skill.content(claude), cons)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func linkedSkillPlacement(path string) (bool, error) {
	for _, candidate := range []string{filepath.Dir(path), path} {
		info, err := os.Lstat(candidate)
		if os.IsNotExist(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return true, nil
		}
	}
	return false, nil
}

// install writes one placement (0644, parents 0755). A
// marker-less file at the path, including a zero-byte one, is left untouched;
// an identical rk-owned file is a reported no-op.
func (skill pointerSkill) install(sink outputSink, reader *bufio.Reader, path, desired string, cons consent) error {
	label := skill.name + " skill"
	current, exists, err := readFileIfExists(path)
	if err != nil {
		return fmt.Errorf("%s: read %s: %w", label, path, err)
	}
	if exists && !strings.Contains(current, operatorSkillMarker) {
		sink.Notef("%s: %s exists without the %q marker — leaving it untouched (rk only overwrites files it owns).\n", label, path, operatorSkillMarker)
		return nil
	}
	if current == desired {
		sink.Notef("%s: already installed at %s — nothing to do.\n", label, path)
		return nil
	}

	if cons.dryRun {
		header := fmt.Sprintf("%s: will install the /%s pointer skill at %s", label, skill.name, path)
		renderArtifactDiff(cons.diffWriter(sink), header, strings.TrimSuffix(current, "\n"), strings.TrimSuffix(desired, "\n"))
	} else if exists {
		fmt.Fprintf(cons.diffWriter(sink), "%s: will update the rk-owned /%s skill at %s.\n", label, skill.name, path)
	} else {
		fmt.Fprintf(cons.diffWriter(sink), "%s: will install the /%s skill at %s (a pointer to `rk skill %s`).\n", label, skill.name, path, skill.name)
	}
	ok, err := cons.authorizeWrite(sink.data, reader, label+": dry run — no skill written.", "\nWrite the "+label+"? [y/N] ")
	if err != nil {
		return err
	}
	if !ok {
		if !cons.dryRun {
			sink.Notef("%s: skipped (no skill written).\n", label)
		}
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("%s: create %s: %w", label, filepath.Dir(path), err)
	}
	if err := fsatomic.WriteFile(path, []byte(desired), 0o644); err != nil {
		return fmt.Errorf("%s: write %s: %w", label, path, err)
	}
	sink.Notef("%s: wrote %s.\n", label, path)
	return nil
}

// remove removes one rk-owned placement on --uninstall: absent is
// silent, marker-less or unreadable is skipped with a note, and an owned file
// is removed on consent. Only SKILL.md is deleted; its directory is pruned
// only when empty, so files a user added beside it survive.
func (skill pointerSkill) remove(sink outputSink, reader *bufio.Reader, path string, cons consent) error {
	label := skill.name + " skill"
	current, exists, err := readFileIfExists(path)
	if err != nil {
		sink.Notef("%s: %s: cannot read (%v) — leaving it untouched.\n", label, path, err)
		return nil
	}
	if !exists {
		return nil
	}
	if !strings.Contains(current, operatorSkillMarker) {
		sink.Notef("%s: %s was rewritten without the %q marker — leaving it untouched (rk only removes files it owns).\n", label, path, operatorSkillMarker)
		return nil
	}

	sink.Notef("%s: found the /%s skill at %s.\n\n", label, skill.name, path)
	ok, err := cons.authorizeWrite(sink.data, reader, label+": dry run — skill left in place (nothing removed).", fmt.Sprintf("Remove %s? [y/N] ", path))
	if err != nil {
		return err
	}
	if !ok {
		if !cons.dryRun {
			sink.Notef("%s: left in place (nothing removed).\n", label)
		}
		return nil
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("%s: remove %s: %w", label, path, err)
	}
	// os.Remove refuses a non-empty directory, so this never deletes anything
	// else (best effort).
	_ = os.Remove(filepath.Dir(path))
	sink.Notef("%s: removed %s.\n", label, path)
	return nil
}
