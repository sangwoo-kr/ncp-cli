// 서비스 테스트 공용 하네스 — httptest 서버가 요청을 기록하고 준비된 응답을 순서대로 낸다.
// 응답 봉투 fixture 는 서비스마다 다르므로 여기 두지 않는다.
//
// 서버가 서명을 다시 계산해 요청 URL 과 대조한다 — "URL 은 이렇게, 서명은 저렇게" 류의
// 갈라짐을 모든 서비스 테스트가 공짜로 검사하게 된다.

package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const (
	harnessAccessKey = "test-access-key"
	harnessSecretKey = "test-secret-key"
)

type recordedCall struct {
	Method string
	Path   string // path + query — 서명 입력과 같은 문자열이어야 한다
	Body   string
}

type stub struct {
	status int
	body   string
}

// ok 는 200 + JSON 응답이다.
func ok(v any) stub {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return stub{status: 200, body: string(b)}
}

// rawStub 은 HTTP 레벨 실패나 비-JSON 본문을 흉내낸다.
func rawStub(status int, body string) stub { return stub{status: status, body: body} }

type harness struct {
	t     *testing.T
	srv   *httptest.Server
	calls []recordedCall
	c     *Client
}

func newHarness(t *testing.T, responses ...stub) *harness {
	t.Helper()
	h := &harness{t: t}
	next := 0

	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		uri := r.URL.RequestURI()
		h.calls = append(h.calls, recordedCall{Method: r.Method, Path: uri, Body: string(body)})

		want := Sign(r.Method, uri, r.Header.Get("x-ncp-apigw-timestamp"), harnessAccessKey, harnessSecretKey)
		if got := r.Header.Get("x-ncp-apigw-signature-v2"); got != want {
			t.Errorf("서명이 요청 URL 과 어긋난다: %s %s", r.Method, uri)
		}

		if next >= len(responses) {
			t.Errorf("준비된 응답보다 요청이 많다: %s %s", r.Method, uri)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		res := responses[next]
		next++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(res.status)
		io.WriteString(w, res.body)
	}))
	t.Cleanup(h.srv.Close)

	c, err := NewClient(publicSite, harnessAccessKey, harnessSecretKey)
	if err != nil {
		t.Fatal(err)
	}
	h.c = c
	return h
}

// 서비스 host 를 루프백으로 돌린다. 공개 mutable global 을 만들지 않기 위해 같은 package
// 안에서 구조체를 직접 만든다.
func (h *harness) vpc() *VPC                  { return &VPC{c: h.c, host: h.srv.URL} }
func (h *harness) vserver() *VServer          { return &VServer{c: h.c, host: h.srv.URL, region: "KR"} }
func (h *harness) nks(region string) *NKS     { return &NKS{c: h.c, host: h.srv.URL, region: region} }
func (h *harness) secret(base string) *Secret { return &Secret{c: h.c, host: h.srv.URL, base: base} }
func (h *harness) edge() *Edge                { return &Edge{c: h.c, host: h.srv.URL} }
func (h *harness) sub() *SubAccount           { return &SubAccount{c: h.c, host: h.srv.URL} }
func (h *harness) billing() *Billing          { return &Billing{c: h.c, host: h.srv.URL} }
func (h *harness) insight() *Insight          { return &Insight{c: h.c, host: h.srv.URL} }
func (h *harness) logs(region string) *Logs   { return &Logs{c: h.c, host: h.srv.URL, region: region} }
func (h *harness) pg(region string) *PG       { return &PG{c: h.c, host: h.srv.URL, region: region} }
func (h *harness) functions() *Functions      { return &Functions{c: h.c, host: h.srv.URL} }
func (h *harness) tracer() *Tracer            { return &Tracer{c: h.c, host: h.srv.URL} }
func (h *harness) sens() *Sens                { return &Sens{c: h.c, host: h.srv.URL} }
func (h *harness) sensMail() *SensMail        { return &SensMail{Sens: h.sens(), base: "/mail/v2"} }

// tails 는 기록된 요청을 "METHOD path" 목록으로 준다.
func (h *harness) tails() []string {
	out := make([]string, 0, len(h.calls))
	for _, c := range h.calls {
		out = append(out, c.Method+" "+c.Path)
	}
	return out
}

func (h *harness) wantTails(want ...string) {
	h.t.Helper()
	got := h.tails()
	if len(got) != len(want) {
		h.t.Fatalf("요청 수 %d, 기대 %d\n  got:  %q\n  want: %q", len(got), len(want), got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			h.t.Errorf("요청 %d:\n  got  %s\n  want %s", i, got[i], want[i])
		}
	}
}

// wantBody 는 요청 바디를 JSON 문자열과 축자 비교한다. 필드 순서까지 고정하기 위해
// 구조 비교가 아니라 문자열 비교를 쓴다 — 바디는 호환성 표면이다.
func (h *harness) wantBody(i int, want string) {
	h.t.Helper()
	if i >= len(h.calls) {
		h.t.Fatalf("요청 %d 가 없다 (총 %d개)", i, len(h.calls))
	}
	if got := h.calls[i].Body; got != want {
		h.t.Errorf("요청 %d 바디:\n  got  %s\n  want %s", i, got, want)
	}
}

func wantErr(t *testing.T, err error, substr string) {
	t.Helper()
	if err == nil {
		t.Fatalf("에러를 기대했다 (%q)", substr)
	}
	if !strings.Contains(err.Error(), substr) {
		t.Errorf("에러 메시지:\n  got  %s\n  want ...%s...", err.Error(), substr)
	}
}
