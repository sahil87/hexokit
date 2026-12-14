package telemetry

import (
	"errors"
	"os"

	"hexokit/internal/apphome"
	"hexokit/internal/fsatomic"
)

// RemoveLegacyState deletes the files of the sender that kept its own
// install ID: the state file, its lock, and any temp file left by an
// interrupted write. Nothing reads that ID any more.
func RemoveLegacyState() error {
	path, err := apphome.LegacyTelemetryPath()
	if err != nil {
		return err
	}
	temps, listErr := fsatomic.TempFiles(path)
	failed := []error{listErr}
	for _, file := range append(temps, path, path+".lock") {
		if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}
