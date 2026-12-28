// Package cli parses command-line arguments without touching the filesystem.
package cli

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/k-dawg23/subtitle-shift/internal/timing"
)

type Options struct {
	Input, Output, Format, OffsetText, NegativePolicy string
	Offset                                            int64
	Force, Help, Version                              bool
}
type UsageError struct{ Message string }

func (e *UsageError) Error() string   { return e.Message }
func usage(s string) (Options, error) { return Options{}, &UsageError{s} }
func Parse(args []string) (Options, error) {
	var o Options
	o.NegativePolicy = "clip"
	seen := map[string]bool{}
	end := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !end && a == "--" {
			if o.Input != "" {
				return usage("option terminator must precede the input")
			}
			end = true
			continue
		}
		if !end && strings.HasPrefix(a, "-") {
			if o.Input != "" {
				return usage("options must precede the input")
			}
			name, val, eq := strings.Cut(a, "=")
			if seen[name] {
				return usage("duplicate option: " + name)
			}
			seen[name] = true
			switch name {
			case "--help", "--version", "--force":
				if eq {
					return usage("unexpected option value: " + name)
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
						return usage("missing value: " + name)
					}
					i++
					val = args[i]
				}
				if val == "" {
					return usage("missing value: " + name)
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
				return usage("unknown option: " + name)
			}
			continue
		}
		if o.Input != "" {
			return usage("exactly one input is required")
		}
		if a == "" {
			return usage("input filename must not be empty")
		}
		o.Input = a
	}
	if o.Help || o.Version {
		if len(args) != 1 {
			return usage("help and version must be standalone")
		}
		return o, nil
	}
	if o.Input == "" || !seen["--offset"] {
		return usage("input and --offset are required")
	}
	var err error
	o.Offset, err = timing.ParseDuration(o.OffsetText)
	if err != nil {
		return usage(fmt.Sprintf("invalid offset: %v", err))
	}
	if o.NegativePolicy != "clip" && o.NegativePolicy != "error" {
		return usage("invalid negative policy")
	}
	ext := filepath.Ext(o.Input)
	o.Format = strings.ToLower(ext)
	if o.Format != ".srt" && o.Format != ".vtt" {
		return usage("unsupported input extension")
	}
	if o.Output == "" {
		o.Output = strings.TrimSuffix(o.Input, ext) + "-shifted" + ext
	}
	if !strings.EqualFold(filepath.Ext(o.Output), ext) {
		return usage("output extension must match input")
	}
	return o, nil
}

// Version may be overridden at release build time with -ldflags.
var Version = "dev"

func VersionText() string {
	return "subtitle-shift " + Version + "\n"
}

const Help = `Usage: subtitle-shift [options] <input-file>

Shift timestamps in an SRT or WebVTT subtitle file.

  --offset <duration>          Required adjustment, e.g. 2s, -750ms, 1m30s
  --output <path>              Output path (default: input-shifted.ext)
  --negative-policy <policy>   clip (default) or error
  --force                      Replace an eligible existing output
  --help                       Show this help
  --version                    Show version

Options precede the input. Use -- before an input beginning with '-'.
Use h, m, s or ms in the offset. Seconds can have up to three decimal
places. A single leading sign applies to the entire duration. Use 0 for
an unchanged copy.

With clip, remove cues ending at or before zero and clamp negative starts
of retained cues to zero. With error, any negative timestamp fails.

The default output inserts -shifted before the input extension in the input
directory. Relative --output paths use the working directory. The extension
must match the input format, ignoring case. The input is always protected,
and existing outputs require --force. Destination symlinks are rejected.
Exit codes: 0 success, help or version, 1 processing error, 2 invalid usage.

Examples:
  subtitle-shift --offset 2s captions.srt
  subtitle-shift --offset=-750ms --negative-policy error -- captions.vtt
  subtitle-shift --offset 1.5s --output corrected.vtt captions.vtt
`
