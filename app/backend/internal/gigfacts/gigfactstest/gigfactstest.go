// Package gigfactstest loads the committed fixture of gig v0.5.3's
// `gig clis --json --full` output. It imports no hexokit package, so engine
// package tests can load the fixture without an import cycle; the raw envelope
// is decoded with gigfacts.Parse.
package gigfactstest

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

const fixtureName = "clis-full.json"

// Path is the absolute path of the committed fixture.
func Path() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "testdata", fixtureName)
}

// ClisFull returns the fixture's raw bytes (the schema-1 envelope).
func ClisFull() ([]byte, error) {
	return os.ReadFile(Path())
}

// ClisFullT returns the fixture's raw bytes, failing the test on a read error.
func ClisFullT(t testing.TB) []byte {
	t.Helper()
	raw, err := ClisFull()
	if err != nil {
		t.Fatalf("read gig fixture: %v", err)
	}
	return raw
}

// ClisFullMain returns the fixture's raw bytes for a TestMain, where there is
// no *testing.T. It panics on a read error.
func ClisFullMain() []byte {
	raw, err := ClisFull()
	if err != nil {
		panic(err)
	}
	return raw
}
