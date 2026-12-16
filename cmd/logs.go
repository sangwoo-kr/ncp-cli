package cmd

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/sangwoo-kr/ncp-cli/internal/api"
)

func newLogs(app *App) *cobra.Command {
	logs := func() *api.Logs { return api.NewLogs(app.client, app.region) }

	return service("logs", "Cloud Log Analytics — 로그 수·종류별 집계·시간대 분포·검색·수집 대상·용량·내보내기 조회",
		leaf(spec{line: "logs summary", describe: "전체·최근 로그 수와 로그 유형별·서버별 집계", min: 0, max: 0},
			func(c *cobra.Command, _ []string) error {
				svc := logs()
				var res logsSummary
				var err error
				if res.Total, err = svc.TotalCount(c.Context()); err != nil {
					return err
				}
				if res.Recent, err = svc.RecentCount(c.Context()); err != nil {
					return err
				}
				if res.ByType, err = svc.Aggregation(c.Context(), "log_name"); err != nil {
					return err
				}
				if res.ByServer, err = svc.Aggregation(c.Context(), "server"); err != nil {
					return err
				}
				return app.emit(c, res, func(w io.Writer) { renderLogsSummary(w, res) })
			}),

		leaf(spec{line: "logs count [from=24h] [to=] [interval=1h] [type=a,b] [q=keyword]", describe: "시간대별 로그 수 — 검색 조건을 그대로 걸 수 있다. 1d 버킷은 UTC 자정 기준", min: 0, max: -1},
			func(c *cobra.Command, args []string) error {
				opts, err := parseOptions(args, logsOptionKeys)
				if err != nil {
					return err
				}
				start, end, err := timeWindow(opts["from"], opts["to"], "24h", time.Now())
				if err != nil {
					return err
				}
				interval := cmp.Or(opts["interval"], "1h")
				if err := api.CheckLogsInterval(interval); err != nil {
					return err
				}
				// 기간별 로그 수 API(count/interval)는 라벨이 `MM-dd` 뿐이라 1h 버킷이 같은 라벨로 겹친다.
				// 검색 응답의 chartData 는 ms 타임스탬프를 주고 필터도 걸리므로 이쪽을 쓴다.
				q := api.NewLogSearch(start, end, opts["q"], opts["type"])
				q.Interval, q.PageNo, q.PageSize = interval, 1, 1
				r, err := logs().Search(c.Context(), q)
				if err != nil {
					return err
				}
				res := logsCount{
					From: api.ISOSeconds(start), To: api.ISOSeconds(end), Interval: interval,
					Total: r["totalCount"], Buckets: []logsBucket{},
				}
				for _, b := range api.Arr(r, "chartData") {
					pair, _ := b.([]any)
					if len(pair) < 2 {
						continue
					}
					res.Buckets = append(res.Buckets, logsBucket{Time: msISO(api.AsNum(pair[0])), Count: pair[1]})
				}
				return app.emit(c, res, func(w io.Writer) { renderLogsCount(w, res) })
			}),

		leaf(spec{line: "logs search [q=keyword] [type=a,b] [from=24h] [to=] [limit=100]", describe: "로그 검색 — 최신순, 최대 1만 건", min: 0, max: -1},
			func(c *cobra.Command, args []string) error { return runLogsSearch(logs(), app, c, args) }),

		leaf(spec{line: "logs servers [server|baremetal|nks]", describe: "로그 수집 대상과 수집 설정 상태 — 기본 server", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				kind, err := api.LogsServerKindOf(cmp.Or(arg(args, 0), "server"))
				if err != nil {
					return err
				}
				servers, err := logs().Servers(c.Context(), kind)
				if err != nil {
					return err
				}
				servers = api.WithoutConfigKey(servers)
				return app.emit(c, servers, func(w io.Writer) { renderLogsServers(w, kind, servers) })
			}),

		leaf(spec{line: "logs capacity", describe: "요금제·보관 기간과 저장 용량 사용량", min: 0, max: 0},
			func(c *cobra.Command, _ []string) error {
				d, err := logs().Capacity(c.Context())
				if err != nil {
					return err
				}
				return app.emit(c, d, func(w io.Writer) { renderLogsCapacity(w, d) })
			}),

		leaf(spec{line: "logs export-configs", describe: "Object Storage 자동 내보내기 설정", min: 0, max: 0},
			func(c *cobra.Command, _ []string) error {
				configs, err := logs().ExportConfigs(c.Context())
				if err != nil {
					return err
				}
				return app.emit(c, configs, func(w io.Writer) { renderLogsExportConfigs(w, configs) })
			}),

		leaf(spec{line: "logs export-history", describe: "Object Storage 내보내기 이력", min: 0, max: 0},
			func(c *cobra.Command, _ []string) error {
				history, err := logs().ExportHistory(c.Context())
				if err != nil {
					return err
				}
				return app.emit(c, history, func(w io.Writer) { renderLogsExportHistory(w, history) })
			}),
	)
}

var logsOptionKeys = []string{"q", "type", "from", "to", "interval", "limit"}

func runLogsSearch(logs *api.Logs, app *App, c *cobra.Command, args []string) error {
	opts, err := parseOptions(args, logsOptionKeys)
	if err != nil {
		return err
	}
	start, end, err := timeWindow(opts["from"], opts["to"], "24h", time.Now())
	if err != nil {
		return err
	}
	maxLimit := api.LogsPageSize * api.LogsMaxPages
	limit := api.LogsPageSize
	if v, ok := opts["limit"]; ok {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxLimit {
			return fmt.Errorf("limit 은 1~%d 정수여야 한다: '%s'", maxLimit, v)
		}
		limit = n
	}

	total, found, err := logs.SearchLatest(c.Context(), api.NewLogSearch(start, end, opts["q"], opts["type"]), limit)
	if err != nil {
		return err
	}
	res := logsSearchResult{Total: total, Logs: found}

	if err := app.emit(c, res, func(w io.Writer) { renderLogsSearch(w, res, start, end) }); err != nil {
		return err
	}
	if res.Total > int64(len(res.Logs)) {
		fmt.Fprintf(c.ErrOrStderr(), "%d건 중 최신 %d건 — limit= 를 늘리거나 기간을 좁힐 것\n", res.Total, len(res.Logs))
	}
	return nil
}

type logsSummary struct {
	Total    int64          `json:"total"`
	Recent   int64          `json:"recent"`
	ByType   map[string]any `json:"byType"`
	ByServer map[string]any `json:"byServer"`
}

type logsCount struct {
	From     string       `json:"from"`
	To       string       `json:"to"`
	Interval string       `json:"interval"`
	Total    any          `json:"total"`
	Buckets  []logsBucket `json:"buckets"`
}

type logsBucket struct {
	Time  string `json:"time"`
	Count any    `json:"count"`
}

type logsSearchResult struct {
	Total int64            `json:"total"`
	Logs  []map[string]any `json:"logs"`
}

func renderLogsSummary(w io.Writer, res logsSummary) {
	fmt.Fprintf(w, "total   %s\n", grouped(float64(res.Total), 0))
	fmt.Fprintf(w, "recent  %s\n", grouped(float64(res.Recent), 0))
	for _, by := range []struct {
		label string
		chart map[string]any
	}{{"type", res.ByType}, {"server", res.ByServer}} {
		keys := make([]string, 0, len(by.chart))
		for k := range by.chart {
			keys = append(keys, k)
		}
		slices.SortFunc(keys, func(a, b string) int {
			return cmp.Or(cmp.Compare(api.AsNum(by.chart[b]), api.AsNum(by.chart[a])), cmp.Compare(a, b))
		})
		for _, k := range keys {
			fmt.Fprintf(w, "%-8s%s %s\n", by.label, k, api.AsStr(by.chart[k]))
		}
	}
}

func renderLogsCount(w io.Writer, res logsCount) {
	fmt.Fprintf(w, "%s .. %s (%s) total=%s\n", res.From, res.To, res.Interval, api.AsStr(res.Total))
	for _, b := range res.Buckets {
		fmt.Fprintf(w, "%s  %s\n", b.Time, api.AsStr(b.Count))
	}
}

func renderLogsSearch(w io.Writer, res logsSearchResult, start, end time.Time) {
	if len(res.Logs) == 0 {
		fmt.Fprintf(w, "(%s .. %s 로그 없음)\n", api.ISOSeconds(start), api.ISOSeconds(end))
		return
	}
	for _, l := range res.Logs {
		ms, _ := strconv.ParseFloat(api.Str(l, "logTime"), 64)
		fmt.Fprintf(w, "%s [%s] %s %s\n",
			msISO(ms), printable(api.Str(l, "logType")), printable(api.Str(l, "servername")), printable(api.Str(l, "logDetail")))
	}
}

func renderLogsServers(w io.Writer, kind api.LogsServerKind, servers []map[string]any) {
	if len(servers) == 0 {
		fmt.Fprintf(w, "(%s 수집 대상 없음)\n", kind.Name)
		return
	}
	for _, s := range servers {
		if kind.ListKey == "clusters" {
			fmt.Fprintf(w, "%s k8s=%s vpc=%s subnet=%s logEnable=%s\n", api.Str(s, "name"), api.Str(s, "k8sVersion"),
				api.Str(s, "vpcNm"), api.Str(s, "subnetNm"), api.Str(s, "requestParam", "logEnable"))
			continue
		}
		// 상태 문자열이 문서('미설정')와 실물('Off')에서 다르다. 판정은 isCollecting 로 한다.
		fmt.Fprintf(w, "%s instanceNo=%s %s collecting=%s types=%s\n", api.Str(s, "serverName"), api.Str(s, "instanceNo"),
			api.Str(s, "instanceStatusCode"), yn(api.Bool(s, "collectingInfo", "isCollecting")),
			orDash(api.Str(s, "collectingInfo", "logTypeList")))
	}
}

func renderLogsCapacity(w io.Writer, d map[string]any) {
	r := rows{w: w, width: 9}
	r.putf("plan", "%s (retention %s)", api.Str(d, "prodNm"), api.Str(d, "saveTerm"))
	r.putf("usage", "%s / %s (%s%%)", api.Str(d, "usageSize"), api.Str(d, "dataSize"), num(api.Num(d, "usagePercent")))
	r.put("remain", api.Str(d, "remainSize"))
}

// 필드 이름은 문서 표가 아니라 응답 예시를 따른다 — 표는 startymdt·bucketname, 예시는 startYmdt·bucketName 이다.
func renderLogsExportConfigs(w io.Writer, configs []map[string]any) {
	if len(configs) == 0 {
		fmt.Fprintln(w, "(자동 내보내기 설정 없음)")
		return
	}
	for _, c := range configs {
		fmt.Fprintf(w, "%s bucket=%s status=%s pathType=%s types=%s\n", api.Str(c, "startYmdt"), api.Str(c, "exportBucket"),
			api.Str(c, "exportStatus"), api.Str(c, "obsPathType"), api.Str(c, "logTypes"))
	}
}

func renderLogsExportHistory(w io.Writer, history []map[string]any) {
	if len(history) == 0 {
		fmt.Fprintln(w, "(내보내기 이력 없음)")
		return
	}
	for _, h := range history {
		fmt.Fprintf(w, "%s [%s] %s %s/%s files=%s errors=%s jobId=%s\n", api.Str(h, "start_ymdt"), api.Str(h, "status"),
			api.Str(h, "export_types"), api.Str(h, "bucketName"), api.Str(h, "folderName"),
			api.Str(h, "allLogFilesNo"), api.Str(h, "errorLogFilesNo"), api.Str(h, "jobId"))
	}
}
