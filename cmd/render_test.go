package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sangwoo-kr/ncp-cli/internal/api"
)

// 사람용 출력은 CI·스크립트가 읽을 수 있는 표면이라 함부로 바꾸지 않는다. 렌더러를 HTTP 와
// 분리해 두었으므로 fixture 로 직접 고정한다.

// obj 는 fixture 를 응답과 같은 형태로 만든다 — 숫자가 json.Number 여야 큰 정수가 보존된다.
func obj(t *testing.T, src string) map[string]any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(src))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		t.Fatal(err)
	}
	return m
}

func render(f func(w *bytes.Buffer)) []string {
	var buf bytes.Buffer
	f(&buf)
	s := strings.TrimSuffix(buf.String(), "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func wantLines(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("줄 수 %d, 기대 %d\n  got:  %#v\n  want: %#v", len(got), len(want), got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("줄 %d:\n  got  %q\n  want %q", i, got[i], want[i])
		}
	}
}

func TestRenderVPCList(t *testing.T) {
	v := obj(t, `{"vpcNo":"1234","vpcName":"main","ipv4CidrBlock":"10.0.0.0/16",
		"vpcStatus":{"code":"RUN"},
		"subnetList":[{"subnetNo":"5678","subnetName":"pub","zoneCode":"KR-1","subnet":"10.0.1.0/24",
		"subnetType":{"code":"PUBLIC"},"usageType":{"code":"GEN"}}]}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderVPCList(w, []map[string]any{v}, "KR") }),
		"VPC vpcNo=1234 main 10.0.0.0/16 (RUN)",
		"  subnetNo=5678 pub zone=KR-1 10.0.1.0/24 PUBLIC/GEN",
	)

	wantLines(t, render(func(w *bytes.Buffer) { renderVPCList(w, nil, "KR") }),
		"(region KR 에 VPC 없음)")
}

func TestRenderRouteTables(t *testing.T) {
	rt := obj(t, `{"routeTableNo":"77","routeTableName":"priv","vpcNo":"1234","isDefault":true,
		"supportedSubnetType":{"code":"PRIVATE"},"routeTableStatus":{"code":"RUN"},
		"subnetList":[{"subnetNo":"5678","subnetName":"db","subnet":"10.0.2.0/24","zoneCode":"KR-1"}],
		"routeList":[
		{"destinationCidrBlock":"0.0.0.0/0","targetType":{"code":"NATGW"},"targetName":"natgw","targetNo":"119"},
		{"destinationCidrBlock":"10.0.0.0/16","targetType":{"code":"LOCAL"},"targetName":"LOCAL","targetNo":""}]}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderRouteTables(w, []map[string]any{rt}, "region KR") }),
		"RouteTable routeTableNo=77 priv PRIVATE default=Y vpcNo=1234 (RUN)",
		"  subnet subnetNo=5678 db 10.0.2.0/24 zone=KR-1",
		"  route 0.0.0.0/0 -> NATGW natgw(119)",
		"  route 10.0.0.0/16 -> LOCAL LOCAL",
	)
	wantLines(t, render(func(w *bytes.Buffer) { renderRouteTables(w, nil, "region KR vpcNo=1") }),
		"(region KR vpcNo=1 에 라우트 테이블 없음)")
}

// 규칙 필드는 문서(common-vapidatatype-networkaclrule) 기준이다 — 실계정에 규칙이 없어 실물 대조를 못 했다.
func TestRenderNetworkACLs(t *testing.T) {
	acl := obj(t, `{"networkAclNo":"42","networkAclName":"web","vpcNo":"1234","isDefault":false,
		"networkAclStatus":{"code":"RUN"},
		"subnetList":[{"subnetNo":"5678","subnetName":"pub","subnet":"10.0.1.0/24","zoneCode":"KR-1"}],
		"networkAclRuleList":[
		{"priority":0,"protocolType":{"code":"TCP"},"portRange":"22","ruleAction":{"code":"ALLOW"},
		 "ipBlock":"0.0.0.0/0","networkAclRuleType":{"code":"INBND"}},
		{"priority":10,"protocolType":{"code":"ICMP"},"ruleAction":{"code":"DROP"},
		 "ipBlock":"","denyAllowGroupNo":"88","networkAclRuleType":{"code":"OTBND"}}]}`)
	empty := obj(t, `{"networkAclNo":"43","networkAclName":"def","vpcNo":"1234","isDefault":true,
		"networkAclStatus":{"code":"RUN"},"subnetList":[],"networkAclRuleList":[]}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderNetworkACLs(w, []map[string]any{acl, empty}, "region KR") }),
		"NACL networkAclNo=42 web default=N vpcNo=1234 (RUN)",
		"  subnet subnetNo=5678 pub 10.0.1.0/24 zone=KR-1",
		"  INBND priority=0 TCP ip=0.0.0.0/0 port=22 ALLOW",
		"  OTBND priority=10 ICMP group=88 port=- DROP",
		"NACL networkAclNo=43 def default=Y vpcNo=1234 (RUN)",
		"  (규칙 없음)",
	)
	wantLines(t, render(func(w *bytes.Buffer) { renderNetworkACLs(w, nil, "region KR") }),
		"(region KR 에 Network ACL 없음)")
}

func TestRenderNatGateways(t *testing.T) {
	pub := obj(t, `{"natGatewayName":"gw","natGatewayInstanceNo":"119","natGatewayType":{"code":"PBLIP"},
		"zoneCode":"KR-1","subnetName":"nat","subnetNo":"282","privateIp":"10.0.102.6","publicIp":"211.0.0.1",
		"vpcName":"main","vpcNo":"1234","natGatewayInstanceStatus":{"code":"RUN"}}`)
	prv := obj(t, `{"natGatewayName":"pgw","natGatewayInstanceNo":"120","natGatewayType":{"code":"PRVT"},
		"zoneCode":"KR-2","subnetName":"nat2","subnetNo":"283","privateIp":"10.0.103.6",
		"vpcName":"main","vpcNo":"1234","natGatewayInstanceStatus":{"code":"INIT"}}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderNatGateways(w, []map[string]any{pub, prv}, "region KR") }),
		"gw natGatewayInstanceNo=119 PBLIP zone=KR-1 subnet=nat(282) private=10.0.102.6 public=211.0.0.1 vpc=main(1234) (RUN)",
		"pgw natGatewayInstanceNo=120 PRVT zone=KR-2 subnet=nat2(283) private=10.0.103.6 public=- vpc=main(1234) (INIT)",
	)
	wantLines(t, render(func(w *bytes.Buffer) { renderNatGateways(w, nil, "region KR") }),
		"(region KR 에 NAT Gateway 없음)")
}

// 필드는 문서(common-vapidatatype-vpcpeeringinstance) 기준이다 — 실계정에 피어링이 없어 실물 대조를 못 했다.
func TestRenderPeerings(t *testing.T) {
	p := obj(t, `{"vpcPeeringName":"a-b","vpcPeeringInstanceNo":"62",
		"sourceVpcNo":"1","sourceVpcName":"a","sourceVpcIpv4CidrBlock":"10.1.0.0/16",
		"targetVpcNo":"2","targetVpcName":"b","targetVpcIpv4CidrBlock":"10.2.0.0/16",
		"hasReverseVpcPeering":true,"isBetweenAccounts":false,"vpcPeeringInstanceStatus":{"code":"RUN"}}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderPeerings(w, []map[string]any{p}, "region KR") }),
		"a-b vpcPeeringInstanceNo=62 a(1) 10.1.0.0/16 -> b(2) 10.2.0.0/16 reverse=Y crossAccount=N (RUN)")
	wantLines(t, render(func(w *bytes.Buffer) { renderPeerings(w, nil, "region KR") }),
		"(region KR 에 VPC Peering 없음)")
}

// 라우트 테이블 subnet 목록(getRouteTableSubnetList)에는 usageType 이 없어 유형만 찍힌다.
func TestRenderVPCSubnetRouteTable(t *testing.T) {
	v := obj(t, `{"vpcNo":"1234","vpcName":"main","ipv4CidrBlock":"10.0.0.0/16","vpcStatus":{"code":"RUN"},
		"regionCode":"KR","createDate":"2026-01-12T11:42:28+0900",
		"subnetList":[{"subnetNo":"5678","subnetName":"pub","zoneCode":"KR-1","subnet":"10.0.1.0/24",
			"subnetType":{"code":"PUBLIC"},"usageType":{"code":"GEN"}}]}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderVPC(w, v) }),
		"name        main",
		"no          1234",
		"cidr        10.0.0.0/16",
		"status      RUN",
		"region      KR",
		"created     2026-01-12T11:42:28+0900",
		"subnet      pub subnetNo=5678 10.0.1.0/24 zone=KR-1 PUBLIC/GEN",
	)

	s := obj(t, `{"subnetNo":"5678","subnetName":"pub","vpcNo":"1234","zoneCode":"KR-1","subnet":"10.0.1.0/24",
		"subnetStatus":{"code":"RUN"},"subnetType":{"code":"PUBLIC"},"usageType":{"code":"GEN"},
		"networkAclNo":"42","createDate":"2026-01-12T11:42:34+0900"}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderSubnet(w, s) }),
		"name        pub",
		"no          5678",
		"cidr        10.0.1.0/24",
		"type        PUBLIC/GEN",
		"status      RUN",
		"zone        KR-1 vpcNo=1234",
		"networkAcl  42",
		"created     2026-01-12T11:42:34+0900",
	)

	rt := obj(t, `{"routeTableNo":"77","routeTableName":"priv","vpcNo":"1234","isDefault":true,
		"supportedSubnetType":{"code":"PRIVATE"},"routeTableStatus":{"code":"RUN"},"routeTableDescription":"",
		"subnetList":[{"subnetNo":"5679","subnetName":"app","subnet":"10.0.2.0/24","zoneCode":"KR-1",
			"subnetType":{"code":"PRIVATE"}}],
		"routeList":[{"destinationCidrBlock":"0.0.0.0/0","targetType":{"code":"NATGW"},"targetName":"gw","targetNo":"119"},
			{"destinationCidrBlock":"10.0.0.0/16","targetType":{"code":"LOCAL"},"targetName":"LOCAL","targetNo":""}]}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderRouteTable(w, rt) }),
		"name        priv",
		"no          77",
		"type        PRIVATE default=Y",
		"status      RUN",
		"vpcNo       1234",
		"subnet      app subnetNo=5679 10.0.2.0/24 zone=KR-1 PRIVATE",
		"route       0.0.0.0/0 -> NATGW gw(119)",
		"route       10.0.0.0/16 -> LOCAL LOCAL",
	)
}

// 규칙 필드는 문서(common-vapidatatype-networkaclrule) 기준이다 — 실계정 NACL 에 규칙이 없어 실물 대조를 못 했다.
func TestRenderNetworkACL(t *testing.T) {
	a := obj(t, `{"networkAclNo":"42","networkAclName":"web","vpcNo":"1234","isDefault":false,
		"networkAclStatus":{"code":"RUN"},"networkAclDescription":"edge","createDate":"2026-01-12T11:42:28+0900",
		"subnetList":[],
		"networkAclRuleList":[
		{"priority":0,"protocolType":{"code":"TCP"},"portRange":"22","ruleAction":{"code":"ALLOW"},
		 "ipBlock":"10.0.0.0/8","networkAclRuleType":{"code":"INBND"},"networkAclRuleDescription":"ssh"},
		{"priority":10,"protocolType":{"code":"ICMP"},"ruleAction":{"code":"DROP"},
		 "ipBlock":"","denyAllowGroupNo":"88","networkAclRuleType":{"code":"INBND"}}]}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderNetworkACL(w, a) }),
		"name        web",
		"no          42",
		"status      RUN",
		"default     N",
		"vpcNo       1234",
		"description edge",
		"created     2026-01-12T11:42:28+0900",
		"subnet      -",
		"inbound",
		"  priority=0 TCP ip=10.0.0.0/8 port=22 ALLOW ssh",
		"  priority=10 ICMP group=88 port=- DROP",
		"outbound",
		"  (없음)",
	)
}

// Deny-Allow Group 필드는 문서 기준이다 — 실계정에 그룹이 없어 실물 대조를 못 했다.
func TestRenderDenyAllowGroups(t *testing.T) {
	g := obj(t, `{"networkAclDenyAllowGroupNo":"40","networkAclDenyAllowGroupName":"blocked",
		"networkAclDenyAllowGroupStatus":{"code":"RUN"},"vpcNo":"1234","ipList":["10.0.0.1","10.0.0.2"],
		"networkAclDenyAllowGroupDescription":"","createDate":"2021-01-25T19:40:48+0900","isApplied":true}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderDenyAllowGroups(w, []map[string]any{g}, "region KR") }),
		"blocked networkAclDenyAllowGroupNo=40 vpcNo=1234 applied=Y (RUN)")
	wantLines(t, render(func(w *bytes.Buffer) { renderDenyAllowGroups(w, nil, "region KR vpcNo=1") }),
		"(region KR vpcNo=1 에 Deny-Allow Group 없음)")
	wantLines(t, render(func(w *bytes.Buffer) { renderDenyAllowGroup(w, g) }),
		"name        blocked",
		"no          40",
		"status      RUN",
		"applied     Y",
		"vpcNo       1234",
		"created     2021-01-25T19:40:48+0900",
		"ip          10.0.0.1, 10.0.0.2",
	)
}

// 보조 IP 는 natGatewayIpList 에만 있다 — 최상위 privateIp·publicIp 는 PRIMARY 와 같다.
func TestRenderNatGateway(t *testing.T) {
	g := obj(t, `{"natGatewayName":"gw","natGatewayInstanceNo":"119","natGatewayType":{"code":"PBLIP"},
		"natGatewayInstanceStatus":{"code":"RUN"},"natGatewayInstanceStatusName":"Running",
		"natGatewayInstanceOperation":{"code":"NULL"},"zoneCode":"KR-1","subnetName":"nat","subnetNo":"282",
		"vpcName":"main","vpcNo":"1234","privateIp":"10.0.102.6","publicIp":"211.0.0.1",
		"natGatewayDescription":"","createDate":"2026-01-12T11:42:46+0900",
		"natGatewayIpList":[{"type":"PRIMARY","privateIp":"10.0.102.6","publicIp":"211.0.0.1","publicIpInstanceNo":"901"},
			{"type":"SECONDARY","privateIp":"10.0.102.7","publicIp":"211.0.0.2","publicIpInstanceNo":"902"}]}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderNatGateway(w, g) }),
		"name        gw",
		"no          119",
		"type        PBLIP",
		"status      Running [RUN] op=NULL",
		"zone        KR-1 vpc=main(1234) subnet=nat(282)",
		"ip          PRIMARY private=10.0.102.6 public=211.0.0.1(901)",
		"ip          SECONDARY private=10.0.102.7 public=211.0.0.2(902)",
		"created     2026-01-12T11:42:46+0900",
	)
}

// 필드는 문서 응답 예시 기준이다 — 실계정에 피어링이 없어 실물 대조를 못 했다. 데이터타입 표의
// sourceVcNo 는 예시의 sourceVpcNo 와 어긋나 예시를 따른다.
func TestRenderPeering(t *testing.T) {
	p := obj(t, `{"vpcPeeringInstanceNo":"62","vpcPeeringName":"a-b","regionCode":"KR",
		"createDate":"2020-08-05T20:53:16+0900","lastModifyDate":"2020-08-05T20:53:16+0900",
		"vpcPeeringInstanceStatus":{"code":"RUN"},"vpcPeeringInstanceStatusName":"Running",
		"vpcPeeringInstanceOperation":{"code":"NULL"},
		"sourceVpcNo":"1","sourceVpcName":"a","sourceVpcIpv4CidrBlock":"10.1.0.0/16","sourceVpcLoginId":"owner-a",
		"targetVpcNo":"2","targetVpcName":"b","targetVpcIpv4CidrBlock":"10.2.0.0/16","targetVpcLoginId":"owner-b",
		"vpcPeeringDescription":"","hasReverseVpcPeering":false,"isBetweenAccounts":true,"reverseVpcPeeringInstanceNo":""}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderPeering(w, p) }),
		"name         a-b",
		"no           62",
		"status       Running [RUN] op=NULL",
		"source       a(1) 10.1.0.0/16 owner=owner-a",
		"target       b(2) 10.2.0.0/16 owner=owner-b",
		"crossAccount Y",
		"reverse      N -",
		"created      2020-08-05T20:53:16+0900",
		"modified     2020-08-05T20:53:16+0900",
	)
}

// 대상은 CIDR 또는 ACG 번호, port 는 TCP·UDP 에만 있다 — 설명은 사이 공백째로 잇는다.
func TestRenderACG(t *testing.T) {
	a := obj(t, `{"accessControlGroupNo":"400001","accessControlGroupName":"nks-acg","isDefault":false,"vpcNo":"100001",
		"accessControlGroupStatus":{"code":"RUN"},"accessControlGroupDescription":"k8s"}`)
	rule := func(typ, proto, ip, seq, port, desc string) map[string]any {
		return obj(t, fmt.Sprintf(`{"accessControlGroupRuleType":{"code":%q},"protocolType":{"code":%q},
			"ipBlock":%q,"accessControlGroupSequence":%q,"portRange":%q,"accessControlGroupRuleDescription":%q}`,
			typ, proto, ip, seq, port, desc))
	}
	rules := []map[string]any{
		rule("INBND", "TCP", "10.10.101.0/24", "", "1-65535", "loadbalancer cidr"),
		rule("INBND", "ICMP", "", "400001", "", ""),
	}

	wantLines(t, render(func(w *bytes.Buffer) { renderACG(w, a, rules) }),
		"name         nks-acg",
		"acgNo        400001",
		"vpcNo        100001",
		"status       RUN",
		"default      N",
		"description  k8s",
		"inbound",
		"  TCP   10.10.101.0/24     1-65535     loadbalancer cidr",
		"  ICMP  acg:400001         -",
		"outbound",
		"  (없음)",
	)

	wantLines(t, render(func(w *bytes.Buffer) { renderACGList(w, []map[string]any{a}, "KR") }),
		"nks-acg acgNo=400001 vpcNo=100001 [RUN] k8s")
	wantLines(t, render(func(w *bytes.Buffer) { renderACGList(w, nil, "KR") }),
		"(region KR 에 ACG 없음)")
}

func TestParseACGRule(t *testing.T) {
	in, r, err := parseACGRule([]string{"in", "tcp", "10.0.0.0/16", "5432", "app", "clients"})
	if err != nil || !in || r != (api.ACGRule{Protocol: "TCP", IPBlock: "10.0.0.0/16", PortRange: "5432", Description: "app clients"}) {
		t.Errorf("tcp: %v %+v %v", in, r, err)
	}
	in, r, err = parseACGRule([]string{"out", "ICMP", "400002", "ping"})
	if err != nil || in || r != (api.ACGRule{Protocol: "ICMP", SourceACG: "400002", Description: "ping"}) {
		t.Errorf("icmp: %v %+v %v", in, r, err)
	}
}

// 서버 객체에는 비공인 IP 가 없다 — 붙여 둔 NIC 의 ip 를 찍는다. publicIp 는 없으면 키째 빠진다.
func TestRenderServerListAndNICs(t *testing.T) {
	s := obj(t, `{"serverInstanceNo":"100000001","serverName":"app-w","serverInstanceStatus":{"code":"RUN"},
		"zoneCode":"KR-1","serverSpecCode":"s2-g3a","vpcNo":"100001","subnetNo":"200001","isProtectServerTermination":true,
		"networkInterfaceList":[{"ip":"10.10.1.7"}]}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderServerList(w, []map[string]any{s}, "KR") }),
		"app-w [RUN] no=100000001 KR-1 s2-g3a ip=10.10.1.7 pub=- vpcNo=100001 subnetNo=200001 protect=Y")
	wantLines(t, render(func(w *bytes.Buffer) { renderServerList(w, nil, "KR") }),
		"(region KR 에 서버 없음)")

	n := obj(t, `{"networkInterfaceNo":"3000001","networkInterfaceName":"nic-3000001","subnetNo":"200001",
		"deviceName":"eth0","networkInterfaceStatus":{"code":"USED"},"instanceNo":"100000001","ip":"10.10.1.7",
		"accessControlGroupNoList":["400001","400002"]}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderNICs(w, []map[string]any{n}) }),
		"nic-3000001 no=3000001 eth0 10.10.1.7 [USED] subnetNo=200001 acg=400001,400002 instanceNo=100000001")
}

// 설명은 있을 때만 줄이 생긴다. 사용하지 않는 NIC 은 deviceName 이 빈 문자열이고 instanceNo 가 없다.
func TestRenderServerAndNIC(t *testing.T) {
	s := obj(t, `{"serverInstanceNo":"100000001","serverName":"app-w","serverInstanceStatusName":"running",
		"serverInstanceStatus":{"code":"RUN"},"serverInstanceOperation":{"code":"NULL"},"serverSpecCode":"s2-g3a",
		"cpuCount":2,"memorySize":8589934592,"serverImageProductCode":"SW.VSVR.OS.LNX64.UBNTU.SVR24.G003",
		"platformType":{"code":"UBS64","codeName":"Ubuntu Server 64 Bit"},"zoneCode":"KR-1","vpcNo":"100001",
		"subnetNo":"200001","loginKeyName":"deploy-key","isProtectServerTermination":false,
		"createDate":"2026-10-01T10:00:00+0900","uptime":"2026-10-01T10:02:00+0900","serverDescription":"",
		"networkInterfaceList":[{"deviceName":"eth0","ip":"10.10.1.7","networkInterfaceName":"nic-3000001",
			"networkInterfaceNo":"3000001","accessControlGroupNoList":["400001"]}]}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderServer(w, s) }),
		"name        app-w",
		"no          100000001",
		"status      running [RUN] op=NULL",
		"spec        s2-g3a vcpu=2 mem=8GB",
		"image       SW.VSVR.OS.LNX64.UBNTU.SVR24.G003 (Ubuntu Server 64 Bit)",
		"zone        KR-1 vpcNo=100001 subnetNo=200001",
		"publicIp    -",
		"loginKey    deploy-key",
		"protect     N",
		"created     2026-10-01T10:00:00+0900",
		"uptime      2026-10-01T10:02:00+0900",
		"nic         eth0 10.10.1.7 nic-3000001 no=3000001 acg=400001",
	)

	n := obj(t, `{"networkInterfaceNo":"700000","networkInterfaceName":"spare-nic","subnetNo":"200001",
		"deleteOnTermination":false,"isDefault":false,"deviceName":"","networkInterfaceStatus":{"code":"NOTUSED"},
		"ip":"10.0.20.6","macAddress":"F2:00:00:00:00:A3","accessControlGroupNoList":["400001"],
		"networkInterfaceDescription":"standby","secondaryIpList":["10.0.20.7","10.0.20.8"]}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderNIC(w, n) }),
		"name        spare-nic",
		"no          700000",
		"status      NOTUSED",
		"ip          10.0.20.6",
		"secondaryIp 10.0.20.7, 10.0.20.8",
		"mac         F2:00:00:00:00:A3",
		"subnetNo    200001",
		"device      -",
		"instanceNo  -",
		"default     N deleteOnTermination=N",
		"acg         400001",
		"description standby",
	)
}

func TestRenderLoginKeysZonesRegions(t *testing.T) {
	k := obj(t, `{"keyName":"deploy-key","createDate":"2026-01-12T11:42:28+0900","fingerprint":"aa:bb:cc"}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderLoginKeys(w, []map[string]any{k}, "KR") }),
		"deploy-key created=2026-01-12T11:42:28+0900 fingerprint=aa:bb:cc")
	wantLines(t, render(func(w *bytes.Buffer) { renderLoginKeys(w, nil, "KR") }),
		"(region KR 에 로그인 키 없음)")

	z := obj(t, `{"zoneName":"KR-1","zoneCode":"KR-1","regionCode":"KR","zoneDescription":"가산 zone"}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderZones(w, []map[string]any{z}, "KR") }),
		"KR-1 KR 가산 zone")
	wantLines(t, render(func(w *bytes.Buffer) { renderZones(w, nil, "USWN") }),
		"(region USWN 에 존 없음)")

	g := obj(t, `{"regionCode":"SGN","regionName":"Singapore(New)"}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderRegions(w, []map[string]any{g}) }),
		"SGN Singapore(New)")
}

// 상태 전이는 비동기라 응답의 상태명(booting 등)은 접수 시점 값이다.
func TestRenderServerPower(t *testing.T) {
	sv := obj(t, `{"serverInstanceNo":"11","serverName":"app-a","serverInstanceStatusName":"shutting down"}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderServerPower(w, "정지", []string{"11"}, []map[string]any{sv}) }),
		"정지 요청됨: 11",
		"  app-a no=11 shutting down",
		"상태 확인: ncp server get <name|serverInstanceNo>")
}

func TestRenderNKSList(t *testing.T) {
	c := obj(t, `{"uuid":"u1","name":"prod","status":"RUNNING","k8sVersion":"1.32.3",
		"nodeCount":3,"hypervisorCode":"KVM","zoneCode":"KR-1"}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderNKSList(w, []map[string]any{c}, "KR") }),
		"prod [RUNNING] k8s=1.32.3 nodes=3 KVM KR-1 uuid=u1")

	wantLines(t, render(func(w *bytes.Buffer) { renderNKSList(w, nil, "SGN") }),
		"(region SGN 에 클러스터 없음)")
}

// 스펙 코드는 하이퍼바이저에 따라 다른 필드로 온다 — KVM 은 serverSpecCode, XEN 은 productCode.
func TestRenderNKSNodePoolsSpecField(t *testing.T) {
	kvm := obj(t, `{"name":"pool-1","status":"RUN","k8sVersion":"1.32.3","nodeCount":3,
		"serverSpecCode":"s2-g3","storageSize":100,"zoneCode":"KR-1","instanceNo":1,
		"autoscale":{"enabled":true,"min":1,"max":5},
		"labels":[{"key":"role","value":"web"}],"taints":[{"key":"k","value":"v","effect":"NoSchedule"}]}`)
	xen := obj(t, `{"name":"pool-2","status":"RUN","productCode":"SVR.VSVR.STAND","storageSize":50,"instanceNo":2}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderNKSNodePools(w, []map[string]any{kvm, xen}) }),
		"pool-1 [RUN] k8s=1.32.3 nodes=3 spec=s2-g3 storage=100GB zone=KR-1 autoscale=1..5 instanceNo=1",
		"  label role=web",
		"  taint k=v:NoSchedule",
		"pool-2 [RUN] k8s= nodes=- spec=SVR.VSVR.STAND storage=50GB zone=- autoscale=off instanceNo=2",
	)

	wantLines(t, render(func(w *bytes.Buffer) { renderNKSNodePools(w, nil) }), "(노드풀 없음)")
}

func TestRenderNKSNodes(t *testing.T) {
	withPub := obj(t, `{"name":"n1","statusCode":"RUN","k8sStatus":"Ready","privateIp":"10.0.1.6",
		"publicIp":"1.2.3.4","nodePoolName":"pool-1","serverSpec":"s2-g3","id":11}`)
	noPub := obj(t, `{"name":"n2","statusCode":"RUN","k8sStatus":"Ready","privateIp":"10.0.1.7",
		"nodePoolName":"pool-1","serverSpec":"s2-g3","id":12}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderNKSNodes(w, []map[string]any{withPub, noPub}) }),
		"n1 [RUN/Ready] 10.0.1.6 pub=1.2.3.4 pool=pool-1 s2-g3 id=11",
		"n2 [RUN/Ready] 10.0.1.7 pool=pool-1 s2-g3 id=12",
	)

	wantLines(t, render(func(w *bytes.Buffer) { renderNKSNodes(w, nil) }), "(워커 노드 없음)")
}

func TestRenderNKSVersions(t *testing.T) {
	v := obj(t, `{"value":"1.32.3-nks.1","label":"1.32.3"}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderNKSVersions(w, []map[string]any{v}) }),
		"1.32.3-nks.1      1.32.3")
}

func TestRenderNKSAddons(t *testing.T) {
	ok := obj(t, `{"uuid":"a1","addonName":"nks-csi","version":"1.0.0","category":"storage","status":"running",
		"message":"","latestVersion":""}`)
	failed := obj(t, `{"uuid":"a2","addonName":"metrics","version":"0.7.0","category":"monitoring","status":"failed",
		"message":"helm\nerror","latestVersion":"0.8.0"}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderNKSAddons(w, []map[string]any{ok, failed}) }),
		"nks-csi [running] version=1.0.0 latest=- category=storage uuid=a1",
		"metrics [failed] version=0.7.0 latest=0.8.0 category=monitoring uuid=a2",
		`  message helm\nerror`,
	)

	wantLines(t, render(func(w *bytes.Buffer) { renderNKSAddons(w, nil) }), "(설치된 addon 없음)")
}

func TestRenderNKSAddon(t *testing.T) {
	a := obj(t, `{"uuid":"a1","addonName":"nks-csi","displayName":"NKS Block Storage CSI","version":"1.0.0",
		"configurationValues":"{}","category":"storage","status":"running","message":"","k8sVersion":"1.32.3-nks.1",
		"latestVersion":"","createdAt":"2025-06-05T10:15:30.000Z","updatedAt":"2025-06-05T10:20:12.000Z"}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderNKSAddon(w, a) }),
		"name         nks-csi",
		"displayName  NKS Block Storage CSI",
		"uuid         a1",
		"status       running",
		"version      1.0.0",
		"latest       -",
		"category     storage",
		"k8sVersion   1.32.3-nks.1",
		"values       {}",
		"created      2025-06-05T10:15:30.000Z",
		"updated      2025-06-05T10:20:12.000Z",
	)
}

// 실물은 문서 예시와 달리 groups·namespaces 가 null 로 온다.
func TestRenderNKSAccessEntries(t *testing.T) {
	admin := obj(t, `{"uuid":"e1","entry":"nrn:PUB:IAM::1:SubAccount/x","groups":null,"username":"",
		"policies":[{"scope":"cluster","type":"NKSClusterAdminPolicy","namespaces":null}]}`)
	scoped := obj(t, `{"uuid":"e2","entry":"nrn:PUB:IAM::1:Role/y","groups":["dev"],
		"policies":[{"scope":"namespace","type":"NKSEditPolicy","namespaces":["a","b"]}]}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderNKSAccessEntries(w, []map[string]any{admin, scoped}) }),
		"nrn:PUB:IAM::1:SubAccount/x uuid=e1 groups=-",
		"  policy NKSClusterAdminPolicy scope=cluster",
		"nrn:PUB:IAM::1:Role/y uuid=e2 groups=dev",
		"  policy NKSEditPolicy scope=namespace namespaces=a,b",
	)

	wantLines(t, render(func(w *bytes.Buffer) { renderNKSAccessEntries(w, nil) }), "(IAM 액세스 없음)")
}

func TestRenderNKSIPACL(t *testing.T) {
	acl := obj(t, `{"defaultAction":"deny","entries":[{"action":"allow","address":"10.0.0.0/8","comment":"office"},
		{"action":"allow","address":"1.2.3.4/32","comment":""}]}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderNKSIPACL(w, acl) }),
		"default deny",
		"  allow  10.0.0.0/8         office",
		"  allow  1.2.3.4/32",
	)

	wantLines(t, render(func(w *bytes.Buffer) { renderNKSIPACL(w, obj(t, `{"defaultAction":"allow","entries":[]}`)) }),
		"default allow",
		"  (항목 없음)",
	)
}

func TestRenderNKSOIDC(t *testing.T) {
	wantLines(t, render(func(w *bytes.Buffer) { renderNKSOIDC(w, obj(t, `{"status":false}`)) }), "OIDC 비활성")

	o := obj(t, `{"status":true,"clientId":"cid","issuerURL":"https://issuer.example.com","groupsClaim":"groups",
		"groupsPrefix":"","usernameClaim":"email","usernamePrefix":""}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderNKSOIDC(w, o) }),
		"issuerURL      https://issuer.example.com",
		"clientId       cid",
		"usernameClaim  email",
		"usernamePrefix -",
		"groupsClaim    groups",
		"groupsPrefix   -",
		"requiredClaim  -",
	)
}

func TestRenderNKSImagesAndSpecs(t *testing.T) {
	img := obj(t, `{"label":"ubuntu-22.04-nksw","value":"SW.VSVR.OS.LNX64.UBNTU.SVR22.WRKND.G003|123"}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderNKSImages(w, []map[string]any{img}) }),
		"ubuntu-22.04-nksw       SW.VSVR.OS.LNX64.UBNTU.SVR22.WRKND.G003|123")

	spec := obj(t, `{"label":"s2-g3(vCPU 2EA, Memory 8GB)","value":"s2-g3","detail":{"cpuCount":2}}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderNKSSpecs(w, []map[string]any{spec}) }),
		"s2-g3  s2-g3(vCPU 2EA, Memory 8GB)")

	// 틀린 softwareCode 는 에러가 아니라 빈 배열이라 원인을 같이 안내한다.
	wantLines(t, render(func(w *bytes.Buffer) { renderNKSSpecs(w, nil) }),
		"(스펙 없음 — softwareCode 는 'ncp nks images' 의 value 를 '|' 뒤까지 그대로 쓴다)")
}

func TestRenderPGList(t *testing.T) {
	i := obj(t, `{"cloudPostgresqlInstanceNo":"100","cloudPostgresqlServiceName":"prod-pg",
		"cloudPostgresqlInstanceStatusName":"running","isHa":true,"isMultiZone":false,
		"cloudPostgresqlServerInstanceList":[{},{}]}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderPGList(w, []map[string]any{i}, "KR") }),
		"prod-pg [running] ha=Y multiZone=N servers=2 instanceNo=100")
	wantLines(t, render(func(w *bytes.Buffer) { renderPGList(w, nil, "KR") }),
		"(region KR 에 PostgreSQL 인스턴스 없음)")
}

func TestRenderPGInstance(t *testing.T) {
	i := obj(t, `{"cloudPostgresqlInstanceNo":"100","cloudPostgresqlServiceName":"prod-pg",
		"cloudPostgresqlInstanceStatusName":"running","cloudPostgresqlInstanceOperation":{"code":"NULL"},
		"cloudPostgresqlImageProductCode":"SW.VPGSL","generationCode":"G3","engineVersion":"PostgreSQL 17.11",
		"cloudPostgresqlPort":5432,"isHa":true,"isMultiZone":true,"isBackup":true,
		"backupFileRetentionPeriod":1,"backupTime":"AUTO","createDate":"2026-10-23T23:03:28+0900",
		"accessControlGroupNoList":["400002"],"cloudPostgresqlConfigList":["max_connections=200"],
		"cloudPostgresqlServerInstanceList":[{"cloudPostgresqlServerInstanceNo":"101",
			"cloudPostgresqlServerName":"prod-pg-001","cloudPostgresqlServerRole":{"code":"M","codeName":"Primary"},
			"cloudPostgresqlServerInstanceStatusName":"running","cloudPostgresqlProductCode":"SVR.VPGSL",
			"zoneCode":"KR-1","privateDomain":"pg-x.vpc-cdb-kr.ntruss.com","isStorageEncryption":false,
			"dataStorageSize":21474836480,"usedDataStorageSize":17994369243,"cpuCount":2,"memorySize":4294967296}]}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderPGInstance(w, i) }),
		"name          prod-pg",
		"instanceNo    100",
		"status        running (op NULL)",
		"engine        PostgreSQL 17.11",
		"image         SW.VPGSL",
		"generation    G3",
		"port          5432",
		"ha            Y multiZone=Y",
		"backup        Y retention=1d time=AUTO",
		"acg           400002",
		"created       2026-10-23T23:03:28+0900",
		"config        max_connections=200",
		"server        Primary prod-pg-001 [running] zone=KR-1 pg-x.vpc-cdb-kr.ntruss.com",
		"                spec=SVR.VPGSL vcpu=2 mem=4GB storage=16.8GB/20GB encrypted=N serverNo=101",
	)
}

func TestRenderPGBackupsAndUsers(t *testing.T) {
	b := obj(t, `{"cloudPostgresqlInstanceNo":"100","cloudPostgresqlServiceName":"prod-pg","backupType":"AUTO",
		"backupRetention":1,"backupSize":1785766385,"lastBackupDate":"2026-10-24T00:05:31+0900","backupFileStorageCount":0}`)
	f := obj(t, `{"fileName":"100100","startTime":"2026-10-24T00:00:57+0900","endTime":"2026-10-24T00:05:31+0900",
		"backupSize":1781194252,"archivedWalFileSize":4572133}`)
	u := obj(t, `{"userName":"app","clientCidr":"10.10.0.0/16","isReplicationRole":true}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderPGBackups(w, []map[string]any{b}) }),
		"prod-pg AUTO retention=1d files=0 size=1.7GB last=2026-10-24T00:05:31+0900 instanceNo=100")
	wantLines(t, render(func(w *bytes.Buffer) { renderPGBackupFiles(w, []map[string]any{f}) }),
		"100100 2026-10-24T00:00:57+0900..2026-10-24T00:05:31+0900 size=1.7GB wal=4.4MB")
	wantLines(t, render(func(w *bytes.Buffer) { renderPGUsers(w, []map[string]any{u}) }),
		"app cidr=10.10.0.0/16 replication=Y")
}

// 버전은 문서의 Product 타입에 없는 engineVersionCode 로 온다 — 이미지 코드는 버전마다 같다.
func TestRenderPGVersions(t *testing.T) {
	p := obj(t, `{"productCode":"SW.VPGSL.G003","engineVersionCode":"17.11","generationCode":"G3",
		"productDescription":"Rocky 8 with PostgreSQL"}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderPGVersions(w, []map[string]any{p}) }),
		"17.11    G3 SW.VPGSL.G003  Rocky 8 with PostgreSQL")
}

func TestRenderPGLogsAndTargets(t *testing.T) {
	sv := obj(t, `{"cloudPostgresqlServerInstanceNo":"101","cloudPostgresqlServerName":"prod-pg-001",
		"cloudPostgresqlServerRole":{"code":"M","codeName":"Primary"}}`)
	l := obj(t, `{"fileName":"postgresql-2026-11-17_000000.log","fileSize":82217,"fileDate":"2026-11-17T16:11:22+0900"}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderPGLogs(w, sv, []map[string]any{l}) }),
		"# prod-pg-001 (Primary) serverNo=101",
		"postgresql-2026-11-17_000000.log size=80.3KB modified=2026-11-17T16:11:22+0900")

	v := obj(t, `{"vpcNo":"200","vpcName":"main","ipv4Cidr":"10.0.0.0/16","regionCode":"KR","createdDate":"2026-01-12T11:42:28+0900"}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderPGTargetVPCs(w, []map[string]any{v}, "KR") }),
		"main vpcNo=200 10.0.0.0/16 created=2026-01-12T11:42:28+0900")

	s := obj(t, `{"subnetNo":"300","subnetName":"db","vpcNo":"200","zoneCode":"KR-1","subnet":"10.0.2.0/24","isPublic":false}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderPGTargetSubnets(w, []map[string]any{s}) }),
		"db subnetNo=300 KR-1 10.0.2.0/24 public=N")

	b := obj(t, `{"bucketName":"db-backup"}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderPGBuckets(w, []map[string]any{b}) }), "db-backup")
}

func TestRenderPGMutations(t *testing.T) {
	on := true
	wantLines(t, render(func(w *bytes.Buffer) {
		renderPGUserResult(w, pgUserResult{InstanceNo: "100", Action: "change", UserNameList: []string{"app_rw"},
			IsReplicationRole: &on, PasswordSet: true})
	}),
		"사용자 변경 요청됨: app_rw replication=Y password=(stdin) — instanceNo=100",
		"확인: ncp pg users 100")
	wantLines(t, render(func(w *bytes.Buffer) {
		renderPGNamesResult(w, "DB 추가 요청됨", "100", []string{"orders", "audit"}, "pg databases")
	}),
		"DB 추가 요청됨: orders, audit — instanceNo=100",
		"확인: ncp pg databases 100")
	wantLines(t, render(func(w *bytes.Buffer) {
		renderPGReboot(w, pgRebootResult{InstanceNo: "100", ServerInstanceNo: "101", ServerName: "prod-pg-001"}, "Primary")
	}),
		"재시작 요청됨: prod-pg-001 (Primary) serverNo=101 — instanceNo=100",
		"상태 확인: ncp pg get 100")
}

// Unix ms → ISO. toISOString 은 소수 세 자리를 항상 찍는다.
func TestTSISO(t *testing.T) {
	m := obj(t, `{"registerDate":1753065580243,"zero":0,"str":"1753065580243","nul":null}`)
	if got := tsISO(m, "registerDate"); got != "2025-07-21T02:39:40.243Z" {
		t.Errorf("registerDate = %q", got)
	}
	if got := tsISO(m, "str"); got != "2025-07-21T02:39:40.243Z" {
		t.Errorf("str = %q", got)
	}
	for _, path := range []string{"zero", "nul", "missing"} {
		if got := tsISO(m, path); got != "-" {
			t.Errorf("%s = %q, want -", path, got)
		}
	}
}

func TestRenderSecretList(t *testing.T) {
	s := obj(t, `{"secretName":"db-cred","secretStatus":"ENABLE","secretType":"BASIC",
		"region":"KR","registerDate":1753065580243,"secretId":"abc"}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderSecretList(w, []map[string]any{s}) }),
		"db-cred [ENABLE] BASIC region=KR created=2025-07-21T02:39:40.243Z secretId=abc")

	wantLines(t, render(func(w *bytes.Buffer) { renderSecretList(w, nil) }), "(시크릿 없음)")
}

func TestRenderSecret(t *testing.T) {
	d := obj(t, `{"secretName":"db-cred","secretId":"abc","secretStatus":"REVOKE","secretType":"BASIC",
		"region":"KR","memo":"","registerDate":1753065580243,"updateDate":1753167096831,
		"expectedDestroyDate":1753267096831,"autoRotationYN":"Y","autoRotationPeriod":30,
		"nextRotationDate":1753367096831,"rotationPhase":null,
		"trigger":{"id":"t1","name":"rotate-fn"},
		"protectionKey":{"type":"DEFAULT","kmsBoundaryType":"ISOLATED"}}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderSecret(w, d) }),
		"name          db-cred",
		"secretId      abc",
		"status        REVOKE",
		"type          BASIC",
		"region        KR",
		"memo          -",
		"created       2025-07-21T02:39:40.243Z",
		"updated       2025-07-22T06:51:36.831Z",
		"destroy at    2025-07-23T10:38:16.831Z",
		"autoRotation  Y (30일)",
		"next rotation 2025-07-24T14:24:56.831Z",
		"rotationPhase -",
		"trigger       rotate-fn (t1)",
		// kmsKeyName 은 USER_MANAGED_KEY 일 때만 온다 — DEFAULT 에서 빈 칸을 남기지 않는다
		"protectionKey DEFAULT boundary=ISOLATED",
	)
}

// 삭제 예정이 아니면 destroy at 줄이 없고, 자동 교체가 꺼지면 next rotation 도 없다.
func TestRenderSecretOmitsConditionalRows(t *testing.T) {
	d := obj(t, `{"secretName":"db-cred","autoRotationYN":"N"}`)
	got := strings.Join(render(func(w *bytes.Buffer) { renderSecret(w, d) }), "\n")
	for _, absent := range []string{"destroy at", "next rotation", "trigger", "protectionKey"} {
		if strings.Contains(got, absent) {
			t.Errorf("%q 줄이 있다:\n%s", absent, got)
		}
	}
	if !strings.Contains(got, "autoRotation  N") {
		t.Errorf("autoRotation 줄:\n%s", got)
	}
}

func TestRenderSecretLogs(t *testing.T) {
	l := obj(t, `{"timestamp":"2026-10-06T05:05:06.298Z","type":"Secret_Manager_Log",
		"data":{"secret":{"id":"abc","name":"db-cred"},
		"requestor":{"requestType":"API","ip":"192.0.2.10"},"api":{"result":"SUCCESS","action":"Get Secret Value"}},
		"message":"{\"jobToken\":\"x\"}"}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderSecretLogs(w, []map[string]any{l}) }),
		"2026-10-06T05:05:06.298Z Get Secret Value SUCCESS by API 192.0.2.10")
	wantLines(t, render(func(w *bytes.Buffer) { renderSecretLogs(w, nil) }), "(로그 없음)")
}

func TestRenderSecretTriggers(t *testing.T) {
	tr := obj(t, `{"id":"t1","name":"rotator","platform":"VPC","region":"KR",
		"linkedSecretList":["a","b"],"actionList":[{"name":"rotate-db"},{"name":"notify"}]}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderSecretTriggers(w, []map[string]any{tr}) }),
		"rotator id=t1 VPC/KR linked=2 actions=rotate-db,notify")
	wantLines(t, render(func(w *bytes.Buffer) { renderSecretTriggers(w, nil) }),
		"(트리거 없음 — 자동 교체에는 Cloud Functions 트리거가 필요하다)")
}

// 기본 키는 상태·타입·태그를 빈 문자열로 준다(실호출 확인) — 빈 칸 대신 '-' 로 자리를 지킨다.
func TestRenderSecretKeys(t *testing.T) {
	def := obj(t, `{"keyId":0,"keyTag":"","keyName":"Secret Manager Default Key","keyStatus":"","keyType":"","kmsBoundaryType":"ISOLATED"}`)
	user := obj(t, `{"keyId":12345,"keyTag":"kr-tag","keyName":"app-key","keyStatus":"ENABLE","keyType":"AES256","kmsBoundaryType":"ISOLATED"}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderSecretKeys(w, []map[string]any{def, user}) }),
		"Secret Manager Default Key [-] - boundary=ISOLATED keyId=0 tag=-",
		"app-key [ENABLE] AES256 boundary=ISOLATED keyId=12345 tag=kr-tag",
	)
}

func TestRenderSecretRotationOn(t *testing.T) {
	res := secretRotationResult{SecretID: "abc", AutoRotationYN: "Y", AutoRotationPeriod: "30",
		NextRotationDate: "2026-11-05T00:00:00.000Z", TriggerID: "t1", TriggerName: "rotator"}
	wantLines(t, render(func(w *bytes.Buffer) { renderSecretRotationOn(w, "db-cred", res) }),
		"db-cred 자동 교체 설정됨 — 30일 주기, 다음 교체 2026-11-05T00:00:00.000Z",
		"trigger rotator (t1)",
	)
}

func TestRenderEdgeCerts(t *testing.T) {
	c := obj(t, `{"slotId":69,"commonName":"cdn.example.com","serviceRegion":"KR_JP","tlsVersion":"1.2,1.3",
		"cipherProfile":"GE-DEFAULT-v1","certificateName":"cdn-cert","expirationDate":"2027-01-31T23:59:59Z",
		"provisionStatus":"RUNNING","provisionDate":"2026-01-01T00:00:00Z"}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderEdgeCerts(w, []map[string]any{c}) }),
		"cdn-cert [RUNNING] cdn.example.com region=KR_JP tls=1.2,1.3 exp=2027-01-31T23:59:59Z slotId=69")
	wantLines(t, render(func(w *bytes.Buffer) { renderEdgeCerts(w, nil) }), "(인증서 없음)")
}

func TestRenderEdgeCert(t *testing.T) {
	d := obj(t, `{"slotId":69,"certificates":[{"itemId":130,"serviceRegion":"KR_JP","cmCertificateName":"cdn-cert",
		"commonName":"cdn.example.com","sanDomains":["static.example.com"],"serialNumber":"98:72:ff",
		"expirationDate":"2027-01-31T23:59:59Z"}],
		"linkedEdges":{"content":[{"profileName":"prof","edgeName":"cdn","serviceDomain":"cdn.example.com",
		"edgeStatus":"RUNNING"}],"pageable":{"totalCount":1}}}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderEdgeCert(w, d) }),
		"slotId       69",
		"certificate  cdn-cert cdn.example.com region=KR_JP exp=2027-01-31T23:59:59Z",
		"  san        static.example.com",
		"  serial     98:72:ff",
		"edge         cdn [RUNNING] cdn.example.com profile=prof",
	)

	d = obj(t, `{"slotId":69,"certificates":[],"linkedEdges":{"content":[]}}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderEdgeCert(w, d) }), "slotId       69", "edges        없음")
}

func TestRenderEdgeList(t *testing.T) {
	e := obj(t, `{"edgeName":"cdn","statusType":"RUNNING","serviceRegionType":"KOREA","id":1001,
		"profileName":"prof","domainName":"cdn.example.com",
		"originalCopyDomain":"bucket.kr.object.ncloudstorage.com"}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderEdgeList(w, []map[string]any{e}, "") }),
		"cdn [RUNNING] KOREA id=1001 profile=prof",
		"  cdn.example.com ← bucket.kr.object.ncloudstorage.com",
	)

	wantLines(t, render(func(w *bytes.Buffer) { renderEdgeList(w, nil, "") }), "(엣지 없음)")
	wantLines(t, render(func(w *bytes.Buffer) { renderEdgeList(w, nil, "prof") }), "(profile prof 에 엣지 없음)")
}

// 조회 응답이 tokenKey 를 평문으로 준다. 출력 경로 어디로든 새면 셸 히스토리와 로그에 남는다.
func TestRenderEdgeHidesTokenKey(t *testing.T) {
	const dummy = "aabbccddeeff00112233445566778899"
	d := obj(t, `{"edgeName":"cdn","profileId":501,
		"originalCopyConfig":{"originalCopyLocation":{"type":"OBJECT_STORAGE","region":"KR","bucketName":"b"}},
		"cachingConfig":{"cacheKeyIgnoreQueryString":{"type":"ALL_IGNORED"},
		"edgeAuth":{"enabled":true,"type":"SIGNED_URL","tokenName":"token","tokenKey":"`+dummy+`"}}}`)

	got := strings.Join(render(func(w *bytes.Buffer) { renderEdge(w, d) }), "\n")
	if strings.Contains(got, dummy) {
		t.Fatalf("tokenKey 가 노출됐다:\n%s", got)
	}
	// 켜짐 여부와 토큰 이름은 보여야 한다 — 노출을 막느라 쓸모까지 없애지 않는다
	for _, want := range []string{"edgeAuth        SIGNED_URL token=token", "origin          OBJECT_STORAGE b (KR)"} {
		if !strings.Contains(got, want) {
			t.Errorf("빠진 줄 %q:\n%s", want, got)
		}
	}
}

func TestRenderEdgeDisabledAuthAndNoAccessControl(t *testing.T) {
	d := obj(t, `{"edgeName":"cdn","cachingConfig":{"edgeAuth":{"enabled":false}}}`)
	got := strings.Join(render(func(w *bytes.Buffer) { renderEdge(w, d) }), "\n")
	for _, want := range []string{"edgeAuth        disabled", "accessControl   없음", "logging         꺼짐"} {
		if !strings.Contains(got, want) {
			t.Errorf("빠진 줄 %q:\n%s", want, got)
		}
	}
}

func TestRenderPurgeStatusTargetFields(t *testing.T) {
	dir := obj(t, `{"status":"SUCCESS","purgeType":"DIRECTORY","serviceDomain":"d",
		"requestDateTime":"2026-08-12T00:00:00","targetDirectory":"/img/","purgeRequestSource":"API"}`)
	files := obj(t, `{"status":"RUNNING","purgeType":"PATTERN","serviceDomain":"d",
		"requestDateTime":"2026-08-12T00:00:00","targetFileList":["/a.png","/b.png"],"purgeRequestSource":"API"}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderPurgeStatus(w, dir) }),
		"status      SUCCESS", "type        DIRECTORY", "domain      d",
		"requested   2026-08-12T00:00:00", "target      /img/", "source      API")

	got := strings.Join(render(func(w *bytes.Buffer) { renderPurgeStatus(w, files) }), "\n")
	if !strings.Contains(got, "target      /a.png, /b.png") {
		t.Errorf("targetFileList:\n%s", got)
	}
}

func TestRenderAccountList(t *testing.T) {
	a := obj(t, `{"loginId":"deploy-bot","active":true,"name":"배포봇","canAPIGatewayAccess":true,
		"canConsoleAccess":false,"createTime":"2026-08-21T00:00:00Z","subAccountId":"id1"}`)
	both := obj(t, `{"loginId":"admin","active":false,"name":"관리자","canAPIGatewayAccess":true,
		"canConsoleAccess":true,"createTime":"2026-08-21T00:00:00Z","subAccountId":"id2"}`)
	none := obj(t, `{"loginId":"nobody","active":true,"name":"x","createTime":"t","subAccountId":"id3"}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderAccountList(w, []map[string]any{a, both, none}) }),
		"deploy-bot [active] 배포봇 access=api created=2026-08-21T00:00:00Z id=id1",
		"admin [inactive] 관리자 access=console+api created=2026-08-21T00:00:00Z id=id2",
		"nobody [active] x access=- created=t id=id3",
	)

	wantLines(t, render(func(w *bytes.Buffer) { renderAccountList(w, nil) }), "(서브 계정 없음)")
}

func TestRenderKeysAndGroupsAndPolicies(t *testing.T) {
	k := obj(t, `{"accessKey":"ncp_iam_X","active":true,"createTime":"2026-08-21T00:00:00Z"}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderKeys(w, []map[string]any{k}) }),
		"ncp_iam_X [active] created=2026-08-21T00:00:00Z")
	wantLines(t, render(func(w *bytes.Buffer) { renderKeys(w, nil) }), "(Access Key 없음)")

	g := obj(t, `{"groupName":"devs","groupId":"g1"}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderGroups(w, []map[string]any{g}) }), "devs id=g1")
	wantLines(t, render(func(w *bytes.Buffer) { renderGroups(w, nil) }), "(그룹 없음)")

	p := obj(t, `{"policyName":"NCP_VPC_VIEWER","policyType":"SYSTEM_MANAGED","policyId":"p1","policyDesc":"읽기"}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderPolicies(w, []map[string]any{p}, "") }),
		"NCP_VPC_VIEWER [SYSTEM_MANAGED] id=p1", "  읽기")
	wantLines(t, render(func(w *bytes.Buffer) { renderPolicies(w, nil, "") }), "(정책 없음)")
	wantLines(t, render(func(w *bytes.Buffer) { renderPolicies(w, nil, "vpc") }), "(정책 'vpc' 검색 결과 없음)")
}

func TestRenderRoles(t *testing.T) {
	r := obj(t, `{"roleName":"svc-role","roleType":"Service","active":true,
		"createTime":"2026-08-21T00:00:00Z","lastUseTime":null,"roleNo":"r1"}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderRoles(w, []map[string]any{r}, "") }),
		"svc-role [Service] active created=2026-08-21T00:00:00Z lastUse=- id=r1")
	wantLines(t, render(func(w *bytes.Buffer) { renderRoles(w, nil, "") }), "(역할 없음)")
	wantLines(t, render(func(w *bytes.Buffer) { renderRoles(w, nil, "deploy") }), "(역할 'deploy' 검색 결과 없음)")
}

func TestRenderGroup(t *testing.T) {
	d := obj(t, `{"groupId":"g1","groupName":"devs","nrn":"nrn:PUB:IAM::1234567:Group/g1",
		"subAccounts":[{"loginId":"deploy-bot","name":"배포봇","subAccountId":"id1","emailVerified":false}],
		"policies":[{"policyId":"p1","policyName":"NCP_VPC_VIEWER","policyType":"SYSTEM_MANAGED","policyDesc":"읽기"}]}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderGroup(w, d) }),
		"groupName   devs",
		"groupId     g1",
		"nrn         nrn:PUB:IAM::1234567:Group/g1",
		"member      deploy-bot 배포봇 id=id1",
		"policy      NCP_VPC_VIEWER [SYSTEM_MANAGED] id=p1",
	)
}

// 제한이 꺼져 있으면 consolePermitIps 키 자체가 오지 않는다 (실호출 확인).
func TestRenderAccessRules(t *testing.T) {
	wantLines(t, render(func(w *bytes.Buffer) {
		renderConsoleAccess(w, obj(t, `{"subAccountId":"id1","useConsolePermitIp":false}`))
	}), "console ip  제한 없음")
	wantLines(t, render(func(w *bytes.Buffer) {
		renderConsoleAccess(w, obj(t, `{"subAccountId":"id1","useConsolePermitIp":true,"consolePermitIps":["10.0.0.0/8","192.0.2.1"]}`))
	}), "console ip  10.0.0.0/8, 192.0.2.1")

	wantLines(t, render(func(w *bytes.Buffer) {
		renderAPIAccess(w, obj(t, `{"useApiAllowSource":false,"apiAllowSources":[]}`))
	}), "api source  제한 없음")
	wantLines(t, render(func(w *bytes.Buffer) {
		renderAPIAccess(w, obj(t, `{"useApiAllowSource":true,"apiAllowSources":[
			{"type":"IP","source":"192.0.2.0/24"},{"type":"VPC","source":"vpc-a"}]}`))
	}), "api source  IP 192.0.2.0/24", "api source  VPC vpc-a")
}

// API 전용 계정은 lastLogin·lastGitLogin 키가 없고, 키를 안 쓴 계정은 lastAccessKeyUsed 가 없다 (실호출 확인).
func TestRenderLastAccess(t *testing.T) {
	wantLines(t, render(func(w *bytes.Buffer) {
		renderLastAccess(w, obj(t, `{"subAccountId":"id1","unusedDays":0,
			"lastAccessKeyUsed":[{"accessKey":"ncp_iam_X","lastUsed":"2026-11-01T00:00:00Z"}]}`))
	}),
		"last login  -",
		"last git    -",
		"unused days 0",
		"access key  ncp_iam_X used=2026-11-01T00:00:00Z",
	)
	wantLines(t, render(func(w *bytes.Buffer) {
		renderLastAccess(w, obj(t, `{"subAccountId":"id1","lastLogin":"2026-09-01T00:00:00Z","unusedDays":61}`))
	}),
		"last login  2026-09-01T00:00:00Z",
		"last git    -",
		"unused days 61",
		"access key  -",
	)
}

func TestRenderPolicy(t *testing.T) {
	d := obj(t, `{"policyName":"sample-bucket-rw","policyId":"p1","policyType":"USER_CREATED","policyDesc":"",
		"nrn":"nrn:PUB:IAM::1234567:Policy/p1","permissions":[
		{"effect":"Allow","condition":{},"targets":[
			{"product":"NcloudStorage","actions":["View*","Change*"],"resourceNrns":["nrn:a","nrn:b"]}]},
		{"effect":"Deny","condition":{"StringEquals":{"ncp:principalName":["abc"]}},"targets":[
			{"product":"VPCServer","actions":["*"],"resourceNrns":["*"]}]}]}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderPolicy(w, d) }),
		"policyName  sample-bucket-rw",
		"policyId    p1",
		"type        USER_CREATED",
		"desc        -",
		"nrn         nrn:PUB:IAM::1234567:Policy/p1",
		"permission  Allow NcloudStorage View*,Change* on nrn:a,nrn:b",
		"permission  Deny VPCServer * on *",
		`  condition {"StringEquals":{"ncp:principalName":["abc"]}}`,
	)
}

func TestRenderPolicyValidation(t *testing.T) {
	bad := obj(t, `{"success":false,"details":[
		{"type":"ERROR","code":"iam.policy.invalidAction","location":"permissions[0].targets[0].actions[0]","message":"유효한 액션이 아닙니다."},
		{"type":"WARNING","code":"iam.policy.missingRelatedAction","location":"","message":"연관액션이 누락되었습니다."}]}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderPolicyValidation(w, bad) }),
		"invalid",
		"  ERROR iam.policy.invalidAction at permissions[0].targets[0].actions[0]: 유효한 액션이 아닙니다.",
		"  WARNING iam.policy.missingRelatedAction: 연관액션이 누락되었습니다.",
	)
	wantLines(t, render(func(w *bytes.Buffer) { renderPolicyValidation(w, obj(t, `{"success":true}`)) }), "valid")
}

// ── edge sign ────────────────────────────────────────────────────────────────

func edgeWithAuth(t *testing.T, auth string) map[string]any {
	return obj(t, `{"edgeName":"cdn","distributionConfig":{"serviceDomain":{"domainName":"cdn.example.com"}},
		"cachingConfig":{"edgeAuth":`+auth+`}}`)
}

var signNow = time.Unix(1700000000, 0)

func TestPlanEdgeSignUsesEdgeTokenName(t *testing.T) {
	d := edgeWithAuth(t, `{"enabled":true,"type":"SIGNED_URL","tokenName":"mytoken"}`)

	res, warnings, err := planEdgeSign(d, "b2b1", "/img/*", 60, signNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Errorf("경고가 없어야 한다: %v", warnings)
	}
	if res.TokenName != "mytoken" {
		t.Errorf("tokenName = %q", res.TokenName)
	}
	// st 를 넣으면 엣지 시계가 느릴 때 "너무 이르다" 로 거부된다
	if strings.Contains(res.Token, "st=") {
		t.Errorf("st 가 들어갔다: %s", res.Token)
	}
	if !strings.HasPrefix(res.Token, "exp=1700000060~acl=/img/*~hmac=") {
		t.Errorf("token = %q", res.Token)
	}
	// 와일드카드 ACL 로는 요청 가능한 URL 이 만들어지지 않는다 — 페이로드에서 생략한다
	if res.URL != "" {
		t.Errorf("url = %q", res.URL)
	}

	// 사람 출력은 자리표시를 끼워 형태를 보여준다
	got := strings.Join(render(func(w *bytes.Buffer) { renderEdgeSign(w, res) }), "\n")
	if !strings.Contains(got, "https://cdn.example.com/img/<file>?mytoken=") {
		t.Errorf("URL 예시:\n%s", got)
	}
	if !strings.Contains(got, "mytoken   exp=") {
		t.Errorf("토큰 줄 정렬:\n%s", got)
	}
}

func TestPlanEdgeSignWarnsWhenAuthDisabled(t *testing.T) {
	d := edgeWithAuth(t, `{"enabled":false}`)

	// 토큰은 만들어 준다 — edgeAuth 를 켜기 전에 발급 코드를 준비하는 것이 정상 순서다
	res, warnings, err := planEdgeSign(d, "b2b1", "/img/*", 60, signNow)
	if err != nil {
		t.Fatal(err)
	}
	if res.Token == "" {
		t.Error("토큰이 발급돼야 한다")
	}
	joined := strings.Join(warnings, "\n")
	for _, want := range []string{"edgeAuth 가 꺼져 있다", "tokenName 이 없어 'token' 을 가정했다"} {
		if !strings.Contains(joined, want) {
			t.Errorf("빠진 경고 %q: %v", want, warnings)
		}
	}
}

func TestPlanEdgeSignWarnsOnWrongAuthType(t *testing.T) {
	d := edgeWithAuth(t, `{"enabled":true,"type":"IP_ACL","tokenName":"t"}`)

	_, warnings, err := planEdgeSign(d, "b2b1", "/a/x.png", 60, signNow)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(warnings, "\n"), "인증 유형은 IP_ACL 다") {
		t.Errorf("warnings = %v", warnings)
	}
}

// hex 디코딩은 대소문자 무관이라 'B2B1' 과 'b2b1' 은 같은 키 바이트다 — 오거부하면 안 된다.
func TestPlanEdgeSignAcceptsHexCaseDifference(t *testing.T) {
	d := edgeWithAuth(t, `{"enabled":true,"type":"SIGNED_URL","tokenName":"t","tokenKey":"b2b1"}`)

	if _, _, err := planEdgeSign(d, "B2B1", "/a/*", 60, signNow); err != nil {
		t.Fatal(err)
	}
}

// 키가 다르면 만들어봐야 403 이고, 알고리즘 오류와 증상이 같아 원인을 못 가린다.
func TestPlanEdgeSignRejectsMismatchedKey(t *testing.T) {
	d := edgeWithAuth(t, `{"enabled":true,"type":"SIGNED_URL","tokenName":"t","tokenKey":"deadbeef"}`)

	_, _, err := planEdgeSign(d, "b2b1", "/a/*", 60, signNow)
	if err == nil || !strings.Contains(err.Error(), "Token Key 와 다르다") {
		t.Fatalf("err = %v", err)
	}
}

// tokenKey 가 어느 출력 경로로도 새지 않아야 한다.
func TestPlanEdgeSignNeverLeaksTokenKey(t *testing.T) {
	const dummy = "aabbccddeeff00112233445566778899"
	d := edgeWithAuth(t, `{"enabled":true,"type":"SIGNED_URL","tokenName":"token","tokenKey":"`+dummy+`"}`)

	res, warnings, err := planEdgeSign(d, dummy, "/a/*", 60, signNow)
	if err != nil {
		t.Fatal(err)
	}
	human := strings.Join(render(func(w *bytes.Buffer) { renderEdgeSign(w, res) }), "\n")
	payload, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"사람 출력": human,
		"경고":    strings.Join(warnings, "\n"),
		"페이로드":  string(payload),
	} {
		if strings.Contains(text, dummy) {
			t.Errorf("%s 에 tokenKey 가 있다:\n%s", name, text)
		}
	}
}

// 값은 보통 `{"password":"..."}` 처럼 JSON 문자열로 이중 인코딩돼 온다.
func TestPickJSONKey(t *testing.T) {
	v, err := pickJSONKey(`{"password":"new"}`, "password")
	if err != nil || v != "new" {
		t.Fatalf("got %#v, %v", v, err)
	}

	// 중첩 객체는 '[object Object]' 가 아니라 파이프로 쓸 수 있는 JSON 이어야 한다
	v, err = pickJSONKey(`{"db":{"host":"h","port":5432}}`, "db")
	if err != nil {
		t.Fatal(err)
	}
	if got := compactJSON(v); got != `{"host":"h","port":5432}` {
		t.Errorf("compactJSON = %q", got)
	}

	// 없는 키를 조용히 빈 값으로 넘기지 않는다
	if _, err := pickJSONKey(`{"password":"new"}`, "username"); err == nil ||
		!strings.Contains(err.Error(), "키 'username' 가 값에 없다") {
		t.Errorf("err = %v", err)
	}
	// 값이 JSON 이 아니면 다른 안내를 준다
	if _, err := pickJSONKey("plain", "k"); err == nil ||
		!strings.Contains(err.Error(), "값이 JSON 이 아니라 키 'k' 를 뽑을 수 없다") {
		t.Errorf("err = %v", err)
	}
	// 배열·스칼라는 JSON 이지만 키가 없다
	if _, err := pickJSONKey(`["a"]`, "k"); err == nil ||
		!strings.Contains(err.Error(), "키 'k' 가 값에 없다") {
		t.Errorf("err = %v", err)
	}
}

// compactJSON 은 HTML escape 없이 직렬화한다.
func TestCompactJSONDoesNotEscapeHTML(t *testing.T) {
	if got := compactJSON(map[string]string{"v": "a&b<c>"}); got != `{"v":"a&b<c>"}` {
		t.Errorf("got %q", got)
	}
}

// kubeconfig 경고 조건 — users 섹션은 줄 시작에서만 인정한다.
func TestUsersSectionDetection(t *testing.T) {
	if usersSection.MatchString("apiVersion: v1\nclusters: []\ncontexts: []\n") {
		t.Error("users 없는 뼈대를 있다고 읽었다")
	}
	if !usersSection.MatchString("apiVersion: v1\nusers:\n- name: x\n") {
		t.Error("users 섹션을 못 찾았다")
	}
	// 들여쓴 users 는 최상위 섹션이 아니다
	if usersSection.MatchString("apiVersion: v1\n  users:\n") {
		t.Error("들여쓴 users 를 최상위로 읽었다")
	}
}

// 상태 기계가 비대칭이라(cancel-deletion 은 ENABLE 이 아니라 DISABLE 로 복구된다) 다음 명령
// 안내가 없으면 사용자가 막힌다.
func TestRenderSecretTransition(t *testing.T) {
	d := obj(t, `{"secretId":"abc","secretStatus":"REVOKE","updateDate":1753167096831}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderSecretTransition(w, "db-cred", d, secretRmHint) }),
		"db-cred → REVOKE (2025-07-22T06:51:36.831Z)",
		"복구: ncp secret rm-cancel db-cred  ('get' 의 destroy at 까지)",
	)

	d = obj(t, `{"secretId":"abc","secretStatus":"DISABLE","updateDate":1753167096831}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderSecretTransition(w, "db-cred", d, secretRmCancelHint) }),
		"db-cred → DISABLE (2025-07-22T06:51:36.831Z)",
		"이용 재개: ncp secret enable db-cred",
	)

	// enable / disable 은 안내가 없다
	wantLines(t, render(func(w *bytes.Buffer) { renderSecretTransition(w, "db-cred", d, nil) }),
		"db-cred → DISABLE (2025-07-22T06:51:36.831Z)")
}

// URL 단위 퍼지는 즉시 반영되므로 소요 시간 경고를 붙이지 않는다.
func TestRenderPurgeWarnsOnlyForNonURL(t *testing.T) {
	wantLines(t, render(func(w *bytes.Buffer) {
		renderPurge(w, edgePurgeResult{EdgeID: 1001, PurgeType: "PATTERN", PurgeRequestID: []any{"90001"}})
	}),
		"PATTERN 퍼지 요청됨 — purgeRequestId=90001",
		"URL 단위가 아니면 글로벌 리전에서 40분까지 걸릴 수 있다",
		"진행 확인: ncp edge purge-status <purgeRequestId>",
	)

	wantLines(t, render(func(w *bytes.Buffer) {
		renderPurge(w, edgePurgeResult{EdgeID: 1001, PurgeType: "URL", PurgeRequestID: []any{"90002"}})
	}),
		"URL 퍼지 요청됨 — purgeRequestId=90002",
		"진행 확인: ncp edge purge-status <purgeRequestId>",
	)
}

// 이름 ref 가 몇 개든 엣지 목록 조회는 한 번이면 된다. ref 마다 다시 훑으면 요청이 배로 늘어난다.
func TestEdgeIDsForListsOnce(t *testing.T) {
	edges := []map[string]any{
		obj(t, `{"id":1001,"edgeName":"cdn","statusType":"RUNNING","profileName":"prof"}`),
		obj(t, `{"id":1002,"edgeName":"cdn2","statusType":"RUNNING","profileName":"prof"}`),
	}
	calls := 0
	list := func() ([]map[string]any, error) {
		calls++
		return edges, nil
	}

	ids, err := edgeIDsFor([]string{"cdn", "cdn2"}, list)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Errorf("목록 조회 %d회, 기대 1회", calls)
	}
	if len(ids) != 2 || ids[0] != 1001 || ids[1] != 1002 {
		t.Errorf("ids = %v", ids)
	}

	// 전부 숫자 ref 면 목록을 아예 조회하지 않는다
	calls = 0
	ids, err = edgeIDsFor([]string{"1001", "1002"}, list)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Errorf("숫자 ref 에도 목록을 조회했다 (%d회)", calls)
	}
	if len(ids) != 2 {
		t.Errorf("ids = %v", ids)
	}

	// 없는 이름은 목록 조회 후 실패한다
	if _, err := edgeIDsFor([]string{"nope"}, list); err == nil ||
		!strings.Contains(err.Error(), "edge 'nope' 없음") {
		t.Errorf("err = %v", err)
	}
}

// stdout 은 `> kubeconfig.yaml` 리다이렉트용 원문 전용이라, users 누락 안내는 stderr 로 나가야 한다.
func TestKubeconfigWarning(t *testing.T) {
	skeleton := "apiVersion: v1\nclusters:\n- cluster: {}\ncontexts: []\n"
	if w := kubeconfigWarning(skeleton); !strings.Contains(w, "users 섹션 없음") {
		t.Errorf("경고가 없다: %q", w)
	}
	if w := kubeconfigWarning(skeleton + "users:\n- name: x\n"); w != "" {
		t.Errorf("경고가 붙었다: %q", w)
	}
}

// 변이 페이로드는 구조체다 — 응답에 섞여 온 비밀이 정의되지 않은 필드로 새어나갈 수 없다.
func TestMutationPayloadsCarryOnlyIdentityFields(t *testing.T) {
	for _, tc := range []struct {
		name string
		v    any
		want string
	}{
		{"subaccount create", accountCreateResult{LoginID: "deploy-bot", SubAccountID: "id1"},
			`{"loginId":"deploy-bot","subAccountId":"id1"}`},
		{"secret set", secretSetResult{SecretID: "abc", Stage: "ACTIVE", Updated: true},
			`{"secretId":"abc","stage":"ACTIVE","updated":true}`},
		{"secret create", secretCreateResult{SecretID: "abc", SecretName: "newsec", SecretStatus: "ENABLE"},
			`{"secretId":"abc","secretName":"newsec","secretStatus":"ENABLE"}`},
		{"role create", roleCreateResult{RoleName: "svc", RoleType: "Service", RoleNo: "r1"},
			`{"roleName":"svc","roleType":"Service","roleNo":"r1"}`},
		{"policy op", policyOpResult{ID: "id1", PolicyIDList: []string{"p1"}},
			`{"id":"id1","policyIdList":["p1"]}`},
		{"group-create", groupCreateResult{GroupName: "devs", GroupID: "g1"},
			`{"groupName":"devs","groupId":"g1"}`},
		{"group-rm", groupDeleteResult{GroupID: "g1", Deleted: true},
			`{"groupId":"g1","deleted":true}`},
		{"group-member-add", groupMemberResult{GroupID: "g1", SubAccountIDList: []string{"id1"}},
			`{"groupId":"g1","subAccountIdList":["id1"]}`},
		{"policy-create", policyWriteResult{PolicyID: "p1", PolicyName: "sample-bucket-rw"},
			`{"policyId":"p1","policyName":"sample-bucket-rw"}`},
		{"policy-delete", policyDeleteResult{PolicyID: "p1", Deleted: true},
			`{"policyId":"p1","deleted":true}`},
		{"acg rule-add", acgRuleResult{AccessControlGroupNo: "400001", VpcNo: "100001", Direction: "inbound",
			Protocol: "TCP", IPBlock: "10.0.0.0/8", PortRange: "22", Action: "added"},
			`{"accessControlGroupNo":"400001","vpcNo":"100001","direction":"inbound","protocolTypeCode":"TCP","ipBlock":"10.0.0.0/8","portRange":"22","action":"added"}`},
		{"server stop", serverPowerResult{Action: "stop", ServerInstanceNoList: []string{"11", "22"}},
			`{"action":"stop","serverInstanceNoList":["11","22"]}`},
		{"server protect", serverProtectResult{ServerInstanceNo: "11", IsProtectServerTermination: false},
			`{"serverInstanceNo":"11","isProtectServerTermination":false}`},
		{"server rename", serverRenameResult{ServerInstanceNo: "11", ServerName: "app-w2"},
			`{"serverInstanceNo":"11","serverName":"app-w2"}`},
		{"pg rm", pgDeleteResult{InstanceNo: "100", ServiceName: "prod-pg", Deleted: true},
			`{"cloudPostgresqlInstanceNo":"100","cloudPostgresqlServiceName":"prod-pg","deleted":true}`},
		// 비밀번호 필드가 없다 — 바꿨는지만 passwordSet 으로 남는다
		{"pg user-add", pgUserResult{InstanceNo: "100", Action: "add", UserNameList: []string{"app_rw"},
			ClientCIDR: "10.0.0.0/16", IsReplicationRole: new(bool), PasswordSet: true},
			`{"cloudPostgresqlInstanceNo":"100","action":"add","userNameList":["app_rw"],"clientCidr":"10.0.0.0/16","isReplicationRole":false,"passwordSet":true}`},
		{"pg user-rm", pgUserResult{InstanceNo: "100", Action: "delete", UserNameList: []string{"a_ro", "a_rw"}},
			`{"cloudPostgresqlInstanceNo":"100","action":"delete","userNameList":["a_ro","a_rw"]}`},
		{"pg db-add", pgDatabaseResult{InstanceNo: "100", Action: "add", DatabaseNameList: []string{"orders"}, Owner: "app_rw"},
			`{"cloudPostgresqlInstanceNo":"100","action":"add","databaseNameList":["orders"],"owner":"app_rw"}`},
		{"pg reboot", pgRebootResult{InstanceNo: "100", ServerInstanceNo: "101", ServerName: "prod-pg-001"},
			`{"cloudPostgresqlInstanceNo":"100","cloudPostgresqlServerInstanceNo":"101","cloudPostgresqlServerName":"prod-pg-001"}`},
	} {
		if got := compactJSON(tc.v); got != tc.want {
			t.Errorf("%s:\n  got  %s\n  want %s", tc.name, got, tc.want)
		}
	}
}

func TestRenderEdgeStats(t *testing.T) {
	st := obj(t, `{"dateFrom":"2026-10-06T00:00:00Z","dateTo":"2026-10-07T00:00:00Z","interval":300,
		"hitsTotal":{"offload":{"value":99.34},"edgeHits":{"value":455},"originShieldHits":{"value":0},
			"originHits":{"value":3},"errorHits":{"value":2}},
		"bytesTotal":{"offload":{"value":86.59},"edgeBytes":{"value":36858567},"originShieldBytes":{"value":0},
			"originBytes":{"value":4941394},"edgeBps":{"value":1133.67,"max":140409.04,"maxDate":"2026-10-06T00:25:00Z"}},
		"responseSegments":[{"responseCode":"2xx","edgeHits":455,"originHits":3},{"responseCode":"4xx","edgeHits":2,"originHits":0}],
		"trafficSegments":[],"statistics":[{"time":"2026-10-06T00:00:00Z","edgeHits":0}]}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderEdgeStats(w, st) }),
		"period    2026-10-06T00:00:00Z .. 2026-10-07T00:00:00Z (300s 간격, 1구간)",
		"requests  edge=455 origin=3 shield=0 error=2 offload avg=99.3%",
		"traffic   edge=35.2 MiB origin=4.7 MiB shield=0 B offload avg=86.6%",
		"bandwidth edge avg=1.1 kbps peak=140.4 kbps (2026-10-06T00:25:00Z)",
		"status    2xx=455 4xx=2 (edge 응답 수)",
	)
}

func TestPrintableEscapesControlCharacters(t *testing.T) {
	evil := "ok\x1b]52;c;cHduZWQ=\x07\nFAKE line\ttab\r\u009b한글"
	if got, want := printable(evil), `ok\x1b]52;c;cHduZWQ=\x07\nFAKE line`+"\t"+`tab\r\x9b한글`; got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestGroupedMatchesIntlNumberFormat(t *testing.T) {
	for _, tc := range []struct {
		f    float64
		frac int
		want string
	}{
		{1321920, 3, "1,321,920"}, {0, 3, "0"}, {866400, 3, "866,400"}, {999, 3, "999"},
		{2.22, 2, "2.22"}, {1234.5, 2, "1,234.5"}, {48, 2, "48"}, {-1234567.891, 2, "-1,234,567.89"},
	} {
		if got := grouped(tc.f, tc.frac); got != tc.want {
			t.Errorf("grouped(%v, %d) = %q, want %q", tc.f, tc.frac, got, tc.want)
		}
	}
}

func TestRenderDemandCosts(t *testing.T) {
	d := obj(t, `{"demandMonth":"202609","demandNo":"100000001","useAmount":1321920,"totalDemandAmount":0,
		"isPaidUp":true,"payCurrency":{"code":"KRW","codeName":"South Korea Won"}}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderDemandCosts(w, []map[string]any{d}) }),
		"202609 use=1,321,920 total=0 KRW paid demandNo=100000001")
	wantLines(t, render(func(w *bytes.Buffer) { renderDemandCosts(w, nil) }), "(청구 내역 없음)")
}

// 월마다 사용 금액 큰 순으로 내고 0원 항목은 사람 출력에서만 생략한다.
func TestRenderProductDemandCosts(t *testing.T) {
	product := func(code string, use, demand int, month string) map[string]any {
		return obj(t, fmt.Sprintf(`{"demandMonth":%q,"productDemandType":{"code":%q,"codeName":"%s name","regionCode":""},
			"useAmount":%d,"demandAmount":%d,"payCurrency":{"code":"KRW"}}`, month, code, code, use, demand))
	}
	rows := []map[string]any{
		product("BST", 7470, 0, "202609"), product("CF", 0, 0, "202609"),
		product("ACEYE", 866400, 0, "202609"), product("SVR", 0, 10, "202608"),
	}

	wantLines(t, render(func(w *bytes.Buffer) { renderProductDemandCosts(w, rows) }),
		"202608 (1/1)",
		"             0  demand=10  SVR name (SVR)",
		"202609 (2/3)",
		"       866,400  demand=0  ACEYE name (ACEYE)",
		"         7,470  demand=0  BST name (BST)",
	)
}

func usageRow(t *testing.T, contractNo, kind, name string, qty float64, metering, unit string) map[string]any {
	return obj(t, fmt.Sprintf(`{"contract":{"contractNo":%q,"instanceName":%q},
		"contractProduct":{"instanceNo":"9%s","productItemKind":{"code":%q}},
		"usage":{"meteringType":{"code":%q,"codeName":%q},"userUsageQuantity":%v,"userUnit":{"codeName":%q}}}`,
		contractNo, name, contractNo, kind, metering, metering, qty, unit))
}

// 계약 × 과금 항목별로 기간 합계를 내고 0 은 버린다.
func TestRenderDailyUsageSumsPerContractAndMetering(t *testing.T) {
	rows := []map[string]any{
		usageRow(t, "1", "BST", "vol", 24, "Block Storage Usage", "Hour(s)"),
		usageRow(t, "1", "BST", "vol", 24, "Block Storage Usage", "Hour(s)"),
		usageRow(t, "1", "BST", "vol", 24, "Snapshot", "Hour(s)"),
		usageRow(t, "2", "ACEYE", "proj", 2.22, "Space Storage", "GB/Month"),
		usageRow(t, "3", "BST", "vol", 0, "Block Storage Usage", "Hour(s)"),
	}

	wantLines(t, render(func(w *bytes.Buffer) { renderDailyUsage(w, rows) }),
		"ACEYE      proj (92)  Space Storage  2.22 GB/Month  days=1",
		"BST        vol (91)  Block Storage Usage  48 Hour(s)  days=2",
		"BST        vol (91)  Snapshot  24 Hour(s)  days=1",
	)
	wantLines(t, render(func(w *bytes.Buffer) { renderDailyUsage(w, rows[4:]) }),
		"(사용량 없음 — 원본 1건 모두 0)")
}

func TestParseQueryArgs(t *testing.T) {
	opts, dims, err := parseQueryArgs([]string{"instanceNo=1", "from=6h", "agg=max", "path=/a=b"})
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(opts) != "map[agg:max from:6h]" || fmt.Sprint(dims) != "map[instanceNo:1 path:/a=b]" {
		t.Errorf("opts=%v dims=%v", opts, dims)
	}
	for _, bad := range []string{"12345678", "=x"} {
		if _, _, err := parseQueryArgs([]string{bad}); err == nil || !strings.Contains(err.Error(), "key=value") {
			t.Errorf("%q: err = %v", bad, err)
		}
	}
}

func TestRenderInsightQuery(t *testing.T) {
	d := obj(t, `{"data":[[1791368700000,6.42],[1791368800000,null],[1791369000000,6.16]]}`)
	res := insightQueryResult{
		Product: "Server(VPC)", Metric: "avg_cpu_used_rto", Unit: "%", Interval: "Min5", Aggregation: "AVG",
		From: "2026-10-07T05:00:00Z", To: "2026-10-07T08:00:00Z", Data: d["data"].([]any),
	}

	wantLines(t, render(func(w *bytes.Buffer) { renderInsightQuery(w, res) }),
		"Server(VPC) avg_cpu_used_rto (%) AVG/Min5 2026-10-07T05:00:00Z .. 2026-10-07T08:00:00Z",
		"points=3 min=6.16 avg=6.29 max=6.42 last=6.16",
		"2026-10-07T10:25:00Z  6.42",
		"2026-10-07T10:26:40Z  null",
		"2026-10-07T10:30:00Z  6.16",
	)

	res.Data, res.Unit = []any{}, nil
	wantLines(t, render(func(w *bytes.Buffer) { renderInsightQuery(w, res) }),
		"Server(VPC) avg_cpu_used_rto AVG/Min5 2026-10-07T05:00:00Z .. 2026-10-07T08:00:00Z",
		"(데이터 없음)",
	)
}

func TestRenderInsightMetrics(t *testing.T) {
	schema := obj(t, `{"fields":[
		{"name":"instanceNo","dimension":true,"idDimension":true,"metric":false,"dataType":"STRING"},
		{"name":"type","dimension":true,"metric":false,"dataType":"STRING"},
		{"name":"avg_cpu_used_rto","metric":true,"metricType":"BASIC","unit":"%","desc":"CPU Utilization Average"},
		{"name":"mem_usert","metric":true,"metricType":"BASIC","unit":"%","desc":"Memory Utilization"}]}`)

	res := insightMetricsOf(map[string]any{"cw_key": "1"}, schema, "cpu")
	wantLines(t, render(func(w *bytes.Buffer) { renderInsightMetrics(w, res) }),
		"dimensions  instanceNo*, type",
		"avg_cpu_used_rto                 %          BASIC     CPU Utilization Average",
	)
	if got := compactJSON(res.Dimensions[1]); got != `{"name":"type","dataType":"STRING","idDimension":false}` {
		t.Errorf("dimension JSON = %s", got)
	}
}

func TestRenderInsightTopAndEvents(t *testing.T) {
	s := obj(t, `{"hostName":"w1","instanceNo":"1","avg_cpu_used_rto":5.7,"mem_usert":35.5,"avg_fs_usert":57.7}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderInsightTop(w, []map[string]any{s}) }),
		"w1 instanceNo=1 cpu=5.70% mem=35.50% fs=57.70%")

	ev := `{"startTime":1791244800000,%s"eventLevel":"WARNING","prodName":"Server(VPC)","resourceName":"w1",
		"metric":"avg_cpu_used_rto","detectValue":"91.0","operatorSymbol":">=","criteria":"90","ruleName":"cpu-high",
		"eventId":"ev1","ruleId":"77"}`
	events := []map[string]any{obj(t, fmt.Sprintf(ev, `"endTime":1791245100000,`)), obj(t, fmt.Sprintf(ev, `"endTime":null,`))}
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	wantLines(t, render(func(w *bytes.Buffer) { renderInsightEvents(w, events, start, start) }),
		"2026-10-06T00:00:00Z [WARNING] Server(VPC) w1 avg_cpu_used_rto 91.0 >= 90 rule=cpu-high eventId=ev1 ruleId=77",
		"2026-10-06T00:00:00Z [WARNING] Server(VPC) w1 avg_cpu_used_rto 91.0 >= 90 rule=cpu-high eventId=ev1 ruleId=77 (진행 중)",
	)
	wantLines(t, render(func(w *bytes.Buffer) { renderInsightEvents(w, nil, start, start.Add(time.Hour)) }),
		"(2026-10-01T00:00:00Z .. 2026-10-01T01:00:00Z 이벤트 없음)")
}

func TestRenderInsightEventDetail(t *testing.T) {
	e := obj(t, `{"eventId":"ev1","eventLevel":"INFO","eventCause":"RULE_EVENT","ruleName":"cpu-high","ruleId":77,
		"prodKey":"460438474722512896","metric":"avg_cpu_used_rto","detectValue":"91.0","operator":"GE","criteria":"90",
		"calc":"AVG","interval":"1","startTime":1791244800000,"endTime":null,"dimensions":{"instanceNo":"1","type":"svr"},
		"zoneCode":"KR-1","notificationGroups":"ops","inMaintenance":false,"describe":"cpu"}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderInsightEvent(w, []map[string]any{e}) }),
		"event     ev1 [INFO] RULE_EVENT",
		"rule      cpu-high ruleId=77 cw_key=460438474722512896",
		"detect    avg_cpu_used_rto 91.0 GE 90 AVG/1",
		"time      2026-10-06T00:00:00Z .. (진행 중)",
		`dims      {"instanceNo":"1","type":"svr"}`,
		"zone      KR-1",
		"notify    ops",
		"maint     N",
		"describe  cpu",
	)
}

// 문서 응답 예시의 모양이다 — 실계정에 Event Rule 이 없어 실물로 확인하지 못했다.
func TestRenderInsightRules(t *testing.T) {
	g := obj(t, `{"groupName":"cpu-high","id":"77","productName":"Server(VPC)","prodKey":"460438474722512896",
		"groupDesc":"","createTime":1791244800000,"updateTime":1791244800000,
		"monitorGroups":[{"groupName":"web","id":"88","monitorGroupItemList":[{"resourceId":"1"},{"resourceId":"2"}]}],
		"metricsGroups":[{"metrics":[{"metric":"avg_cpu_used_rto","calculation":"AVG","condition":"GT","threshold":"90",
		"duration":5,"eventLevel":"WARNING","dimensions":[{"dim":"type","val":"svr"}]}]}],
		"recipientNotifications":[{"groupName":"ops","notifyTypes":["SMS","EMAIL"]}],
		"suspendRuleItems":[{"resourceId":"1"}]}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderInsightRules(w, []map[string]any{g}) }),
		"cpu-high id=77 product=Server(VPC) cw_key=460438474722512896 targets=web metrics=1")
	wantLines(t, render(func(w *bytes.Buffer) { renderInsightRules(w, nil) }), "(Event Rule 없음)")
	wantLines(t, render(func(w *bytes.Buffer) { renderInsightRule(w, g) }),
		"name      cpu-high",
		"id        77",
		"product   Server(VPC) cw_key=460438474722512896",
		"desc      -",
		"updated   2026-10-06T00:00:00.000Z (created 2026-10-06T00:00:00.000Z)",
		"target    web id=88 items=2",
		"metric    avg_cpu_used_rto AVG GT 90 duration=5 [WARNING] type=svr",
		"notify    ops [SMS,EMAIL]",
		"suspended 1",
	)
}

func TestRenderInsightMonitorGroupsAndRecipients(t *testing.T) {
	g := obj(t, `{"groupName":"web","id":"88","prodName":"Server(VPC)","prodKey":"460438474722512896","type":"NORMAL",
		"groupDesc":"web servers","monitorGroupItemList":[{"resourceId":"1","resourceName":"w1"}]}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderInsightMonitorGroups(w, []map[string]any{g}) }),
		"web id=88 product=Server(VPC) cw_key=460438474722512896 type=NORMAL items=1")
	wantLines(t, render(func(w *bytes.Buffer) { renderInsightMonitorGroup(w, g) }),
		"name     web",
		"id       88",
		"product  Server(VPC) cw_key=460438474722512896",
		"type     NORMAL",
		"desc     web servers",
		"item     w1 resourceId=1",
	)

	// 사람용 출력은 대상자 이름만 쓴다 — managerNo 는 --json 에만 있다
	rs := []map[string]any{
		obj(t, `{"managerName":"alice","managerNo":1,"personalNotification":true}`),
		obj(t, `{"groupName":"ops","groupNum":8168,"personalNotification":false}`),
	}
	wantLines(t, render(func(w *bytes.Buffer) { renderInsightRecipients(w, rs) }),
		"person  alice",
		"group   ops groupNum=8168",
	)
}

// 서버는 31일 이상 구간을 400 으로 거부한다. 기본 구간이 그 안에 들어야 한다.
func TestMaintenanceWindow(t *testing.T) {
	now := time.Date(2026, 10, 7, 0, 0, 0, 0, time.UTC)
	start, end, err := maintenanceWindow("", "", now)
	if err != nil || !start.Equal(now) || end.Sub(start) != 30*api.Day {
		t.Errorf("default: %v .. %v, %v", start, end, err)
	}
	start, end, err = maintenanceWindow("7d", "", now)
	if err != nil || !start.Equal(now.Add(-7*api.Day)) || !end.Equal(now.Add(23*api.Day)) {
		t.Errorf("7d: %v .. %v, %v", start, end, err)
	}
	if _, _, err := maintenanceWindow("", "24h", now); err == nil || !strings.Contains(err.Error(), "보다 늦다") {
		t.Errorf("to before from: %v", err)
	}

	p := obj(t, `{"id":"pm1","title":"patch","startTime":1791244800000,"endTime":1791248400000,
		"dimensions":{"460438474722512896":[{"instanceNo":"1"},{"instanceNo":"2"}]}}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderInsightMaintenances(w, []map[string]any{p}, now, now) }),
		"2026-10-06T00:00:00Z .. 2026-10-06T01:00:00Z patch id=pm1 resources=2")
}

func TestParseOptions(t *testing.T) {
	opts, err := parseOptions([]string{"q=a=b", "type=x,y"}, logsOptionKeys)
	if err != nil || opts["q"] != "a=b" || opts["type"] != "x,y" {
		t.Errorf("opts=%v err=%v", opts, err)
	}
	for _, bad := range []string{"checkpoint", "instanceNo=1"} {
		if _, err := parseOptions([]string{bad}, logsOptionKeys); err == nil || !strings.Contains(err.Error(), "q= type= from= to= interval= limit=") {
			t.Errorf("%q: err = %v", bad, err)
		}
	}
}

func TestRenderLogsSearchEscapesControlCharacters(t *testing.T) {
	evil := "ok\x1b]52;c;cHduZWQ=\x07\nFAKE line\ttab"
	res := logsSearchResult{Total: 1, Logs: []map[string]any{
		{"logTime": "1791372378953", "logType": "CDB_PostgreSQL", "servername": "db", "logDetail": evil},
	}}

	wantLines(t, render(func(w *bytes.Buffer) { renderLogsSearch(w, res, time.Time{}, time.Time{}) }),
		`2026-10-07T11:26:18Z [CDB_PostgreSQL] db ok\x1b]52;c;cHduZWQ=\x07\nFAKE line`+"\t"+`tab`)
	// --json 은 원문을 낸다 — 인코더가 이스케이프한다
	if !strings.Contains(compactJSON(res), `"logDetail":"ok\u001b]52;c;cHduZWQ=\u0007\nFAKE line\ttab"`) {
		t.Errorf("json = %s", compactJSON(res))
	}

	start := time.Date(2026, 10, 7, 0, 0, 0, 0, time.UTC)
	wantLines(t, render(func(w *bytes.Buffer) { renderLogsSearch(w, logsSearchResult{}, start, start.Add(time.Hour)) }),
		"(2026-10-07T00:00:00Z .. 2026-10-07T01:00:00Z 로그 없음)")
}

func TestRenderLogsSummaryAndCount(t *testing.T) {
	chart := obj(t, `{"a":{"Cloud_Functions_actions":4,"CDB_PostgreSQL":24},"b":{"db-001":24}}`)
	res := logsSummary{Total: 57136, Recent: 2, ByType: api.Obj(chart, "a"), ByServer: api.Obj(chart, "b")}
	wantLines(t, render(func(w *bytes.Buffer) { renderLogsSummary(w, res) }),
		"total   57,136",
		"recent  2",
		"type    CDB_PostgreSQL 24",
		"type    Cloud_Functions_actions 4",
		"server  db-001 24",
	)

	cnt := logsCount{From: "a", To: "b", Interval: "1h", Total: 48, Buckets: []logsBucket{{Time: "2026-10-06T11:30:00Z", Count: 20}}}
	wantLines(t, render(func(w *bytes.Buffer) { renderLogsCount(w, cnt) }),
		"a .. b (1h) total=48",
		"2026-10-06T11:30:00Z  20",
	)
}

func TestRenderLogsServers(t *testing.T) {
	server, _ := api.LogsServerKindOf("server")
	svs := []map[string]any{
		obj(t, `{"serverName":"app-1","instanceNo":1,"instanceStatusCode":"RUN","collectingInfo":{"isCollecting":true,
			"settingStatus":"설정완료","logTypeList":"SYSLOG,security_log"}}`),
		obj(t, `{"serverName":"app-2","instanceNo":2,"instanceStatusCode":"NSTOP","collectingInfo":{"isCollecting":false,
			"settingStatus":"Off","logTypeList":null}}`),
	}
	wantLines(t, render(func(w *bytes.Buffer) { renderLogsServers(w, server, svs) }),
		"app-1 instanceNo=1 RUN collecting=Y types=SYSLOG,security_log",
		"app-2 instanceNo=2 NSTOP collecting=N types=-",
	)

	nks, _ := api.LogsServerKindOf("nks")
	c := obj(t, `{"name":"cluster-1","k8sVersion":"1.33.4","vpcNm":"vpc-1","subnetNm":"node","requestParam":{"logEnable":"N"}}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderLogsServers(w, nks, []map[string]any{c}) }),
		"cluster-1 k8s=1.33.4 vpc=vpc-1 subnet=node logEnable=N")
	wantLines(t, render(func(w *bytes.Buffer) { renderLogsServers(w, nks, nil) }), "(nks 수집 대상 없음)")
}

func TestRenderLogsCapacityAndExport(t *testing.T) {
	d := obj(t, `{"prodNm":"Standard","saveTerm":"1m","dataSize":"100.0G","usageSize":"42M","remainSize":"102358.0M","usagePercent":0.041015625}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderLogsCapacity(w, d) }),
		"plan     Standard (retention 1m)",
		"usage    42M / 100.0G (0.04%)",
		"remain   102358.0M",
	)

	// 문서 응답 예시의 키다 — 표(startymdt·bucketname)와 다르고, 실계정에 설정·이력이 없어 실물로 확인하지 못했다.
	cfg := obj(t, `{"startYmdt":"2025-08-01 18:58:07","exportStatus":1,"exportBucket":"logs","logTypes":"SYSLOG","obsPathType":"3"}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderLogsExportConfigs(w, []map[string]any{cfg}) }),
		"2025-08-01 18:58:07 bucket=logs status=1 pathType=3 types=SYSLOG")
	h := obj(t, `{"jobId":"j1","start_ymdt":"2025-09-09 02:00:18","export_types":"Auto","bucketName":"logs",
		"folderName":"CLA/AutoExport/2025/09/08/","status":"Complete","allLogFilesNo":51,"errorLogFilesNo":0}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderLogsExportHistory(w, []map[string]any{h}) }),
		"2025-09-09 02:00:18 [Complete] Auto logs/CLA/AutoExport/2025/09/08/ files=51 errors=0 jobId=j1")
	wantLines(t, render(func(w *bytes.Buffer) { renderLogsExportHistory(w, nil) }), "(내보내기 이력 없음)")
}

// 공공 목록 원소는 type 이 없고 web 을 준다. false 도 값이라 N 으로 보인다.
func TestRenderFunctionsActions(t *testing.T) {
	public := []map[string]any{obj(t, `{"name":"handler","type":"basic","runtime":"nodejs:22"}`)}
	wantLines(t, render(func(w *bytes.Buffer) { renderFunctionsActions(w, public, "tools") }),
		"tools/handler [basic] nodejs:22")

	gov := []map[string]any{
		obj(t, `{"name":"handler","web":false,"runtime":"nodejs:22","description":"수집"}`),
		obj(t, `{"name":"hook","web":true,"runtime":"python:3.11","package":"-"}`),
	}
	wantLines(t, render(func(w *bytes.Buffer) { renderFunctionsActions(w, gov, "tools") }),
		"tools/handler [web=N] nodejs:22  수집",
		"hook [web=Y] python:3.11")
}

// 실제 응답은 vpc 를 배열로, 코드는 파일 이름·크기로 준다 — 문서의 객체 표기와 다르다.
func TestRenderFunctionsAction(t *testing.T) {
	d := obj(t, `{"name":"handler","path":"ns","description":"","type":"basic",
		"exec":{"binary":true,"kind":"nodejs:22","main":"main"},
		"limits":{"memory":256,"timeout":60000},"web":false,"resourceId":"UIx11",
		"vpc":[{"vpcNo":100001,"subnetNo":200002}],
		"sourceCodeBytes":4024,"sourceCodeFileName":"handler_source.zip",
		"parameterKeys":["API_URL","DB_PASSWORD"]}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderFunctionsAction(w, d) }),
		"name         handler",
		"path         ns",
		"description  ",
		"kind         nodejs:22",
		"main         main",
		"binary       Y",
		"limits       memory=256MB timeout=60000ms",
		"web          N",
		"vpc          vpcNo=100001 subnetNo=200002",
		"resourceId   UIx11",
		"code         handler_source.zip (4024 bytes)",
		"parameters   API_URL, DB_PASSWORD",
	)
}

func TestRenderFunctionsTrigger(t *testing.T) {
	d := obj(t, `{"name":"log-created","type":"object_storage","description":"","resourceId":"JGOy2",
		"actions":["handler"],
		"execOption":[{"key":"objectStorageLink","value":[{"bucketName":"logs","eventRuleName":"created"}]},
			{"key":"cronOption","value":"*/5 * * * *"}]}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderFunctionsTrigger(w, d) }),
		"name         log-created",
		"type         object_storage",
		"description  ",
		"resourceId   JGOy2",
		"actions      handler",
		`option       objectStorageLink=[{"bucketName":"logs","eventRuleName":"created"}]`,
		"option       cronOption=*/5 * * * *",
	)
}

// 전역 실행 이력 원소에는 액션 이름·시각이 없다. 한 페이지만 받으므로 전체 건수를 같이 보인다.
func TestRenderFunctionsActivations(t *testing.T) {
	d := obj(t, `{"activations":[{"activationId":"ae81","duration":365,"status":"success"}],"totalCount":5219}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderFunctionsActivations(w, d) }),
		"ae81 [success] 365ms",
		"(최근 1건 / 전체 5219건)",
	)
}

// 서버 대기 시간 안에 끝나지 않으면 activationId 만 온다. 실패가 아니라 진행 중이다.
func TestRenderFunctionsInvokeStillRunning(t *testing.T) {
	d := obj(t, `{"activationId":"ae81"}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderFunctionsInvoke(w, api.ActionRef{Package: "tools", Name: "run"}, d) }),
		"실행 중 — activationId ae81",
		"결과 확인: ncp functions activation tools/run ae81",
	)
}

func TestRenderFunctionsActivation(t *testing.T) {
	d := obj(t, `{"activationId":"ae81","duration":365,"start":1795423374922,"end":1795423375287,
		"name":"handler","logs":["line1\nfake"],
		"response":{"result":{"ok":true},"status":"success","success":true}}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderFunctionsActivation(w, d) }),
		"activationId ae81",
		"name         handler",
		"status       success",
		"success      Y",
		"duration     365ms",
		"start        2026-11-23T08:42:54.922Z",
		"end          2026-11-23T08:42:55.287Z",
		`result       {"ok":true}`,
		"logs",
		`  line1\nfake`,
	)
}

// 잘린 목록은 다음 페이지 명령을 그대로 복사해 쓸 수 있어야 한다 — 공백이 든 prefix 와 빈 prefix 포함.
func TestRenderObjectList(t *testing.T) {
	d := obj(t, `{"IsTruncated":"true","NextMarker":"My Folder/b.txt",
		"CommonPrefixes":[{"Prefix":"My Folder/sub/"}],
		"Contents":[{"Key":"My Folder/a.txt","LastModified":"2026-06-21T09:46:16.131Z","Size":"38597"}]}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderObjectList(w, "logs", "My Folder/", d) }),
		"                                    PRE  My Folder/sub/",
		"2026-06-21T09:46:16.131Z         38,597  My Folder/a.txt",
		"(1000개까지 — 다음 페이지: ncp object ls logs 'My Folder/' 'My Folder/b.txt')",
	)
	wantLines(t, render(func(w *bytes.Buffer) {
		renderObjectList(w, "logs", "", obj(t, `{"IsTruncated":"true","NextMarker":"k","Contents":[{"Key":"k","Size":"1"}]}`))
	})[1:], "(1000개까지 — 다음 페이지: ncp object ls logs '' k)")
}

func TestRenderObjectStat(t *testing.T) {
	h := obj(t, `{"content-length":"38597","content-type":"text/plain","etag":"\"f886\"",
		"last-modified":"Sun, 21 Jun 2026 09:46:16 GMT","x-amz-meta-z":"2","x-amz-meta-a":"1\nx","x-amz-request-id":"r"}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderObjectStat(w, h) }),
		"size          38,597 bytes",
		"type          text/plain",
		"etag          f886",
		"lastModified  Sun, 21 Jun 2026 09:46:16 GMT",
		`meta          a=1\nx`,
		"meta          z=2",
	)
}

// 공개 여부는 Group grantee 의 URI 로만 보인다.
func TestRenderObjectACL(t *testing.T) {
	d := obj(t, `{"Owner":{"ID":"ncp-1-0"},"AccessControlList":{"Grant":[
		{"Grantee":{"@type":"Group","URI":"http://acs.amazonaws.com/groups/global/AllUsers"},"Permission":"READ"},
		{"Grantee":{"@type":"CanonicalUser","ID":"ncp-1-0"},"Permission":"FULL_CONTROL"}]}}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderObjectACL(w, d) }),
		"owner  ncp-1-0",
		"READ          Group          http://acs.amazonaws.com/groups/global/AllUsers",
		"FULL_CONTROL  CanonicalUser  ncp-1-0",
	)
}

func TestRenderObjectCORS(t *testing.T) {
	r := obj(t, `{"AllowedOrigin":["https://*.example.com"],"AllowedMethod":["PUT","GET"],"AllowedHeader":["*"],"MaxAgeSeconds":"3000"}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderObjectCORS(w, []map[string]any{r}) }),
		"origins=https://*.example.com methods=PUT,GET headers=* maxAge=3000",
	)
}

func TestObjectContentType(t *testing.T) {
	for key, want := range map[string]string{
		"a/b.json": "application/json",
		"a/b.txt":  "text/plain; charset=utf-8",
		"a/noext":  "application/octet-stream",
		"a.zzqx":   "application/octet-stream",
	} {
		if got := objectContentType(key); got != want {
			t.Errorf("objectContentType(%q) = %q, want %q", key, got, want)
		}
	}
}

func TestRenderTracerList(t *testing.T) {
	q, err := tracerQuery([]string{"from=2026-11-01T00:00:00Z", "to=2026-12-01T00:00:00Z", "nrn=nrn:PUB:IAM::1:SubAccount/u-1", "page=1"},
		time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	d := obj(t, `{"hasMore":true,"totalElements":231,"items":[
		{"eventTime":1796083200000,"actionResultType":"SUCCESS","actionDisplayName":"Create Server Instance",
		 "nrn":"nrn:PUB:VPCServer:KR:1:Server/2","resourceId":"2","resourceName":"web-1",
		 "actionUserType":"Sub","actionIdNo":"u-1","actionSubAccountNo":123,"sourceType":"CONSOLE","sourceIp":"10.0.0.1"},
		{"eventTime":1796083200000,"actionResultType":"SUCCESS","actionDisplayName":"Login",
		 "nrn":"nrn:PUB:IAM::1:SubAccount/u-1","resourceId":"u-1","resourceName":"",
		 "actionUserType":"Sub","actionSubAccountNo":123,"sourceType":"PORTAL","sourceIp":"10.0.0.2"},
		{"eventTime":1796083200000,"actionResultType":"FAIL","actionDisplayName":"Subscribe\nX",
		 "nrn":"nrn:PUB:CloudLogAnalytics:KR:1:Analytics/static","resourceId":"static","resourceName":"static",
		 "sourceType":"SYSTEM"}]}`)

	wantLines(t, render(func(w *bytes.Buffer) { renderTracerList(w, q, d) }),
		"2026-12-01T00:00:00Z SUCCESS [Create Server Instance] nrn:PUB:VPCServer:KR:1:Server/2 (web-1) by Sub:u-1 CONSOLE 10.0.0.1",
		"2026-12-01T00:00:00Z SUCCESS [Login] nrn:PUB:IAM::1:SubAccount/u-1 by Sub:no=123 PORTAL 10.0.0.2",
		`2026-12-01T00:00:00Z FAIL [Subscribe\nX] nrn:PUB:CloudLogAnalytics:KR:1:Analytics/static by - SYSTEM`,
		"(전체 231건 중 3건 — 다음 페이지: ncp tracer list from=2026-11-01T00:00:00Z to=2026-12-01T00:00:00Z nrn=nrn:PUB:IAM::1:SubAccount/u-1 page=2)")

	wantLines(t, render(func(w *bytes.Buffer) { renderTracerList(w, q, obj(t, `{"hasMore":false,"items":[]}`)) }),
		"(2026-11-01T00:00:00Z .. 2026-12-01T00:00:00Z 작업 내역 없음)")
}

// 다음 페이지 명령이 초 단위로 찍는 구간과 첫 요청의 구간이 같아야 한다 — ms 가 남으면 페이지가 밀린다.
func TestTracerQueryDefaultsToLast30DaysInWholeSeconds(t *testing.T) {
	now := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	q, err := tracerQuery(nil, now.Add(750*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	if q.FromEventTime != now.Add(-30*api.Day).UnixMilli() || q.ToEventTime != now.UnixMilli() || q.Page != 0 || q.NRN != "" {
		t.Errorf("q = %+v", q)
	}
	for _, bad := range []string{"page=-1", "page=x"} {
		if _, err := tracerQuery([]string{bad}, now); err == nil || !strings.Contains(err.Error(), "page") {
			t.Errorf("%s: err = %v", bad, err)
		}
	}
}
