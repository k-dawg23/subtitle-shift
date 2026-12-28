//go:build !windows

package feasibility

import "os"

func eligibleAttributes(info os.FileInfo) bool { return true }
