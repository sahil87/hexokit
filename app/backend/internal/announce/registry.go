// Package announce owns the compiled notices and the host's announcement marks.
package announce

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type Kind string

const KindMustSee Kind = "must-see"

func ParseKind(s string) (Kind, error) {
	if s == string(KindMustSee) {
		return KindMustSee, nil
	}
	return "", fmt.Errorf("unknown announcement kind %q", s)
}

type Link struct {
	Label string `json:"label"`
	Href  string `json:"href"`
}

type Entry struct {
	ID    string `json:"id"`
	Since string `json:"since"`
	Kind  Kind   `json:"kind"`
	Title string `json:"title"`
	Body  string `json:"body"`
	Links []Link `json:"links"`
}

// TelemetryNoticeID is the compiled notice that gates usage telemetry.
const TelemetryNoticeID = "telemetry-notice"

// Registry returns the notices compiled into this release.
func Registry() []Entry {
	return []Entry{{
		ID:    TelemetryNoticeID,
		Since: "3.26.4",
		Kind:  KindMustSee,
		Title: "HexoKit now sends anonymous usage pings",
		Body:  "Once a day while you use it, this install reports its version, platform and the kind of client connected. No names, paths or terminal content. Sending starts 24 hours after this notice first appears.",
		Links: []Link{
			{Label: "What is sent", Href: "https://hexokit.com/docs/telemetry/"},
			{Label: "Settings", Href: "?settings=all/telemetry.enabled"},
		},
	}}
}

var (
	noticeID = regexp.MustCompile(`^[a-z0-9-]{1,48}$`)
	postID   = regexp.MustCompile(`^([0-9]{1,3}\.[0-9]{1,4})(-[a-z0-9]{1,16})?$`)
	release  = regexp.MustCompile(`^v?([0-9]+)\.([0-9]+)\.([0-9]+)(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$`)
)

func ValidNoticeID(id string) bool {
	return id != "posts" && noticeID.MatchString(id)
}

// WelcomePostID is the one reserved non-release post ID: the fresh-install
// welcome post. It has no minor, so it never goes through ParsePostID.
const WelcomePostID = "welcome"

// ParsePostID validates a release post ID and returns its minor, excluding
// any suffix.
func ParsePostID(id string) (minor string, ok bool) {
	parts := postID.FindStringSubmatch(id)
	if parts == nil {
		return "", false
	}
	return parts[1], true
}

// ValidPostID reports whether id is a release post ID or WelcomePostID.
func ValidPostID(id string) bool {
	_, ok := ParsePostID(id)
	return ok || id == WelcomePostID
}

func releaseParts(version string) ([3]int, bool) {
	var numbers [3]int
	parts := release.FindStringSubmatch(version)
	if parts == nil {
		return numbers, false
	}
	for i := range numbers {
		number, err := strconv.Atoi(parts[i+1])
		if err != nil {
			return [3]int{}, false
		}
		numbers[i] = number
	}
	return numbers, true
}

func MinorVersion(version string) string {
	parts, ok := releaseParts(strings.TrimSpace(version))
	if !ok {
		return ""
	}
	return fmt.Sprintf("%d.%d", parts[0], parts[1])
}

func newestFirst(entries []Entry) []Entry {
	ordered := slices.Clone(entries)
	slices.SortStableFunc(ordered, func(a, b Entry) int {
		left, _ := releaseParts(b.Since)
		right, _ := releaseParts(a.Since)
		return slices.Compare(left[:], right[:])
	})
	return ordered
}
