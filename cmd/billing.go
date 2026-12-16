package cmd

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/spf13/cobra"

	"github.com/sangwoo-kr/ncp-cli/internal/api"
)

func newBilling(app *App) *cobra.Command {
	billing := func() *api.Billing { return api.NewBilling(app.client) }

	return service("billing", "Cost and Usage — 월별 청구 비용·서비스별 비용·일별 사용량 조회",
		leaf(spec{line: "billing cost [startMonth] [endMonth]", describe: "월별 청구 비용 — yyyyMM, 기본 이번 달, 최대 3개월", min: 0, max: 2},
			func(c *cobra.Command, args []string) error {
				q, err := api.MonthRange(arg(args, 0), arg(args, 1), time.Now())
				if err != nil {
					return err
				}
				rows, err := billing().DemandCosts(c.Context(), q)
				if err != nil {
					return err
				}
				return app.emit(c, rows, func(w io.Writer) { renderDemandCosts(w, rows) })
			}),

		leaf(spec{line: "billing products [startMonth] [endMonth]", describe: "서비스별 청구 비용 — 월마다 사용 금액 큰 순, 0원 항목은 생략", min: 0, max: 2},
			func(c *cobra.Command, args []string) error {
				q, err := api.MonthRange(arg(args, 0), arg(args, 1), time.Now())
				if err != nil {
					return err
				}
				rows, err := billing().ProductDemandCosts(c.Context(), q)
				if err != nil {
					return err
				}
				return app.emit(c, rows, func(w io.Writer) { renderProductDemandCosts(w, rows) })
			}),

		leaf(spec{line: "billing usage [startDay] [endDay] [itemKind]", describe: "일별 사용량을 인스턴스·과금 항목별로 합산 — yyyyMMdd, 기본 어제, 최대 90일", min: 0, max: 3},
			func(c *cobra.Command, args []string) error {
				q, err := api.DayRange(arg(args, 0), arg(args, 1), time.Now())
				if err != nil {
					return err
				}
				rows, err := billing().DailyUsage(c.Context(), q, arg(args, 2))
				if err != nil {
					return err
				}
				return app.emit(c, rows, func(w io.Writer) { renderDailyUsage(w, rows) })
			}),
	)
}

func won(f float64) string { return grouped(f, 3) }

func renderDemandCosts(w io.Writer, rows []map[string]any) {
	if len(rows) == 0 {
		fmt.Fprintln(w, "(청구 내역 없음)")
		return
	}
	for _, d := range rows {
		paid := "unpaid"
		if api.Bool(d, "isPaidUp") {
			paid = "paid"
		}
		fmt.Fprintf(w, "%s use=%s total=%s %s %s demandNo=%s\n",
			api.Str(d, "demandMonth"), won(api.Num(d, "useAmount")), won(api.Num(d, "totalDemandAmount")),
			api.Str(d, "payCurrency", "code"), paid, api.Str(d, "demandNo"))
	}
}

func renderProductDemandCosts(w io.Writer, rows []map[string]any) {
	if len(rows) == 0 {
		fmt.Fprintln(w, "(청구 내역 없음)")
		return
	}
	byMonth := map[string][]map[string]any{}
	for _, p := range rows {
		m := api.Str(p, "demandMonth")
		byMonth[m] = append(byMonth[m], p)
	}
	months := make([]string, 0, len(byMonth))
	for m := range byMonth {
		months = append(months, m)
	}
	slices.Sort(months)

	for _, month := range months {
		items := byMonth[month]
		var shown []map[string]any
		for _, p := range items {
			if api.Num(p, "useAmount") != 0 || api.Num(p, "demandAmount") != 0 {
				shown = append(shown, p)
			}
		}
		slices.SortStableFunc(shown, func(a, b map[string]any) int {
			return cmp.Compare(api.Num(b, "useAmount"), api.Num(a, "useAmount"))
		})
		fmt.Fprintf(w, "%s (%d/%d)\n", month, len(shown), len(items))
		for _, p := range shown {
			t := api.Obj(p, "productDemandType")
			region := ""
			if r := api.Str(t, "regionCode"); r != "" {
				region = " " + r
			}
			fmt.Fprintf(w, "  %12s  demand=%s  %s (%s%s)\n",
				won(api.Num(p, "useAmount")), won(api.Num(p, "demandAmount")),
				api.Str(t, "codeName"), api.Str(t, "code"), region)
		}
	}
}

// usageSum 은 계약(인스턴스) × 과금 항목별 기간 합계다.
type usageSum struct {
	kind, instanceName, instanceNo, metering, unit string
	quantity                                       float64
	days                                           int
}

// sumUsage 는 사용자 단위(userUsageQuantity)를 쓴다 — usageQuantity 는 내부 단위라 콘솔 표기와 다르다.
func sumUsage(rows []map[string]any) []usageSum {
	byKey := map[string]*usageSum{}
	var order []*usageSum
	for _, r := range rows {
		qty := api.Num(r, "usage", "userUsageQuantity")
		if qty == 0 {
			continue
		}
		key := api.Str(r, "contract", "contractNo") + "|" + api.Str(r, "usage", "meteringType", "code")
		cur, ok := byKey[key]
		if !ok {
			cur = &usageSum{
				kind:         api.Str(r, "contractProduct", "productItemKind", "code"),
				instanceName: orDash(api.Str(r, "contract", "instanceName")),
				instanceNo:   api.Str(r, "contractProduct", "instanceNo"),
				metering:     api.Str(r, "usage", "meteringType", "codeName"),
				unit:         api.Str(r, "usage", "userUnit", "codeName"),
			}
			byKey[key] = cur
			order = append(order, cur)
		}
		cur.quantity += qty
		cur.days++
	}
	out := make([]usageSum, 0, len(order))
	for _, u := range order {
		out = append(out, *u)
	}
	slices.SortStableFunc(out, func(a, b usageSum) int {
		return cmp.Or(cmp.Compare(a.kind, b.kind), cmp.Compare(a.instanceName, b.instanceName))
	})
	return out
}

func renderDailyUsage(w io.Writer, rows []map[string]any) {
	sums := sumUsage(rows)
	if len(sums) == 0 {
		fmt.Fprintf(w, "(사용량 없음 — 원본 %d건 모두 0)\n", len(rows))
		return
	}
	for _, u := range sums {
		fmt.Fprintf(w, "%-10s %s (%s)  %s  %s %s  days=%d\n",
			u.kind, u.instanceName, u.instanceNo, u.metering, grouped(u.quantity, 2), u.unit, u.days)
	}
}
