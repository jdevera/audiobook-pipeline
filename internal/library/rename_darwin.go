package library

import "golang.org/x/sys/unix"

func publish(src, dest string) error { return unix.RenamexNp(src, dest, unix.RENAME_EXCL) }
