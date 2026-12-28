package feasibility

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestIntegratedWindowsACLDenial(t *testing.T) {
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
	// Only the synthetic file receives a deny ACE; the temporary directory is unchanged.
	cmd := func(args ...string) error { return exec.Command("icacls.exe", args...).Run() }
	if e := cmd(dst, "/inheritance:r"); e != nil {
		t.Fatalf("remove inherited fixture ACL: %v", e)
	}
	defer func() {
		if e := cmd(dst, "/inheritance:e"); e != nil {
			t.Errorf("restore fixture inheritance: %v", e)
		}
	}()
	if e := cmd(dst, "/deny", "*S-1-1-0:(RD)"); e != nil {
		t.Fatalf("set synthetic ACL: %v", e)
	}
	defer func() {
		if e := cmd(dst, "/remove:d", "*S-1-1-0"); e != nil {
			t.Errorf("restore synthetic ACL: %v", e)
		}
	}()
	acl, aclErr := exec.Command("icacls.exe", dst).CombinedOutput()
	if aclErr != nil {
		t.Fatalf("inspect ACL: %v", aclErr)
	}
	t.Logf("fixture ACL contains deny ACE: %v", strings.Contains(string(acl), "(DENY)"))
	if f, e := os.Open(dst); e == nil {
		f.Close()
		t.Fatal("ACL did not restrict read; cannot establish test precondition")
	}
	published, e := integrated(in, dst, true, func() ([]byte, error) { return []byte("output"), nil }, standardOps())
	if e == nil || published {
		t.Fatalf("denied destination accepted: %v", e)
	}
	if e := cmd(dst, "/remove:d", "*S-1-1-0"); e != nil {
		t.Fatalf("restore ACL for hash: %v", e)
	}
	if e := cmd(dst, "/inheritance:e"); e != nil {
		t.Fatalf("restore inheritance for hash: %v", e)
	}
	if digest(t, in) != ih || digest(t, dst) != dh {
		t.Fatal("protected content changed")
	}
	t.Log("native ACL-denied destination open rejected; input and destination hashes preserved")
}
