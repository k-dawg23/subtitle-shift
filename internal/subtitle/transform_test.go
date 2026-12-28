package subtitle

import (
	"bytes"
	"math"
	"strings"
	"testing"
)

func TestTransformExactBytes(t *testing.T) {
	const srt = "\ufeff007\r\n00:00:01,500\t-->  00:00:02,500\r\nOlá <i>世界</i>  \r\n    \r\n00:00:00,100\r\n\r\n\r\n9\r\n00:00:00,500 --> 00:00:02,000\r\nlater in the file"
	const vtt = "\ufeffWEBVTT\tEnglish captions\r\n\r\n" +
		"NOTE\tIntro 59:59.500\r\nX-TIMESTAMP-MAP is mentioned here\r\n\r\n" +
		"STYLE \r\n::cue { color: red; }\r\n\r\n\r\n" +
		"REGION\t\r\nid:caption width:50% lines:3\r\nregionanchor:0%,100% viewportanchor:10%,90% scroll:up\r\n\r\n" +
		"ident café\r\n59:59.500 \t-->\t59:59.900  align:start\tregion:caption \r\n<v Ana>Olá</v> \r\n59:59.500\r\n\r\n" +
		"59:59.500 --> 01:00:01.000\r\nEqual start and overlap\r\n\r\nNOTE after 01:00:01.000\r\n"
	for _, tc := range []struct {
		name, format, input, want  string
		offset                     int64
		in, kept, removed, clipped int
	}{
		{"SRT shift, original order and identifiers", ".SRT", srt,
			strings.Replace(strings.Replace(srt, "00:00:01,500\t-->  00:00:02,500", "00:00:02,500\t-->  00:00:03,500", 1),
				"00:00:00,500 --> 00:00:02,000", "00:00:01,500 --> 00:00:03,000", 1), 1000, 2, 2, 0, 0},
		{"SRT removal makes renumbering necessary", ".srt",
			"007\n00:00:00,000 --> 00:00:01,000\na\n\n\n9\n00:00:00,900 --> 00:00:01,001\nb\n\n11\n00:00:01,000 --> 00:00:03,000\nc\n",
			"1\n00:00:00,000 --> 00:00:00,001\nb\n\n2\n00:00:00,000 --> 00:00:02,000\nc\n", -1000, 3, 2, 1, 1},
		{"SRT remove middle and tail", ".srt",
			"07\n00:00:02,000 --> 00:00:03,000\na\n\n\n08\n00:00:00,010 --> 00:00:00,100\nb\n\n09\n00:00:02,000 --> 00:00:03,000\nc\n\n010\n00:00:00,010 --> 00:00:00,100\nd\n\n",
			"1\n00:00:01,900 --> 00:00:02,900\na\n\n\n2\n00:00:01,900 --> 00:00:02,900\nc\n\n", -100, 4, 2, 2, 0},
		{"WebVTT metadata, order, and hour expansion", ".VTT", vtt,
			strings.Replace(strings.Replace(vtt, "59:59.500 \t-->\t59:59.900", "01:00:00.500 \t-->\t01:00:00.900", 1),
				"59:59.500 --> 01:00:01.000", "01:00:00.500 --> 01:00:02.000", 1), 1000, 2, 2, 0, 0},
		{"WebVTT removal on both sides of NOTE", ".vtt",
			"WEBVTT\n\n\nA\n00:00.000 --> 00:00.500\nremove\n\nNOTE intact\n\n\nB\n00:00.250 --> 00:01.000\nremove\n\nC\n00:00.999 --> 00:01.001\nkeep",
			"WEBVTT\n\n\nNOTE intact\n\n\nC\n00:00.000 --> 00:00.001\nkeep", -1000, 3, 1, 2, 1},
		{"WebVTT all cues removed and no final newline", ".vtt",
			"\ufeffWEBVTT\r\n\r\nNOTE head\r\n\r\n00:00.000 --> 00:00.005\r\nx",
			"\ufeffWEBVTT\r\n\r\nNOTE head", -6, 1, 0, 1, 0},
		{"WebVTT header left after removing final cue", ".vtt",
			"WEBVTT\n\n00:00.000 --> 00:00.005\nx\n", "WEBVTT\n", -5, 1, 0, 1, 0},
		{"WebVTT header text can name unsupported syntax", ".vtt",
			"WEBVTT X-TIMESTAMP-MAP example", "WEBVTT X-TIMESTAMP-MAP example", math.MaxInt64, 0, 0, 0, 0},
		{"WebVTT header only", ".vtt", "WEBVTT\tTitle", "WEBVTT\tTitle", math.MaxInt64, 0, 0, 0, 0},
		{"WebVTT cue-free metadata", ".vtt", "WEBVTT\n\nNOTE\n\n", "WEBVTT\n\nNOTE\n\n", -5, 0, 0, 0, 0},
		{"SRT crosses a minute and an hour", ".srt",
			"9\n00:00:59,999 --> 00:59:59,999\nx\n", "9\n00:01:00,000 --> 01:00:00,000\nx\n", 1, 1, 1, 0, 0},
		{"WebVTT crosses a minute and keeps explicit hours", ".vtt",
			"WEBVTT\n\n00:59.999 --> 00:02:00.000\nx", "WEBVTT\n\n01:00.000 --> 00:02:00.001\nx", 1, 1, 1, 0, 0},
		{"WebVTT crosses back under one hour", ".vtt",
			"WEBVTT\n\n01:00:00.000 --> 01:00:00.005\nx", "WEBVTT\n\n00:59:59.999 --> 01:00:00.004\nx", -1, 1, 1, 0, 0},
		{"SRT reaches the upper range", ".srt",
			"1\n99:59:59,997 --> 99:59:59,998\nx", "1\n99:59:59,998 --> 99:59:59,999\nx", 1, 1, 1, 0, 0},
		{"WebVTT reaches the upper range", ".vtt",
			"WEBVTT\n\n99:59:59.997 --> 99:59:59.998\nx", "WEBVTT\n\n99:59:59.998 --> 99:59:59.999\nx", 1, 1, 1, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertTransform(t, tc.input, tc.input, tc.format, 0, "clip", tc.in, tc.in, 0, 0)
			assertTransform(t, tc.input, tc.want, tc.format, tc.offset, "clip", tc.in, tc.kept, tc.removed, tc.clipped)
			assertTransform(t, tc.want, tc.want, tc.format, 0, "error", tc.kept, tc.kept, 0, 0)
		})
	}
}

func assertTransform(t *testing.T, input, want, format string, offset int64, policy string, in, kept, removed, clipped int) {
	t.Helper()
	data := []byte(input)
	got, err := Transform(data, format, offset, policy)
	if err != nil {
		t.Fatal(err)
	}
	if string(got.Data) != want {
		t.Fatalf("output bytes:\n got %q\nwant %q", got.Data, want)
	}
	if got.Input != in || got.Retained != kept || got.Removed != removed || got.Clipped != clipped {
		t.Fatalf("counts got %d/%d/%d/%d, want %d/%d/%d/%d",
			got.Input, got.Retained, got.Removed, got.Clipped, in, kept, removed, clipped)
	}
	if string(data) != input {
		t.Fatal("input bytes were mutated")
	}
}

func TestTransformErrorPolicy(t *testing.T) {
	assertTransform(t, "7\n00:00:01,000 --> 00:00:02,000\nx",
		"7\n00:00:00,000 --> 00:00:01,000\nx", ".srt", -1000, "error", 1, 1, 0, 0)
	assertTransform(t, "WEBVTT\n\nid\n00:01.000 --> 00:02.000\nx",
		"WEBVTT\n\nid\n00:00.000 --> 00:01.000\nx", ".vtt", -1000, "error", 1, 1, 0, 0)
}

func TestTransformRejects(t *testing.T) {
	const srt = "1\n00:00:00,000 --> 00:00:00,001\nprivate text"
	const vtt = "WEBVTT\n\n00:00.000 --> 00:01.000\nprivate text"
	for _, tc := range []struct {
		name, format, input, diagnostic string
		offset                          int64
		policy                          string
	}{
		{"empty file", ".srt", "", "empty input", 0, "clip"},
		{"blank SRT", ".srt", "\n\n", "no cues", 0, "clip"},
		{"all removed", ".srt", srt, "removes all", -1, "clip"},
		{"error at negative endpoint", ".srt", srt, "cue 1 (line 1): negative timestamp", -1, "error"},
		{"error at negative WebVTT endpoint", ".vtt", vtt, "cue 1 (line 3): negative timestamp", -1, "error"},
		{"signed overflow", ".srt", srt, "arithmetic overflow", math.MaxInt64, "clip"},
		{"signed overflow WebVTT", ".vtt", vtt, "arithmetic overflow", math.MaxInt64, "clip"},
		{"retained range", ".srt", "1\n99:59:59,998 --> 99:59:59,999\nx", "exceeds supported range", 1, "clip"},
		{"retained range WebVTT", ".vtt", "WEBVTT\n\n99:59:59.998 --> 99:59:59.999\nx", "exceeds supported range", 1, "clip"},
		{"bad policy", ".srt", srt, "invalid negative policy", 0, "invalid"},
		{"bad format", ".txt", srt, "unsupported subtitle format", 0, "clip"},
		{"SRT extension mismatch", ".srt", vtt, "SRT cue identifier", 0, "clip"},
		{"WebVTT extension mismatch", ".vtt", srt, "WEBVTT header", 0, "clip"},
		{"invalid UTF-8", ".srt", srt + "\xff", "invalid UTF-8", 0, "clip"},
		{"mixed newline", ".vtt", vtt + "\r\n", "mixed line endings", 0, "clip"},
		{"standalone CR", ".srt", srt + "\r", "standalone carriage return", 0, "clip"},
		{"SRT no text", ".srt", "1\n00:00:00,000 --> 00:00:01,000\n", "missing cue text", 0, "clip"},
		{"SRT missing timing", ".srt", "1\n\n", "missing SRT cue timing", 0, "clip"},
		{"SRT no separator", ".srt", srt + "\n2\n00:00:01,000 --> 00:00:02,000\ntext", "missing blank separator", 0, "clip"},
		{"SRT coordinates", ".srt", "1\n00:00:00,000 --> 00:00:01,000 X1:2\nx", "timing extension", 0, "clip"},
		{"SRT timestamp punctuation", ".srt", "1\n00:00:00.000 --> 00:00:01,000\nx", "invalid cue start", 0, "clip"},
		{"SRT timestamp width", ".srt", "1\n0:00:00,000 --> 00:00:01,000\nx", "invalid cue start", 0, "clip"},
		{"SRT timestamp second overflow", ".srt", "1\n00:00:60,000 --> 00:00:01,000\nx", "invalid cue start", 0, "clip"},
		{"SRT timestamp minute overflow", ".srt", "1\n00:60:00,000 --> 00:00:01,000\nx", "invalid cue start", 0, "clip"},
		{"SRT equal endpoints", ".srt", "1\n00:00:00,000 --> 00:00:00,000\nx", "invalid cue end", 0, "clip"},
		{"WebVTT missing separator", ".vtt", "WEBVTT\n00:00.000 --> 00:01.000\nx", "line 2: missing blank separator", 0, "clip"},
		{"WebVTT header structure", ".vtt", "WEBVTT\nKind: captions\n\n", "unsupported WebVTT header structure", 0, "clip"},
		{"WebVTT unrecognised block", ".vtt", "WEBVTT\n\nCHAPTERS\nintro", "invalid cue timing", 0, "clip"},
		{"WebVTT repeated header", ".vtt", "WEBVTT\n\nWEBVTT", "unexpected WEBVTT header", 0, "clip"},
		{"WebVTT header timestamp map", ".vtt", "WEBVTT\nX-TIMESTAMP-MAP=LOCAL:00:00:00.000,MPEGTS:0\n", "line 2: unsupported X-TIMESTAMP-MAP", 0, "clip"},
		{"WebVTT body timestamp map", ".vtt", "WEBVTT\n\nX-TIMESTAMP-MAP=LOCAL:00:00:00.000,MPEGTS:0\n", "line 3: unsupported X-TIMESTAMP-MAP", 0, "clip"},
		{"WebVTT inline timestamp", ".vtt", vtt + "<00:00.500>x", "line 4: unsupported WebVTT inline timestamp tag", 0, "clip"},
		{"WebVTT long inline timestamp", ".vtt", vtt + "<001:00:00.500>x", "inline timestamp tag", 0, "clip"},
		{"WebVTT arrow without spacing", ".vtt", "WEBVTT\n\n00:00.000-->00:01.000\nx", "timing separator", 0, "clip"},
		{"WebVTT requires hours at 60 minutes", ".vtt", "WEBVTT\n\n00:01.000 --> 60:00.000\nx", "invalid cue end", 0, "clip"},
		{"WebVTT timestamp range", ".vtt", "WEBVTT\n\n00:01.000 --> 100:00:00.000\nx", "invalid cue end", 0, "clip"},
		{"WebVTT decreasing starts", ".vtt", vtt + "\n\n00:02.000 --> 00:03.000\nx\n\n00:01.000 --> 00:02.000\ny", "start decreases", 0, "clip"},
		{"WebVTT no separator", ".vtt", vtt + "\nnext\n00:01.000 --> 00:02.000\nx", "timing arrow in cue text", 0, "clip"},
		{"WebVTT missing text", ".vtt", "WEBVTT\n\n00:00.000 --> 00:01.000", "missing cue text", 0, "clip"},
		{"WebVTT unsupported setting", ".vtt", "WEBVTT\n\n00:00.000 --> 00:01.000 pause:yes\nx", "cue settings", 0, "clip"},
		{"WebVTT malformed setting", ".vtt", "WEBVTT\n\n00:00.000 --> 00:01.000 align\nx", "cue settings", 0, "clip"},
		{"WebVTT duplicated setting", ".vtt", "WEBVTT\n\n00:00.000 --> 00:01.000 align:start align:end\nx", "cue settings", 0, "clip"},
		{"WebVTT invalid percentage", ".vtt", "WEBVTT\n\n00:00.000 --> 00:01.000 size:100.1%\nx", "cue settings", 0, "clip"},
		{"WebVTT empty STYLE", ".vtt", "WEBVTT\n\nSTYLE\t\n", "empty WebVTT STYLE", 0, "clip"},
		{"WebVTT empty REGION", ".vtt", "WEBVTT\n\nREGION\n", "empty WebVTT REGION", 0, "clip"},
		{"WebVTT NOTE absorbs timing", ".vtt", "WEBVTT\n\nNOTE\n00:00.000 --> 00:01.000\nx", "timing arrow in WebVTT NOTE", 0, "clip"},
		{"WebVTT STYLE absorbs timing", ".vtt", "WEBVTT\n\nSTYLE\n00:00.000 --> 00:01.000\nx", "timing arrow in WebVTT STYLE", 0, "clip"},
		{"WebVTT REGION absorbs timing", ".vtt", "WEBVTT\n\nREGION\nid:left\n00:00.000 --> 00:01.000\nx", "timing arrow in WebVTT REGION", 0, "clip"},
		{"WebVTT missing REGION id", ".vtt", "WEBVTT\n\nREGION\nwidth:10%", "region settings", 0, "clip"},
		{"WebVTT malformed REGION anchor", ".vtt", "WEBVTT\n\nREGION\nid:left regionanchor:5%,30", "region settings", 0, "clip"},
		{"WebVTT late STYLE", ".vtt", vtt + "\n\nSTYLE\n::cue { color: red }", "STYLE block after", 0, "clip"},
		{"WebVTT late REGION", ".vtt", vtt + "\n\nREGION\nid:left", "REGION block after", -1000, "clip"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Transform([]byte(tc.input), tc.format, tc.offset, tc.policy)
			if err == nil || !strings.Contains(err.Error(), tc.diagnostic) || strings.Contains(err.Error(), "private text") {
				t.Fatalf("expected diagnostic containing %q without cue text, got %v", tc.diagnostic, err)
			}
			if got.Data != nil || got.Input != 0 || got.Retained != 0 || got.Removed != 0 || got.Clipped != 0 {
				t.Fatal("returned a partial result on error")
			}
		})
	}
}

func TestTransformInputLimit(t *testing.T) {
	for _, tc := range []struct{ format, prefix string }{
		{".srt", "\ufeff1\r\n00:00:00,000 --> 00:00:01,000\r\n"},
		{".vtt", "\ufeffWEBVTT\r\n\r\n00:00.000 --> 00:01.000\r\n"},
	} {
		t.Run(tc.format, func(t *testing.T) {
			data := make([]byte, MaxInputBytes+1)
			copy(data, tc.prefix)
			for i := len(tc.prefix); i < len(data); i++ {
				data[i] = 'x'
			}
			got, err := Transform(data[:MaxInputBytes], tc.format, 1, "clip")
			if err != nil || got.Retained != 1 || !bytes.Equal(got.Data[len(tc.prefix):], data[len(tc.prefix):MaxInputBytes]) {
				t.Fatalf("16 MiB with a long cue line: %v", err)
			}
			if _, err := Transform(data, tc.format, 0, "clip"); err == nil || !strings.Contains(err.Error(), "16 MiB") {
				t.Fatalf("16 MiB + 1 byte: %v", err)
			}
		})
	}
}

func FuzzTransform(f *testing.F) {
	f.Add([]byte("1\n00:00:00,000 --> 00:00:01,000\ntext\n"), false, int64(1), false)
	f.Add([]byte("WEBVTT\n\n"), true, int64(0), true)
	f.Add([]byte("WEBVTT\n\nNOTE before\n\n59:59.500 --> 59:59.900 align:start\ntext"), true, int64(1000), false)
	f.Add([]byte("WEBVTT\n\n00:00.000 --> 00:00.500\nx\n\n00:00.250 --> 00:01.000\ny\n\n"), true, int64(-500), false)
	f.Add([]byte("WEBVTT\n\nREGION\nid:test width:10.5%\n\n00:01.000 --> 00:02.000 region:test\nx"), true, int64(-2000), false)
	f.Fuzz(func(t *testing.T, b []byte, vtt bool, offset int64, strict bool) {
		format, policy := ".srt", "clip"
		if vtt {
			format = ".vtt"
		}
		if strict {
			policy = "error"
		}
		identity, err := Transform(b, format, 0, policy)
		if err != nil {
			return
		}
		if !bytes.Equal(b, identity.Data) {
			t.Fatal("zero offset changed bytes")
		}
		got, err := Transform(b, format, offset, policy)
		if err != nil {
			return
		}
		if identity.Input != got.Input || got.Input != got.Retained+got.Removed || got.Clipped > got.Retained {
			t.Fatal("inconsistent cue counts")
		}
		if bytes.HasSuffix(b, []byte("\n")) != bytes.HasSuffix(got.Data, []byte("\n")) {
			t.Fatal("final newline presence changed")
		}
		// Adding hours may expand a valid input past the input-size bound.
		if len(got.Data) <= MaxInputBytes {
			reparsed, err := Transform(got.Data, format, 0, "clip")
			if err != nil || reparsed.Input != got.Retained {
				t.Fatalf("output failed structural round trip: %v", err)
			}
		}
	})
}
