package announce

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

const (
	maxPostBytes = 1_000_000
	postPage     = "index.html"
	sharedDir    = "_shared"
	templateDir  = "_templates"
	// Templates use the same relative paths as the release folders they seed.
	postMount = "post"
)

type PostStatus string

const (
	PostDraft     PostStatus = "draft"
	PostPublished PostStatus = "published"
)

func ParsePostStatus(value string) (PostStatus, error) {
	switch value {
	case string(PostDraft):
		return PostDraft, nil
	case string(PostPublished):
		return PostPublished, nil
	default:
		return "", fmt.Errorf("hexokit:status must be draft or published, got %q", value)
	}
}

type postMetadata struct {
	title  string
	teaser string
	status PostStatus
}

type postSource struct {
	folder string
	minor  string
	meta   postMetadata
	files  map[string]struct{}
}

type postTree struct {
	posts     []postSource
	templates []postSource
	shared    map[string]struct{}
}

func readPostTree(source fs.FS) (postTree, error) {
	entries, err := fs.ReadDir(source, ".")
	if err != nil {
		return postTree{}, err
	}
	var tree postTree
	var problems []error
	var hasTemplates bool
	for _, entry := range entries {
		switch entry.Name() {
		case sharedDir:
			if !entry.IsDir() {
				problems = append(problems, fmt.Errorf("%s: expected a directory", sharedDir))
				continue
			}
			shared, _, err := postFiles(source, sharedDir)
			tree.shared = shared
			problems = append(problems, err, checkFiles(source, sharedDir, sharedDir, shared, shared))
		case templateDir:
			hasTemplates = entry.IsDir()
			if !hasTemplates {
				problems = append(problems, fmt.Errorf("%s: expected a directory", templateDir))
			}
		}
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, "_") {
			continue
		}
		minor, valid := ParsePostID(name)
		if !entry.IsDir() || !valid {
			problems = append(problems, fmt.Errorf("%s: expected a post directory named with a valid post id", name))
			continue
		}
		post, err := readPost(source, name, minor, tree.shared)
		tree.posts = append(tree.posts, post)
		problems = append(problems, err)
	}

	if !hasTemplates {
		return tree, errors.Join(problems...)
	}
	templates, err := fs.ReadDir(source, templateDir)
	if err != nil {
		problems = append(problems, err)
	}
	for _, entry := range templates {
		folder := path.Join(templateDir, entry.Name())
		if !entry.IsDir() {
			problems = append(problems, fmt.Errorf("%s: expected a template directory", folder))
			continue
		}
		post, err := readPost(source, folder, "", tree.shared)
		tree.templates = append(tree.templates, post)
		problems = append(problems, err)
		if post.meta.status == PostPublished {
			problems = append(problems, fmt.Errorf("%s: templates must keep hexokit:status draft", folder))
		}
	}
	return tree, errors.Join(problems...)
}

func readPost(source fs.FS, folder, minor string, shared map[string]struct{}) (postSource, error) {
	files, size, err := postFiles(source, folder)
	post := postSource{folder: folder, minor: minor, files: files}
	problems := []error{err}
	if size > maxPostBytes {
		problems = append(problems, fmt.Errorf("%s: folder totals %d bytes, over the %d-byte limit", folder, size, maxPostBytes))
	}
	if _, exists := files[postPage]; !exists {
		problems = append(problems, fmt.Errorf("%s: missing %s", folder, postPage))
	} else if data, err := fs.ReadFile(source, path.Join(folder, postPage)); err == nil {
		meta, err := readPostMetadata(string(data))
		post.meta = meta
		if err != nil {
			problems = append(problems, fmt.Errorf("%s/%s: %w", folder, postPage, err))
		}
	} else {
		problems = append(problems, err)
	}
	return post, errors.Join(append(problems, checkFiles(source, folder, postMount, files, shared))...)
}

func postFiles(source fs.FS, folder string) (map[string]struct{}, int64, error) {
	files := make(map[string]struct{})
	var total int64
	var problems []error
	err := fs.WalkDir(source, folder, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			problems = append(problems, err)
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			problems = append(problems, err)
			return nil
		}
		if !info.Mode().IsRegular() {
			problems = append(problems, fmt.Errorf("%s: only regular files are allowed", name))
			return nil
		}
		total += info.Size()
		switch path.Ext(name) {
		case ".html", ".css", ".js", ".mjs", ".webp", ".svg", ".webm", ".woff", ".woff2":
			files[strings.TrimPrefix(name, folder+"/")] = struct{}{}
		default:
			problems = append(problems, fmt.Errorf("%s: unsupported file type (use WebP or SVG images and WebM video)", name))
		}
		return nil
	})
	return files, total, errors.Join(append(problems, err)...)
}

// PublishedPost checks the exact release minor with the same metadata parser
// used by the generator.
func PublishedPost(source fs.FS, id string) error {
	if minor, ok := ParsePostID(id); !ok || minor != id {
		return fmt.Errorf("%q is not a release minor", id)
	}
	data, err := fs.ReadFile(source, path.Join(id, postPage))
	if err != nil {
		return err
	}
	meta, err := readPostMetadata(string(data))
	if err != nil {
		return err
	}
	if meta.status != PostPublished {
		return fmt.Errorf("%s is a draft", id)
	}
	return nil
}
