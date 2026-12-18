package tdx

import (
	"testing"
	"time"
)

func TestParseTime(t *testing.T) {
	for in, want := range map[string]time.Time{
		"2026-12-19T11:40:00+08:00":   time.Date(2026, 12, 19, 11, 40, 0, 0, Taipei),
		"2026-12-19T03:40:00Z":        time.Date(2026, 12, 19, 11, 40, 0, 0, Taipei),
		"2026-12-19T11:40:05.123":     time.Date(2026, 12, 19, 11, 40, 5, 123e6, Taipei),
		"2026-12-19T11:40:05":         time.Date(2026, 12, 19, 11, 40, 5, 0, Taipei),
		"2026-12-19T11:40":            time.Date(2026, 12, 19, 11, 40, 0, 0, Taipei),
		"2026-12-19 11:40":            time.Date(2026, 12, 19, 11, 40, 0, 0, Taipei),
		"2026-12-19":                  time.Date(2026, 12, 19, 0, 0, 0, 0, Taipei),
		"2026-12-19T11:40:00.5+08:00": time.Date(2026, 12, 19, 11, 40, 0, 5e8, Taipei),
	} {
		got, err := ParseTime(in)
		if err != nil {
			t.Errorf("ParseTime(%q): %v", in, err)
			continue
		}
		if !got.Equal(want) {
			t.Errorf("ParseTime(%q) = %v, want %v", in, got, want)
		}
	}
	for _, in := range []string{"", "19/12/2026", "2026-12-19T25:00"} {
		if _, err := ParseTime(in); err == nil {
			t.Errorf("ParseTime(%q): want error", in)
		}
	}
}
