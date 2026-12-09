//go:build windows

package main

import "syscall"

// The traversal already knows the entry type. Calling os.Remove here would
// first try DeleteFile and then RemoveDirectory for directories, adding one
// guaranteed-to-fail system call per directory.
func removeFile(path string) error {
	ptr, err := syscall.UTF16PtrFromString(longPath(path))
	if err != nil {
		return err
	}
	if err = syscall.DeleteFile(ptr); err == nil {
		return nil
	}
	// A Windows directory symlink/junction is removed with RemoveDirectory,
	// while following it during traversal would be unsafe.
	if dirErr := syscall.RemoveDirectory(ptr); dirErr == nil {
		return nil
	}
	return err
}

func removeDir(path string) error {
	ptr, err := syscall.UTF16PtrFromString(longPath(path))
	if err != nil {
		return err
	}
	return syscall.RemoveDirectory(ptr)
}

func makeRemovable(path string, _ bool) error {
	ptr, err := syscall.UTF16PtrFromString(longPath(path))
	if err != nil {
		return err
	}
	attrs, err := syscall.GetFileAttributes(ptr)
	if err != nil {
		return err
	}
	if attrs&syscall.FILE_ATTRIBUTE_READONLY == 0 {
		return nil
	}
	return syscall.SetFileAttributes(ptr, attrs&^syscall.FILE_ATTRIBUTE_READONLY)
}

func longPath(path string) string {
	if len(path) < 248 || len(path) >= 4 && path[:4] == `\\?\` {
		return path
	}
	if len(path) >= 2 && path[:2] == `\\` {
		return `\\?\UNC\` + path[2:]
	}
	return `\\?\` + path
}
