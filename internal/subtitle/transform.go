package subtitle

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/k-dawg23/subtitle-shift/internal/timing"
)

// Result contains the complete output and its cue counts. On error Transform
// returns a zero Result.
type Result struct {
	Data                              []byte
	Input, Retained, Removed, Clipped int
}

var ErrEmptySRT = errors.New("SRT has no cues")
var ErrAllSRTRemoved = errors.New("adjustment removes all SRT cues")

// StructureError locates a structural problem without carrying subtitle text.
type StructureError struct {
	Entry, Line int
	Problem     string
}

func (e *StructureError) Error() string { return fmt.Sprintf("line %d: %s", e.Line, e.Problem) }

// AdjustmentError locates the entry whose timing could not be adjusted.
type AdjustmentError struct {
	Entry, Line int
	Err         error
}

func (e *AdjustmentError) Error() string {
	return fmt.Sprintf("cue %d (line %d): %v", e.Entry, e.Line, e.Err)
}
func (e *AdjustmentError) Unwrap() error { return e.Err }

type block struct {
	start, end, next int // Content excludes the line endings after its last line.
	line             int
}

type blockReader struct {
	data, newline string
	pos, line     int
}

func (r *blockReader) blankLines() {
	for strings.HasPrefix(r.data[r.pos:], r.newline) {
		r.pos += len(r.newline)
		r.line++
	}
}

func (r *blockReader) read() block {
	b := block{start: r.pos, line: r.line}
	for r.pos < len(r.data) {
		n := strings.Index(r.data[r.pos:], r.newline)
		if n < 0 {
			r.pos = len(r.data)
			b.end = r.pos
			break
		}
		b.end = r.pos + n
		r.pos = b.end + len(r.newline)
		r.line++
		if r.pos == len(r.data) || strings.HasPrefix(r.data[r.pos:], r.newline) {
			r.blankLines()
			break
		}
	}
	b.next = r.pos
	return b
}

type span struct{ start, end int }

type cueEdit struct {
	block
	id, startTime, endTime span
	shift                  timing.CueResult
}

// Transform validates and shifts a complete SRT or WebVTT document in memory.
// The format is a case-insensitive filename extension. Data and the returned
// bytes can be used independently.
func Transform(data []byte, format string, offset int64, policy string) (Result, error) {
	vtt := strings.EqualFold(format, ".vtt")
	if !vtt && !strings.EqualFold(format, ".srt") {
		return Result{}, errors.New("unsupported subtitle format")
	}
	if policy != "clip" && policy != "error" {
		return Result{}, errors.New("invalid negative policy")
	}
	input, err := ValidateInput(data)
	if err != nil {
		return Result{}, err
	}

	r := blockReader{data: string(data), newline: input.Newline, line: 1}
	if r.newline == "" {
		r.newline = "\n"
	}
	if input.BOM {
		r.pos = 3
	}
	if vtt && r.pos == len(data) {
		return Result{}, lineError(1, "missing WEBVTT header")
	}
	var result Result
	var edits []cueEdit
	var lastBlockEnd, lastKeptEnd int
	previousStart := int64(-1)
	if !vtt {
		r.blankLines()
	}

	for r.pos < len(data) {
		b := r.read()
		lastBlockEnd = b.end
		content := r.data[b.start:b.end]
		if vtt {
			metadata, err := webVTTMetadata(content, r.newline, b.line, result.Input > 0)
			if err != nil {
				return Result{}, err
			}
			if metadata {
				lastKeptEnd = b.end
				continue
			}
		}

		edit, start, end, err := parseCue(b, content, r.newline, vtt)
		if err != nil {
			return Result{}, withEntry(err, result.Input+1)
		}
		if vtt && start < previousStart {
			return Result{}, &StructureError{Entry: result.Input + 1, Line: b.line, Problem: "WebVTT cue start decreases"}
		}
		previousStart = start
		result.Input++
		if offset == 0 {
			result.Retained++
			continue
		}
		edit.shift, err = timing.Shift(start, end, offset, policy)
		if err != nil {
			return Result{}, &AdjustmentError{Entry: result.Input, Line: b.line, Err: err}
		}
		if edit.shift.Removed {
			result.Removed++
		} else {
			lastKeptEnd = b.end
			result.Retained++
			if edit.shift.Clipped {
				result.Clipped++
			}
		}
		edits = append(edits, edit)
	}
	if !vtt && result.Retained == 0 {
		if result.Input == 0 {
			return Result{}, ErrEmptySRT
		}
		return Result{}, ErrAllSRTRemoved
	}
	if offset == 0 || result.Input == 0 {
		result.Data = bytes.Clone(data)
		return result, nil
	}

	result.Data = render(r.data, edits, vtt, result.Removed > 0, lastKeptEnd, lastBlockEnd)
	return result, nil
}

func render(data string, edits []cueEdit, vtt, removed bool, lastKeptEnd, lastBlockEnd int) []byte {
	var out bytes.Buffer
	// A removed block owns the separator after it. At EOF, remove the gap
	// before a discarded tail and carry over the original terminal newlines.
	cursor, sequence := 0, 0
	for _, edit := range edits {
		if edit.start >= lastKeptEnd {
			break
		}
		if edit.shift.Removed {
			out.WriteString(data[cursor:edit.start])
			cursor = edit.next
			continue
		}
		if !vtt && removed {
			sequence++
			out.WriteString(data[cursor:edit.id.start])
			out.WriteString(strconv.Itoa(sequence))
			cursor = edit.id.end
		}
		out.WriteString(data[cursor:edit.startTime.start])
		out.WriteString(formatTimestamp(edit.shift.Start, vtt, edit.startTime.end-edit.startTime.start == 9))
		out.WriteString(data[edit.startTime.end:edit.endTime.start])
		out.WriteString(formatTimestamp(edit.shift.End, vtt, edit.endTime.end-edit.endTime.start == 9))
		cursor = edit.endTime.end
	}
	out.WriteString(data[cursor:lastKeptEnd])
	out.WriteString(data[lastBlockEnd:])
	return out.Bytes()
}

func lineError(line int, problem string) error {
	return &StructureError{Line: line, Problem: problem}
}

func withEntry(err error, entry int) error {
	if structure, ok := err.(*StructureError); ok {
		structure.Entry = entry
	}
	return err
}

func parseCue(b block, content, newline string, vtt bool) (cueEdit, int64, int64, error) {
	line, rest, hasRest := strings.Cut(content, newline)
	edit := cueEdit{block: b}
	timingStart, timingLine := b.start, b.line
	if !vtt || !strings.Contains(line, "-->") {
		if !vtt && !asciiDigits(line) {
			return cueEdit{}, 0, 0, lineError(b.line, "invalid SRT cue identifier")
		}
		edit.id = span{b.start, b.start + len(line)}
		timingStart = edit.id.end + len(newline)
		timingLine++
		line, rest, hasRest = strings.Cut(rest, newline)
	}
	if line == "" {
		problem := "missing SRT cue timing"
		if vtt {
			problem = "unsupported WebVTT block or missing cue timing"
		}
		return cueEdit{}, 0, 0, lineError(b.line, problem)
	}

	left, right, arrow := strings.Cut(line, "-->")
	startText := strings.TrimRight(left, " \t")
	endAndSettings := strings.TrimLeft(right, " \t")
	if !arrow || len(left) == len(startText) || len(right) == len(endAndSettings) {
		return cueEdit{}, 0, 0, lineError(timingLine, "invalid cue timing separator")
	}
	endText, settings := splitToken(endAndSettings)
	if !vtt && strings.Trim(settings, " \t") != "" {
		return cueEdit{}, 0, 0, lineError(timingLine, "unsupported SRT timing extension")
	}
	if vtt && !validSettings(settings, false) {
		return cueEdit{}, 0, 0, lineError(timingLine, "invalid or unsupported WebVTT cue settings")
	}
	start, ok := parseTimestamp(startText, vtt)
	if !ok {
		return cueEdit{}, 0, 0, lineError(timingLine, "invalid cue start timestamp")
	}
	end, ok := parseTimestamp(endText, vtt)
	if !ok || end <= start {
		return cueEdit{}, 0, 0, lineError(timingLine, "invalid cue end timestamp or end is not after start")
	}
	if !hasRest {
		return cueEdit{}, 0, 0, lineError(timingLine, "missing cue text")
	}
	if err := validateCueText(rest, newline, timingLine+1, vtt); err != nil {
		return cueEdit{}, 0, 0, err
	}
	edit.startTime = span{timingStart, timingStart + len(startText)}
	endStart := timingStart + len(line) - len(endAndSettings)
	edit.endTime = span{endStart, endStart + len(endText)}
	return edit, start, end, nil
}

func validateCueText(text, newline string, line int, vtt bool) error {
	previousID := false
	for payload := range strings.SplitSeq(text, newline) {
		if vtt {
			if strings.Contains(payload, "-->") {
				return lineError(line, "unexpected WebVTT timing arrow in cue text (missing separator?)")
			}
			if inlineTimestamp.MatchString(payload) {
				return lineError(line, "unsupported WebVTT inline timestamp tag")
			}
		} else if previousID {
			left, right, arrow := strings.Cut(payload, "-->")
			_, startOK := parseTimestamp(strings.TrimRight(left, " \t"), false)
			end, _ := splitToken(strings.TrimLeft(right, " \t"))
			_, endOK := parseTimestamp(end, false)
			if arrow && startOK && endOK {
				return lineError(line, "missing blank separator before SRT cue")
			}
		}
		previousID = !vtt && asciiDigits(payload)
		line++
	}
	return nil
}

func splitToken(s string) (string, string) {
	if i := strings.IndexAny(s, " \t"); i >= 0 {
		return s[:i], s[i:]
	}
	return s, ""
}

func asciiDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func parseTimestamp(s string, vtt bool) (int64, bool) {
	sep := byte(',')
	if vtt {
		sep = '.'
	}
	var hours int64
	switch {
	case len(s) == 9 && vtt:
	case len(s) == 12 && s[2] == ':' && asciiDigits(s[:2]):
		hours = int64(s[0]-'0')*10 + int64(s[1]-'0')
		s = s[3:]
	default:
		return 0, false
	}
	if s[2] != ':' || s[5] != sep || !asciiDigits(s[:2]) || !asciiDigits(s[3:5]) || !asciiDigits(s[6:]) {
		return 0, false
	}
	minutes := int64(s[0]-'0')*10 + int64(s[1]-'0')
	seconds := int64(s[3]-'0')*10 + int64(s[4]-'0')
	if minutes > 59 || seconds > 59 {
		return 0, false
	}
	milliseconds := int64(s[6]-'0')*100 + int64(s[7]-'0')*10 + int64(s[8]-'0')
	return hours*3600000 + minutes*60000 + seconds*1000 + milliseconds, true
}

func formatTimestamp(ms int64, vtt, short bool) string {
	hours, minutes, seconds := ms/3600000, ms/60000%60, ms/1000%60
	if vtt {
		if short && hours == 0 {
			return fmt.Sprintf("%02d:%02d.%03d", minutes, seconds, ms%1000)
		}
		return fmt.Sprintf("%02d:%02d:%02d.%03d", hours, minutes, seconds, ms%1000)
	}
	return fmt.Sprintf("%02d:%02d:%02d,%03d", hours, minutes, seconds, ms%1000)
}
