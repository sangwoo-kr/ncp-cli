package cmd

import (
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/sangwoo-kr/ncp-cli/internal/api"
)

func newEdge(app *App) *cobra.Command {
	edge := func() *api.Edge { return api.NewEdge(app.client) }

	// start / stop / rm 은 전부 "엣지 아이디 배열을 바디로 받아 boolean 을 준다" 형태다.
	bulk := func(s spec, op api.EdgeBulkOp, verb string) *cobra.Command {
		return leaf(s, func(c *cobra.Command, refs []string) error {
			// 빈 ref('' 등)는 목록을 조회하기 전에 거른다 — `ncp edge stop "$NAME"` 에서 NAME
			// 미설정이면 '' 가 들어온다. 목록까지 가면 API 왕복 후에야 실패한다.
			for _, r := range refs {
				if r == "" {
					return fmt.Errorf("usage: ncp %s", s.line)
				}
			}
			ids, err := edgeIDsFor(refs, func() ([]map[string]any, error) {
				return edge().AllEdges(c.Context(), "")
			})
			if err != nil {
				return err
			}

			result, err := edge().Bulk(c.Context(), op, ids)
			if err != nil {
				return err
			}
			return app.emit(c, edgeBulkResult{Edges: ids, Result: result}, func(w io.Writer) {
				fmt.Fprintf(w, "%s 요청됨: %s\n", verb, joinInts(ids))
				fmt.Fprintln(w, "상태 확인: ncp edge status <name|id>")
			})
		})
	}

	return service("edge", "Global Edge — 엣지 조회·통계·퍼지·서명 URL·기동/정지",
		leaf(spec{line: "edge profiles", describe: "프로필 목록 — 엣지 목록 조회의 진입점", min: 0, max: 0},
			func(c *cobra.Command, _ []string) error {
				profiles, err := edge().Profiles(c.Context())
				if err != nil {
					return err
				}
				return app.emit(c, profiles, func(w io.Writer) { renderProfiles(w, profiles) })
			}),

		leaf(spec{line: "edge list [profile]", describe: "엣지 목록 — 프로필 생략 시 전체 프로필을 훑는다", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				profileRef := arg(args, 0)
				edges, err := edge().AllEdges(c.Context(), profileRef)
				if err != nil {
					return err
				}
				return app.emit(c, edges, func(w io.Writer) { renderEdgeList(w, edges, profileRef) })
			}),

		leaf(spec{line: "edge get <name|id>", describe: "엣지 상세 — 오리진·캐시 키·엣지 인증 설정", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				id, err := edge().ResolveID(c.Context(), arg(args, 0))
				if err != nil {
					return err
				}
				d, err := edge().Get(c.Context(), id)
				if err != nil {
					return err
				}
				return app.emit(c, api.WithoutTokenKey(d), func(w io.Writer) { renderEdge(w, d) })
			}),

		leaf(spec{line: "edge status <name|id>", describe: "엣지 상태 한 줄 (RUNNING / STOPPED / ...)", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				id, err := edge().ResolveID(c.Context(), arg(args, 0))
				if err != nil {
					return err
				}
				status, err := edge().Status(c.Context(), id)
				if err != nil {
					return err
				}
				return app.emit(c, status, func(w io.Writer) { fmt.Fprintln(w, api.AsStr(status)) })
			}),

		leaf(spec{line: "edge certs", describe: "프로비저닝된 인증서 목록 — 상태·도메인·TLS·만료일", min: 0, max: 0},
			func(c *cobra.Command, _ []string) error {
				certs, err := edge().Certificates(c.Context())
				if err != nil {
					return err
				}
				return app.emit(c, certs, func(w io.Writer) { renderEdgeCerts(w, certs) })
			}),

		leaf(spec{line: "edge cert <slotId>", describe: "인증서 상세 — SAN·일련 번호·연결된 엣지", min: 1, max: 1},
			func(c *cobra.Command, args []string) error {
				if !api.LooksLikeEdgeID(args[0]) {
					return fmt.Errorf("slotId 는 숫자다: '%s' — 'ncp edge certs' 로 확인", args[0])
				}
				d, err := edge().Certificate(c.Context(), args[0])
				if err != nil {
					return err
				}
				return app.emit(c, d, func(w io.Writer) { renderEdgeCert(w, d) })
			}),

		leaf(spec{line: "edge sign <name|id> <acl> [seconds]", describe: "서명 URL 토큰 발급 (기본 1시간) — GLOBAL_EDGE_SECRET_KEY 필요", min: 2, max: 3},
			func(c *cobra.Command, args []string) error { return runEdgeSign(app, c, args) }),

		leaf(spec{line: "edge stats <name|id> [from] [to]", describe: "요청·트래픽·오프로드·응답코드 통계 — 기본 최근 24h, 시각은 ISO 8601 또는 24h·7d", min: 0, max: 3},
			func(c *cobra.Command, args []string) error {
				now := time.Now()
				start, end, err := timeWindow(arg(args, 1), arg(args, 2), "24h", now)
				if err != nil {
					return err
				}
				dateFrom, dateTo, err := api.EdgeStatsWindow(start, end, now)
				if err != nil {
					return err
				}
				id, profileID, err := edge().ResolveWithProfile(c.Context(), arg(args, 0))
				if err != nil {
					return err
				}
				st, err := edge().Stats(c.Context(), profileID, id, dateFrom, dateTo)
				if err != nil {
					return err
				}
				return app.emit(c, st, func(w io.Writer) { renderEdgeStats(w, st) })
			}),

		leaf(spec{line: "edge purge <name|id> [target...]", describe: "캐시 퍼지 — 대상 없으면 전체. 유형은 대상 형식에서 판별한다", min: 0, max: -1},
			func(c *cobra.Command, args []string) error {
				raw, err := edge().ResolveID(c.Context(), arg(args, 0))
				if err != nil {
					return err
				}
				// edgeId 는 Long 이다 — 문자열로 보내지 않는다.
				id, err := strconv.ParseInt(raw, 10, 64)
				if err != nil {
					return fmt.Errorf("edgeId 가 숫자가 아니다: '%s'", raw)
				}
				targets := args[min(1, len(args)):]
				purgeType, err := api.InferPurgeType(targets)
				if err != nil {
					return err
				}
				requestIDs, err := edge().Purge(c.Context(), id, purgeType, targets)
				if err != nil {
					return err
				}
				if requestIDs == nil {
					requestIDs = []any{}
				}
				res := edgePurgeResult{EdgeID: id, PurgeType: purgeType, PurgeRequestID: requestIDs}
				return app.emit(c, res, func(w io.Writer) { renderPurge(w, res) })
			}),

		leaf(spec{line: "edge purge-status <purgeRequestId>", describe: "퍼지 진행 상태 (READY / RUNNING / SUCCESS / FAILURE)", min: 1, max: 1},
			func(c *cobra.Command, args []string) error {
				d, err := edge().PurgeStatus(c.Context(), args[0])
				if err != nil {
					return err
				}
				return app.emit(c, d, func(w io.Writer) { renderPurgeStatus(w, d) })
			}),

		bulk(spec{line: "edge start <name|id>...", describe: "정지된 엣지 재시작", min: 1, max: -1}, api.EdgeStart, "재시작"),
		bulk(spec{line: "edge stop <name|id>...", describe: "운영 중인 엣지 정지 — 서비스가 끊긴다", min: 1, max: -1}, api.EdgeStop, "정지"),
		bulk(spec{line: "edge rm <name|id>...", describe: "엣지 삭제 (정지 상태만 가능) — 되돌릴 수 없다", min: 1, max: -1}, api.EdgeDelete, "삭제"),
	)
}

func runEdgeSign(app *App, c *cobra.Command, args []string) error {
	acl := args[1]
	seconds := "3600"
	if len(args) > 2 {
		seconds = args[2]
	}
	window, err := strconv.Atoi(seconds)
	if err != nil || window <= 0 {
		return fmt.Errorf("seconds 는 양의 정수여야 한다: '%s'", seconds)
	}

	key, err := app.cfg.Require("GLOBAL_EDGE_SECRET_KEY")
	if err != nil {
		return err
	}

	edge := api.NewEdge(app.client)
	id, err := edge.ResolveID(c.Context(), args[0])
	if err != nil {
		return err
	}
	d, err := edge.Get(c.Context(), id)
	if err != nil {
		return err
	}

	res, warnings, err := planEdgeSign(d, key, acl, window, time.Now())
	if err != nil {
		return err
	}
	for _, msg := range warnings {
		fmt.Fprintln(c.ErrOrStderr(), msg)
	}
	return app.emit(c, res, func(w io.Writer) { renderEdgeSign(w, res) })
}

// planEdgeSign 은 조회한 엣지 설정과 입력으로 발급 결과와 경고를 계산한다. HTTP 와 분리해
// 두면 키 대조·tokenName 기본값·경고 조건을 네트워크 없이 검사할 수 있다.
func planEdgeSign(d map[string]any, key, acl string, window int, now time.Time) (edgeSignResult, []string, error) {
	auth := api.Obj(d, "cachingConfig", "edgeAuth")

	// 엣지에 설정된 키와 다른 키로 서명하면 전량 403 인데, 알고리즘이 틀렸을 때와 증상이 같아
	// 원인을 가리기 어렵다. 조회 응답이 tokenKey 를 평문으로 주므로 발급 전에 갈라낸다.
	// 값 자체는 어디에도 출력하지 않는다.
	// hex 는 대소문자 무관하게 같은 키 바이트다 — 소문자로 맞춰 비교해야 같은 키를 오거부하지 않는다.
	if tk := api.Str(auth, "tokenKey"); tk != "" && !strings.EqualFold(tk, key) {
		return edgeSignResult{}, nil, errors.New("GLOBAL_EDGE_SECRET_KEY 가 이 엣지의 Token Key 와 다르다 — 발급해도 403 이 된다")
	}

	// st 를 넣지 않는다. st 의 뜻은 "이 시각 전에는 무효" 인데 지금 쓰라고 발급하는 URL 에는
	// 쓸 데가 없고, 넣으면 엣지 시계가 발급 서버보다 몇 초 느릴 때 "너무 이르다" 로 거부된다.
	exp := now.Unix() + int64(window)
	token, err := api.SignToken(key, exp, []string{acl}, 0)
	if err != nil {
		return edgeSignResult{}, nil, err
	}

	tokenName := api.Str(auth, "tokenName")
	if tokenName == "" {
		tokenName = "token"
	}

	var warnings []string
	if !api.Bool(auth, "enabled") {
		warnings = append(warnings, "경고: 이 엣지는 edgeAuth 가 꺼져 있다 — 토큰을 붙여도 검증되지 않는다")
	} else if t := api.Str(auth, "type"); t != "SIGNED_URL" {
		warnings = append(warnings, fmt.Sprintf("경고: 이 엣지의 인증 유형은 %s 다 — 이 토큰은 SIGNED_URL 용이다", t))
	}
	// tokenName 은 엣지에 설정된 이름과 정확히 같아야 한다. 설정 전이면 임시값을 쓰는 셈이라
	// 나중에 엣지에 다른 이름을 넣으면 조용히 안 맞는다.
	if api.Str(auth, "tokenName") == "" {
		warnings = append(warnings, fmt.Sprintf("경고: 엣지에 tokenName 이 없어 '%s' 을 가정했다", tokenName))
	}

	domain := api.Str(d, "distributionConfig", "serviceDomain", "domainName")
	res := edgeSignResult{
		Expires:   time.Unix(exp, 0).UTC().Format("2006-01-02T15:04:05.000Z"),
		ExpiresIn: window, ACL: acl, TokenName: tokenName, Token: token, Domain: domain,
	}
	// 와일드카드 ACL 로는 요청 가능한 URL 이 만들어지지 않는다. 사람 출력은 자리표시를 끼워
	// 형태를 보여주지만, 페이로드에는 그대로 쓸 수 있는 URL 만 싣는다.
	if domain != "" && !strings.Contains(acl, "*") {
		res.URL = fmt.Sprintf("https://%s%s?%s=%s", domain, acl, tokenName, token)
	}
	return res, warnings, nil
}

func renderEdgeSign(w io.Writer, res edgeSignResult) {
	fmt.Fprintf(w, "expires   %s (%ds)\n", res.Expires, res.ExpiresIn)
	fmt.Fprintf(w, "acl       %s\n", res.ACL)
	fmt.Fprintf(w, "%s%s%s\n", res.TokenName, strings.Repeat(" ", max(1, 10-len(res.TokenName))), res.Token)
	if res.Domain != "" {
		path := res.ACL
		if strings.Contains(path, "*") {
			path = strings.ReplaceAll(path, "*", "<file>")
		}
		fmt.Fprintf(w, "\n  https://%s%s?%s=%s\n", res.Domain, path, res.TokenName, res.Token)
	}
}

type edgeBulkResult struct {
	Edges  []int64 `json:"edges"`
	Result any     `json:"result"`
}

type edgePurgeResult struct {
	EdgeID         int64  `json:"edgeId"`
	PurgeType      string `json:"purgeType"`
	PurgeRequestID []any  `json:"purgeRequestId"`
}

type edgeSignResult struct {
	Expires   string `json:"expires"`
	ExpiresIn int    `json:"expiresIn"`
	ACL       string `json:"acl"`
	TokenName string `json:"tokenName"`
	Token     string `json:"token"`
	Domain    string `json:"domain,omitempty"`
	URL       string `json:"url,omitempty"`
}

// edgeIDsFor 는 ref 목록을 edgeId 로 바꾼다. 이름 ref 가 하나라도 있으면 엣지 목록을 **한 번만**
// 조회한다 — ref 마다 다시 훑으면 요청이 배로 늘어난다.
func edgeIDsFor(refs []string, list func() ([]map[string]any, error)) ([]int64, error) {
	var edges []map[string]any
	for _, ref := range refs {
		if !api.LooksLikeEdgeID(ref) {
			var err error
			if edges, err = list(); err != nil {
				return nil, err
			}
			break
		}
	}

	ids := make([]int64, 0, len(refs))
	for _, ref := range refs {
		raw := ref
		if !api.LooksLikeEdgeID(ref) {
			var err error
			if raw, err = api.PickEdgeID(edges, ref); err != nil {
				return nil, err
			}
		}
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("edgeId 가 숫자가 아니다: '%s'", raw)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func renderPurge(w io.Writer, res edgePurgeResult) {
	fmt.Fprintf(w, "%s 퍼지 요청됨 — purgeRequestId=%s\n", res.PurgeType, joinAny(res.PurgeRequestID))
	// 글로벌 리전에서 URL 외 유형은 약 40분까지 걸린다고 문서가 명시한다. 끝난 줄 알고
	// 검증하러 갔다가 옛 콘텐츠를 보는 것을 막는다.
	if res.PurgeType != "URL" {
		fmt.Fprintln(w, "URL 단위가 아니면 글로벌 리전에서 40분까지 걸릴 수 있다")
	}
	fmt.Fprintln(w, "진행 확인: ncp edge purge-status <purgeRequestId>")
}

func joinInts(ids []int64) string {
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, strconv.FormatInt(id, 10))
	}
	return strings.Join(parts, ", ")
}

func joinAny(vs []any) string {
	parts := make([]string, 0, len(vs))
	for _, v := range vs {
		parts = append(parts, api.AsStr(v))
	}
	return strings.Join(parts, ", ")
}

func renderProfiles(w io.Writer, profiles []map[string]any) {
	if len(profiles) == 0 {
		fmt.Fprintln(w, "(프로필 없음)")
		return
	}
	for _, p := range profiles {
		fmt.Fprintf(w, "%s id=%s\n", api.Str(p, "profileName"), api.Str(p, "id"))
	}
}

func renderEdgeList(w io.Writer, edges []map[string]any, profileRef string) {
	if len(edges) == 0 {
		if profileRef != "" {
			fmt.Fprintf(w, "(profile %s 에 엣지 없음)\n", profileRef)
		} else {
			fmt.Fprintln(w, "(엣지 없음)")
		}
		return
	}
	for _, e := range edges {
		fmt.Fprintf(w, "%s [%s] %s id=%s profile=%s\n",
			api.Str(e, "edgeName"), api.Str(e, "statusType"), api.Str(e, "serviceRegionType"),
			api.Str(e, "id"), api.Str(e, "profileName"))
		fmt.Fprintf(w, "  %s ← %s\n", api.Str(e, "domainName"), api.Str(e, "originalCopyDomain"))
	}
}

func renderEdge(w io.Writer, d map[string]any) {
	r := rows{w: w, width: 16}

	r.put("name", api.Str(d, "edgeName"))
	r.put("profileId", api.Str(d, "profileId"))

	dist := api.Obj(d, "distributionConfig")
	domain := api.Obj(dist, "serviceDomain")
	r.put("region", api.Str(dist, "regionType"))
	r.put("protocol", api.Str(dist, "protocolType"))
	r.putf("domain", "%s (%s)", dash(domain, "domainName"), dash(domain, "domainType"))
	if api.Truthy(domain, "cname") {
		r.put("cname", api.Str(domain, "cname"))
	}
	if cert := api.Obj(domain, "certificate"); cert != nil {
		r.putf("certificate", "%s exp=%s", api.Str(cert, "name"), api.Str(cert, "expiryDate"))
	}

	origin := api.Obj(d, "originalCopyConfig")
	loc := api.Obj(origin, "originalCopyLocation")
	// OBJECT_STORAGE 면 bucketName, 나머지 유형은 customLocation 으로 온다.
	where := "-"
	if api.At(loc, "bucketName") != nil {
		where = api.Str(loc, "bucketName")
	} else if api.At(loc, "customLocation") != nil {
		where = api.Str(loc, "customLocation")
	}
	region := ""
	if api.Truthy(loc, "region") {
		region = " (" + api.Str(loc, "region") + ")"
	}
	r.putf("origin", "%s %s%s", dash(loc, "type"), where, region)
	r.putf("origin proto", "%s:%s", dash(origin, "originalCopyProtocol", "type"), dash(origin, "originalCopyProtocol", "port"))
	r.put("host header", dash(origin, "forwardHostHeader", "type"))
	if api.Truthy(origin, "originalCopyPath") {
		r.put("origin path", api.Str(origin, "originalCopyPath"))
	}

	cache := api.Obj(d, "cachingConfig")
	def := api.Obj(cache, "defaultCaching")
	rev := api.Obj(def, "cacheRevalidateConfig")
	ageType := ""
	if api.Truthy(rev, "ageType") {
		ageType = " " + api.Str(rev, "ageType")
	}
	r.putf("caching", "%s %s%s", dash(def, "ruleDefinitionType"), dash(rev, "age"), ageType)
	r.put("cache key qs", dash(cache, "cacheKeyIgnoreQueryString", "type"))
	r.put("cache key host", dash(cache, "cacheKeyHostname"))

	auth := api.Obj(cache, "edgeAuth")
	if api.Bool(auth, "enabled") {
		r.putf("edgeAuth", "%s token=%s", api.Str(auth, "type"), dash(auth, "tokenName"))
	} else {
		r.put("edgeAuth", "disabled")
	}

	ac := api.Obj(d, "accessControl")
	var policies []string
	if n := len(api.Arr(ac, "ipPolicies")); n > 0 {
		policies = append(policies, fmt.Sprintf("ip=%d", n))
	}
	if geo := api.StrList(ac, "geoPolicies"); len(geo) > 0 {
		policies = append(policies, "geo="+strings.Join(geo, ","))
	}
	if n := len(api.Arr(ac, "refererPolicies")); n > 0 {
		policies = append(policies, fmt.Sprintf("referer=%d", n))
	}
	if len(policies) > 0 {
		r.putf("accessControl", "%s %s", api.Str(ac, "type"), strings.Join(policies, " "))
	} else {
		r.put("accessControl", "없음")
	}

	logging := "꺼짐"
	if api.Bool(d, "distributionConfig", "edgeLogging", "enabled") {
		logging = "켜짐"
	}
	r.put("logging", logging)
}

func renderEdgeCerts(w io.Writer, certs []map[string]any) {
	if len(certs) == 0 {
		fmt.Fprintln(w, "(인증서 없음)")
		return
	}
	for _, c := range certs {
		fmt.Fprintf(w, "%s [%s] %s region=%s tls=%s exp=%s slotId=%s\n",
			api.Str(c, "certificateName"), api.Str(c, "provisionStatus"), api.Str(c, "commonName"),
			api.Str(c, "serviceRegion"), api.Str(c, "tlsVersion"), api.Str(c, "expirationDate"), api.Str(c, "slotId"))
	}
}

func renderEdgeCert(w io.Writer, d map[string]any) {
	r := rows{w: w, width: 13}
	r.put("slotId", api.Str(d, "slotId"))
	for _, c := range api.Objs(d, "certificates") {
		r.putf("certificate", "%s %s region=%s exp=%s", api.Str(c, "cmCertificateName"), api.Str(c, "commonName"),
			api.Str(c, "serviceRegion"), api.Str(c, "expirationDate"))
		if san := api.StrList(c, "sanDomains"); len(san) > 0 {
			r.put("  san", strings.Join(san, ", "))
		}
		r.put("  serial", dash(c, "serialNumber"))
	}
	edges := api.Objs(d, "linkedEdges", "content")
	if len(edges) == 0 {
		r.put("edges", "없음")
		return
	}
	for _, e := range edges {
		r.putf("edge", "%s [%s] %s profile=%s", api.Str(e, "edgeName"), api.Str(e, "edgeStatus"),
			api.Str(e, "serviceDomain"), api.Str(e, "profileName"))
	}
}

func renderPurgeStatus(w io.Writer, d map[string]any) {
	r := rows{w: w, width: 12}
	r.put("status", api.Str(d, "status"))
	r.put("type", api.Str(d, "purgeType"))
	r.put("domain", api.Str(d, "serviceDomain"))
	r.put("requested", api.Str(d, "requestDateTime"))
	// 대상은 유형에 따라 다른 필드로 온다 — DIRECTORY 는 targetDirectory, 나머지는 targetFileList.
	target := ""
	switch {
	case api.At(d, "targetDirectory") != nil:
		target = api.Str(d, "targetDirectory")
	case api.At(d, "targetFileList") != nil:
		target = strings.Join(api.StrList(d, "targetFileList"), ", ")
	default:
		target = api.Str(d, "targetFileListString")
	}
	if target != "" {
		r.put("target", target)
	}
	r.put("source", api.Str(d, "purgeRequestSource"))
}

// renderEdgeStats — 집계 주기는 기간에 따라 서버가 정한다(24h 는 300초, 7일 이상은 3600초였다).
// offload 는 문서상 구간별 평균이라 합계로 계산한 비율과 다르다(7일 조회에서 67.8% 대 97.9%).
func renderEdgeStats(w io.Writer, st map[string]any) {
	r := rows{w: w, width: 10}
	h := api.Obj(st, "hitsTotal")
	b := api.Obj(st, "bytesTotal")
	count := func(m map[string]any, path ...string) string {
		if api.At(m, path...) == nil {
			return "0"
		}
		return api.Str(m, path...)
	}

	r.putf("period", "%s .. %s (%ss 간격, %d구간)",
		api.Str(st, "dateFrom"), api.Str(st, "dateTo"), api.Str(st, "interval"), len(api.Arr(st, "statistics")))
	r.putf("requests", "edge=%s origin=%s shield=%s error=%s offload avg=%s",
		count(h, "edgeHits", "value"), count(h, "originHits", "value"),
		count(h, "originShieldHits", "value"), count(h, "errorHits", "value"), pct(api.Num(h, "offload", "value")))
	r.putf("traffic", "edge=%s origin=%s shield=%s offload avg=%s",
		formatBytes(api.Num(b, "edgeBytes", "value")), formatBytes(api.Num(b, "originBytes", "value")),
		formatBytes(api.Num(b, "originShieldBytes", "value")), pct(api.Num(b, "offload", "value")))
	peak := ""
	if api.Truthy(b, "edgeBps", "max") {
		peak = " (" + api.Str(b, "edgeBps", "maxDate") + ")"
	}
	r.putf("bandwidth", "edge avg=%s peak=%s%s",
		formatBps(api.Num(b, "edgeBps", "value")), formatBps(api.Num(b, "edgeBps", "max")), peak)

	var codes []string
	for _, seg := range api.Objs(st, "responseSegments") {
		codes = append(codes, api.Str(seg, "responseCode")+"="+api.Str(seg, "edgeHits"))
	}
	if len(codes) > 0 {
		r.put("status", strings.Join(codes, " ")+" (edge 응답 수)")
	}
}

func formatBytes(n float64) string {
	return scaleUnits(n, 1024, []string{"B", "KiB", "MiB", "GiB", "TiB"})
}

func formatBps(n float64) string {
	return scaleUnits(n, 1000, []string{"bps", "kbps", "Mbps", "Gbps"})
}

func scaleUnits(v, base float64, units []string) string {
	i := 0
	for v >= base && i < len(units)-1 {
		v /= base
		i++
	}
	if i == 0 {
		return strconv.FormatFloat(math.Round(v), 'f', 0, 64) + " " + units[0]
	}
	return strconv.FormatFloat(v, 'f', 1, 64) + " " + units[i]
}

func pct(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) + "%" }
