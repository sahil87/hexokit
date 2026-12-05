package agentcontext

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
)

// CheckCopies requires a byte-identical destination for each legacy note.
// Matching ids alone cannot prove that two independently created stores agree.
func CheckCopies(legacy, current string) error {
	info, err := os.Lstat(current)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("expected a context directory at %s", current)
	}
	entries, err := os.ReadDir(legacy)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if _, ok := noteFileID(entry); !ok {
			continue
		}
		name := entry.Name()
		original, err := readNoteFile(filepath.Join(legacy, name))
		if err != nil {
			return fmt.Errorf("read legacy context %s: %w", name, err)
		}
		copied, err := readNoteFile(filepath.Join(current, name))
		if err != nil {
			return fmt.Errorf("read current copy of %s: %w", name, err)
		}
		if !bytes.Equal(original, copied) {
			return fmt.Errorf("current copy of %s differs", name)
		}
	}
	return nil
}
