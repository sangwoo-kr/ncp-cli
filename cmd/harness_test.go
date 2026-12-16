// cmd 레벨 테스트 하네스. root 를 버퍼에 붙여 실행한다 — fake client 로는 못 잡는 층을
// 통째로 지난다: flag 파싱 → 라우팅 → 인자 검증 → 자격증명 → 출력.

package cmd

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/sangwoo-kr/ncp-cli/internal/config"
)

// isolate 는 개발 머신의 설정 파일·셸 키를 테스트에서 떼어낸다. 빈 파일을 명시 지정해
// cwd 의 .env 와 ~/.config/ncp/env 탐색을 건너뛴다.
func isolate(t *testing.T) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "env")
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.FileVar, p)
	for _, k := range []string{
		"NCLOUD_ACCESS_KEY", "NCLOUD_SECRET_KEY", "NCLOUD_SITE", "NCP_REGION",
		"NCP_SECRETMANAGER_ENDPOINT", "GLOBAL_EDGE_SECRET_KEY",
	} {
		t.Setenv(k, "")
	}
}

func withKeys(t *testing.T) {
	t.Helper()
	t.Setenv("NCLOUD_ACCESS_KEY", "test-access-key")
	t.Setenv("NCLOUD_SECRET_KEY", "test-secret-key")
}

type result struct {
	stdout string
	stderr string
	err    error
}

func execute(t *testing.T, stdin io.Reader, args ...string) result {
	t.Helper()
	if args == nil {
		// SetArgs(nil) 이면 Cobra 가 os.Args 로 되돌아간다.
		args = []string{}
	}
	var out, errBuf bytes.Buffer
	root := newRoot()
	root.SetOut(&out)
	root.SetErr(&errBuf)
	if stdin != nil {
		root.SetIn(stdin)
	}
	root.SetArgs(args)
	err := root.ExecuteContext(t.Context())
	return result{stdout: out.String(), stderr: errBuf.String(), err: err}
}

func (r result) wantErr(t *testing.T, substr string) {
	t.Helper()
	if r.err == nil {
		t.Fatalf("에러를 기대했다 (%q)\n  stdout: %s", substr, r.stdout)
	}
	if !bytes.Contains([]byte(r.err.Error()), []byte(substr)) {
		t.Errorf("에러 메시지:\n  got  %s\n  want ...%s...", r.err.Error(), substr)
	}
}

func (r result) wantOK(t *testing.T) {
	t.Helper()
	if r.err != nil {
		t.Fatalf("예상치 못한 에러: %v\n  stderr: %s", r.err, r.stderr)
	}
}
