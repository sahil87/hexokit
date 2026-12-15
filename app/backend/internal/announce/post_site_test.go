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
	suffix := strings.ReplaceAll(goodPost, "Three tools changed &amp; one noticed.", "A follow-up for the toolkit")
	welcome := strings.ReplaceAll(goodPost, "Three tools changed &amp; one noticed.", "Welcome. Here is where everything is.")
	posts := fstest.MapFS{
		"10.1/index.html":           {Data: []byte(goodPost)},
		"3.26-b/index.html":         {Data: []byte(suffix)},
		"3.26/index.html":           {Data: []byte(goodPost)},
		"3.26/thumb.webp":           {Data: []byte("thumbnail")},
		"3.9/index.html":            {Data: []byte(goodPost)},
		"welcome/index.html":        {Data: []byte(welcome)},
		"12.0/index.html":           {Data: []byte(goodPost)},
		"_templates/map/index.html": {Data: []byte(goodPost)},
		"_templates/_support/index.html": {
			Data: []byte(strings.ReplaceAll(goodPost, "Three tools changed &amp; one noticed.", "Private template support")),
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
	if err := WritePostSite(fixturePosts(), output, PostSiteOptions{Released: "10.1.0"}, fixtureTime); err != nil {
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
	if strings.Contains(archive, `class="preview-bar`) || strings.Contains(archive, `data-upcoming="true"`) {
		t.Errorf("public archive must omit preview-only controls: %s", archive)
	}
	if !strings.Contains(archive, `through v10.1.0`) {
		t.Errorf("public archive must display the released version chip: %s", archive)
	}
	for _, name := range []string{"12.0", "_templates", "_internal"} {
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

func TestPostSiteLiveness(t *testing.T) {
	tests := []struct {
		name     string
		released string
		want     []string
	}{
		{"below every release post", "3.8.0", []string{WelcomePostID}},
		{"at the oldest fixture minor", "3.9.0", []string{"3.9", WelcomePostID}},
		{"below a minor", "3.25.0", []string{"3.9", WelcomePostID}},
		{"at a minor", "3.26.0", []string{"3.26", "3.26-b", "3.9", WelcomePostID}},
		{"patch above a minor", "3.26.4", []string{"3.26", "3.26-b", "3.9", WelcomePostID}},
		{"prefixed v", "v3.29.0", []string{"3.26", "3.26-b", "3.9", WelcomePostID}},
		{"at the newest live fixture minor", "10.1.0", []string{"10.1", "3.26", "3.26-b", "3.9", WelcomePostID}},
		{"above every release post", "12.0.0", []string{"12.0", "10.1", "3.26", "3.26-b", "3.9", WelcomePostID}},
	}
	all := []string{"10.1", "12.0", "3.26", "3.26-b", "3.9"}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			output := filepath.Join(t.TempDir(), "_site")
			if err := WritePostSite(fixturePosts(), output, PostSiteOptions{Released: tc.released}, fixtureTime); err != nil {
				t.Fatal(err)
			}
			if got := feedIDs(t, output); !slices.Equal(got, tc.want) {
				t.Errorf("feed IDs = %v, want %v", got, tc.want)
			}
			for _, id := range all {
				_, err := os.Stat(filepath.Join(output, id))
				if present := err == nil; present != slices.Contains(tc.want, id) {
					t.Errorf("post %s present = %v, want %v", id, present, !present)
				}
			}
			if _, err := os.Stat(filepath.Join(output, "0.0-template1")); !os.IsNotExist(err) {
				t.Errorf("public build copied a template: %v", err)
			}
		})
	}
}

func TestPostSiteRequiresReleasedVersion(t *testing.T) {
	for _, released := range []string{"", "latest", "3.29"} {
		t.Run("released="+released, func(t *testing.T) {
			output := filepath.Join(t.TempDir(), "_site")
			err := WritePostSite(fixturePosts(), output, PostSiteOptions{Released: released}, fixtureTime)
			if err == nil || !strings.Contains(err.Error(), "released version") {
				t.Fatalf("error = %v, want a released-version error", err)
			}
			if _, err := os.Stat(output); !os.IsNotExist(err) {
				t.Errorf("output was created for an invalid release: %v", err)
			}
		})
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
	if err := WritePostSite(source, output, PostSiteOptions{Upcoming: true}, fixtureTime); err != nil {
		t.Fatal(err)
	}
	feed := siteFile(t, output, "index.json")
	archive := siteFile(t, output, "index.html")
	wantIDs := []string{"12.0", "10.1", "3.26", "3.26-b", "3.9", "0.0-template1", "0.0-template2", WelcomePostID}
	if ids := feedIDs(t, output); !slices.Equal(ids, wantIDs) {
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
	for _, id := range []string{"12.0", "0.0-template1", "0.0-template2"} {
		if _, ok := ParsePostID(id); !ok || !strings.Contains(feed, `"id": "`+id+`"`) {
			t.Errorf("preview feed missing valid ID %s: %s", id, feed)
		}
		if page := siteFile(t, output, id+"/index.html"); !strings.Contains(page, "Release notes") {
			t.Errorf("missing preview page for %s", id)
		}
	}
	if err := WritePostSite(source, output, PostSiteOptions{Released: "10.1.0"}, fixtureTime); err == nil {
		t.Error("expected a nonempty destination to be rejected")
	}

	// Passing Released alongside Upcoming flags posts newer than Released as upcoming
	// while keeping the preview toolbar and template source folder labels.
	tagged := filepath.Join(t.TempDir(), "_site")
	if err := WritePostSite(source, tagged, PostSiteOptions{Released: "10.1.0", Upcoming: true}, fixtureTime); err != nil {
		t.Fatal(err)
	}
	taggedArchive := siteFile(t, tagged, "index.html")
	for _, want := range []string{
		`data-upcoming="true"`,
		`class="preview-bar`,
		`_templates/map`,
		`id="post-12.0"`,
		`<span class="chip warn">upcoming</span>`,
	} {
		if !strings.Contains(taggedArchive, want) {
			t.Errorf("preview archive missing %q", want)
		}
	}
}

func TestPostSiteEmpty(t *testing.T) {
	output := filepath.Join(t.TempDir(), "_site")
	source := sharedPostFixtures()
	source["_templates/map/index.html"] = fixturePosts()["_templates/map/index.html"]
	if err := WritePostSite(source, output, PostSiteOptions{Released: "3.29.0"}, fixtureTime); err != nil {
		t.Fatal(err)
	}
	if feed := siteFile(t, output, "index.json"); !strings.Contains(feed, `"posts": []`) {
		t.Errorf("expected an empty posts array: %s", feed)
	}
	if archive := siteFile(t, output, "index.html"); !strings.Contains(archive, "No posts have been published yet.") {
		t.Errorf("archive omitted its empty state: %s", archive)
	}
}

func TestPostExists(t *testing.T) {
	source := fixturePosts()
	for _, tc := range []struct {
		id      string
		present bool
	}{
		{"3.26", true},
		{"3.30", false},
	} {
		present, err := PostExists(source, tc.id)
		if err != nil || present != tc.present {
			t.Errorf("PostExists(%q) = %v, %v; want %v", tc.id, present, err, tc.present)
		}
	}
	for _, id := range []string{"3.26-b", "welcome", "3.26.1"} {
		if _, err := PostExists(source, id); err == nil || !strings.Contains(err.Error(), "not a release minor") {
			t.Errorf("PostExists(%q) error = %v, want a non-minor error", id, err)
		}
	}
}

func feedIDs(t *testing.T, output string) []string {
	t.Helper()
	var parsed postFeed
	if err := json.Unmarshal([]byte(siteFile(t, output, "index.json")), &parsed); err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(parsed.Posts))
	for _, post := range parsed.Posts {
		ids = append(ids, post.ID)
	}
	return ids
}

func siteFile(t *testing.T, directory, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(directory, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
