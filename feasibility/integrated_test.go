package feasibility

// Disposable feasibility experiment, not the application implementation.
import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

type proofOps struct {
	identity        func(*os.File) (os.FileInfo, error)
	write           func(*os.File, []byte) error
	close           func(*os.File) error
	link            func(string, string) error
	rename          func(string, string) error
	remove          func(string) error
	beforePublish   func() error
	afterFinalCheck func() error
}

func standardOps() proofOps {
	return proofOps{
		identity: func(f *os.File) (os.FileInfo, error) { return f.Stat() },
		write: func(f *os.File, b []byte) error {
			n, e := f.Write(b)
			if e == nil && n != len(b) {
				return io.ErrShortWrite
			}
			return e
		},
		close: func(f *os.File) error { return f.Close() }, link: os.Link, rename: os.Rename, remove: os.Remove,
	}
}

// published remains true if publication succeeded but subsequent stage cleanup failed.
func integrated(input, dst string, force bool, generate func() ([]byte, error), ops proofOps) (published bool, err error) {
	in, e := os.Open(input)
	if e != nil {
		return false, e
	}
	defer in.Close()
	inID, e := ops.identity(in)
	if e != nil || !inID.Mode().IsRegular() {
		return false, fmt.Errorf("input identity or eligibility: %v", e)
	}
	check := func() error {
		l, e := os.Lstat(dst)
		if errors.Is(e, os.ErrNotExist) {
			return nil
		}
		if e != nil {
			return e
		}
		if !l.Mode().IsRegular() || !eligibleAttributes(l) {
			return errors.New("ineligible destination")
		}
		f, e := os.Open(dst)
		if e != nil {
			return e
		}
		defer f.Close()
		id, e := ops.identity(f)
		if e != nil {
			return e
		}
		if !id.Mode().IsRegular() || !eligibleAttributes(id) {
			return errors.New("ineligible opened destination")
		}
		if os.SameFile(inID, id) {
			return errors.New("input alias")
		}
		if !force {
			return os.ErrExist
		}
		return nil
	}
	if e = check(); e != nil {
		return false, e
	}
	data, e := generate()
	if e != nil {
		return false, e
	}
	stage, e := os.CreateTemp(filepath.Dir(dst), ".proof-stage-")
	if e != nil {
		return false, e
	}
	name := stage.Name()
	defer func() {
		if e := ops.remove(name); e != nil && !errors.Is(e, os.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("stage cleanup: %w", e))
		}
	}()
	if e = ops.write(stage, data); e != nil {
		_ = stage.Close()
		return false, e
	}
	if e = ops.close(stage); e != nil {
		_ = stage.Close()
		return false, e
	}
	if ops.beforePublish != nil {
		if e = ops.beforePublish(); e != nil {
			return false, e
		}
	}
	if e = check(); e != nil {
		return false, e
	}
	if ops.afterFinalCheck != nil {
		if e = ops.afterFinalCheck(); e != nil {
			return false, e
		}
	}
	if force {
		e = ops.rename(name, dst)
	} else {
		e = ops.link(name, dst)
	}
	if e != nil {
		return false, e
	}
	return true, nil
}
func TestIntegratedProof(t *testing.T) {
	gen := func() ([]byte, error) { return []byte("complete synthetic output"), nil }
	t.Run("success and failures", func(t *testing.T) {
		for _, kind := range []string{"absent", "force", "existing", "generation", "write", "close", "identity", "publication", "unsupported-link", "cleanup-before", "cleanup-after", "appeared", "publication-race", "destination-identity"} {
			t.Run(kind, func(t *testing.T) {
				d := t.TempDir()
				in := filepath.Join(d, "input")
				dst := filepath.Join(d, "destination")
				os.WriteFile(in, []byte("input"), 0600)
				ih := digest(t, in)
				existing := kind == "force" || kind == "existing" || kind == "write" || kind == "close" || kind == "publication" || kind == "cleanup-before" || kind == "destination-identity"
				if existing {
					os.WriteFile(dst, []byte("original"), 0600)
				}
				var old [32]byte
				if existing {
					old = digest(t, dst)
				}
				ops := standardOps()
				g := gen
				force := existing && kind != "existing"
				injected := errors.New("injected failure")
				switch kind {
				case "generation":
					g = func() ([]byte, error) { return nil, injected }
				case "write":
					ops.write = func(f *os.File, b []byte) error { _, _ = f.Write(b[:3]); return injected }
				case "close":
					ops.close = func(f *os.File) error { _ = f.Close(); return injected }
				case "identity":
					ops.identity = func(*os.File) (os.FileInfo, error) { return nil, injected }
				case "publication":
					ops.rename = func(string, string) error { return injected }
				case "unsupported-link":
					ops.link = func(string, string) error { return injected }
				case "cleanup-before":
					ops.write = func(*os.File, []byte) error { return injected }
					ops.remove = func(string) error { return injected }
				case "cleanup-after":
					ops.remove = func(string) error { return injected }
				case "destination-identity":
					calls := 0
					ops.identity = func(f *os.File) (os.FileInfo, error) {
						calls++
						if calls > 1 {
							return nil, injected
						}
						return f.Stat()
					}
				case "publication-race":
					ops.afterFinalCheck = func() error { return os.WriteFile(dst, []byte("appeared"), 0600) }
				case "appeared":
					ops.beforePublish = func() error { return os.WriteFile(dst, []byte("appeared"), 0600) }
				}
				published, e := integrated(in, dst, force, g, ops)
				success := kind == "absent" || kind == "force"
				if published != (success || kind == "cleanup-after") || (e == nil) != success {
					t.Fatalf("published=%v err=%v", published, e)
				}
				if digest(t, in) != ih {
					t.Fatal("input modified")
				}
				if existing && kind != "force" && digest(t, dst) != old {
					t.Fatal("destination modified")
				}
				if success || kind == "cleanup-after" {
					b, e := os.ReadFile(dst)
					if e != nil || string(b) != "complete synthetic output" {
						t.Fatal("bad output", e)
					}
				} else if kind == "appeared" || kind == "publication-race" {
					b, _ := os.ReadFile(dst)
					if string(b) != "appeared" {
						t.Fatal("appeared destination changed")
					}
				} else if !existing {
					if _, e := os.Lstat(dst); !errors.Is(e, os.ErrNotExist) {
						t.Fatal("unexpected destination", e)
					}
				}
				entries, _ := filepath.Glob(filepath.Join(d, ".proof-stage-*"))
				if (kind == "cleanup-before" || kind == "cleanup-after") != (len(entries) == 1) {
					t.Fatalf("stages %v", entries)
				}
			})
		}
	})
	t.Run("aliases and eligibility", func(t *testing.T) {
		d := t.TempDir()
		in := filepath.Join(d, "input")
		os.WriteFile(in, []byte("input"), 0600)
		os.Mkdir(filepath.Join(d, "sub"), 0700)
		os.Link(in, filepath.Join(d, "hard"))
		parent := filepath.Join(d, "parent-link")
		paths := []string{in, d + string(os.PathSeparator) + "sub" + string(os.PathSeparator) + ".." + string(os.PathSeparator) + "input", filepath.Join(d, "hard"), d}
		if e := os.Symlink(d, parent); e != nil {
			t.Logf("NOT RUN parent symlink: %v", e)
		} else {
			paths = append(paths, filepath.Join(parent, "input"))
		}
		if filepath.Separator == '\\' {
			paths = append(paths, filepath.Join(d, "INPUT"))
		}
		for _, name := range []string{"link", "dangling"} {
			target := in
			if name == "dangling" {
				target = filepath.Join(d, "missing")
			}
			p := filepath.Join(d, name)
			if e := os.Symlink(target, p); e != nil {
				t.Logf("NOT RUN symlink %s: %v", name, e)
			} else {
				paths = append(paths, p)
			}
		}
		for _, p := range paths {
			if ok, e := integrated(in, p, true, gen, standardOps()); ok || e == nil {
				t.Fatalf("accepted %s", p)
			}
		}
		if stringMustRead(in) != "input" {
			t.Fatal("input changed")
		}
	})
}
func stringMustRead(p string) string { b, _ := os.ReadFile(p); return string(b) }
