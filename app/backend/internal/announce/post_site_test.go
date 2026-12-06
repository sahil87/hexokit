package announce

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

var fixtureTime = time.Date(2026, time.December, 20, 10, 0, 0, 0, time.UTC)

func fixturePosts() fstest.MapFS {
	draft := strings.ReplaceAll(goodPost, "published", "draft")
	suffix := strings.ReplaceAll(goodPost, "Three tools changed &amp; one noticed.", "A follow-up for the toolkit")
	welcome := strings.ReplaceAll(goodPost, "Three tools changed &amp; one noticed.", "Welcome. Here is where everything is.")
	posts := fstest.MapFS{
		"10.1/index.html":           {Data: []byte(goodPost)},
		"3.26-b/index.html":         {Data: []byte(suffix)},
		"3.26/index.html":           {Data: []byte(goodPost)},
		"3.26/thumb.webp":           {Data: []byte("thumbnail")},
		"3.9/index.html":            {Data: []byte(goodPost)},
		"welcome/index.html":        {Data: []byte(welcome)},
		"3.100/index.html":          {Data: []byte(draft)},
		"_templates/map/index.html": {Data: []byte(draft)},
		"_templates/_support/index.html": {
			Data: []byte(strings.ReplaceAll(draft, "Three tools changed &amp; one noticed.", "Private template support")),
		},
		"_internal/ignore/index.html": {Data: []byte("ignored")},
	}
	for name, file := range sharedPostFixtures() {
		posts[name] = file
	}
	return posts
}

func TestPostSiteGolden(t *testing.T) {
	output := filepath.Join(t.TempDir(), "_site")
	if err := WritePostSite(fixturePosts(), output, false, fixtureTime); err != nil {
		t.Fatal(err)
	}
	golden := siteFile(t, "testdata", "posts.golden.json")
	if feed := siteFile(t, output, "index.json"); feed != golden {
		t.Errorf("generated feed differs from posts.golden.json:\n%s", feed)
	}
	archive := siteFile(t, output, "index.html")
	if !strings.Contains(archive, `href="3.26-b/"`) || !strings.Contains(archive, "changed &amp; one") {
		t.Errorf("unexpected archive: %s", archive)
	}
	welcome := strings.Index(archive, `<small>Welcome</small>`)
	if welcome < 0 || !strings.Contains(archive, `href="welcome/"`) || strings.Contains(archive, `<small>welcome</small>`) ||
		strings.LastIndex(archive, "<small>") != welcome {
		t.Errorf("archive must list the welcome post last, labelled Welcome: %s", archive)
	}
	if !strings.Contains(archive, `<small>3.26-b</small>`) {
		t.Errorf("release entries must keep their ID label: %s", archive)
	}
	for _, name := range []string{"3.100", "_templates", "_internal"} {
		if _, err := os.Stat(filepath.Join(output, name)); !os.IsNotExist(err) {
			t.Errorf("%s should not be published: %v", name, err)
		}
	}
	if got := siteFile(t, output, "3.26/thumb.webp"); got != "thumbnail" {
		t.Errorf("thumbnail copy = %q", got)
	}
	if got := siteFile(t, output, "_shared/banner.css"); !strings.Contains(got, "CanvasText") {
		t.Errorf("shared stylesheet = %q", got)
	}
}

func TestPostSitePreview(t *testing.T) {
	output := t.TempDir()
	source := fixturePosts()
	source["0.0-template1/index.html"] = &fstest.MapFile{Data: []byte(goodPost)}
	template := source["_templates/map/index.html"]
	template.Data = []byte(strings.Replace(string(template.Data), "</body>",
		`<img src="../0.0-template2/icon.svg" alt="Demo"></body>`, 1))
	source["_templates/map/icon.svg"] = &fstest.MapFile{Data: []byte("<svg/>")}
	if err := WritePostSite(source, output, true, fixtureTime); err != nil {
		t.Fatal(err)
	}
	feed := siteFile(t, output, "index.json")
	archive := siteFile(t, output, "index.html")
	var parsed postFeed
	if err := json.Unmarshal([]byte(feed), &parsed); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, post := range parsed.Posts {
		ids = append(ids, post.ID)
	}
	wantIDs := []string{"10.1", "3.100", "3.26", "3.26-b", "3.9", "0.0-template1", "0.0-template2", WelcomePostID}
	if !slices.Equal(ids, wantIDs) {
		t.Errorf("preview feed order = %v, want %v", ids, wantIDs)
	}
	if welcome := strings.Index(archive, `<small>Welcome</small>`); welcome < 0 || strings.LastIndex(archive, "<small>") != welcome {
		t.Errorf("preview archive must list the welcome post last: %s", archive)
	}
	if strings.Contains(feed, "Private template support") || strings.Contains(archive, "Private template support") {
		t.Error("preview listed a reserved template directory")
	}
	if _, err := os.Stat(filepath.Join(output, "0.0-template3")); !os.IsNotExist(err) {
		t.Errorf("preview copied a reserved template directory: %v", err)
	}
	for _, id := range []string{"3.100", "0.0-template1", "0.0-template2"} {
		if _, ok := ParsePostID(id); !ok || !strings.Contains(feed, `"id": "`+id+`"`) {
			t.Errorf("preview feed missing valid ID %s: %s", id, feed)
		}
		if page := siteFile(t, output, id+"/index.html"); !strings.Contains(page, "hexokit:status") {
			t.Errorf("missing preview page for %s", id)
		}
	}
	if err := WritePostSite(source, output, false, fixtureTime); err == nil {
		t.Error("expected a nonempty destination to be rejected")
	}
}

func TestPostSiteEmpty(t *testing.T) {
	output := filepath.Join(t.TempDir(), "_site")
	source := sharedPostFixtures()
	source["_templates/map/index.html"] = fixturePosts()["_templates/map/index.html"]
	if err := WritePostSite(source, output, false, fixtureTime); err != nil {
		t.Fatal(err)
	}
	if feed := siteFile(t, output, "index.json"); !strings.Contains(feed, `"posts": []`) {
		t.Errorf("expected an empty posts array: %s", feed)
	}
	if archive := siteFile(t, output, "index.html"); !strings.Contains(archive, "No posts have been published yet.") {
		t.Errorf("archive omitted its empty state: %s", archive)
	}
}

func siteFile(t *testing.T, directory, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(directory, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
