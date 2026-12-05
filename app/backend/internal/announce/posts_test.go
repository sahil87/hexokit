package announce

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

const goodPost = `<!doctype html>
<html><head>
<title>Three tools changed &amp; one noticed.</title>
<meta name="description" content="The toolkit's monthly update.">
<meta name="hexokit:status" content="published">
<meta name="robots" content="noindex">
</head><body>Release notes</body></html>`

func TestPostValidation(t *testing.T) {
	tests := []struct {
		name, path, page, want string
	}{
		{"bad id", "3.26.1/index.html", goodPost, "valid post id"},
		{"missing index", "3.26/notes.html", goodPost, "missing index.html"},
		{"missing title", "3.26/index.html", strings.ReplaceAll(goodPost, "<title>Three tools changed &amp; one noticed.</title>", ""), "missing title"},
		{"long title", "3.26/index.html", strings.ReplaceAll(goodPost, "Three tools changed &amp; one noticed.", strings.Repeat("界", 81)), "invalid title length"},
		{"duplicate title", "3.26/index.html", strings.ReplaceAll(goodPost, "</title>", "</title><title>Other</title>"), "duplicate title"},
		{"missing description", "3.26/index.html", strings.ReplaceAll(goodPost, "description", "unknown"), "missing description"},
		{"long description", "3.26/index.html", strings.ReplaceAll(goodPost, "The toolkit's monthly update.", strings.Repeat("💡", 161)), "invalid description length"},
		{"missing status", "3.26/index.html", strings.ReplaceAll(goodPost, "hexokit:status", "unknown"), "missing hexokit:status"},
		{"unknown status", "3.26/index.html", strings.ReplaceAll(goodPost, "published", "ready"), "must be draft or published"},
		{"missing robots", "3.26/index.html", strings.ReplaceAll(goodPost, "robots", "unknown"), "missing robots"},
		{"wrong robots", "3.26/index.html", strings.ReplaceAll(goodPost, "noindex", "index"), "robots must be noindex"},
		{"absolute script", "3.26/index.html", addToPost(`<script src="https://outside.example/code.js"></script>`), "local relative URL"},
		{"protocol-relative image", "3.26/index.html", addToPost(`<img alt="Demo" src="//outside.example/img.webp">`), "local relative URL"},
		{"root-relative path", "3.26/index.html", addToPost(`<script src="/_shared/code.js"></script>`), "local relative URL"},
		{"entity URL", "3.26/index.html", addToPost(`<iframe src="&#x68;ttps://outside.example"></iframe>`), "local relative URL"},
		{"srcset", "3.26/index.html", addToPost(`<img alt="Graphic" srcset="image.webp 1x, //outside.example/img.webp 2x">`), "local relative URL"},
		{"CSS URL", "3.26/index.html", addToPost(`<div style="background: url('//outside.example/texture.webp')"></div>`), "local relative URL"},
		{"CSS import", "3.26/index.html", addToPost(`<style>@import "https://outside.example/styles.css";</style>`), "local relative URL"},
		{"outside path", "3.26/index.html", addToPost(`<img alt="Graphic" src="../3.25/image.webp">`), "must exist in this folder or _shared"},
		{"missing alt", "3.26/index.html", addToPost(`<img src="image.webp">`), "requires alt text"},
		{"wrong image type", "3.26/index.html", addToPost(`<img alt="Demo" src="clip.webm">`), "must use .webp or .svg"},
		{"wrong video behavior", "3.26/index.html", addToPost(`<video src="clip.webm" autoplay></video>`), "requires muted, playsinline, loop and a poster"},
		{"outside anchor", "3.26/index.html", addToPost(`<a href="https://outside.example">Example</a>`), "requires target=_blank and rel=noopener"},
		{"published template", "_templates/demo/index.html", goodPost, "templates must keep hexokit:status draft"},
		{"invalid draft", "3.26/index.html", strings.ReplaceAll(addToPost(`<img src="//outside.example/img.webp" alt="Demo">`), "published", "draft"), "local relative URL"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			folder := filepath.ToSlash(filepath.Dir(tc.path))
			source := fstest.MapFS{
				tc.path:               {Data: []byte(tc.page)},
				folder + "/clip.webm": {Data: []byte("video")},
			}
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
	`), "</head>", `<LINK rel=stylesheet href='../_shared/banner.css'></head>`)
	source := fstest.MapFS{
		"3.26/index.html":    {Data: []byte(page)},
		"3.26/thumb.webp":    {},
		"3.26/clip.webm":     {},
		"_shared/banner.css": {Data: []byte(`.stage { background: url("dots.svg"); }`)},
		"_shared/dots.svg":   {},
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
	_, err := readPostTree(os.DirFS("../../../../docs/whats-new"))
	if err != nil {
		t.Fatal(err)
	}
}
