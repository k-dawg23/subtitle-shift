package protectedfs

import (
	"encoding/binary"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"unicode/utf16"
)

func missingSymlinkPrivilege(err error) bool { return errors.Is(err, syscall.Errno(1314)) }

func TestWindowsUnsupportedPaths(t *testing.T) {
	dir, input, dest := fixture(t)
	// Windows can allow a device base name followed by a file extension.
	out, err := Shift("NUL", dest, false, 1000, "clip")
	assertFailure(t, out, err, Input, ErrIneligible)
	for _, path := range []string{`\\.\pipe\test.srt`, `\\?\GLOBALROOT\Device\test.srt`, filepath.Join(dir, "source.srt:stream.srt")} {
		out, err := Shift(path, dest, false, 1000, "clip")
		assertFailure(t, out, err, Input, ErrIneligible)
		out, err = Shift(input, path, true, 1000, "clip")
		assertFailure(t, out, err, Destination, ErrIneligible)
	}
	assertContents(t, input, inputData)
	assertAbsent(t, dest)
	assertStages(t, dir, 0)
}

func TestWindowsExtendedPathAlias(t *testing.T) {
	dir, input, dest := fixture(t)
	if strings.HasPrefix(input, `\\`) {
		t.Skip("NOT RUN: extended drive-path fixture requires a drive-letter test directory")
	}
	alias := `\\?\` + input
	out, err := Shift(input, alias, true, 1000, "clip")
	assertFailure(t, out, err, Destination, ErrSameFile)
	assertContents(t, input, inputData)
	assertAbsent(t, dest)
	assertStages(t, dir, 0)
}

func TestWindowsJunctionRejected(t *testing.T) {
	dir, input, dest := fixture(t)
	if err := os.Mkdir(filepath.Join(dir, "target"), 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", "junction.srt", "target")
	cmd.Dir = dir
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create Windows junction: %v: %s", err, data)
	}
	junction := filepath.Join(dir, "junction.srt")
	info, err := os.Lstat(junction)
	if err != nil {
		t.Fatal(err)
	}
	attrs, ok := info.Sys().(*syscall.Win32FileAttributeData)
	if !ok || attrs.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
		t.Fatal("fixture is not a Windows reparse point")
	}
	out, err := Shift(input, junction, true, 1000, "clip")
	assertFailure(t, out, err, Destination, ErrIneligible)
	out, err = Shift(junction, dest, false, 1000, "clip")
	assertFailure(t, out, err, Input, ErrIneligible)
	assertContents(t, input, inputData)
	assertAbsent(t, dest)
	assertStages(t, dir, 0)
}

func TestWindowsRenameFailures(t *testing.T) {
	for _, name := range []string{"read-only", "share-locked"} {
		t.Run(name, func(t *testing.T) {
			dir, input, dest := fixture(t)
			writeFixture(t, dest, originalData)
			if name == "read-only" {
				if err := os.Chmod(dest, 0400); err != nil {
					t.Fatal(err)
				}
				defer os.Chmod(dest, 0600)
			} else {
				path, err := syscall.UTF16PtrFromString(dest)
				if err != nil {
					t.Fatal(err)
				}
				// Permit other readers and writers, but withhold delete sharing.
				handle, err := syscall.CreateFile(path, syscall.GENERIC_READ, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
				if err != nil {
					t.Fatal(err)
				}
				defer syscall.CloseHandle(handle)
			}
			out, err := Shift(input, dest, true, 1000, "clip")
			assertFailure(t, out, err, Publication, nil)
			var native syscall.Errno
			if !errors.As(err, &native) || (native != syscall.ERROR_ACCESS_DENIED && native != syscall.Errno(32)) {
				t.Fatalf("expected native access or sharing denial: %v", err)
			}
			assertContents(t, input, inputData)
			assertContents(t, dest, originalData)
			assertStages(t, dir, 0)
			t.Logf("native replacement failure code %d; original input and destination SHA-256 values preserved", native)
		})
	}
}

func icacls(t *testing.T, path string, args ...string) {
	t.Helper()
	cmd := exec.Command("icacls.exe", append([]string{path}, args...)...)
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("icacls %v: %v: %s", args, err, data)
	}
}

func TestWindowsACLDenial(t *testing.T) {
	for _, name := range []string{"input", "destination"} {
		t.Run(name, func(t *testing.T) {
			dir, input, dest := fixture(t)
			writeFixture(t, dest, originalData)
			path, phase := input, Input
			if name == "destination" {
				path, phase = dest, Destination
			}
			// Match the F1 deny-read fixture on a synthetic file only.
			icacls(t, path, "/inheritance:r")
			defer icacls(t, path, "/inheritance:e")
			icacls(t, path, "/deny", "*S-1-1-0:(RD)")
			defer icacls(t, path, "/remove:d", "*S-1-1-0")
			probe, err := os.Open(path)
			if err == nil {
				if err := probe.Close(); err != nil {
					t.Fatal(err)
				}
				if os.Getenv("SUBTITLE_SHIFT_HOSTED_ACL") == "1" {
					t.Skip("NOT RUN: hosted token could open the synthetic ACL-denied file; owner VM evidence required")
				}
				t.Fatal("required ACL precondition failed: the synthetic ACL-denied file could be opened")
			}
			if !errors.Is(err, os.ErrPermission) {
				t.Fatalf("ACL probe did not produce permission denial: %v", err)
			}
			out, err := Shift(input, dest, true, 1000, "clip")
			assertFailure(t, out, err, phase, os.ErrPermission)
			icacls(t, path, "/remove:d", "*S-1-1-0")
			icacls(t, path, "/inheritance:e")
			assertContents(t, input, inputData)
			assertContents(t, dest, originalData)
			assertStages(t, dir, 0)
			t.Logf("effective native ACL permission denial at %s; original input and destination SHA-256 values preserved", phase)
		})
	}
}

func savedDACL(t *testing.T, path string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "acl.txt")
	icacls(t, path, "/save", file)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if len(data)%2 != 0 {
		t.Fatal("unexpected saved ACL encoding")
	}
	chars := make([]uint16, len(data)/2)
	if _, err := binary.Decode(data, binary.LittleEndian, chars); err != nil {
		t.Fatal(err)
	}
	_, dacl, ok := strings.Cut(string(utf16.Decode(chars)), "\n")
	if !ok || !strings.HasPrefix(dacl, "D:") {
		t.Fatal("saved ACL has no DACL")
	}
	return strings.TrimSpace(dacl)
}

func TestWindowsPublishedACL(t *testing.T) {
	for _, force := range []bool{false, true} {
		dir, input, dest := fixture(t)
		// An explicit inheritable ACE on this directory makes the inheritance
		// assertion independent of the parent directory's normal permissions.
		icacls(t, dir, "/grant", "*S-1-5-11:(OI)(CI)(R)")
		var oldDACL string
		if force {
			writeFixture(t, dest, originalData)
			icacls(t, dest, "/grant", "*S-1-5-32-546:(R)")
			oldDACL = savedDACL(t, dest)
		}
		var stageDACL string
		ops := filesystemOps()
		ops.write = func(f *os.File, data []byte) (int, error) {
			stageDACL = savedDACL(t, f.Name())
			return f.Write(data)
		}
		out, err := shift(input, dest, force, 1000, "clip", ops)
		if err != nil || !out.Published {
			t.Fatalf("publication: %v", err)
		}
		found := false
		for ace := range strings.SplitSeq(stageDACL, "(") {
			fields := strings.Split(strings.TrimSuffix(ace, ")"), ";")
			if len(fields) == 6 && strings.Contains(fields[1], "ID") && (fields[5] == "AU" || fields[5] == "S-1-5-11") {
				found = true
			}
		}
		if !found {
			t.Error("stage lacks the fixture's inherited Authenticated Users ACE")
		}
		if published := savedDACL(t, dest); published != stageDACL || (force && published == oldDACL) {
			t.Error("published DACL did not retain the inherited staging DACL")
		}
		assertContents(t, dest, shiftedData)
		assertContents(t, input, inputData)
		assertStages(t, dir, 0)
		t.Logf("force=%v: published file retained staging DACL with inherited fixture ACE", force)
	}
}
