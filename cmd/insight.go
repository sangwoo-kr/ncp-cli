package cmd

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/sangwoo-kr/ncp-cli/internal/api"
)

func newInsight(app *App) *cobra.Command {
	insight := func() *api.Insight { return api.NewInsight(app.client) }

	return service("insight", "Cloud Insight — 상품별 성능 지표·Top 서버·이벤트·Event Rule·감시 대상·통보 대상·유지 보수 조회",
		leaf(spec{line: "insight products", describe: "지표를 조회할 수 있는 상품과 cw_key", min: 0, max: 0},
			func(c *cobra.Command, _ []string) error {
				products, err := insight().Products(c.Context())
				if err != nil {
					return err
				}
				slices.SortStableFunc(products, func(a, b map[string]any) int {
					return strings.Compare(strings.ToLower(api.Str(a, "prodName")), strings.ToLower(api.Str(b, "prodName")))
				})
				return app.emit(c, products, func(w io.Writer) {
					for _, p := range products {
						fmt.Fprintf(w, "%-20s %s\n", api.Str(p, "cw_key"), api.Str(p, "prodName"))
					}
				})
			}),

		leaf(spec{line: "insight metrics <product> [filter]", describe: "상품의 metric·dimension 목록 (* 는 id dimension)", min: 0, max: 2},
			func(c *cobra.Command, args []string) error {
				product, err := insight().ResolveProduct(c.Context(), arg(args, 0))
				if err != nil {
					return err
				}
				schema, err := insight().Schema(c.Context(), product)
				if err != nil {
					return err
				}
				res := insightMetricsOf(product, schema, arg(args, 1))
				return app.emit(c, res, func(w io.Writer) { renderInsightMetrics(w, res) })
			}),

		leaf(spec{line: "insight query <product> <metric> <dim=value>... [from=24h] [to=] [interval=] [agg=AVG]", describe: "지표 시계열 — 스키마로 metric·dimension 을 검증하고, interval 은 기간에 맞춰 고른다", min: 2, max: -1},
			func(c *cobra.Command, args []string) error { return runInsightQuery(app, c, args) }),

		leaf(spec{line: "insight top [cpu|mem|fs]", describe: "VPC 서버 Top — CPU·메모리·파일시스템 사용률 순", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				by := arg(args, 0)
				if by == "" {
					by = "cpu"
				}
				servers, err := insight().Top(c.Context(), by)
				if err != nil {
					return err
				}
				return app.emit(c, servers, func(w io.Writer) { renderInsightTop(w, servers) })
			}),

		leaf(spec{line: "insight events [from] [to]", describe: "Event Rule 로 발생한 이벤트 — 기본 최근 7d", min: 0, max: 2},
			func(c *cobra.Command, args []string) error {
				start, end, err := timeWindow(arg(args, 0), arg(args, 1), "7d", time.Now())
				if err != nil {
					return err
				}
				events, err := insight().Events(c.Context(), start, end)
				if err != nil {
					return err
				}
				return app.emit(c, events, func(w io.Writer) { renderInsightEvents(w, events, start, end) })
			}),

		leaf(spec{line: "insight event <eventId> <ruleId>", describe: "이벤트 상세 — id 는 'insight events' 출력에 있다", min: 2, max: 2},
			func(c *cobra.Command, args []string) error {
				events, err := insight().EventByID(c.Context(), args[0], args[1])
				if err != nil {
					return err
				}
				return app.emit(c, events, func(w io.Writer) { renderInsightEvent(w, events) })
			}),

		leaf(spec{line: "insight rules [product]", describe: "Event Rule 목록 — product 를 빼면 system 상품 전체를 훑는다", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				groups, err := insightAcrossProducts(c, insight(), arg(args, 0), insight().RuleGroups)
				if err != nil {
					return err
				}
				return app.emit(c, groups, func(w io.Writer) { renderInsightRules(w, groups) })
			}),

		leaf(spec{line: "insight rule <product> <id>", describe: "Event Rule 상세 — 감시 항목·감시 대상·통보 대상", min: 2, max: 2},
			func(c *cobra.Command, args []string) error {
				product, err := insight().ResolveProduct(c.Context(), args[0])
				if err != nil {
					return err
				}
				g, err := insight().RuleGroup(c.Context(), api.Str(product, "cw_key"), args[1])
				if err != nil {
					return err
				}
				return app.emit(c, g, func(w io.Writer) { renderInsightRule(w, g) })
			}),

		leaf(spec{line: "insight monitor-groups [product]", describe: "감시 대상 그룹 목록 — product 를 빼면 system 상품 전체를 훑는다", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				groups, err := insightAcrossProducts(c, insight(), arg(args, 0), insight().MonitorGroups)
				if err != nil {
					return err
				}
				return app.emit(c, groups, func(w io.Writer) { renderInsightMonitorGroups(w, groups) })
			}),

		leaf(spec{line: "insight monitor-group <product> <id>", describe: "감시 대상 그룹 상세 — 대상 리소스 목록", min: 2, max: 2},
			func(c *cobra.Command, args []string) error {
				product, err := insight().ResolveProduct(c.Context(), args[0])
				if err != nil {
					return err
				}
				g, err := insight().MonitorGroup(c.Context(), api.Str(product, "cw_key"), args[1])
				if err != nil {
					return err
				}
				return app.emit(c, g, func(w io.Writer) { renderInsightMonitorGroup(w, g) })
			}),

		leaf(spec{line: "insight recipients", describe: "이벤트 통보 대상자·통보 그룹", min: 0, max: 0},
			func(c *cobra.Command, _ []string) error {
				recipients, err := insight().Recipients(c.Context())
				if err != nil {
					return err
				}
				return app.emit(c, recipients, func(w io.Writer) { renderInsightRecipients(w, recipients) })
			}),

		leaf(spec{line: "insight maintenance [from] [to]", describe: "유지 보수 일정 — 구간 안에 끝나는 일정. 기본은 from=지금, to=from+30일 (31일 미만)", min: 0, max: 2},
			func(c *cobra.Command, args []string) error {
				start, end, err := maintenanceWindow(arg(args, 0), arg(args, 1), time.Now())
				if err != nil {
					return err
				}
				pms, err := insight().Maintenances(c.Context(), start, end, "endTime")
				if err != nil {
					return err
				}
				return app.emit(c, pms, func(w io.Writer) { renderInsightMaintenances(w, pms, start, end) })
			}),
	)
}

// insightAcrossProducts — 규칙·감시 대상 그룹 목록은 prodKey 가 필수이고, 틀린 prodKey 를 에러 없이
// 빈 목록으로 돌려준다. 그래서 product 는 항상 system 상품 목록으로 해석하고, 빠지면 그 전체를 훑는다.
// custom schema 상품은 이 목록에 없어 닿지 않는다.
// 한 상품이라도 실패하면 전체를 실패로 둔다 — 건너뛰면 그 상품의 규칙이 "없음" 으로 보인다.
func insightAcrossProducts(c *cobra.Command, insight *api.Insight, ref string,
	list func(ctx context.Context, prodKey string) ([]map[string]any, error)) ([]map[string]any, error) {
	var products []map[string]any
	if ref == "" {
		var err error
		if products, err = insight.Products(c.Context()); err != nil {
			return nil, err
		}
	} else {
		p, err := insight.ResolveProduct(c.Context(), ref)
		if err != nil {
			return nil, err
		}
		products = []map[string]any{p}
	}
	out := []map[string]any{}
	for _, p := range products {
		items, err := list(c.Context(), api.Str(p, "cw_key"))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", api.Str(p, "prodName"), err)
		}
		out = append(out, items...)
	}
	return out, nil
}

// maintenanceWindow — 유지 보수 일정은 대개 앞으로의 일이라 기본 구간을 지금부터 앞으로 잡는다.
// 서버는 31일 이상 구간을 400 으로 거부한다(정확히 31일도 거부, 실호출 확인).
func maintenanceWindow(from, to string, now time.Time) (start, end time.Time, err error) {
	start = now
	if from != "" {
		if start, err = parseTime(from, now); err != nil {
			return
		}
	}
	end = start.Add(30 * api.Day)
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

var insightOptionKeys = []string{"from", "to", "interval", "agg"}

// parseQueryArgs — query 의 나머지 인자는 전부 key=value 다. 예약 키 외에는 dimension 으로 읽는다.
// 값에 '=' 가 들어갈 수 있으므로 첫 '=' 에서만 자른다.
func parseQueryArgs(args []string) (opts, dims map[string]string, err error) {
	opts, dims = map[string]string{}, map[string]string{}
	for _, a := range args {
		k, v, found := strings.Cut(a, "=")
		if !found || k == "" {
			return nil, nil, fmt.Errorf("인자는 key=value 형식이어야 한다: '%s'", a)
		}
		if slices.Contains(insightOptionKeys, k) {
			opts[k] = v
		} else {
			dims[k] = v
		}
	}
	return opts, dims, nil
}

func runInsightQuery(app *App, c *cobra.Command, args []string) error {
	metric := args[1]
	opts, dims, err := parseQueryArgs(args[2:])
	if err != nil {
		return err
	}
	now := time.Now()
	start, end, err := timeWindow(opts["from"], opts["to"], "24h", now)
	if err != nil {
		return err
	}
	interval, err := api.PickInterval(start, end, opts["interval"], now)
	if err != nil {
		return err
	}
	aggregation := strings.ToUpper(opts["agg"])
	if aggregation == "" {
		aggregation = "AVG"
	}

	insight := api.NewInsight(app.client)
	product, err := insight.ResolveProduct(c.Context(), args[0])
	if err != nil {
		return err
	}
	schema, err := insight.Schema(c.Context(), product)
	if err != nil {
		return err
	}
	prodName, cwKey := api.Str(product, "prodName"), api.Str(product, "cw_key")
	field, idDims, err := api.ValidateQuery(schema, prodName, metric, dims, interval, aggregation)
	if err != nil {
		return err
	}
	// EXTENDED 지표는 인스턴스별 수집 설정이 꺼져 있으면 빈 배열이다. 원인을 미리 말해 준다.
	if api.Str(field, "metricType") == "EXTENDED" && len(idDims) > 0 {
		id := dims[idDims[0]]
		enabled, err := insight.ExtendedEnabled(c.Context(), cwKey, id)
		if err != nil {
			return err
		}
		if !enabled {
			return fmt.Errorf("%s 은 EXTENDED 지표인데 %s 의 Extended 수집이 꺼져 있다 — BASIC 지표를 쓸 것", metric, id)
		}
	}

	data, err := insight.Query(c.Context(), api.InsightQuery{
		TimeStart: start.UnixMilli(), TimeEnd: end.UnixMilli(), CwKey: cwKey, Metric: metric,
		Interval: interval, Aggregation: aggregation, Dimensions: dims,
	})
	if err != nil {
		return err
	}
	res := insightQueryResult{
		Product: prodName, CwKey: cwKey, Metric: metric, Unit: field["unit"], Interval: interval,
		Aggregation: aggregation, Dimensions: dims, From: api.ISOSeconds(start), To: api.ISOSeconds(end), Data: data,
	}
	if err := app.emit(c, res, func(w io.Writer) { renderInsightQuery(w, res) }); err != nil {
		return err
	}
	// 스키마 검증을 통과해도 dimension 값이 틀리면 빈 배열이다 — 에러가 오지 않는다.
	if len(data) == 0 {
		fmt.Fprintln(c.ErrOrStderr(), "빈 결과 — dimension 값(인스턴스 번호 등)이 맞는지 확인할 것")
	}
	return nil
}

// --json 페이로드를 CLI 가 조립하는 자리라 구조체로 필드 순서를 고정한다. unit 처럼 스키마에 없을 수
// 있는 값은 any + omitempty 로 두어 없는 필드를 만들지 않는다.
type insightQueryResult struct {
	Product     string            `json:"product"`
	CwKey       string            `json:"cw_key"`
	Metric      string            `json:"metric"`
	Unit        any               `json:"unit,omitempty"`
	Interval    string            `json:"interval"`
	Aggregation string            `json:"aggregation"`
	Dimensions  map[string]string `json:"dimensions"`
	From        string            `json:"from"`
	To          string            `json:"to"`
	Data        []any             `json:"data"`
}

type insightMetrics struct {
	Product    map[string]any     `json:"product"`
	Dimensions []insightDimension `json:"dimensions"`
	Metrics    []insightMetric    `json:"metrics"`
}

type insightDimension struct {
	Name        any  `json:"name,omitempty"`
	DataType    any  `json:"dataType,omitempty"`
	IDDimension bool `json:"idDimension"`
}

type insightMetric struct {
	Name         any `json:"name,omitempty"`
	Unit         any `json:"unit,omitempty"`
	Desc         any `json:"desc,omitempty"`
	MetricType   any `json:"metricType,omitempty"`
	Aggregations any `json:"aggregations,omitempty"`
}

func insightMetricsOf(product, schema map[string]any, filter string) insightMetrics {
	res := insightMetrics{Product: product, Dimensions: []insightDimension{}, Metrics: []insightMetric{}}
	for _, f := range api.Objs(schema, "fields") {
		if api.Bool(f, "dimension") {
			res.Dimensions = append(res.Dimensions, insightDimension{
				Name: f["name"], DataType: f["dataType"], IDDimension: api.Bool(f, "idDimension"),
			})
		}
		if !api.Bool(f, "metric") {
			continue
		}
		if filter != "" && !strings.Contains(api.Str(f, "name"), filter) && !strings.Contains(api.Str(f, "desc"), filter) {
			continue
		}
		res.Metrics = append(res.Metrics, insightMetric{
			Name: f["name"], Unit: f["unit"], Desc: f["desc"], MetricType: f["metricType"], Aggregations: f["aggregations"],
		})
	}
	return res
}

func renderInsightMetrics(w io.Writer, res insightMetrics) {
	names := make([]string, 0, len(res.Dimensions))
	for _, d := range res.Dimensions {
		n := api.AsStr(d.Name)
		if d.IDDimension {
			n += "*"
		}
		names = append(names, n)
	}
	fmt.Fprintf(w, "dimensions  %s\n", strings.Join(names, ", "))
	for _, m := range res.Metrics {
		fmt.Fprintf(w, "%-32s %-10s %-9s %s\n", api.AsStr(m.Name), api.AsStr(m.Unit), api.AsStr(m.MetricType), api.AsStr(m.Desc))
	}
}

type pointSummary struct{ min, avg, max, last float64 }

// summarize 는 null 값을 건너뛴다. 값이 하나도 없으면 false 다.
func summarize(points []any) (pointSummary, bool) {
	var values []float64
	for _, p := range points {
		pair, _ := p.([]any)
		if len(pair) < 2 || pair[1] == nil {
			continue
		}
		values = append(values, api.AsNum(pair[1]))
	}
	if len(values) == 0 {
		return pointSummary{}, false
	}
	s := pointSummary{min: values[0], max: values[0], last: values[len(values)-1]}
	sum := 0.0
	for _, v := range values {
		s.min, s.max, sum = min(s.min, v), max(s.max, v), sum+v
	}
	s.avg = sum / float64(len(values))
	return s, true
}

func renderInsightQuery(w io.Writer, res insightQueryResult) {
	unit := ""
	if u := api.AsStr(res.Unit); u != "" {
		unit = " (" + u + ")"
	}
	fmt.Fprintf(w, "%s %s%s %s/%s %s .. %s\n", res.Product, res.Metric, unit, res.Aggregation, res.Interval, res.From, res.To)
	s, ok := summarize(res.Data)
	if !ok {
		fmt.Fprintln(w, "(데이터 없음)")
		return
	}
	fmt.Fprintf(w, "points=%d min=%s avg=%s max=%s last=%s\n", len(res.Data), num(s.min), num(s.avg), num(s.max), num(s.last))
	for _, p := range res.Data {
		pair, _ := p.([]any)
		if len(pair) < 2 {
			continue
		}
		v := "null"
		if pair[1] != nil {
			v = num(api.AsNum(pair[1]))
		}
		fmt.Fprintf(w, "%s  %s\n", msISO(api.AsNum(pair[0])), v)
	}
}

func renderInsightTop(w io.Writer, servers []map[string]any) {
	if len(servers) == 0 {
		fmt.Fprintln(w, "(서버 없음)")
		return
	}
	for _, s := range servers {
		fmt.Fprintf(w, "%s instanceNo=%s cpu=%s%% mem=%s%% fs=%s%%\n",
			api.Str(s, "hostName"), api.Str(s, "instanceNo"),
			num(api.Num(s, "avg_cpu_used_rto")), num(api.Num(s, "mem_usert")), num(api.Num(s, "avg_fs_usert")))
	}
}

func renderInsightEvents(w io.Writer, events []map[string]any, start, end time.Time) {
	if len(events) == 0 {
		fmt.Fprintf(w, "(%s .. %s 이벤트 없음)\n", api.ISOSeconds(start), api.ISOSeconds(end))
		return
	}
	for _, e := range events {
		op := api.Str(e, "operatorSymbol")
		if api.At(e, "operatorSymbol") == nil {
			op = api.Str(e, "operator")
		}
		ongoing := ""
		if !api.Truthy(e, "endTime") {
			ongoing = " (진행 중)"
		}
		fmt.Fprintf(w, "%s [%s] %s %s %s %s %s %s rule=%s eventId=%s ruleId=%s%s\n",
			msISO(api.Num(e, "startTime")), api.Str(e, "eventLevel"), api.Str(e, "prodName"), dash(e, "resourceName"),
			api.Str(e, "metric"), api.Str(e, "detectValue"), op, api.Str(e, "criteria"), api.Str(e, "ruleName"),
			api.Str(e, "eventId"), api.Str(e, "ruleId"), ongoing)
	}
}

func renderInsightEvent(w io.Writer, events []map[string]any) {
	r := rows{w: w, width: 10}
	for i, e := range events {
		if i > 0 {
			fmt.Fprintln(w)
		}
		end := "(진행 중)"
		if api.Truthy(e, "endTime") {
			end = msISO(api.Num(e, "endTime"))
		}
		r.putf("event", "%s [%s] %s", api.Str(e, "eventId"), api.Str(e, "eventLevel"), api.Str(e, "eventCause"))
		r.putf("rule", "%s ruleId=%s cw_key=%s", api.Str(e, "ruleName"), api.Str(e, "ruleId"), api.Str(e, "prodKey"))
		r.putf("detect", "%s %s %s %s %s/%s", api.Str(e, "metric"), api.Str(e, "detectValue"), api.Str(e, "operator"),
			api.Str(e, "criteria"), api.Str(e, "calc"), api.Str(e, "interval"))
		r.putf("time", "%s .. %s", msISO(api.Num(e, "startTime")), end)
		r.put("dims", compactJSON(e["dimensions"]))
		r.put("zone", api.Str(e, "zoneCode"))
		r.put("notify", orDash(api.Str(e, "notificationGroups")))
		r.put("maint", yn(api.Bool(e, "inMaintenance")))
		r.put("describe", orDash(printable(api.Str(e, "describe"))))
	}
}

// metricItems 는 Event Rule 의 감시 항목을 펼친다. 문서는 metricsGroups[].metrics 와 최상위
// metrics 를 둘 다 준다.
func metricItems(g map[string]any) []map[string]any {
	items := api.Objs(g, "metrics")
	for _, mg := range api.Objs(g, "metricsGroups") {
		items = append(items, api.Objs(mg, "metrics")...)
	}
	return items
}

func groupNames(groups []map[string]any) []string {
	names := make([]string, 0, len(groups))
	for _, g := range groups {
		names = append(names, api.Str(g, "groupName"))
	}
	return names
}

func renderInsightRules(w io.Writer, groups []map[string]any) {
	if len(groups) == 0 {
		fmt.Fprintln(w, "(Event Rule 없음)")
		return
	}
	for _, g := range groups {
		fmt.Fprintf(w, "%s id=%s product=%s cw_key=%s targets=%s metrics=%d\n",
			api.Str(g, "groupName"), api.Str(g, "id"), api.Str(g, "productName"), api.Str(g, "prodKey"),
			joinOrDash(groupNames(api.Objs(g, "monitorGroups"))), len(metricItems(g)))
	}
}

func renderInsightRule(w io.Writer, g map[string]any) {
	r := rows{w: w, width: 10}
	r.put("name", api.Str(g, "groupName"))
	r.put("id", api.Str(g, "id"))
	r.putf("product", "%s cw_key=%s", api.Str(g, "productName"), api.Str(g, "prodKey"))
	r.put("desc", orDash(api.Str(g, "groupDesc")))
	r.putf("updated", "%s (created %s)", tsISO(g, "updateTime"), tsISO(g, "createTime"))
	for _, mg := range api.Objs(g, "monitorGroups") {
		r.putf("target", "%s id=%s items=%d", api.Str(mg, "groupName"), api.Str(mg, "id"), len(api.Arr(mg, "monitorGroupItemList")))
	}
	for _, m := range metricItems(g) {
		dims := make([]string, 0)
		for _, d := range api.Objs(m, "dimensions") {
			dims = append(dims, api.Str(d, "dim")+"="+api.Str(d, "val"))
		}
		r.putf("metric", "%s %s %s %s duration=%s [%s] %s", api.Str(m, "metric"), api.Str(m, "calculation"),
			api.Str(m, "condition"), api.Str(m, "threshold"), api.Str(m, "duration"), api.Str(m, "eventLevel"), strings.Join(dims, ","))
	}
	for _, n := range api.Objs(g, "recipientNotifications") {
		r.putf("notify", "%s [%s]", api.Str(n, "groupName"), strings.Join(api.StrList(n, "notifyTypes"), ","))
	}
	if n := len(api.Arr(g, "suspendRuleItems")); n > 0 {
		r.putf("suspended", "%d", n)
	}
}

func renderInsightMonitorGroups(w io.Writer, groups []map[string]any) {
	if len(groups) == 0 {
		fmt.Fprintln(w, "(감시 대상 그룹 없음)")
		return
	}
	for _, g := range groups {
		fmt.Fprintf(w, "%s id=%s product=%s cw_key=%s type=%s items=%d\n",
			api.Str(g, "groupName"), api.Str(g, "id"), api.Str(g, "prodName"), api.Str(g, "prodKey"),
			api.Str(g, "type"), len(api.Arr(g, "monitorGroupItemList")))
	}
}

func renderInsightMonitorGroup(w io.Writer, g map[string]any) {
	r := rows{w: w, width: 9}
	r.put("name", api.Str(g, "groupName"))
	r.put("id", api.Str(g, "id"))
	r.putf("product", "%s cw_key=%s", api.Str(g, "prodName"), api.Str(g, "prodKey"))
	r.put("type", api.Str(g, "type"))
	r.put("desc", orDash(api.Str(g, "groupDesc")))
	for _, it := range api.Objs(g, "monitorGroupItemList") {
		r.putf("item", "%s resourceId=%s", api.Str(it, "resourceName"), api.Str(it, "resourceId"))
	}
}

// 통보 대상자는 이름·번호만 온다(연락처는 응답에 없다). 사람용 출력은 이름만 쓴다.
func renderInsightRecipients(w io.Writer, recipients []map[string]any) {
	if len(recipients) == 0 {
		fmt.Fprintln(w, "(통보 대상 없음)")
		return
	}
	for _, rc := range recipients {
		if api.Bool(rc, "personalNotification") {
			fmt.Fprintf(w, "person  %s\n", api.Str(rc, "managerName"))
		} else {
			fmt.Fprintf(w, "group   %s groupNum=%s\n", api.Str(rc, "groupName"), api.Str(rc, "groupNum"))
		}
	}
}

func renderInsightMaintenances(w io.Writer, pms []map[string]any, start, end time.Time) {
	if len(pms) == 0 {
		fmt.Fprintf(w, "(%s .. %s 에 끝나는 유지 보수 일정 없음)\n", api.ISOSeconds(start), api.ISOSeconds(end))
		return
	}
	for _, p := range pms {
		resources := 0
		for _, dims := range api.Obj(p, "dimensions") {
			if a, ok := dims.([]any); ok {
				resources += len(a)
			}
		}
		fmt.Fprintf(w, "%s .. %s %s id=%s resources=%d\n",
			msISO(api.Num(p, "startTime")), msISO(api.Num(p, "endTime")), printable(api.Str(p, "title")), api.Str(p, "id"), resources)
	}
}
