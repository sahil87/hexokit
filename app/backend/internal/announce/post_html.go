package announce

import (
	"errors"
	"fmt"
	"html"
	"io/fs"
	"maps"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	htmlTag   = regexp.MustCompile("(?s)<!--.*?-->|<![^>]*>|<(/?)([a-zA-Z][a-zA-Z0-9:-]*)((?:[^>\"']|\"[^\"]*\"|'[^']*')*)>")
	htmlAttr  = regexp.MustCompile(`([^\s=/<>]+)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+)))?`)
	rawEndTag = map[string]*regexp.Regexp{
		"title": regexp.MustCompile(`(?i)</title\s*>`), "style": regexp.MustCompile(`(?i)</style\s*>`),
		"script": regexp.MustCompile(`(?i)</script\s*>`), "textarea": regexp.MustCompile(`(?i)</textarea\s*>`),
	}
	cssComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	cssURL     = regexp.MustCompile(`(?i)\burl\(\s*(?:"([^"]*)"|'([^']*)'|([^)]*))\s*\)|@import\s+(?:"([^"]*)"|'([^']*)')`)
)

type postTag struct {
	name  string
	close bool
	attrs map[string]string
	raw   string
}

func (tag postTag) hasAttr(name string) bool {
	_, exists := tag.attrs[name]
	return exists
}

// postTags extracts the head fields and resource-bearing attributes of the
// authored pages. Comments and raw text cannot introduce markup.
func postTags(data string) []postTag {
	var tags []postTag
	for {
		match := htmlTag.FindStringSubmatchIndex(data)
		if match == nil {
			return tags
		}
		input := data
		data = data[match[1]:]
		if match[4] < 0 {
			continue
		}
		tag := postTag{name: strings.ToLower(input[match[4]:match[5]]), close: match[2] != match[3]}
		if tag.close {
			tags = append(tags, tag)
			continue
		}
		tag.attrs = make(map[string]string)
		for _, attr := range htmlAttr.FindAllStringSubmatch(input[match[6]:match[7]], -1) {
			name := strings.ToLower(attr[1])
			if !tag.hasAttr(name) {
				tag.attrs[name] = html.UnescapeString(strings.Join(attr[2:], ""))
			}
		}
		if end := rawEndTag[tag.name]; end != nil {
			if boundary := end.FindStringIndex(data); boundary != nil {
				tag.raw, data = data[:boundary[0]], data[boundary[1]:]
			} else {
				tag.raw, data = data, ""
			}
		}
		tags = append(tags, tag)
	}
}

func readPostMetadata(data string) (postMetadata, error) {
	values := make(map[string][]string)
	inHead := false
	for _, tag := range postTags(data) {
		switch tag.name {
		case "head":
			inHead = !tag.close
		case "body":
			inHead = false
		case "title":
			if inHead && !tag.close {
				values["title"] = append(values["title"], html.UnescapeString(tag.raw))
			}
		case "meta":
			if inHead && !tag.close {
				name := strings.ToLower(strings.TrimSpace(tag.attrs["name"]))
				values[name] = append(values[name], tag.attrs["content"])
			}
		}
	}

	var problems []error
	field := func(name string, limit int) string {
		switch len(values[name]) {
		case 0:
			problems = append(problems, fmt.Errorf("missing %s in head", name))
			return ""
		case 1:
			value := strings.TrimSpace(values[name][0])
			if value == "" || (limit > 0 && utf8.RuneCountInString(value) > limit) {
				problems = append(problems, fmt.Errorf("invalid %s length", name))
			}
			return value
		default:
			problems = append(problems, fmt.Errorf("duplicate %s in head", name))
			return ""
		}
	}
	meta := postMetadata{title: field("title", 80), teaser: field("description", 160)}
	if raw := field("hexokit:status", 0); raw != "" {
		var err error
		meta.status, err = ParsePostStatus(raw)
		problems = append(problems, err)
	}
	if robots := field("robots", 0); robots != "" && !strings.EqualFold(robots, "noindex") {
		problems = append(problems, errors.New("robots must be noindex"))
	}
	return meta, errors.Join(problems...)
}

func checkFiles(source fs.FS, folder, mount string, files, shared map[string]struct{}) error {
	var problems []error
	for _, name := range slices.Sorted(maps.Keys(files)) {
		actualPath := path.Join(folder, name)
		switch path.Ext(name) {
		case ".html", ".svg", ".css":
			data, err := fs.ReadFile(source, actualPath)
			if err != nil {
				problems = append(problems, err)
				continue
			}
			check := func(ref string, extensions ...string) {
				if err := checkResource(path.Join(mount, name), ref, files, shared, extensions); err != nil {
					problems = append(problems, fmt.Errorf("%s: %w", actualPath, err))
				}
			}
			if path.Ext(name) == ".css" {
				checkCSS(string(data), check)
			} else {
				for _, tag := range postTags(string(data)) {
					if err := checkTag(tag, check); err != nil {
						problems = append(problems, fmt.Errorf("%s: %w", actualPath, err))
					}
				}
			}
		}
	}
	return errors.Join(problems...)
}

func checkCSS(data string, check func(string, ...string)) {
	for _, match := range cssURL.FindAllStringSubmatch(cssComment.ReplaceAllString(data, ""), -1) {
		check(strings.TrimSpace(strings.Join(match[1:], "")))
	}
}

func checkResource(document, ref string, files, shared map[string]struct{}, extensions []string) error {
	ref = strings.TrimSpace(ref)
	if strings.HasPrefix(ref, "#") {
		return nil
	}
	parsed, err := url.Parse(ref)
	if err != nil || parsed.IsAbs() || parsed.Host != "" || strings.HasPrefix(parsed.Path, "/") ||
		strings.Contains(parsed.Path, "\\") || strings.ContainsFunc(parsed.Path, unicode.IsControl) {
		return fmt.Errorf("resource %q must use a local relative URL", ref)
	}
	if parsed.Path == "" {
		return fmt.Errorf("missing resource path in %q", ref)
	}
	target := path.Join(path.Dir(document), parsed.Path)
	mount, name, _ := strings.Cut(target, "/")
	var available map[string]struct{}
	switch mount {
	case sharedDir:
		available = shared
	case postMount:
		if strings.HasPrefix(document, postMount+"/") {
			available = files
		}
	}
	if _, exists := available[name]; !exists {
		return fmt.Errorf("resource %q must exist in this folder or %s", ref, sharedDir)
	}
	if len(extensions) > 0 && !slices.Contains(extensions, path.Ext(name)) {
		return fmt.Errorf("resource %q must use %s", ref, strings.Join(extensions, " or "))
	}
	return nil
}

func checkTag(tag postTag, check func(string, ...string)) error {
	if tag.close {
		return nil
	}
	for _, attr := range []string{"style", "fill", "stroke", "filter", "mask", "clip-path", "cursor", "marker-start", "marker-mid", "marker-end"} {
		checkCSS(tag.attrs[attr], check)
	}
	if tag.name == "style" {
		checkCSS(tag.raw, check)
	}
	if tag.name == "base" || tag.hasAttr("srcdoc") || strings.EqualFold(strings.TrimSpace(tag.attrs["http-equiv"]), "refresh") {
		return errors.New("base, srcdoc and meta refresh are unavailable in posts")
	}

	for _, attr := range []string{"src", "poster", "background", "xlink:href", "href", "data"} {
		if !tag.hasAttr(attr) || (attr == "data" && tag.name != "object") {
			continue
		}
		ref := tag.attrs[attr]
		if tag.name == "a" && (attr == "href" || attr == "xlink:href") {
			if err := checkAnchor(tag, ref); err != nil {
				return err
			}
			continue
		}
		switch {
		case tag.name == "img" || tag.name == "image" || attr == "poster":
			check(ref, ".webp", ".svg")
		case tag.name == "video" || (tag.name == "source" && !tag.hasAttr("srcset")):
			check(ref, ".webm")
		default:
			check(ref)
		}
	}
	for _, attr := range []string{"srcset", "imagesrcset"} {
		for _, candidate := range strings.Split(tag.attrs[attr], ",") {
			if fields := strings.Fields(candidate); len(fields) > 0 {
				check(fields[0], ".webp", ".svg")
			}
		}
	}
	if tag.name == "img" && strings.TrimSpace(tag.attrs["alt"]) == "" {
		return errors.New("img requires alt text")
	}
	if tag.name == "video" && (!tag.hasAttr("muted") || !tag.hasAttr("playsinline") ||
		!tag.hasAttr("loop") || !tag.hasAttr("poster") || tag.hasAttr("autoplay")) {
		return errors.New("video requires muted, playsinline, loop and a poster and uses banner.js for autoplay")
	}
	return nil
}

func checkAnchor(tag postTag, ref string) error {
	parsed, err := url.Parse(strings.TrimSpace(ref))
	if err != nil {
		return fmt.Errorf("invalid link %q", ref)
	}
	if parsed.IsAbs() && parsed.Scheme != "https" && parsed.Scheme != "http" && parsed.Scheme != "mailto" {
		return fmt.Errorf("unsupported link scheme in %q", ref)
	}
	if (parsed.IsAbs() || parsed.Host != "") &&
		(tag.attrs["target"] != "_blank" || !slices.Contains(strings.Fields(strings.ToLower(tag.attrs["rel"])), "noopener")) {
		return fmt.Errorf("outside link %q requires target=_blank and rel=noopener", ref)
	}
	if tag.hasAttr("ping") {
		return errors.New("anchor ping is unavailable in posts")
	}
	return nil
}
