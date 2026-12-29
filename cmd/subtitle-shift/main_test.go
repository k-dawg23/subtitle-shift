package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"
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
	if strings.Contains(result.stderr, "synthetic dialogue") || strings.Contains(result.stderr, "Completed successfully") {
		t.Fatal("failure displayed subtitle dialogue or a success heading")
	}
}

func requireSummary(t *testing.T, result commandResult, want string) {
	t.Helper()
	if result != (commandResult{0, want, ""}) {
		t.Fatalf("got %+v, want stdout %q, empty stderr and status 0", result, want)
	}
}

const oneShortened = "\n1 of the 2 entries kept was shortened because it would\nhave started before the beginning of the video.\n"
const oneRemoved = "\n1 entry was removed because it would have finished\nbefore or exactly when the video begins.\n"
const twoRemoved = "\n2 entries were removed because they would have finished\nbefore or exactly when the video begins.\n"
const emptyVTT = "\nThe WebVTT output is valid and contains no subtitle entries.\n"
const noEntriesToAdjust = "\n  No subtitle entries were present to adjust."
const allRemovedVTT = `
All subtitle entries have been removed by the timing adjustment.
The output is a valid WebVTT file, but no subtitles will be
displayed during video playback when using this file.
`
const identicalCopy = "No timing change (0 ms). The output is an identical copy."

func expectedSummary(input, output, format, adjustment string, total, kept, shortened, removed int, explanations string) string {
	return fmt.Sprintf(`Subtitle Shift - Completed successfully

Files
  Original file: %q
  Output file:   %q
  Format:        %s
  Output saved.

Timing adjustment
  %s

Results
  Total entries in original file: %d
  Entries kept:                   %d
  Entries shortened:              %d
  Entries removed:                %d
%s
The original file was not changed.
`, input, output, format, adjustment, total, kept, shortened, removed, explanations)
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
		{[]string{"--help"}, "Subtitle Shift - Move subtitles earlier or later in a video.\n"},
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
		{"no arguments", nil, "An input file and --offset are required"},
		{"no input", []string{"--offset", "1s"}, "An input file and --offset are required"},
		{"no offset", []string{"file.srt"}, "An input file and --offset are required"},
		{"empty filename", []string{"--offset=0", ""}, "The input filename must not be empty"},
		{"misplaced terminator", []string{"--offset=0", "file.srt", "--"}, "The -- terminator must precede the input"},
		{"empty value", []string{"--output=", "--offset=0", "file.srt"}, "Option --output requires a value"},
		{"missing value", []string{"--offset", "--", "file.srt"}, "Option --offset requires a value"},
		{"bad offset", []string{"--offset", "1.0001s", "file.srt"}, "Invalid timing adjustment."},
		{"duration overflow", []string{"--offset=9223372036854775808ms", "file.srt"}, "Timing adjustment is outside the supported range."},
		{"duplicate", []string{"--offset", "0", "--offset=1s", "file.srt"}, "Option --offset can only be supplied once"},
		{"conflicting", []string{"--help", "--version"}, "Use --help or --version on its own"},
		{"version with input", []string{"--version", "file.srt"}, "Use --help or --version on its own"},
		{"multiple inputs", []string{"--offset", "0", "a.srt", "b.srt"}, "Exactly one input file is required"},
		{"option after input", []string{"--offset", "0", "file.srt", "--force"}, "Options must precede"},
		{"dash filename without terminator", []string{"--offset", "-1s", "-file.srt"}, "Unknown option"},
		{"Unknown option", []string{"--unsupported"}, "Unknown option"},
		{"unexpected value", []string{"--force=true"}, "Option --force does not take a value"},
		{"unknown policy", []string{"--offset=0", "--negative-policy=ignore", "file.srt"}, "Use clip or error for --negative-policy"},
		{"unsupported extension", []string{"--offset=0", "file.txt"}, "The input file must have a .srt or .vtt extension"},
		{"mismatched extension", []string{"--offset=0", "--output=out.srt", "file.vtt"}, "The output extension must match the input extension"},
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
		name, input, output, before, after, format string
		flags                                      []string
		adjustment                                 string
		original, retained, clipped, removed       int
		explanations                               string
	}{
		{"SRT positive and default", filepath.Join("sub", "captions.SRT"), filepath.Join("sub", "captions-shifted.SRT"),
			srt + "\n" + overlapSRT, shiftedSRT + "\n99\n00:00:04,000 --> 00:00:06,000\nlater\n", "SRT",
			[]string{"--offset", "+2s"}, "Subtitles moved 2 seconds later (+2000 ms).", 2, 2, 0, 0, ""},
		{"SRT negative clip and renumber", "captions.srt", "out.SRT",
			negativeSRT, "1\n00:00:00,000 --> 00:00:01,750\nsynthetic dialogue\nsecond line\n\n2\n00:00:00,750 --> 00:00:02,750\nlater\n", "SRT",
			[]string{"--output=out.SRT", "--offset", "-1250ms", "--negative-policy=clip"}, "Subtitles moved 1.25 seconds earlier (-1250 ms).", 3, 2, 1, 1, oneShortened + oneRemoved},
		{"WebVTT positive and hour expansion", filepath.Join("sub", "captions.VTT"), "out.vtt",
			vttHeader + "one\n59:58.125 --> 59:59.125 align:start\nsynthetic dialogue\n", vttHeader + "one\n59:59.625 --> 01:00:00.625 align:start\nsynthetic dialogue\n", "WebVTT",
			[]string{"--offset=1.5s", "--output", "out.vtt"}, "Subtitles moved 1.5 seconds later (+1500 ms).", 1, 1, 0, 0, ""},
		{"WebVTT negative and overlaps", "-captions.vtt", "-captions-shifted.vtt",
			vttHeader + "discard\n00:00.100 --> 00:01.500\nremove\n\n" + overlapVTT,
			vttHeader + "one\n00:00.000 --> 00:01.500 align:start\nsynthetic dialogue\n\n" + "two\n00:00.500 --> 00:02.500\nlater\n", "WebVTT",
			[]string{"--offset=-1.5s", "--"}, "Subtitles moved 1.5 seconds earlier (-1500 ms).", 3, 2, 1, 1, oneShortened + oneRemoved},
		{"SRT zero", "captions.srt", "captions-shifted.srt", srtZero, srtZero, "SRT",
			[]string{"--offset", "0"}, identicalCopy, 1, 1, 0, 0, ""},
		{"WebVTT zero", "captions.vtt", "captions-shifted.vtt", vttZero, vttZero, "WebVTT",
			[]string{"--offset", "-0ms"}, identicalCopy, 1, 1, 0, 0, ""},
		{"WebVTT cue-free negative", "captions.vtt", "captions-shifted.vtt", vttHeader, vttHeader, "WebVTT",
			[]string{"--offset=-3s"}, "Requested adjustment: 3 seconds earlier (-3000 ms)." + noEntriesToAdjust, 0, 0, 0, 0, emptyVTT},
		{"WebVTT cue-free positive", "captions.vtt", "captions-shifted.vtt", vttHeader, vttHeader, "WebVTT",
			[]string{"--offset=+2s"}, "Requested adjustment: 2 seconds later (+2000 ms)." + noEntriesToAdjust, 0, 0, 0, 0, emptyVTT},
		{"WebVTT cue-free zero", "captions.vtt", "captions-shifted.vtt", "WEBVTT\n", "WEBVTT\n", "WebVTT",
			[]string{"--offset=0"}, "Requested adjustment: no timing change (0 ms)." + noEntriesToAdjust, 0, 0, 0, 0, emptyVTT},
		{"WebVTT removes all", "captions.vtt", "captions-shifted.vtt", "WEBVTT\n\n" + overlapVTT, "WEBVTT\n", "WebVTT",
			[]string{"--offset=-4s"}, "Subtitles moved 4 seconds earlier (-4000 ms).", 2, 0, 0, 2, twoRemoved + allRemovedVTT},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			if err := os.Mkdir("sub", 0700); err != nil {
				t.Fatal(err)
			}
			writeFixture(t, tc.input, tc.before)
			result := call(append(tc.flags, tc.input)...)
			requireSummary(t, result, expectedSummary(tc.input, tc.output, tc.format, tc.adjustment,
				tc.original, tc.retained, tc.clipped, tc.removed, tc.explanations))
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
		{"empty file", ".srt", "", "0", "clip", "empty input"},
		{"standalone CR", ".srt", srt + "\r", "0", "clip", "standalone carriage return"},
		{"invalid UTF-8", ".srt", srt + "\xff", "0", "clip", "invalid UTF-8"},
		{"malformed SRT", ".srt", strings.Replace(srt, ",000", ",9999", 1), "0", "clip", "entry 1, line 2: invalid cue start timestamp"},
		{"unsupported SRT", ".srt", strings.Replace(srt, "03,000", "03,000 X1:6", 1), "0", "clip", "unsupported SRT timing extension"},
		{"unsupported WebVTT", ".vtt", "WEBVTT\n\n00:01.000 --> 00:03.000\nsynthetic dialogue <00:02.000>\n",
			"0", "clip", "inline timestamp"},
		{"content mismatch", ".vtt", srt, "0", "clip", "invalid WEBVTT header"},
		{"mixed line endings", ".srt", strings.Replace(srt, "\n", "\r\n", 1), "0", "clip", "mixed line endings"},
		{"negative endpoint", ".srt", srt, "-1001ms", "error", "entry 1 (line 1) would have a time before zero"},
		{"endpoint addition overflow", ".srt", srt, "9223372036854775807ms", "clip", "outside the signed millisecond range"},
		{"above timestamp limit", ".srt", srt, "100h", "clip", "beyond 99 hours, 59 minutes, 59.999 seconds"},
		{"originally cue-free SRT", ".srt", "\n\n", "0", "clip", "must contain at least one subtitle entry"},
		{"all cues removed", ".srt", srt, "-3s", "clip", "This adjustment would remove every SRT entry"},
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
		expectedSummary("input.srt", "input-shifted.srt", "SRT", identicalCopy, 1, 1, 0, 0, ""))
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
		{"direct alias", "refers to the original input file", nil, "input.srt", nil},
		{"hard-link alias", "refers to the original input file", func(t *testing.T) {
			if err := os.Link("input.srt", "link.srt"); err != nil {
				t.Fatal(err)
			}
		}, "link.srt", func(t *testing.T) { requireContents(t, "link.srt", srt) }},
		{"symlink alias", "Symbolic links and other unsupported output file types are rejected.", func(t *testing.T) {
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
		{"directory destination", "Symbolic links and other unsupported output file types are rejected.", func(t *testing.T) {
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
			unforced := call("--offset=2s", "--output="+tc.output, "input.srt")
			requireFailure(t, unforced, 1, tc.diagnostic)
			if strings.Contains(unforced.stderr, "use --force to overwrite") {
				t.Fatal("ineligible output received overwrite guidance")
			}
			requireContents(t, "input.srt", srt)
			if tc.check != nil {
				tc.check(t)
			}
			requireNoStage(t, ".")
		})
	}
	t.Run("missing input", func(t *testing.T) {
		t.Chdir(t.TempDir())
		requireFailure(t, call("--offset=0", "missing.srt"), 1, "Cannot read original file \"missing.srt\"")
		requireAbsent(t, "missing-shifted.srt")
		requireNoStage(t, ".")
	})
	t.Run("no force and eligible replacement", func(t *testing.T) {
		t.Chdir(t.TempDir())
		writeFixture(t, "input.srt", srt)
		writeFixture(t, "input-shifted.srt", "old destination")
		requireFailure(t, call("--offset=2s", "input.srt"), 1,
			"subtitle-shift: Output file \"input-shifted.srt\" already exists.\n\nChoose a different output filename using --output,\nor use --force to overwrite the existing output file.\n")
		requireContents(t, "input-shifted.srt", "old destination")
		requireSummary(t, call("--offset=2s", "--force", "input.srt"),
			expectedSummary("input.srt", "input-shifted.srt", "SRT", "Subtitles moved 2 seconds later (+2000 ms).", 1, 1, 0, 0, ""))
		requireContents(t, "input-shifted.srt", shiftedSRT)
		requireContents(t, "input.srt", srt)
		requireNoStage(t, ".")
	})
}

func TestPublicationOutcomeDiagnostics(t *testing.T) {
	const saveFailure = "Could not save output file \"input-shifted.srt\": publication denied.\n\nCheck available space and access, then try again."
	const cleanupFailure = "Could not remove temporary file \".subtitle-shift-test\": cleanup denied. It may remain."
	saveErr := &protectedfs.Error{Phase: protectedfs.Publication, Err: errors.New("publication denied")}
	cleanupErr := &protectedfs.Error{Phase: protectedfs.Cleanup, Err: &os.PathError{
		Op: "remove", Path: ".subtitle-shift-test", Err: errors.New("cleanup denied"),
	}}
	for _, tc := range []struct {
		name, diagnostic string
		published        bool
		err              error
	}{
		{"publication failure", saveFailure, false, saveErr},
		{"publication and cleanup failure", saveFailure + "\n\n" + cleanupFailure, false, errors.Join(saveErr, cleanupErr)},
		{"published with cleanup failure", "Output was saved to \"input-shifted.srt\", but the operation did not finish successfully.\n\n" + cleanupFailure, true, cleanupErr},
		{"missing publication confirmation", "Output publication did not complete.", false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			shift := func(string, string, bool, int64, string) (protectedfs.Outcome, error) {
				return protectedfs.Outcome{Published: tc.published}, tc.err
			}
			status := run([]string{"--offset=0", "input.srt"}, &stdout, &stderr, shift)
			want := commandResult{1, "", "subtitle-shift: " + tc.diagnostic + "\n"}
			if got := (commandResult{status, stdout.String(), stderr.String()}); got != want {
				t.Fatalf("got %+v, want %+v", got, want)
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
	if status != 1 || !strings.Contains(stderr.String(), "Output was saved to \"input-shifted.srt\", but the summary could not be displayed") {
		t.Fatalf("status = %d, stderr = %q", status, &stderr)
	}
	requireContents(t, "input-shifted.srt", shiftedSRT)
	requireContents(t, "input.srt", srt)
	requireNoStage(t, ".")

	for _, option := range []string{"--help", "--version"} {
		stderr.Reset()
		if status := run([]string{option}, brokenOutput{}, &stderr, nil); status != 1 ||
			stderr.String() != "subtitle-shift: Could not write to stdout: io: read/write on closed pipe.\n" {
			t.Fatalf("%s: status %d, stderr %q", option, status, stderr.String())
		}
	}
}

const expectedHelp = `Subtitle Shift - Move subtitles earlier or later in a video.

Use Subtitle Shift when subtitles appear too early or too late
during video playback.

For example, if subtitles appear 2 seconds before the corresponding
speech, use a positive offset of 2s to move them later.

Creates a separate SRT or WebVTT subtitle file with adjusted timing.
It does not change the original file or automatically synchronise subtitles.

Usage:
  subtitle-shift [options] <input-file>
  subtitle-shift --help
  subtitle-shift --version

Options (before the input file):
  --offset <duration>         Amount of time to move subtitles earlier
                              or later (required).
  --output <path>             Name and location of the output file
  --negative-policy <policy>  clip (default) or error
  --force                     Allow an existing output file to be
                              overwritten.
  --help                      Show this help (alone)
  --version                   Show the version (alone)

Timing adjustments:
  A positive offset moves subtitles later; a negative offset moves them
  earlier. For example, 2s moves them 2 seconds later and -750ms moves
  them 0.75 seconds earlier. 0 makes an identical copy.

Before the beginning of the video:
  When using --negative-policy clip (the default),
  a subtitle entry is removed if it would finish before or
  exactly when the video begins. An entry that starts before zero but
  ends after zero is shortened to start at zero.

  When using --negative-policy error,
  any adjusted time before zero stops the operation instead.

  An SRT result must contain at least one entry; WebVTT may contain none.

Output files:
  By default, -shifted is added before the input extension in the same
  directory. A relative --output path is relative to the current directory.
  The output extension must match the input extension, ignoring case.
  Only eligible regular output files can be overwritten with --force.
  The original file and any path referring to it are protected, even with
  --force. Symbolic links and other unsupported output file types are
  rejected.
  The output directory must already exist.

Examples:
  subtitle-shift --offset 2s captions.srt
  subtitle-shift --offset=-750ms captions.vtt
  subtitle-shift --offset 0 captions.srt
  subtitle-shift --offset 1.5s --output corrected.vtt captions.vtt
  subtitle-shift --force --offset 2s --output corrected.srt captions.srt

Advanced usage:
  Use h, m, s or ms; combine components, for example 1h2m3.125s.
  Seconds allow up to three decimal places. A single leading + or - applies
  to the entire duration. A bare 0 is valid; other values require units.
  Value options also accept --name=value. Options must precede the input.
  Use -- before an input filename beginning with -, for example:
    subtitle-shift --offset 1s -- -captions.srt
  Use --negative-policy error to reject any time moved below zero.
  Input must be a readable regular UTF-8 .srt or .vtt file, at most
  16 MiB, with consistent LF or CRLF line endings. Use supported SRT
  or WebVTT timing from zero through 99 hours, 59 minutes, 59.999 seconds.
  Subtitle data is read from and saved to files. Quote filenames
  containing spaces in your shell.

Exit codes:
  0  Success, help or version
  1  Processing or file operation failed
  2  Invalid command or options
`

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
		requireSummary(t, invoke(t, program, "--help"), expectedHelp)
		requireFailure(t, invoke(t, program, "--offset=2s", "missing.srt"), 1, "missing.srt")
		requireFailure(t, invoke(t, program, "--unknown"), 2, "Unknown option")
		requireFailure(t, invoke(t, program, "--offset=bogus", "missing.srt"), 2, "Invalid timing adjustment.\n\nUse a value such as:")
		requireAbsent(t, filepath.Join(dir, "missing-shifted.srt"))
		requireNoStage(t, dir)
	})
	t.Run("positive SRT default path and publication protections", func(t *testing.T) {
		const input = "-captions file.srt"
		const output = "-captions file-shifted.srt"
		writeFixture(t, filepath.Join(dir, input), srt)
		requireSummary(t, invoke(t, program, "--offset", "+2s", "--", input),
			expectedSummary(input, output, "SRT", "Subtitles moved 2 seconds later (+2000 ms).", 1, 1, 0, 0, ""))
		requireContents(t, filepath.Join(dir, output), shiftedSRT)
		requireNoStage(t, dir)

		requireFailure(t, invoke(t, program, "--offset=0", "--", input), 1, "or use --force to overwrite the existing output file.")
		requireContents(t, filepath.Join(dir, output), shiftedSRT)
		requireFailure(t, invoke(t, program, "--offset=-2s", "--negative-policy=error", "--force", "--", input), 1, "would have a time before zero")
		requireContents(t, filepath.Join(dir, output), shiftedSRT)
		requireFailure(t, invoke(t, program, "--offset=-2s", "--negative-policy=error", "--output=absent.srt", "--", input), 1, "would have a time before zero")
		requireAbsent(t, filepath.Join(dir, "absent.srt"))
		requireNoStage(t, dir)

		requireSummary(t, invoke(t, program, "--offset=0", "--force", "--", input),
			expectedSummary(input, output, "SRT", identicalCopy, 1, 1, 0, 0, ""))
		requireContents(t, filepath.Join(dir, output), srt)
		requireFailure(t, invoke(t, program, "--offset=2s", "--force", "--output=./"+input, "--", input), 1, "refers to the original input file")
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
			expectedSummary("captions.vtt", "corrected file.vtt", "WebVTT", "Subtitles moved 1.5 seconds earlier (-1500 ms).", 3, 2, 1, 1, oneShortened+oneRemoved))
		requireContents(t, filepath.Join(dir, "corrected file.vtt"), after)
		requireContents(t, filepath.Join(dir, "captions.vtt"), before)
		requireAbsent(t, filepath.Join(dir, "captions-shifted.vtt"))
		requireSummary(t, invoke(t, program, "--offset=-9223372036854775808ms", "--output=empty.vtt", "captions.vtt"),
			expectedSummary("captions.vtt", "empty.vtt", "WebVTT", "Subtitles moved 9223372036854775.808 seconds earlier (-9223372036854775808 ms).", 3, 0, 0, 3,
				"\n3 entries were removed because they would have finished\nbefore or exactly when the video begins.\n"+allRemovedVTT))
		requireContents(t, filepath.Join(dir, "empty.vtt"), strings.TrimSuffix(vttHeader, "\n"))
		requireContents(t, filepath.Join(dir, "captions.vtt"), before)
		requireNoStage(t, dir)
	})
}

func TestDescribeAdjustment(t *testing.T) {
	for _, tc := range []struct {
		offset int64
		want   string
	}{
		{math.MinInt64, "Subtitles moved 9223372036854775.808 seconds earlier (-9223372036854775808 ms)."},
		{math.MaxInt64, "Subtitles moved 9223372036854775.807 seconds later (+9223372036854775807 ms)."},
		{-1, "Subtitles moved 0.001 seconds earlier (-1 ms)."},
		{1, "Subtitles moved 0.001 seconds later (+1 ms)."},
		{-1000, "Subtitles moved 1 second earlier (-1000 ms)."},
		{1010, "Subtitles moved 1.01 seconds later (+1010 ms)."},
		{0, identicalCopy},
	} {
		if got := describeAdjustment(tc.offset, false); got != tc.want {
			t.Errorf("offset %d: got %q, want %q", tc.offset, got, tc.want)
		}
	}
}

func TestSummaryEntryGrammar(t *testing.T) {
	const vtt = "WEBVTT\n\n"
	const first = "00:00.250 --> 00:03.000\nfirst\n"
	const second = "00:00.500 --> 00:04.000\nsecond\n"
	for _, tc := range []struct {
		name, before, after, explanation string
		kept                             int
	}{
		{"only entry", vtt + first, vtt + "00:00.000 --> 00:02.000\nfirst\n",
			"\nThe only entry kept was shortened because it would\nhave started before the beginning of the video.\n", 1},
		{"multiple shortened", vtt + first + "\n" + second,
			vtt + "00:00.000 --> 00:02.000\nfirst\n\n00:00.000 --> 00:03.000\nsecond\n",
			"\n2 of the 2 entries kept were shortened because they would\nhave started before the beginning of the video.\n", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			writeFixture(t, "input.vtt", tc.before)
			requireSummary(t, call("--offset=-1s", "input.vtt"),
				expectedSummary("input.vtt", "input-shifted.vtt", "WebVTT",
					"Subtitles moved 1 second earlier (-1000 ms).", tc.kept, tc.kept, tc.kept, 0, tc.explanation))
			requireContents(t, "input.vtt", tc.before)
			requireContents(t, "input-shifted.vtt", tc.after)
			requireNoStage(t, ".")
		})
	}
}

func TestEscapedPaths(t *testing.T) {
	input := "original \"name\"\n\t.srt"
	output := "corrected \"name\"\n\t.srt"
	const inputQuoted = `"original \"name\"\n\t.srt"`
	const outputQuoted = `"corrected \"name\"\n\t.srt"`
	args := []string{"--output", output, "--offset=0", input}

	// Inject the outcome so the rendering contract is tested even on Windows,
	// where these characters cannot occur in ordinary filenames.
	var stdout, stderr bytes.Buffer
	status := run(args, &stdout, &stderr, func(gotInput, gotOutput string, _ bool, _ int64, _ string) (protectedfs.Outcome, error) {
		if gotInput != input || gotOutput != output {
			t.Fatal("the processor must receive the original paths")
		}
		return protectedfs.Outcome{Published: true, Subtitle: subtitle.Result{Input: 1, Retained: 1}}, nil
	})
	requireSummary(t, commandResult{status, stdout.String(), stderr.String()},
		expectedSummary(input, output, "SRT", identicalCopy, 1, 1, 0, 0, ""))
	if !strings.Contains(stdout.String(), "Original file: "+inputQuoted) ||
		!strings.Contains(stdout.String(), "Output file:   "+outputQuoted) {
		t.Fatalf("unsafe paths in summary: %q", stdout.String())
	}

	stdout.Reset()
	status = run(args, &stdout, &stderr, func(string, string, bool, int64, string) (protectedfs.Outcome, error) {
		return protectedfs.Outcome{}, &protectedfs.Error{Phase: protectedfs.Destination, Err: protectedfs.ErrSameFile}
	})
	requireFailure(t, commandResult{status, stdout.String(), stderr.String()}, 1,
		"The output file "+outputQuoted+" refers to the original input file.")
}

func TestDiagnosticCategoriesAndCauses(t *testing.T) {
	const nativePath = `\\?\C:\private\test.srt`
	denied := &os.PathError{Op: "open", Path: nativePath, Err: os.ErrPermission}
	closeErr := &protectedfs.CloseError{Err: &os.PathError{Op: "close", Path: nativePath, Err: errors.New("close denied")}}
	for _, tc := range []struct {
		name string
		err  error
		want []string
	}{
		{"read and close", &protectedfs.Error{Phase: protectedfs.Input, Err: errors.Join(denied, closeErr)},
			[]string{`Cannot read original file "input.srt": permission denied.`, `Could not close original file "input.srt": close denied.`}},
		{"input validation and close", &protectedfs.Error{Phase: protectedfs.Input, Err: errors.Join(subtitle.ErrInvalidUTF8, closeErr)},
			[]string{"invalid UTF-8. Use a UTF-8 subtitle file.", "close denied"}},
		{"destination identity", &protectedfs.Error{Phase: protectedfs.Destination, Err: protectedfs.ErrIdentity},
			[]string{"Cannot verify that output file", "is separate from the original"}},
		{"ineligible destination and close", &protectedfs.Error{Phase: protectedfs.Destination, Err: errors.Join(protectedfs.ErrIneligible, closeErr)},
			[]string{"Symbolic links and other unsupported output file types are rejected.", "close denied"}},
		{"stage preparation", &protectedfs.Error{Phase: protectedfs.Stage, Err: denied},
			[]string{`Could not prepare output file "input-shifted.srt": permission denied.`}},
		{"write and close", &protectedfs.Error{Phase: protectedfs.Write, Err: errors.Join(io.ErrShortWrite, closeErr)},
			[]string{`Could not write output file "input-shifted.srt": short write.`, "could not close the file: close denied"}},
		{"stage close", &protectedfs.Error{Phase: protectedfs.Close, Err: denied},
			[]string{`Could not finish writing output file "input-shifted.srt": permission denied.`}},
		{"publication collision", &protectedfs.Error{Phase: protectedfs.Publication, Err: &os.LinkError{Op: "link", Old: nativePath, New: nativePath, Err: os.ErrExist}},
			[]string{`Could not save output file "input-shifted.srt" because that filename was already in use`}},
		{"unknown joined with known", errors.Join(errors.New("unexpected\nexample"), &protectedfs.Error{Phase: protectedfs.Publication, Err: denied}),
			[]string{`Could not complete the operation: unexpected\nexample.`, `Could not save output file "input-shifted.srt": permission denied.`}},
		{"unknown existence cause", os.ErrExist, []string{"Could not complete the operation: file already exists."}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			status := run([]string{"--offset=0", "input.srt"}, &stdout, &stderr,
				func(string, string, bool, int64, string) (protectedfs.Outcome, error) {
					return protectedfs.Outcome{}, tc.err
				})
			for _, want := range tc.want {
				requireFailure(t, commandResult{status, stdout.String(), stderr.String()}, 1, want)
			}
			if strings.Contains(stderr.String(), "private") || strings.Contains(stderr.String(), "use --force to overwrite") {
				t.Fatalf("diagnostic exposed a native path or gave unsupported guidance: %q", stderr.String())
			}
		})
	}
}
