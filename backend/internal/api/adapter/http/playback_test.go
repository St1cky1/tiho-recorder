package http

import "testing"

func TestParseRange(t *testing.T) {
	const size = 1000
	for _, tc := range []struct {
		header          string
		start, length   int64
		partial, wantOK bool
	}{
		{"", 0, size, false, true},
		{"bytes=0-", 0, size, true, true},
		{"bytes=0-1", 0, 2, true, true}, // так начинает AVPlayer
		{"bytes=100-199", 100, 100, true, true},
		{"bytes=900-5000", 900, 100, true, true},
		{"bytes=-100", 900, 100, true, true},
		{"bytes=-5000", 0, size, true, true},
		{"bytes=1000-", 0, 0, false, false},
		{"bytes=-0", 0, 0, false, false},
		{"bytes=0-1,5-9", 0, size, false, true}, // несколько диапазонов — весь файл
		{"bytes=abc", 0, size, false, true},
		{"bytes=9-1", 0, size, false, true},
		{"items=0-1", 0, size, false, true},
	} {
		start, length, partial, ok := parseRange(tc.header, size)
		if start != tc.start || length != tc.length || partial != tc.partial || ok != tc.wantOK {
			t.Errorf("%q: got %d+%d partial=%v ok=%v", tc.header, start, length, partial, ok)
		}
	}
}
