//go:build !windows

package feasibility

import (
	"fmt"
	"os"
	"syscall"
)

func eligibleAttributes(info os.FileInfo) bool { return true }

func verifiedIdentity(f *os.File) (os.FileInfo, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	id, ok := info.Sys().(*syscall.Stat_t)
	if !ok || id.Ino == 0 {
		return nil, fmt.Errorf("unavailable file identity")
	}
	return info, nil
}
