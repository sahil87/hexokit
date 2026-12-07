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
	cssToken = regexp.MustCompile(`(?is)/\*.*?(?:\*/|\z)|` +
		`"(?:[^"\\\r\n\f]|\\(?:\r\n|.))*"?|'(?:[^'\\\r\n\f]|\\(?:\r\n|.))*'?|` +
		`\\|@import\b|\bimage-set\(|\burl\(`)
	cssURLValue = regexp.MustCompile(`^\s*(?:"([^"\\\r\n\f]*)"|'([^'\\\r\n\f]*)'|([^\s"'()\\]*))\s*\)`)
)

type postTag struct {
	name          string
	close         bool
	attrs         map[string]string
	duplicateAttr string
	raw           string
	rawClosed     bool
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
			} else if tag.duplicateAttr == "" {
				tag.duplicateAttr = name
			}
		}
		if end := rawEndTag[tag.name]; end != nil {
			if boundary := end.FindStringIndex(data); boundary != nil {
				tag.raw, data = data[:boundary[0]], data[boundary[1]:]
				tag.rawClosed = true
			} else {
				tag.raw, data = data, ""
			}
		}
		tags = append(tags, tag)
	}
}

func readPostMetadata(data string) (postMetadata, error) {
	values := make(map[string][]string)
	retiredStatus := false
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
			if tag.close {
				continue
			}
			name := strings.ToLower(strings.TrimSpace(tag.attrs["name"]))
			// The retired field is caught wherever the element sits, so a
			// copied tag below the head cannot slip into a published page.
			if name == "hexokit:status" {
				retiredStatus = true
				continue
			}
			if inHead {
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
	if retiredStatus {
		problems = append(problems, errors.New("hexokit:status is no longer used; a release post goes live when its minor is released"))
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
		ext := path.Ext(name)
		switch ext {
		case ".html", ".svg", ".css":
			data, err := fs.ReadFile(source, actualPath)
			if err != nil {
				problems = append(problems, err)
				continue
			}
			document := path.Join(mount, name)
			report := func(err error) {
				if err != nil {
					problems = append(problems, fmt.Errorf("%s: %w", actualPath, err))
				}
			}
			check := func(ref string, extensions ...string) {
				report(checkResource(document, mount, ref, files, shared, extensions))
			}
			switch ext {
			case ".css":
				report(checkCSS(string(data), check))
			default:
				tags := postTags(string(data))
				if name == postPage && mount != sharedDir {
					report(checkSharedAssets(document, tags))
				}
				for _, tag := range tags {
					report(checkTagCSS(tag, check))
					report(checkTag(tag, check))
				}
			}
		}
	}
	return errors.Join(problems...)
}

func checkCSS(data string, check func(string, ...string)) error {
	var problems []error
	for {
		token := cssToken.FindStringIndex(data)
		if token == nil {
			return errors.Join(problems...)
		}
		kind := strings.ToLower(data[token[0]:token[1]])
		data = data[token[1]:]
		switch kind {
		case "\\":
			problems = append(problems, errors.New("CSS escapes are not supported in posts"))
		case "@import":
			problems = append(problems, errors.New("CSS @import is not supported in posts; use a <link>"))
		case "image-set(":
			problems = append(problems, errors.New("image-set() is not supported in posts; use a plain url()"))
		case "url(":
			value := cssURLValue.FindStringSubmatch(data)
			if value == nil {
				problems = append(problems, errors.New("unsupported CSS url() syntax; use a plain relative URL"))
				continue
			}
			check(strings.Join(value[1:], ""))
			data = data[len(value[0]):]
		}
	}
}

func resourceTarget(document, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	parsed, err := url.Parse(ref)
	if err != nil || parsed.IsAbs() || parsed.Host != "" || strings.HasPrefix(parsed.Path, "/") ||
		strings.Contains(parsed.Path, "\\") || strings.ContainsFunc(parsed.Path, unicode.IsControl) {
		return "", fmt.Errorf("resource %q must use a local relative URL", ref)
	}
	if parsed.Path == "" {
		return "", fmt.Errorf("missing resource path in %q", ref)
	}
	last := path.Base(parsed.Path)
	if strings.HasSuffix(parsed.Path, "/") || last == "." || last == ".." {
		return "", fmt.Errorf("resource %q must resolve to a file", ref)
	}
	return path.Join(path.Dir(document), parsed.Path), nil
}

func checkResource(document, mount, ref string, files, shared map[string]struct{}, extensions []string) error {
	if strings.HasPrefix(strings.TrimSpace(ref), "#") && len(extensions) == 0 {
		return nil
	}
	target, err := resourceTarget(document, ref)
	if err != nil {
		return err
	}
	dir, name, _ := strings.Cut(target, "/")
	var available map[string]struct{}
	switch dir {
	case sharedDir:
		available = shared
	case mount:
		available = files
	}
	if _, exists := available[name]; !exists {
		return fmt.Errorf("resource %q must exist in this folder or %s", ref, sharedDir)
	}
	if len(extensions) > 0 && !slices.Contains(extensions, path.Ext(name)) {
		return fmt.Errorf("resource %q must use %s", ref, strings.Join(extensions, " or "))
	}
	return nil
}

type sharedAssetTag struct {
	path, label, name, form string
	attrs                   []string
}

var sharedAssetTags = [...]sharedAssetTag{
	{
		path:  sharedDir + "/banner.css",
		label: "stylesheet",
		name:  "link",
		form:  `<link rel="stylesheet" href="../_shared/banner.css"> (optional type="text/css")`,
		attrs: []string{"rel", "href", "type"},
	},
	{
		path:  sharedDir + "/banner.js",
		label: "script",
		name:  "script",
		form:  `<script src="../_shared/banner.js" defer></script>`,
		attrs: []string{"src", "defer"},
	},
}

func checkSharedAssets(document string, tags []postTag) error {
	var counts [len(sharedAssetTags)]int
	var problems []error
	inert := 0
	for _, tag := range tags {
		if tag.name == "template" || tag.name == "noscript" {
			if tag.close {
				inert = max(0, inert-1)
			} else {
				inert++
			}
		}
		if tag.close || (tag.name != "link" && tag.name != "script") {
			continue
		}
		var targets []string
		for _, attr := range []string{"href", "src", "xlink:href"} {
			if target, err := resourceTarget(document, tag.attrs[attr]); err == nil {
				targets = append(targets, target)
			}
		}
		for i, asset := range sharedAssetTags {
			if !slices.Contains(targets, asset.path) {
				continue
			}
			if err := checkSharedAssetTag(tag, asset); err != nil {
				problems = append(problems, err)
				continue
			}
			if inert > 0 {
				problems = append(problems, fmt.Errorf("%s is inactive inside template or noscript. Use %s outside those elements", asset.path, asset.form))
				continue
			}
			counts[i]++
		}
	}
	for i, asset := range sharedAssetTags {
		switch counts[i] {
		case 0:
			problems = append(problems, fmt.Errorf("missing required %s %s. Use %s", asset.path, asset.label, asset.form))
		case 1:
		default:
			problems = append(problems, fmt.Errorf("duplicate required %s %s. Use exactly one %s", asset.path, asset.label, asset.form))
		}
	}
	return errors.Join(problems...)
}

func checkSharedAssetTag(tag postTag, asset sharedAssetTag) error {
	if tag.name != asset.name {
		return fmt.Errorf("%s requires a <%s> tag. Use %s", asset.path, asset.name, asset.form)
	}
	if tag.duplicateAttr != "" {
		return fmt.Errorf("%s has duplicate attribute %q. Use %s", asset.path, tag.duplicateAttr, asset.form)
	}
	for _, name := range slices.Sorted(maps.Keys(tag.attrs)) {
		if !slices.Contains(asset.attrs, name) {
			return fmt.Errorf("%s does not allow attribute %q. Use %s", asset.path, name, asset.form)
		}
	}
	switch tag.name {
	case "link":
		if strings.ToLower(tag.attrs["rel"]) != "stylesheet" {
			return fmt.Errorf("%s requires rel=\"stylesheet\". Use %s", asset.path, asset.form)
		}
		if kind, present := tag.attrs["type"]; present && strings.ToLower(kind) != "text/css" {
			return fmt.Errorf("%s only allows type=\"text/css\". Use %s", asset.path, asset.form)
		}
	case "script":
		if deferValue, present := tag.attrs["defer"]; !present || (deferValue != "" && strings.ToLower(deferValue) != "defer") {
			return fmt.Errorf("%s requires the defer attribute. Use %s", asset.path, asset.form)
		}
		if !tag.rawClosed || tag.raw != "" {
			return fmt.Errorf("%s requires a closing script tag and an empty body. Use %s", asset.path, asset.form)
		}
	}
	return nil
}

func checkTagCSS(tag postTag, check func(string, ...string)) error {
	var problems []error
	for _, attr := range []string{"style", "fill", "stroke", "filter", "mask", "clip-path", "cursor", "marker-start", "marker-mid", "marker-end"} {
		if data := tag.attrs[attr]; data != "" {
			problems = append(problems, checkCSS(data, check))
		}
	}
	if tag.name == "style" {
		problems = append(problems, checkCSS(tag.raw, check))
	}
	return errors.Join(problems...)
}

func checkTag(tag postTag, check func(string, ...string)) error {
	if tag.close {
		return nil
	}
	if tag.name == "base" || tag.hasAttr("srcdoc") || strings.EqualFold(strings.TrimSpace(tag.attrs["http-equiv"]), "refresh") {
		return errors.New("base, srcdoc and meta refresh are unavailable in posts")
	}
	// Static checks cover script attributes. Runtime loads belong to author review.
	if (tag.name == "script" && slices.Contains([]string{"module", "importmap"}, strings.ToLower(strings.TrimSpace(tag.attrs["type"])))) ||
		(tag.name == "link" && slices.Contains(strings.Fields(strings.ToLower(tag.attrs["rel"])), "modulepreload")) {
		return errors.New("module scripts are not supported in posts")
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
