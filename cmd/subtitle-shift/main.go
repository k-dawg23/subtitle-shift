package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/k-dawg23/subtitle-shift/internal/cli"
	"github.com/k-dawg23/subtitle-shift/internal/protectedfs"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, protectedfs.Shift))
}

type shiftFunc func(input, destination string, force bool, offset int64, policy string) (protectedfs.Outcome, error)

func run(args []string, stdout, stderr io.Writer, shift shiftFunc) int {
	options, err := cli.Parse(args)
	if err != nil {
		fmt.Fprintf(stderr, "subtitle-shift: %v. See --help.\n", err)
		return 2
	}
	switch {
	case options.Help:
		return writeOutput(stdout, stderr, cli.Help, "")
	case options.Version:
		return writeOutput(stdout, stderr, cli.VersionText(), "")
	}

	outcome, err := shift(options.Input, options.Output, options.Force, options.Offset, options.NegativePolicy)
	if err != nil {
		switch {
		case outcome.Published:
			fmt.Fprintf(stderr, "subtitle-shift: output published to %q, but %v\n", options.Output, err)
		case !options.Force && errors.Is(err, os.ErrExist):
			fmt.Fprintf(stderr, "subtitle-shift: %v. Use --force to replace an eligible output.\n", err)
		default:
			fmt.Fprintf(stderr, "subtitle-shift: %v\n", err)
		}
		return 1
	}
	if !outcome.Published {
		fmt.Fprintln(stderr, "subtitle-shift: publication did not complete")
		return 1
	}

	format := "SRT"
	if options.Format == ".vtt" {
		format = "WebVTT"
	}
	counts := outcome.Subtitle
	summary := fmt.Sprintf(
		"Input: %q\nOutput: %q\nFormat: %s\nOffset: %d ms\nInput cues: %d\nRetained cues: %d\nClipped cues: %d\nRemoved cues: %d\n",
		options.Input, options.Output, format, options.Offset, counts.Input, counts.Retained, counts.Clipped, counts.Removed,
	)
	return writeOutput(stdout, stderr, summary, options.Output)
}

func writeOutput(stdout, stderr io.Writer, output, publishedPath string) int {
	if _, err := io.WriteString(stdout, output); err != nil {
		if publishedPath != "" {
			fmt.Fprintf(stderr, "subtitle-shift: output published to %q, but writing the summary failed: %v\n", publishedPath, err)
		} else {
			fmt.Fprintf(stderr, "subtitle-shift: writing to stdout failed: %v\n", err)
		}
		return 1
	}
	return 0
}
