package api

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

var (
	publicSite = mustParseSite("public")
	govSite    = mustParseSite("gov")
)

func mustParseSite(name string) Site {
	s, err := ParseSite(name)
	if err != nil {
		panic(err)
	}
	return s
}

func TestParseSite(t *testing.T) {
	for in, want := range map[string]string{"": "public", "public": "public", "gov": "gov"} {
		s, err := ParseSite(in)
		if err != nil || s.p.name != want {
			t.Errorf("ParseSite(%q) = %v, %v; want %s", in, s.p, err, want)
		}
	}
	// 금융(fin)은 host 표가 없다. 대소문자도 Terraform 의 site 값처럼 소문자만 받는다.
	for _, bad := range []string{"fin", "GOV", "Public", " gov"} {
		_, err := ParseSite(bad)
		wantErr(t, err, "NCLOUD_SITE '"+bad+"' 미지원 — 지원: public, gov")
	}
}

func TestNewClientRequiresSite(t *testing.T) {
	_, err := NewClient(Site{}, "a", "b")
	wantErr(t, err, "site required")
}

// 비어도 되는 칸. 나머지 칸이 비면 그 사이트의 요청이 빈 host 나 빈 리전 표로 나간다.
var optionalSiteFields = map[string]bool{
	"secretManager":          true, // 사이트에 없는 서비스
	"sensMail":               true, // SENS 에 메일이 없는 사이트
	"functions.platform":     true, // platform 파라미터를 보내지 않는 사이트
	"functions.platformNote": true, // 플랫폼 불일치를 실측하지 못한 사이트
}

// 새 사이트나 새 필드는 이 검사에 자동으로 들어온다 — 칸을 빠뜨리면 여기서 실패한다.
func TestSiteProfilesComplete(t *testing.T) {
	for _, s := range sites {
		checkProfileField(t, s.p.name, "", reflect.ValueOf(*s.p))
	}
}

func checkProfileField(t *testing.T, site, path string, v reflect.Value) {
	t.Helper()
	switch v.Kind() {
	case reflect.String:
		s := v.String()
		if s == "" && !optionalSiteFields[path] {
			t.Errorf("%s: %s 가 비었다", site, path)
		}
		// host 끝의 '/' 는 요청 URL 에 '//' 를 만들어 서명 입력과 갈라진다.
		if strings.Contains(s, "://") && (!strings.HasPrefix(s, "https://") || strings.HasSuffix(s, "/")) {
			t.Errorf("%s: %s = %q — https:// 로 시작하고 '/' 로 끝나지 않아야 한다", site, path, s)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			checkProfileField(t, site, strings.TrimPrefix(path+"."+v.Type().Field(i).Name, "."), v.Field(i))
		}
	case reflect.Slice:
		if v.Len() == 0 {
			t.Errorf("%s: %s 가 비었다", site, path)
		}
		for i := range v.Len() {
			checkProfileField(t, site, path, v.Index(i))
		}
	default:
		t.Errorf("%s: %s 의 종류 %s 를 검사하지 않는다", site, path, v.Kind())
	}
}

// recorder 는 생성자가 사이트에서 고른 host 까지 포함한 전체 URL 을 적고 네트워크 전에 끊는다.
// harness 는 host 를 구조체로 덮으므로 이 축을 못 본다.
type recorder struct{ calls, auth []string }

var errRecorded = errors.New("recorded")

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	r.calls = append(r.calls, req.Method+" "+req.URL.String())
	r.auth = append(r.auth, req.Header.Get("Authorization"))
	return nil, errRecorded
}

func recordingClient(t *testing.T, site Site) (*Client, *recorder) {
	t.Helper()
	c, err := NewClient(site, "a", "b")
	if err != nil {
		t.Fatal(err)
	}
	rec := &recorder{}
	c.http = &http.Client{Transport: rec}
	return c, rec
}

// 서비스마다 첫 요청 하나를 보내는 호출. 응답이 오지 않으므로 그 요청에서 멈춘다.
var siteCalls = map[string]func(ctx context.Context, c *Client, region string) error{
	"vpc": func(ctx context.Context, c *Client, region string) error {
		_, err := NewVPC(c).ListWithSubnets(ctx, region)
		return err
	},
	"server": func(ctx context.Context, c *Client, region string) error {
		_, err := NewVServer(c, region).Servers(ctx)
		return err
	},
	"acg": func(ctx context.Context, c *Client, region string) error {
		_, err := NewVServer(c, region).ACGs(ctx, "")
		return err
	},
	"pg": func(ctx context.Context, c *Client, region string) error {
		_, err := NewPG(c, region).Instances(ctx)
		return err
	},
	"billing": func(ctx context.Context, c *Client, _ string) error {
		_, err := NewBilling(c).DemandCosts(ctx, "startMonth=202611&endMonth=202611")
		return err
	},
	"insight": func(ctx context.Context, c *Client, _ string) error {
		_, err := NewInsight(c).Products(ctx)
		return err
	},
	"logs": func(ctx context.Context, c *Client, region string) error {
		_, err := NewLogs(c, region).TotalCount(ctx)
		return err
	},
	"subaccount": func(ctx context.Context, c *Client, _ string) error {
		_, err := NewSubAccount(c).Accounts(ctx)
		return err
	},
	"edge": func(ctx context.Context, c *Client, _ string) error {
		_, err := NewEdge(c).Profiles(ctx)
		return err
	},
	"nks": func(ctx context.Context, c *Client, region string) error {
		_, err := NewNKS(c, region).Clusters(ctx)
		return err
	},
	"tracer": func(ctx context.Context, c *Client, _ string) error {
		_, err := NewTracer(c).Activities(ctx, TracerQuery{Size: TracerPageSize})
		return err
	},
	"sens": func(ctx context.Context, c *Client, _ string) error {
		_, err := NewSens(c).Projects(ctx)
		return err
	},
	"sens mail": func(ctx context.Context, c *Client, _ string) error {
		m, err := NewSensMail(c)
		if err != nil {
			return err
		}
		_, err = m.RequestStatus(ctx, "ncp:mail:kr:1:main", "r-1")
		return err
	},
	"functions": func(ctx context.Context, c *Client, region string) error {
		fn, err := NewFunctions(c, region)
		if err != nil {
			return err
		}
		_, err = fn.Packages(ctx)
		return err
	},
	"functions invoke": func(ctx context.Context, c *Client, region string) error {
		fn, err := NewFunctions(c, region)
		if err != nil {
			return err
		}
		_, err = fn.Invoke(ctx, ActionRef{Package: "-", Name: "run"}, nil)
		return err
	},
	"functions activations": func(ctx context.Context, c *Client, region string) error {
		fn, err := NewFunctions(c, region)
		if err != nil {
			return err
		}
		_, err = fn.Activations(ctx)
		return err
	},
	// Object Storage 는 자기 http.Client 를 만든다. 같은 recorder 를 끼운다.
	"object": func(ctx context.Context, c *Client, region string) error {
		s, err := NewObjectStorage(c, region)
		if err != nil {
			return err
		}
		s.http.Transport = c.http.Transport
		_, err = s.Buckets(ctx)
		return err
	},
	"secret": func(ctx context.Context, c *Client, _ string) error {
		s, err := NewSecret(c, "")
		if err != nil {
			return err
		}
		_, err = s.List(ctx)
		return err
	},
}

// 요청이 실제로 나가는 URL — host 는 사이트 표에서, 리전은 path 나 host 에서 갈린다.
func TestSiteRequestURLs(t *testing.T) {
	for _, tc := range []struct {
		call   string
		site   Site
		region string
		want   string
		// Object Storage 의 SigV4 credential scope 리전
		scope string
	}{
		{call: "vpc", site: publicSite, region: "KR",
			want: "GET https://ncloud.apigw.ntruss.com/vpc/v2/getVpcList?regionCode=KR&responseFormatType=json"},
		{call: "server", site: publicSite, region: "KR",
			want: "GET https://ncloud.apigw.ntruss.com/vserver/v2/getServerInstanceList?regionCode=KR&responseFormatType=json&pageNo=1&pageSize=1000"},
		{call: "acg", site: publicSite, region: "KR",
			want: "GET https://ncloud.apigw.ntruss.com/vserver/v2/getAccessControlGroupList?regionCode=KR&responseFormatType=json&pageNo=1&pageSize=1000"},
		{call: "pg", site: publicSite, region: "KR",
			want: "GET https://ncloud.apigw.ntruss.com/vpostgresql/v2/getCloudPostgresqlInstanceList?regionCode=KR&responseFormatType=json"},
		{call: "billing", site: publicSite,
			want: "GET https://billingapi.apigw.ntruss.com/billing/v1/cost/getDemandCostList?startMonth=202611&endMonth=202611&pageNo=1&pageSize=1000&responseFormatType=json"},
		{call: "insight", site: publicSite,
			want: "GET https://cw.apigw.ntruss.com/cw_fea/real/cw/api/schema/system/list"},
		{call: "logs", site: publicSite, region: "KR",
			want: "GET https://cloudloganalytics.apigw.ntruss.com/api/kr-v1/logs/count/total"},
		{call: "subaccount", site: publicSite,
			want: "GET https://subaccount.apigw.ntruss.com/api/v1/sub-accounts?page=0&size=100"},
		{call: "edge", site: publicSite,
			want: "GET https://edge.apigw.ntruss.com/api/v1/profiles"},
		{call: "nks", site: publicSite, region: "SGN",
			want: "GET https://nks.apigw.ntruss.com/vnks/sgn-v2/clusters"},
		{call: "tracer", site: publicSite,
			want: "POST https://cloudactivitytracer.apigw.ntruss.com/api/v1/activities"},
		{call: "tracer", site: govSite,
			want: "POST https://cloudactivitytracer.apigw.gov-ntruss.com/api/v1/activities"},
		{call: "sens", site: publicSite,
			want: "GET https://sens.apigw.ntruss.com/common/v2/projects?pageSize=100&pageIndex=0"},
		{call: "sens", site: govSite,
			want: "GET https://sens.apigw.gov-ntruss.com/common/v2/projects?pageSize=100&pageIndex=0"},
		{call: "sens mail", site: publicSite,
			want: "GET https://sens.apigw.ntruss.com/mail/v2/services/ncp:mail:kr:1:main/requests/r-1"},
		{call: "functions", site: publicSite, region: "JPN",
			want: "GET https://jp-cloudfunctions.apigw.ntruss.com/ncf/api/v2/packages?platform=vpc"},
		{call: "functions invoke", site: publicSite, region: "KR",
			want: "POST https://cloudfunctions.apigw.ntruss.com/ncf/api/v2/packages/-/actions/run?platform=vpc&timeout=25000"},
		{call: "functions activations", site: publicSite, region: "KR",
			want: "GET https://cloudfunctions.apigw.ntruss.com/ncf/api/v2/activations?platform=vpc&pageNo=1&pageSize=50"},
		{call: "functions", site: govSite, region: "KR",
			want: "GET https://cloudfunctions.apigw.gov-ntruss.com/api/v2/packages"},
		{call: "functions invoke", site: govSite, region: "KR",
			want: "POST https://cloudfunctions.apigw.gov-ntruss.com/api/v2/packages/-/actions/run?timeout=25000"},
		{call: "functions activations", site: govSite, region: "KR",
			want: "GET https://cloudfunctions.apigw.gov-ntruss.com/api/v2/activations?pageNo=1&pageSize=50"},
		{call: "object", site: publicSite, region: "KR",
			want: "GET https://kr.object.ncloudstorage.com/", scope: "kr-standard"},
		{call: "secret", site: publicSite,
			want: "GET https://ocapi-kr.ncloud.com/secretmanager/api/v1/secrets?pageNo=1"},

		{call: "vpc", site: govSite, region: "KRS",
			want: "GET https://ncloud.apigw.gov-ntruss.com/vpc/v2/getVpcList?regionCode=KRS&responseFormatType=json"},
		{call: "server", site: govSite, region: "KR",
			want: "GET https://ncloud.apigw.gov-ntruss.com/vserver/v2/getServerInstanceList?regionCode=KR&responseFormatType=json&pageNo=1&pageSize=1000"},
		{call: "acg", site: govSite, region: "KRS",
			want: "GET https://ncloud.apigw.gov-ntruss.com/vserver/v2/getAccessControlGroupList?regionCode=KRS&responseFormatType=json&pageNo=1&pageSize=1000"},
		{call: "pg", site: govSite, region: "KR",
			want: "GET https://ncloud.apigw.gov-ntruss.com/vpostgresql/v2/getCloudPostgresqlInstanceList?regionCode=KR&responseFormatType=json"},
		{call: "billing", site: govSite,
			want: "GET https://billingapi.apigw.gov-ntruss.com/billing/v1/cost/getDemandCostList?startMonth=202611&endMonth=202611&pageNo=1&pageSize=1000&responseFormatType=json"},
		{call: "insight", site: govSite,
			want: "GET https://cw.apigw.gov-ntruss.com/cw_fea/real/cw/api/schema/system/list"},
		{call: "logs", site: govSite, region: "KR",
			want: "GET https://cloudloganalytics.apigw.gov-ntruss.com/api/kr-v1/logs/count/total"},
		{call: "logs", site: govSite, region: "KRS",
			want: "GET https://cloudloganalytics.apigw.gov-ntruss.com/api/krs-v1/logs/count/total"},
		{call: "subaccount", site: govSite,
			want: "GET https://subaccount.apigw.gov-ntruss.com/api/v1/sub-accounts?page=0&size=100"},
		{call: "edge", site: govSite,
			want: "GET https://edge.apigw.gov-ntruss.com/api/v1/profiles"},
		{call: "nks", site: govSite, region: "KR",
			want: "GET https://nks.apigw.gov-ntruss.com/vnks/v2/clusters"},
		{call: "nks", site: govSite, region: "KRS",
			want: "GET https://nks.apigw.gov-ntruss.com/vnks/krs-v2/clusters"},
		{call: "object", site: govSite, region: "KR",
			want: "GET https://kr.object.gov-ncloudstorage.com/", scope: "gov-standard"},
		{call: "object", site: govSite, region: "KRS",
			want: "GET https://krs.object.gov-ncloudstorage.com/", scope: "gov2-standard"},
	} {
		t.Run(tc.call+"/"+tc.site.p.name+"/"+tc.region, func(t *testing.T) {
			c, rec := recordingClient(t, tc.site)
			if err := siteCalls[tc.call](t.Context(), c, tc.region); !errors.Is(err, errRecorded) {
				t.Fatalf("err = %v", err)
			}
			if len(rec.calls) != 1 || rec.calls[0] != tc.want {
				t.Fatalf("요청:\n  got  %q\n  want %q", rec.calls, tc.want)
			}
			if tc.scope != "" && !strings.Contains(rec.auth[0], "/"+tc.scope+"/s3/aws4_request") {
				t.Errorf("credential scope %q 가 Authorization 에 없다: %s", tc.scope, rec.auth[0])
			}
		})
	}
}

// 사이트에 없는 서비스·리전은 요청 없이 거부한다. 공공 키로 민간 host 나 없는 경로를 부르면
// 401·404 라 어느 축이 틀렸는지 안 보인다.
func TestGovRefusesBeforeRequest(t *testing.T) {
	ctx := t.Context()
	c, rec := recordingClient(t, govSite)
	for _, tc := range []struct{ call, region, want string }{
		{"secret", "", "Secret Manager 는 gov 사이트에 없다"},
		{"sens mail", "", "SENS 메일 API 는 gov 사이트에 없다"},
		{"functions", "KRS", "Cloud Functions 미지원 리전 'KRS' — 지원: KR"},
		{"nks", "SGN", "NKS 미지원 리전 'SGN' — 지원: KR, KRS"},
		{"logs", "SGN", "Cloud Log Analytics 미지원 리전 'SGN' — 지원: kr, krs"},
		{"object", "SGN", "Object Storage 미지원 리전 'SGN' — 지원: KR, KRS"},
	} {
		wantErr(t, siteCalls[tc.call](ctx, c, tc.region), tc.want)
	}
	// NCP_SECRETMANAGER_ENDPOINT 를 줘도 그 키로 통하는 엔드포인트는 없다.
	_, err := NewSecret(c, "https://ocapi-kr.ncloud.com/secretmanager")
	wantErr(t, err, "Secret Manager 는 gov 사이트에 없다")
	if len(rec.calls) != 0 {
		t.Fatalf("요청이 나갔다: %q", rec.calls)
	}

	// 같은 client 의 지원 리전은 요청이 나간다 — recorder 가 호출을 보고 있다.
	for _, call := range []string{"functions", "nks", "logs", "object"} {
		if err := siteCalls[call](ctx, c, "KR"); !errors.Is(err, errRecorded) {
			t.Fatalf("%s KR: err = %v", call, err)
		}
	}
	if len(rec.calls) != 4 {
		t.Fatalf("지원 리전 요청 %d개, 기대 4개: %q", len(rec.calls), rec.calls)
	}
}
