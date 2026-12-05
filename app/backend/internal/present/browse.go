package present

import (
	"errors"
	"net/url"
	"path/filepath"
	"strings"
)

// ErrBrowsePassThrough distinguishes opener arguments from invalid routing targets.
var ErrBrowsePassThrough = errors.New("argument is for the platform opener")

// BrowseTarget validates the opener argument without reading the filesystem.
// It returns a target for ParseTargetWithOrigins and a label for the notice.
func BrowseTarget(raw string) (target, label string, err error) {
	if UnsafeBrowseScheme(raw) {
		return "", "", errors.New("javascript and data URLs are refused")
	}
	if m := portPattern.FindStringSubmatch(raw); m != nil {
		if _, err := parsePort(m[1]); err != nil {
			return "", "", err
		}
		return raw, "localhost" + raw, nil
	}

	scheme, _, _ := strings.Cut(raw, ":")
	lower := strings.ToLower(scheme)
	switch lower {
	case "http", "https", "file":
	default:
		return "", "", ErrBrowsePassThrough
	}
	normalized := lower + raw[len(scheme):]
	u, err := url.Parse(normalized)
	if err != nil || u.Opaque != "" {
		return "", "", errors.New("invalid browser URL")
	}
	switch lower {
	case "file":
		if (u.Host != "" && !strings.EqualFold(u.Host, "localhost")) ||
			u.User != nil || !filepath.IsAbs(u.Path) || strings.ContainsAny(u.Path, "\x00\r\n\t") {
			return "", "", errors.New("file URL must name an absolute local path")
		}
		return u.Path, filepath.Base(u.Path), nil
	default:
		if u.Hostname() == "" {
			return "", "", errors.New("browser URL requires a host")
		}
		if u.Port() != "" {
			if _, err := parsePort(u.Port()); err != nil {
				return "", "", err
			}
		}
		return normalized, u.Hostname(), nil
	}
}

// UnsafeBrowseScheme is checked even when the argv otherwise passes through.
func UnsafeBrowseScheme(raw string) bool {
	// Browsers trim ASCII whitespace and ignore embedded tabs and newlines in
	// scheme names. Apply the same rules before deciding to hand off argv.
	raw = strings.TrimLeftFunc(raw, func(r rune) bool { return r <= ' ' })
	scheme, _, ok := strings.Cut(raw, ":")
	if !ok {
		return false
	}
	scheme = strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(scheme)
	return strings.EqualFold(scheme, "javascript") || strings.EqualFold(scheme, "data")
}
