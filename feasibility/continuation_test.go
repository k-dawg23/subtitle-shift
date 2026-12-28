package feasibility

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestContinuationAliases(t *testing.T) {
	d := t.TempDir()
	input := filepath.Join(d, "input")
	if err := os.WriteFile(input, []byte("input"), 0600); err != nil {
		t.Fatal(err)
	}
	original, err := os.Stat(input)
	if err != nil {
		t.Fatal(err)
	}
	// Concatenation deliberately preserves the dot and dot-dot components.
	unclean := d + string(os.PathSeparator) + "sub" + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "input"
	if err = os.Mkdir(filepath.Join(d, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(cwd, input)
	if err != nil {
		rel = input
		t.Logf("relative alias NOT RUN: %v", err)
	}
	for _, p := range []string{unclean, rel} {
		s, e := os.Stat(p)
		if e != nil || !os.SameFile(original, s) {
			t.Fatalf("alias %q: %v", p, e)
		}
		t.Logf("alias accepted %q", p)
	}
	for _, target := range []string{input, filepath.Join(d, "missing")} {
		p := filepath.Join(d, "link-"+filepath.Base(target))
		if e := os.Symlink(target, p); e != nil {
			t.Logf("NOT RUN symlink %s: %v", p, e)
			continue
		}
		s, e := os.Lstat(p)
		if e != nil || s.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("lstat %s: %v", p, e)
		}
	}
	parent := filepath.Join(d, "parent-link")
	if e := os.Symlink(d, parent); e != nil {
		t.Logf("NOT RUN parent symlink: %v", e)
	} else {
		s, e := os.Stat(filepath.Join(parent, "input"))
		if e != nil || !os.SameFile(original, s) {
			t.Fatalf("parent alias: %v", e)
		}
	}
	if runtime.GOOS == "windows" {
		s, e := os.Stat(filepath.Join(d, "INPUT"))
		if e != nil || !os.SameFile(original, s) {
			t.Fatalf("case alias: %v", e)
		}
	}
	s, err := os.Lstat(d)
	if err != nil || s.Mode().IsRegular() {
		t.Fatalf("directory classification: %v", err)
	}
}

func TestContinuationRename(t *testing.T) {
	d := t.TempDir()
	in := filepath.Join(d, "input")
	dst := filepath.Join(d, "destination")
	if e := os.WriteFile(in, []byte("protected input"), 0600); e != nil {
		t.Fatal(e)
	}
	inputHash := digest(t, in)
	makeStage := func() string {
		f, e := os.CreateTemp(d, ".stage-")
		if e != nil {
			t.Fatal(e)
		}
		if _, e = f.WriteString("complete result"); e != nil {
			t.Fatal(e)
		}
		if e = f.Close(); e != nil {
			t.Fatal(e)
		}
		return f.Name()
	}
	stage := makeStage()
	if e := os.Rename(stage, dst); e != nil {
		t.Fatalf("absent publication: %v", e)
	}
	t.Logf("absent publication sha256=%x", digest(t, dst))
	if e := os.WriteFile(dst, []byte("original destination"), 0600); e != nil {
		t.Fatal(e)
	}
	old := digest(t, dst)
	stage = makeStage()
	if e := os.Link(stage, dst); e == nil {
		t.Fatal("no force overwrote destination")
	} else {
		t.Logf("no force native error: %v", e)
	}
	if digest(t, dst) != old {
		t.Fatal("no force changed destination")
	}
	if e := os.Remove(stage); e != nil {
		t.Fatal(e)
	}
	stage = makeStage()
	if e := os.Rename(stage, dst); e != nil {
		t.Fatalf("forced replacement: %v", e)
	}
	t.Logf("replacement sha256=%x", digest(t, dst))
	// Rename from a missing source is a real OS failure; the destination must remain.
	old = digest(t, dst)
	e := os.Rename(filepath.Join(d, "missing-stage"), dst)
	if e == nil || !errors.Is(e, os.ErrNotExist) {
		t.Fatalf("missing source error: %v", e)
	}
	t.Logf("native missing-source failure: %v", e)
	if digest(t, dst) != old {
		t.Fatal("destination changed after failure")
	}
	if digest(t, in) != inputHash {
		t.Fatal("input changed")
	}
	entries, e := os.ReadDir(d)
	if e != nil {
		t.Fatal(e)
	}
	for _, entry := range entries {
		if len(entry.Name()) >= 7 && entry.Name()[:7] == ".stage-" {
			t.Fatalf("stage not cleaned: %s", entry.Name())
		}
	}
}
