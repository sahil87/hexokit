// Package fabconfig reads fab-file facts from the fab/project/config.yaml file
// that lives at a repo root: fab-project detection (IsFabProject) and
// top-level key presence (HasTopLevelKey). It provides best-effort accessors that return empty values
// rather than errors when the file is absent, malformed, or missing keys — the
// same best-effort stance internal/config takes for its RK_* env vars and
// internal/settings takes for ~/.config/hexokit/config.yaml.
//
// The agent launcher is NOT read here: `rk riff` asks gig for it (see
// riff.ResolveAgent), so rk never parses an agent-launch schema itself.
package fabconfig

import (
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// fabConfigRelPath is the location of the fab config relative to the repo root.
const fabConfigRelPath = "fab/project/config.yaml"

// IsFabProject reports whether repoRoot is a fab project — true iff
// <repoRoot>/fab/project/config.yaml exists. It is a single os.Stat: no YAML
// parse, no subprocess (constitution §I/§II — derived from the filesystem at
// request time). An empty repoRoot returns false.
//
// A MALFORMED-but-present config is still a fab project: IsFabProject answers
// only the presence question.
func IsFabProject(repoRoot string) bool {
	if repoRoot == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(repoRoot, fabConfigRelPath))
	return err == nil
}

// HasTopLevelKey reports whether <repoRoot>/fab/project/config.yaml parses and
// carries key at its top-level mapping. Best-effort: false on any failure.
func HasTopLevelKey(repoRoot, key string) bool {
	if repoRoot == "" {
		return false
	}
	data, err := os.ReadFile(filepath.Join(repoRoot, fabConfigRelPath))
	if err != nil {
		return false
	}
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return false
	}
	// Root is a DocumentNode wrapping one MappingNode.
	if root.Kind != yaml.DocumentNode || len(root.Content) == 0 {
		return false
	}
	return findMappingValue(root.Content[0], key) != nil
}

// findMappingValue returns the value node whose sibling key equals key, or
// nil when no match exists. node must be a MappingNode.
func findMappingValue(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		k := node.Content[i]
		if k.Kind == yaml.ScalarNode && k.Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}
