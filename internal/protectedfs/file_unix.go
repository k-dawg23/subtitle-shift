//go:build linux || darwin

package protectedfs

import (
	"os"
	"syscall"
)

func pathForIO(path string) (string, error) { return path, nil }

func regularEntry(info os.FileInfo) bool { return info.Mode().IsRegular() }

func openRead(path string, followLink bool) (*os.File, error) {
	// Keep an unexpected FIFO from blocking open before the handle is checked.
	flags := os.O_RDONLY | syscall.O_NONBLOCK
	if !followLink {
		flags |= syscall.O_NOFOLLOW
	}
	return os.OpenFile(path, flags, 0)
}

func openedID(f *os.File) (fileID, error) {
	info, err := f.Stat()
	if err != nil {
		return fileID{}, err
	}
	if !regularEntry(info) {
		return fileID{}, ErrIneligible
	}
	id, ok := info.Sys().(*syscall.Stat_t)
	if !ok || id.Ino == 0 {
		return fileID{}, ErrIdentity
	}
	return fileID{volume: uint64(id.Dev), file: uint64(id.Ino)}, nil
}
