package cmd

import (
	"strings"
	"testing"
	"time"

	"github.com/sangwoo-kr/ncp-cli/internal/api"
)

var argNow = time.Date(2026, 10, 7, 8, 0, 0, 123e6, time.UTC)

func TestTimeWindowDefaultsAndRelative(t *testing.T) {
	for _, tc := range []struct{ from, to, def, wantFrom, wantTo string }{
		{"", "", "24h", "2026-10-06T08:00:00Z", "2026-10-07T08:00:00Z"},
		{"7d", "1h", "24h", "2026-09-30T08:00:00Z", "2026-10-07T07:00:00Z"},
		{"", "", "7d", "2026-09-30T08:00:00Z", "2026-10-07T08:00:00Z"},
		{"2026-10-06T00:00:00+09:00", "2026-10-07T00:00:00+09:00", "24h", "2026-10-05T15:00:00Z", "2026-10-06T15:00:00Z"},
		{"2026-10-06T00:00Z", "", "24h", "2026-10-06T00:00:00Z", "2026-10-07T08:00:00Z"},
	} {
		start, end, err := timeWindow(tc.from, tc.to, tc.def, argNow)
		if err != nil {
			t.Errorf("%q %q: %v", tc.from, tc.to, err)
			continue
		}
		if got := api.ISOSeconds(start); got != tc.wantFrom {
			t.Errorf("%q start = %s, want %s", tc.from, got, tc.wantFrom)
		}
		if got := api.ISOSeconds(end); got != tc.wantTo {
			t.Errorf("%q end = %s, want %s", tc.to, got, tc.wantTo)
		}
	}
}

// 오프셋 없는 일시는 로컬 시각으로 읽는다.
func TestParseTimeZonelessIsLocal(t *testing.T) {
	got, err := parseTime("2026-10-06T09:30:00", argNow)
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 10, 6, 9, 30, 0, 0, time.Local); !got.Equal(want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// 날짜만 주면 UTC 자정으로 읽혀 KST 의도와 어긋나고, Global Edge 는 0040 으로 거부한다.
func TestTimeWindowRejects(t *testing.T) {
	for _, tc := range []struct{ from, to, want string }{
		{"2026-10-06", "", "ISO 8601"},
		{"yesterday", "", "ISO 8601"},
		{"1h", "2h", "늦다"},
		{"24h", "nope", "ISO 8601"},
	} {
		_, _, err := timeWindow(tc.from, tc.to, "24h", argNow)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q %q: err = %v, want ...%s...", tc.from, tc.to, err, tc.want)
		}
	}
}
