package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sangwoo-kr/ncp-cli/internal/api"
	"github.com/sangwoo-kr/ncp-cli/internal/config"
	"github.com/sangwoo-kr/ncp-cli/internal/output"
)

// App 은 커맨드들이 공유하는 상태 한 벌이다. package-level 변수를 두지 않기 위해 커맨드
// 생성 시 주입한다.
type App struct {
	JSON bool

	cfg    *config.Config
	client *api.Client
	region string
}

// connect 는 자격증명을 요구한다. root 의 PersistentPreRunE 가 leaf 커맨드에서만 부르므로
// 키 없이도 usage 와 라우팅 오류가 뜬다.
func (a *App) connect() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	// 키보다 먼저 본다 — 사이트를 잘못 적은 env 파일이면 키도 그 파일 것이다.
	site, err := api.ParseSite(cfg.Get("NCLOUD_SITE", ""))
	if err != nil {
		return err
	}
	accessKey, err := cfg.Require("NCLOUD_ACCESS_KEY")
	if err != nil {
		return err
	}
	secretKey, err := cfg.Require("NCLOUD_SECRET_KEY")
	if err != nil {
		return err
	}
	client, err := api.NewClient(site, accessKey, secretKey)
	if err != nil {
		return err
	}
	a.cfg, a.client, a.region = cfg, client, cfg.Get("NCP_REGION", "KR")
	return nil
}

func (a *App) emit(c *cobra.Command, data any, render func(io.Writer)) error {
	return output.Emit(c.OutOrStdout(), a.JSON, data, render)
}

// requireNonEmpty 는 usage 의 `<필수>` 자리에 빈 문자열이 온 것을 왕복 전에 거른다. `"$VAR"` 가
// 비면 빈 문자열이 들어오는데, 그대로 path 에 넣으면 상위 리소스(목록·버킷 루트)를 부르게 된다.
func requireNonEmpty(s spec, args []string) error {
	required := strings.Count(s.line, "<")
	for _, a := range args[:min(required, len(args))] {
		if a == "" {
			return fmt.Errorf("usage: ncp %s", s.line)
		}
	}
	return nil
}

// arg 는 없는 위치를 빈 문자열로 준다.
func arg(args []string, i int) string {
	if i < len(args) {
		return args[i]
	}
	return ""
}

// parseOptions 는 선택 인자를 전부 key=value 로 받는 커맨드용이다. 값에 '=' 가 들어갈 수 있어
// 첫 '=' 에서만 자른다.
func parseOptions(args, keys []string) (map[string]string, error) {
	opts := map[string]string{}
	for _, a := range args {
		k, v, found := strings.Cut(a, "=")
		if !found || !slices.Contains(keys, k) {
			names := make([]string, 0, len(keys))
			for _, k := range keys {
				names = append(names, k+"=")
			}
			return nil, fmt.Errorf("인자는 %s 중 하나다: '%s'", strings.Join(names, " "), a)
		}
		opts[k] = v
	}
	return opts, nil
}

// 값 인자를 '-' 로 받으면 stdin 에서 읽는다. argv 로 넘긴 값은 셸 히스토리와 같은 호스트의
// `ps` 출력에 남으므로, 시크릿 값을 받는 커맨드는 이 경로를 권한다.
func valueOrStdin(c *cobra.Command, v string) (string, error) {
	if v != "-" {
		return v, nil
	}
	return readStdin(c.InOrStdin())
}

// readSource 는 파일 경로 또는 '-'(stdin) 의 내용이다. what 은 파일이 없을 때 에러의 주어다.
func readSource(c *cobra.Command, what, src string) (string, error) {
	if src == "-" {
		return readStdin(c.InOrStdin())
	}
	b, err := os.ReadFile(src)
	if errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("%s 파일 '%s' 없음", what, src)
	}
	return string(b), err
}

func readStdin(r io.Reader) (string, error) {
	// TTY 면 입력이 오지 않는다. 사람에게는 멈춘 프롬프트, 에이전트에게는 원인이 안 보이는
	// 타임아웃이 되므로 기다리지 않고 끊는다.
	//
	// 판정 기준은 character device 라 `- < /dev/null` 도 걸린다. 빈 시크릿이 조용히 기록되는 쪽이
	// 나쁘므로 거부를 택했다. ioctl 기반 판정은 x/sys 의존이 필요해 이 규모에 맞지 않는다.
	if f, ok := r.(*os.File); ok {
		if st, err := f.Stat(); err == nil && st.Mode()&os.ModeCharDevice != 0 {
			return "", errors.New("stdin 이 터미널이다 — '-' 는 파이프나 리다이렉트로 값을 받는다")
		}
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	// `echo v | ncp ...` 의 끝 개행은 값의 일부가 아니다. 개행이 섞인 시크릿은 저장까지
	// 성공하고 쓰는 쪽의 인증 실패로만 드러난다. 중간 개행은 값의 일부라 건드리지 않고,
	// 끝 개행도 하나만 벗긴다.
	s := string(b)
	if rest, ok := strings.CutSuffix(s, "\n"); ok {
		s = strings.TrimSuffix(rest, "\r")
	}
	return s, nil
}
