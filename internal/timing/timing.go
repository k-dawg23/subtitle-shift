// Package timing implements exact millisecond duration and cue arithmetic.
package timing

import (
	"errors"
	"math"
	"strconv"
	"strings"
)

const MaxTimestamp int64 = 359999999

var ErrInvalid = errors.New("invalid duration")
var ErrOverflow = errors.New("millisecond arithmetic overflow")
var ErrNegative = errors.New("negative timestamp")
var ErrTimestampRange = errors.New("timestamp exceeds supported range")

// ParseDuration accepts only the restricted duration syntax in the specification.
func ParseDuration(s string) (int64, error) {
	if s == "" {
		return 0, ErrInvalid
	}
	neg := false
	if s[0] == '+' || s[0] == '-' {
		neg = s[0] == '-'
		s = s[1:]
	}
	if s == "0" {
		return 0, nil
	}
	if s == "" {
		return 0, ErrInvalid
	}
	limit := uint64(math.MaxInt64)
	if neg {
		limit++
	}
	var total uint64
	for len(s) > 0 {
		i := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == 0 {
			return 0, ErrInvalid
		}
		whole, err := strconv.ParseUint(s[:i], 10, 64)
		if err != nil {
			return 0, ErrOverflow
		}
		s = s[i:]
		frac := uint64(0)
		hasFrac := false
		if strings.HasPrefix(s, ".") {
			hasFrac = true
			s = s[1:]
			n := 0
			for n < len(s) && s[n] >= '0' && s[n] <= '9' {
				n++
			}
			if n < 1 || n > 3 {
				return 0, ErrInvalid
			}
			frac, _ = strconv.ParseUint(s[:n], 10, 64)
			for j := n; j < 3; j++ {
				frac *= 10
			}
			s = s[n:]
		}
		var factor uint64
		switch {
		case strings.HasPrefix(s, "ms"):
			factor = 1
			s = s[2:]
		case strings.HasPrefix(s, "h"):
			factor = 3600000
			s = s[1:]
		case strings.HasPrefix(s, "m"):
			factor = 60000
			s = s[1:]
		case strings.HasPrefix(s, "s"):
			factor = 1000
			s = s[1:]
		default:
			return 0, ErrInvalid
		}
		if hasFrac && factor != 1000 {
			return 0, ErrInvalid
		}
		if whole > (limit-total)/factor {
			return 0, ErrOverflow
		}
		total += whole * factor
		if frac > limit-total {
			return 0, ErrOverflow
		}
		total += frac
	}
	if neg {
		if total == uint64(math.MaxInt64)+1 {
			return math.MinInt64, nil
		}
		return -int64(total), nil
	}
	return int64(total), nil
}

func add(a, b int64) (int64, error) {
	if b > 0 && a > math.MaxInt64-b || b < 0 && a < math.MinInt64-b {
		return 0, ErrOverflow
	}
	return a + b, nil
}

type CueResult struct {
	Start, End       int64
	Removed, Clipped bool
}

// Shift applies the negative policy after checking both endpoint additions.
func Shift(start, end, offset int64, policy string) (CueResult, error) {
	if start < 0 || end <= start || end > MaxTimestamp {
		return CueResult{}, errors.New("invalid cue timing")
	}
	if policy != "clip" && policy != "error" {
		return CueResult{}, errors.New("invalid negative policy")
	}
	a, e := add(start, offset)
	if e != nil {
		return CueResult{}, e
	}
	b, e := add(end, offset)
	if e != nil {
		return CueResult{}, e
	}
	if policy == "error" && (a < 0 || b < 0) {
		return CueResult{}, ErrNegative
	}
	if policy == "clip" && b <= 0 {
		return CueResult{Removed: true}, nil
	}
	clipped := a < 0
	if clipped {
		a = 0
	}
	if a > MaxTimestamp || b > MaxTimestamp {
		return CueResult{}, ErrTimestampRange
	}
	return CueResult{Start: a, End: b, Clipped: clipped}, nil
}
