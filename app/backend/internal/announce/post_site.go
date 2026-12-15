package announce

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type postListing struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Teaser string `json:"teaser"`
	Thumb  bool   `json:"thumb"`
}

const welcomeLabel = "Welcome"

// Label is the human-facing name the archive shows in place of the feed ID,
// which clients key on and must stay unchanged.
func (p postListing) Label() string {
	if p.ID == WelcomePostID {
		return welcomeLabel
	}
	return p.ID
}

type postFeed struct {
	Schema      int           `json:"schema"`
	GeneratedAt time.Time     `json:"generated_at"`
	Posts       []postListing `json:"posts"`
}

//go:embed archive.html
var postArchiveSource string

var postArchive = template.Must(template.New("archive").Parse(postArchiveSource))

type archiveEntry struct {
	ID          string
	Label       string
	Title       string
	Teaser      string
	Folder      string
	IsTemplate  bool
	IsWelcome   bool
	IsUpcoming  bool
	TitleRunes  int
	TeaserRunes int
}

type archivePageData struct {
	Upcoming      bool
	Released      string
	Posts         []archiveEntry
	ReleaseCount  int
	TemplateCount int
}

// PostSiteOptions selects what a post-site build publishes.
type PostSiteOptions struct {
	// Released is the released version whose minor bounds a public build.
	Released string
	// Upcoming builds a preview with every release post and the templates.
	Upcoming bool
}

// WritePostSite builds a complete site before replacing the empty destination.
func WritePostSite(source fs.FS, destination string, options PostSiteOptions, generatedAt time.Time) error {
	released, hasReleased, err := releasedVersion(options)
	if err != nil {
		return err
	}
	tree, err := readPostTree(source)
	if err != nil {
		return err
	}
	info, err := os.Lstat(destination)
	if err == nil && !info.IsDir() {
		return fmt.Errorf("output path %s must be a directory", destination)
	}
	exists := err == nil
	if !exists && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	destination = filepath.Clean(destination)
	stage, err := os.MkdirTemp(filepath.Dir(destination), ".whats-new-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)

	if err := buildPostSite(tree, source, stage, options.Upcoming, released, hasReleased, generatedAt); err != nil {
		return err
	}
	if exists {
		// Remove only an empty directory. In particular, a production run
		// cannot reuse an output tree that still contains preview drafts.
		if err := os.Remove(destination); err != nil {
			return fmt.Errorf("output directory %s must be empty: %w", destination, err)
		}
	}
	return os.Rename(stage, destination)
}

// releasedVersion parses the version a public build publishes through. An
// upcoming preview has no bound, though an optional Released value may still
// be supplied to flag unreleased posts in the preview archive.
func releasedVersion(options PostSiteOptions) ([3]int, bool, error) {
	released := strings.TrimSpace(options.Released)
	if released == "" {
		if options.Upcoming {
			return [3]int{}, false, nil
		}
		return [3]int{}, false, errors.New("released version is required for a public build")
	}
	parts, ok := releaseParts(released)
	if !ok {
		return [3]int{}, false, fmt.Errorf("released version %q must be MAJOR.MINOR.PATCH", released)
	}
	return parts, true, nil
}

// live reports whether a post belongs in a public build for the released version.
func live(post postSource, released [3]int) bool {
	if post.id == WelcomePostID {
		return true
	}
	return post.minor != "" && minorAtOrBelow(post.minor, released)
}

func minorAtOrBelow(minor string, released [3]int) bool {
	parts, ok := releaseParts(minor + ".0")
	if !ok {
		return false
	}
	if parts[0] != released[0] {
		return parts[0] < released[0]
	}
	return parts[1] <= released[1]
}

func buildPostSite(tree postTree, source fs.FS, directory string, upcoming bool, released [3]int, hasReleased bool, generatedAt time.Time) error {
	if len(tree.shared) > 0 {
		if err := copyPostFolder(source, sharedDir, filepath.Join(directory, sharedDir)); err != nil {
			return err
		}
	}
	feed := postFeed{Schema: 1, GeneratedAt: generatedAt.UTC(), Posts: make([]postListing, 0)}
	page := archivePageData{
		Upcoming: upcoming,
		Posts:    make([]archiveEntry, 0),
	}
	if hasReleased {
		page.Released = fmt.Sprintf("v%d.%d.%d", released[0], released[1], released[2])
	}
	copyPost := func(post postSource, isTemplate bool) error {
		if err := copyPostFolder(source, post.folder, filepath.Join(directory, post.id)); err != nil {
			return err
		}
		_, hasThumb := post.files["thumb.webp"]
		listing := postListing{ID: post.id, Title: post.meta.title, Teaser: post.meta.teaser, Thumb: hasThumb}
		feed.Posts = append(feed.Posts, listing)
		entry := archiveEntry{
			ID:          listing.ID,
			Label:       listing.Label(),
			Title:       listing.Title,
			Teaser:      listing.Teaser,
			IsTemplate:  isTemplate,
			IsWelcome:   post.id == WelcomePostID,
			IsUpcoming:  upcoming && !isTemplate && hasReleased && post.minor != "" && !minorAtOrBelow(post.minor, released),
			TitleRunes:  utf8.RuneCountInString(listing.Title),
			TeaserRunes: utf8.RuneCountInString(listing.Teaser),
		}
		if isTemplate {
			entry.Folder = post.folder
			page.TemplateCount++
		} else {
			page.ReleaseCount++
		}
		page.Posts = append(page.Posts, entry)
		return nil
	}

	// The welcome post is the oldest entry in every build, after preview
	// templates too.
	var listed, welcome []postSource
	for _, post := range tree.posts {
		if !upcoming && !live(post, released) {
			continue
		}
		if post.id == WelcomePostID {
			welcome = append(welcome, post)
			continue
		}
		listed = append(listed, post)
	}
	slices.SortFunc(listed, comparePosts)
	for _, post := range listed {
		if err := copyPost(post, false); err != nil {
			return err
		}
	}
	if upcoming {
		for _, post := range tree.templates {
			if err := copyPost(post, true); err != nil {
				return err
			}
		}
	}
	for _, post := range welcome {
		if err := copyPost(post, false); err != nil {
			return err
		}
	}

	if err := writeFeed(directory, feed); err != nil {
		return err
	}
	archive, err := os.Create(filepath.Join(directory, postPage))
	if err != nil {
		return err
	}
	return errors.Join(postArchive.Execute(archive, page), archive.Close())
}

// comparePosts orders release posts newest first, with the bare ID before
// suffixed IDs within a minor.
func comparePosts(a, b postSource) int {
	left, _ := releaseParts(a.minor + ".0")
	right, _ := releaseParts(b.minor + ".0")
	if version := slices.Compare(right[:], left[:]); version != 0 {
		return version
	}
	bareA, bareB := a.minor == a.folder, b.minor == b.folder
	if bareA != bareB {
		if bareA {
			return -1
		}
		return 1
	}
	return cmp.Compare(a.folder, b.folder)
}

func copyPostFolder(source fs.FS, folder, destination string) error {
	dir, err := fs.Sub(source, path.Clean(folder))
	if err != nil {
		return err
	}
	return os.CopyFS(destination, dir)
}

func writeFeed(directory string, feed postFeed) error {
	jsonFile, err := os.Create(filepath.Join(directory, "index.json"))
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(jsonFile)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	return errors.Join(encoder.Encode(feed), jsonFile.Close())
}
