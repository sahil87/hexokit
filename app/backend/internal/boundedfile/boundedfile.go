// Package boundedfile reads one regular file without ever blocking and
// without an unbounded allocation. It exists for reads that run outside any
// subprocess timeout — a hook fire, a scan of another tool's config — where a
// FIFO or device left at the path would otherwise hang the caller forever.
package boundedfile

import (
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
)

// ErrNotRegular marks a path that holds something other than a regular file
// (a FIFO, device or directory).
var ErrNotRegular = errors.New("not a regular file")

// ErrTooLarge marks a regular file larger than the caller's limit.
var ErrTooLarge = errors.New("exceeds the read limit")

// Read returns the contents of the regular file at path, refusing it when it
// is larger than limit bytes. The open is non-blocking, so a FIFO with no
// writer cannot hang it, and the type is checked on the opened descriptor, so
// a file swapped in after a path check is refused too. A missing file's
// fs.ErrNotExist passes through unwrapped for the caller to distinguish.
func Read(path string, limit int64) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: %w", path, ErrNotRegular)
	}
	if info.Size() > limit {
		return nil, fmt.Errorf("%s: %w (%d bytes)", path, ErrTooLarge, limit)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s: %w (%d bytes)", path, ErrTooLarge, limit)
	}
	return data, nil
}
