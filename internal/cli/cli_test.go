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
		"clip", "any negative timestamp fails", "-shifted", "working directory",
		"symlinks", "0 success", "1 processing error", "2 invalid usage", "Examples",
	} {
		if !strings.Contains(Help, fragment) {
			t.Errorf("help missing %q", fragment)
		}
	}
	if got := VersionText(); Version == "" || got != "subtitle-shift "+Version+"\n" {
		t.Errorf("invalid version response %q", got)
	}
}
