// Package agentnameguard holds a test-only guard against hexokit growing a
// table of agent CLIs again. gig owns every per-CLI fact (Constitution III); a
// string literal whose trimmed, lower-cased value is exactly an agent CLI name
// is what a table looks like — `provider: "claude"`, `case "claude", "codex"`.
// The guard reads the names from KA's committed `gig clis --json --full`
// fixture, so it holds no list of its own, and fails on a stale allowlist entry
// as well as an unlisted literal, so the allowlist can only shrink.
package agentnameguard
