package subtitle

import (
	"bytes"
	"errors"
	"testing"
	"testing/iotest"
)

func TestInput(t *testing.T) {
	for _, tt := range []struct {
		data string
		bad  bool
	}{{"", true}, {"\xff", true}, {"a\r", true}, {"a\r\nb\n", true}, {"\xef\xbb\xbfa\r\nb", false}, {"a\nb\n", false}} {
		_, err := ReadInput(bytes.NewBufferString(tt.data))
		if (err != nil) != tt.bad {
			t.Errorf("%q: %v", tt.data, err)
		}
	}
	for _, n := range []int{MaxInputBytes, MaxInputBytes + 1} {
		_, err := ReadInput(bytes.NewReader(bytes.Repeat([]byte("x"), n)))
		if (err != nil) != (n > MaxInputBytes) {
			t.Errorf("size %d: %v", n, err)
		}
	}
}
func FuzzValidateInput(f *testing.F) {
	f.Add([]byte("WEBVTT\n\n"))
	f.Add([]byte("a\r\nb\n"))
	f.Fuzz(func(t *testing.T, b []byte) { _, _ = ValidateInput(b) })
}

func TestInputMetadataAndReadError(t *testing.T) {
	for _, tc := range []struct {
		data, newline string
		bom, final    bool
	}{
		{"\ufeffWEBVTT", "", true, false},
		{"WEBVTT\n\n", "\n", false, true},
		{"\ufeffWEBVTT\r\n\r\nNOTE café", "\r\n", true, false},
		{"WEBVTT\r\n", "\r\n", false, true},
	} {
		input, err := ReadInput(iotest.OneByteReader(bytes.NewBufferString(tc.data)))
		if err != nil || input.BOM != tc.bom || input.Newline != tc.newline ||
			input.FinalNewline != tc.final || string(input.Bytes) != tc.data {
			t.Errorf("metadata for %q: %+v, %v", tc.data, input, err)
		}
	}
	readErr := errors.New("synthetic read failure")
	if input, err := ReadInput(iotest.ErrReader(readErr)); !errors.Is(err, readErr) || input.Bytes != nil {
		t.Errorf("failed reader returned %+v, %v", input, err)
	}
}
