// Package subtitle validates bounded subtitle input independently of publication.
package subtitle

import (
	"bytes"
	"io"
	"unicode/utf8"
)

const MaxInputBytes = 16 * 1024 * 1024

// InputError reports a size, encoding or line-ending problem in the file.
type InputError string

const (
	ErrEmptyInput   InputError = "empty input"
	ErrInputTooBig  InputError = "input exceeds 16 MiB"
	ErrInvalidUTF8  InputError = "invalid UTF-8"
	ErrStandaloneCR InputError = "standalone carriage return"
	ErrMixedNewline InputError = "mixed line endings"
)

func (e InputError) Error() string { return string(e) }

type Input struct {
	Bytes        []byte
	BOM          bool
	Newline      string
	FinalNewline bool
}

// ReadInput reads at most one byte beyond the limit, including any BOM.
func ReadInput(r io.Reader) (Input, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxInputBytes+1))
	if err != nil {
		return Input{}, err
	}
	if len(data) > MaxInputBytes {
		return Input{}, ErrInputTooBig
	}
	return ValidateInput(data)
}
func ValidateInput(data []byte) (Input, error) {
	if len(data) == 0 {
		return Input{}, ErrEmptyInput
	}
	if len(data) > MaxInputBytes {
		return Input{}, ErrInputTooBig
	}
	if !utf8.Valid(data) {
		return Input{}, ErrInvalidUTF8
	}
	out := Input{Bytes: data, BOM: bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf})}
	style := ""
	for i := 0; i < len(data); i++ {
		if data[i] == '\r' {
			if i+1 >= len(data) || data[i+1] != '\n' {
				return Input{}, ErrStandaloneCR
			}
			if style == "\n" {
				return Input{}, ErrMixedNewline
			}
			style = "\r\n"
			i++
		} else if data[i] == '\n' {
			if style == "\r\n" {
				return Input{}, ErrMixedNewline
			}
			style = "\n"
		}
	}
	out.Newline = style
	out.FinalNewline = data[len(data)-1] == '\n'
	return out, nil
}
