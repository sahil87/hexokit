package validate

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Characters that are never valid in tmux session/window names.
var forbiddenChars = regexp.MustCompile(`[;&|` + "`" + `$(){}[\]<>!#*?\n\r\t]`)

// MaxNameLength is the maximum allowed length for names.
const MaxNameLength = 128

// ValidateName validates a tmux session or window name.
// Returns empty string if valid, error message if invalid.
func ValidateName(name, label string) string {
	if strings.TrimSpace(name) == "" {
		return fmt.Sprintf("%s cannot be empty", label)
	}
	if len(name) > MaxNameLength {
		return fmt.Sprintf("%s exceeds maximum length of %d characters", label, MaxNameLength)
	}
	if forbiddenChars.MatchString(name) {
		return fmt.Sprintf("%s contains forbidden characters", label)
	}
	if strings.Contains(name, ":") || strings.Contains(name, ".") {
		return fmt.Sprintf("%s cannot contain colons or periods", label)
	}
	return ""
}

// ValidateNewName validates a name for a to-be-created or renamed-to session
// or window: the permissive ValidateName rule tightened with "no spaces", so
// the safe charset the frontend's live transforms steer toward is a real
// backend contract, not just UI steering. Existing-name lookups (URL params,
// rename/kill/upload targets, session-order entries) deliberately stay on
// ValidateName — sessions created outside run-kit (raw `tmux rename-session`)
// can carry spaces and must remain operable. Hyphens stay legal here: internal
// sessions (`_rk-pin-*`, `rk-test-e2e`, group names) rely on them; the session
// hyphen→underscore rule is UI-only steering.
// Returns empty string if valid, error message if invalid.
func ValidateNewName(name, label string) string {
	if msg := ValidateName(name, label); msg != "" {
		return msg
	}
	if strings.Contains(name, " ") {
		return fmt.Sprintf("%s cannot contain spaces", label)
	}
	return ""
}

// unsafeSessionNameChars is every char SessionNameFromPath converts to "_":
// the forbiddenChars set, the ":" / "." pair ValidateName rejects separately,
// the space ValidateNewName rejects, and "-" (the UI's session-name steering).
var unsafeSessionNameChars = regexp.MustCompile(`[ ;&|` + "`" + `$(){}\[\]<>!#*?\n\r\t:.\-]`)

var underscoreRun = regexp.MustCompile(`_{2,}`)

// SessionNameFromPath derives a session (group) name from a filesystem path:
// the last segment with unsafe chars converted to "_", "_" runs collapsed,
// edges trimmed, and the result capped at MaxNameLength. A path with no
// usable segment ("", "~", "/") yields "". Go port of the frontend
// deriveNameFromPath (lib/names.ts); the result passes ValidateNewName
// whenever it is non-empty. The cap counts bytes (ValidateName measures bytes),
// unlike the frontend's UTF-16 slice, so multibyte names may end up shorter.
func SessionNameFromPath(p string) string {
	trimmed := strings.TrimRight(p, "/")
	if trimmed == "~" || trimmed == "" {
		return ""
	}
	segment := trimmed[strings.LastIndex(trimmed, "/")+1:]
	name := underscoreRun.ReplaceAllString(unsafeSessionNameChars.ReplaceAllString(segment, "_"), "_")
	name = strings.TrimLeft(name, "_")
	for len(name) > MaxNameLength {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	return strings.Trim(name, "_")
}

// colorFamilyNames is the closed set of owned-palette family-name color values
// accepted alongside the numeric vocabulary: the 11 hue-family names defined by
// the frontend (themes.ts HUE_FAMILIES) plus their "-dark"/"-light" shade
// variants ("blue-dark", "blue-light"). Normal-shade picks are still written in
// the legacy numeric vocabulary by the frontend write seam (familyToLegacy),
// but dark/light shades have no legacy form and are stored as these names
// verbatim. A closed set bounds the injection/abuse surface (constitution §I)
// exactly as the numeric rule does — the value flows into `tmux set-option`
// and the settings file.
var colorFamilyNames = func() map[string]bool {
	families := []string{"red", "orange", "amber", "olive", "green", "teal", "blue", "violet", "purple", "magenta", "slate"}
	m := make(map[string]bool, len(families)*3)
	for _, f := range families {
		m[f] = true
		m[f+"-dark"] = true
		m[f+"-light"] = true
	}
	return m
}()

// hostColorNames adds only the host-owned fixed cells and the three bare hues
// absent from the shared palette. The numeric and shared-family aliases remain
// valid for instance_color; other color settings keep using colorFamilyNames.
var hostColorNames = func() map[string]bool {
	m := make(map[string]bool, len(colorFamilyNames)+55)
	for name := range colorFamilyNames {
		m[name] = true
	}
	families := []string{"red", "orange", "amber", "lime", "green", "teal", "cyan", "blue", "violet", "purple", "magenta", "rose", "slate"}
	for _, family := range families {
		for step := 1; step <= 4; step++ {
			m[fmt.Sprintf("%s-%d", family, step)] = true
		}
	}
	for _, family := range []string{"cyan", "lime", "rose"} {
		m[family] = true
	}
	return m
}()

// ValidateColorValue validates a swatch color value: an owned-palette family
// name ("blue", optionally "-dark"-/"-light"-suffixed for the dark/light
// shade) OR a legacy numeric descriptor — a single ANSI index ("4") or a
// two-hue blend of two indices joined by '+' ("1+3"), every index an integer
// in [0, 15]. Legacy numeric values remain valid forever (read + write).
// Returns empty string if valid, an error message otherwise. This is the
// single shared color-value rule reused by the window, session, and server
// color handlers (constitution §I — input validated before it ever reaches
// `tmux set-option` or the settings file).
func ValidateColorValue(value string) string {
	return validateColorValue(value, colorFamilyNames)
}

// ValidateHostColorValue validates instance_color against the shared aliases
// plus the enumerated fixed host cells. It never pattern-accepts cell names.
func ValidateHostColorValue(value string) string {
	return validateColorValue(value, hostColorNames)
}

func validateColorValue(value string, names map[string]bool) string {
	if names[strings.TrimSpace(value)] {
		return ""
	}
	_, msg := parseColorIndices(value)
	return msg
}

// parseColorIndices splits a color-value descriptor into its 1–2 ANSI indices,
// validating each. Returns the parsed indices and an empty message on success,
// or nil and an error message otherwise. Surrounding/internal whitespace around
// each index is tolerated so the rule matches the frontend parser
// (themes.ts parseColorValue), which trims each part; empty parts are rejected
// explicitly rather than relying on strconv error shapes.
func parseColorIndices(value string) ([]int, string) {
	parts := strings.Split(value, "+")
	if len(parts) < 1 || len(parts) > 2 {
		return nil, "Color must be a palette family name, a single index (0-15), or a blend (a+b)"
	}
	indices := make([]int, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			return nil, "Color must be a palette family name, a single index (0-15), or a blend (a+b)"
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil, "Color must be a palette family name, a single index (0-15), or a blend (a+b)"
		}
		if n < 0 || n > 15 {
			return nil, "Color indices must be between 0 and 15"
		}
		indices = append(indices, n)
	}
	return indices, ""
}

// NormalizeColorValue parses a stored color value (a family-name value, a
// legacy bare integer, or the string descriptor) and returns its canonical
// string form, or ("", false) when malformed. Family-name values ("blue",
// "blue-dark", "blue-light") canonicalize to their trimmed verbatim form
// (case-sensitive — the frontend only ever writes the canonical names);
// numeric forms re-serialize the parsed indices ("4" or "a+b"), so
// equivalent-but-noisy inputs ("01", " 1 + 3 ") collapse to a single
// representation. Used by tolerant-read storage paths (the settings store at
// ~/.config/hexokit/config.yaml) and the tmux option readers to accept any
// stored vocabulary on read and always normalize to the canonical string.
func NormalizeColorValue(value string) (string, bool) {
	return normalizeColorValue(value, colorFamilyNames)
}

// NormalizeHostColorValue is the tolerant instance_color read counterpart to
// ValidateHostColorValue. Aliases keep their stored representation.
func NormalizeHostColorValue(value string) (string, bool) {
	return normalizeColorValue(value, hostColorNames)
}

func normalizeColorValue(value string, names map[string]bool) (string, bool) {
	if name := strings.TrimSpace(value); names[name] {
		return name, true
	}
	indices, msg := parseColorIndices(value)
	if msg != "" {
		return "", false
	}
	parts := make([]string, len(indices))
	for i, n := range indices {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, "+"), true
}

// githubRepoName is the GitHub owner/name shape: the owner starts with an
// alphanumeric, both halves use the characters GitHub allows in names.
var githubRepoName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*/[A-Za-z0-9_.-]+$`)

// ValidateGitHubRepo validates a GitHub repository in owner/name form — the
// one shape shared by the operator's github-pr items (pinned into `gh --repo`
// argv) and the operator.pr_hooks setting. Returns an empty string if valid,
// an error message otherwise.
func ValidateGitHubRepo(nwo string) string {
	if !githubRepoName.MatchString(nwo) {
		return "GitHub repository must be owner/name"
	}
	return ""
}

// MaxSettingValueLength caps the ssh_host / instance_name settings values —
// 253 is the DNS hostname maximum, a comfortable bound for both an SSH
// destination and a display name.
const MaxSettingValueLength = 253

// ValidateSSHHost validates a (already-trimmed, non-empty) ssh_host settings
// value: the verbatim SSH destination spliced into
// `vscode://vscode-remote/ssh-remote+{host}` editor deeplink URLs client-side.
// Whitespace and control characters are rejected outright (an SSH alias or
// user@host form never contains them, and they would corrupt the deeplink);
// length is capped at MaxSettingValueLength. Returns an empty string if valid,
// an error message otherwise.
func ValidateSSHHost(value string) string {
	if len(value) > MaxSettingValueLength {
		return fmt.Sprintf("SSH host exceeds maximum length of %d characters", MaxSettingValueLength)
	}
	for _, r := range value {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return "SSH host cannot contain whitespace or control characters"
		}
	}
	// The settings serializer wraps values in double quotes; an embedded quote
	// would corrupt the quoted round-trip (and never appears in a real SSH
	// destination).
	if strings.Contains(value, "\"") {
		return "SSH host cannot contain double quotes"
	}
	return ""
}

// ValidateInstanceName validates a (already-trimmed, non-empty) instance_name
// settings value: a display label, so inner spaces are legal but control
// characters are not; length is capped at MaxSettingValueLength. Returns an
// empty string if valid, an error message otherwise.
func ValidateInstanceName(value string) string {
	if len(value) > MaxSettingValueLength {
		return fmt.Sprintf("Instance name exceeds maximum length of %d characters", MaxSettingValueLength)
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return "Instance name cannot contain control characters"
		}
	}
	// Same quoted-round-trip guard as ValidateSSHHost.
	if strings.Contains(value, "\"") {
		return "Instance name cannot contain double quotes"
	}
	return ""
}

// Marker is an @rk_win_marker value: "" (unset) or a `<mode>[:<stage>]` token
// — mode ∈ manual/auto/blocked (the categorical shape axis) × stage ∈ 1/2/3
// (the ordinal width/count axis; a bare mode means stage 1). The backend never
// interprets mode or stage, so the type is a flat string.
type Marker string

// Marker values.
const (
	MarkerNone     Marker = ""
	MarkerManual   Marker = "manual"
	MarkerManual1  Marker = "manual:1"
	MarkerManual2  Marker = "manual:2"
	MarkerManual3  Marker = "manual:3"
	MarkerAuto     Marker = "auto"
	MarkerAuto1    Marker = "auto:1"
	MarkerAuto2    Marker = "auto:2"
	MarkerAuto3    Marker = "auto:3"
	MarkerBlocked  Marker = "blocked"
	MarkerBlocked1 Marker = "blocked:1"
	MarkerBlocked2 Marker = "blocked:2"
	MarkerBlocked3 Marker = "blocked:3"
)

// String returns the stored option value.
func (m Marker) String() string { return string(m) }

// Role is an @rk_win_role value: "" (unset) or the window's role.
type Role string

// Role values. Launcher-owned roles are accepted by ParseStoredRole.
const (
	RoleNone        Role = ""
	RoleOperator    Role = "operator"
	RoleOperatorRun Role = "operator-run"
	RoleConductor   Role = "conductor"
)

// String returns the stored option value.
func (r Role) String() string { return string(r) }

// IsLauncherOwned reports whether a role is stored-only and outside the operator radio.
func (r Role) IsLauncherOwned() bool {
	return r == RoleOperatorRun || r == RoleConductor
}

// Owner is an @rk_win_owner value: "" (unset) or "operator", recording that an
// operator has taken responsibility for the window at least once.
type Owner string

// Owner values.
const (
	OwnerNone     Owner = ""
	OwnerOperator Owner = "operator"
)

// String returns the stored option value.
func (o Owner) String() string { return string(o) }

// Flair is an @rk_win_flair / @rk_ses_flair value (window and session user
// options, and the server_flairs setting): "" (unset) or the per-row flair
// animation the UI renders.
type Flair string

// Flair values.
const (
	FlairNone       Flair = ""
	FlairRain       Flair = "rain"
	FlairScan       Flair = "scan"
	FlairNyan       Flair = "nyan"
	FlairNaruto     Flair = "naruto"
	FlairOnepiece   Flair = "onepiece"
	FlairPacman     Flair = "pacman"
	FlairMatrix     Flair = "matrix"
	FlairAquarium   Flair = "aquarium"
	FlairNemo       Flair = "nemo"
	FlairRoadrunner Flair = "roadrunner"
	FlairInvaders   Flair = "invaders"
	FlairCube       Flair = "cube"
	FlairWarp       Flair = "warp"
	FlairSpidey     Flair = "spidey"
	FlairIronman    Flair = "ironman"
	FlairNoon       Flair = "noon"
)

// String returns the stored option value.
func (f Flair) String() string { return string(f) }

// markerTokens, roleTokens, flairTokens, and ownerTokens are the ordered
// user-settable named values of each closed set (the empty string — "unset" —
// is implied and always a member). Slice order is the presentation order in the
// Parse* error message; each Parse* derives membership and its message from
// the one slice, so a token cannot drift from its message.
var (
	markerTokens = []Marker{
		MarkerManual, MarkerManual1, MarkerManual2, MarkerManual3,
		MarkerAuto, MarkerAuto1, MarkerAuto2, MarkerAuto3,
		MarkerBlocked, MarkerBlocked1, MarkerBlocked2, MarkerBlocked3,
	}
	roleTokens  = []Role{RoleOperator}
	flairTokens = []Flair{
		FlairRain, FlairScan, FlairNyan, FlairNaruto, FlairOnepiece, FlairPacman,
		FlairMatrix, FlairAquarium, FlairNemo, FlairRoadrunner, FlairInvaders,
		FlairCube, FlairWarp, FlairSpidey, FlairIronman, FlairNoon,
	}
	ownerTokens = []Owner{OwnerOperator}
)

// parseClosedSet parses s against a channel's ordered token slice. The empty
// string is always valid (unset) and yields the zero value; an unknown token
// yields the zero value and an error naming the set ("{label} must be one of:
// a, b, c (or empty to clear)"). A closed set bounds the injection/abuse
// surface (constitution §I): every value flows into `tmux set-option`.
func parseClosedSet[T ~string](s, label string, tokens []T) (T, error) {
	var zero T
	if s == "" {
		return zero, nil
	}
	names := make([]string, len(tokens))
	for i, t := range tokens {
		if string(t) == s {
			return t, nil
		}
		names[i] = string(t)
	}
	return zero, errors.New(label + " must be one of: " + strings.Join(names, ", ") + " (or empty to clear)")
}

// ParseMarker parses a raw @rk_win_marker value: "" or one of the twelve
// `<mode>[:<stage>]` tokens (manual/manual:1…blocked:3).
func ParseMarker(s string) (Marker, error) {
	return parseClosedSet(s, "Marker", markerTokens)
}

// ParseRole parses a raw user-settable @rk_win_role value: ""/operator.
// Launcher-owned roles use ParseStoredRole.
func ParseRole(s string) (Role, error) {
	return parseClosedSet(s, "Role", roleTokens)
}

// ParseStoredRole parses a raw @rk_win_role value read back from tmux: the
// user-settable set plus launcher-owned roles.
func ParseStoredRole(s string) (Role, error) {
	if r := Role(s); r.IsLauncherOwned() {
		return r, nil
	}
	return ParseRole(s)
}

// ParseFlair parses a raw @rk_win_flair / @rk_ses_flair value against
// flairTokens (""/rain/scan/…/noon).
func ParseFlair(s string) (Flair, error) {
	return parseClosedSet(s, "Flair", flairTokens)
}

// FlairOrMessage is ParseFlair in the (value, message) shape the settings
// registry and the session-option handler take: the message is "" when s parses,
// else the parse error text. The one adapter shared by both.
func FlairOrMessage(s string) (Flair, string) {
	f, err := ParseFlair(s)
	if err != nil {
		return FlairNone, err.Error()
	}
	return f, ""
}

// ParseOwner parses a raw @rk_win_owner value: ""/operator.
func ParseOwner(s string) (Owner, error) {
	return parseClosedSet(s, "Owner", ownerTokens)
}

// FlairTokens returns the ordered non-empty flair tokens.
func FlairTokens() []Flair { return append([]Flair(nil), flairTokens...) }

// MarkerTokens returns the ordered non-empty marker tokens.
func MarkerTokens() []Marker { return append([]Marker(nil), markerTokens...) }

// NoteTextMaxLength caps the free-text @rk_win_note value (the tab's one-line
// status note). The bound lives server-side (Constitution §I) and protects the
// UI surfaces that render the note inline.
const NoteTextMaxLength = 120

// ValidateNoteText validates the free text of an @rk_win_note value: trimmed,
// length-capped, and free of control characters (tabs/newlines would corrupt
// the tab-delimited list-windows read format; any other control rune would
// leak into tmux and the rendered UI). Returns the trimmed text and an empty
// message when valid, or "" and the error message otherwise. Text that trims
// to empty is NOT an error here — each caller decides what empty means (the
// /options handler treats it as unset; the rk tab note CLI rejects it in favor
// of --off). The single shared note rule consumed by the /options handler and
// the rk tab note CLI.
func ValidateNoteText(text string) (trimmed string, errMsg string) {
	trimmed = strings.TrimSpace(text)
	if len(trimmed) > NoteTextMaxLength {
		return "", fmt.Sprintf("note exceeds %d characters", NoteTextMaxLength)
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) {
			return "", "note cannot contain control characters"
		}
	}
	return trimmed, ""
}

// ValidateWebTabURL validates an @rk_win_web_<n> window-option value against
// the scheme allowlist (constitution §I — the value becomes an iframe src on
// every viewer's web tile): root-relative paths on the server's own origin,
// and absolute http:/https: URLs with a host.
// Everything else — javascript:/data:/file: and any other scheme,
// scheme-relative "//…", backslash host escapes, and bare hosts — is rejected
// with a message naming the accepted forms. The empty/whitespace check stays
// with the caller (it owns the "cannot be empty" wording). Returns empty string
// if valid, an error message otherwise.
func ValidateWebTabURL(value string) string {
	const accepted = "URL must be an http:// or https:// URL, or a root-relative path"
	if strings.HasPrefix(value, "/") && !strings.HasPrefix(value, "//") && !strings.Contains(value, `\`) {
		u, err := url.Parse(value)
		if err == nil && u.Scheme == "" && u.Host == "" {
			return ""
		}
	}
	u, err := url.Parse(value)
	if err != nil || u.Host == "" {
		return accepted
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return accepted
	}
	return ""
}

// windowIDPattern matches a tmux window ID: an '@' followed by one or more digits
// (e.g. "@5"). Window IDs originate from tmux's #{window_id} and are never
// user-typed, but they flow into subprocess args, so they are validated against
// this strict shape (constitution §I — Security First). This is intentionally
// stricter than ValidateName, which permits '@' but does not constrain the value
// to the @N form.
var windowIDPattern = regexp.MustCompile(`^@[0-9]+$`)

// ValidateWindowID validates a tmux window ID (the canonical window identity).
// Returns empty string if valid, error message if invalid.
func ValidateWindowID(id, label string) string {
	if id == "" {
		return fmt.Sprintf("%s cannot be empty", label)
	}
	if !windowIDPattern.MatchString(id) {
		return fmt.Sprintf("%s must be a tmux window ID of the form @N", label)
	}
	return ""
}

// serverNamePattern matches valid server names: alphanumeric, hyphens, underscores.
var serverNamePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

// MaxServerNameLength is the maximum allowed length for server names.
const MaxServerNameLength = 64

// ValidateServerName validates a tmux server name against a strict pattern.
// Returns empty string if valid, error message if invalid.
func ValidateServerName(name string) string {
	if name == "" {
		return "Server name cannot be empty"
	}
	if len(name) > MaxServerNameLength {
		return fmt.Sprintf("Server name exceeds maximum length of %d characters", MaxServerNameLength)
	}
	if !serverNamePattern.MatchString(name) {
		return "Server name must contain only alphanumeric characters, hyphens, and underscores"
	}
	return ""
}

// identifierPattern matches a gig name (role, preset): alphanumeric plus hyphen
// and underscore, with the leading character constrained to alphanumeric or
// underscore so a name reaching argv as a bare positional can never read as a
// flag (constitution §I).
var identifierPattern = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_-]*$`)

// MaxIdentifierLength bounds an identifier. Role and preset names are short;
// 64 matches gig's own name rule and the server-name bound.
const MaxIdentifierLength = 64

// ValidateRole validates a gig role name. Returns empty string if valid, an
// error message otherwise. An empty role is the caller's "session" sentinel and
// is skipped by callers; this rule applies to a NON-empty role that will reach
// argv. An unregistered role is valid — gig resolves it as a worker.
func ValidateRole(name string) string {
	return ValidateIdentifier(name, "Role name")
}

// ValidateIdentifier is the shared strict-identifier rule behind ValidateRole
// and ValidateAgentPresetName: alphanumeric plus hyphen and underscore, up to
// MaxIdentifierLength characters. label prefixes the error messages. Returns
// empty string if valid.
func ValidateIdentifier(name, label string) string {
	if len(name) > MaxIdentifierLength {
		return fmt.Sprintf("%s exceeds maximum length of %d characters", label, MaxIdentifierLength)
	}
	if !identifierPattern.MatchString(name) {
		return label + " must contain only alphanumeric characters, hyphens, and underscores, and must not start with a hyphen"
	}
	return ""
}

// ValidateAgentPresetName validates an agent-preset name that will reach tmux
// option values and gig argv. It is the
// identifier allowlist, so the reserved name `none` passes like any other.
// Returns empty string if valid.
func ValidateAgentPresetName(name string) string {
	return ValidateIdentifier(name, "Agent preset name")
}

// ValidateWorktreeName validates a riff worktree name. It layers riff-seam-only
// hardening over the shared tmux-safe ValidateName rule (which the session/window
// callers also use — that shared rule is deliberately left unchanged). The extra
// rejections address how a worktree name is consumed downstream of riff: it
// becomes a `wt create --name` argv element (a leading `-` could look
// like a flag), a worktree directory basename (a `/` would split the path), and
// a `riff-<name>` tmux window name (a leading space is a surprising, error-prone
// name). Returns empty string if valid, an error message otherwise.
func ValidateWorktreeName(name string) string {
	if msg := ValidateName(name, "Worktree name"); msg != "" {
		return msg
	}
	if strings.HasPrefix(name, "-") {
		return "Worktree name must not start with a hyphen"
	}
	if strings.Contains(name, "/") {
		return "Worktree name must not contain a slash"
	}
	if strings.Contains(name, " ") {
		return "Worktree name must not contain spaces"
	}
	return ""
}

// ValidateRemoteName validates a host entry name stored in hosts.yaml. It
// layers hyphen/slash hardening over the shared tmux-safe ValidateNewName rule
// (which already bans empty/overlong names, forbidden metacharacters, colons,
// periods, and spaces): a leading `-` could read as a flag, and a `/` would
// look like a path segment. Returns empty string if valid, an error message
// otherwise.
func ValidateRemoteName(name string) string {
	if msg := ValidateNewName(name, "Remote name"); msg != "" {
		return msg
	}
	if strings.HasPrefix(name, "-") {
		return "Remote name must not start with a hyphen"
	}
	if strings.Contains(name, "/") {
		return "Remote name must not contain a slash"
	}
	return ""
}

// toolNamePattern matches a shll-toolkit tool name (a manifest key such as
// "run-kit", "fab-kit", "tu", "wt"): alphanumeric plus hyphen and underscore,
// with the leading char constrained to alphanumeric or underscore. Tool names
// originate from the REMOTE shll.ai version manifest and flow into a subprocess
// as bare positionals (`shll update <tool…>`), so they are validated against
// this strict identifier shape before use (constitution §I — Security First).
// A leading `-` is disallowed so a manifest-sourced name can never be
// interpreted as a flag by shll's arg parser. Mirrors identifierPattern.
var toolNamePattern = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_-]*$`)

// MaxToolNameLength bounds a tool name. Toolkit tool names are short identifiers
// (run-kit/fab-kit/tu/wt); 64 is generous and matches the server/tier bounds.
const MaxToolNameLength = 64

// ValidateToolName validates a shll-toolkit tool name sourced from the remote
// manifest before it is passed as an argument to `shll update`. Returns empty
// string if valid, an error message otherwise. Rejects an empty name, a leading
// `-` (flag-injection defense), whitespace/control characters, and any other
// non-identifier character (see toolNamePattern).
func ValidateToolName(name string) string {
	if name == "" {
		return "Tool name cannot be empty"
	}
	if len(name) > MaxToolNameLength {
		return fmt.Sprintf("Tool name exceeds maximum length of %d characters", MaxToolNameLength)
	}
	if !toolNamePattern.MatchString(name) {
		return "Tool name must contain only alphanumeric characters, hyphens, and underscores, and must not start with a hyphen"
	}
	return ""
}

// ValidateGUIID validates a GUI surface id. Exactly one GUI session exists per
// host, so the closed set is the single id "host" — the validator is where a
// second id lands later. Returns empty string if valid, an error message
// otherwise.
func ValidateGUIID(id string) string {
	if id == "host" {
		return ""
	}
	return `gui id must be "host"`
}

// ExpandTilde expands a leading ~ to $HOME and resolves the path.
// Returns the expanded path and an empty error string on success,
// or an empty path and error message on failure.
func ExpandTilde(raw string) (string, string) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "cannot determine home directory"
	}

	var expanded string

	if raw == "~" || strings.HasPrefix(raw, "~/") {
		expanded = filepath.Join(home, raw[1:])
		if raw == "~" {
			expanded = home
		}
	} else if strings.HasPrefix(raw, "~") {
		// Reject ~username syntax
		return "", "~user expansion is not supported; use ~/path"
	} else if filepath.IsAbs(raw) {
		expanded = filepath.Clean(raw)
	} else {
		// Bare relative path — resolve relative to $HOME
		expanded = filepath.Join(home, raw)
	}

	expanded = filepath.Clean(expanded)

	// Reject paths that escape $HOME
	if expanded != home && !strings.HasPrefix(expanded, home+"/") {
		return "", "Path must be under home directory"
	}

	return expanded, ""
}

// ValidatePath validates a file path.
// Returns empty string if valid, error message if invalid.
func ValidatePath(path, label string) string {
	if strings.TrimSpace(path) == "" {
		return fmt.Sprintf("%s cannot be empty", label)
	}
	if len(path) > 1024 {
		return fmt.Sprintf("%s exceeds maximum length", label)
	}
	if strings.ContainsAny(path, "\x00\n\r") {
		return fmt.Sprintf("%s contains invalid characters", label)
	}
	return ""
}

// SanitizeFilename sanitizes a user-provided filename for safe disk storage.
func SanitizeFilename(name string) string {
	// Strip null bytes
	sanitized := strings.ReplaceAll(name, "\x00", "")
	// Replace path separators with dash
	sanitized = strings.NewReplacer("/", "-", "\\", "-").Replace(sanitized)
	// Strip leading dots
	sanitized = strings.TrimLeft(sanitized, ".")
	// Strip sequences of 2+ dots (traversal remnants)
	sanitized = regexp.MustCompile(`\.{2,}`).ReplaceAllString(sanitized, "")
	// Collapse multiple dashes
	sanitized = regexp.MustCompile(`-{2,}`).ReplaceAllString(sanitized, "-")
	// Strip leading/trailing dashes
	sanitized = strings.Trim(sanitized, "-")
	sanitized = strings.TrimSpace(sanitized)

	if sanitized == "" {
		return "upload"
	}
	return sanitized
}

// runIDPattern is the operator-loop run id grammar: a sortable UTC timestamp,
// a dash, four random [a-z0-9].
var runIDPattern = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}-[a-z0-9]{4}$`)

// ValidRunID reports whether id is a well-formed operator-loop run id. Every id
// is checked before it reaches a path, a tmux argv, or the busy signal.
func ValidRunID(id string) bool { return runIDPattern.MatchString(id) }

// MaxGitRefLength bounds a user-supplied git ref, branch, or tag name passed
// to `wt create` / `git`.
const MaxGitRefLength = 256

var prNumberPattern = regexp.MustCompile(`^[1-9][0-9]{0,7}$`)

// ValidateGitRef validates a user-supplied git ref, branch, or tag name before
// it reaches `wt` or `git` argv (Constitution §I). Accepts standard refs
// (`HEAD`, `HEAD~5`, `origin/main`, `v3.26.0`, `feat/foo-bar`, SHAs) and rejects
// empty/oversized strings, leading `-` (flag injection), whitespace, control
// bytes, `..`, `@{`, `\`, `:`, `?`, `*`, `[`, leading/trailing `.` or `/`,
// `//`, `/.`, and `.lock` components.
func ValidateGitRef(ref, label string) string {
	if strings.TrimSpace(ref) == "" {
		return fmt.Sprintf("%s cannot be empty", label)
	}
	if len(ref) > MaxGitRefLength {
		return fmt.Sprintf("%s exceeds maximum length of %d characters", label, MaxGitRefLength)
	}
	if strings.HasPrefix(ref, "-") {
		return fmt.Sprintf("%s must not start with a hyphen", label)
	}
	if strings.HasPrefix(ref, "/") || strings.HasSuffix(ref, "/") || strings.HasPrefix(ref, ".") || strings.HasSuffix(ref, ".") {
		return fmt.Sprintf("%s has an invalid leading or trailing slash or period", label)
	}
	if strings.Contains(ref, "..") || strings.Contains(ref, "@{") || strings.Contains(ref, "//") || strings.Contains(ref, "/.") {
		return fmt.Sprintf("%s contains an invalid ref sequence", label)
	}
	if strings.HasSuffix(ref, ".lock") || strings.Contains(ref, ".lock/") {
		return fmt.Sprintf("%s cannot end with .lock", label)
	}
	for _, r := range ref {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return fmt.Sprintf("%s cannot contain whitespace or control characters", label)
		}
		if strings.ContainsRune(`\:?*[`, r) {
			return fmt.Sprintf("%s contains forbidden characters", label)
		}
	}
	return ""
}

// ValidatePRNumber validates a GitHub PR number passed to `wt create --pr`:
// only positive decimal integers (1..99999999) are accepted.
func ValidatePRNumber(raw string) string {
	if !prNumberPattern.MatchString(raw) {
		return "PR number must be a positive integer"
	}
	return ""
}
