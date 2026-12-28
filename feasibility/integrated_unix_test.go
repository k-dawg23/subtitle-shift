//go:build !windows

package feasibility

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIntegratedPermissionDenied(t *testing.T) {
	d := t.TempDir()
	in := filepath.Join(d, "input")
	dst := filepath.Join(d, "destination")
	if e := os.WriteFile(in, []byte("input"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(dst, []byte("original"), 0600); e != nil {
		t.Fatal(e)
	}
	ih, dh := digest(t, in), digest(t, dst)
	if e := os.Chmod(dst, 0000); e != nil {
		t.Fatal(e)
	}
	defer os.Chmod(dst, 0600)
	if f, e := os.Open(dst); e == nil {
		f.Close()
		t.Skip("NOT RUN: execution context bypasses file permissions")
	}
	ok, e := integrated(in, dst, true, func() ([]byte, error) { return []byte("output"), nil }, standardOps())
	if ok || e == nil {
		t.Fatalf("permission denial accepted: %v", e)
	}
	if e = os.Chmod(dst, 0600); e != nil {
		t.Fatal(e)
	}
	if digest(t, in) != ih || digest(t, dst) != dh {
		t.Fatal("protected contents changed")
	}
	t.Log("native permission denial rejected; input and destination hashes preserved")
}
