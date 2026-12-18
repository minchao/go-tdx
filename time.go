package tdx

import (
	"fmt"
	"time"
)

// Taipei is the time zone of TDX times without an offset. Taiwan has not
// observed daylight saving time since 1979, so a fixed zone avoids depending
// on the time zone database.
var Taipei = time.FixedZone("Asia/Taipei", 8*60*60)

var timeLayouts = []struct {
	layout string
	zoned  bool
}{
	{time.RFC3339Nano, true},
	{"2006-01-02T15:04:05.999999999", false},
	{"2006-01-02T15:04", false},
	{"2006-01-02 15:04:05", false},
	{"2006-01-02 15:04", false},
	{"2006-01-02", false},
}

// ParseTime parses a TDX date or time value. TDX returns them as strings in
// several formats, such as "2026-12-19T11:40:00+08:00", "2026-12-19T11:40"
// and "2026-12-19"; values without an offset are taken as Taipei time.
func ParseTime(s string) (time.Time, error) {
	for _, l := range timeLayouts {
		var t time.Time
		var err error
		if l.zoned {
			t, err = time.Parse(l.layout, s)
		} else {
			t, err = time.ParseInLocation(l.layout, s, Taipei)
		}
		if err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("tdx: cannot parse time %q", s)
}
