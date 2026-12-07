package main

import (
	"context"
	"os/exec"
	"strings"

	"rk/internal/gigfacts"
	"rk/internal/gigsettings"
)

// agent_registry.go — the shared runtime registry of supported agent harnesses.
//
// One descriptor per provider carries what the HOOK WRITER needs at fire time
// that is not an agent-CLI fact: the hook payload's session-id field shape and
// the SessionStart source that fires mid-turn. The process facts (binary and
// comm names) come from gig (internal/gigfacts); the installer's per-harness
// config placement and format live in agent_setup.go. A provider MUST resolve
// here without carrying a Claude-shaped installer entry; the two axes vary
// independently.
//
// The canonical PROVIDER token is what `@rk_pane_agent_session` carries as its
// prefix and what internal/transcript adapters register under. It equals gig's
// CLI name. A hand-written hook line that passed the comm name instead resolves
// through gig's facts (LookupComm) to the CLI name.

// agentRuntime is one provider's runtime descriptor.
type agentRuntime struct {
	// provider is the canonical lowercase wire token (the
	// @rk_pane_agent_session prefix and the transcript registry key).
	provider string
	// sessionIDField is the hook payload field carrying the session identity:
	// `session_id` for most harnesses, `sessionId` for Copilot CLI's camelCase
	// event format, `conversationId` for Antigravity CLI's protojson payloads.
	sessionIDField string
	// compactSource is the SessionStart `source` value that fires MID-TURN
	// (context compaction), for which the stamp token's boot idle write is
	// withheld. Empty when the harness's SessionStart has no mid-turn source
	// (gemini's matcher covers startup|resume|clear only; kimi/copilot start
	// sources are startup|resume(/new); agy has no SessionStart at all).
	compactSource string
	// needsJSONOutput reports that the harness parses hook stdout as a JSON
	// result object (agy's hook contract): the installed wrapper emits `{}`
	// after reporting, so the fire is a well-formed no-decision result — an
	// absent decision field means default behavior everywhere (never an
	// allow/deny or forced continuation emitted for telemetry).
	needsJSONOutput bool
	// idleRequiresFullyIdle gates the idle STATE write on the payload's
	// `fullyIdle: true` (agy's Stop fires when the execution loop terminates,
	// including with background tasks still running — only a fully-idle stop
	// is the at-rest signal). An unparseable or fullyIdle-less payload skips
	// the idle write (fail-safe); the identity stamp still proceeds.
	idleRequiresFullyIdle bool
}

// hookSourceCompact is the claude/codex SessionStart source that fires
// mid-turn (context compaction): the stamp token's idle write is withheld for
// it.
const hookSourceCompact = "compact"

// agentRuntimes is the runtime registry, keyed by gig's CLI name. Process
// facts (binary, comm, host) are gig's; what remains here is the hook payload
// shape.
func agentRuntimes() []agentRuntime {
	return []agentRuntime{
		{provider: "claude", sessionIDField: "session_id", compactSource: hookSourceCompact},
		{provider: "codex", sessionIDField: "session_id", compactSource: hookSourceCompact},
		{provider: "gemini", sessionIDField: "session_id"},
		{provider: "copilot", sessionIDField: "sessionId"},
		{provider: "kimi", sessionIDField: "session_id"},
		{provider: "opencode", sessionIDField: "session_id"},
		{provider: "agy", sessionIDField: "conversationId", needsJSONOutput: true, idleRequiresFullyIdle: true},
	}
}

// providerRuntime resolves a descriptor by provider token only.
func providerRuntime(provider string) (agentRuntime, bool) {
	for _, rt := range agentRuntimes() {
		if rt.provider == provider {
			return rt, true
		}
	}
	return agentRuntime{}, false
}

// agentRuntimeForName resolves a descriptor by provider token, or by comm name
// through gig's cached facts (so a hand-written hook line that passed
// `kimi-code` still writes state). A comm lookup reads only the seed cache,
// never gig. The name may be carried by several CLIs — a custom definition
// extending a provider lists the provider's comms too — so every candidate is
// tried in gig's order and the first with a registered hook runtime wins: a
// custom definition (a-kimi extending kimi) cannot hide the provider it
// extends. ok=false for an unknown provider — the hook writer's silent no-op
// path.
func agentRuntimeForName(name string) (agentRuntime, bool) {
	if rt, ok := providerRuntime(name); ok {
		return rt, true
	}
	facts, err := gigFactsCacheFn()
	if err != nil {
		return agentRuntime{}, false
	}
	for _, cli := range facts.LookupComms(name) {
		if rt, ok := providerRuntime(cli.Name); ok {
			return rt, true
		}
	}
	return agentRuntime{}, false
}

// cachedCLI resolves a provider token or comm name to its gig CLI from the seed
// cache. A missing or unusable cache is no match.
func cachedCLI(name string) (gigfacts.CLI, bool) {
	facts, err := gigFactsCacheFn()
	if err != nil {
		return gigfacts.CLI{}, false
	}
	cli, ok := lookupFactsCLI(facts, name)
	return cli, ok
}

// processFactsFor resolves a provider token or comm name to its gig process
// definition from the seed cache.
func processFactsFor(name string) (gigfacts.Process, bool) {
	cli, ok := cachedCLI(name)
	if !ok {
		return gigfacts.Process{}, false
	}
	return cli.Process, true
}

// agentBinaryOnPathFn is a package-level seam so the installer's PATH gate is
// testable without depending on the host machine's binaries.
var agentBinaryOnPathFn = func(bin string) bool {
	_, err := exec.LookPath(bin)
	return err == nil
}

// agentBinaryOnPath reports whether the provider's harness binary — gig's
// process.binary — resolves on PATH. It is a one-shot install/doctor path, so
// it may read through gig. An unknown provider or a missing gig reports false
// (nothing to gate installs for).
func agentBinaryOnPath(provider string) bool {
	bin := agentBinary(provider)
	if bin == "" {
		return false
	}
	return agentBinaryOnPathFn(bin)
}

// agentBinary is gig's process.binary for a provider, or "" when the provider
// is unknown or gig is unavailable.
func agentBinary(provider string) string {
	ctx, cancel := context.WithTimeout(context.Background(), gigsettings.Timeout)
	defer cancel()
	facts, err := gigFactsLoadFn(ctx)
	if err != nil {
		return ""
	}
	cli, ok := lookupFactsCLI(facts, provider)
	if !ok {
		return ""
	}
	return cli.Process.Binary
}

// lookupFactsCLI resolves a provider token, then a comm name, in loaded facts.
func lookupFactsCLI(facts gigfacts.Facts, name string) (gigfacts.CLI, bool) {
	for _, cli := range facts.CLIs {
		if strings.EqualFold(cli.Name, name) {
			return cli, true
		}
	}
	return facts.LookupComm(name)
}

// providerBinary returns the harness binary name for display, falling back to
// the provider token.
func (ac agentConfig) providerBinary() string {
	if bin := agentBinary(ac.provider); bin != "" {
		return bin
	}
	return ac.provider
}

// hookSessionID extracts the session id from a parsed hook payload using the
// provider's payload shape (agentRuntime.sessionIDField).
func (rt agentRuntime) hookSessionID(in hookInput) string {
	switch rt.sessionIDField {
	case "sessionId":
		return in.SessionIDCamel
	case "conversationId":
		return in.ConversationID
	default:
		return in.SessionID
	}
}

// isCompactSource reports whether source is this provider's mid-turn
// compaction SessionStart source — the one source for which the stamp token's
// boot idle write is withheld. A provider with no mid-turn source (empty
// compactSource) never matches.
func (rt agentRuntime) isCompactSource(source string) bool {
	return rt.compactSource != "" && source == rt.compactSource
}
