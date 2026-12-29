// Package protectedfs shifts a subtitle and publishes its complete output.
package protectedfs

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/k-dawg23/subtitle-shift/internal/subtitle"
)

type Phase string

const (
	Input       Phase = "input"
	Validation  Phase = "subtitle validation or transformation"
	Destination Phase = "destination eligibility or identity"
	Stage       Phase = "stage creation"
	Write       Phase = "stage write"
	Close       Phase = "stage close"
	Publication Phase = "publication"
	Cleanup     Phase = "stage cleanup"
)

type Error struct {
	Phase Phase
	Err   error
}

func (e *Error) Error() string { return string(e.Phase) + ": " + e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

// CloseError distinguishes a close failure from the preceding read or write.
type CloseError struct{ Err error }

func (e *CloseError) Error() string { return "close: " + e.Err.Error() }
func (e *CloseError) Unwrap() error { return e.Err }

// OutputExistsError is returned after an existing output passes the eligibility
// and identity checks. A publication-time collision alone does not establish this.
type OutputExistsError struct{}

func (*OutputExistsError) Error() string { return os.ErrExist.Error() }
func (*OutputExistsError) Unwrap() error { return os.ErrExist }

var (
	ErrIneligible = errors.New("not an eligible regular file")
	ErrIdentity   = errors.New("file identity unavailable")
	ErrSameFile   = errors.New("destination refers to the input file")
)

// Outcome reports publication independently of errors removing the staging name.
// Subtitle contains the transformation result once validation and generation succeed.
type Outcome struct {
	Published bool
	Subtitle  subtitle.Result
}

type fileID struct{ volume, file uint64 }

const stagePrefix = ".subtitle-shift-"

// Shift resolves an input and a destination, fully transforms the subtitle, then
// publishes it from an exclusive same-directory stage. The caller supplies the
// requested or default destination. Force permits replacing an eligible file.
// The protection assumes stable ancestor directories and excludes hostile races.
func Shift(input, destination string, force bool, offset int64, policy string) (Outcome, error) {
	return shift(input, destination, force, offset, policy, filesystemOps())
}

// The operations whose failure paths need deterministic tests are passed per call.
type operations struct {
	identity func(*os.File) (fileID, error)
	read     func(io.Reader) (subtitle.Input, error)
	create   func(string, string) (*os.File, error)
	write    func(*os.File, []byte) (int, error)
	close    func(*os.File) error
	link     func(string, string) error
	rename   func(string, string) error
	remove   func(string) error
}

func filesystemOps() operations {
	return operations{
		identity: openedID, read: subtitle.ReadInput, create: os.CreateTemp,
		write: (*os.File).Write, close: (*os.File).Close,
		link: os.Link, rename: os.Rename, remove: os.Remove,
	}
}

func shift(input, destination string, force bool, offset int64, policy string, ops operations) (Outcome, error) {
	input, err := pathForIO(input)
	if err != nil {
		return Outcome{}, &Error{Input, err}
	}
	source, inputID, err := readInput(input, ops)
	if err != nil {
		return Outcome{}, &Error{Input, err}
	}
	ext := filepath.Ext(input)
	if !strings.EqualFold(filepath.Ext(destination), ext) {
		return Outcome{}, &Error{Destination, errors.New("output extension must match input")}
	}
	destination, err = pathForIO(destination)
	if err != nil {
		return Outcome{}, &Error{Destination, err}
	}
	// Split without cleaning a parent containing symbolic links and '..'.
	parent, _ := filepath.Split(destination)
	if parent == "" {
		parent = "."
	}
	if err := checkDestination(destination, parent, inputID, force, ops); err != nil {
		return Outcome{}, &Error{Destination, err}
	}
	result, err := subtitle.Transform(source.Bytes, ext, offset, policy)
	if err != nil {
		return Outcome{}, &Error{Validation, err}
	}
	out := Outcome{Subtitle: result}
	out.Published, err = publish(destination, parent, inputID, force, result.Data, ops)
	return out, err
}

func readInput(path string, ops operations) (subtitle.Input, fileID, error) {
	entry, err := os.Lstat(path)
	if err == nil && entry.Mode()&os.ModeSymlink != 0 {
		entry, err = os.Stat(path)
	}
	if err != nil {
		return subtitle.Input{}, fileID{}, err
	}
	if !regularEntry(entry) {
		return subtitle.Input{}, fileID{}, ErrIneligible
	}
	f, err := openRead(path, true)
	if err != nil {
		return subtitle.Input{}, fileID{}, err
	}
	id, err := ops.identity(f)
	var input subtitle.Input
	if err == nil {
		input, err = ops.read(f)
	}
	return input, id, withCloseError(err, ops.close(f))
}

func withCloseError(err, closeErr error) error {
	if closeErr != nil {
		return errors.Join(err, &CloseError{Err: closeErr})
	}
	return err
}

func checkDestination(path, parent string, inputID fileID, force bool, ops operations) error {
	entry, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		dir, err := os.Stat(parent)
		if err == nil && !dir.IsDir() {
			err = &os.PathError{Op: "check parent", Path: parent, Err: errors.New("not a directory")}
		}
		return err
	}
	if err != nil {
		return err
	}
	if !regularEntry(entry) {
		return &os.PathError{Op: "check", Path: path, Err: ErrIneligible}
	}
	f, err := openRead(path, false)
	if err != nil {
		return err
	}
	id, err := ops.identity(f)
	if err = withCloseError(err, ops.close(f)); err == nil {
		switch {
		case id == inputID:
			err = ErrSameFile
		case !force:
			err = &OutputExistsError{}
		}
	}
	if err != nil {
		return &os.PathError{Op: "check", Path: path, Err: err}
	}
	return nil
}

func publish(destination, parent string, inputID fileID, force bool, data []byte, ops operations) (published bool, err error) {
	stage, err := ops.create(parent, stagePrefix)
	if err != nil {
		return false, &Error{Stage, err}
	}
	name := stage.Name()
	defer func() {
		if published && force {
			return // A successful rename consumed the staging name.
		}
		if cleanupErr := ops.remove(name); cleanupErr != nil && !errors.Is(cleanupErr, os.ErrNotExist) {
			err = errors.Join(err, &Error{Cleanup, cleanupErr})
		}
	}()
	n, writeErr := ops.write(stage, data)
	closeErr := ops.close(stage)
	if writeErr == nil && n != len(data) {
		writeErr = io.ErrShortWrite
	}
	if writeErr != nil {
		return false, &Error{Write, withCloseError(writeErr, closeErr)}
	}
	if closeErr != nil {
		return false, &Error{Close, closeErr}
	}
	if err := checkDestination(destination, parent, inputID, force, ops); err != nil {
		return false, &Error{Destination, err}
	}
	publishFile := ops.link
	if force {
		publishFile = ops.rename
	}
	if err := publishFile(name, destination); err != nil {
		return false, &Error{Publication, err}
	}
	return true, nil
}
