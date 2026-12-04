//go:build !darwin && !linux

package coordinator

import "errors"

func publishNewFile(_, _ string) error {
	return errors.New("atomic coordinator setup requires a Linux or macOS host")
}
