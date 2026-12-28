package feasibility

import (
	"fmt"
	"os"
	"syscall"
)

func eligibleAttributes(info os.FileInfo) bool {
	a, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && a.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT == 0
}

func verifiedIdentity(f *os.File) (os.FileInfo, error) {
	var id syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &id); err != nil {
		return nil, err
	}
	if id.VolumeSerialNumber == 0 || (id.FileIndexHigh == 0 && id.FileIndexLow == 0) {
		return nil, fmt.Errorf("unavailable file identity")
	}
	return f.Stat()
}
