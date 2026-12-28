package protectedfs

import (
	"crypto/sha256"
	_ "embed"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/k-dawg23/subtitle-shift/internal/subtitle"
)

//go:embed testdata/input.srt
var inputData string

//go:embed testdata/shifted.srt
var shiftedData string

const originalData = "original destination"

func fixture(t *testing.T) (dir, input, dest string) {
	t.Helper()
	dir = t.TempDir()
	input, dest = filepath.Join(dir, "source.srt"), filepath.Join(dir, "output.srt")
	writeFixture(t, input, inputData)
	return dir, input, dest
}

func writeFixture(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func assertContents(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, expected := sha256.Sum256(data), sha256.Sum256([]byte(want)); got != expected {
		t.Errorf("%s SHA-256 = %x, want %x", filepath.Base(path), got, expected)
	}
}

func assertAbsent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected %s to be absent, lstat: %v", filepath.Base(path), err)
	}
}

func assertStages(t *testing.T, dir string, want int) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var stages []string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), stagePrefix) {
			stages = append(stages, filepath.Join(dir, entry.Name()))
		}
	}
	if len(stages) != want {
		t.Fatalf("found %d staging files, want %d", len(stages), want)
	}
	return stages
}

func assertFailure(t *testing.T, result Outcome, err error, phase Phase, cause error) {
	t.Helper()
	var opErr *Error
	if result.Published || !errors.As(err, &opErr) || opErr.Phase != phase || (cause != nil && !errors.Is(err, cause)) {
		t.Fatalf("published=%v, error=%v; want %s failure wrapping %v", result.Published, err, phase, cause)
	}
}

func TestPublication(t *testing.T) {
	for _, tc := range []struct {
		name            string
		existing, force bool
	}{
		{name: "link to absent"},
		{name: "force to absent", force: true},
		{name: "reject existing", existing: true},
		{name: "replace existing", existing: true, force: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, input, dest := fixture(t)
			if tc.existing {
				writeFixture(t, dest, originalData)
			}
			out, err := Shift(input, dest, tc.force, 1000, "clip")
			if tc.existing && !tc.force {
				assertFailure(t, out, err, Destination, os.ErrExist)
				assertContents(t, dest, originalData)
			} else {
				if err != nil || !out.Published || out.Subtitle.Input != 1 || out.Subtitle.Retained != 1 {
					t.Fatalf("published=%v, error=%v, retained=%d", out.Published, err, out.Subtitle.Retained)
				}
				assertContents(t, dest, shiftedData)
			}
			assertContents(t, input, inputData)
			assertStages(t, dir, 0)
		})
	}
}

func TestAliases(t *testing.T) {
	dir, input, _ := fixture(t)
	t.Chdir(dir)
	if err := os.Mkdir("sub", 0700); err != nil {
		t.Fatal(err)
	}
	separator := string(filepath.Separator)
	hard := filepath.Join(dir, "hard.srt")
	if err := os.Link(input, hard); err != nil {
		t.Fatalf("create native hard link: %v", err)
	}
	for _, tc := range []struct{ name, input, dest string }{
		{"identical", input, input},
		{"relative destination", input, "source.srt"},
		{"absolute destination", "source.srt", input},
		{"unnormalised", input, "sub" + separator + ".." + separator + "source.srt"},
		{"hard link", input, hard},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := Shift(tc.input, tc.dest, true, 1000, "clip")
			assertFailure(t, out, err, Destination, ErrSameFile)
			assertContents(t, tc.dest, inputData)
			assertContents(t, input, inputData)
			assertStages(t, dir, 0)
		})
	}
	t.Run("case alias", func(t *testing.T) {
		caseAlias := filepath.Join(dir, "SOURCE.srt")
		if _, err := os.Lstat(caseAlias); errors.Is(err, os.ErrNotExist) {
			t.Skip("NOT RUN: test directory is case-sensitive")
		} else if err != nil {
			t.Fatal(err)
		}
		out, err := Shift(input, caseAlias, true, 1000, "clip")
		assertFailure(t, out, err, Destination, ErrSameFile)
		assertContents(t, input, inputData)
		assertStages(t, dir, 0)
	})
}

func symlink(t *testing.T, target, name string) {
	t.Helper()
	if err := os.Symlink(target, name); err != nil {
		// ERROR_PRIVILEGE_NOT_HELD is expected on Windows with neither the
		// symlink privilege nor Developer Mode. Report the actual coverage gap.
		if runtime.GOOS == "windows" && missingSymlinkPrivilege(err) {
			t.Skipf("NOT RUN: native symlink creation unavailable: %v", err)
		}
		t.Fatal(err)
	}
}

func TestSymlinks(t *testing.T) {
	t.Run("input and resolved target alias", func(t *testing.T) {
		dir, input, dest := fixture(t)
		alias := filepath.Join(dir, "input-link.srt")
		symlink(t, input, alias)
		out, err := Shift(alias, input, true, 1000, "clip")
		assertFailure(t, out, err, Destination, ErrSameFile)
		out, err = Shift(alias, dest, false, 1000, "clip")
		if err != nil || !out.Published {
			t.Fatalf("linked input publication: %v", err)
		}
		assertContents(t, dest, shiftedData)
		assertContents(t, input, inputData)
		assertStages(t, dir, 0)
	})
	t.Run("destination links", func(t *testing.T) {
		dir, input, _ := fixture(t)
		missing := filepath.Join(dir, "missing.srt")
		for _, target := range []string{input, missing} {
			name := filepath.Join(dir, "link-to-"+filepath.Base(target))
			symlink(t, target, name)
			for _, force := range []bool{false, true} {
				out, err := Shift(input, name, force, 1000, "clip")
				assertFailure(t, out, err, Destination, ErrIneligible)
				if got, err := os.Readlink(name); err != nil || got != target {
					t.Fatalf("destination link changed: %q %v", got, err)
				}
			}
		}
		assertAbsent(t, missing)
		assertContents(t, input, inputData)
		assertStages(t, dir, 0)
	})
	t.Run("parent directory alias", func(t *testing.T) {
		dir, input, _ := fixture(t)
		alias := filepath.Join(t.TempDir(), "parent-link")
		symlink(t, dir, alias)
		out, err := Shift(input, filepath.Join(alias, filepath.Base(input)), true, 1000, "clip")
		assertFailure(t, out, err, Destination, ErrSameFile)
		assertContents(t, input, inputData)
		assertStages(t, dir, 0)
	})
}

func TestPathEligibility(t *testing.T) {
	dir, input, dest := fixture(t)
	directory := filepath.Join(dir, "directory.srt")
	if err := os.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	missingParent := filepath.Join(dir, "missing")
	for _, tc := range []struct {
		name, input, dest string
		phase             Phase
		cause             error
	}{
		{"missing input", filepath.Join(dir, "missing.srt"), dest, Input, os.ErrNotExist},
		{"directory input", directory, dest, Input, ErrIneligible},
		{"directory destination", input, directory, Destination, ErrIneligible},
		{"missing parent", input, filepath.Join(missingParent, "output.srt"), Destination, os.ErrNotExist},
		{"nonregular parent", input, filepath.Join(input, "output.srt"), Destination, nil},
		{"mismatched destination extension", input, filepath.Join(dir, "output.vtt"), Destination, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := Shift(tc.input, tc.dest, true, 1000, "clip")
			assertFailure(t, out, err, tc.phase, tc.cause)
			assertContents(t, input, inputData)
			assertAbsent(t, dest)
			assertAbsent(t, missingParent)
			assertStages(t, dir, 0)
		})
	}
}

func TestClosedHandleIdentityRejected(t *testing.T) {
	_, input, _ := fixture(t)
	f, err := openRead(input, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if id, err := openedID(f); err == nil || id != (fileID{}) {
		t.Fatalf("closed handle produced an identity: %v, %v", id, err)
	}
}

func TestValidationBeforeStaging(t *testing.T) {
	for _, tc := range []struct {
		name, input, policy string
		offset              int64
		phase               Phase
	}{
		{"encoding", "\xff", "clip", 0, Input},
		{"malformed", "cue text without a timing line", "clip", 0, Validation},
		{"negative endpoint", inputData, "error", -1500, Validation},
		{"all SRT cues removed", inputData, "clip", -2000, Validation},
		{"timestamp overflow", inputData, "clip", 1<<63 - 1, Validation},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, input, dest := fixture(t)
			writeFixture(t, input, tc.input)
			ops := filesystemOps()
			ops.create = func(string, string) (*os.File, error) {
				t.Fatal("stage creation reached after invalid input")
				return nil, nil
			}
			out, err := shift(input, dest, false, tc.offset, tc.policy, ops)
			assertFailure(t, out, err, tc.phase, nil)
			assertAbsent(t, dest)
			writeFixture(t, dest, originalData)
			out, err = shift(input, dest, true, tc.offset, tc.policy, ops)
			assertFailure(t, out, err, tc.phase, nil)
			assertContents(t, input, tc.input)
			assertContents(t, dest, originalData)
			assertStages(t, dir, 0)
		})
	}
}

func TestActualInputByteLimit(t *testing.T) {
	dir, input, dest := fixture(t)
	prefix := "1\n00:00:01,000 --> 00:00:02,000\n"
	exact := prefix + strings.Repeat("x", subtitle.MaxInputBytes-len(prefix))
	writeFixture(t, input, exact)
	out, err := Shift(input, dest, false, 0, "clip")
	if err != nil || !out.Published {
		t.Fatalf("exact input byte limit: %v", err)
	}
	assertContents(t, dest, exact)
	oversize := exact + "y"
	writeFixture(t, input, oversize)
	out, err = Shift(input, dest, true, 0, "clip")
	assertFailure(t, out, err, Input, nil)
	if !strings.Contains(err.Error(), "exceeds 16 MiB") {
		t.Fatalf("unexpected limit error: %v", err)
	}
	assertContents(t, input, oversize)
	assertContents(t, dest, exact)
	assertStages(t, dir, 0)
}

func TestNoOverwriteRace(t *testing.T) {
	dir, input, dest := fixture(t)
	ops := filesystemOps()
	ops.link = func(stage, destination string) error {
		assertContents(t, stage, shiftedData)
		if filepath.Dir(stage) != filepath.Dir(destination) {
			t.Errorf("stage is outside the destination directory")
		}
		// This runs after final destination validation, immediately before the
		// real no-overwrite primitive. No scheduling or timing is involved.
		writeFixture(t, destination, originalData)
		return os.Link(stage, destination)
	}
	out, err := shift(input, dest, false, 1000, "clip", ops)
	assertFailure(t, out, err, Publication, os.ErrExist)
	assertContents(t, input, inputData)
	assertContents(t, dest, originalData)
	assertStages(t, dir, 0)
}

func TestInjectedInputFailures(t *testing.T) {
	for _, name := range []string{"identity", "read", "close"} {
		t.Run(name, func(t *testing.T) {
			dir, input, dest := fixture(t)
			writeFixture(t, dest, originalData)
			fault := errors.New("injected input " + name + " failure")
			ops := filesystemOps()
			closed := false
			ops.close = func(f *os.File) error {
				closed = true
				if err := f.Close(); err != nil {
					return err
				}
				if name == "close" {
					return fault
				}
				return nil
			}
			switch name {
			case "identity":
				ops.identity = func(*os.File) (fileID, error) { return fileID{}, fault }
				ops.read = func(io.Reader) (subtitle.Input, error) {
					t.Error("read reached with uncertain identity")
					return subtitle.Input{}, nil
				}
			case "read":
				ops.read = func(io.Reader) (subtitle.Input, error) { return subtitle.Input{}, fault }
			}
			out, err := shift(input, dest, true, 1000, "clip", ops)
			assertFailure(t, out, err, Input, fault)
			if !closed {
				t.Error("opened input not closed")
			}
			assertContents(t, input, inputData)
			assertContents(t, dest, originalData)
			assertStages(t, dir, 0)
		})
	}
}

func TestInjectedPublicationFailures(t *testing.T) {
	for _, tc := range []struct {
		name     string
		phase    Phase
		existing bool
	}{
		{"create", Stage, true},
		{"write", Write, true},
		{"short write", Write, false},
		{"close", Close, true},
		{"initial destination identity", Destination, true},
		{"final destination identity", Destination, true},
		{"rename", Publication, true},
		{"unsupported link", Publication, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, input, dest := fixture(t)
			if tc.existing {
				writeFixture(t, dest, originalData)
			}
			fault := errors.New("injected " + tc.name + " failure")
			ops := filesystemOps()
			stageClosed := false
			ops.close = func(f *os.File) error {
				err := f.Close()
				if strings.HasPrefix(filepath.Base(f.Name()), stagePrefix) {
					stageClosed = true
					if tc.name == "close" {
						return fault
					}
				}
				return err
			}
			var want error = fault
			switch tc.name {
			case "create":
				ops.create = func(string, string) (*os.File, error) { return nil, fault }
			case "write":
				ops.write = func(f *os.File, b []byte) (int, error) {
					n, err := f.Write(b[:3])
					return n, errors.Join(fault, err)
				}
			case "short write":
				ops.write = func(f *os.File, b []byte) (int, error) { return f.Write(b[:3]) }
				want = io.ErrShortWrite
			case "initial destination identity", "final destination identity":
				ops.identity = func(f *os.File) (fileID, error) {
					if filepath.Base(f.Name()) == filepath.Base(dest) && (tc.name == "initial destination identity" || stageClosed) {
						return fileID{}, fault
					}
					return openedID(f)
				}
			case "rename":
				ops.rename = func(string, string) error { return fault }
			case "unsupported link":
				ops.link = func(string, string) error { return errors.ErrUnsupported }
				ops.rename = func(string, string) error {
					t.Error("unexpected fallback from unsupported link")
					return nil
				}
				want = errors.ErrUnsupported
			}
			out, err := shift(input, dest, tc.existing, 1000, "clip", ops)
			assertFailure(t, out, err, tc.phase, want)
			if tc.phase != Stage && tc.name != "initial destination identity" && !stageClosed {
				t.Error("opened stage not closed")
			}
			if tc.existing {
				assertContents(t, dest, originalData)
			} else {
				assertAbsent(t, dest)
			}
			assertContents(t, input, inputData)
			assertStages(t, dir, 0)
		})
	}
}

func TestFinalDestinationEligibility(t *testing.T) {
	dir, input, dest := fixture(t)
	ops := filesystemOps()
	ops.write = func(f *os.File, b []byte) (int, error) {
		if err := os.Link(input, dest); err != nil {
			t.Fatal(err)
		}
		return f.Write(b)
	}
	out, err := shift(input, dest, true, 1000, "clip", ops)
	assertFailure(t, out, err, Destination, ErrSameFile)
	assertContents(t, input, inputData)
	assertContents(t, dest, inputData)
	assertStages(t, dir, 0)
}

func TestInjectedCleanupFailures(t *testing.T) {
	t.Run("before publication", func(t *testing.T) {
		dir, input, dest := fixture(t)
		writeFixture(t, dest, originalData)
		writeErr, cleanupErr := errors.New("injected write failure"), errors.New("injected cleanup failure")
		ops := filesystemOps()
		ops.write = func(*os.File, []byte) (int, error) { return 0, writeErr }
		ops.remove = func(string) error { return cleanupErr }
		out, err := shift(input, dest, true, 1000, "clip", ops)
		assertFailure(t, out, err, Write, writeErr)
		if !errors.Is(err, cleanupErr) {
			t.Errorf("cleanup error lost: %v", err)
		}
		assertContents(t, input, inputData)
		assertContents(t, dest, originalData)
		assertStages(t, dir, 1)
	})
	t.Run("after publication", func(t *testing.T) {
		dir, input, dest := fixture(t)
		cleanupErr := errors.New("injected cleanup failure")
		ops := filesystemOps()
		ops.remove = func(string) error { return cleanupErr }
		out, err := shift(input, dest, false, 1000, "clip", ops)
		var opErr *Error
		if !out.Published || !errors.As(err, &opErr) || opErr.Phase != Cleanup || !errors.Is(err, cleanupErr) {
			t.Fatalf("published=%v, error=%v; want successful publication with cleanup error", out.Published, err)
		}
		assertContents(t, input, inputData)
		assertContents(t, dest, shiftedData)
		assertContents(t, assertStages(t, dir, 1)[0], shiftedData)
	})
}
