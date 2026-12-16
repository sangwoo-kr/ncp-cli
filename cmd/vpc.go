package cmd

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sangwoo-kr/ncp-cli/internal/api"
)

func newVPC(app *App) *cobra.Command {
	vpc := func() *api.VPC { return api.NewVPC(app.client) }

	// vpcNo 를 받는 커맨드는 리전을 NCP_REGION 으로 고정하고, vpcNo 가 없으면 리전 전체를 본다.
	scope := func(vpcNo string) string {
		if vpcNo == "" {
			return "region " + app.region
		}
		return "region " + app.region + " vpcNo=" + vpcNo
	}

	// 상세 커맨드는 이름 또는 번호 하나를 받아 NCP_REGION 에서 찾는다.
	detail := func(s spec, resolve func(*api.VPC, context.Context, string, string) (map[string]any, error),
		render func(io.Writer, map[string]any)) *cobra.Command {
		return leaf(s, func(c *cobra.Command, args []string) error {
			m, err := resolve(vpc(), c.Context(), app.region, arg(args, 0))
			if err != nil {
				return err
			}
			return app.emit(c, m, func(w io.Writer) { render(w, m) })
		})
	}

	return service("vpc", "VPC · Subnet · 라우트 테이블 · NACL · Deny-Allow Group · NAT Gateway · Peering 조회",
		leaf(spec{
			line:     "vpc list [regionCode]",
			describe: "VPC 목록과 각 VPC 의 subnet 을 함께 출력 (자격증명·서명·도달성 확인용)",
			min:      0, max: 1,
		}, func(c *cobra.Command, args []string) error {
			region := app.region
			if r := arg(args, 0); r != "" {
				region = r
			}
			vpcs, err := vpc().ListWithSubnets(c.Context(), region)
			if err != nil {
				return err
			}
			return app.emit(c, vpcs, func(w io.Writer) { renderVPCList(w, vpcs, region) })
		}),

		detail(spec{line: "vpc get <name|vpcNo>", describe: "VPC 상세와 subnet", min: 0, max: 1},
			(*api.VPC).ResolveVPC, renderVPC),

		detail(spec{line: "vpc subnet-get <name|subnetNo>", describe: "Subnet 상세 — 유형·용도·NACL", min: 0, max: 1},
			(*api.VPC).ResolveSubnet, renderSubnet),

		leaf(spec{line: "vpc routes [vpcNo]", describe: "라우트 테이블별 연관 subnet 과 라우트", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				tables, err := vpc().RouteTables(c.Context(), app.region, arg(args, 0))
				if err != nil {
					return err
				}
				return app.emit(c, tables, func(w io.Writer) { renderRouteTables(w, tables, scope(arg(args, 0))) })
			}),

		detail(spec{line: "vpc route-get <name|routeTableNo>", describe: "라우트 테이블 상세와 연관 subnet·라우트", min: 0, max: 1},
			(*api.VPC).ResolveRouteTable, renderRouteTable),

		leaf(spec{line: "vpc nacl [vpcNo]", describe: "Network ACL 별 적용 subnet 과 inbound/outbound 규칙", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				acls, err := vpc().NetworkACLs(c.Context(), app.region, arg(args, 0))
				if err != nil {
					return err
				}
				return app.emit(c, acls, func(w io.Writer) { renderNetworkACLs(w, acls, scope(arg(args, 0))) })
			}),

		detail(spec{line: "vpc nacl-get <name|networkAclNo>", describe: "Network ACL 상세와 적용 subnet·규칙", min: 0, max: 1},
			(*api.VPC).ResolveNetworkACL, renderNetworkACL),

		leaf(spec{line: "vpc nacl-groups [vpcNo]", describe: "NACL 규칙 대상으로 쓰는 Deny-Allow Group 목록", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				groups, err := vpc().DenyAllowGroups(c.Context(), app.region, arg(args, 0))
				if err != nil {
					return err
				}
				return app.emit(c, groups, func(w io.Writer) { renderDenyAllowGroups(w, groups, scope(arg(args, 0))) })
			}),

		detail(spec{line: "vpc nacl-group-get <name|networkAclDenyAllowGroupNo>", describe: "Deny-Allow Group 상세와 IP 목록", min: 0, max: 1},
			(*api.VPC).ResolveDenyAllowGroup, renderDenyAllowGroup),

		leaf(spec{line: "vpc nat [vpcNo]", describe: "NAT Gateway 목록 — 유형·zone·subnet·IP·상태", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				gws, err := vpc().NatGateways(c.Context(), app.region, arg(args, 0))
				if err != nil {
					return err
				}
				return app.emit(c, gws, func(w io.Writer) { renderNatGateways(w, gws, scope(arg(args, 0))) })
			}),

		detail(spec{line: "vpc nat-get <name|natGatewayInstanceNo>", describe: "NAT Gateway 상세와 IP 목록", min: 0, max: 1},
			(*api.VPC).ResolveNatGateway, renderNatGateway),

		leaf(spec{line: "vpc peering", describe: "VPC Peering 목록 — 요청·수락 VPC, 역방향 여부", min: 0, max: 0},
			func(c *cobra.Command, _ []string) error {
				peers, err := vpc().Peerings(c.Context(), app.region)
				if err != nil {
					return err
				}
				return app.emit(c, peers, func(w io.Writer) { renderPeerings(w, peers, scope("")) })
			}),

		detail(spec{line: "vpc peering-get <name|vpcPeeringInstanceNo>", describe: "VPC Peering 상세 — 양쪽 VPC 소유자·역방향 피어링", min: 0, max: 1},
			(*api.VPC).ResolvePeering, renderPeering),
	)
}

func renderVPCList(w io.Writer, vpcs []map[string]any, region string) {
	if len(vpcs) == 0 {
		fmt.Fprintf(w, "(region %s 에 VPC 없음)\n", region)
		return
	}
	for _, v := range vpcs {
		// 코드성 필드는 {code, codeName} 중첩이다 — vpcStatus.code 로 꺼내야 한다.
		fmt.Fprintf(w, "VPC vpcNo=%s %s %s (%s)\n",
			api.Str(v, "vpcNo"), api.Str(v, "vpcName"), api.Str(v, "ipv4CidrBlock"), api.Str(v, "vpcStatus", "code"))
		for _, s := range api.AsObjs(v["subnetList"]) {
			fmt.Fprintf(w, "  subnetNo=%s %s zone=%s %s %s/%s\n",
				api.Str(s, "subnetNo"), api.Str(s, "subnetName"), api.Str(s, "zoneCode"),
				api.Str(s, "subnet"), api.Str(s, "subnetType", "code"), api.Str(s, "usageType", "code"))
		}
	}
}

func renderSubnetRefs(w io.Writer, subnets []map[string]any) {
	for _, s := range subnets {
		fmt.Fprintf(w, "  subnet subnetNo=%s %s %s zone=%s\n",
			api.Str(s, "subnetNo"), api.Str(s, "subnetName"), api.Str(s, "subnet"), api.Str(s, "zoneCode"))
	}
}

// nameNo 는 "name(no)" 이고 번호가 비면 이름만 낸다 — LOCAL 라우트는 targetNo 가 빈 문자열로 온다.
func nameNo(name, no string) string {
	if no == "" {
		return name
	}
	return name + "(" + no + ")"
}

func renderRouteTables(w io.Writer, tables []map[string]any, scope string) {
	if len(tables) == 0 {
		fmt.Fprintf(w, "(%s 에 라우트 테이블 없음)\n", scope)
		return
	}
	for _, t := range tables {
		fmt.Fprintf(w, "RouteTable routeTableNo=%s %s %s default=%s vpcNo=%s (%s)\n",
			api.Str(t, "routeTableNo"), api.Str(t, "routeTableName"), api.Str(t, "supportedSubnetType", "code"),
			yn(api.Bool(t, "isDefault")), api.Str(t, "vpcNo"), api.Str(t, "routeTableStatus", "code"))
		renderSubnetRefs(w, api.AsObjs(t["subnetList"]))
		for _, r := range api.AsObjs(t["routeList"]) {
			fmt.Fprintf(w, "  route %s -> %s %s\n", api.Str(r, "destinationCidrBlock"),
				api.Str(r, "targetType", "code"), nameNo(api.Str(r, "targetName"), api.Str(r, "targetNo")))
		}
	}
}

func renderNetworkACLs(w io.Writer, acls []map[string]any, scope string) {
	if len(acls) == 0 {
		fmt.Fprintf(w, "(%s 에 Network ACL 없음)\n", scope)
		return
	}
	for _, a := range acls {
		fmt.Fprintf(w, "NACL networkAclNo=%s %s default=%s vpcNo=%s (%s)\n",
			api.Str(a, "networkAclNo"), api.Str(a, "networkAclName"), yn(api.Bool(a, "isDefault")),
			api.Str(a, "vpcNo"), api.Str(a, "networkAclStatus", "code"))
		renderSubnetRefs(w, api.AsObjs(a["subnetList"]))
		rules := api.AsObjs(a["networkAclRuleList"])
		if len(rules) == 0 {
			fmt.Fprintln(w, "  (규칙 없음)")
		}
		for _, r := range rules {
			fmt.Fprintf(w, "  %s priority=%s %s %s port=%s %s\n",
				api.Str(r, "networkAclRuleType", "code"), api.Str(r, "priority"), api.Str(r, "protocolType", "code"),
				naclTarget(r), orDash(api.Str(r, "portRange")), api.Str(r, "ruleAction", "code"))
		}
	}
}

func renderNatGateways(w io.Writer, gws []map[string]any, scope string) {
	if len(gws) == 0 {
		fmt.Fprintf(w, "(%s 에 NAT Gateway 없음)\n", scope)
		return
	}
	for _, g := range gws {
		fmt.Fprintf(w, "%s natGatewayInstanceNo=%s %s zone=%s subnet=%s private=%s public=%s vpc=%s (%s)\n",
			api.Str(g, "natGatewayName"), api.Str(g, "natGatewayInstanceNo"), api.Str(g, "natGatewayType", "code"),
			api.Str(g, "zoneCode"), nameNo(api.Str(g, "subnetName"), api.Str(g, "subnetNo")),
			orDash(api.Str(g, "privateIp")), orDash(api.Str(g, "publicIp")),
			nameNo(api.Str(g, "vpcName"), api.Str(g, "vpcNo")), api.Str(g, "natGatewayInstanceStatus", "code"))
	}
}

func renderPeerings(w io.Writer, peers []map[string]any, scope string) {
	if len(peers) == 0 {
		fmt.Fprintf(w, "(%s 에 VPC Peering 없음)\n", scope)
		return
	}
	for _, p := range peers {
		fmt.Fprintf(w, "%s vpcPeeringInstanceNo=%s %s %s -> %s %s reverse=%s crossAccount=%s (%s)\n",
			api.Str(p, "vpcPeeringName"), api.Str(p, "vpcPeeringInstanceNo"),
			nameNo(api.Str(p, "sourceVpcName"), api.Str(p, "sourceVpcNo")), api.Str(p, "sourceVpcIpv4CidrBlock"),
			nameNo(api.Str(p, "targetVpcName"), api.Str(p, "targetVpcNo")), api.Str(p, "targetVpcIpv4CidrBlock"),
			yn(api.Bool(p, "hasReverseVpcPeering")), yn(api.Bool(p, "isBetweenAccounts")),
			api.Str(p, "vpcPeeringInstanceStatus", "code"))
	}
}

// statusText 는 "statusName [code] op=code" 다. 상태명이 없는 리소스(VPC·Subnet 등)는 code 만 낸다.
func statusText(m map[string]any, prefix string) string {
	code := api.Str(m, prefix+"Status", "code")
	name := api.Str(m, prefix+"StatusName")
	if name == "" {
		return code
	}
	return fmt.Sprintf("%s [%s] op=%s", name, code, api.Str(m, prefix+"Operation", "code"))
}

func putDescription(r rows, m map[string]any, key string) {
	if d := api.Str(m, key); d != "" {
		r.put("description", d)
	}
}

func putSubnets(r rows, subnets []map[string]any) {
	if len(subnets) == 0 {
		r.put("subnet", "-")
	}
	for _, s := range subnets {
		kind := api.Str(s, "subnetType", "code")
		// getRouteTableSubnetList 의 원소에는 usageType 이 없다(실측).
		if u := api.Str(s, "usageType", "code"); u != "" {
			kind += "/" + u
		}
		r.putf("subnet", "%s subnetNo=%s %s zone=%s %s", api.Str(s, "subnetName"), api.Str(s, "subnetNo"),
			api.Str(s, "subnet"), api.Str(s, "zoneCode"), kind)
	}
}

func renderVPC(w io.Writer, v map[string]any) {
	r := rows{w: w, width: 12}
	r.put("name", api.Str(v, "vpcName"))
	r.put("no", api.Str(v, "vpcNo"))
	r.put("cidr", api.Str(v, "ipv4CidrBlock"))
	r.put("status", statusText(v, "vpc"))
	r.put("region", api.Str(v, "regionCode"))
	r.put("created", api.Str(v, "createDate"))
	putSubnets(r, api.AsObjs(v["subnetList"]))
}

func renderSubnet(w io.Writer, s map[string]any) {
	r := rows{w: w, width: 12}
	r.put("name", api.Str(s, "subnetName"))
	r.put("no", api.Str(s, "subnetNo"))
	r.put("cidr", api.Str(s, "subnet"))
	r.putf("type", "%s/%s", api.Str(s, "subnetType", "code"), api.Str(s, "usageType", "code"))
	r.put("status", statusText(s, "subnet"))
	r.putf("zone", "%s vpcNo=%s", api.Str(s, "zoneCode"), api.Str(s, "vpcNo"))
	r.put("networkAcl", orDash(api.Str(s, "networkAclNo")))
	r.put("created", api.Str(s, "createDate"))
}

func renderRouteTable(w io.Writer, t map[string]any) {
	r := rows{w: w, width: 12}
	r.put("name", api.Str(t, "routeTableName"))
	r.put("no", api.Str(t, "routeTableNo"))
	r.putf("type", "%s default=%s", api.Str(t, "supportedSubnetType", "code"), yn(api.Bool(t, "isDefault")))
	r.put("status", statusText(t, "routeTable"))
	r.put("vpcNo", api.Str(t, "vpcNo"))
	putDescription(r, t, "routeTableDescription")
	putSubnets(r, api.AsObjs(t["subnetList"]))
	for _, rt := range api.AsObjs(t["routeList"]) {
		r.putf("route", "%s -> %s %s", api.Str(rt, "destinationCidrBlock"),
			api.Str(rt, "targetType", "code"), nameNo(api.Str(rt, "targetName"), api.Str(rt, "targetNo")))
	}
}

func renderNetworkACL(w io.Writer, a map[string]any) {
	r := rows{w: w, width: 12}
	r.put("name", api.Str(a, "networkAclName"))
	r.put("no", api.Str(a, "networkAclNo"))
	r.put("status", statusText(a, "networkAcl"))
	r.put("default", yn(api.Bool(a, "isDefault")))
	r.put("vpcNo", api.Str(a, "vpcNo"))
	putDescription(r, a, "networkAclDescription")
	r.put("created", api.Str(a, "createDate"))
	putSubnets(r, api.AsObjs(a["subnetList"]))
	for _, dir := range []struct{ label, code string }{{"inbound", "INBND"}, {"outbound", "OTBND"}} {
		fmt.Fprintln(w, dir.label)
		n := 0
		for _, rule := range api.AsObjs(a["networkAclRuleList"]) {
			if api.Str(rule, "networkAclRuleType", "code") != dir.code {
				continue
			}
			n++
			line := fmt.Sprintf("  priority=%s %s %s port=%s %s %s", api.Str(rule, "priority"),
				api.Str(rule, "protocolType", "code"), naclTarget(rule), orDash(api.Str(rule, "portRange")),
				api.Str(rule, "ruleAction", "code"), api.Str(rule, "networkAclRuleDescription"))
			fmt.Fprintln(w, strings.TrimRight(line, " "))
		}
		if n == 0 {
			fmt.Fprintln(w, "  (없음)")
		}
	}
}

// naclTarget — 규칙 대상은 ipBlock 과 Deny-Allow Group 중 하나로 온다.
func naclTarget(rule map[string]any) string {
	if ip := api.Str(rule, "ipBlock"); ip != "" {
		return "ip=" + ip
	}
	return "group=" + api.Str(rule, "denyAllowGroupNo")
}

func renderDenyAllowGroups(w io.Writer, groups []map[string]any, scope string) {
	if len(groups) == 0 {
		fmt.Fprintf(w, "(%s 에 Deny-Allow Group 없음)\n", scope)
		return
	}
	for _, g := range groups {
		fmt.Fprintf(w, "%s networkAclDenyAllowGroupNo=%s vpcNo=%s applied=%s (%s)\n",
			api.Str(g, "networkAclDenyAllowGroupName"), api.Str(g, "networkAclDenyAllowGroupNo"),
			api.Str(g, "vpcNo"), yn(api.Bool(g, "isApplied")), api.Str(g, "networkAclDenyAllowGroupStatus", "code"))
	}
}

func renderDenyAllowGroup(w io.Writer, g map[string]any) {
	r := rows{w: w, width: 12}
	r.put("name", api.Str(g, "networkAclDenyAllowGroupName"))
	r.put("no", api.Str(g, "networkAclDenyAllowGroupNo"))
	r.put("status", statusText(g, "networkAclDenyAllowGroup"))
	r.put("applied", yn(api.Bool(g, "isApplied")))
	r.put("vpcNo", api.Str(g, "vpcNo"))
	putDescription(r, g, "networkAclDenyAllowGroupDescription")
	r.put("created", api.Str(g, "createDate"))
	r.put("ip", joinOrDash(api.StrList(g, "ipList")))
}

func renderNatGateway(w io.Writer, g map[string]any) {
	r := rows{w: w, width: 12}
	r.put("name", api.Str(g, "natGatewayName"))
	r.put("no", api.Str(g, "natGatewayInstanceNo"))
	r.put("type", api.Str(g, "natGatewayType", "code"))
	r.put("status", statusText(g, "natGatewayInstance"))
	r.putf("zone", "%s vpc=%s subnet=%s", api.Str(g, "zoneCode"),
		nameNo(api.Str(g, "vpcName"), api.Str(g, "vpcNo")), nameNo(api.Str(g, "subnetName"), api.Str(g, "subnetNo")))
	for _, ip := range api.Objs(g, "natGatewayIpList") {
		r.putf("ip", "%s private=%s public=%s", api.Str(ip, "type"), api.Str(ip, "privateIp"),
			nameNo(orDash(api.Str(ip, "publicIp")), api.Str(ip, "publicIpInstanceNo")))
	}
	putDescription(r, g, "natGatewayDescription")
	r.put("created", api.Str(g, "createDate"))
}

func renderPeering(w io.Writer, p map[string]any) {
	r := rows{w: w, width: 13}
	r.put("name", api.Str(p, "vpcPeeringName"))
	r.put("no", api.Str(p, "vpcPeeringInstanceNo"))
	r.put("status", statusText(p, "vpcPeeringInstance"))
	r.putf("source", "%s %s owner=%s", nameNo(api.Str(p, "sourceVpcName"), api.Str(p, "sourceVpcNo")),
		api.Str(p, "sourceVpcIpv4CidrBlock"), orDash(api.Str(p, "sourceVpcLoginId")))
	r.putf("target", "%s %s owner=%s", nameNo(api.Str(p, "targetVpcName"), api.Str(p, "targetVpcNo")),
		api.Str(p, "targetVpcIpv4CidrBlock"), orDash(api.Str(p, "targetVpcLoginId")))
	r.put("crossAccount", yn(api.Bool(p, "isBetweenAccounts")))
	r.putf("reverse", "%s %s", yn(api.Bool(p, "hasReverseVpcPeering")), orDash(api.Str(p, "reverseVpcPeeringInstanceNo")))
	putDescription(r, p, "vpcPeeringDescription")
	r.put("created", api.Str(p, "createDate"))
	r.put("modified", api.Str(p, "lastModifyDate"))
}
