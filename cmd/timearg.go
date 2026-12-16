// 통계 계열 커맨드의 기간 인자. ISO 8601 일시(오프셋 포함 가능) 또는 지금 기준 상대값 `<n>h` / `<n>d`.

package cmd

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/sangwoo-kr/ncp-cli/internal/api"
)

var relativeTime = regexp.MustCompile(`^(\d+)([hd])$`)

// 오프셋 없는 일시는 로컬 시각이다.
var localLayouts = []string{"2006-01-02T15:04:05.999999999", "2006-01-02T15:04"}

func parseTime(s string, now time.Time) (time.Time, error) {
	if m := relativeTime.FindStringSubmatch(s); m != nil {
		n, err := strconv.Atoi(m[1])
		if err == nil {
			unit := time.Hour
			if m[2] == "d" {
				unit = api.Day
			}
			return now.Add(-time.Duration(n) * unit), nil
		}
	}
	// 날짜만 받으면 UTC 자정으로 읽혀 KST 의도와 9시간 어긋난다. 서버마다 거부 여부도 다르다.
	if strings.Contains(s, "T") {
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04Z07:00"} {
			if t, err := time.Parse(layout, s); err == nil {
				return t, nil
			}
		}
		for _, layout := range localLayouts {
			if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
				return t, nil
			}
		}
	}
	return time.Time{}, fmt.Errorf("시각은 ISO 8601 일시(예: 2026-10-06T00:00:00+09:00) 또는 24h·7d 형식이어야 한다: '%s'", s)
}

// timeWindow 는 빈 from 을 defaultFrom 으로, 빈 to 를 now 로 읽는다.
func timeWindow(from, to, defaultFrom string, now time.Time) (start, end time.Time, err error) {
	if from == "" {
		from = defaultFrom
	}
	if start, err = parseTime(from, now); err != nil {
		return
	}
	end = now
	if to != "" {
		if end, err = parseTime(to, now); err != nil {
			return
		}
	}
	if !start.Before(end) {
		err = fmt.Errorf("시작 %s 이 끝 %s 보다 늦다", api.ISOSeconds(start), api.ISOSeconds(end))
	}
	return
}
