package cmd

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sangwoo-kr/ncp-cli/internal/api"
)

func newACG(app *App) *cobra.Command {
	vs := func() *api.VServer { return api.NewVServer(app.client, app.region) }

	return service("acg", "ACG(방화벽) 조회 · 규칙 추가/삭제",
		leaf(spec{line: "acg list [vpcNo]", describe: "ACG 목록", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				acgs, err := vs().ACGs(c.Context(), arg(args, 0))
				if err != nil {
					return err
				}
				return app.emit(c, acgs, func(w io.Writer) { renderACGList(w, acgs, app.region) })
			}),

		leaf(spec{line: "acg get <name|acgNo>", describe: "ACG 상세와 inbound/outbound 규칙", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				acg, err := vs().ResolveACG(c.Context(), arg(args, 0))
				if err != nil {
					return err
				}
				rules, err := vs().ACGRules(c.Context(), api.Str(acg, "accessControlGroupNo"))
				if err != nil {
					return err
				}
				// 사람 출력은 규칙을 ACG 아래 붙이지만, 그 관계가 JSON 에서는 중첩이어야 한다.
				acg["accessControlGroupRuleList"] = rules
				return app.emit(c, acg, func(w io.Writer) { renderACG(w, acg, rules) })
			}),

		acgRuleOp(app, spec{
			line:     "acg rule-add <name|acgNo> <in|out> <protocol> <ipBlock|acgNo> [port] [description]",
			describe: "규칙 추가 (기존 규칙에 덧붙인다) — Terraform 이 관리하는 ACG 는 drift 가 생긴다",
			min:      4, max: -1,
		}, true),
		acgRuleOp(app, spec{
			line:     "acg rule-rm <name|acgNo> <in|out> <protocol> <ipBlock|acgNo> [port]",
			describe: "protocol·대상·port 가 일치하는 규칙 삭제 — Terraform 이 관리하는 ACG 는 drift 가 생긴다",
			min:      4, max: 5,
		}, false),
	)
}

// acgRuleOp — port 는 TCP·UDP 에만 있어서 그 뒤의 위치 인자는 protocol 을 보고 해석한다.
func acgRuleOp(app *App, s spec, add bool) *cobra.Command {
	return leaf(s, func(c *cobra.Command, args []string) error {
		inbound, rule, err := parseACGRule(args[1:])
		if err == nil && !add && rule.Description != "" {
			err = fmt.Errorf("usage: ncp %s", s.line)
		}
		if err != nil {
			return err
		}
		vs := api.NewVServer(app.client, app.region)
		acg, err := vs.ResolveACG(c.Context(), args[0])
		if err != nil {
			return err
		}
		if err := vs.ChangeACGRule(c.Context(), acg, add, inbound, rule); err != nil {
			return err
		}
		res := acgRuleResult{
			AccessControlGroupNo: api.Str(acg, "accessControlGroupNo"), VpcNo: api.Str(acg, "vpcNo"),
			Direction: "outbound", Protocol: rule.Protocol, IPBlock: rule.IPBlock,
			SourceACG: rule.SourceACG, PortRange: rule.PortRange, Action: "removed",
		}
		if inbound {
			res.Direction = "inbound"
		}
		if add {
			res.Action = "added"
		}
		return app.emit(c, res, func(w io.Writer) {
			fmt.Fprintf(w, "%s %s %s %s port=%s — %s (acgNo=%s)\n", res.Action, res.Direction, rule.Protocol,
				ruleTarget(rule.IPBlock, rule.SourceACG), orDash(rule.PortRange),
				api.Str(acg, "accessControlGroupName"), res.AccessControlGroupNo)
		})
	})
}

// parseACGRule 은 `<in|out> <protocol> <ipBlock|acgNo> [port] [description...]` 을 읽는다.
// 대상은 '/' 가 있으면 CIDR, 숫자면 출발지(목적지) ACG 번호다.
func parseACGRule(args []string) (inbound bool, r api.ACGRule, err error) {
	switch args[0] {
	case "in":
		inbound = true
	case "out":
	default:
		return false, r, fmt.Errorf("방향은 in 또는 out 이다: '%s'", args[0])
	}

	r.Protocol = strings.ToUpper(args[1])
	switch target := args[2]; {
	case strings.Contains(target, "/"):
		r.IPBlock = target
	case target != "" && strings.Trim(target, "0123456789") == "":
		r.SourceACG = target
	default:
		return false, r, fmt.Errorf("대상은 CIDR(예: 10.0.0.0/16, 단일 IP 는 /32) 또는 ACG 번호다: '%s'", target)
	}

	rest := args[3:]
	switch r.Protocol {
	case "TCP", "UDP", "6", "17":
		if len(rest) == 0 {
			return false, r, fmt.Errorf("%s 규칙은 port 가 필요하다 (예: 22, 1-65535)", r.Protocol)
		}
		r.PortRange, rest = rest[0], rest[1:]
	}
	r.Description = strings.Join(rest, " ")
	return inbound, r, nil
}

type acgRuleResult struct {
	AccessControlGroupNo string `json:"accessControlGroupNo"`
	VpcNo                string `json:"vpcNo"`
	Direction            string `json:"direction"`
	Protocol             string `json:"protocolTypeCode"`
	IPBlock              string `json:"ipBlock,omitempty"`
	SourceACG            string `json:"accessControlGroupSequence,omitempty"`
	PortRange            string `json:"portRange,omitempty"`
	Action               string `json:"action"`
}

func ruleTarget(ipBlock, sourceACG string) string {
	if ipBlock != "" {
		return ipBlock
	}
	return "acg:" + sourceACG
}

func renderACGList(w io.Writer, acgs []map[string]any, region string) {
	if len(acgs) == 0 {
		fmt.Fprintf(w, "(region %s 에 ACG 없음)\n", region)
		return
	}
	for _, a := range acgs {
		def := ""
		if api.Bool(a, "isDefault") {
			def = " default"
		}
		fmt.Fprintf(w, "%s acgNo=%s vpcNo=%s [%s]%s %s\n",
			api.Str(a, "accessControlGroupName"), api.Str(a, "accessControlGroupNo"), api.Str(a, "vpcNo"),
			api.Str(a, "accessControlGroupStatus", "code"), def, api.Str(a, "accessControlGroupDescription"))
	}
}

func renderACG(w io.Writer, a map[string]any, rules []map[string]any) {
	r := rows{w: w, width: 13}
	r.put("name", api.Str(a, "accessControlGroupName"))
	r.put("acgNo", api.Str(a, "accessControlGroupNo"))
	r.put("vpcNo", api.Str(a, "vpcNo"))
	r.put("status", api.Str(a, "accessControlGroupStatus", "code"))
	r.put("default", yn(api.Bool(a, "isDefault")))
	r.put("description", api.Str(a, "accessControlGroupDescription"))
	for _, dir := range []struct{ label, code string }{{"inbound", "INBND"}, {"outbound", "OTBND"}} {
		fmt.Fprintln(w, dir.label)
		n := 0
		for _, rule := range rules {
			if api.Str(rule, "accessControlGroupRuleType", "code") != dir.code {
				continue
			}
			n++
			line := fmt.Sprintf("  %-5s %-18s %-11s %s", api.Str(rule, "protocolType", "code"),
				ruleTarget(api.Str(rule, "ipBlock"), api.Str(rule, "accessControlGroupSequence")),
				orDash(api.Str(rule, "portRange")), api.Str(rule, "accessControlGroupRuleDescription"))
			fmt.Fprintln(w, strings.TrimRight(line, " "))
		}
		if n == 0 {
			fmt.Fprintln(w, "  (없음)")
		}
	}
}
