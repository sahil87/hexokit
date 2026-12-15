package tabaddr

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"hexokit/internal/hosts"
	"hexokit/internal/layoutspec"
	"hexokit/internal/tmux"
	"hexokit/internal/validate"
)

// RefKind is the closed set of target reference shapes ParseRef produces.
type RefKind string

const (
	RefURL            RefKind = "url"
	RefHostShort      RefKind = "host-short"
	RefWorkspaceShort RefKind = "workspace-short"
	RefBare           RefKind = "bare"
)

var validRefKinds = map[RefKind]bool{
	RefURL:            true,
	RefHostShort:      true,
	RefWorkspaceShort: true,
	RefBare:           true,
}

// ParseRefKind parses a raw string into the closed RefKind set.
func ParseRefKind(s string) (RefKind, error) {
	k := RefKind(s)
	if !validRefKinds[k] {
		return "", fmt.Errorf("invalid ref kind %q", s)
	}
	return k, nil
}

// String returns the wire string value of RefKind.
func (k RefKind) String() string {
	return string(k)
}

// Ref is a parsed universal CLI tab/pane reference.
type Ref struct {
	Kind     RefKind // RefURL | RefHostShort | RefWorkspaceShort | RefBare
	Origin   string  // normalized "https://hk-loom2.tail1234.ts.net" (RefURL only)
	Host     string  // hosts.yaml lookup token (RefHostShort) or lowercased hostname (RefURL)
	Server   string  // tmux server name (validated via validate.ValidateServerName)
	WindowID string  // "@N" or ""
	PaneID   string  // "%N" or ""
	Surface  string  // "web" | "tty" | "code" | "gui" | ""
	Index    int     // 1-based web tab slot; 0 = absent
}

// ParseRef parses canonical tab URLs, slash-shorthand addresses, and bare
// tab/pane forms into a Ref without performing any I/O or subprocess calls.
func ParseRef(raw string) (Ref, error) {
	if raw == "" {
		return Ref{Kind: RefBare}, nil
	}
	for _, r := range raw {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return Ref{}, fmt.Errorf("invalid tab reference %q: contains whitespace or control characters", raw)
		}
	}

	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return parseURLRef(raw)
	}
	if strings.Contains(raw, "://") {
		return Ref{}, fmt.Errorf("invalid tab reference %q: URL must use http:// or https://", raw)
	}
	return parseShorthandOrBareRef(raw)
}

func parseURLRef(raw string) (Ref, error) {
	// Split the optional fragment before net/url.Parse runs: Go's url.Parse
	// treats `#%7` as an invalid percent-escape and unescapes `#%12` into a
	// control byte instead of keeping the literal pane token.
	baseRaw := raw
	var paneID, surface string
	var index int
	if hash := strings.IndexByte(raw, '#'); hash >= 0 {
		baseRaw = raw[:hash]
		frag := raw[hash+1:]
		if frag == "" {
			return Ref{}, fmt.Errorf("invalid tab URL %q: empty fragment", raw)
		}
		if strings.HasPrefix(frag, "%") {
			if !tmux.ValidPaneID(frag) {
				return Ref{}, fmt.Errorf("invalid tab URL %q: fragment must be #%s, #<surface>, or #web/<n>", raw, "%N")
			}
			paneID = frag
		} else {
			var err error
			surface, index, err = parseSurfaceFragment(frag)
			if err != nil {
				return Ref{}, fmt.Errorf("invalid tab URL %q: %w", raw, err)
			}
		}
	}

	normOrigin, err := hosts.NormalizeOrigin(baseRaw)
	if err != nil {
		return Ref{}, fmt.Errorf("invalid tab URL %q: %w", raw, err)
	}
	u, err := url.Parse(baseRaw)
	if err != nil {
		return Ref{}, fmt.Errorf("invalid tab URL %q: %w", raw, err)
	}
	if u.RawQuery != "" || strings.Contains(baseRaw, "?") {
		return Ref{}, fmt.Errorf("invalid tab URL %q: query strings are not allowed", raw)
	}

	escPath := u.EscapedPath()
	if !strings.HasPrefix(escPath, "/") {
		return Ref{}, fmt.Errorf("invalid tab URL %q: expected path /{server}/{window}", raw)
	}
	segs := strings.Split(escPath[1:], "/")
	if len(segs) != 2 || segs[0] == "" || segs[1] == "" {
		return Ref{}, fmt.Errorf("invalid tab URL %q: expected exactly 2 path segments /{server}/{window}", raw)
	}

	server, err := url.PathUnescape(segs[0])
	if err != nil {
		return Ref{}, fmt.Errorf("invalid tab URL %q: invalid server segment: %w", raw, err)
	}
	if msg := validate.ValidateServerName(server); msg != "" {
		return Ref{}, fmt.Errorf("invalid tab URL %q: %s", raw, msg)
	}

	winRaw, err := url.PathUnescape(segs[1])
	if err != nil {
		return Ref{}, fmt.Errorf("invalid tab URL %q: invalid window segment: %w", raw, err)
	}
	windowID := winRaw
	if !strings.HasPrefix(windowID, "@") {
		windowID = "@" + windowID
	}
	if msg := validate.ValidateWindowID(windowID, "Window ID"); msg != "" {
		return Ref{}, fmt.Errorf("invalid tab URL %q: %s", raw, msg)
	}

	return Ref{
		Kind:     RefURL,
		Origin:   normOrigin,
		Host:     strings.ToLower(u.Hostname()),
		Server:   server,
		WindowID: windowID,
		PaneID:   paneID,
		Surface:  surface,
		Index:    index,
	}, nil
}

func parseSurfaceFragment(frag string) (string, int, error) {
	segs := strings.Split(frag, "/")
	switch len(segs) {
	case 1:
		if !layoutspec.IsSurface(segs[0]) {
			return "", 0, fmt.Errorf("fragment %q must be #%s, #<surface>, or #web/<n>", frag, "%N")
		}
		return segs[0], 0, nil
	case 2:
		if segs[0] != "web" {
			return "", 0, fmt.Errorf("only #web carries an /<n> index in fragment %q", frag)
		}
		if !isASCIIDigits(segs[1]) {
			return "", 0, fmt.Errorf("web fragment index in %q must be 1..%d", frag, tmux.MaxWebTabs)
		}
		n, err := strconv.Atoi(segs[1])
		if err != nil || n < 1 || n > tmux.MaxWebTabs {
			return "", 0, fmt.Errorf("web fragment index in %q out of range 1..%d", frag, tmux.MaxWebTabs)
		}
		return "web", n, nil
	default:
		return "", 0, fmt.Errorf("invalid fragment %q", frag)
	}
}

func isASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func parseShorthandOrBareRef(raw string) (Ref, error) {
	segments := strings.Split(raw, "/")
	for _, seg := range segments {
		if seg == "" {
			return Ref{}, fmt.Errorf("invalid tab address %q: empty segment", raw)
		}
	}

	pivotIdx := -1
	pivotCount := 0
	for i, seg := range segments {
		if isPivotSegment(seg) {
			pivotIdx = i
			pivotCount++
		}
	}
	if pivotCount > 1 {
		return Ref{}, fmt.Errorf("invalid tab address %q: multiple window or pane IDs", raw)
	}
	if pivotCount == 0 {
		a, err := Parse(raw)
		if err != nil {
			return Ref{}, err
		}
		return Ref{
			Kind:     RefBare,
			WindowID: a.WindowID,
			Surface:  a.Surface,
			Index:    a.Index,
		}, nil
	}

	if pivotIdx > 2 {
		return Ref{}, fmt.Errorf("invalid tab address %q: too many prefix segments (want [host/]{server}/%s)", raw, segments[pivotIdx])
	}

	var ref Ref
	switch pivotIdx {
	case 0:
		ref.Kind = RefBare
	case 1:
		if msg := validate.ValidateServerName(segments[0]); msg != "" {
			return Ref{}, fmt.Errorf("invalid tab address %q: %s", raw, msg)
		}
		ref.Kind = RefWorkspaceShort
		ref.Server = segments[0]
	case 2:
		if msg := hosts.ValidateName(segments[0]); msg != "" {
			return Ref{}, fmt.Errorf("invalid tab address %q: %s", raw, msg)
		}
		if msg := validate.ValidateServerName(segments[1]); msg != "" {
			return Ref{}, fmt.Errorf("invalid tab address %q: %s", raw, msg)
		}
		ref.Kind = RefHostShort
		ref.Host = segments[0]
		ref.Server = segments[1]
	}

	pivot := segments[pivotIdx]
	if strings.HasPrefix(pivot, "%") {
		if pivotIdx < len(segments)-1 {
			return Ref{}, fmt.Errorf("invalid tab address %q: pane ID %s cannot carry a surface suffix", raw, pivot)
		}
		ref.PaneID = pivot
		return ref, nil
	}

	tail := strings.Join(segments[pivotIdx:], "/")
	a, err := Parse(tail)
	if err != nil {
		return Ref{}, fmt.Errorf("invalid tab address %q: %w", raw, err)
	}
	ref.WindowID = a.WindowID
	ref.Surface = a.Surface
	ref.Index = a.Index
	return ref, nil
}

func isPivotSegment(seg string) bool {
	return validate.ValidateWindowID(seg, "Window ID") == "" || tmux.ValidPaneID(seg)
}

// LooksLikeRef reports whether raw looks like a tab/pane reference rather than
// a layout expression (used by `tab layout`'s 1-argument disambiguation).
func LooksLikeRef(raw string) bool {
	if raw == "" {
		return false
	}
	if strings.HasPrefix(raw, "@") || strings.HasPrefix(raw, "=") {
		return true
	}
	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return true
	}
	if strings.Contains(raw, "/") {
		for _, seg := range strings.Split(raw, "/") {
			if isPivotSegment(seg) {
				return true
			}
		}
	}
	return false
}

// FormatCanonicalURL builds `<normalizedOrigin>/<server>/<N>[#<paneID>]`.
func FormatCanonicalURL(origin, server, windowID, paneID string) (string, error) {
	return FormatCanonicalSurfaceURL(origin, server, windowID, paneID, "", 0)
}

// FormatCanonicalSurfaceURL builds `<normalizedOrigin>/<server>/<N>[#<paneID> | #<surface>[/<n>]]`.
// paneID and surface are mutually exclusive; index is valid only when surface == "web".
func FormatCanonicalSurfaceURL(origin, server, windowID, paneID, surface string, index int) (string, error) {
	normOrigin, err := hosts.NormalizeOrigin(origin)
	if err != nil {
		return "", err
	}
	if msg := validate.ValidateServerName(server); msg != "" {
		return "", fmt.Errorf("invalid server name %q: %s", server, msg)
	}
	if msg := validate.ValidateWindowID(windowID, "Window ID"); msg != "" {
		return "", fmt.Errorf("%s", msg)
	}
	if paneID != "" && surface != "" {
		return "", fmt.Errorf("pane ID %q and surface %q are mutually exclusive", paneID, surface)
	}
	if surface == "" && index != 0 {
		return "", fmt.Errorf("surface index %d requires a surface", index)
	}
	out := normOrigin + "/" + server + "/" + strings.TrimPrefix(windowID, "@")
	if paneID != "" {
		if !tmux.ValidPaneID(paneID) {
			return "", fmt.Errorf("invalid pane ID %q: want %%N", paneID)
		}
		out += "#" + paneID
	} else if surface != "" {
		if !layoutspec.IsSurface(surface) {
			return "", fmt.Errorf("unknown surface %q", surface)
		}
		if index != 0 {
			if surface != "web" {
				return "", fmt.Errorf("only web surface supports an index (got %q/%d)", surface, index)
			}
			if index < 1 || index > tmux.MaxWebTabs {
				return "", fmt.Errorf("web tab index %d out of range 1..%d", index, tmux.MaxWebTabs)
			}
			out += "#" + surface + "/" + strconv.Itoa(index)
		} else {
			out += "#" + surface
		}
	}
	return out, nil
}

// FormatShort formats `[<host>/]<server>/<target>`, picking paneID when
// non-empty else windowID.
func FormatShort(host, server, windowID, paneID string) string {
	return FormatShortSurface(host, server, windowID, paneID, "", 0)
}

// FormatShortSurface formats `[<host>/]<server>/<target>`, picking paneID when
// non-empty else `<windowID>[/<surface>[/<n>]]`.
func FormatShortSurface(host, server, windowID, paneID, surface string, index int) string {
	target := paneID
	if target == "" {
		target = windowID
		if surface != "" {
			if index > 0 {
				target += "/" + surface + "/" + strconv.Itoa(index)
			} else {
				target += "/" + surface
			}
		}
	}
	if host != "" {
		return host + "/" + server + "/" + target
	}
	return server + "/" + target
}
