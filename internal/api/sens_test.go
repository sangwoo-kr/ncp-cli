package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

const (
	sensServiceID = "ncp:mail:kr:1:main"
	sensProjectID = "11111111-2222-4333-8444-555555555555"
)

func sensProject(extra map[string]any) map[string]any {
	p := map[string]any{
		"projectId": sensProjectID, "projectName": "main", "projectDesc": "old",
		"useSms": true, "useKkoBizMsg": false,
	}
	for k, v := range extra {
		p[k] = v
	}
	return p
}

// 응답에 전체 건수가 없다 — 꽉 찬 페이지 뒤에는 다음 페이지를 물어야 한다. pageIndex 는 0-base 다.
func TestSensProjectsPages(t *testing.T) {
	full := make([]any, sensProjectPageSize)
	for i := range full {
		full[i] = sensProject(nil)
	}
	h := newHarness(t, ok(full), ok([]any{sensProject(nil)}))
	got, err := h.sens().Projects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	h.wantTails("GET /common/v2/projects?pageSize=100&pageIndex=0", "GET /common/v2/projects?pageSize=100&pageIndex=1")
	if len(got) != sensProjectPageSize+1 {
		t.Errorf("%d개", len(got))
	}
}

// --json 이 null 이 아니라 [] 를 내야 한다.
func TestSensProjectsEmptyIsArray(t *testing.T) {
	h := newHarness(t, ok([]any{}))
	got, err := h.sens().Projects(t.Context())
	if err != nil || got == nil || len(got) != 0 {
		t.Errorf("got %#v, %v", got, err)
	}
}

func TestSensCreateProjectSendsOnlyGivenFields(t *testing.T) {
	h := newHarness(t, ok(sensProject(nil)), ok(sensProject(nil)))
	on, off, desc := true, false, "R&D"
	if _, err := h.sens().CreateProject(t.Context(), "main", SensProjectSettings{}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sens().CreateProject(t.Context(), "main", SensProjectSettings{Desc: &desc, SMS: &off, Mail: &on}); err != nil {
		t.Fatal(err)
	}
	h.wantTails("POST /common/v2/projects", "POST /common/v2/projects")
	h.wantBody(0, `{"projectName":"main"}`)
	h.wantBody(1, `{"projectName":"main","projectDesc":"R&D","useSms":false,"useMail":true}`)
}

// PUT 은 빠진 사용 여부를 false 로 되돌린다 — 설명만 바꿔도 현재 값을 전부 실어야 한다.
func TestSensUpdateProjectKeepsCurrentFlags(t *testing.T) {
	desc := "new"
	for _, tc := range []struct {
		name string
		cur  map[string]any
		want string
	}{
		{"useMail 이 응답에 있다", map[string]any{"useMail": true},
			`{"projectDesc":"new","useKkoBizMsg":false,"useSms":true,"useMail":true}`},
		{"useMail 이 응답에 없다", nil,
			`{"projectDesc":"new","useKkoBizMsg":false,"useSms":true}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, ok(sensProject(tc.cur)), ok(sensProject(tc.cur)))
			if _, err := h.sens().UpdateProject(t.Context(), sensProjectID, &SensProjectSettings{Desc: &desc}); err != nil {
				t.Fatal(err)
			}
			h.wantTails("GET /common/v2/projects/"+sensProjectID, "PUT /common/v2/projects/"+sensProjectID)
			h.wantBody(1, tc.want)
		})
	}

	// 현재 값을 모르면 보내지 않는다.
	h := newHarness(t, ok(map[string]any{"projectId": sensProjectID, "useKkoBizMsg": true}))
	_, err := h.sens().UpdateProject(t.Context(), sensProjectID, &SensProjectSettings{Desc: &desc})
	wantErr(t, err, "현재 useSms 를 읽을 수 없어")
}

func TestSensDeleteProjectAcceptsNoContent(t *testing.T) {
	h := newHarness(t, rawStub(http.StatusNoContent, ""))
	if err := h.sens().DeleteProject(t.Context(), sensProjectID); err != nil {
		t.Fatal(err)
	}
	h.wantTails("DELETE /common/v2/projects/" + sensProjectID)
}

// 같은 host 에서 실패 본문이 셋이다. 하나로만 읽으면 나머지는 사유가 사라지거나 'HTTP 403 — <원문>' 이 된다.
func TestSensErrorBodies(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		want       string
	}{
		{"프로젝트", `{"status":403,"error":"Forbidden","message":"no access"}`, 403,
			"API error — 403 / Forbidden / no access — 권한이 없거나 projectId·serviceId 가 틀렸다"},
		{"메일 detail", `{"error":{"errorCode":"Forbidden","message":"denied","detail":"No permission"}}`, 403,
			"API error — Forbidden / denied / No permission — 권한이 없거나 projectId·serviceId 가 틀렸다"},
		{"메일 fieldErrors", `{"error":{"errorCode":"InvalidParameter","message":"invalid","fieldErrors":[{"field":"title","message":"too long"},{"field":"body","message":"empty"}]}}`, 400,
			"API error — InvalidParameter / invalid / title: too long / body: empty"},
		{"게이트웨이", `{"error":{"errorCode":"200","message":"Authentication Failed","details":"missing"}}`, 401,
			"API error — 200 / Authentication Failed / missing"},
		{"본문이 JSON 이 아니다", `<html>`, 502, "HTTP 502 — <html>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, rawStub(tc.status, tc.body))
			_, err := h.sensMail().RequestStatus(t.Context(), sensServiceID, "r-1")
			if err == nil || err.Error() != tc.want {
				t.Errorf("err = %v\nwant %s", err, tc.want)
			}
		})
	}
}

func TestSensResolveServiceID(t *testing.T) {
	withMail := sensProject(map[string]any{"mailService": map[string]any{"serviceId": sensServiceID}})

	h := newHarness(t, ok([]any{withMail}), ok(withMail), ok([]any{sensProject(nil)}))
	for _, ref := range []string{sensServiceID, "main", sensProjectID} {
		if id, err := h.sensMail().ResolveServiceID(t.Context(), ref); err != nil || id != sensServiceID {
			t.Errorf("%s: %q, %v", ref, id, err)
		}
	}
	h.wantTails("GET /common/v2/projects?pageSize=100&pageIndex=0", "GET /common/v2/projects/"+sensProjectID)

	_, err := h.sensMail().ResolveServiceID(t.Context(), "main")
	wantErr(t, err, "메일 서비스가 없다")
}

// serviceId 의 ':' 는 문서처럼 그대로 나가고, 그 밖의 예약 문자는 경로를 벗어나지 못한다. 하네스가 전송된
// URL 로 서명을 다시 계산해 대조한다.
func TestSensMailPathsAndQuery(t *testing.T) {
	empty := ok(map[string]any{})
	h := newHarness(t, empty, empty, empty, empty, empty)
	m, ctx := h.sensMail(), t.Context()
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.FixedZone("KST", 9*3600))

	for _, call := range []func() error{
		func() error {
			_, err := m.Requests(ctx, sensServiceID, SensMailFilter{
				From: from, To: from.Add(Day), Status: []string{"FAILED", "COMPLETED"},
				Sender: "a+b@example.com", Recipient: "c@example.com", Title: "공지 & 안내", Page: 2,
			})
			return err
		},
		func() error { _, err := m.RequestStatus(ctx, sensServiceID, "r/1"); return err },
		func() error {
			_, err := m.Mails(ctx, sensServiceID, "r-1", SensMailFilter{Status: []string{"FAILED"}})
			return err
		},
		func() error { _, err := m.Mail(ctx, sensServiceID, "r-1", "m-1"); return err },
		func() error { _, err := m.RequestStatus(ctx, "ncp:mail:kr:1:a/b?c", "r-1"); return err },
	} {
		if err := call(); err != nil {
			t.Fatal(err)
		}
	}
	base := "GET /mail/v2/services/ncp:mail:kr:1:main/requests"
	h.wantTails(
		base+"?fromDateTime=2026-11-30T15%3A00%3A00Z&toDateTime=2026-12-01T15%3A00%3A00Z&status=FAILED&status=COMPLETED"+
			"&senderAddress=a%2Bb%40example.com&recipientAddress=c%40example.com&title=%EA%B3%B5%EC%A7%80%20%26%20%EC%95%88%EB%82%B4&pageNo=2&pageSize=100",
		base+"/r%2F1",
		base+"/r-1/mails?status=FAILED&pageNo=0&pageSize=100",
		base+"/r-1/mails/m-1",
		"GET /mail/v2/services/ncp:mail:kr:1:a%2Fb%3Fc/requests/r-1",
	)
}

func TestSensSendBody(t *testing.T) {
	h := newHarness(t, stub{status: http.StatusAccepted, body: `{"requestId":"r-1","requestCount":1}`})
	// 치환 변수와 HTML 은 그대로, 기본값이 true 인 항목의 false 는 빠지지 않고 나간다.
	body, err := ParseSensMailBody(strings.NewReader(`{
		"senderAddress":"no-reply@example.com","title":"${name} & #{RECIPIENT_NAME}","body":"<p>${name}</p>",
		"individual":false,"parameters":{"name":"A","seq":9007199254740993},
		"recipients":[{"address":"a@example.com"},{"address":"b@example.com","type":"CC"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := body.Validate(); err != nil {
		t.Fatal(err)
	}
	d, err := h.sensMail().Send(t.Context(), sensServiceID, body)
	if err != nil || Str(d, "requestId") != "r-1" {
		t.Fatalf("%v, %v", d, err)
	}
	h.wantTails("POST /mail/v2/services/ncp:mail:kr:1:main/requests")
	h.wantBody(0, `{"senderAddress":"no-reply@example.com","title":"${name} & #{RECIPIENT_NAME}","body":"<p>${name}</p>",`+
		`"individual":false,"parameters":{"name":"A","seq":9007199254740993},`+
		`"recipients":[{"address":"a@example.com"},{"address":"b@example.com","type":"CC"}]}`)
}

// 접수 여부를 모르는 실패는 재발송 전에 확인하라고 말한다. 명확한 거절에는 붙이지 않는다.
func TestSensSendUnknownOutcome(t *testing.T) {
	const hint = "다시 보내기 전에 'ncp sens mail-requests ncp:mail:kr:1:main' 로 확인"
	for _, s := range []stub{
		rawStub(500, `{"error":{"errorCode":"InternalServerError","message":"boom"}}`),
		rawStub(202, ``),
		rawStub(202, `{}`),
	} {
		_, err := newHarness(t, s).sensMail().Send(t.Context(), sensServiceID, SensMailBody{})
		wantErr(t, err, hint)
	}

	c, _ := recordingClient(t, publicSite)
	m, err := NewSensMail(c)
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.Send(t.Context(), sensServiceID, SensMailBody{})
	wantErr(t, err, hint)
	if !errors.Is(err, errRecorded) {
		t.Errorf("원인이 사라졌다: %v", err)
	}

	_, err = newHarness(t, rawStub(400, `{"error":{"errorCode":"InvalidParameter","message":"bad"}}`)).
		sensMail().Send(t.Context(), sensServiceID, SensMailBody{})
	if err == nil || strings.Contains(err.Error(), "접수 여부") {
		t.Errorf("err = %v", err)
	}
}

// 오타 필드를 버리면 예약·확인 없이 즉시 발송된다.
func TestParseSensMailBodyRejectsUnknownFields(t *testing.T) {
	for _, src := range []string{`{"reservationDatetimes":"x"}`, `{"recipients":[{"address":"a@example.com","kind":"TO"}]}`, `{} {}`} {
		_, err := ParseSensMailBody(strings.NewReader(src))
		wantErr(t, err, "메일 요청 JSON")
	}
}

func TestSensMailBodyValidate(t *testing.T) {
	const head = `"senderAddress":"s@example.com","title":"t","body":"b"`
	for _, tc := range []struct{ src, want string }{
		{`{` + head + `,"recipients":[{"address":"a@example.com"}]}`, ""},
		{`{"templateNo":1,"recipientGroupFilter":{"groups":["vip"]}}`, ""},
		{`{` + head + `,"individual":false,"recipients":[{"address":"a@example.com","type":"TO"},{"address":"b@example.com","type":"BCC"}]}`, ""},
		{`{"senderAddress":"s@example.com","title":"t","recipients":[{"address":"a@example.com"}]}`, "senderAddress·title·body"},
		{`{` + head + `}`, "recipients 나 recipientGroupFilter"},
		{`{` + head + `,"recipients":[{"address":"a@example.com","type":"R"}]}`, "TO·CC·BCC 중 하나다: 'R'"},
		{`{` + head + `,"recipients":[{"address":""}]}`, "recipients[0].address"},
		{`{` + head + `,"recipients":[{"address":"a@example.com"},{"address":"b@example.com","type":"CC"}]}`, "individual=false 일 때만"},
		{`{` + head + `,"individual":false,"recipients":[{"address":"a@example.com","type":"CC"}]}`, "TO 수신자가 1명 이상"},
		{`{` + head + `,"individual":false,"recipientGroupFilter":{"groups":["vip"]}}`, "개인 발송"},
	} {
		var b SensMailBody
		if err := json.Unmarshal([]byte(tc.src), &b); err != nil {
			t.Fatal(err)
		}
		err := b.Validate()
		if tc.want == "" {
			if err != nil {
				t.Errorf("%s: %v", tc.src, err)
			}
			continue
		}
		wantErr(t, err, tc.want)
	}
}
