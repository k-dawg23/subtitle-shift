package timing

import (
	"math"
	"testing"
)

func TestParseDuration(t *testing.T) {
	tests := []struct {
		s    string
		want int64
		bad  bool
	}{{"0", 0, false}, {"+0", 0, false}, {"-750ms", -750, false}, {"1h2m3.125s", 3723125, false}, {"1.5s", 1500, false}, {"9223372036854775807ms", math.MaxInt64, false}, {"-9223372036854775808ms", math.MinInt64, false}, {"9223372036854775808ms", 0, true}, {"1.0000s", 0, true}, {"1.5m", 0, true}, {"1us", 0, true}, {"1", 0, true}, {"1s-2s", 0, true}, {"", 0, true}}
	for _, tt := range tests {
		t.Run(tt.s, func(t *testing.T) {
			got, err := ParseDuration(tt.s)
			if (err != nil) != tt.bad || !tt.bad && got != tt.want {
				t.Fatalf("got %d, %v", got, err)
			}
		})
	}
}
func TestShift(t *testing.T) {
	tests := []struct {
		start, end, off int64
		policy          string
		want            CueResult
		bad             bool
	}{{100, 200, -200, "clip", CueResult{Removed: true}, false}, {100, 201, -200, "clip", CueResult{Start: 0, End: 1, Clipped: true}, false}, {100, 200, -100, "clip", CueResult{Start: 0, End: 100}, false}, {100, 200, -101, "error", CueResult{}, true}, {100, 200, -100, "error", CueResult{Start: 0, End: 100}, false}, {0, 1, math.MaxInt64, "clip", CueResult{}, true}, {MaxTimestamp - 1, MaxTimestamp, 1, "clip", CueResult{}, true}}
	for _, tt := range tests {
		got, err := Shift(tt.start, tt.end, tt.off, tt.policy)
		if (err != nil) != tt.bad || !tt.bad && got != tt.want {
			t.Errorf("%+v: got %+v %v", tt, got, err)
		}
	}
}
func FuzzParseDuration(f *testing.F) {
	for _, s := range []string{"0", "-1.5s", "1h2m3s", "1.0000s"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) { _, _ = ParseDuration(s) })
}

func TestDurationBoundaries(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  int64
	}{
		{"-0", 0}, {"00h0m0.000s", 0}, {"1m30s", 90000}, {"1.01s", 1010},
		{"+1.001s2ms", 1003}, {"00001h500ms1m", 3660500},
		{"9223372036854775.807s", math.MaxInt64},
		{"-9223372036854775.808s", math.MinInt64},
		{"9223372036854775806ms1ms", math.MaxInt64},
		{"-9223372036854775807ms1ms", math.MinInt64},
	} {
		got, err := ParseDuration(tc.input)
		if err != nil || got != tc.want {
			t.Errorf("ParseDuration(%q) = %d, %v; want %d", tc.input, got, err, tc.want)
		}
	}
	for _, s := range []string{
		"00", "+", "--0", "1s+2s", ".1s", "1.s", "1..1s", "1.1ms", "1.1h",
		"1ns", "1µs", "1d", "1S", "１s", "1s ", "1 m", "1s2",
		"9223372036854775807ms1ms", "-9223372036854775808ms1ms",
		"9223372036854775.808s", "-9223372036854775.809s", "9223372036854775807h",
		"18446744073709551616ms",
	} {
		if _, err := ParseDuration(s); err == nil {
			t.Errorf("unexpectedly accepted %q", s)
		}
	}
}

func TestArithmeticBoundaries(t *testing.T) {
	if _, err := add(math.MinInt64, -1); err != ErrOverflow {
		t.Errorf("underflow error = %v", err)
	}
	if _, err := add(math.MaxInt64, 1); err != ErrOverflow {
		t.Errorf("overflow error = %v", err)
	}
	if got, err := Shift(0, 1, math.MinInt64, "clip"); err != nil || !got.Removed {
		t.Errorf("minimum offset should remove an entirely negative cue: %+v, %v", got, err)
	}
	if got, err := Shift(0, 100, -101, "clip"); err != nil || !got.Removed {
		t.Errorf("adjusted end below zero should remove cue: %+v, %v", got, err)
	}
	if got, err := Shift(1, 2, math.MaxInt64-1, "clip"); err != ErrOverflow || got != (CueResult{}) {
		t.Errorf("end overflow with representable start: %+v, %v", got, err)
	}
	if got, err := Shift(0, 2, MaxTimestamp-2, "clip"); err != nil || got.End != MaxTimestamp {
		t.Errorf("maximum timestamp should be accepted: %+v, %v", got, err)
	}
}
