package cmd

import (
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/sangwoo-kr/ncp-cli/internal/api"
)

func newTracer(app *App) *cobra.Command {
	return service("tracer", "Cloud Activity Tracer — 콘솔·API 로 한 리소스 작업 내역 조회 (보관 90일)",
		leaf(spec{line: "tracer list [from=30d] [to=] [nrn=] [page=0]", describe: "작업 내역 최신순 — 100건씩, 다음 페이지는 출력 끝의 명령으로. nrn 은 한 리소스만", min: 0, max: -1},
			func(c *cobra.Command, args []string) error {
				q, err := tracerQuery(args, time.Now())
				if err != nil {
					return err
				}
				d, err := api.NewTracer(app.client).Activities(c.Context(), q)
				if err != nil {
					return err
				}
				return app.emit(c, d, func(w io.Writer) { renderTracerList(w, q, d) })
			}),
	)
}

var tracerOptionKeys = []string{"from", "to", "nrn", "page"}

func tracerQuery(args []string, now time.Time) (api.TracerQuery, error) {
	opts, err := parseOptions(args, tracerOptionKeys)
	if err != nil {
		return api.TracerQuery{}, err
	}
	start, end, err := timeWindow(opts["from"], opts["to"], "30d", now)
	if err != nil {
		return api.TracerQuery{}, err
	}
	// 다음 페이지 명령은 구간을 초 단위로 찍는다. 첫 요청도 같은 구간이어야 그 1초 안의 항목만큼 밀리지 않는다.
	start, end = start.Truncate(time.Second), end.Truncate(time.Second)
	page := 0
	if v, ok := opts["page"]; ok {
		if page, err = strconv.Atoi(v); err != nil || page < 0 {
			return api.TracerQuery{}, fmt.Errorf("page 는 0 이상 정수여야 한다: '%s'", v)
		}
	}
	return api.NewTracerQuery(start, end, opts["nrn"], page, now)
}

// nrn 은 `nrn:<사이트>:<상품>:<리전>:<회원번호>:<유형>/<id>` 라 상품·리전·리소스를 따로 찍지 않는다.
// 다음 페이지 명령의 from/to 는 절대 시각이다 — 24h 같은 상대값을 넘기면 페이지마다 구간이 밀린다.
func renderTracerList(w io.Writer, q api.TracerQuery, d map[string]any) {
	from, to := msISO(float64(q.FromEventTime)), msISO(float64(q.ToEventTime))
	items := api.Objs(d, "items")
	if len(items) == 0 {
		fmt.Fprintf(w, "(%s .. %s 작업 내역 없음)\n", from, to)
		return
	}
	for _, it := range items {
		ms, _ := strconv.ParseFloat(api.Str(it, "eventTime"), 64)
		line := fmt.Sprintf("%s %s [%s] %s", msISO(ms), api.Str(it, "actionResultType"),
			printable(api.Str(it, "actionDisplayName")), printable(api.Str(it, "nrn")))
		if name := api.Str(it, "resourceName"); name != "" && name != api.Str(it, "resourceId") {
			line += " (" + printable(name) + ")"
		}
		line += " by " + tracerActor(it) + " " + printable(api.Str(it, "sourceType"))
		if ip := api.Str(it, "sourceIp"); ip != "" {
			line += " " + printable(ip)
		}
		fmt.Fprintln(w, line)
	}
	if !api.Bool(d, "hasMore") {
		return
	}
	count := fmt.Sprintf("%d건", len(items))
	// totalElements 는 문서에 없는 필드다.
	if total := api.Str(d, "totalElements"); total != "" {
		count = "전체 " + total + "건 중 " + count
	}
	next := "ncp tracer list from=" + from + " to=" + to
	if q.NRN != "" {
		next += " " + shellQuote("nrn="+q.NRN)
	}
	fmt.Fprintf(w, "(%s — 다음 페이지: %s page=%d)\n", count, next, q.Page+1)
}

// actionIdNo 는 문서와 달리 로그인 아이디가 아니라 서브 계정 UUID 다('ncp subaccount get <uuid>').
// 로그인 이벤트처럼 actionIdNo 가 비고 actionSubAccountNo 만 오는 항목이 있다(실호출 확인).
func tracerActor(it map[string]any) string {
	switch api.Str(it, "actionUserType") {
	case "":
		return "-"
	case "Sub":
		if id := api.Str(it, "actionIdNo"); id != "" {
			return "Sub:" + printable(id)
		}
		if no := api.Str(it, "actionSubAccountNo"); no != "" {
			return "Sub:no=" + printable(no)
		}
		return "Sub"
	default:
		return printable(api.Str(it, "actionUserType"))
	}
}
