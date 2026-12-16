// 사람용 출력 헬퍼. 서비스마다 반복되는 관용구를 한 곳에 둔다.

package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/sangwoo-kr/ncp-cli/internal/api"
)

// rows 는 키를 고정 폭으로 패딩한 `key   value` 형태의 상세 출력이다. 패딩 폭은 서비스마다
// 다르고 통일하지 않는다.
//
// 키는 전부 ASCII 다. 한글이 섞인 문자열에 %-Ns 를 쓰면 바이트를 세므로 정렬이 어긋난다.
type rows struct {
	w     io.Writer
	width int
}

func (r rows) put(key, value string) {
	fmt.Fprintf(r.w, "%-*s%s\n", r.width, key, value)
}

func (r rows) putf(key, format string, a ...any) {
	r.put(key, fmt.Sprintf(format, a...))
}

// dash 는 누락·null 만 '-' 로 바꾸고 빈 문자열은 빈 문자열로 남긴다.
func dash(m map[string]any, path ...string) string {
	if api.At(m, path...) == nil {
		return "-"
	}
	return api.Str(m, path...)
}

// joinOrDash 는 목록을 ', ' 로 잇고, 비면 '-' 를 준다.
func joinOrDash(list []string) string {
	if s := strings.Join(list, ", "); s != "" {
		return s
	}
	return "-"
}

func yn(v bool) string {
	if v {
		return "Y"
	}
	return "N"
}

func activeWord(v bool) string {
	if v {
		return "active"
	}
	return "inactive"
}

// orDash 는 빈 문자열을 '-' 로 바꾼다.
func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// compactJSON 은 들여쓰기 없이, HTML escape 없이 직렬화한다.
func compactJSON(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return ""
	}
	return strings.TrimRight(buf.String(), "\n")
}

// tsISO 는 Unix ms 를 ISO 문자열로 만든다. registerDate / updateDate / nextRotationDate /
// expectedDestroyDate 전부 ms 다. Date#toISOString 은 소수 세 자리를 항상 찍는다.
func tsISO(m map[string]any, path ...string) string {
	ms, err := strconv.ParseInt(api.Str(m, path...), 10, 64)
	if err != nil || ms == 0 {
		return "-"
	}
	return time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000Z")
}

// printable 은 외부에서 온 문자열(로그 본문 등)의 제어문자를 보이는 형태로 바꾼다. ESC 시퀀스는
// 터미널 제목·클립보드를 조작할 수 있고, 줄바꿈은 가짜 출력 줄을 끼워 넣는다. 탭은 둔다.
// --json 은 인코더가 이미 이스케이프하므로 render 안에서만 쓴다.
func printable(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteRune(r)
		case r < 0x20, r >= 0x7f && r <= 0x9f:
			fmt.Fprintf(&b, `\x%02x`, r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// grouped 는 Intl.NumberFormat('en-US', { maximumFractionDigits }) 다 — 천 단위 쉼표, 소수부는
// 최대 maxFrac 자리에서 끝의 0 을 지운다.
func grouped(f float64, maxFrac int) string {
	s := strconv.FormatFloat(f, 'f', maxFrac, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	sign := ""
	if rest, ok := strings.CutPrefix(s, "-"); ok {
		sign, s = "-", rest
	}
	if s == "0" {
		sign = ""
	}
	intPart, frac, hasFrac := strings.Cut(s, ".")
	var b strings.Builder
	for i, c := range intPart {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	if hasFrac {
		b.WriteString("." + frac)
	}
	return sign + b.String()
}

// num 은 정수면 그대로, 아니면 소수 둘째 자리까지 낸다 — 지표 값 표기다.
func num(f float64) string {
	if f == math.Trunc(f) {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return strconv.FormatFloat(f, 'f', 2, 64)
}

// msISO 는 Unix ms 를 초 단위 ISO 로 낸다. 통계·로그 시각 표기다.
func msISO(ms float64) string { return api.ISOSeconds(time.UnixMilli(int64(ms))) }
