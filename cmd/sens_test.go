package cmd

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sensTestProject = `{"projectId":"11111111-2222-4333-8444-555555555555","projectName":"main","projectDesc":"d",
	"useSms":false,"useKkoBizMsg":false,"useMail":true,"mailService":{"serviceId":"ncp:mail:kr:1:main"},
	"createTime":"2026-12-01T00:00:00.000"}`

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// stubAPI 는 api.Client 가 쓰는 http.DefaultTransport 를 바꿔 준비된 응답("METHOD path" → 본문)을 준다.
// 전역을 바꾸므로 t.Parallel 과 함께 쓰지 않는다. 준비하지 않은 요청은 실패다. 보낸 요청의 "METHOD path 본문" 을 순서대로 돌려준다.
func stubAPI(t *testing.T, responses map[string]string) *[]string {
	t.Helper()
	isolate(t)
	withKeys(t)
	var calls []string
	orig := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = orig })
	http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var body []byte
		if r.Body != nil {
			body, _ = io.ReadAll(r.Body)
		}
		calls = append(calls, strings.TrimSpace(r.Method+" "+r.URL.Path+" "+string(body)))
		res, found := responses[r.Method+" "+r.URL.Path]
		if !found {
			t.Errorf("준비하지 않은 요청: %s %s", r.Method, r.URL.Path)
		}
		status := http.StatusOK
		if res == "" {
			status = http.StatusNoContent
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(res)), Request: r}, nil
	})
	return &calls
}

func writeTemp(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func compactStdout(t *testing.T, r result) string {
	t.Helper()
	r.wantOK(t)
	var buf bytes.Buffer
	if err := json.Compact(&buf, []byte(r.stdout)); err != nil {
		t.Fatalf("stdout 이 JSON 이 아니다: %v\n%s", err, r.stdout)
	}
	return buf.String()
}

const (
	sensProjectsCall = "GET /common/v2/projects"
	sensProjectCall  = "/common/v2/projects/11111111-2222-4333-8444-555555555555"
	sensSendCall     = "POST /mail/v2/services/ncp:mail:kr:1:main/requests"
	sensRequestJSON  = `{"senderAddress":"no-reply@example.com","title":"t","recipients":[{"address":"a@example.com"}]}`
)

// 프로젝트 이름 → serviceId 해석 → 발송까지. 본문은 파일과 stdin 어느 쪽으로도 온다.
func TestSensMailSend(t *testing.T) {
	req := writeTemp(t, "request.json", sensRequestJSON)
	html := writeTemp(t, "mail.html", "<p>${name} & co</p>\n")
	for _, tc := range []struct {
		stdin string
		args  []string
		body  string
	}{
		{"", []string{req, "body=" + html}, `<p>${name} & co</p>\n`},
		{"<p>hi</p>\n", []string{req, "body=-"}, `<p>hi</p>`},
		{sensRequestJSON, []string{"-", "body=" + html}, `<p>${name} & co</p>\n`},
	} {
		calls := stubAPI(t, map[string]string{
			sensProjectsCall: "[" + sensTestProject + "]",
			sensSendCall:     `{"requestId":"r-1","requestCount":1,"createDateTime":"2026-12-01T09:00:00+09:00"}`,
		})
		r := execute(t, strings.NewReader(tc.stdin), append([]string{"--json", "sens", "mail-send", "main"}, tc.args...)...)
		want := `{"serviceId":"ncp:mail:kr:1:main","requestId":"r-1","requestCount":1,"createDateTime":"2026-12-01T09:00:00+09:00"}`
		if got := compactStdout(t, r); got != want {
			t.Errorf("stdout = %s", got)
		}
		wantLines(t, *calls, sensProjectsCall, sensSendCall+
			` {"senderAddress":"no-reply@example.com","title":"t","body":"`+tc.body+`","recipients":[{"address":"a@example.com"}]}`)
	}
}

func TestSensMailSendHumanSaysAcceptedOnly(t *testing.T) {
	stubAPI(t, map[string]string{sensSendCall: `{"requestId":"r-1","requestCount":1}`})
	r := execute(t, nil, "sens", "mail-send", "ncp:mail:kr:1:main", writeTemp(t, "r.json", sensRequestJSON), "body="+writeTemp(t, "b", "x"))
	r.wantOK(t)
	wantLines(t, strings.Split(strings.TrimSpace(r.stdout), "\n"),
		"접수됨 requestId=r-1 mails=1",
		"발송 결과: ncp sens mail-request-get ncp:mail:kr:1:main r-1")
}

// 잘못된 발송은 왕복 전에 끝난다.
func TestSensMailSendRejectsBeforeRequest(t *testing.T) {
	req := writeTemp(t, "request.json", sensRequestJSON)
	withBody := writeTemp(t, "full.json", `{"body":"x"}`)
	template := writeTemp(t, "template.json", `{"templateNo":1,"recipients":[{"address":"a@example.com"}]}`)
	blank := writeTemp(t, "blank.html", " \n")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"-", "body=-"}, "둘 다 stdin 에서 읽을 수 없다"},
		{[]string{req}, "senderAddress·title·body"},
		{[]string{withBody, "body=" + blank}, "body 가 이미 있다"},
		// 빈 본문이 생략되면 템플릿 본문이 나간다
		{[]string{template, "body=" + blank}, "이 비었다"},
		{[]string{req, "body=" + req + ".none"}, "메일 본문 파일"},
		{[]string{req + ".none"}, "메일 요청 파일"},
		{[]string{req, "html=x"}, "인자는 body= 중 하나다"},
	} {
		calls := stubAPI(t, nil)
		execute(t, strings.NewReader(""), append([]string{"sens", "mail-send", "main"}, tc.args...)...).wantErr(t, tc.want)
		if len(*calls) != 0 {
			t.Errorf("%v: 요청이 나갔다: %q", tc.args, *calls)
		}
	}
}

func TestSensProjectsJSONIsRawResponse(t *testing.T) {
	stubAPI(t, map[string]string{sensProjectsCall: `[{"projectId":"p","undocumented":{"n":1765900000000}}]`})
	if got := compactStdout(t, execute(t, nil, "--json", "sens", "projects")); got != `[{"projectId":"p","undocumented":{"n":1765900000000}}]` {
		t.Errorf("stdout = %s", got)
	}
}

// 서버가 문서에 없는 useMail 을 버리면 stdout 은 깨끗하게, stderr 로 알린다.
func TestSensProjectCreateWarnsWhenMailIsNotApplied(t *testing.T) {
	stubAPI(t, map[string]string{"POST /common/v2/projects": `{"projectId":"p-1","projectName":"main","useSms":false,"useKkoBizMsg":false}`})
	r := execute(t, nil, "--json", "sens", "project-create", "main", "mail=on")
	if got := compactStdout(t, r); got != `{"projectId":"p-1","projectName":"main","useSms":false,"useKkoBizMsg":false}` {
		t.Errorf("stdout = %s", got)
	}
	if !strings.Contains(r.stderr, "useMail 을 true 로 보냈는데 응답은 - 다") {
		t.Errorf("stderr = %q", r.stderr)
	}
}

func TestSensProjectUpdateAndRemove(t *testing.T) {
	calls := stubAPI(t, map[string]string{
		sensProjectsCall:            "[" + sensTestProject + "]",
		"GET " + sensProjectCall:    sensTestProject,
		"PUT " + sensProjectCall:    sensTestProject,
		"DELETE " + sensProjectCall: "",
	})
	r := execute(t, nil, "sens", "project-update", "main", "sms=on")
	r.wantOK(t)
	if r.stderr != "" {
		t.Errorf("stderr = %q", r.stderr)
	}
	got := compactStdout(t, execute(t, nil, "--json", "sens", "project-rm", "main"))
	if got != `{"projectId":"11111111-2222-4333-8444-555555555555","deleted":true}` {
		t.Errorf("stdout = %s", got)
	}
	wantLines(t, *calls, sensProjectsCall, "GET "+sensProjectCall,
		"PUT "+sensProjectCall+` {"projectDesc":"d","useKkoBizMsg":false,"useSms":true,"useMail":true}`,
		sensProjectsCall, "DELETE "+sensProjectCall)
}

func TestSensMailRefusedOnGov(t *testing.T) {
	calls := stubAPI(t, nil)
	t.Setenv("NCLOUD_SITE", "gov")
	execute(t, nil, "sens", "mail-requests", "main").wantErr(t, "SENS 메일 API 는 gov 사이트에 없다")
	if len(*calls) != 0 {
		t.Errorf("요청이 나갔다: %q", *calls)
	}
}

func TestRenderSensProjects(t *testing.T) {
	list := []map[string]any{obj(t, sensTestProject), obj(t, `{"projectId":"p2","projectName":"sms","useSms":true,"useKkoBizMsg":false}`)}
	wantLines(t, render(func(w *bytes.Buffer) { renderSensProjects(w, list) }),
		"main mail=Y sms=N biz=N id=11111111-2222-4333-8444-555555555555 d",
		"  mail serviceId ncp:mail:kr:1:main",
		"sms mail=- sms=Y biz=N id=p2")
	wantLines(t, render(func(w *bytes.Buffer) { renderSensProjects(w, nil) }), "(프로젝트 없음)")
}

// 다음 페이지 명령은 구간과 필터를 전부 다시 붙인다.
func TestRenderSensRequests(t *testing.T) {
	f, err := sensRequestFilter([]string{"status=FAILED,CANCELED", "title=정기 공지"}, time.Date(2026, 12, 8, 0, 0, 0, 5e8, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	d := obj(t, `{"totalElements":150,"totalPages":2,"requests":[{"requestId":"r-1","createDateTime":"2026-12-07T09:00:00+09:00",
		"status":"FAILED","senderAddress":"no-reply@example.com","requestCount":2,"recipientCount":40,"dispatchType":"API","reservationDateTime":null}]}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderSensRequests(w, "main", f, d) }),
		"2026-12-07T09:00:00+09:00 FAILED r-1 from=no-reply@example.com mails=2 recipients=40 API",
		"(전체 150건 중 1건 — 다음 페이지: ncp sens mail-requests main from=2026-12-01T00:00:00Z to=2026-12-08T00:00:00Z 'status=FAILED,CANCELED' 'title=정기 공지' page=1)")
	wantLines(t, render(func(w *bytes.Buffer) { renderSensRequests(w, "main", f, obj(t, `{"requests":[]}`)) }),
		"(2026-12-01T00:00:00Z .. 2026-12-08T00:00:00Z 발송 요청 없음 — 이력 보관은 최대 2개월)")
}

func TestRenderSensRequest(t *testing.T) {
	d := obj(t, `{"requestId":"r-1","status":"PARTIAL_FAILED","createDateTime":"2026-12-07T09:00:00+09:00","requestCount":3,
		"sentCount":2,"finishCount":3,"reservationDateTime":null,"countsByStatus":[{"status":"COMPLETED","count":2},{"status":"FAILED","count":1}]}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderSensRequest(w, "main", d) }),
		"requestId   r-1",
		"status      PARTIAL_FAILED",
		"created     2026-12-07T09:00:00+09:00",
		"reserved    -",
		"mails       3 (발송 2, 종료 3)",
		"count       COMPLETED 2",
		"count       FAILED 1",
		"실패한 메일: ncp sens mails main r-1 status=FAILED,PARTIAL_FAILED")

	got := render(func(w *bytes.Buffer) { renderSensRequest(w, "main", obj(t, `{"requestId":"r-1","status":"SENDING"}`)) })
	if last := got[len(got)-1]; !strings.Contains(last, "아직 끝나지 않았다") {
		t.Errorf("마지막 줄 %q", last)
	}
}

func TestRenderSensMails(t *testing.T) {
	d := obj(t, `{"totalElements":1,"totalPages":1,"mails":[{"mailId":"m-1","createDateTime":"2026-12-07T09:00:00+09:00","status":"COMPLETED",
		"representativeRecipient":"a@example.com","recipientCount":30,"title":"t\nx"}]}`)
	f, _ := sensMailFilter(nil)
	wantLines(t, render(func(w *bytes.Buffer) { renderSensMails(w, "main", "r-1", f, d) }),
		`2026-12-07T09:00:00+09:00 COMPLETED m-1 to=a@example.com(+29) t\nx`)
}

func TestRenderSensMail(t *testing.T) {
	d := obj(t, `{"mailId":"m-1","requestId":"r-1","status":"FAILED","senderAddress":"no-reply@example.com","senderName":"ops",
		"title":"t","body":"<p>${x}</p>","createDateTime":"c","reservationDateTime":null,"sendDateTime":null,
		"attachFiles":[{"fileId":"f-1","fileName":"a.pdf","fileSize":10}],
		"recipients":[
		 {"address":"a@example.com","type":"TO","status":"FAILED","retryCount":0,"received":false,"sendResultCode":"CONTENT_HAS_TAG_FORM","sendResultMessage":"tag\u001b[2J"},
		 {"address":"b@example.com","type":"CC","status":"READY","retryCount":0,"received":false,"sendResultCode":null,"sendResultMessage":null}]}`)
	wantLines(t, render(func(w *bytes.Buffer) { renderSensMail(w, d) }),
		"mailId      m-1",
		"requestId   r-1",
		"status      FAILED",
		"from        ops <no-reply@example.com>",
		"title       t",
		"body        11 bytes (원문은 --json)",
		"created     c",
		"reserved    -",
		"sent        -",
		"attach      a.pdf 10 bytes id=f-1",
		`recipient   TO a@example.com FAILED CONTENT_HAS_TAG_FORM retry=0 read=N tag\x1b[2J`,
		"            제목·본문에 치환되지 않은 ${...} 나 #{...} 가 남았다",
		"recipient   CC b@example.com READY - retry=0 read=N")
}
