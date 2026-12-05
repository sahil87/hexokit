package agentcontext

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

type Record struct {
	Header
	Bytes int    `json:"bytes"`
	Path  string `json:"path"`
}

// List reports corrupt or unreadable notes individually and sorts the remaining
// records by descending save time, breaking ties by descending id.
func List(dir, name string, report func(string, error)) ([]Record, error) {
	if name != "" {
		if err := ValidateName(name); err != nil {
			return nil, err
		}
	}
	rows := []Record{}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return rows, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list contexts: %w", err)
	}
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), ".md")
		if !ok || !ValidID(id) || !entry.Type().IsRegular() {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		row, err := inspectNote(path, id)
		if err != nil {
			if report != nil {
				report(path, err)
			}
			continue
		}
		if name == "" || row.Name == name {
			rows = append(rows, row)
		}
	}
	slices.SortFunc(rows, func(a, b Record) int {
		if byTime := strings.Compare(b.SavedAt, a.SavedAt); byTime != 0 {
			return byTime
		}
		return strings.Compare(b.ID, a.ID)
	})
	return rows, nil
}

type Document struct {
	Data    []byte
	ID      string
	Matches int
}

func Load(dir, selector string, report func(string, error)) (Document, error) {
	if err := ValidateSelector(selector); err != nil {
		return Document{}, err
	}
	id, matches := selector, 1
	if !ValidID(selector) {
		rows, err := List(dir, selector, report)
		if err != nil {
			return Document{}, err
		}
		if len(rows) == 0 {
			return Document{}, fmt.Errorf("no context named %q. Run rk context list", selector)
		}
		id, matches = rows[0].ID, len(rows)
	}
	data, err := loadNote(filepath.Join(dir, id+".md"), id)
	if errors.Is(err, fs.ErrNotExist) {
		return Document{}, fmt.Errorf("no context with id %s. Run rk context list", id)
	}
	if err != nil {
		return Document{}, fmt.Errorf("load context %s: %w", id, err)
	}
	return Document{Data: data, ID: id, Matches: matches}, nil
}

func inspectNote(path, id string) (Record, error) {
	file, size, err := openNote(path)
	if err != nil {
		return Record{}, err
	}
	defer file.Close()
	return describeNote(file, size, path, id)
}

func loadNote(path, id string) ([]byte, error) {
	file, _, err := openNote(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxNoteSize+1))
	if err != nil {
		return nil, err
	}
	if _, err := describeNote(bytes.NewReader(data), int64(len(data)), path, id); err != nil {
		return nil, err
	}
	return data, nil
}

// A valid filename may still be a symlink or a FIFO. Opening without following
// links or waiting for a writer keeps lookups inside the note store and bounded.
func openNote(path string) (*os.File, int64, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, 0, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, 0, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxNoteSize {
		file.Close()
		return nil, 0, fmt.Errorf("expected a regular context file of at most %d bytes", maxNoteSize)
	}
	return file, info.Size(), nil
}

func describeNote(r io.Reader, size int64, path, id string) (Record, error) {
	header, headerBytes, err := parseHeader(r, id)
	if err != nil {
		return Record{}, err
	}
	bodyBytes := size - int64(headerBytes)
	if bodyBytes <= 0 || bodyBytes > BodyLimit+1 {
		return Record{}, fmt.Errorf("invalid stored context body size: %d bytes", bodyBytes)
	}
	return Record{Header: header, Path: path, Bytes: int(bodyBytes)}, nil
}
