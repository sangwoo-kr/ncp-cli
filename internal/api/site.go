// 사이트(민간·공공)별 사실의 유일한 소유자. host·리전 표·Functions 프로토콜·서비스 유무가 전부
// 여기 있다. 서비스 파일은 c.site 를 읽기만 하고 사이트 이름으로 분기하지 않는다. 새 사이트는
// sites 에 profile 한 벌을 더하는 일이다.

package api

import (
	"fmt"
	"strings"
)

// Site 는 키가 속한 NCP 사이트다. 패키지 밖에서는 ParseSite 만 Site 를 만들 수 있어 표에 없는
// 사이트를 지어낼 수 없다. zero value 는 NewClient 가 거부한다.
type Site struct{ p *siteProfile }

// ParseSite 는 NCLOUD_SITE 값을 받는다. 빈 문자열은 public 이다. 모르는 값(오타, 아직 없는 fin)은
// 네트워크 전에 에러다 — 공공 키를 민간 host 로 보내면 401 이 나고 원인이 안 보인다.
func ParseSite(name string) (Site, error) {
	if name == "" {
		name = defaultSite
	}
	for _, s := range sites {
		if s.p.name == name {
			return s, nil
		}
	}
	return Site{}, fmt.Errorf("NCLOUD_SITE '%s' 미지원 — 지원: %s", name, strings.Join(SiteNames(), ", "))
}

// SiteNames 는 sites 순서 그대로다 — usage 와 ParseSite 에러가 같은 목록을 쓴다.
func SiteNames() []string {
	names := make([]string, len(sites))
	for i, s := range sites {
		names[i] = s.p.name
	}
	return names
}

type siteProfile struct {
	name string

	// 에러를 돌려주지 않는 생성자(NewVPC·NewEdge …)의 host 다. 모든 사이트가 전부 채운다.
	apigw apigwHosts

	// NKS 는 리전이 host 가 아니라 URI path 에 박힌다. KR 만 무표기라 규칙으로 유추할 수 없다.
	nksBase regionTable[string]
	// kubeconfig 경고의 괄호 안 — ncp-iam-authenticator 안내 문서
	nksAuthGuide string
	// Cloud Log Analytics URI 의 리전 세그먼트(`/api/{r}-v1`). 소문자로 대조하고 에러 문장은 입력
	// 원문을 찍으므로 regionTable 이 아니다.
	logsRegions   []string
	objectStorage regionTable[objectStorageRegion]
	functions     functionsProfile
	// Secret Manager 기본 엔드포인트. "" 은 이 사이트에 없다는 뜻이고, 그때는
	// NCP_SECRETMANAGER_ENDPOINT 를 줘도 거부한다.
	secretManager string
	// SENS 메일 API 의 base path. "" 은 이 사이트의 SENS 에 메일이 없다는 뜻이다 — 프로젝트 API 는 있다.
	sensMail string
}

type apigwHosts struct {
	ncloud, billing, insight, logs, subAccount, nks, edge, tracer, sens string
}

// scope 는 SigV4 credential scope 의 리전 이름이다. NCP 가 검증하지 않는다고 문서에 적혀 있지만
// 도메인과 짝을 맞춰 둔다.
type objectStorageRegion struct{ scope, endpoint string }

type functionsProfile struct {
	hosts regionTable[string]
	base  string
	// "" 이면 platform 파라미터를 보내지 않는다.
	platform string
	// 계정 플랫폼이 이 사이트의 Cloud Functions 와 맞지 않을 때 서버가 주는 `invalid platform type`
	// 에 붙일 원인이다. 서버 문장은 "Please try again later." 라 재시도를 부른다.
	platformNote string
}

// target 은 query("a=1&b=2", 앞 구분자 없음)를 platform 과 이어 pathWithQuery 를 만든다. '?' 와 '&'
// 는 여기서만 정한다 — platform 없는 사이트에서 `/api/v2/x&timeout=` 이 나가지 않게 한다.
func (p functionsProfile) target(path, query string) string {
	var params []string
	if p.platform != "" {
		params = append(params, "platform="+p.platform)
	}
	if query != "" {
		params = append(params, query)
	}
	if len(params) == 0 {
		return p.base + path
	}
	return p.base + path + "?" + strings.Join(params, "&")
}

type regionEntry[T any] struct {
	code string
	v    T
}

// regionTable 은 순서 있는 표 하나에서 조회와 에러의 지원 목록을 함께 낸다. 미지원 리전은
// 404·DNS 실패로 죽기 전에 여기서 걸러 어느 축이 틀렸는지 보이게 한다.
type regionTable[T any] []regionEntry[T]

func (t regionTable[T]) pick(service, region string) (T, error) {
	codes := make([]string, len(t))
	for i, e := range t {
		if e.code == region {
			return e.v, nil
		}
		codes[i] = e.code
	}
	var zero T
	return zero, fmt.Errorf("%s 미지원 리전 '%s' — 지원: %s", service, region, strings.Join(codes, ", "))
}

func (p *siteProfile) absent(service string) error {
	return fmt.Errorf("%s 는 %s 사이트에 없다 (NCLOUD_SITE=%s)", service, p.name, p.name)
}

// ParseSite("") 가 고르는 사이트. 행 순서가 아니라 이름으로 고른다.
const defaultSite = "public"

const govNcloud = "https://ncloud.apigw.gov-ntruss.com"

// sites 가 사이트 목록의 유일한 원본이다.
var sites = []Site{
	{&siteProfile{
		name: "public",
		apigw: apigwHosts{
			ncloud:     "https://ncloud.apigw.ntruss.com",
			billing:    "https://billingapi.apigw.ntruss.com",
			insight:    "https://cw.apigw.ntruss.com",
			logs:       "https://cloudloganalytics.apigw.ntruss.com",
			subAccount: "https://subaccount.apigw.ntruss.com",
			nks:        "https://nks.apigw.ntruss.com",
			edge:       "https://edge.apigw.ntruss.com",
			tracer:     "https://cloudactivitytracer.apigw.ntruss.com",
			sens:       "https://sens.apigw.ntruss.com",
		},
		nksBase:      regionTable[string]{{"KR", "/vnks/v2"}, {"SGN", "/vnks/sgn-v2"}, {"JPN", "/vnks/jpn-v2"}},
		nksAuthGuide: "https://guide.ncloud-docs.com/docs/k8s-iam-auth-kubeconfig",
		logsRegions:  []string{"kr", "sgn", "jpn", "uswn", "den"},
		// 일본만 도메인이 ncpstorage.com 이다.
		objectStorage: regionTable[objectStorageRegion]{
			{"KR", objectStorageRegion{"kr-standard", "https://kr.object.ncloudstorage.com"}},
			{"USWN", objectStorageRegion{"us-standard", "https://us.object.ncloudstorage.com"}},
			{"SGN", objectStorageRegion{"sg-standard", "https://sg.object.ncloudstorage.com"}},
			{"JPN", objectStorageRegion{"jp-standard", "https://jp.object.ncpstorage.com"}},
			{"DEN", objectStorageRegion{"de-standard", "https://de.object.ncloudstorage.com"}},
		},
		// 리전이 host 에 박힌다. 같은 host 에 v2.0(`/api/v2`)과 v2.1(`/ncf/api/v2`) 두 벌이 있고 v2.1 만 쓴다.
		functions: functionsProfile{
			hosts: regionTable[string]{
				{"KR", "https://cloudfunctions.apigw.ntruss.com"},
				{"SGN", "https://sg-cloudfunctions.apigw.ntruss.com"},
				{"JPN", "https://jp-cloudfunctions.apigw.ntruss.com"},
			},
			base:     "/ncf/api/v2",
			platform: "vpc",
		},
		// KR 리전은 시크릿을 암호화한 KMS 키의 격리 타입에 따라 엔드포인트가 갈린다. 신규 시크릿은
		// 전역 키를 선택할 수 없으므로 격리 키(`ocapi-kr`)가 기본이다. 전역 키로 만든 레거시 시크릿이
		// 있으면 NCP_SECRETMANAGER_ENDPOINT 로 `https://secretmanager.apigw.ntruss.com` 을 준다.
		secretManager: "https://ocapi-kr.ncloud.com/secretmanager",
		sensMail:      "/mail/v2",
	}},
	{&siteProfile{
		name: "gov",
		apigw: apigwHosts{
			ncloud:     govNcloud,
			billing:    "https://billingapi.apigw.gov-ntruss.com",
			insight:    "https://cw.apigw.gov-ntruss.com",
			logs:       "https://cloudloganalytics.apigw.gov-ntruss.com",
			subAccount: "https://subaccount.apigw.gov-ntruss.com",
			nks:        "https://nks.apigw.gov-ntruss.com",
			edge:       "https://edge.apigw.gov-ntruss.com",
			tracer:     "https://cloudactivitytracer.apigw.gov-ntruss.com",
			sens:       "https://sens.apigw.gov-ntruss.com",
		},
		nksBase: regionTable[string]{{"KR", "/vnks/v2"}, {"KRS", "/vnks/krs-v2"}},
		// 공공 안내 문서는 ncp-iam-authenticator 에 NCLOUD_API_GW 로 공공 게이트웨이를 주라고 한다.
		nksAuthGuide: "https://guide-gov.ncloud-docs.com/docs/k8s-iam-auth-kubeconfig, export NCLOUD_API_GW=" + govNcloud,
		logsRegions:  []string{"kr", "krs"},
		objectStorage: regionTable[objectStorageRegion]{
			{"KR", objectStorageRegion{"gov-standard", "https://kr.object.gov-ncloudstorage.com"}},
			{"KRS", objectStorageRegion{"gov2-standard", "https://krs.object.gov-ncloudstorage.com"}},
		},
		// host 하나에 리전 구분이 없고 v2.0(`/api/v2`)만 있다. 문서의 리전은 수도권(KR)뿐이라 KRS 는
		// 열지 않는다. 플랫폼은 Classic 뿐이라 VPC 계정은 platform 값과 무관하게 422 를 받는다(실호출).
		functions: functionsProfile{
			hosts:        regionTable[string]{{"KR", "https://cloudfunctions.apigw.gov-ntruss.com"}},
			base:         "/api/v2",
			platformNote: "공공 Cloud Functions 는 Classic 플랫폼 전용이다 — Classic 을 쓰지 않는 계정은 이용할 수 없다",
		},
	}},
}
