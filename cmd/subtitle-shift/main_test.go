package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/k-dawg23/subtitle-shift/internal/protectedfs"
	"github.com/k-dawg23/subtitle-shift/internal/subtitle"
)

const srt = "007\n00:00:01,000 --> 00:00:03,000\nsynthetic dialogue\nsecond line\n"
const shiftedSRT = "007\n00:00:03,000 --> 00:00:05,000\nsynthetic dialogue\nsecond line\n"
const vttHeader = "WEBVTT example\n\nSTYLE\n::cue { color: lime; }\n\nREGION\nid:top\n\nNOTE 01:30.000\nsynthetic metadata\n\n"

type commandResult struct {
	status         int
	stdout, stderr string
}

func call(args ...string) commandResult {
	var stdout, stderr bytes.Buffer
	status := run(args, &stdout, &stderr, protectedfs.Shift)
	return commandResult{status, stdout.String(), stderr.String()}
}

func requireFailure(t *testing.T, result commandResult, status int, diagnostic string) {
	t.Helper()
	if result.status != status || result.stdout != "" || !strings.Contains(result.stderr, diagnostic) {
		t.Fatalf("status = %d, stdout = %q, stderr = %q, want status %d and stderr containing %q",
			result.status, result.stdout, result.stderr, status, diagnostic)
	}
	if strings.Contains(result.stderr, "synthetic dialogue") {
		t.Fatal("diagnostic exposed subtitle dialogue")
	}
}

func requireSummary(t *testing.T, result commandResult, want string) {
	t.Helper()
	if result != (commandResult{0, want, ""}) {
		t.Fatalf("got %+v, want stdout %q, empty stderr and status 0", result, want)
	}
}

func writeFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func requireContents(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("%s: got %d bytes (SHA-256 %x), want %d bytes (SHA-256 %x)",
			path, len(got), sha256.Sum256(got), len(want), sha256.Sum256([]byte(want)))
	}
}

func requireAbsent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("%s should be absent, Lstat error = %v", path, err)
	}
}

func requireNoStage(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".subtitle-shift-") {
			t.Fatalf("stage remains: %s", entry.Name())
		}
	}
}

func TestInformationalAndUsage(t *testing.T) {
	for _, tc := range []struct {
		args []string
		text string
	}{
		{[]string{"--help"}, "Usage: subtitle-shift [options] <input-file>\n"},
		{[]string{"--version"}, "subtitle-shift dev\n"},
	} {
		var stdout, stderr bytes.Buffer
		status := run(tc.args, &stdout, &stderr, nil)
		if status != 0 || stderr.Len() != 0 || !strings.HasPrefix(stdout.String(), tc.text) {
			t.Fatalf("args %v: status %d, stdout %q, stderr %q", tc.args, status, &stdout, &stderr)
		}
	}
	for _, tc := range []struct {
		name string
		args []string
		diag string
	}{
		{"no arguments", nil, "input and --offset are required"},
		{"no input", []string{"--offset", "1s"}, "input and --offset are required"},
		{"no offset", []string{"file.srt"}, "input and --offset are required"},
		{"missing value", []string{"--offset", "--", "file.srt"}, "missing value: --offset"},
		{"bad offset", []string{"--offset", "1.0001s", "file.srt"}, "invalid offset"},
		{"duration overflow", []string{"--offset=9223372036854775808ms", "file.srt"}, "invalid offset: millisecond arithmetic overflow"},
		{"duplicate", []string{"--offset", "0", "--offset=1s", "file.srt"}, "duplicate option: --offset"},
		{"conflicting", []string{"--help", "--version"}, "must be standalone"},
		{"version with input", []string{"--version", "file.srt"}, "must be standalone"},
		{"multiple inputs", []string{"--offset", "0", "a.srt", "b.srt"}, "exactly one input"},
		{"option after input", []string{"--offset", "0", "file.srt", "--force"}, "options must precede"},
		{"dash filename without terminator", []string{"--offset", "-1s", "-file.srt"}, "unknown option"},
		{"unknown option", []string{"--unsupported"}, "unknown option"},
		{"unexpected value", []string{"--force=true"}, "unexpected option value"},
		{"unknown policy", []string{"--offset=0", "--negative-policy=ignore", "file.srt"}, "invalid negative policy"},
		{"unsupported extension", []string{"--offset=0", "file.txt"}, "unsupported input extension"},
		{"mismatched extension", []string{"--offset=0", "--output=out.srt", "file.vtt"}, "output extension must match input"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			status := run(tc.args, &stdout, &stderr, nil)
			requireFailure(t, commandResult{status, stdout.String(), stderr.String()}, 2, tc.diag)
		})
	}
}

func TestTransformations(t *testing.T) {
	overlapSRT := "99\n00:00:02,000 --> 00:00:04,000\nlater\n"
	negativeSRT := "20\n00:00:00,100 --> 00:00:01,250\nremove\n\n" + srt + "\n" + overlapSRT
	overlapVTT := "one\n00:01.000 --> 00:03.000 align:start\nsynthetic dialogue\n\n" +
		"two\n00:02.000 --> 00:04.000\nlater\n"
	vttZero := "\xef\xbb\xbfWEBVTT example\r\n\r\none\r\n00:00:01.000 --> 00:03.000 align:start\r\n<i>café</i>"
	srtZero := "\xef\xbb\xbf" + strings.ReplaceAll(strings.TrimSuffix(srt, "\n"), "\n", "\r\n")
	for _, tc := range []struct {
		name, input, output, before, after, format   string
		flags                                        []string
		offset, original, retained, clipped, removed int
	}{
		{"SRT positive and default", filepath.Join("sub", "captions.SRT"), filepath.Join("sub", "captions-shifted.SRT"),
			srt + "\n" + overlapSRT, shiftedSRT + "\n99\n00:00:04,000 --> 00:00:06,000\nlater\n", "SRT",
			[]string{"--offset", "+2s"}, 2000, 2, 2, 0, 0},
		{"SRT negative clip and renumber", "captions.srt", "out.SRT",
			negativeSRT, "1\n00:00:00,000 --> 00:00:01,750\nsynthetic dialogue\nsecond line\n\n2\n00:00:00,750 --> 00:00:02,750\nlater\n", "SRT",
			[]string{"--output=out.SRT", "--offset", "-1250ms", "--negative-policy=clip"}, -1250, 3, 2, 1, 1},
		{"WebVTT positive and hour expansion", filepath.Join("sub", "captions.VTT"), "out.vtt",
			vttHeader + "one\n59:58.125 --> 59:59.125 align:start\nsynthetic dialogue\n", vttHeader + "one\n59:59.625 --> 01:00:00.625 align:start\nsynthetic dialogue\n", "WebVTT",
			[]string{"--offset=1.5s", "--output", "out.vtt"}, 1500, 1, 1, 0, 0},
		{"WebVTT negative and overlaps", "-captions.vtt", "-captions-shifted.vtt",
			vttHeader + "discard\n00:00.100 --> 00:01.500\nremove\n\n" + overlapVTT,
			vttHeader + "one\n00:00.000 --> 00:01.500 align:start\nsynthetic dialogue\n\n" + "two\n00:00.500 --> 00:02.500\nlater\n", "WebVTT",
			[]string{"--offset=-1.5s", "--"}, -1500, 3, 2, 1, 1},
		{"SRT zero", "captions.srt", "captions-shifted.srt", srtZero, srtZero, "SRT",
			[]string{"--offset", "0"}, 0, 1, 1, 0, 0},
		{"WebVTT zero", "captions.vtt", "captions-shifted.vtt", vttZero, vttZero, "WebVTT",
			[]string{"--offset", "-0ms"}, 0, 1, 1, 0, 0},
		{"WebVTT cue-free input", "captions.vtt", "captions-shifted.vtt", "WEBVTT\n", "WEBVTT\n", "WebVTT",
			[]string{"--offset", "1s"}, 1000, 0, 0, 0, 0},
		{"WebVTT removes all", "captions.vtt", "captions-shifted.vtt", "WEBVTT\n\n" + overlapVTT, "WEBVTT\n", "WebVTT",
			[]string{"--offset=-4s"}, -4000, 2, 0, 0, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			if err := os.Mkdir("sub", 0700); err != nil {
				t.Fatal(err)
			}
			writeFixture(t, tc.input, tc.before)
			result := call(append(tc.flags, tc.input)...)
			requireSummary(t, result, fmt.Sprintf(
				"Input: %q\nOutput: %q\nFormat: %s\nOffset: %d ms\nInput cues: %d\nRetained cues: %d\nClipped cues: %d\nRemoved cues: %d\n",
				tc.input, tc.output, tc.format, tc.offset, tc.original, tc.retained, tc.clipped, tc.removed))
			requireContents(t, tc.output, tc.after)
			requireContents(t, tc.input, tc.before)
			requireNoStage(t, filepath.Dir(tc.output))
		})
	}
}

func TestProcessingFailures(t *testing.T) {
	for _, tc := range []struct {
		name, ext, data, offset, policy, diag string
	}{
		{"invalid UTF-8", ".srt", srt + "\xff", "0", "clip", "invalid UTF-8"},
		{"malformed SRT", ".srt", strings.Replace(srt, ",000", ",9999", 1), "0", "clip", "line 2: invalid cue start timestamp"},
		{"unsupported SRT", ".srt", strings.Replace(srt, "03,000", "03,000 X1:6", 1), "0", "clip", "unsupported SRT timing extension"},
		{"unsupported WebVTT", ".vtt", "WEBVTT\n\n00:01.000 --> 00:03.000\nsynthetic dialogue <00:02.000>\n",
			"0", "clip", "inline timestamp"},
		{"content mismatch", ".vtt", srt, "0", "clip", "invalid WEBVTT header"},
		{"mixed line endings", ".srt", strings.Replace(srt, "\n", "\r\n", 1), "0", "clip", "mixed line endings"},
		{"negative endpoint", ".srt", srt, "-1001ms", "error", "cue 1 (line 1): negative timestamp"},
		{"endpoint addition overflow", ".srt", srt, "9223372036854775807ms", "clip", "overflow"},
		{"above timestamp limit", ".srt", srt, "100h", "clip", "timestamp exceeds supported range"},
		{"originally cue-free SRT", ".srt", "\n\n", "0", "clip", "SRT has no cues"},
		{"all cues removed", ".srt", srt, "-3s", "clip", "adjustment removes all SRT cues"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			input, output := "input"+tc.ext, "output"+tc.ext
			writeFixture(t, input, tc.data)
			args := []string{"--offset=" + tc.offset, "--negative-policy=" + tc.policy, "--output=" + output, "--force", input}
			requireFailure(t, call(args...), 1, tc.diag)
			requireAbsent(t, output)
			writeFixture(t, output, "old destination")
			requireFailure(t, call(args...), 1, tc.diag)
			requireContents(t, output, "old destination")
			requireContents(t, input, tc.data)
			requireNoStage(t, ".")
		})
	}
}

func TestInputByteLimit(t *testing.T) {
	t.Chdir(t.TempDir())
	prefix := "5\n00:00:01,000 --> 00:00:03,000\n"
	exact := prefix + strings.Repeat("x", subtitle.MaxInputBytes-len(prefix))
	writeFixture(t, "input.srt", exact)
	requireSummary(t, call("--offset=0", "input.srt"),
		"Input: \"input.srt\"\nOutput: \"input-shifted.srt\"\nFormat: SRT\nOffset: 0 ms\nInput cues: 1\nRetained cues: 1\nClipped cues: 0\nRemoved cues: 0\n")
	requireContents(t, "input-shifted.srt", exact)
	writeFixture(t, "input.srt", exact+"x")
	requireFailure(t, call("--offset=0", "--force", "input.srt"), 1, "input exceeds 16 MiB")
	requireContents(t, "input-shifted.srt", exact)
	requireContents(t, "input.srt", exact+"x")
	requireNoStage(t, ".")
}

func TestFilesystemProtection(t *testing.T) {
	for _, tc := range []struct {
		name, diagnostic string
		setup            func(*testing.T)
		output           string
		check            func(*testing.T)
	}{
		{"direct alias", "destination refers to the input file", nil, "input.srt", nil},
		{"hard-link alias", "destination refers to the input file", func(t *testing.T) {
			if err := os.Link("input.srt", "link.srt"); err != nil {
				t.Fatal(err)
			}
		}, "link.srt", func(t *testing.T) { requireContents(t, "link.srt", srt) }},
		{"symlink alias", "not an eligible regular file", func(t *testing.T) {
			if err := os.Symlink("input.srt", "link.srt"); err != nil {
				if runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(1314)) {
					t.Skipf("NOT RUN: native symlink creation unavailable: %v", err)
				}
				t.Fatal(err)
			}
		}, "link.srt", func(t *testing.T) {
			if target, err := os.Readlink("link.srt"); err != nil || target != "input.srt" {
				t.Fatalf("symlink target = %q, error = %v", target, err)
			}
		}},
		{"directory destination", "not an eligible regular file", func(t *testing.T) {
			if err := os.Mkdir("out.srt", 0700); err != nil {
				t.Fatal(err)
			}
		}, "out.srt", func(t *testing.T) {
			if info, err := os.Stat("out.srt"); err != nil || !info.IsDir() {
				t.Fatalf("destination directory changed: %v", err)
			}
		}},
		{"missing parent", "missing", nil, filepath.Join("missing", "out.srt"), func(t *testing.T) {
			requireAbsent(t, "missing")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			writeFixture(t, "input.srt", srt)
			if tc.setup != nil {
				tc.setup(t)
			}
			requireFailure(t, call("--offset=2s", "--force", "--output="+tc.output, "input.srt"), 1, tc.diagnostic)
			requireContents(t, "input.srt", srt)
			if tc.check != nil {
				tc.check(t)
			}
			requireNoStage(t, ".")
		})
	}
	t.Run("missing input", func(t *testing.T) {
		t.Chdir(t.TempDir())
		requireFailure(t, call("--offset=0", "missing.srt"), 1, "input: \"")
		requireAbsent(t, "missing-shifted.srt")
		requireNoStage(t, ".")
	})
	t.Run("no force and eligible replacement", func(t *testing.T) {
		t.Chdir(t.TempDir())
		writeFixture(t, "input.srt", srt)
		writeFixture(t, "input-shifted.srt", "old destination")
		requireFailure(t, call("--offset=2s", "input.srt"), 1, "Use --force")
		requireContents(t, "input-shifted.srt", "old destination")
		requireSummary(t, call("--offset=2s", "--force", "input.srt"),
			"Input: \"input.srt\"\nOutput: \"input-shifted.srt\"\nFormat: SRT\nOffset: 2000 ms\nInput cues: 1\nRetained cues: 1\nClipped cues: 0\nRemoved cues: 0\n")
		requireContents(t, "input-shifted.srt", shiftedSRT)
		requireContents(t, "input.srt", srt)
		requireNoStage(t, ".")
	})
}

func TestPublicationOutcomeDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name, diagnostic string
		published        bool
		err              error
	}{
		{"publication failure", "subtitle-shift: publication: denied\n", false,
			&protectedfs.Error{Phase: protectedfs.Publication, Err: errors.New("denied")}},
		{"publication and cleanup failure", "subtitle-shift: publication: denied\nstage cleanup: denied\n", false,
			errors.Join(&protectedfs.Error{Phase: protectedfs.Publication, Err: errors.New("denied")},
				&protectedfs.Error{Phase: protectedfs.Cleanup, Err: errors.New("denied")})},
		{"published with cleanup failure", "subtitle-shift: output published to \"input-shifted.srt\", but stage cleanup: denied\n", true,
			&protectedfs.Error{Phase: protectedfs.Cleanup, Err: errors.New("denied")}},
		{"missing publication confirmation", "subtitle-shift: publication did not complete\n", false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			shift := func(string, string, bool, int64, string) (protectedfs.Outcome, error) {
				return protectedfs.Outcome{Published: tc.published}, tc.err
			}
			status := run([]string{"--offset=0", "input.srt"}, &stdout, &stderr, shift)
			if result := (commandResult{status, stdout.String(), stderr.String()}); result != (commandResult{1, "", tc.diagnostic}) {
				t.Fatalf("got %+v, want status 1, empty stdout and stderr %q", result, tc.diagnostic)
			}
		})
	}
}

type brokenOutput struct{}

func (brokenOutput) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestOutputWriteFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFixture(t, "input.srt", srt)
	var stderr bytes.Buffer
	status := run([]string{"--offset=2s", "input.srt"}, brokenOutput{}, &stderr, protectedfs.Shift)
	if status != 1 || !strings.Contains(stderr.String(), "output published to \"input-shifted.srt\", but writing the summary failed") {
		t.Fatalf("status = %d, stderr = %q", status, &stderr)
	}
	requireContents(t, "input-shifted.srt", shiftedSRT)
	requireContents(t, "input.srt", srt)
	requireNoStage(t, ".")
}

func TestExecutable(t *testing.T) {
	buildDir := os.Getenv("SUBTITLE_SHIFT_CI_BINARY_DIR")
	suffix := ""
	goTool := filepath.Join(runtime.GOROOT(), "bin", "go")
	if runtime.GOOS == "windows" {
		suffix = ".exe"
		goTool += ".exe"
	}
	program := filepath.Join(buildDir, "subtitle-shift"+suffix)
	if buildDir == "" {
		program = filepath.Join(t.TempDir(), "subtitle-shift"+suffix)
		build := exec.Command(goTool, "build", "-trimpath", "-o", program, ".")
		build.Env = append(os.Environ(), "GOTOOLCHAIN=local", "CGO_ENABLED=0")
		if output, err := build.CombinedOutput(); err != nil {
			t.Fatalf("build: %v\n%s", err, output)
		}
	}
	dir := t.TempDir()
	invoke := func(t *testing.T, executable string, args ...string) commandResult {
		t.Helper()
		var stdout, stderr bytes.Buffer
		cmd := exec.Command(executable, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "PATH="+dir)
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		status := 0
		if err := cmd.Run(); err != nil {
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				t.Fatal(err)
			}
			status = exit.ExitCode()
		}
		return commandResult{status, stdout.String(), stderr.String()}
	}

	if buildDir != "" {
		stamped := filepath.Join(buildDir, "subtitle-shift-stamped"+suffix)
		t.Run("native executable architecture and build metadata", func(t *testing.T) {
			requireNativeBuild(t, program, os.Getenv("GITHUB_SHA"))
			requireNativeBuild(t, stamped, os.Getenv("GITHUB_SHA"))
		})
		t.Run("temporary linker-injected version", func(t *testing.T) {
			requireSummary(t, invoke(t, stamped, "--version"), "subtitle-shift v0.0.0-ci-test\n")
		})
	}
	t.Run("help version usage and missing input", func(t *testing.T) {
		requireSummary(t, invoke(t, program, "--version"), "subtitle-shift dev\n")
		help := invoke(t, program, "--help")
		if help.status != 0 || help.stderr != "" || !strings.Contains(help.stdout, "Exit codes: 0 success") {
			t.Fatalf("help: %+v", help)
		}
		requireFailure(t, invoke(t, program, "--offset=2s", "missing.srt"), 1, "missing.srt")
		requireFailure(t, invoke(t, program, "--unknown"), 2, "unknown option")
		requireAbsent(t, filepath.Join(dir, "missing-shifted.srt"))
		requireNoStage(t, dir)
	})
	t.Run("positive SRT default path and publication protections", func(t *testing.T) {
		const input = "-captions file.srt"
		const output = "-captions file-shifted.srt"
		writeFixture(t, filepath.Join(dir, input), srt)
		requireSummary(t, invoke(t, program, "--offset", "+2s", "--", input),
			"Input: \"-captions file.srt\"\nOutput: \"-captions file-shifted.srt\"\nFormat: SRT\nOffset: 2000 ms\nInput cues: 1\nRetained cues: 1\nClipped cues: 0\nRemoved cues: 0\n")
		requireContents(t, filepath.Join(dir, output), shiftedSRT)
		requireNoStage(t, dir)

		requireFailure(t, invoke(t, program, "--offset=0", "--", input), 1, "Use --force")
		requireContents(t, filepath.Join(dir, output), shiftedSRT)
		requireFailure(t, invoke(t, program, "--offset=-2s", "--negative-policy=error", "--force", "--", input), 1, "negative timestamp")
		requireContents(t, filepath.Join(dir, output), shiftedSRT)
		requireFailure(t, invoke(t, program, "--offset=-2s", "--negative-policy=error", "--output=absent.srt", "--", input), 1, "negative timestamp")
		requireAbsent(t, filepath.Join(dir, "absent.srt"))
		requireNoStage(t, dir)

		requireSummary(t, invoke(t, program, "--offset=0", "--force", "--", input),
			"Input: \"-captions file.srt\"\nOutput: \"-captions file-shifted.srt\"\nFormat: SRT\nOffset: 0 ms\nInput cues: 1\nRetained cues: 1\nClipped cues: 0\nRemoved cues: 0\n")
		requireContents(t, filepath.Join(dir, output), srt)
		requireFailure(t, invoke(t, program, "--offset=2s", "--force", "--output=./"+input, "--", input), 1, "destination refers to the input file")
		requireContents(t, filepath.Join(dir, input), srt)
		requireContents(t, filepath.Join(dir, output), srt)
		requireNoStage(t, dir)
	})
	t.Run("negative WebVTT explicit path and metadata", func(t *testing.T) {
		before := vttHeader + "discard\n00:00.100 --> 00:01.500\nremove\n\n" +
			"one\n00:01.000 --> 00:03.000 align:start\nsynthetic dialogue\n\n" +
			"two\n00:02.000 --> 00:04.000\nlater\n"
		after := vttHeader + "one\n00:00.000 --> 00:01.500 align:start\nsynthetic dialogue\n\n" +
			"two\n00:00.500 --> 00:02.500\nlater\n"
		writeFixture(t, filepath.Join(dir, "captions.vtt"), before)
		requireSummary(t, invoke(t, program, "--offset", "-1.5s", "--output", "corrected file.vtt", "captions.vtt"),
			"Input: \"captions.vtt\"\nOutput: \"corrected file.vtt\"\nFormat: WebVTT\nOffset: -1500 ms\nInput cues: 3\nRetained cues: 2\nClipped cues: 1\nRemoved cues: 1\n")
		requireContents(t, filepath.Join(dir, "corrected file.vtt"), after)
		requireContents(t, filepath.Join(dir, "captions.vtt"), before)
		requireAbsent(t, filepath.Join(dir, "captions-shifted.vtt"))
		requireNoStage(t, dir)
	})
}
