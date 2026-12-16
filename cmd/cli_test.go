package cmd

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sangwoo-kr/ncp-cli/internal/config"
)

// stdin 경로. argv 로 넘긴 값은 셸 히스토리와 같은 호스트의 `ps` 출력에 남으므로, 시크릿
// 값을 받는 커맨드는 '-' 를 권한다.

func TestReadStdinStripsOneTrailingNewline(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{`{"K":"v"}` + "\n", `{"K":"v"}`},
		{"v\r\n", "v"},
		// 중간 개행은 값의 일부다 — 여러 줄 값을 망가뜨리지 않는다
		{"a\nb\n", "a\nb"},
		// 끝 개행이 둘이면 하나만 벗긴다
		{"v\n\n", "v\n"},
		// 개행이 없으면 그대로
		{"v", "v"},
		// \r 만 있으면 값의 일부다
		{"v\r", "v\r"},
		{"", ""},
	} {
		got, err := readStdin(strings.NewReader(tc.in))
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Errorf("readStdin(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestValueOrStdinPassesThrough(t *testing.T) {
	root := newRoot()
	got, err := valueOrStdin(root, `{"K":"v"}`)
	if err != nil || got != `{"K":"v"}` {
		t.Fatalf("got %q, %v", got, err)
	}
}

// ── CLI 실호출 ──────────────────────────────────────────────────────────────
// 단위 테스트로는 못 잡는 층을 통째로 지난다: 플래그 파싱 → stdin → 서명 → 요청 바디 → 출력.
// Secret Manager 만 엔드포인트가 env 로 열려 있어 루프백으로 돌릴 수 있다.

const e2eSecretID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

type recorded struct {
	method string
	uri    string
	body   string
}

// 루프백 Secret Manager. 봉투는 `{ code, data }` 형태다.
func secretServer(t *testing.T) (*httptest.Server, *[]recorded) {
	t.Helper()
	var calls []recorded
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		calls = append(calls, recorded{r.Method, r.URL.RequestURI(), string(body)})

		var data any = map[string]any{}
		if r.Method == http.MethodGet {
			// 목록은 이름 해석용이다.
			data = map[string]any{
				"secretList":  []any{map[string]any{"secretName": "mysecret", "secretId": e2eSecretID}},
				"totalPageNo": 1,
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"code": "SUCCESS", "data": data})
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func TestSecretSetThroughCLIWithStdinAndJSON(t *testing.T) {
	isolate(t)
	withKeys(t)
	srv, calls := secretServer(t)
	t.Setenv("NCP_SECRETMANAGER_ENDPOINT", srv.URL+"/secretmanager")

	r := execute(t, strings.NewReader(`{"K":"v"}`+"\n"), "--json", "secret", "set", "mysecret", "-")
	r.wantOK(t)

	// 값이 argv 가 아니라 stdin 에서 왔고, 끝 개행 없이 바디에 실렸다. basePath 가 URL 에 들어간다.
	var put *recorded
	for i := range *calls {
		if (*calls)[i].method == http.MethodPut {
			put = &(*calls)[i]
		}
	}
	if put == nil {
		t.Fatalf("PUT 이 없다: %+v", *calls)
	}
	if want := "/secretmanager/api/v1/secrets/" + e2eSecretID + "/values/active"; put.uri != want {
		t.Errorf("PUT uri:\n  got  %s\n  want %s", put.uri, want)
	}
	if want := `{"value":"{\"K\":\"v\"}"}`; put.body != want {
		t.Errorf("PUT body:\n  got  %s\n  want %s", put.body, want)
	}

	// 변경 결과는 JSON 이고, 암호화된 값을 되돌려 싣지 않는다
	var payload map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &payload); err != nil {
		t.Fatalf("%v (stdout: %q)", err, r.stdout)
	}
	if payload["secretId"] != e2eSecretID || payload["stage"] != "ACTIVE" || payload["updated"] != true {
		t.Errorf("payload = %v", payload)
	}
}

// basePath 가 서명 입력에 포함되는지 루프백 서버에서 재계산해 확인한다.
func TestSecretSigningIncludesBasePathEndToEnd(t *testing.T) {
	isolate(t)
	withKeys(t)

	var mismatch string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uri := r.URL.RequestURI()
		if !strings.HasPrefix(uri, "/secretmanager/") {
			mismatch = "요청 URL 에 basePath 가 없다: " + uri
		}
		want := signFor(r.Method, uri, r.Header.Get("x-ncp-apigw-timestamp"))
		if got := r.Header.Get("x-ncp-apigw-signature-v2"); got != want {
			mismatch = "서명이 요청 URL 과 어긋난다: " + uri
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"code": "SUCCESS", "data": map[string]any{
			"secretList": []any{}, "totalPageNo": 1,
		}})
	}))
	t.Cleanup(srv.Close)
	t.Setenv("NCP_SECRETMANAGER_ENDPOINT", srv.URL+"/secretmanager")

	execute(t, nil, "secret", "list").wantOK(t)
	if mismatch != "" {
		t.Fatal(mismatch)
	}
}

func TestSecretListHumanOutputThroughCLI(t *testing.T) {
	isolate(t)
	withKeys(t)
	srv, _ := secretServer(t)
	t.Setenv("NCP_SECRETMANAGER_ENDPOINT", srv.URL+"/secretmanager")

	r := execute(t, nil, "secret", "list")
	r.wantOK(t)
	if !strings.HasPrefix(r.stdout, "mysecret [] ") {
		t.Errorf("stdout = %q", r.stdout)
	}
	if r.stderr != "" {
		t.Errorf("stderr 가 비어야 한다: %q", r.stderr)
	}
}

// 연결된 트리거가 없으면 triggerId 가 문서상 조건부 필수다. 상세를 읽어 변이 전에 멈추고 무엇을
// 넣을지 안내해야 한다.
func TestSecretRotationOnRequiresTriggerBeforePost(t *testing.T) {
	isolate(t)
	withKeys(t)
	srv, calls := secretServer(t)
	t.Setenv("NCP_SECRETMANAGER_ENDPOINT", srv.URL+"/secretmanager")

	r := execute(t, nil, "secret", "rotation-on", "mysecret", "30")
	r.wantErr(t, "'mysecret' 에 연결된 트리거가 없다")
	r.wantErr(t, "ncp secret triggers")
	for _, c := range *calls {
		if c.method != http.MethodGet {
			t.Errorf("변이 요청이 나갔다: %s %s", c.method, c.uri)
		}
	}
	if want := "/secretmanager/api/v1/secrets/" + e2eSecretID; (*calls)[len(*calls)-1].uri != want {
		t.Errorf("마지막 요청 %s, 기대 상세 조회 %s", (*calls)[len(*calls)-1].uri, want)
	}
}

// '-' 인자에 터미널이 물리면 기다려도 입력이 오지 않는다. 사람에게는 멈춘 프롬프트,
// 에이전트에게는 원인 없는 타임아웃이 되므로 즉시 안내한다.
//
// 판정은 character device 여부다. 실제 tty 는 CI 에 없으므로 같은 부류인 /dev/null 로 태운다.
func TestStdinCharDeviceIsRejected(t *testing.T) {
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	if _, err := readStdin(f); err == nil || !strings.Contains(err.Error(), "stdin 이 터미널이다") {
		t.Fatalf("err = %v", err)
	}
}

// 일반 파일·파이프는 그대로 읽는다.
func TestStdinRegularFileIsRead(t *testing.T) {
	p := filepath.Join(t.TempDir(), "value")
	if err := os.WriteFile(p, []byte("secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	got, err := readStdin(f)
	if err != nil || got != "secret" {
		t.Fatalf("got %q, %v", got, err)
	}
}

// 런타임 파라미터는 JSON 객체여야 한다. 서버는 배열·문자열을 80316 으로 거부하는데 원인이 안 보인다.
func TestInvokeParamsRequiresObject(t *testing.T) {
	root := newRoot()
	for _, in := range []string{`[1]`, `"x"`, `null`, `{bad`} {
		if _, err := invokeParams(root, in); err == nil || !strings.Contains(err.Error(), "JSON 객체") {
			t.Errorf("invokeParams(%q) err = %v", in, err)
		}
	}
	got, err := invokeParams(root, `{"a":1}`)
	if err != nil || string(got) != `{"a":1}` {
		t.Fatalf("got %s, %v", got, err)
	}
}

// 오브젝트 원문 스트림과 JSON 페이로드가 stdout 에서 섞이면 둘 다 깨진다. 왕복 전에 막는다.
func TestObjectGetStdoutRejectsJSON(t *testing.T) {
	isolate(t)
	withKeys(t)
	r := execute(t, nil, "--json", "object", "get", "logs", "a.txt", "-")
	r.wantErr(t, "--json 과 함께 쓸 수 없다")
	if r.stdout != "" {
		t.Errorf("stdout = %q", r.stdout)
	}
}

// `"$KEY"` 가 비면 빈 문자열이 들어온다. 그대로 path 에 넣으면 상위 리소스(버킷 루트·패키지 목록)를
// 부르게 되므로 왕복 전에 usage 로 끊는다.
func TestRejectsEmptyRequiredArgs(t *testing.T) {
	isolate(t)
	withKeys(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"object", "rm", "logs", ""}, "usage: ncp object rm <bucket> <key>"},
		{[]string{"functions", "package", ""}, "usage: ncp functions package <name>"},
		{[]string{"functions", "activation", "handler", ""}, "usage: ncp functions activation <[package/]action> <activationId>"},
	} {
		r := execute(t, nil, tc.args...)
		r.wantErr(t, tc.want)
	}
}

// 사이트는 키보다 먼저, 요청 전에 판정한다 — 키가 없어도 사이트 오류가 먼저 보인다.
func TestUnknownSiteRefusedBeforeKeys(t *testing.T) {
	isolate(t)
	t.Setenv("NCLOUD_SITE", "fin")
	execute(t, nil, "vpc", "list").wantErr(t, "NCLOUD_SITE 'fin' 미지원 — 지원: public, gov")
}

// 계정 env 파일 하나가 키와 사이트를 함께 고른다. 공공에는 Secret Manager 가 없어 엔드포인트를
// 직접 줘도 요청을 보내지 않는다. 모르는 사이트도 마찬가지다.
func TestSiteFromEnvFileRefusesSecretManagerWithoutRequest(t *testing.T) {
	isolate(t)
	srv, calls := secretServer(t)
	account := func(lines ...string) {
		p := filepath.Join(t.TempDir(), "account.env")
		if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv(config.FileVar, p)
	}
	keys := []string{"NCLOUD_ACCESS_KEY=test-access-key", "NCLOUD_SECRET_KEY=test-secret-key"}
	endpoint := "NCP_SECRETMANAGER_ENDPOINT=" + srv.URL + "/secretmanager"

	account(append(keys, endpoint)...)
	execute(t, nil, "secret", "list").wantOK(t)
	if len(*calls) == 0 {
		t.Fatal("민간 사이트에서 요청이 나가지 않았다 — 아래의 요청 0건 검사가 아무것도 증명하지 못한다")
	}
	*calls = nil

	account(append(keys, endpoint, "NCLOUD_SITE=gov")...)
	execute(t, nil, "secret", "list").wantErr(t, "Secret Manager 는 gov 사이트에 없다")
	account(append(keys, "NCLOUD_SITE=gov")...)
	execute(t, nil, "secret", "list").wantErr(t, "Secret Manager 는 gov 사이트에 없다")
	account(append(keys, endpoint, "NCLOUD_SITE=fin")...)
	execute(t, nil, "secret", "list").wantErr(t, "NCLOUD_SITE 'fin' 미지원 — 지원: public, gov")
	if len(*calls) != 0 {
		t.Fatalf("요청이 나갔다: %+v", *calls)
	}
}
