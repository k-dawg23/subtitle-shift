package main

import (
	"fmt"
	"strings"

	"github.com/k-dawg23/subtitle-shift/internal/cli"
	"github.com/k-dawg23/subtitle-shift/internal/subtitle"
)

func summary(options cli.Options, counts subtitle.Result) string {
	format := "SRT"
	if options.Format == ".vtt" {
		format = "WebVTT"
	}
	cueFree := format == "WebVTT" && counts.Input == 0

	var out strings.Builder
	fmt.Fprintf(&out, `Subtitle Shift - Completed successfully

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
`, options.Input, options.Output, format, describeAdjustment(options.Offset, cueFree),
		counts.Input, counts.Retained, counts.Clipped, counts.Removed)

	switch {
	case counts.Clipped == 0:
	case counts.Retained == 1:
		out.WriteString("\nThe only entry kept was shortened because it would\nhave started before the beginning of the video.\n")
	case counts.Clipped == 1:
		fmt.Fprintf(&out, "\n1 of the %d entries kept was shortened because it would\nhave started before the beginning of the video.\n", counts.Retained)
	default:
		fmt.Fprintf(&out, "\n%d of the %d entries kept were shortened because they would\nhave started before the beginning of the video.\n", counts.Clipped, counts.Retained)
	}

	switch counts.Removed {
	case 0:
	case 1:
		out.WriteString("\n1 entry was removed because it would have finished\nbefore or exactly when the video begins.\n")
	default:
		fmt.Fprintf(&out, "\n%d entries were removed because they would have finished\nbefore or exactly when the video begins.\n", counts.Removed)
	}
	if format == "WebVTT" && counts.Retained == 0 {
		if counts.Input > 0 {
			out.WriteString(`
All subtitle entries have been removed by the timing adjustment.
The output is a valid WebVTT file, but no subtitles will be
displayed during video playback when using this file.
`)
		} else {
			out.WriteString("\nThe WebVTT output is valid and contains no subtitle entries.\n")
		}
	}
	out.WriteString("\nThe original file was not changed.\n")
	return out.String()
}

func describeAdjustment(offset int64, cueFree bool) string {
	const noEntries = "\n  No subtitle entries were present to adjust."
	if offset == 0 {
		if cueFree {
			return "Requested adjustment: no timing change (0 ms)." + noEntries
		}
		return "No timing change (0 ms). The output is an identical copy."
	}

	// Split before taking the magnitude so even MinInt64 fits.
	seconds, milliseconds := offset/1000, offset%1000
	direction := "later"
	if offset < 0 {
		seconds, milliseconds = -seconds, -milliseconds
		direction = "earlier"
	}
	unit := "seconds"
	if seconds == 1 && milliseconds == 0 {
		unit = "second"
	}
	duration := fmt.Sprint(seconds)
	if milliseconds != 0 {
		duration += strings.TrimRight(fmt.Sprintf(".%03d", milliseconds), "0")
	}
	if cueFree {
		return fmt.Sprintf("Requested adjustment: %s %s %s (%+d ms).", duration, unit, direction, offset) + noEntries
	}
	return fmt.Sprintf("Subtitles moved %s %s %s (%+d ms).", duration, unit, direction, offset)
}
