//go:build !windows

package main

import (
	"os"
	"syscall"
)

func removeFile(path string) error {
	return syscall.Unlink(path)
}

func removeDir(path string) error {
	return syscall.Rmdir(path)
}

func makeRemovable(path string, isDir bool) error {
	mode := os.FileMode(0o600)
	if isDir {
		mode = 0o700
	}
	return os.Chmod(path, mode)
}
