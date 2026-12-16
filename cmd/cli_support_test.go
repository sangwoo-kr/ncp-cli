package cmd

import "github.com/sangwoo-kr/ncp-cli/internal/api"

// signFor 는 테스트 하네스가 쓰는 자격증명으로 서명을 재계산한다.
func signFor(method, pathWithQuery, timestamp string) string {
	return api.Sign(method, pathWithQuery, timestamp, "test-access-key", "test-secret-key")
}
