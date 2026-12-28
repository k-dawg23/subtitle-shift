package feasibility

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func digest(t *testing.T, p string) [32]byte {
	t.Helper()
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	return sha256.Sum256(b)
}
func TestFilesystemCandidates(t *testing.T) {
	d := t.TempDir()
	in := filepath.Join(d, "input")
	dst := filepath.Join(d, "output")
	if e := os.WriteFile(in, []byte("synthetic input\n"), 0600); e != nil {
		t.Fatal(e)
	}
	before := digest(t, in)
	t.Logf("os=%s arch=%s input_sha256=%x", runtime.GOOS, runtime.GOARCH, before)
	orig, e := os.Stat(in)
	if e != nil {
		t.Fatal(e)
	}
	for _, p := range []string{in, filepath.Join(d, ".", "input")} {
		s, e := os.Stat(p)
		if e != nil || !os.SameFile(orig, s) {
			t.Fatalf("identity %s: %v", p, e)
		}
	}
	hard := filepath.Join(d, "hard")
	if e = os.Link(in, hard); e != nil {
		t.Fatalf("hard link unavailable: %v", e)
	}
	s, e := os.Stat(hard)
	if e != nil || !os.SameFile(orig, s) {
		t.Fatal("hard link identity")
	}
	sym := filepath.Join(d, "symlink")
	if e = os.Symlink(in, sym); e != nil {
		t.Logf("NOT RUN symlink: %v", e)
	} else {
		s, e = os.Stat(sym)
		if e != nil || !os.SameFile(orig, s) {
			t.Fatal("symlink identity")
		}
		l, e := os.Lstat(sym)
		if e != nil || l.Mode()&os.ModeSymlink == 0 {
			t.Fatal("lstat symlink")
		}
	}
	f, e := os.CreateTemp(d, ".stage-*")
	if e != nil {
		t.Fatal(e)
	}
	stage := f.Name()
	defer os.Remove(stage)
	if _, e = f.WriteString("complete synthetic output\n"); e != nil {
		t.Fatal(e)
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
	if e = os.Link(stage, dst); e != nil {
		t.Fatalf("no-replace link: %v", e)
	}
	out := digest(t, dst)
	t.Logf("published_sha256=%x", out)
	if e = os.Link(stage, dst); e == nil {
		t.Fatal("link overwrote existing destination")
	}
	if digest(t, dst) != out || digest(t, in) != before {
		t.Fatal("protected file changed")
	}
	race := filepath.Join(d, "race")
	if e = os.WriteFile(race, []byte("appeared"), 0600); e != nil {
		t.Fatal(e)
	}
	raceHash := digest(t, race)
	if e = os.Link(stage, race); e == nil || digest(t, race) != raceHash {
		t.Fatal("race overwritten")
	}
	if runtime.GOOS != "windows" {
		replacement, e := os.CreateTemp(d, ".replacement-*")
		if e != nil {
			t.Fatal(e)
		}
		name := replacement.Name()
		defer os.Remove(name)
		if _, e = replacement.WriteString("replacement"); e != nil {
			t.Fatal(e)
		}
		if e = replacement.Close(); e != nil {
			t.Fatal(e)
		}
		if e = os.Rename(name, dst); e != nil {
			t.Fatalf("rename replacement: %v", e)
		}
		t.Logf("rename replacement sha256=%x", digest(t, dst))
	}
	if digest(t, in) != before {
		t.Fatal("input changed")
	}
}
