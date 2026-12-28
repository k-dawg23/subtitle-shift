package subtitle

import (
	"regexp"
	"strings"
)

var inlineTimestamp = regexp.MustCompile(`<[0-9]+:[0-9]+(?::[0-9]+)?[.,][0-9]+[ \t]*>`)

// webVTTMetadata validates the file header and reserved block types. NOTE
// bodies and CSS in STYLE are opaque content within the block syntax.
func webVTTMetadata(content, newline string, line int, seenCue bool) (bool, error) {
	first, body, hasBody := strings.Cut(content, newline)
	kind, headerText := splitToken(first)
	if line == 1 {
		if kind != "WEBVTT" || strings.Contains(first, "-->") {
			return false, lineError(line, "invalid WEBVTT header")
		}
		if hasTimestampMap(headerText) {
			return false, lineError(line, "unsupported X-TIMESTAMP-MAP")
		}
		if hasBody {
			for headerLine := range strings.SplitSeq(body, newline) {
				line++
				if hasTimestampMap(headerLine) {
					return false, lineError(line, "unsupported X-TIMESTAMP-MAP")
				}
				if strings.Contains(headerLine, "-->") {
					return false, lineError(line, "missing blank separator after WEBVTT header")
				}
			}
			return false, lineError(2, "unsupported WebVTT header structure")
		}
		return true, nil
	}
	if hasTimestampMap(first) {
		return false, lineError(line, "unsupported X-TIMESTAMP-MAP")
	}
	if kind == "WEBVTT" {
		return false, lineError(line, "unexpected WEBVTT header")
	}

	kind = strings.TrimRight(first, " \t")
	if kind != "STYLE" && kind != "REGION" {
		if first == "NOTE" || strings.HasPrefix(first, "NOTE ") || strings.HasPrefix(first, "NOTE\t") {
			return true, metadataArrowError(content, newline, line, "NOTE")
		}
		return false, nil
	}
	if seenCue {
		return false, lineError(line, kind+" block after the first WebVTT cue")
	}
	if strings.Trim(body, " \t\r\n") == "" {
		return false, lineError(line, "empty WebVTT "+kind+" block")
	}
	if err := metadataArrowError(content, newline, line, kind); err != nil {
		return false, err
	}
	if kind == "REGION" && !validSettings(body, true) {
		return false, lineError(line+1, "invalid or unsupported WebVTT region settings")
	}
	return true, nil
}

func hasTimestampMap(s string) bool {
	rest, found := strings.CutPrefix(strings.TrimLeft(s, " \t"), "X-TIMESTAMP-MAP")
	rest = strings.TrimLeft(rest, " \t")
	return found && (rest == "" || rest[0] == '=' || rest[0] == ':')
}

func metadataArrowError(content, newline string, line int, kind string) error {
	for text := range strings.SplitSeq(content, newline) {
		if strings.Contains(text, "-->") {
			return lineError(line, "unexpected timing arrow in WebVTT "+kind+" block")
		}
		line++
	}
	return nil
}

// Settings are validated as tokens but rendered from their original bytes.
func validSettings(s string, region bool) bool {
	separators := " \t"
	if region {
		separators += "\r\n"
	}
	seen := make(map[string]bool)
	for s = strings.TrimLeft(s, separators); s != ""; s = strings.TrimLeft(s, separators) {
		token := s
		if i := strings.IndexAny(s, separators); i >= 0 {
			token, s = s[:i], s[i:]
		} else {
			s = ""
		}
		name, value, ok := strings.Cut(token, ":")
		if !ok || value == "" || seen[name] || strings.Contains(value, "-->") {
			return false
		}
		if region && !validRegionSetting(name, value) || !region && !validCueSetting(name, value) {
			return false
		}
		seen[name] = true
	}
	return !region || seen["id"]
}

func validRegionSetting(name, value string) bool {
	switch name {
	case "id":
		return true
	case "width":
		return percentage(value)
	case "lines":
		return asciiDigits(value)
	case "regionanchor", "viewportanchor":
		x, y, ok := strings.Cut(value, ",")
		return ok && percentage(x) && percentage(y)
	case "scroll":
		return value == "up"
	default:
		return false
	}
}

func validCueSetting(name, value string) bool {
	switch name {
	case "vertical":
		return value == "rl" || value == "lr"
	case "line":
		position, alignment, aligned := strings.Cut(value, ",")
		return (percentage(position) || asciiDigits(strings.TrimPrefix(position, "-"))) &&
			(!aligned || alignment == "start" || alignment == "center" || alignment == "end")
	case "position":
		position, alignment, aligned := strings.Cut(value, ",")
		return percentage(position) && (!aligned || alignment == "line-left" || alignment == "center" || alignment == "line-right")
	case "size":
		return percentage(value)
	case "align":
		return value == "start" || value == "center" || value == "end" || value == "left" || value == "right"
	case "region":
		return true
	default:
		return false
	}
}

func percentage(s string) bool {
	number, ok := strings.CutSuffix(s, "%")
	if !ok {
		return false
	}
	whole, fraction, decimal := strings.Cut(number, ".")
	if !asciiDigits(whole) || (decimal && !asciiDigits(fraction)) {
		return false
	}
	whole = strings.TrimLeft(whole, "0")
	return len(whole) < 3 || (whole == "100" && strings.Trim(fraction, "0") == "")
}
