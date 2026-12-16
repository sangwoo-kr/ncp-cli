// NCP API CLI — `ncp [--json] <service> <command> [args...]`
//
//	ncp                 서비스·커맨드 목록
//	ncp vpc list        VPC/subnet 조회 (셋업 확인용 smoke test)
//	ncp --json vpc list 같은 결과를 JSON 으로 (에이전트·jq 용)
//
// 자격증명은 셸 환경변수 또는 설정 파일에서 읽는다 (.env.example 참조).
// 커맨드를 실제로 실행할 때만 요구하므로, 키 없이도 usage 는 뜬다.

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/sangwoo-kr/ncp-cli/cmd"
)

func main() {
	// Ctrl+C 가 진행 중 HTTP 요청까지 끊기도록 context 로 전파한다.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	err := cmd.Execute(ctx)
	if err == nil {
		return
	}
	// 취소는 사용자가 만든 종료다. 신호로 죽었을 때와 같이 조용히 나간다.
	if errors.Is(err, context.Canceled) {
		os.Exit(130)
	}
	fmt.Fprintf(os.Stderr, "ncp: %s\n", message(err))
	os.Exit(1)
}

func message(err error) string {
	// 타임아웃은 원인 문장이 'context deadline exceeded' 뿐이라 어느 축이 틀렸는지 안 보인다.
	if errors.Is(err, context.DeadlineExceeded) {
		return "request timed out"
	}
	return err.Error()
}
