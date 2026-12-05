package announce

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"time"
)

type postListing struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Teaser string `json:"teaser"`
	Thumb  bool   `json:"thumb"`
}

type postFeed struct {
	Schema      int           `json:"schema"`
	GeneratedAt time.Time     `json:"generated_at"`
	Posts       []postListing `json:"posts"`
}

var postArchive = template.Must(template.New("archive").Parse(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>What's new in HexoKit</title>
  <style>
    :root { color-scheme: light dark; }
    body { margin: 0; background: Canvas; color: CanvasText; font: 16px/1.5 system-ui, sans-serif; }
    main { max-width: 44rem; margin: 3rem auto; padding-inline: 1.25rem; }
    ul { list-style: none; padding: 0; }
    li { border-block-start: 1px solid color-mix(in srgb, CanvasText 25%, Canvas); padding-block: 1rem; }
    li p { margin: .25rem 0 0; }
    h2 { font-size: 1.125rem; margin: 0; }
    small { font-family: ui-monospace, monospace; }
  </style>
</head>
<body>
  <main>
    <h1>What's new in HexoKit</h1>
    {{if .}}<ul>
      {{range .}}<li>
        <small>{{.ID}}</small>
        <h2><a href="{{.ID}}/">{{.Title}}</a></h2>
        <p>{{.Teaser}}</p>
      </li>{{end}}
    </ul>{{else}}<p>No posts have been published yet.</p>{{end}}
  </main>
</body>
</html>
`))

// WritePostSite builds a complete site before replacing the empty destination.
func WritePostSite(source fs.FS, destination string, includeDrafts bool, generatedAt time.Time) error {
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

	if err := buildPostSite(tree, source, stage, includeDrafts, generatedAt); err != nil {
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

func buildPostSite(tree postTree, source fs.FS, directory string, includeDrafts bool, generatedAt time.Time) error {
	if len(tree.shared) > 0 {
		if err := copyPostFolder(source, sharedDir, filepath.Join(directory, sharedDir)); err != nil {
			return err
		}
	}
	feed := postFeed{Schema: 1, GeneratedAt: generatedAt.UTC(), Posts: make([]postListing, 0)}
	copyPost := func(post postSource, id string) error {
		if err := copyPostFolder(source, post.folder, filepath.Join(directory, id)); err != nil {
			return err
		}
		_, hasThumb := post.files["thumb.webp"]
		feed.Posts = append(feed.Posts, postListing{ID: id, Title: post.meta.title, Teaser: post.meta.teaser, Thumb: hasThumb})
		return nil
	}

	slices.SortFunc(tree.posts, comparePosts)
	reserved := make(map[string]bool)
	for _, post := range tree.posts {
		reserved[post.folder] = true
		if includeDrafts || post.meta.status == PostPublished {
			if err := copyPost(post, post.folder); err != nil {
				return err
			}
		}
	}
	if includeDrafts {
		next := 1
		for _, post := range tree.templates {
			id := fmt.Sprintf("0.0-template%d", next)
			for reserved[id] {
				next++
				id = fmt.Sprintf("0.0-template%d", next)
			}
			next++
			if err := copyPost(post, id); err != nil {
				return err
			}
		}
	}

	if err := writeFeed(directory, feed); err != nil {
		return err
	}
	archive, err := os.Create(filepath.Join(directory, postPage))
	if err != nil {
		return err
	}
	return errors.Join(postArchive.Execute(archive, feed.Posts), archive.Close())
}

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
