package protectedfs

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

func pathForIO(path string) (string, error) {
	path = strings.ReplaceAll(path, "/", `\`)
	name := path
	if extended, ok := strings.CutPrefix(path, `\\?\`); ok {
		switch {
		case strings.HasPrefix(strings.ToUpper(extended), `UNC\`):
			name = `\\` + extended[len(`UNC\`):]
		case len(extended) >= 3 && extended[1] == ':' && extended[2] == '\\':
			name = extended
		default:
			return "", &os.PathError{Op: "check", Path: path, Err: ErrIneligible}
		}
	}
	volume := filepath.VolumeName(name)
	share := volume[strings.LastIndex(volume, `\`)+1:]
	// Device namespaces, named pipe shares, and NTFS alternate data streams
	// do not identify ordinary files eligible for this operation.
	if name == "" || strings.HasPrefix(name, `\\.\`) || strings.HasPrefix(name, `\??\`) ||
		strings.EqualFold(share, "pipe") || strings.EqualFold(share, "mailslot") {
		return "", &os.PathError{Op: "check", Path: path, Err: ErrIneligible}
	}
	for part := range strings.SplitSeq(name[len(volume):], `\`) {
		if part != "" && part != ".." && !filepath.IsLocal(part) {
			return "", &os.PathError{Op: "check", Path: path, Err: ErrIneligible}
		}
	}
	if path != name {
		return path, nil
	}
	// In particular, resolve drive-relative paths before choosing the stage parent.
	return filepath.Abs(path)
}

func regularEntry(info os.FileInfo) bool {
	attrs, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && info.Mode().IsRegular() && attrs.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT == 0
}

func openRead(path string, followLink bool) (*os.File, error) {
	flags := os.O_RDONLY
	if !followLink {
		flags |= syscall.FILE_FLAG_OPEN_REPARSE_POINT
	}
	return os.OpenFile(path, flags, 0)
}

func openedID(f *os.File) (fileID, error) {
	handle := syscall.Handle(f.Fd())
	kind, err := syscall.GetFileType(handle)
	if err != nil {
		return fileID{}, err
	}
	if kind != syscall.FILE_TYPE_DISK {
		return fileID{}, ErrIneligible
	}
	var info syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(handle, &info); err != nil {
		return fileID{}, err
	}
	if info.FileAttributes&(syscall.FILE_ATTRIBUTE_DIRECTORY|syscall.FILE_ATTRIBUTE_REPARSE_POINT) != 0 {
		return fileID{}, ErrIneligible
	}
	index := uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow)
	if info.VolumeSerialNumber == 0 || index == 0 {
		return fileID{}, ErrIdentity
	}
	return fileID{volume: uint64(info.VolumeSerialNumber), file: index}, nil
}
