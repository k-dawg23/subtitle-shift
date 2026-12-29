package main

import (
	"debug/buildinfo"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"path/filepath"
	"runtime"
	"testing"
)

func requireNativeBuild(t *testing.T, path, revision string) {
	t.Helper()
	if len(revision) != 40 {
		t.Fatalf("expected a full source revision, got %q", revision)
	}
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const command = "github.com/k-dawg23/subtitle-shift/cmd/subtitle-shift"
	if info.GoVersion != "go1.27.4" || info.Path != command {
		t.Fatalf("unexpected build identity: %s %s", info.GoVersion, info.Path)
	}
	settings := make(map[string]string, len(info.Settings))
	for _, setting := range info.Settings {
		settings[setting.Key] = setting.Value
	}
	for _, check := range []struct{ key, want string }{
		{"GOOS", runtime.GOOS},
		{"GOARCH", runtime.GOARCH},
		{"CGO_ENABLED", "0"},
		{"-trimpath", "true"},
		{"vcs", "git"},
		{"vcs.revision", revision},
		{"vcs.modified", "false"},
	} {
		if got := settings[check.key]; got != check.want {
			t.Fatalf("%s: %s = %q, want %q", filepath.Base(path), check.key, got, check.want)
		}
	}

	var architecture string
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "linux/amd64":
		f, err := elf.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if f.Class != elf.ELFCLASS64 || f.Machine != elf.EM_X86_64 {
			t.Fatalf("unexpected ELF architecture: %s %s", f.Class, f.Machine)
		}
		architecture = "ELF64 amd64"
	case "windows/amd64":
		f, err := pe.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, ok := f.OptionalHeader.(*pe.OptionalHeader64); !ok || f.Machine != pe.IMAGE_FILE_MACHINE_AMD64 {
			t.Fatalf("unexpected PE format or architecture: %T %#x", f.OptionalHeader, f.Machine)
		}
		architecture = "PE32+ amd64"
	case "darwin/arm64":
		f, err := macho.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if f.Magic != macho.Magic64 || f.Cpu != macho.CpuArm64 {
			t.Fatalf("unexpected Mach-O format or architecture: %#x %s", f.Magic, f.Cpu)
		}
		architecture = "Mach-O arm64"
	default:
		t.Fatalf("unexpected native platform: %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	t.Logf("%s: %s, %s, revision %s, vcs.modified=false, CGO_ENABLED=0, trimpath", filepath.Base(path), architecture, info.GoVersion, revision)
}
