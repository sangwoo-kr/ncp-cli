package cmd

import (
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sangwoo-kr/ncp-cli/internal/api"
)

func newNKS(app *App) *cobra.Command {
	nks := func() *api.NKS { return api.NewNKS(app.client, app.region) }

	// ref 를 받는 커맨드는 min 0 이다. 인자가 없을 때의 메시지("cluster name 또는 uuid 가 필요하다")는
	// ResolveCluster 가 낸다.
	resolved := func(c *cobra.Command, args []string) (map[string]any, error) {
		return nks().ResolveCluster(c.Context(), arg(args, 0))
	}

	// 클러스터 뒤의 ref 가 '' 면 클러스터를 해석하기 전에 거른다 — `"$VAR"` 가 비면 '' 가 들어온다.
	refLeaf := func(s spec, run runFunc) *cobra.Command {
		return leaf(s, func(c *cobra.Command, args []string) error {
			if slices.Contains(args[1:], "") {
				return fmt.Errorf("usage: ncp %s", s.line)
			}
			return run(c, args)
		})
	}

	return service("nks", "Kubernetes Service — 클러스터·노드풀·addon·접근 설정 조회, 노드풀 노드 수 변경",
		leaf(spec{line: "nks list", describe: "클러스터 목록", min: 0, max: 0},
			func(c *cobra.Command, _ []string) error {
				clusters, err := nks().Clusters(c.Context())
				if err != nil {
					return err
				}
				return app.emit(c, clusters, func(w io.Writer) { renderNKSList(w, clusters, app.region) })
			}),

		leaf(spec{line: "nks get <name|uuid>", describe: "클러스터 상세 — 네트워크·인증·노드풀 요약 포함", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				cluster, err := resolved(c, args)
				if err != nil {
					return err
				}
				return app.emit(c, cluster, func(w io.Writer) { renderNKSCluster(w, cluster) })
			}),

		leaf(spec{line: "nks nodepools <name|uuid>", describe: "노드풀 목록 — 스펙·오토스케일·label·taint", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				cluster, err := resolved(c, args)
				if err != nil {
					return err
				}
				pools, err := nks().NodePools(c.Context(), cluster)
				if err != nil {
					return err
				}
				return app.emit(c, pools, func(w io.Writer) { renderNKSNodePools(w, pools) })
			}),

		leaf(spec{line: "nks nodes <name|uuid>", describe: "워커 노드 목록 — 상태·IP·스펙", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				cluster, err := resolved(c, args)
				if err != nil {
					return err
				}
				nodes, err := nks().Nodes(c.Context(), api.Str(cluster, "uuid"))
				if err != nil {
					return err
				}
				return app.emit(c, nodes, func(w io.Writer) { renderNKSNodes(w, nodes) })
			}),

		leaf(spec{line: "nks addons <name|uuid>", describe: "설치된 addon 목록 — 버전·상태·최신 버전", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				cluster, err := resolved(c, args)
				if err != nil {
					return err
				}
				addons, err := nks().Addons(c.Context(), api.Str(cluster, "uuid"))
				if err != nil {
					return err
				}
				return app.emit(c, addons, func(w io.Writer) { renderNKSAddons(w, addons) })
			}),

		refLeaf(spec{line: "nks addon <name|uuid> <addonName|uuid>", describe: "설치된 addon 상세 — Helm values 재정의 포함", min: 2, max: 2},
			func(c *cobra.Command, args []string) error {
				cluster, err := resolved(c, args)
				if err != nil {
					return err
				}
				addon, err := nks().Addon(c.Context(), api.Str(cluster, "uuid"), args[1])
				if err != nil {
					return err
				}
				return app.emit(c, addon, func(w io.Writer) { renderNKSAddon(w, addon) })
			}),

		leaf(spec{line: "nks access-entries <name|uuid>", describe: "IAM 액세스 목록 — 주체 NRN·정책·그룹", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				cluster, err := resolved(c, args)
				if err != nil {
					return err
				}
				entries, err := nks().AccessEntries(c.Context(), api.Str(cluster, "uuid"))
				if err != nil {
					return err
				}
				return app.emit(c, entries, func(w io.Writer) { renderNKSAccessEntries(w, entries) })
			}),

		refLeaf(spec{line: "nks access-entry <name|uuid> <entryUuid>", describe: "IAM 액세스 상세", min: 2, max: 2},
			func(c *cobra.Command, args []string) error {
				cluster, err := resolved(c, args)
				if err != nil {
					return err
				}
				entry, err := nks().AccessEntry(c.Context(), api.Str(cluster, "uuid"), args[1])
				if err != nil {
					return err
				}
				return app.emit(c, entry, func(w io.Writer) { renderNKSAccessEntries(w, []map[string]any{entry}) })
			}),

		leaf(spec{line: "nks ipacl <name|uuid>", describe: "API 엔드포인트 IP ACL — 기본 동작과 항목", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				cluster, err := resolved(c, args)
				if err != nil {
					return err
				}
				acl, err := nks().IPACL(c.Context(), api.Str(cluster, "uuid"))
				if err != nil {
					return err
				}
				return app.emit(c, acl, func(w io.Writer) { renderNKSIPACL(w, acl) })
			}),

		leaf(spec{line: "nks oidc <name|uuid>", describe: "OIDC 인증 설정", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				cluster, err := resolved(c, args)
				if err != nil {
					return err
				}
				oidc, err := nks().OIDC(c.Context(), api.Str(cluster, "uuid"))
				if err != nil {
					return err
				}
				return app.emit(c, oidc, func(w io.Writer) { renderNKSOIDC(w, oidc) })
			}),

		// 문서는 IAM 인증(2022-02-13 이후 생성) 클러스터에서 "조회할 수 없다"고 하지만, 실측으로는
		// 200 과 함께 users 섹션이 빠진 뼈대(CA·서버 주소·컨텍스트)가 온다. kubectl 인증까지
		// 하려면 ncp-iam-authenticator 로 user 를 채워야 한다.
		leaf(spec{line: "nks kubeconfig <name|uuid>", describe: "kubeconfig 원문 출력 — IAM 인증 클러스터는 users 없는 뼈대만 온다", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				cluster, err := resolved(c, args)
				if err != nil {
					return err
				}
				svc := nks()
				kc, err := svc.Kubeconfig(c.Context(), api.Str(cluster, "uuid"))
				if err != nil {
					return err
				}
				// stdout 은 `> kubeconfig.yaml` 리다이렉트용으로 원문만 내보내고, 안내는 stderr 로 분리한다.
				if err := app.emit(c, kc, func(w io.Writer) { fmt.Fprintln(w, kc) }); err != nil {
					return err
				}
				if warning := kubeconfigWarning(kc); warning != "" {
					fmt.Fprintf(c.ErrOrStderr(), "%s (%s)\n", warning, svc.AuthGuide())
				}
				return nil
			}),

		leaf(spec{line: "nks versions [XEN|KVM]", describe: "클러스터를 생성할 수 있는 k8s 버전 목록", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				versions, err := nks().Versions(c.Context(), arg(args, 0))
				if err != nil {
					return err
				}
				return app.emit(c, versions, func(w io.Writer) { renderNKSVersions(w, versions) })
			}),

		leaf(spec{line: "nks images [XEN|KVM]", describe: "노드 서버 이미지 목록 — value 가 specs 의 softwareCode", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				images, err := nks().ServerImages(c.Context(), arg(args, 0))
				if err != nil {
					return err
				}
				return app.emit(c, images, func(w io.Writer) { renderNKSImages(w, images) })
			}),

		leaf(spec{line: "nks specs <softwareCode> <zoneCode>", describe: "이미지·존에서 고를 수 있는 노드 서버 스펙", min: 2, max: 2},
			func(c *cobra.Command, args []string) error {
				specs, err := nks().ServerSpecs(c.Context(), args[0], args[1])
				if err != nil {
					return err
				}
				return app.emit(c, specs, func(w io.Writer) { renderNKSSpecs(w, specs) })
			}),

		refLeaf(spec{
			line:     "nks scale <name|uuid> <pool|instanceNo> <count|min..max>",
			describe: "노드풀 노드 수 변경 — count 는 오토스케일을 끄고 고정, min..max 는 오토스케일",
			min:      3, max: 3,
		}, func(c *cobra.Command, args []string) error {
			u, err := parseNodePoolScale(args[2])
			if err != nil {
				return err
			}
			svc := nks()
			cluster, err := svc.ResolveCluster(c.Context(), args[0])
			if err != nil {
				return err
			}
			pools, err := svc.NodePools(c.Context(), cluster)
			if err != nil {
				return err
			}
			pool, err := api.ResolveNodePool(args[1], pools)
			if err != nil {
				return err
			}
			res := nodePoolScaleResult{
				UUID: api.Str(cluster, "uuid"), InstanceNo: api.Str(pool, "instanceNo"), Name: api.Str(pool, "name"),
				NodeCount: u.NodeCount, Autoscale: u.Autoscale,
			}
			if err := svc.UpdateNodePool(c.Context(), res.UUID, res.InstanceNo, u); err != nil {
				return err
			}
			return app.emit(c, res, func(w io.Writer) {
				fmt.Fprintf(w, "%s (instanceNo=%s): nodes=%s autoscale=%s -> %s\n",
					res.Name, res.InstanceNo, dash(pool, "nodeCount"), autoscaleSummary(pool), scaleSummary(u))
			})
		}),
	)
}

var usersSection = regexp.MustCompile(`(?m)^users:`)

// kubeconfigWarning 은 users 섹션이 없을 때만 문장을 준다. stdout 은 원문 전용이라 이 안내는
// stderr 로 나가야 하고, 조건은 최상위 `users:` 섹션의 유무다. 안내 문서는 사이트마다 달라
// 호출 지점이 NKS.AuthGuide 를 괄호로 붙인다.
func kubeconfigWarning(kubeconfig string) string {
	if usersSection.MatchString(kubeconfig) {
		return ""
	}
	return "주의: users 섹션 없음 — IAM 인증 클러스터는 ncp-iam-authenticator 로 user 를 구성한다"
}

func renderNKSList(w io.Writer, clusters []map[string]any, region string) {
	if len(clusters) == 0 {
		fmt.Fprintf(w, "(region %s 에 클러스터 없음)\n", region)
		return
	}
	for _, c := range clusters {
		fmt.Fprintf(w, "%s [%s] k8s=%s nodes=%s %s %s uuid=%s\n",
			api.Str(c, "name"), api.Str(c, "status"), api.Str(c, "k8sVersion"), api.Str(c, "nodeCount"),
			api.Str(c, "hypervisorCode"), api.Str(c, "zoneCode"), api.Str(c, "uuid"))
	}
}

func renderNKSCluster(w io.Writer, c map[string]any) {
	r := rows{w: w, width: 16}
	regional := ""
	if api.Bool(c, "isRegional") {
		regional = " (regional)"
	}

	r.put("name", api.Str(c, "name"))
	r.put("uuid", api.Str(c, "uuid"))
	r.put("status", api.Str(c, "status"))
	r.put("k8sVersion", api.Str(c, "k8sVersion"))
	r.put("hypervisor", api.Str(c, "hypervisorCode"))
	r.putf("capacity", "%s (nodes %s/%s)", api.Str(c, "capacity"), api.Str(c, "nodeCount"), api.Str(c, "nodeMaxCount"))
	r.put("endpoint", api.Str(c, "endpoint"))
	r.putf("region/zone", "%s %s%s", api.Str(c, "regionCode"), api.Str(c, "zoneCode"), regional)
	r.putf("vpc", "%s vpcNo=%s", api.Str(c, "vpcName"), api.Str(c, "vpcNo"))
	r.put("subnets", joinOrDash(api.StrList(c, "subnetNoList")))
	r.put("lb private", joinOrDash(api.StrList(c, "lbPrivateSubnetNoList")))
	r.put("lb public", joinOrDash(api.StrList(c, "lbPublicSubnetNoList")))
	r.put("cni", dash(c, "kubeNetworkPlugin"))
	r.put("publicNetwork", yn(api.Bool(c, "publicNetwork")))
	r.putf("auth", "%s iamAuth=%s", dash(c, "authType"), yn(api.Bool(c, "iamAuth")))
	r.put("returnProtect", yn(api.Bool(c, "returnProtection")))
	r.put("auditLog", yn(api.Bool(c, "log", "audit")))
	r.put("loginKey", dash(c, "loginKeyName"))
	r.put("created", api.Str(c, "createdAt"))
	r.put("updated", api.Str(c, "updatedAt"))
	for _, p := range api.Objs(c, "nodePool") {
		r.putf("nodePool", "%s [%s] nodes=%s autoscale=%s",
			api.Str(p, "name"), api.Str(p, "status"), api.Str(p, "nodeCount"), autoscaleSummary(p))
	}
}

func renderNKSNodePools(w io.Writer, pools []map[string]any) {
	if len(pools) == 0 {
		fmt.Fprintln(w, "(노드풀 없음)")
		return
	}
	for _, p := range pools {
		// 스펙 코드는 하이퍼바이저에 따라 다른 필드로 온다 — KVM 은 serverSpecCode, XEN 은 productCode.
		spec := api.Str(p, "serverSpecCode")
		if api.At(p, "serverSpecCode") == nil {
			spec = api.Str(p, "productCode")
		}
		fmt.Fprintf(w, "%s [%s] k8s=%s nodes=%s spec=%s storage=%sGB zone=%s autoscale=%s instanceNo=%s\n",
			api.Str(p, "name"), api.Str(p, "status"), api.Str(p, "k8sVersion"), dash(p, "nodeCount"),
			spec, api.Str(p, "storageSize"), dash(p, "zoneCode"), autoscaleSummary(p), api.Str(p, "instanceNo"))
		for _, l := range api.Objs(p, "labels") {
			fmt.Fprintf(w, "  label %s=%s\n", api.Str(l, "key"), api.Str(l, "value"))
		}
		for _, t := range api.Objs(p, "taints") {
			fmt.Fprintf(w, "  taint %s=%s:%s\n", api.Str(t, "key"), api.Str(t, "value"), api.Str(t, "effect"))
		}
	}
}

func renderNKSNodes(w io.Writer, nodes []map[string]any) {
	if len(nodes) == 0 {
		fmt.Fprintln(w, "(워커 노드 없음)")
		return
	}
	for _, n := range nodes {
		pub := ""
		if p := api.Str(n, "publicIp"); p != "" {
			pub = " pub=" + p
		}
		fmt.Fprintf(w, "%s [%s/%s] %s%s pool=%s %s id=%s\n",
			api.Str(n, "name"), api.Str(n, "statusCode"), api.Str(n, "k8sStatus"),
			api.Str(n, "privateIp"), pub, api.Str(n, "nodePoolName"),
			api.Str(n, "serverSpec"), api.Str(n, "id"))
	}
}

func renderNKSVersions(w io.Writer, versions []map[string]any) {
	for _, v := range versions {
		fmt.Fprintf(w, "%-18s%s\n", api.Str(v, "value"), api.Str(v, "label"))
	}
}

type nodePoolScaleResult struct {
	UUID       string                `json:"uuid"`
	InstanceNo string                `json:"instanceNo"`
	Name       string                `json:"name"`
	NodeCount  *int                  `json:"nodeCount,omitempty"`
	Autoscale  api.NodePoolAutoscale `json:"autoscale"`
}

// 오토스케일 상한 250 과 하한 1 은 문서의 바디 표 값이다. 고정 노드 수는 문서에 범위가 없어
// 1 이상만 막는다 — 0 은 노드풀을 비우는 값이라 이 커맨드로 보내지 않는다.
func parseNodePoolScale(s string) (api.NodePoolUpdate, error) {
	if lo, hi, ok := strings.Cut(s, ".."); ok {
		minN, err1 := strconv.Atoi(lo)
		maxN, err2 := strconv.Atoi(hi)
		if err1 != nil || err2 != nil || minN < 1 || maxN > 250 || minN > maxN {
			return api.NodePoolUpdate{}, fmt.Errorf("오토스케일 범위는 1 <= min <= max <= 250 이다: '%s'", s)
		}
		return api.NodePoolUpdate{Autoscale: api.NodePoolAutoscale{Enabled: true, Max: maxN, Min: minN}}, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return api.NodePoolUpdate{}, fmt.Errorf("노드 수는 1 이상의 정수, 오토스케일은 min..max 다: '%s'", s)
	}
	return api.NodePoolUpdate{NodeCount: &n}, nil
}

func scaleSummary(u api.NodePoolUpdate) string {
	if u.Autoscale.Enabled {
		return fmt.Sprintf("autoscale=%d..%d", u.Autoscale.Min, u.Autoscale.Max)
	}
	return fmt.Sprintf("nodes=%d autoscale=off", *u.NodeCount)
}

func renderNKSAddons(w io.Writer, addons []map[string]any) {
	if len(addons) == 0 {
		fmt.Fprintln(w, "(설치된 addon 없음)")
		return
	}
	for _, a := range addons {
		fmt.Fprintf(w, "%s [%s] version=%s latest=%s category=%s uuid=%s\n",
			api.Str(a, "addonName"), api.Str(a, "status"), api.Str(a, "version"),
			orDash(api.Str(a, "latestVersion")), api.Str(a, "category"), api.Str(a, "uuid"))
		if m := api.Str(a, "message"); m != "" {
			fmt.Fprintf(w, "  message %s\n", printable(m))
		}
	}
}

func renderNKSAddon(w io.Writer, a map[string]any) {
	r := rows{w: w, width: 13}
	r.put("name", api.Str(a, "addonName"))
	r.put("displayName", api.Str(a, "displayName"))
	r.put("uuid", api.Str(a, "uuid"))
	r.put("status", api.Str(a, "status"))
	if m := api.Str(a, "message"); m != "" {
		r.put("message", printable(m))
	}
	r.put("version", api.Str(a, "version"))
	r.put("latest", orDash(api.Str(a, "latestVersion")))
	r.put("category", api.Str(a, "category"))
	r.put("k8sVersion", api.Str(a, "k8sVersion"))
	r.put("values", printable(api.Str(a, "configurationValues")))
	r.put("created", api.Str(a, "createdAt"))
	r.put("updated", api.Str(a, "updatedAt"))
}

func renderNKSAccessEntries(w io.Writer, entries []map[string]any) {
	if len(entries) == 0 {
		fmt.Fprintln(w, "(IAM 액세스 없음)")
		return
	}
	for _, e := range entries {
		fmt.Fprintf(w, "%s uuid=%s groups=%s\n",
			api.Str(e, "entry"), api.Str(e, "uuid"), joinOrDash(api.StrList(e, "groups")))
		for _, p := range api.Objs(e, "policies") {
			ns := ""
			if list := api.StrList(p, "namespaces"); len(list) > 0 {
				ns = " namespaces=" + strings.Join(list, ",")
			}
			fmt.Fprintf(w, "  policy %s scope=%s%s\n", api.Str(p, "type"), api.Str(p, "scope"), ns)
		}
	}
}

func renderNKSIPACL(w io.Writer, acl map[string]any) {
	fmt.Fprintf(w, "default %s\n", api.Str(acl, "defaultAction"))
	entries := api.Objs(acl, "entries")
	if len(entries) == 0 {
		fmt.Fprintln(w, "  (항목 없음)")
		return
	}
	for _, e := range entries {
		line := fmt.Sprintf("  %-6s %-18s %s", api.Str(e, "action"), api.Str(e, "address"), printable(api.Str(e, "comment")))
		fmt.Fprintln(w, strings.TrimRight(line, " "))
	}
}

func renderNKSOIDC(w io.Writer, o map[string]any) {
	if !api.Bool(o, "status") {
		fmt.Fprintln(w, "OIDC 비활성")
		return
	}
	r := rows{w: w, width: 15}
	r.put("issuerURL", api.Str(o, "issuerURL"))
	r.put("clientId", api.Str(o, "clientId"))
	r.put("usernameClaim", orDash(api.Str(o, "usernameClaim")))
	r.put("usernamePrefix", orDash(api.Str(o, "usernamePrefix")))
	r.put("groupsClaim", orDash(api.Str(o, "groupsClaim")))
	r.put("groupsPrefix", orDash(api.Str(o, "groupsPrefix")))
	r.put("requiredClaim", orDash(api.Str(o, "requiredClaim")))
}

func renderNKSImages(w io.Writer, images []map[string]any) {
	for _, i := range images {
		fmt.Fprintf(w, "%-24s%s\n", api.Str(i, "label"), api.Str(i, "value"))
	}
}

// 틀린 softwareCode 는 에러가 아니라 빈 배열로 온다.
func renderNKSSpecs(w io.Writer, specs []map[string]any) {
	if len(specs) == 0 {
		fmt.Fprintln(w, "(스펙 없음 — softwareCode 는 'ncp nks images' 의 value 를 '|' 뒤까지 그대로 쓴다)")
		return
	}
	for _, s := range specs {
		fmt.Fprintf(w, "%s  %s\n", api.Str(s, "value"), api.Str(s, "label"))
	}
}

func autoscaleSummary(p map[string]any) string {
	a := api.Obj(p, "autoscale")
	if a == nil || !api.Bool(a, "enabled") {
		return "off"
	}
	return api.Str(a, "min") + ".." + api.Str(a, "max")
}
