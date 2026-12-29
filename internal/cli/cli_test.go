package cli

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	input := filepath.Join("directory with spaces", "input.SRT")
	output := filepath.Join("working-directory", "new file.srT")
	absoluteOutput := filepath.Join(t.TempDir(), "result.VTT")
	for _, tc := range []struct {
		name string
		args []string
		want Options
	}{
		{"default path, negative separate value", []string{"--offset", "-750ms", input},
			Options{Input: input, Output: filepath.Join("directory with spaces", "input-shifted.SRT"), Format: ".srt", OffsetText: "-750ms", NegativePolicy: "clip", Offset: -750}},
		{"terminator and equals", []string{"--offset=+1s", "--", "-input.vtt"},
			Options{Input: "-input.vtt", Output: "-input-shifted.vtt", Format: ".vtt", OffsetText: "+1s", NegativePolicy: "clip", Offset: 1000}},
		{"explicit relative output, policy, and force", []string{"--force", "--output=" + output, "--negative-policy", "error", "--offset", "0", input},
			Options{Input: input, Output: output, Format: ".srt", OffsetText: "0", NegativePolicy: "error", Force: true}},
		{"explicit absolute output", []string{"--offset=0", "--output", absoluteOutput, "input.vtt"},
			Options{Input: "input.vtt", Output: absoluteOutput, Format: ".vtt", OffsetText: "0", NegativePolicy: "clip"}},
		{"double-dash prefix on output value", []string{"--offset=0", "--output", "--new.srt", "input.srt"},
			Options{Input: "input.srt", Output: "--new.srt", Format: ".srt", OffsetText: "0", NegativePolicy: "clip"}},
		{"standalone help", []string{"--help"}, Options{Help: true, NegativePolicy: "clip"}},
		{"standalone version", []string{"--version"}, Options{Version: true, NegativePolicy: "clip"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse(tc.args)
			if err != nil || got != tc.want {
				t.Fatalf("got %+v, %v; want %+v", got, err, tc.want)
			}
		})
	}
}

func TestParseUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"input.srt"},
		{"--offset"},
		{"--offset="},
		{"--offset", ""},
		{"--offset", "--", "input.srt"},
		{"--offset", "--force", "input.srt"},
		{"--offset=9223372036854775808ms", "input.srt"},
		{"--offset=1.0001s", "input.srt"},
		{"--offset=0"},
		{"--offset=0", "--"},
		{"--offset=0", "-input.srt"},
		{"--offset=0", "", "input.srt"},
		{"--offset=0", "--", "", "input.srt"},
		{"--offset=0", "input.srt", "--"},
		{"--offset=0", "input.srt", "--force"},
		{"--offset=0", "input.srt", "input2.srt"},
		{"--offset=0", "--", "input.srt", "input2.srt"},
		{"--offset=0", "--offset", "0", "input.srt"},
		{"--offset=0", "--force", "--force", "input.srt"},
		{"--offset=0", "--negative-policy=unknown", "input.srt"},
		{"--offset=0", "--negative-policy=", "input.srt"},
		{"--offset=0", "--output=", "input.srt"},
		{"--offset=0", "--output", "output.vtt", "input.srt"},
		{"--offset=0", "input.txt"},
		{"--offset=0", "-"},
		{"--offset=0", "--force=true", "input.srt"},
		{"--offset=0", "--unknown", "input.srt"},
		{"--help=true"},
		{"--version="},
		{"--help", "--version"},
		{"--help", "input.srt"},
		{"--version", "--offset=0", "input.srt"},
		{"--", "--help"},
	} {
		got, err := Parse(args)
		var usageErr *UsageError
		if !errors.As(err, &usageErr) || got != (Options{}) {
			t.Errorf("Parse(%q) = %+v, %v; want a usage error and zero options", args, got, err)
		}
	}
}

func TestInformationalText(t *testing.T) {
	for _, fragment := range []string{
		"subtitle-shift [options] <input-file>", "SRT", "WebVTT", "--offset", "--output",
		"--negative-policy", "--force", "--help", "--version", "three decimal",
		"before the corresponding speech, use a positive offset of 2s",
		"Amount of time to move subtitles earlier or later (required).",
		"Allow an existing output file to be overwritten.",
		"a subtitle entry is removed if it would finish before or exactly when the video begins.",
		"Symbolic links and other unsupported output file types are rejected.",
		"Only eligible regular output files can be overwritten with --force.",
		"The original file and any path referring to it are protected, even with --force.",
		"When using --negative-policy clip (the default),",
		"When using --negative-policy error, any adjusted time before zero stops the operation",
		"WebVTT may contain none", "-shifted", "current directory", "16 MiB",
		"Use h, m, s or ms", "1h2m3.125s", "single leading + or -",
		"--name=value", "-- -captions.srt", "readable regular UTF-8 .srt or .vtt file",
		"16 MiB, with consistent LF or CRLF line endings", "99 hours, 59 minutes, 59.999 seconds",
		"0 Success, help or version", "1 Processing or file operation failed",
		"2 Invalid command or options", "Examples",
	} {
		if !strings.Contains(strings.Join(strings.Fields(Help), " "), fragment) {
			t.Errorf("help missing %q", fragment)
		}
	}
	for i, line := range strings.Split(Help, "\n") {
		if len(line) > 76 {
			t.Errorf("help line %d has %d columns: %q", i+1, len(line), line)
		}
	}
	if got := VersionText(); Version == "" || got != "subtitle-shift "+Version+"\n" {
		t.Errorf("invalid version response %q", got)
	}
}
