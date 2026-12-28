package feasibility

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestWindowsRenameFailures(t *testing.T) {
	for _, kind := range []string{"share-locked", "read-only"} {
		t.Run(kind, func(t *testing.T) {
			d := t.TempDir()
			dst := filepath.Join(d, "destination")
			stage := filepath.Join(d, "stage")
			if e := os.WriteFile(dst, []byte("original"), 0600); e != nil {
				t.Fatal(e)
			}
			if e := os.WriteFile(stage, []byte("replacement"), 0600); e != nil {
				t.Fatal(e)
			}
			before := digest(t, dst)
			var release func()
			if kind == "share-locked" {
				p, e := syscall.UTF16PtrFromString(dst)
				if e != nil {
					t.Fatal(e)
				}
				h, e := syscall.CreateFile(p, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, 0, 0)
				if e != nil {
					t.Fatal(e)
				}
				release = func() { syscall.CloseHandle(h) }
			} else {
				if e := os.Chmod(dst, 0400); e != nil {
					t.Fatal(e)
				}
				release = func() { os.Chmod(dst, 0600) }
			}
			e := os.Rename(stage, dst)
			release()
			if e == nil {
				t.Fatal("unexpected successful replacement")
			}
			var n syscall.Errno
			if errors.As(e, &n) {
				t.Logf("native error code=%d error=%v", n, e)
			} else {
				t.Logf("native error=%v", e)
			}
			after := digest(t, dst)
			t.Logf("destination before_sha256=%x after_sha256=%x", before, after)
			if after != before {
				t.Fatal("destination missing or modified")
			}
			if e = os.Remove(stage); e != nil {
				t.Fatalf("stage cleanup: %v", e)
			}
		})
	}
}
