// Package subtitle validates bounded subtitle input independently of publication.
package subtitle

import (
	"bytes"
	"errors"
	"io"
	"unicode/utf8"
)

const MaxInputBytes = 16 * 1024 * 1024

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
		return Input{}, errors.New("input exceeds 16 MiB")
	}
	return ValidateInput(data)
}
func ValidateInput(data []byte) (Input, error) {
	if len(data) == 0 {
		return Input{}, errors.New("empty input")
	}
	if len(data) > MaxInputBytes {
		return Input{}, errors.New("input exceeds 16 MiB")
	}
	if !utf8.Valid(data) {
		return Input{}, errors.New("invalid UTF-8")
	}
	out := Input{Bytes: data, BOM: bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf})}
	style := ""
	for i := 0; i < len(data); i++ {
		if data[i] == '\r' {
			if i+1 >= len(data) || data[i+1] != '\n' {
				return Input{}, errors.New("standalone carriage return")
			}
			if style == "\n" {
				return Input{}, errors.New("mixed line endings")
			}
			style = "\r\n"
			i++
		} else if data[i] == '\n' {
			if style == "\r\n" {
				return Input{}, errors.New("mixed line endings")
			}
			style = "\n"
		}
	}
	out.Newline = style
	out.FinalNewline = data[len(data)-1] == '\n'
	return out, nil
}
