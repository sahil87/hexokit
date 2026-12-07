package announce

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

const (
	bannerStyle  = `<link rel="stylesheet" href="../_shared/banner.css">`
	bannerScript = `<script src="../_shared/banner.js" defer></script>`
	goodPost     = `<!doctype html>
<html><head>
<title>Three tools changed &amp; one noticed.</title>
<meta name="description" content="The toolkit's monthly update.">
<meta name="robots" content="noindex">
` + bannerStyle + "\n" + bannerScript + `
</head><body>Release notes</body></html>`
)

var statusPost = strings.Replace(goodPost, `<meta name="robots"`,
	"<meta name=\"hexokit:status\" content=\"draft\">\n<meta name=\"robots\"", 1)

func TestPostValidation(t *testing.T) {
	tests := []struct {
		name, path, page, want string
	}{
		{"bad id", "3.26.1/index.html", goodPost, "valid post id"},
		{"non-release name", "hello/index.html", goodPost, "valid post id"},
		{"welcome variant", "welcome-b/index.html", goodPost, "valid post id"},
		{"invalid welcome", "welcome/index.html", strings.ReplaceAll(goodPost, "noindex", "index"), "robots must be noindex"},
		{"missing index", "3.26/notes.html", goodPost, "missing index.html"},
		{"missing title", "3.26/index.html", strings.ReplaceAll(goodPost, "<title>Three tools changed &amp; one noticed.</title>", ""), "missing title"},
		{"long title", "3.26/index.html", strings.ReplaceAll(goodPost, "Three tools changed &amp; one noticed.", strings.Repeat("界", 81)), "invalid title length"},
		{"duplicate title", "3.26/index.html", strings.ReplaceAll(goodPost, "</title>", "</title><title>Other</title>"), "duplicate title"},
		{"missing description", "3.26/index.html", strings.ReplaceAll(goodPost, "description", "unknown"), "missing description"},
		{"long description", "3.26/index.html", strings.ReplaceAll(goodPost, "The toolkit's monthly update.", strings.Repeat("💡", 161)), "invalid description length"},
		{"status field rejected", "3.26/index.html", statusPost, "hexokit:status is no longer used"},
		{"status field rejected in template", "_templates/demo/index.html", statusPost, "hexokit:status is no longer used"},
		{"body status field rejected", "3.26/index.html", addToPost(`<meta name="hexokit:status" content="draft">`), "hexokit:status is no longer used"},
		{"body status field rejected in template", "_templates/demo/index.html", addToPost(`<meta name="hexokit:status" content="draft">`), "hexokit:status is no longer used"},
		{"missing robots", "3.26/index.html", strings.ReplaceAll(goodPost, "robots", "unknown"), "missing robots"},
		{"wrong robots", "3.26/index.html", strings.ReplaceAll(goodPost, "noindex", "index"), "robots must be noindex"},
		{"missing stylesheet", "3.26/index.html", strings.Replace(goodPost, bannerStyle, "", 1), "missing required _shared/banner.css stylesheet"},
		{"stylesheet preloaded only", "3.26/index.html", strings.Replace(goodPost, bannerStyle, `<link rel="preload" as="style" href="../_shared/banner.css">`, 1), "missing required _shared/banner.css stylesheet"},
		{"inactive stylesheet type", "_templates/demo/index.html", strings.Replace(goodPost, bannerStyle, `<link rel="stylesheet" type="text/plain" href="../_shared/banner.css">`, 1), "missing required _shared/banner.css stylesheet"},
		{"missing script in template", "_templates/demo/index.html", strings.Replace(goodPost, bannerScript, "", 1), "missing required _shared/banner.js script"},
		{"script in template element", "3.26/index.html", strings.Replace(goodPost, bannerScript, "<template>"+bannerScript+"</template>", 1), "missing required _shared/banner.js script"},
		{"absolute script", "3.26/index.html", addToPost(`<script src="https://outside.example/code.js"></script>`), "local relative URL"},
		{"missing script source", "3.26/index.html", addToPost(`<script src="missing.js"></script>`), "resource \"missing.js\" must exist"},
		{"module dependency", "3.26/index.html", addToPost(`<script type="MODULE">import "./missing.js";</script>`), "module scripts are not supported"},
		{"module preload", "3.26/index.html", addToPost(`<link rel="modulepreload" href="https://outside.example/module.js">`), "module scripts are not supported"},
		{"protocol-relative image", "3.26/index.html", addToPost(`<img alt="Demo" src="//outside.example/img.webp">`), "local relative URL"},
		{"root-relative path", "3.26/index.html", addToPost(`<script src="/_shared/code.js"></script>`), "local relative URL"},
		{"entity URL", "3.26/index.html", addToPost(`<iframe src="&#x68;ttps://outside.example"></iframe>`), "local relative URL"},
		{"srcset", "3.26/index.html", addToPost(`<img alt="Graphic" srcset="image.webp 1x, //outside.example/img.webp 2x">`), "local relative URL"},
		{"CSS URL", "3.26/index.html", addToPost(`<div style="background: url('//outside.example/texture.webp')"></div>`), "local relative URL"},
		{"CSS URL after caption", "3.26/index.html", addToPost(`<style>.art::before { content: "url(ignore.webp)"; background: URL(missing.webp) }</style>`), "resource \"missing.webp\" must exist"},
		{"CSS import", "3.26/index.html", addToPost(`<style>@import "https://outside.example/styles.css";</style>`), "CSS @import is not supported in posts; use a <link>"},
		{"compact CSS import", "3.26/index.html", addToPost(`<style>@import"palette.css";</style>`), "CSS @import is not supported"},
		{"CSS import with comment", "3.26/index.html", addToPost(`<style>@IMPORT/**/url("palette.css") layer(palette);</style>`), "CSS @import is not supported"},
		{"CSS image-set", "3.26/index.html", addToPost(`<div style="background: image-set('missing.webp' 1x)"></div>`), "image-set() is not supported"},
		{"prefixed CSS image-set", "3.26/index.html", addToPost(`<style>.art { background: -webkit-image-set("https://outside.example/asset.webp" 1x) }</style>`), "image-set() is not supported"},
		{"escaped CSS image-set", "3.26/index.html", addToPost(`<style>.art { background: \69mage-set("missing.webp" 1x) }</style>`), "CSS escapes are not supported"},
		{"outside path", "3.26/index.html", addToPost(`<img alt="Graphic" src="../3.25/image.webp">`), "must exist in this folder or _shared"},
		{"missing alt", "3.26/index.html", addToPost(`<img src="image.webp">`), "requires alt text"},
		{"wrong image type", "3.26/index.html", addToPost(`<img alt="Demo" src="clip.webm">`), "must use .webp or .svg"},
		{"wrong video behavior", "3.26/index.html", addToPost(`<video src="clip.webm" autoplay></video>`), "requires muted, playsinline, loop and a poster"},
		{"outside anchor", "3.26/index.html", addToPost(`<a href="https://outside.example">Example</a>`), "requires target=_blank and rel=noopener"},
		{"invalid asset reference", "3.26/index.html", addToPost(`<img src="//outside.example/img.webp" alt="Demo">`), "local relative URL"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			folder := filepath.ToSlash(filepath.Dir(tc.path))
			source := sharedPostFixtures()
			source[tc.path] = &fstest.MapFile{Data: []byte(tc.page)}
			source[folder+"/clip.webm"] = &fstest.MapFile{Data: []byte("video")}
			_, err := readPostTree(source)
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), folder) {
				t.Fatalf("validation error = %v, want %q with path %q", err, tc.want, folder)
			}
		})
	}
}

func addToPost(fragment string) string {
	return strings.Replace(goodPost, "</body>", fragment+"</body>", 1)
}

func sharedPostFixtures() fstest.MapFS {
	return fstest.MapFS{
		"_shared/banner.css": {Data: []byte("body { color: CanvasText; }")},
		"_shared/banner.js":  {Data: []byte("'use strict';")},
	}
}

func TestPostRequiresPlainSharedAssetTags(t *testing.T) {
	const oldDigest = "sha384-toxkkxyqDU3M5TATsq5esH/FMfZGu8BFdNxP1uTuBZ/HaruY3FU0QKOAtPWskEJi"
	tests := []struct {
		name, plain, replacement, reason string
	}{
		{"stale integrity", bannerStyle, `<link rel="stylesheet" href="../_shared/banner.css" integrity="` + oldDigest + `">`, `attribute "integrity"`},
		{"titled stylesheet", bannerStyle, `<link rel="stylesheet" href="../_shared/banner.css" title="Other theme">`, `attribute "title"`},
		{"alternate stylesheet", bannerStyle, `<link rel="alternate stylesheet" href="../_shared/banner.css">`, `requires rel="stylesheet"`},
		{"parameterized stylesheet type", bannerStyle, `<link rel="stylesheet" href="../_shared/banner.css" type="text/css; charset=utf-8">`, `only allows type="text/css"`},
		{"stylesheet directory URL", bannerStyle, `<link rel="stylesheet" href="../_shared/banner.css/">`, `resource "../_shared/banner.css/" must resolve to a file`},
		{"duplicate link attribute", bannerStyle, `<link rel="stylesheet" href="../_shared/banner.css" REL="alternate stylesheet">`, `duplicate attribute "rel"`},
		{"extra stylesheet link", bannerStyle, bannerStyle + `<link rel="preload" href="../_shared/banner.css" as="style">`, `attribute "as"`},
		{"duplicate stylesheet", bannerStyle, bannerStyle + bannerStyle, `duplicate required _shared/banner.css stylesheet`},
		{"async script", bannerScript, `<script src="../_shared/banner.js" defer async></script>`, `attribute "async"`},
		{"missing defer", bannerScript, `<script src="../_shared/banner.js"></script>`, `requires the defer attribute`},
		{"script body", bannerScript, `<script src="../_shared/banner.js" defer>console.log("hidden")</script>`, `requires a closing script tag and an empty body`},
		{"duplicate script", bannerScript, bannerScript + bannerScript, `duplicate required _shared/banner.js script`},
		{"extra script preload", bannerScript, bannerScript + `<link rel="preload" href="../_shared/banner.js" as="script">`, `requires a <script> tag`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			const page = "3.26/index.html"
			source := sharedPostFixtures()
			source[page] = &fstest.MapFile{Data: []byte(strings.Replace(goodPost, tc.plain, tc.replacement, 1))}
			_, err := readPostTree(source)
			if err == nil {
				t.Fatal("expected a shared asset error")
			}
			for _, want := range []string{page, tc.reason, tc.plain} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("expected %q in error, got %v", want, err)
				}
			}
		})
	}
}

func TestPostResourcesUseThePublishedDirectory(t *testing.T) {
	source := sharedPostFixtures()
	source["3.26/icon.svg"] = &fstest.MapFile{Data: []byte("<svg/>")}
	source["3.26/index.html"] = &fstest.MapFile{Data: []byte(addToPost(`<img src="../post/icon.svg" alt="Demo">`))}
	if _, err := readPostTree(source); err == nil || !strings.Contains(err.Error(), `3.26/index.html: resource "../post/icon.svg" must exist`) {
		t.Fatalf("expected the path to the unpublished folder to fail, got %v", err)
	}
	source["3.26/index.html"].Data = []byte(addToPost(`<img src="../3.26/icon.svg" alt="Demo">`))
	if _, err := readPostTree(source); err != nil {
		t.Fatalf("expected a path to the published folder to pass, got %v", err)
	}
}

func TestPostRejectsPathsOmittedFromPages(t *testing.T) {
	source := sharedPostFixtures()
	source["3.26/index.html"] = &fstest.MapFile{Data: []byte(addToPost(`<img src=".art/icon.svg" alt="Demo">`))}
	source["3.26/.art/icon.svg"] = &fstest.MapFile{Data: []byte("<svg/>")}
	source["_shared/.asset.svg"] = &fstest.MapFile{Data: []byte("<svg/>")}
	_, err := readPostTree(source)
	if err == nil {
		t.Fatal("expected dot-prefixed paths to be rejected")
	}
	for _, name := range []string{"3.26/.art", "_shared/.asset.svg"} {
		if !strings.Contains(err.Error(), name+": dot-prefixed paths are omitted by the Pages upload") {
			t.Errorf("expected Pages upload error for %s, got %v", name, err)
		}
	}
}

func TestPostLeavesRuntimeScriptLoadsToAuthorReview(t *testing.T) {
	source := sharedPostFixtures()
	source["3.26/index.html"] = &fstest.MapFile{Data: []byte(addToPost(`
		<script>
			const image = new Image();
			image.src = "./runtime-only.webp";
			const title = "A note about import()";
			const markup = '<img src="inert.webp">';
		</script>
		<script src="local.js"></script>
	`))}
	source["3.26/local.js"] = &fstest.MapFile{Data: []byte(`import /* Module dependency */ ("./missing.js");`)}
	if _, err := readPostTree(source); err != nil {
		t.Fatalf("runtime script loads are outside static validation: %v", err)
	}
}

func TestPostValidationAggregatesTreeIssues(t *testing.T) {
	source := fstest.MapFS{
		"_shared/bad.css":         {Data: []byte(`@import "//outside.example/style.css";`)},
		"3.26/index.html":         {Data: []byte(goodPost)},
		"3.26/over-limit.webm":    {Data: make([]byte, maxPostBytes)},
		"3.26/unsupported.png":    {},
		"3.26/symlink.webp":       {Mode: os.ModeSymlink},
		"3.26/vector.svg":         {Data: []byte(`<svg><image href="https://outside.example/x.webp"/></svg>`)},
		"_templates/demo/missing": {},
	}
	_, err := readPostTree(source)
	if err == nil {
		t.Fatal("validation succeeded with invalid assets")
	}
	for _, want := range []string{"_shared/bad.css", "3.26: folder totals", "3.26/unsupported.png",
		"3.26/symlink.webp", "3.26/vector.svg", "_templates/demo: missing index.html"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("validation did not report %q: %v", want, err)
		}
	}
}

func TestValidPostWithLocalAssets(t *testing.T) {
	page := strings.ReplaceAll(addToPost(`
		<!-- <img src="https://outside.example/not-an-image.webp"> -->
		<picture><source srcset="thumb.webp"><img src="thumb.webp" alt="Demo"></picture>
		<video muted playsinline loop poster="thumb.webp"><source src="clip.webm"></video>
		<a href="https://outside.example/docs" target="_blank" rel="noopener">Docs</a>
	`), bannerStyle, `<LINK rel=stylesheet type="text/css" href='../_shared/banner.css'>`)
	source := fstest.MapFS{
		"3.26/index.html": {Data: []byte(page)},
		"3.26/thumb.webp": {},
		"3.26/clip.webm":  {},
		"_shared/banner.css": {Data: []byte(`
			/* Examples: @import"missing.css" and image-set("missing.webp"). */
			.stage::before { content: 'Say "image-set()" or @import and show url(missing.webp).'; }
			.stage::after { content: "An escaped quote \" and the word image-set()."; }
			.stage { background: url("dots.svg"); }
		`)},
		"_shared/banner.js": {},
		"_shared/dots.svg":  {},
	}
	tree, err := readPostTree(source)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.posts) != 1 || tree.posts[0].meta.title != "Three tools changed & one noticed." {
		t.Fatalf("unexpected posts: %+v", tree.posts)
	}
}

func TestWhatsNewSourceTree(t *testing.T) {
	tree, err := readPostTree(os.DirFS("../../../../docs/whats-new"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(tree.posts, func(post postSource) bool { return post.id == WelcomePostID }) {
		t.Fatal("docs/whats-new must contain the welcome post")
	}
}
