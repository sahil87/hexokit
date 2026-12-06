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
	id     string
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
	reserved := make(map[string]bool)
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
		minor, release := ParsePostID(name)
		if !entry.IsDir() || (!release && name != WelcomePostID) {
			problems = append(problems, fmt.Errorf("%s: expected a post directory named with a valid post id", name))
			continue
		}
		post, err := readPost(source, name, name, minor, tree.shared)
		tree.posts = append(tree.posts, post)
		reserved[name] = true
		problems = append(problems, err)
	}

	if !hasTemplates {
		return tree, errors.Join(problems...)
	}
	templates, err := fs.ReadDir(source, templateDir)
	if err != nil {
		problems = append(problems, err)
	}
	next := 1
	for _, entry := range templates {
		name := entry.Name()
		if strings.HasPrefix(name, "_") {
			continue
		}
		folder := path.Join(templateDir, name)
		if strings.HasPrefix(name, ".") {
			problems = append(problems, fmt.Errorf("%s: dot-prefixed template folders are not allowed", folder))
			continue
		}
		if !entry.IsDir() {
			problems = append(problems, fmt.Errorf("%s: expected a template directory", folder))
			continue
		}
		// Allocate before checking references so preview and the validator
		// agree on the directory from which the browser loads the page.
		id := fmt.Sprintf("0.0-template%d", next)
		for reserved[id] {
			next++
			id = fmt.Sprintf("0.0-template%d", next)
		}
		next++
		post, err := readPost(source, folder, id, "", tree.shared)
		tree.templates = append(tree.templates, post)
		problems = append(problems, err)
		if post.meta.status == PostPublished {
			problems = append(problems, fmt.Errorf("%s: templates must keep hexokit:status draft", folder))
		}
	}
	return tree, errors.Join(problems...)
}

func readPost(source fs.FS, folder, id, minor string, shared map[string]struct{}) (postSource, error) {
	files, size, err := postFiles(source, folder)
	post := postSource{folder: folder, id: id, minor: minor, files: files}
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
	return post, errors.Join(append(problems, checkFiles(source, folder, id, files, shared))...)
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
		if strings.HasPrefix(entry.Name(), ".") {
			problems = append(problems, fmt.Errorf("%s: dot-prefixed paths are omitted by the Pages upload", name))
			if entry.IsDir() {
				return fs.SkipDir
			}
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
		case ".html", ".css", ".js", ".webp", ".svg", ".webm", ".woff", ".woff2":
			files[strings.TrimPrefix(name, folder+"/")] = struct{}{}
		case ".mjs":
			problems = append(problems, fmt.Errorf("%s: module scripts are not supported in posts", name))
		default:
			problems = append(problems, fmt.Errorf("%s: unsupported file type (use WebP or SVG images and WebM video)", name))
		}
		return nil
	})
	return files, total, errors.Join(append(problems, err)...)
}

// PublishedPost checks the exact release minor with the same metadata parser
// used by the generator.
func PublishedPost(source fs.FS, id string) (bool, error) {
	if minor, ok := ParsePostID(id); !ok || minor != id {
		return false, fmt.Errorf("%q is not a release minor", id)
	}
	data, err := fs.ReadFile(source, path.Join(id, postPage))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	meta, err := readPostMetadata(string(data))
	if err != nil {
		return false, err
	}
	return meta.status == PostPublished, nil
}
