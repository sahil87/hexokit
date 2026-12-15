package gigfacts

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"hexokit/internal/gigsettings"
)

// chatRefFloorRe is the provider-agnostic floor every chat reference must
// pass before it can reach a gig argv or a launcher string (Constitution I):
// a lowercase CLI token, a colon, and an id of 1-128 identifier-safe
// characters — nothing path-, glob- or shell-bearing. Every per-CLI grammar
// gig ships fits inside it (kimi's session_ prefix, opencode's ses_ prefix);
// gig enforces each CLI's own chat.id behind it.
var chatRefFloorRe = regexp.MustCompile(`^[a-z][a-z0-9-]*:[A-Za-z0-9_-]{1,128}$`)

// ValidChatRef reports whether ref passes the floor. ChatPath, riff's chat
// seam and the api/cron gates share this one check — the per-site Claude UUID
// regexes it replaces were the Claude-only accident this change removes.
func ValidChatRef(ref string) bool { return chatRefFloorRe.MatchString(ref) }

// exportIDRe matches gig's minted snapshot IDs (`YYMMDD-xxxxxx`).
var exportIDRe = regexp.MustCompile(`^[0-9]{6}-[0-9a-z]{6}$`)

// ValidExportID reports whether id matches gig's `YYMMDD-xxxxxx` export ID
// grammar before it can reach a gig argv (Constitution I).
func ValidExportID(id string) bool { return exportIDRe.MatchString(id) }

// ChatKind is how a located chat is stored: a stable file the CLI itself
// writes (kind "file"), or a file gig materialized through the CLI's export
// (kind "export" — valid for one hour, never cached).
type ChatKind string

const (
	ChatKindFile   ChatKind = "file"
	ChatKindExport ChatKind = "export"
)

// ParseChatKind decodes a `gig chat path` kind value; anything but the two
// known values is an error naming it.
func ParseChatKind(raw string) (ChatKind, error) {
	switch ChatKind(raw) {
	case ChatKindFile, ChatKindExport:
		return ChatKind(raw), nil
	}
	return "", fmt.Errorf("unknown chat kind %q", raw)
}

// ErrInvalidChat is a reference gig refuses before it looks for anything:
// one failing hexokit's floor, a malformed reference, an unknown CLI, or an
// id failing the CLI's chat.id grammar (gig exit 2).
var ErrInvalidChat = errors.New("gig chat: invalid chat reference")

// ErrChatNotFound is a well-formed reference whose chat gig could not find
// (gig exit 1). Callers check Locates first, so gig's "cannot locate <cli>
// chats" exit 1 never surfaces as this error.
var ErrChatNotFound = errors.New("gig chat: chat not found")

// ErrChatStatsUnavailable is a well-formed reference whose chat could not be
// located or has no current-window usage measurement yet (gig exit 1 on `gig
// chat stats`).
var ErrChatStatsUnavailable = errors.New("gig chat: stats unavailable")

// ChatLocation is the schema-1 `result` of `gig chat path <ref> --json`.
type ChatLocation struct {
	Chat string   `json:"chat"`
	CLI  string   `json:"cli"`
	ID   string   `json:"id"`
	Path string   `json:"path"`
	Kind ChatKind `json:"kind"`
}

// ChatStatsResult is the schema-1 `result` of `gig chat stats <ref> --json`.
type ChatStatsResult struct {
	Chat           string   `json:"chat"`
	CLI            string   `json:"cli"`
	ID             string   `json:"id"`
	Model          *string  `json:"model,omitempty"`
	Effort         *string  `json:"effort,omitempty"`
	UsedTokens     int      `json:"used_tokens"`
	CapacityTokens *int     `json:"capacity_tokens,omitempty"`
	OutputTokens   *int     `json:"output_tokens,omitempty"`
	TPS            *float64 `json:"tps,omitempty"`
	ObservedAt     string   `json:"observed_at"`
}

// ChatExportResult is the schema-1 `result` of `gig chat export <ref> --json`.
type ChatExportResult struct {
	ID         string `json:"id"`
	Path       string `json:"path"`
	Archive    string `json:"archive,omitempty"`
	TurnCount  int    `json:"turn_count"`
	Digest     string `json:"digest"`
	Redacted   bool   `json:"redacted"`
	HasNative  bool   `json:"has_native"`
	HasSummary bool   `json:"has_summary"`
	ExportedAt string `json:"exported_at"`
}

// ChatExportRenderResult is the schema-1 `result` of
// `gig chat export render <id> --format md --json`.
type ChatExportRenderResult struct {
	ID       string `json:"id"`
	Format   string `json:"format"`
	Markdown string `json:"markdown"`
	Out      string `json:"out,omitempty"`
}

// ChatPath resolves one chat reference ("<cli>:<id>") to the file holding the
// conversation, through `gig chat path <ref> --json` on the shared runner.
// The timeout is the settings refresh budget (15 s) because OpenCode's
// resolution runs the CLI's own export. The floor runs first so nothing
// unsafe reaches the argv; gig's exit classes then map through
// gigsettings' classification: exit 2 (a UsageError) is ErrInvalidChat, exit
// 1 (a RefusedError) is ErrChatNotFound, and anything else — a missing gig
// (ErrNotInstalled), a timeout, undecodable output — passes through
// unchanged.
func ChatPath(ctx context.Context, ref string) (ChatLocation, error) {
	if !ValidChatRef(ref) {
		return ChatLocation{}, fmt.Errorf("%w: %q", ErrInvalidChat, ref)
	}
	// The decode targets a pointer so a null result (silently a zero
	// ChatLocation) is distinguishable from an empty object.
	var loc *ChatLocation
	if _, err := gigsettings.ReadJSON(ctx, gigsettings.RefreshTimeout, &loc, "chat", "path", ref, "--json"); err != nil {
		var usage *gigsettings.UsageError
		var refused *gigsettings.RefusedError
		switch {
		case errors.As(err, &usage):
			return ChatLocation{}, fmt.Errorf("%w: %s", ErrInvalidChat, usage.Message)
		case errors.As(err, &refused):
			return ChatLocation{}, fmt.Errorf("%w: %s", ErrChatNotFound, refused.Message)
		default:
			return ChatLocation{}, err
		}
	}
	if loc == nil {
		return ChatLocation{}, fmt.Errorf("gig chat path %s: no result", ref)
	}
	if _, err := ParseChatKind(string(loc.Kind)); err != nil {
		return ChatLocation{}, fmt.Errorf("gig chat path %s: %w", ref, err)
	}
	// A successful answer must name the conversation AND its file: an empty
	// path (or identity) is not a usable location — the locator would cache
	// it as available and context save would resolve "" against the cwd.
	if loc.Path == "" || loc.Chat == "" || loc.CLI == "" || loc.ID == "" {
		return ChatLocation{}, fmt.Errorf("gig chat path %s: incomplete result (chat %q, cli %q, id %q, path %q)", ref, loc.Chat, loc.CLI, loc.ID, loc.Path)
	}
	// And it must name THE REQUESTED chat: a success carrying another chat's
	// identity would let the locator publish (and later serve from its cache)
	// the wrong transcript for this reference. Compare the whole reference and
	// both of its halves.
	cli, id, _ := strings.Cut(ref, ":")
	if loc.Chat != ref || loc.CLI != cli || loc.ID != id {
		return ChatLocation{}, fmt.Errorf("gig chat path %s: result names chat %q (cli %q, id %q)", ref, loc.Chat, loc.CLI, loc.ID)
	}
	return *loc, nil
}

// ChatStats queries the latest turn's context usage and timing metadata for
// one chat reference ("<cli>:<id>") through `gig chat stats <ref> --json` on
// the shared runner. The timeout is the settings refresh budget (15 s) because
// OpenCode's resolution runs the CLI's own export. The floor runs first so
// nothing unsafe reaches the argv; gig's exit 2 (UsageError, including an
// older gig without `chat stats`) maps to ErrInvalidChat and exit 1
// (RefusedError — missing chat or no turn measurement yet) maps to
// ErrChatStatsUnavailable.
func ChatStats(ctx context.Context, ref string) (ChatStatsResult, error) {
	if !ValidChatRef(ref) {
		return ChatStatsResult{}, fmt.Errorf("%w: %q", ErrInvalidChat, ref)
	}
	var res *ChatStatsResult
	if _, err := gigsettings.ReadJSON(ctx, gigsettings.RefreshTimeout, &res, "chat", "stats", ref, "--json"); err != nil {
		var usage *gigsettings.UsageError
		var refused *gigsettings.RefusedError
		switch {
		case errors.As(err, &usage):
			return ChatStatsResult{}, fmt.Errorf("%w: %s", ErrInvalidChat, usage.Message)
		case errors.As(err, &refused):
			return ChatStatsResult{}, fmt.Errorf("%w: %s", ErrChatStatsUnavailable, refused.Message)
		default:
			return ChatStatsResult{}, err
		}
	}
	if res == nil {
		return ChatStatsResult{}, fmt.Errorf("gig chat stats %s: no result", ref)
	}
	if res.Chat == "" || res.CLI == "" || res.ID == "" || res.UsedTokens <= 0 || res.ObservedAt == "" {
		return ChatStatsResult{}, fmt.Errorf("gig chat stats %s: incomplete result (chat %q, cli %q, id %q, used %d, observed_at %q)", ref, res.Chat, res.CLI, res.ID, res.UsedTokens, res.ObservedAt)
	}
	cli, id, _ := strings.Cut(ref, ":")
	if res.Chat != ref || res.CLI != cli || res.ID != id {
		return ChatStatsResult{}, fmt.Errorf("gig chat stats %s: result names chat %q (cli %q, id %q)", ref, res.Chat, res.CLI, res.ID)
	}
	return *res, nil
}

// mapChatError translates gig's exit classes for chat commands: exit 2
// (UsageError) maps to ErrInvalidChat and exit 1 (RefusedError) maps to
// ErrChatNotFound; all other errors pass through unchanged.
func mapChatError(err error) error {
	var usage *gigsettings.UsageError
	var refused *gigsettings.RefusedError
	switch {
	case errors.As(err, &usage):
		return fmt.Errorf("%w: %s", ErrInvalidChat, usage.Message)
	case errors.As(err, &refused):
		return fmt.Errorf("%w: %s", ErrChatNotFound, refused.Message)
	default:
		return err
	}
}

// ChatExport snapshots one chat reference ("<cli>:<id>") through
// `gig chat export <ref> [--out <outArchive>] --json` on the shared runner.
// The timeout is RefreshTimeout (15s) to cover OpenCode's export subprocess.
func ChatExport(ctx context.Context, ref string, outArchive string) (ChatExportResult, error) {
	if !ValidChatRef(ref) {
		return ChatExportResult{}, fmt.Errorf("%w: %q", ErrInvalidChat, ref)
	}
	args := []string{"chat", "export", ref}
	if outArchive != "" {
		args = append(args, "--out", outArchive)
	}
	args = append(args, "--json")
	var res *ChatExportResult
	if _, err := gigsettings.ReadJSON(ctx, gigsettings.RefreshTimeout, &res, args...); err != nil {
		return ChatExportResult{}, mapChatError(err)
	}
	if res == nil {
		return ChatExportResult{}, fmt.Errorf("gig chat export %s: no result", ref)
	}
	if !ValidExportID(res.ID) {
		return ChatExportResult{}, fmt.Errorf("gig chat export %s: invalid export id %q", ref, res.ID)
	}
	return *res, nil
}

// ChatExportRender renders a stored export snapshot to Markdown through
// `gig chat export render <exportID> --format md --json`.
func ChatExportRender(ctx context.Context, exportID string) (ChatExportRenderResult, error) {
	if !ValidExportID(exportID) {
		return ChatExportRenderResult{}, fmt.Errorf("%w: invalid export id %q", ErrInvalidChat, exportID)
	}
	var res *ChatExportRenderResult
	if _, err := gigsettings.ReadJSON(ctx, gigsettings.Timeout, &res, "chat", "export", "render", exportID, "--format", "md", "--json"); err != nil {
		return ChatExportRenderResult{}, mapChatError(err)
	}
	if res == nil {
		return ChatExportRenderResult{}, fmt.Errorf("gig chat export render %s: no result", exportID)
	}
	if !ValidExportID(res.ID) || res.ID != exportID {
		return ChatExportRenderResult{}, fmt.Errorf("gig chat export render %s: result names export %q", exportID, res.ID)
	}
	return *res, nil
}

