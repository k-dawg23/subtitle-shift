//go:build linux || darwin

package protectedfs

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func missingSymlinkPrivilege(error) bool { return false }

func TestNativeFIFO(t *testing.T) {
	dir, input, dest := fixture(t)
	fifo := filepath.Join(dir, "fifo.srt")
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	out, err := Shift(fifo, dest, false, 1000, "clip")
	assertFailure(t, out, err, Input, ErrIneligible)
	out, err = Shift(input, fifo, true, 1000, "clip")
	assertFailure(t, out, err, Destination, ErrIneligible)
	info, err := os.Lstat(fifo)
	if err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		t.Fatalf("FIFO changed: %v", err)
	}
	assertAbsent(t, dest)
	assertContents(t, input, inputData)
	assertStages(t, dir, 0)
}

func TestNativePermissionDenial(t *testing.T) {
	for _, name := range []string{"input", "destination", "stage directory"} {
		t.Run(name, func(t *testing.T) {
			dir, input, dest := fixture(t)
			writeFixture(t, dest, originalData)
			path, mode, restore, phase := input, os.FileMode(0), os.FileMode(0600), Input
			switch name {
			case "destination":
				path, phase = dest, Destination
			case "stage directory":
				path, mode, restore, phase = dir, 0500, 0700, Stage
			}
			if err := os.Chmod(path, mode); err != nil {
				t.Fatal(err)
			}
			defer os.Chmod(path, restore)
			if name == "stage directory" {
				probe, err := os.CreateTemp(path, "permission-probe-")
				if err == nil {
					if err := errors.Join(probe.Close(), os.Remove(probe.Name())); err != nil {
						t.Fatal(err)
					}
					t.Skipf("NOT RUN: effective UID %d can create files in the mode-0500 test directory", os.Geteuid())
				}
				if !errors.Is(err, os.ErrPermission) {
					t.Fatal(err)
				}
			} else {
				probe, err := os.Open(path)
				if err == nil {
					if err := probe.Close(); err != nil {
						t.Fatal(err)
					}
					t.Skipf("NOT RUN: effective UID %d can open the mode-0000 test file", os.Geteuid())
				}
				if !errors.Is(err, os.ErrPermission) {
					t.Fatal(err)
				}
			}
			out, err := Shift(input, dest, true, 1000, "clip")
			assertFailure(t, out, err, phase, os.ErrPermission)
			if err := os.Chmod(path, restore); err != nil {
				t.Fatal(err)
			}
			assertContents(t, input, inputData)
			assertContents(t, dest, originalData)
			assertStages(t, dir, 0)
			t.Logf("native permission denial at %s; original input and destination SHA-256 values preserved", phase)
		})
	}
}

func TestStageInResolvedDestinationDirectory(t *testing.T) {
	dir, input, _ := fixture(t)
	actual := filepath.Join(dir, "actual")
	if err := os.MkdirAll(filepath.Join(actual, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(dir, "alias")
	symlink(t, filepath.Join(actual, "sub"), alias)
	dest := alias + "/../output.srt"
	out, err := Shift(input, dest, false, 1000, "clip")
	if err != nil || !out.Published {
		t.Fatalf("resolved parent publication: %v", err)
	}
	assertContents(t, filepath.Join(actual, "output.srt"), shiftedData)
	assertAbsent(t, filepath.Join(dir, "output.srt"))
	assertStages(t, actual, 0)
}

func TestNativeRenameFailure(t *testing.T) {
	dir, input, dest := fixture(t)
	writeFixture(t, dest, originalData)
	ops := filesystemOps()
	ops.rename = func(stage, dest string) error {
		if err := os.Chmod(dir, 0500); err != nil {
			t.Fatal(err)
		}
		err := os.Rename(stage, dest)
		if restoreErr := os.Chmod(dir, 0700); restoreErr != nil {
			t.Fatal(restoreErr)
		}
		return err
	}
	// Establish an effective write denial before staging, then restore the
	// directory for production setup. The rename hook reinstates the denial.
	if err := os.Chmod(dir, 0500); err != nil {
		t.Fatal(err)
	}
	probe, err := os.CreateTemp(dir, "permission-probe-")
	if restoreErr := os.Chmod(dir, 0700); restoreErr != nil {
		t.Fatal(restoreErr)
	}
	if err == nil {
		if err := errors.Join(probe.Close(), os.Remove(probe.Name())); err != nil {
			t.Fatal(err)
		}
		t.Skipf("NOT RUN: effective UID %d can create files in the mode-0500 test directory", os.Geteuid())
	}
	if !errors.Is(err, os.ErrPermission) {
		t.Fatal(err)
	}
	out, err := shift(input, dest, true, 1000, "clip", ops)
	assertFailure(t, out, err, Publication, os.ErrPermission)
	assertContents(t, input, inputData)
	assertContents(t, dest, originalData)
	assertStages(t, dir, 0)
	t.Log("native rename denied in mode-0500 directory; original input and destination SHA-256 values preserved")
}

func TestPublishedMode(t *testing.T) {
	for _, force := range []bool{false, true} {
		dir, input, dest := fixture(t)
		if force {
			writeFixture(t, dest, originalData)
			if err := os.Chmod(dest, 0644); err != nil {
				t.Fatal(err)
			}
		}
		ops := filesystemOps()
		var stageMode os.FileMode
		ops.write = func(f *os.File, data []byte) (int, error) {
			info, err := f.Stat()
			if err != nil {
				return 0, err
			}
			stageMode = info.Mode().Perm()
			return f.Write(data)
		}
		out, err := shift(input, dest, force, 1000, "clip", ops)
		if err != nil || !out.Published {
			t.Fatalf("publication: %v", err)
		}
		info, err := os.Stat(dest)
		if err != nil {
			t.Fatal(err)
		}
		if stageMode&^0600 != 0 || info.Mode().Perm() != stageMode {
			t.Errorf("stage mode %04o, published mode %04o; want restricted stage mode on output", stageMode, info.Mode().Perm())
		}
		assertContents(t, dest, shiftedData)
		assertStages(t, dir, 0)
		t.Logf("force=%v: stage and output mode %04o", force, stageMode)
	}
}
