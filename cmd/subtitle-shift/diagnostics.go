package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strconv"
	"strings"

	"github.com/k-dawg23/subtitle-shift/internal/cli"
	"github.com/k-dawg23/subtitle-shift/internal/protectedfs"
	"github.com/k-dawg23/subtitle-shift/internal/subtitle"
	"github.com/k-dawg23/subtitle-shift/internal/timing"
)

func printDiagnostic(stderr io.Writer, message string) {
	fmt.Fprintln(stderr, "subtitle-shift: "+message)
}

func usageDiagnostic(err error) string {
	const help = "\n\nRun subtitle-shift --help for more information."
	var usage *cli.UsageError
	if !errors.As(err, &usage) {
		return "Could not process the command: " + failureDetails(err) + "." + help
	}
	switch usage.Kind {
	case cli.InvalidOffset:
		if errors.Is(usage, timing.ErrOverflow) {
			return "Timing adjustment is outside the supported range." + help
		}
		return `Invalid timing adjustment.

Use a value such as:
  2s       Move subtitles 2 seconds later.
  -750ms   Move subtitles 0.75 seconds earlier.
  1m30s    Move subtitles 1 minute 30 seconds later.
  0        Make an identical copy.` + help
	case cli.InvalidPolicy, cli.UnsupportedInputExtension, cli.OutputExtensionMismatch:
		return usage.Message + "." + help
	default:
		return "Invalid command. " + usage.Message + "." + help
	}
}

func processingDiagnostic(options cli.Options, published bool, err error) string {
	var parts []string
	if published {
		parts = append(parts, fmt.Sprintf("Output was saved to %q, but the operation did not finish successfully.", options.Output))
	}
	visitCauses(err, func(cause error) {
		parts = append(parts, operationDiagnostic(options, cause))
	})
	return strings.Join(parts, "\n\n")
}

func operationDiagnostic(options cli.Options, err error) string {
	operation, ok := err.(*protectedfs.Error)
	if !ok {
		return "Could not complete the operation: " + failureDetails(err) + "."
	}
	cause, output := operation.Err, strconv.Quote(options.Output)
	switch operation.Phase {
	case protectedfs.Input:
		return inputDiagnostic(options.Input, cause)
	case protectedfs.Validation:
		return subtitleDiagnostic(options.Input, cause)
	case protectedfs.Destination:
		var parts []string
		visitCauses(cause, func(cause error) {
			parts = append(parts, destinationDiagnostic(output, cause))
		})
		return strings.Join(parts, "\n\n")
	case protectedfs.Cleanup:
		var pathErr *os.PathError
		if errors.As(cause, &pathErr) {
			return fmt.Sprintf("Could not remove temporary file %q: %s. It may remain.", displayOSPath(pathErr.Path), failureDetails(cause))
		}
		return "Could not remove a temporary file: " + failureDetails(cause) + ". It may remain."
	case protectedfs.Publication:
		if !options.Force && errors.Is(cause, os.ErrExist) {
			return fmt.Sprintf("Could not save output file %s because that filename was already in use: %s.\n\n"+
				"Choose a different output filename using --output.", output, failureDetails(cause))
		}
		return saveDiagnostic("save", output, cause)
	case protectedfs.Stage:
		return saveDiagnostic("prepare", output, cause)
	case protectedfs.Write:
		return saveDiagnostic("write", output, cause)
	case protectedfs.Close:
		return saveDiagnostic("finish writing", output, cause)
	default:
		return "Could not complete the operation: " + failureDetails(err) + "."
	}
}

func destinationDiagnostic(output string, cause error) string {
	var exists *protectedfs.OutputExistsError
	switch {
	case errors.Is(cause, protectedfs.ErrSameFile):
		return fmt.Sprintf("The output file %s refers to the original input file.\n\n"+
			"The original file is protected, even when --force is used.\n\n"+
			"Choose a different output filename using --output.", output)
	case errors.As(cause, &exists):
		return fmt.Sprintf("Output file %s already exists.\n\n"+
			"Choose a different output filename using --output,\n"+
			"or use --force to overwrite the existing output file.", output)
	case errors.Is(cause, protectedfs.ErrIneligible):
		return fmt.Sprintf("Cannot use output file %s. Symbolic links and other unsupported output file types are rejected.\n\n"+
			"Choose a different output filename using --output.", output)
	case errors.Is(cause, protectedfs.ErrIdentity):
		return fmt.Sprintf("Cannot verify that output file %s is separate from the original: %s.\n\n"+
			"Choose a different output filename using --output.", output, failureDetails(cause))
	default:
		return fmt.Sprintf("Cannot use output file %s: %s.\n\nCheck that the output directory exists and you have access.", output, failureDetails(cause))
	}
}

func inputDiagnostic(path string, err error) string {
	var parts []string
	visitCauses(err, func(cause error) {
		switch cause := cause.(type) {
		case subtitle.InputError:
			parts = append(parts, subtitleDiagnostic(path, cause))
		case *protectedfs.CloseError:
			parts = append(parts, fmt.Sprintf("Could not close original file %q: %s.", path, failureDetails(cause.Err)))
		default:
			parts = append(parts, fmt.Sprintf("Cannot read original file %q: %s.\n\n"+
				"Check that it exists, is a readable regular file and you have access.", path, failureDetails(cause)))
		}
	})
	return strings.Join(parts, "\n\n")
}

func subtitleDiagnostic(path string, err error) string {
	switch detail := err.(type) {
	case subtitle.InputError:
		message := fmt.Sprintf("Cannot read subtitles in %q: %s.", path, detail)
		switch detail {
		case subtitle.ErrEmptyInput:
			return message + " Use a subtitle file that contains data."
		case subtitle.ErrInputTooBig:
			return message + " Use a subtitle file of 16 MiB or less."
		case subtitle.ErrInvalidUTF8:
			return message + " Use a UTF-8 subtitle file."
		case subtitle.ErrStandaloneCR, subtitle.ErrMixedNewline:
			return message + " Use consistent LF or CRLF line endings."
		default:
			return message
		}
	case *subtitle.StructureError:
		location := fmt.Sprintf("line %d", detail.Line)
		if detail.Entry != 0 {
			location = fmt.Sprintf("entry %d, %s", detail.Entry, location)
		}
		return fmt.Sprintf("Invalid or unsupported subtitle file %q: %s: %s.", path, location, detail.Problem)
	case *subtitle.AdjustmentError:
		entry := fmt.Sprintf("Cannot apply the adjustment to %q: entry %d (line %d)", path, detail.Entry, detail.Line)
		switch {
		case errors.Is(detail.Err, timing.ErrNegative):
			return entry + " would have a time before zero. Choose a smaller adjustment or use --negative-policy clip."
		case errors.Is(detail.Err, timing.ErrOverflow):
			return entry + " has an adjusted time outside the signed millisecond range."
		case errors.Is(detail.Err, timing.ErrTimestampRange):
			return entry + " would have a time beyond 99 hours, 59 minutes, 59.999 seconds."
		default:
			return entry + ": " + failureDetails(detail.Err) + "."
		}
	}
	switch {
	case errors.Is(err, subtitle.ErrEmptySRT):
		return fmt.Sprintf("SRT file %q must contain at least one subtitle entry.", path)
	case errors.Is(err, subtitle.ErrAllSRTRemoved):
		return fmt.Sprintf("This adjustment would remove every SRT entry in %q. Choose a smaller adjustment.", path)
	default:
		return fmt.Sprintf("Could not process subtitles in %q: %s.", path, failureDetails(err))
	}
}

func saveDiagnostic(action, output string, err error) string {
	return fmt.Sprintf("Could not %s output file %s: %s.\n\nCheck available space and access, then try again.", action, output, failureDetails(err))
}

// visitCauses expands joined failures and removes OS path wrappers whose
// filenames the diagnostic supplies separately.
func visitCauses(err error, visit func(error)) {
	switch err := err.(type) {
	case interface{ Unwrap() []error }:
		for _, cause := range err.Unwrap() {
			visitCauses(cause, visit)
		}
	case *os.PathError:
		visitCauses(err.Err, visit)
	case *os.LinkError:
		visitCauses(err.Err, visit)
	default:
		visit(err)
	}
}

func failureDetails(err error) string {
	var parts []string
	visitCauses(err, func(cause error) {
		if closeErr, ok := cause.(*protectedfs.CloseError); ok {
			parts = append(parts, "could not close the file: "+failureDetails(closeErr.Err))
			return
		}
		quoted := strconv.Quote(cause.Error())
		parts = append(parts, quoted[1:len(quoted)-1])
	})
	return strings.Join(parts, ". ")
}

func displayOSPath(path string) string {
	if runtime.GOOS == "windows" {
		if name, ok := strings.CutPrefix(path, `\\?\`); ok {
			if strings.HasPrefix(strings.ToUpper(name), `UNC\`) {
				return `\\` + name[len(`UNC\`):]
			}
			return name
		}
	}
	return path
}
