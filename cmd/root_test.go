package cmd

import (
	"regexp"
	"strings"
	"testing"
)

var (
	serviceLine = regexp.MustCompile(`^ {2}\S`)
	commandLine = regexp.MustCompile(`^ {4}\S`)
)

// usage 출력은 CLI 의 계약이다. 여기서는 그 구조가 깨지지 않는지 고정한다.
func TestUsageTree(t *testing.T) {
	isolate(t)
	r := execute(t, nil)
	r.wantOK(t)

	lines := strings.Split(strings.TrimRight(r.stdout, "\n"), "\n")
	if lines[0] != "사용법: ncp [--json] <service> <command> [args...]" {
		t.Errorf("첫 줄: %q", lines[0])
	}
	if lines[1] != "" {
		t.Errorf("둘째 줄이 비어야 한다: %q", lines[1])
	}

	// 서비스 줄은 정확히 두 칸, 커맨드 줄은 정확히 네 칸 들여쓴다. 옵션·환경변수 절의
	// 이어지는 줄은 열 칸이라 어느 쪽에도 걸리지 않는다.
	var services, commands int
	for _, l := range lines {
		switch {
		case commandLine.MatchString(l):
			commands++
		case serviceLine.MatchString(l):
			services++
		}
	}
	if services != 15 {
		t.Errorf("서비스 %d개, 기대 15개", services)
	}
	if commands != 180 {
		t.Errorf("커맨드 %d개, 기대 180개", commands)
	}

	for _, want := range []string{
		"  vpc        VPC · Subnet · 라우트 테이블 · NACL · Deny-Allow Group · NAT Gateway · Peering 조회",
		"    vpc list [regionCode]                VPC 목록과 각 VPC 의 subnet 을 함께 출력 (자격증명·서명·도달성 확인용)",
		"옵션:     --json  결과를 JSON 으로 출력 (안내·경고는 stderr 로 분리된다)",
		"환경변수: NCLOUD_ACCESS_KEY / NCLOUD_SECRET_KEY / NCP_REGION(기본 KR)",
		"          NCLOUD_SITE(기본 public) — public | gov (키를 발급한 사이트)",
	} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("빠진 줄: %q", want)
		}
	}
}

// 커맨드 등록 순서가 출력에 노출된다. Cobra 기본값(알파벳 정렬)이 살아나면 여기서 깨진다.
func TestCommandOrderIsRegistrationOrder(t *testing.T) {
	isolate(t)
	r := execute(t, nil)
	r.wantOK(t)

	var secretCmds []string
	for _, l := range strings.Split(r.stdout, "\n") {
		if strings.HasPrefix(l, "    secret ") {
			secretCmds = append(secretCmds, strings.Fields(l)[1])
		}
	}
	want := []string{"list", "get", "logs", "triggers", "keys", "value", "set", "memo", "create",
		"enable", "disable", "rm", "rm-cancel", "rotation-on", "rotation-off", "rotation-cancel"}
	if strings.Join(secretCmds, " ") != strings.Join(want, " ") {
		t.Errorf("secret 커맨드 순서:\n  got  %v\n  want %v", secretCmds, want)
	}
}

// 키 없이도 usage 가 떠야 한다. 자격증명은 커맨드 실행 직전에만 요구한다.
func TestUsagePathsNeedNoCredentials(t *testing.T) {
	isolate(t)
	for _, args := range [][]string{nil, {"--help"}, {"-h"}, {"help"}, {"help", "vpc"}, {"vpc", "--help"}} {
		r := execute(t, nil, args...)
		r.wantOK(t)
		if !strings.HasPrefix(r.stdout, "사용법: ncp") {
			t.Errorf("%v: stdout = %q", args, truncate(r.stdout, 60))
		}
	}
}

func TestUnknownServicePrintsUsage(t *testing.T) {
	isolate(t)
	// plain object 조회라 'toString' 같은 프로토타입 상속 키가 통과했던 자리 — Go 에는 없는
	// 함정이지만 같은 입력이 같은 메시지를 내는지 고정한다.
	r := execute(t, nil, "toString", "foo")
	r.wantErr(t, "unknown service 'toString'")
	r.wantErr(t, "사용법: ncp [--json] <service> <command>")
}

func TestUnknownCommandListsAvailable(t *testing.T) {
	isolate(t)
	for _, tc := range []struct{ args, want string }{
		{"vpc", "usage: ncp vpc <list | get | subnet-get | routes | route-get | nacl | nacl-get | nacl-groups | nacl-group-get | nat | nat-get | peering | peering-get>"},
		{"vpc toString", "usage: ncp vpc <list | get | subnet-get | routes | route-get | nacl | nacl-get | nacl-groups | nacl-group-get | nat | nat-get | peering | peering-get>"},
		{"nks", "usage: ncp nks <list | get | nodepools | nodes | addons | addon | access-entries | access-entry | ipacl | oidc | kubeconfig | versions | images | specs | scale>"},
	} {
		r := execute(t, nil, strings.Fields(tc.args)...)
		r.wantErr(t, tc.want)
	}
}

// --json 이 positional 을 밀어내면 서비스·커맨드가 한 칸씩 어긋난다. 위치를 바꿔가며 고정한다.
func TestJSONFlagPosition(t *testing.T) {
	isolate(t)
	for _, args := range [][]string{{"--json", "vpc"}, {"vpc", "--json"}} {
		r := execute(t, nil, args...)
		r.wantErr(t, "usage: ncp vpc <list | get | subnet-get | routes | route-get | nacl | nacl-get | nacl-groups | nacl-group-get | nat | nat-get | peering | peering-get>")
	}
}

// strict 파싱의 값어치. 오타가 positional 로 흘러가면 '--jso' 가 regionCode 가 되어 조용히
// 엉뚱한 리전을 조회한다.
func TestFlagTypoIsRejected(t *testing.T) {
	isolate(t)
	r := execute(t, nil, "vpc", "list", "--jso")
	r.wantErr(t, "Unknown option '--jso'")
}

func TestDoubleDashStopsFlagParsing(t *testing.T) {
	isolate(t)
	r := execute(t, nil, "--", "--json")
	r.wantErr(t, "unknown service '--json'")
}

func TestCredentialsRequiredAtCommand(t *testing.T) {
	isolate(t)
	r := execute(t, nil, "vpc", "list")
	r.wantErr(t, "NCLOUD_ACCESS_KEY missing")
}

// 스킴 빠진 엔드포인트가 초기화 시점에 던지면 usage 와 무관한 서비스까지 CLI 전체가 죽는다.
// 실패는 secret 커맨드 실행 시점으로 미뤄지고, 에러는 어느 env 변수인지 지목해야 한다.
func TestBadSecretEndpoint(t *testing.T) {
	isolate(t)
	t.Setenv("NCP_SECRETMANAGER_ENDPOINT", "ocapi-kr.ncloud.com/secretmanager")

	execute(t, nil).wantOK(t)

	withKeys(t)
	r := execute(t, nil, "secret", "list")
	r.wantErr(t, "NCP_SECRETMANAGER_ENDPOINT 가 URL 이 아니다")
}

// 인자 개수 검증 문장은 spec 의 usage 문자열 하나에서 나온다.
func TestArgCountValidation(t *testing.T) {
	isolate(t)
	withKeys(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"secret", "set", "x"}, "usage: ncp secret set <name|id> <value|->"},
		{[]string{"secret", "memo", "x"}, "usage: ncp secret memo <name|id> <text>"},
		{[]string{"secret", "create"}, "usage: ncp secret create <name> <value|-> [memo]"},
		{[]string{"secret", "list", "extra"}, "usage: ncp secret list"},
		{[]string{"edge", "sign", "x"}, "usage: ncp edge sign <name|id> <acl> [seconds]"},
		{[]string{"edge", "purge-status"}, "usage: ncp edge purge-status <purgeRequestId>"},
		{[]string{"edge", "stop"}, "usage: ncp edge stop <name|id>..."},
		// `ncp edge stop "$NAME"` 에서 NAME 미설정이면 '' 가 들어온다 — API 왕복 없이 인자 오류여야 한다
		{[]string{"edge", "stop", ""}, "usage: ncp edge stop <name|id>..."},
		{[]string{"subaccount", "create", "x"}, "usage: ncp subaccount create <loginId> <name> [memo]"},
		{[]string{"subaccount", "key-rm", "x"}, "usage: ncp subaccount key-rm <loginId|id> <accessKey>"},
		{[]string{"acg", "rule-add", "x", "in", "TCP"}, "usage: ncp acg rule-add <name|acgNo> <in|out> <protocol> <ipBlock|acgNo> [port] [description]"},
		// ICMP 는 port 가 없어 다섯째 인자가 설명이 되는데, 삭제는 설명을 받지 않는다
		{[]string{"acg", "rule-rm", "x", "in", "ICMP", "10.0.0.0/8", "extra"}, "usage: ncp acg rule-rm <name|acgNo> <in|out> <protocol> <ipBlock|acgNo> [port]"},
		{[]string{"server", "nics", "a", "b"}, "usage: ncp server nics [serverInstanceNo|name]"},
		{[]string{"server", "stop"}, "usage: ncp server stop <name|serverInstanceNo>..."},
		{[]string{"server", "reboot", "app-a", ""}, "usage: ncp server reboot <name|serverInstanceNo>..."},
		{[]string{"server", "protect", "x"}, "usage: ncp server protect <name|serverInstanceNo> <on|off>"},
		{[]string{"server", "protect", "", "on"}, "usage: ncp server protect <name|serverInstanceNo> <on|off>"},
		{[]string{"server", "rename", "", "app-w2"}, "usage: ncp server rename <name|serverInstanceNo> <newName>"},
		{[]string{"server", "zones", "KR", "x"}, "usage: ncp server zones [regionCode]"},
		{[]string{"pg", "specs"}, "usage: ncp pg specs <imageProductCode>"},
		{[]string{"nks", "addon", "x"}, "usage: ncp nks addon <name|uuid> <addonName|uuid>"},
		{[]string{"nks", "access-entry", "x"}, "usage: ncp nks access-entry <name|uuid> <entryUuid>"},
		{[]string{"nks", "specs", "SW.X|1"}, "usage: ncp nks specs <softwareCode> <zoneCode>"},
		{[]string{"nks", "scale", "x", "pool"}, "usage: ncp nks scale <name|uuid> <pool|instanceNo> <count|min..max>"},
		// 클러스터 뒤의 '' 는 클러스터 해석(API 왕복) 전에 인자 오류여야 한다
		{[]string{"nks", "addon", "x", ""}, "usage: ncp nks addon <name|uuid> <addonName|uuid>"},
		{[]string{"nks", "access-entry", "x", ""}, "usage: ncp nks access-entry <name|uuid> <entryUuid>"},
		{[]string{"nks", "scale", "x", "", "3"}, "usage: ncp nks scale <name|uuid> <pool|instanceNo> <count|min..max>"},
	} {
		execute(t, nil, tc.args...).wantErr(t, tc.want)
	}
}

// 인자 없이 호출하면 이름 해석기가 메시지를 낸다.
func TestMissingRefMessages(t *testing.T) {
	isolate(t)
	withKeys(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"secret", "get"}, "secret name 또는 secretId 가 필요하다"},
		{[]string{"secret", "disable"}, "secret name 또는 secretId 가 필요하다"},
		{[]string{"secret", "logs"}, "secret name 또는 secretId 가 필요하다"},
		{[]string{"secret", "rotation-cancel"}, "secret name 또는 secretId 가 필요하다"},
		{[]string{"edge", "get"}, "edge name 또는 edgeId 가 필요하다"},
		{[]string{"nks", "get"}, "cluster name 또는 uuid 가 필요하다"},
		{[]string{"pg", "rm"}, "instance name 또는 instanceNo 가 필요하다"},
		{[]string{"sens", "project-rm"}, "project 이름 또는 projectId 가 필요하다"},
		{[]string{"subaccount", "get"}, "loginId 또는 subAccountId 가 필요하다"},
		{[]string{"subaccount", "role-get"}, "role 이름 또는 roleNo 가 필요하다"},
		{[]string{"subaccount", "group-get"}, "group 이름 또는 groupId 가 필요하다"},
		{[]string{"subaccount", "last-access"}, "loginId 또는 subAccountId 가 필요하다"},
		{[]string{"acg", "get"}, "ACG 이름 또는 번호가 필요하다"},
		{[]string{"server", "get"}, "server 이름 또는 serverInstanceNo 가 필요하다"},
		{[]string{"server", "nic"}, "NIC 이름 또는 networkInterfaceNo 가 필요하다"},
		{[]string{"vpc", "get"}, "VPC 이름 또는 vpcNo 가 필요하다"},
		{[]string{"vpc", "route-get"}, "라우트 테이블 이름 또는 routeTableNo 가 필요하다"},
		{[]string{"vpc", "nacl-group-get"}, "Deny-Allow Group 이름 또는 networkAclDenyAllowGroupNo 가 필요하다"},
	} {
		execute(t, nil, tc.args...).wantErr(t, tc.want)
	}
}

// 로컬 검증은 API 왕복 전에 끝난다 — 네트워크에 닿지 않는 가짜 키로 확인할 수 있다.
func TestLocalValidationBeforeRequest(t *testing.T) {
	isolate(t)
	withKeys(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"secret", "create", "ab", `{"a":1}`}, "invalid secret name 'ab'"},
		{[]string{"secret", "create", "abc", "plain-text"}, "JSON 객체만 허용"},
		{[]string{"secret", "rotation-on", "x", "731"}, "교체 주기는 1~730일이어야 한다: 731"},
		{[]string{"secret", "rotation-on", "x", "90d"}, "days 는 정수여야 한다: '90d'"},
		{[]string{"secret", "logs", "x", "7x"}, "시각은 ISO 8601"},
		{[]string{"edge", "cert", "cdn"}, "slotId 는 숫자다: 'cdn'"},
		{[]string{"subaccount", "role-create", "x", "sso"}, "Server|Account|Service"},
		{[]string{"edge", "sign", "x", "/a/*", "0"}, "seconds 는 양의 정수여야 한다: '0'"},
		{[]string{"edge", "sign", "x", "/a/*", "1.5"}, "seconds 는 양의 정수여야 한다: '1.5'"},
		{[]string{"edge", "sign", "x", "/a/*", "abc"}, "seconds 는 양의 정수여야 한다: 'abc'"},
		{[]string{"acg", "rule-add", "x", "both", "TCP", "10.0.0.0/8", "22"}, "방향은 in 또는 out 이다: 'both'"},
		{[]string{"acg", "rule-add", "x", "in", "TCP", "10.0.0.1", "22"}, "대상은 CIDR"},
		{[]string{"acg", "rule-rm", "x", "in", "tcp", "10.0.0.0/8"}, "TCP 규칙은 port 가 필요하다"},
		// 오타가 false(보호 해제)로 흘러가지 않는다
		{[]string{"server", "protect", "x", "true"}, "반납 보호는 on 또는 off 다: 'true'"},
		{[]string{"server", "rename", "x", "App_W"}, "서버 이름은 영문 소문자로 시작하는"},
		{[]string{"server", "rename", "x", "app-"}, "서버 이름은 영문 소문자로 시작하는"},
		// 0 은 노드풀을 비운다 — 오토스케일 하한 1 과 맞춰 막는다
		{[]string{"nks", "scale", "x", "pool", "0"}, "노드 수는 1 이상의 정수, 오토스케일은 min..max 다: '0'"},
		{[]string{"nks", "scale", "x", "pool", "three"}, "노드 수는 1 이상의 정수"},
		{[]string{"nks", "scale", "x", "pool", "0..3"}, "오토스케일 범위는 1 <= min <= max <= 250 이다: '0..3'"},
		{[]string{"nks", "scale", "x", "pool", "5..2"}, "오토스케일 범위는"},
		{[]string{"nks", "scale", "x", "pool", "1..251"}, "오토스케일 범위는"},
		{[]string{"nks", "scale", "x", "pool", "1.."}, "오토스케일 범위는"},
		{[]string{"pg", "db-add", "x", "app_rw", "Orders"}, "DB 이름은 영문 소문자로 시작하는"},
		{[]string{"pg", "db-add", "x", "ap", "orders"}, "사용자 이름은 영문 소문자로 시작하는"},
		{[]string{"pg", "db-rm", "x", "a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k"}, "한 요청에 최대 10개다 (11개)"},
		{[]string{"pg", "user-rm", "x", "1app"}, "사용자 이름은 영문 소문자로 시작하는"},
		{[]string{"pg", "user-add", "x", "app_rw", "cidr=10.0.0.0/16"}, "usage: ncp pg user-add"},
		{[]string{"pg", "user-add", "x", "app_rw", "cidr=10.0.0.1", "password=-"}, "cidr 는 접속 허용 CIDR 다"},
		{[]string{"pg", "user-set", "x", "app_rw", "replication=yes"}, "replication 는 on 또는 off 다: 'yes'"},
	} {
		execute(t, nil, tc.args...).wantErr(t, tc.want)
	}

	t.Setenv("NCP_REGION", "USWN")
	execute(t, nil, "nks", "list").wantErr(t, "NKS 미지원 리전 'USWN'")
}

// 비밀번호는 argv 로 받지 않고, 어떤 거부 문장에도 실리지 않는다. 전부 API 왕복 전에 끝난다.
func TestPGPasswordNeverEchoed(t *testing.T) {
	isolate(t)
	withKeys(t)
	for _, tc := range []struct {
		args  []string
		stdin string
		want  string
	}{
		{[]string{"pg", "user-add", "x", "app_rw", "cidr=10.0.0.0/16", "password=Hunter2!pw"}, "", "비밀번호는 argv 로 받지 않는다"},
		{[]string{"pg", "user-add", "x", "app_rw", "cidr=10.0.0.0/16", "Hunter2!pw"}, "", "4번째 인자는 cidr= password=- replication= 중 하나다"},
		{[]string{"pg", "user-set", "x", "app_rw", "secret=Hunter2!pw"}, "", "3번째 인자는"},
		{[]string{"pg", "user-set", "x", "app_rw", "password=-"}, "Hunter2pw\n", "비밀번호는 영문·숫자·특수문자를"},
		{[]string{"pg", "user-set", "x", "app_rw", "password=-"}, "Hunter2!pw/\n", "비밀번호는 영문·숫자·특수문자를"},
		{[]string{"pg", "user-set", "x", "app_rw", "password=-"}, "Hunter2! pw\n", "비밀번호는 영문·숫자·특수문자를"},
		{[]string{"pg", "user-set", "x", "app_rw", "password=-"}, "H2!pw\n", "(길이 5)"},
		{[]string{"pg", "user-set", "x", "app_rw", "password=-"}, "Hunter2!pw-and-more-xx\n", "(길이 22)"},
		{[]string{"pg", "user-set", "x", "app_rw", "password=-"}, "Hunter2!app_rw\n", "비밀번호에 사용자 이름이 들어 있다"},
	} {
		r := execute(t, strings.NewReader(tc.stdin), tc.args...)
		r.wantErr(t, tc.want)
		pw := strings.TrimSuffix(tc.stdin, "\n")
		if pw == "" {
			pw = "Hunter2!pw"
		}
		if strings.Contains(r.err.Error(), pw) || strings.Contains(r.stdout+r.stderr, pw) {
			t.Errorf("%v: 비밀번호가 출력에 남았다: %s", tc.args, r.err)
		}
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
