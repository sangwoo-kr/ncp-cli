package cmd

import (
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sangwoo-kr/ncp-cli/internal/api"
)

func newServer(app *App) *cobra.Command {
	vs := func() *api.VServer { return api.NewVServer(app.client, app.region) }

	return service("server", "서버(VPC) · NIC 조회 · 기동/정지/재시작 · 반납 보호 · 이름 변경 — NKS 워커 노드도 서버로 보인다",
		leaf(spec{line: "server list", describe: "서버 목록 — 상태·스펙·IP·반납 보호", min: 0, max: 0},
			func(c *cobra.Command, _ []string) error {
				servers, err := vs().Servers(c.Context())
				if err != nil {
					return err
				}
				return app.emit(c, servers, func(w io.Writer) { renderServerList(w, servers, app.region) })
			}),

		leaf(spec{line: "server get <name|serverInstanceNo>", describe: "서버 상세와 NIC", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				sv, err := vs().ResolveServer(c.Context(), arg(args, 0))
				if err != nil {
					return err
				}
				return app.emit(c, sv, func(w io.Writer) { renderServer(w, sv) })
			}),

		leaf(spec{line: "server nics [serverInstanceNo|name]", describe: "NIC 목록 — IP·subnet·ACG·인스턴스 (서버가 아닌 인스턴스 포함)", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				instanceNo := ""
				if ref := arg(args, 0); ref != "" {
					no, err := vs().ResolveServerNo(c.Context(), ref)
					if err != nil {
						return err
					}
					instanceNo = no
				}
				nics, err := vs().NICs(c.Context(), instanceNo)
				if err != nil {
					return err
				}
				return app.emit(c, nics, func(w io.Writer) { renderNICs(w, nics) })
			}),

		leaf(spec{line: "server nic <name|networkInterfaceNo>", describe: "NIC 상세 — MAC·보조 IP·ACG", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				nic, err := vs().ResolveNIC(c.Context(), arg(args, 0))
				if err != nil {
					return err
				}
				return app.emit(c, nic, func(w io.Writer) { renderNIC(w, nic) })
			}),

		leaf(spec{line: "server login-keys", describe: "로그인 키 목록 — 이름·핑거프린트", min: 0, max: 0},
			func(c *cobra.Command, _ []string) error {
				keys, err := vs().LoginKeys(c.Context())
				if err != nil {
					return err
				}
				return app.emit(c, keys, func(w io.Writer) { renderLoginKeys(w, keys, app.region) })
			}),

		leaf(spec{line: "server zones [regionCode]", describe: "존 목록", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				region := app.region
				if r := arg(args, 0); r != "" {
					region = r
				}
				zones, err := api.NewVServer(app.client, region).Zones(c.Context())
				if err != nil {
					return err
				}
				return app.emit(c, zones, func(w io.Writer) { renderZones(w, zones, region) })
			}),

		leaf(spec{line: "server regions", describe: "리전 목록 — NCP_REGION 에 넣을 코드", min: 0, max: 0},
			func(c *cobra.Command, _ []string) error {
				regions, err := vs().Regions(c.Context())
				if err != nil {
					return err
				}
				return app.emit(c, regions, func(w io.Writer) { renderRegions(w, regions) })
			}),

		serverPower(app, spec{line: "server start <name|serverInstanceNo>...", describe: "정지된 서버 기동", min: 1, max: -1},
			api.ServerStart, "start", "기동"),
		serverPower(app, spec{line: "server stop <name|serverInstanceNo>...", describe: "서버 정지 — 서비스가 끊긴다", min: 1, max: -1},
			api.ServerStop, "stop", "정지"),
		serverPower(app, spec{line: "server reboot <name|serverInstanceNo>...", describe: "서버 재시작 — 서비스가 잠시 끊긴다", min: 1, max: -1},
			api.ServerReboot, "reboot", "재시작"),

		leaf(spec{line: "server protect <name|serverInstanceNo> <on|off>", describe: "반납 보호 설정·해제", min: 2, max: 2},
			func(c *cobra.Command, args []string) error {
				// 오타가 조용히 false(보호 해제)가 되지 않게 두 값만 받는다.
				var protect bool
				switch args[1] {
				case "on":
					protect = true
				case "off":
				default:
					return fmt.Errorf("반납 보호는 on 또는 off 다: '%s'", args[1])
				}
				no, err := resolveOneServer(c, vs(), args[0], "server protect <name|serverInstanceNo> <on|off>")
				if err != nil {
					return err
				}
				if err := vs().SetProtectTermination(c.Context(), no, protect); err != nil {
					return err
				}
				res := serverProtectResult{ServerInstanceNo: no, IsProtectServerTermination: protect}
				return app.emit(c, res, func(w io.Writer) {
					fmt.Fprintf(w, "반납 보호 %s — serverInstanceNo=%s\n", args[1], no)
				})
			}),

		leaf(spec{line: "server rename <name|serverInstanceNo> <newName>", describe: "서버 이름 변경", min: 2, max: 2},
			func(c *cobra.Command, args []string) error {
				if !serverNamePattern.MatchString(args[1]) {
					return fmt.Errorf("서버 이름은 영문 소문자로 시작하는 소문자·숫자·'-' 3~40자이고 끝은 소문자 또는 숫자다: '%s'", args[1])
				}
				no, err := resolveOneServer(c, vs(), args[0], "server rename <name|serverInstanceNo> <newName>")
				if err != nil {
					return err
				}
				if err := vs().RenameServer(c.Context(), no, args[1]); err != nil {
					return err
				}
				res := serverRenameResult{ServerInstanceNo: no, ServerName: args[1]}
				return app.emit(c, res, func(w io.Writer) {
					fmt.Fprintf(w, "이름 변경됨: %s — serverInstanceNo=%s\n", res.ServerName, no)
				})
			}),
	)
}

// Windows 서버의 15자 상한은 OS 를 알아야 판정할 수 있어 API 에 맡긴다.
var serverNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,38}[a-z0-9]$`)

// resolveOneServer — 빈 ref 를 목록 조회 전에 거른다. `ncp server protect "$NAME" on` 에서 NAME
// 미설정이면 빈 문자열이 들어온다.
func resolveOneServer(c *cobra.Command, vs *api.VServer, ref, line string) (string, error) {
	if ref == "" {
		return "", fmt.Errorf("usage: ncp %s", line)
	}
	return vs.ResolveServerNo(c.Context(), ref)
}

func serverPower(app *App, s spec, op api.ServerPowerOp, action, verb string) *cobra.Command {
	return leaf(s, func(c *cobra.Command, refs []string) error {
		for _, r := range refs {
			if r == "" {
				return fmt.Errorf("usage: ncp %s", s.line)
			}
		}
		vs := api.NewVServer(app.client, app.region)
		nos, err := vs.ResolveServerNos(c.Context(), refs)
		if err != nil {
			return err
		}
		servers, err := vs.Power(c.Context(), op, nos)
		if err != nil {
			return err
		}
		return app.emit(c, serverPowerResult{Action: action, ServerInstanceNoList: nos}, func(w io.Writer) {
			renderServerPower(w, verb, nos, servers)
		})
	})
}

type serverPowerResult struct {
	Action               string   `json:"action"`
	ServerInstanceNoList []string `json:"serverInstanceNoList"`
}

type serverProtectResult struct {
	ServerInstanceNo           string `json:"serverInstanceNo"`
	IsProtectServerTermination bool   `json:"isProtectServerTermination"`
}

type serverRenameResult struct {
	ServerInstanceNo string `json:"serverInstanceNo"`
	ServerName       string `json:"serverName"`
}

func renderServerPower(w io.Writer, verb string, nos []string, servers []map[string]any) {
	fmt.Fprintf(w, "%s 요청됨: %s\n", verb, strings.Join(nos, ", "))
	for _, sv := range servers {
		fmt.Fprintf(w, "  %s no=%s %s\n", api.Str(sv, "serverName"), api.Str(sv, "serverInstanceNo"),
			api.Str(sv, "serverInstanceStatusName"))
	}
	fmt.Fprintln(w, "상태 확인: ncp server get <name|serverInstanceNo>")
}

func renderServerList(w io.Writer, servers []map[string]any, region string) {
	if len(servers) == 0 {
		fmt.Fprintf(w, "(region %s 에 서버 없음)\n", region)
		return
	}
	for _, s := range servers {
		var ips []string
		for _, n := range api.Objs(s, "networkInterfaceList") {
			ips = append(ips, api.Str(n, "ip"))
		}
		fmt.Fprintf(w, "%s [%s] no=%s %s %s ip=%s pub=%s vpcNo=%s subnetNo=%s protect=%s\n",
			api.Str(s, "serverName"), api.Str(s, "serverInstanceStatus", "code"), api.Str(s, "serverInstanceNo"),
			api.Str(s, "zoneCode"), serverSpec(s), orDash(strings.Join(ips, ",")), orDash(api.Str(s, "publicIp")),
			api.Str(s, "vpcNo"), api.Str(s, "subnetNo"), yn(api.Bool(s, "isProtectServerTermination")))
	}
}

// 베어메탈은 serverSpecCode 가 없어(문서 응답 예시) 상품 코드로 대신한다.
func serverSpec(s map[string]any) string {
	if spec := api.Str(s, "serverSpecCode"); spec != "" {
		return spec
	}
	return api.Str(s, "serverProductCode")
}

func renderServer(w io.Writer, s map[string]any) {
	r := rows{w: w, width: 12}
	r.put("name", api.Str(s, "serverName"))
	r.put("no", api.Str(s, "serverInstanceNo"))
	r.putf("status", "%s [%s] op=%s", api.Str(s, "serverInstanceStatusName"),
		api.Str(s, "serverInstanceStatus", "code"), api.Str(s, "serverInstanceOperation", "code"))
	r.putf("spec", "%s vcpu=%s mem=%s", serverSpec(s), api.Str(s, "cpuCount"), size(s, "memorySize"))
	r.putf("image", "%s (%s)", api.Str(s, "serverImageProductCode"), api.Str(s, "platformType", "codeName"))
	r.putf("zone", "%s vpcNo=%s subnetNo=%s", api.Str(s, "zoneCode"), api.Str(s, "vpcNo"), api.Str(s, "subnetNo"))
	r.put("publicIp", orDash(api.Str(s, "publicIp")))
	r.put("loginKey", orDash(api.Str(s, "loginKeyName")))
	r.put("protect", yn(api.Bool(s, "isProtectServerTermination")))
	r.put("created", api.Str(s, "createDate"))
	r.put("uptime", api.Str(s, "uptime"))
	if d := api.Str(s, "serverDescription"); d != "" {
		r.put("description", d)
	}
	for _, n := range api.Objs(s, "networkInterfaceList") {
		r.putf("nic", "%s %s %s no=%s acg=%s", orDash(api.Str(n, "deviceName")), api.Str(n, "ip"),
			api.Str(n, "networkInterfaceName"), api.Str(n, "networkInterfaceNo"),
			orDash(strings.Join(api.StrList(n, "accessControlGroupNoList"), ",")))
	}
}

func renderNICs(w io.Writer, nics []map[string]any) {
	if len(nics) == 0 {
		fmt.Fprintln(w, "(NIC 없음)")
		return
	}
	for _, n := range nics {
		fmt.Fprintf(w, "%s no=%s %s %s [%s] subnetNo=%s acg=%s instanceNo=%s\n",
			api.Str(n, "networkInterfaceName"), api.Str(n, "networkInterfaceNo"), orDash(api.Str(n, "deviceName")), api.Str(n, "ip"),
			api.Str(n, "networkInterfaceStatus", "code"), api.Str(n, "subnetNo"),
			orDash(strings.Join(api.StrList(n, "accessControlGroupNoList"), ",")), orDash(api.Str(n, "instanceNo")))
	}
}

func renderNIC(w io.Writer, n map[string]any) {
	r := rows{w: w, width: 12}
	r.put("name", api.Str(n, "networkInterfaceName"))
	r.put("no", api.Str(n, "networkInterfaceNo"))
	r.put("status", api.Str(n, "networkInterfaceStatus", "code"))
	r.put("ip", api.Str(n, "ip"))
	r.put("secondaryIp", joinOrDash(api.StrList(n, "secondaryIpList")))
	r.put("mac", api.Str(n, "macAddress"))
	r.put("subnetNo", api.Str(n, "subnetNo"))
	r.put("device", orDash(api.Str(n, "deviceName")))
	r.put("instanceNo", orDash(api.Str(n, "instanceNo")))
	r.putf("default", "%s deleteOnTermination=%s", yn(api.Bool(n, "isDefault")), yn(api.Bool(n, "deleteOnTermination")))
	r.put("acg", joinOrDash(api.StrList(n, "accessControlGroupNoList")))
	if d := api.Str(n, "networkInterfaceDescription"); d != "" {
		r.put("description", d)
	}
}

func renderLoginKeys(w io.Writer, keys []map[string]any, region string) {
	if len(keys) == 0 {
		fmt.Fprintf(w, "(region %s 에 로그인 키 없음)\n", region)
		return
	}
	for _, k := range keys {
		fmt.Fprintf(w, "%s created=%s fingerprint=%s\n",
			api.Str(k, "keyName"), api.Str(k, "createDate"), api.Str(k, "fingerprint"))
	}
}

func renderZones(w io.Writer, zones []map[string]any, region string) {
	if len(zones) == 0 {
		fmt.Fprintf(w, "(region %s 에 존 없음)\n", region)
		return
	}
	for _, z := range zones {
		fmt.Fprintf(w, "%s %s %s\n", api.Str(z, "zoneCode"), api.Str(z, "regionCode"), api.Str(z, "zoneDescription"))
	}
}

func renderRegions(w io.Writer, regions []map[string]any) {
	for _, g := range regions {
		fmt.Fprintf(w, "%s %s\n", api.Str(g, "regionCode"), api.Str(g, "regionName"))
	}
}
