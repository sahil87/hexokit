// Package agentcontext stores private, immutable agent handoff notes.
package agentcontext

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"time"
	"unicode/utf8"

	"hexokit/internal/fsatomic"
	"hexokit/internal/validate"
)

const (
	BodyLimit     = 64 * 1024
	dirMode       = 0o700
	fileMode      = 0o600
	idDateLayout  = "060102"
	idRadix       = 36
	idSuffixSpace = idRadix * idRadix * idRadix * idRadix
	idAttempts    = 64
)

var idPattern = regexp.MustCompile(`^[0-9]{6}-[a-z0-9]{4}$`)

func ValidID(id string) bool {
	return idPattern.MatchString(id)
}

// InputError means the user can fix the invocation and try again.
type InputError string

func (e InputError) Error() string { return string(e) }

func ValidateName(name string) error {
	if msg := validate.ValidateIdentifier(name, "context name"); msg != "" {
		return InputError(msg)
	}
	if ValidID(name) {
		return InputError("context name looks like a generated id (YYMMDD-xxxx). Choose a descriptive name")
	}
	return nil
}

func ValidateSelector(selector string) error {
	if ValidID(selector) {
		return nil
	}
	return ValidateName(selector)
}

func ValidateBody(body []byte) error {
	if len(body) > BodyLimit {
		return InputError(fmt.Sprintf("context body exceeds the %d-byte limit (read %d bytes). Shorten it to a summary", BodyLimit, len(body)))
	}
	if !utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0 {
		return InputError("context body must be UTF-8 text without NUL bytes. Pipe a Markdown summary")
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return InputError("context body is blank. Pipe a Markdown summary or use xk context save < note.md")
	}
	return nil
}

// ReadBody consumes at most BodyLimit plus one byte to detect oversize input.
func ReadBody(in io.Reader) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(in, BodyLimit+1))
	if err != nil {
		return nil, fmt.Errorf("read context body from stdin: %w", err)
	}
	return body, ValidateBody(body)
}

type Receipt struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Path  string `json:"path"`
	Bytes int    `json:"bytes"`
}

func Save(dir, name string, body []byte, facts Facts) (Receipt, error) {
	return save(dir, name, body, facts, time.Now(), newID)
}

func save(dir, name string, body []byte, facts Facts, now time.Time, generateID func(time.Time) (string, error)) (Receipt, error) {
	if name != "" {
		if err := ValidateName(name); err != nil {
			return Receipt{}, err
		}
	}
	if err := ValidateBody(body); err != nil {
		return Receipt{}, err
	}
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return Receipt{}, fmt.Errorf("create contexts directory: %w", err)
	}
	header := Header{SchemaVersion: schemaVersion, Name: name, SavedAt: now.UTC().Format(time.RFC3339), Facts: facts}
	for range idAttempts {
		id, err := generateID(now)
		if err != nil {
			return Receipt{}, fmt.Errorf("generate context id: %w", err)
		}
		header.ID = id
		data, err := encode(header, body)
		if err != nil {
			return Receipt{}, err
		}
		path := filepath.Join(dir, id+".md")
		err = fsatomic.WriteFileExclusive(path, data, fileMode)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return Receipt{}, fmt.Errorf("publish context: %w", err)
		}
		return Receipt{ID: id, Name: name, Path: path, Bytes: len(body)}, nil
	}
	return Receipt{}, fmt.Errorf("could not allocate a context id after %d attempts. Retry xk context save", idAttempts)
}

func newID(now time.Time) (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(idSuffixSpace))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s-%04s", now.UTC().Format(idDateLayout), n.Text(idRadix)), nil
}
