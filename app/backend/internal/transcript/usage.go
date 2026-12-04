package transcript

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

// Usage reads need only recent observations. Large records, a partial final
// write, or a moving file can withhold a hint without affecting the pane query.
const usageTailLimit = 1 << 20

// UsageTail returns complete lines from one stable regular-file snapshot.
// Providers that bind ownership via a header may request a bounded prefix.
func UsageTail(ctx context.Context, path string, headLimit int64) (head, tail []byte, fromStart bool) {
	if ctx.Err() != nil || !filepath.IsAbs(path) {
		return nil, nil, false
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, false
	}
	defer f.Close()
	before, err := f.Stat()
	if err != nil || !before.Mode().IsRegular() {
		return nil, nil, false
	}
	offset := max(int64(0), before.Size()-usageTailLimit)
	tail, err = io.ReadAll(io.NewSectionReader(f, offset, before.Size()-offset))
	if err != nil || len(tail) == 0 || tail[len(tail)-1] != '\n' {
		return nil, nil, false
	}
	if offset == 0 {
		head = tail[:min(int64(len(tail)), headLimit)]
	} else {
		head, err = io.ReadAll(io.NewSectionReader(f, 0, headLimit))
		if err != nil {
			return nil, nil, false
		}
		_, tail, _ = bytes.Cut(tail, []byte{'\n'})
	}
	after, err := f.Stat()
	if err != nil || before.Size() != after.Size() || before.ModTime() != after.ModTime() || ctx.Err() != nil {
		return nil, nil, false
	}
	return head, tail, offset == 0
}
