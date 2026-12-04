package coordinator

import "golang.org/x/sys/unix"

func publishNewFile(tmp, path string) error {
	return unix.RenameatxNp(unix.AT_FDCWD, tmp, unix.AT_FDCWD, path, unix.RENAME_EXCL)
}
