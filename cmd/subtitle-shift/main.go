package main

import (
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
		printDiagnostic(stderr, usageDiagnostic(err))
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
		printDiagnostic(stderr, processingDiagnostic(options, outcome.Published, err))
		return 1
	}
	if !outcome.Published {
		printDiagnostic(stderr, "Output publication did not complete.")
		return 1
	}
	return writeOutput(stdout, stderr, summary(options, outcome.Subtitle), options.Output)
}

func writeOutput(stdout, stderr io.Writer, output, publishedPath string) int {
	written, err := io.WriteString(stdout, output)
	if err == nil && written != len(output) {
		err = io.ErrShortWrite
	}
	if err == nil {
		return 0
	}
	if publishedPath != "" {
		printDiagnostic(stderr, fmt.Sprintf("Output was saved to %q, but the summary could not be displayed: %s.",
			publishedPath, failureDetails(err)))
	} else {
		printDiagnostic(stderr, "Could not write to stdout: "+failureDetails(err)+".")
	}
	return 1
}
