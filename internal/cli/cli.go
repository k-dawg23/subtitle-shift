// Package cli parses command-line arguments without touching the filesystem.
package cli

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/k-dawg23/subtitle-shift/internal/timing"
)

type Options struct {
	Input, Output, Format, OffsetText, NegativePolicy string
	Offset                                            int64
	Force, Help, Version                              bool
}

// UsageKind identifies diagnostics that need more than general command guidance.
type UsageKind int

const (
	InvalidCommand UsageKind = iota
	InvalidOffset
	InvalidPolicy
	UnsupportedInputExtension
	OutputExtensionMismatch
)

type UsageError struct {
	Kind    UsageKind
	Message string
	Cause   error
}

func (e *UsageError) Error() string { return e.Message }
func (e *UsageError) Unwrap() error { return e.Cause }

func usage(message string) (Options, error) {
	return Options{}, &UsageError{Kind: InvalidCommand, Message: message}
}

func Parse(args []string) (Options, error) {
	var o Options
	o.NegativePolicy = "clip"
	seen := map[string]bool{}
	end := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !end && a == "--" {
			if o.Input != "" {
				return usage("The -- terminator must precede the input")
			}
			end = true
			continue
		}
		if !end && strings.HasPrefix(a, "-") {
			if o.Input != "" {
				return usage("Options must precede the input")
			}
			name, val, eq := strings.Cut(a, "=")
			if seen[name] {
				return usage("Option " + name + " can only be supplied once")
			}
			seen[name] = true
			switch name {
			case "--help", "--version", "--force":
				if eq {
					return usage("Option " + name + " does not take a value")
				}
				switch name {
				case "--help":
					o.Help = true
				case "--version":
					o.Version = true
				case "--force":
					o.Force = true
				}
			case "--offset", "--output", "--negative-policy":
				if !eq {
					if i+1 >= len(args) || args[i+1] == "--" {
						return usage("Option " + name + " requires a value")
					}
					i++
					val = args[i]
				}
				if val == "" {
					return usage("Option " + name + " requires a value")
				}
				switch name {
				case "--offset":
					o.OffsetText = val
				case "--output":
					o.Output = val
				case "--negative-policy":
					o.NegativePolicy = val
				}
			default:
				return usage("Unknown option " + strconv.Quote(name))
			}
			continue
		}
		if o.Input != "" {
			return usage("Exactly one input file is required")
		}
		if a == "" {
			return usage("The input filename must not be empty")
		}
		o.Input = a
	}
	if o.Help || o.Version {
		if len(args) != 1 {
			return usage("Use --help or --version on its own")
		}
		return o, nil
	}
	if o.Input == "" || !seen["--offset"] {
		return usage("An input file and --offset are required")
	}
	var err error
	o.Offset, err = timing.ParseDuration(o.OffsetText)
	if err != nil {
		return Options{}, &UsageError{Kind: InvalidOffset, Message: "Invalid timing adjustment", Cause: err}
	}
	if o.NegativePolicy != "clip" && o.NegativePolicy != "error" {
		return Options{}, &UsageError{Kind: InvalidPolicy, Message: "Use clip or error for --negative-policy"}
	}
	ext := filepath.Ext(o.Input)
	o.Format = strings.ToLower(ext)
	if o.Format != ".srt" && o.Format != ".vtt" {
		return Options{}, &UsageError{Kind: UnsupportedInputExtension, Message: "The input file must have a .srt or .vtt extension"}
	}
	if o.Output == "" {
		o.Output = strings.TrimSuffix(o.Input, ext) + "-shifted" + ext
	}
	if !strings.EqualFold(filepath.Ext(o.Output), ext) {
		return Options{}, &UsageError{Kind: OutputExtensionMismatch, Message: "The output extension must match the input extension"}
	}
	return o, nil
}

// Version may be overridden at release build time with -ldflags.
var Version = "dev"

func VersionText() string {
	return "subtitle-shift " + Version + "\n"
}

const Help = `Subtitle Shift - Move subtitles earlier or later in a video.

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
