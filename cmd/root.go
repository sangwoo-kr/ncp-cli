// Cobra wiring. 커맨드 트리·인자 검증·출력은 여기, HTTP 와 서명은 internal/api 가 담당한다.
//
// Cobra 기본 동작 중 여덟 개를 끈다. usage 출력이 CLI 의 계약이고, 기본값들이
// 그것을 조용히 덮는다 — 에러 프리픽스, help 형식, unknown 커맨드 문장, flag 오타 문장,
// 커맨드 정렬, 인자 개수 검증 문장, usage 재출력, completion 서브커맨드.

package cmd

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sangwoo-kr/ncp-cli/internal/api"
)

func Execute(ctx context.Context) error {
	return newRoot().ExecuteContext(ctx)
}

func newRoot() *cobra.Command {
	// 등록 순서가 usage 트리와 `usage: ncp vpc <a | b>` 에 그대로 노출된다.
	cobra.EnableCommandSorting = false

	app := &App{}

	root := &cobra.Command{
		Use:           "ncp",
		Args:          cobra.ArbitraryArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		// 자격증명은 커맨드 실행 직전에만 요구한다 — 키 없이도 usage 가 떠야 한다.
		// 서브커맨드를 가진 커맨드(root·서비스 parent)는 라우팅 오류 경로라 건너뛴다.
		PersistentPreRunE: func(c *cobra.Command, _ []string) error {
			if c.HasSubCommands() {
				return nil
			}
			return app.connect()
		},
	}

	root.RunE = func(c *cobra.Command, args []string) error {
		if len(args) == 0 {
			fmt.Fprintln(c.OutOrStdout(), renderUsage(root))
			return nil
		}
		return fmt.Errorf("unknown service '%s'\n\n%s", args[0], renderUsage(root))
	}

	root.PersistentFlags().BoolVar(&app.JSON, "json", false, "결과를 JSON 으로 출력")
	root.CompletionOptions.DisableDefaultCmd = true

	// --help / -h. HelpFunc 은 자식이 상속하므로 `ncp vpc --help` 도 전체 트리를 낸다.
	root.SetHelpFunc(func(c *cobra.Command, _ []string) {
		fmt.Fprintln(c.OutOrStdout(), renderUsage(root))
	})
	root.SetHelpCommand(&cobra.Command{
		Use:    "help",
		Hidden: true,
		Args:   cobra.ArbitraryArgs,
		// 서브커맨드가 없어 root 의 가드를 통과해 버린다. no-op 로 덮어 키 없이도 뜨게 한다.
		PersistentPreRunE: func(*cobra.Command, []string) error { return nil },
		Run: func(c *cobra.Command, _ []string) {
			fmt.Fprintln(c.OutOrStdout(), renderUsage(root))
		},
	})
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return rewriteFlagError(err) })

	root.AddCommand(
		newVPC(app),
		newACG(app),
		newServer(app),
		newPG(app),
		newSecret(app),
		newEdge(app),
		newSubaccount(app),
		newNKS(app),
		newBilling(app),
		newInsight(app),
		newLogs(app),
		newFunctions(app),
		newObject(app),
		newTracer(app),
		newSens(app),
	)
	return root
}

// spec 은 usage 트리 렌더링과 인자 개수 검증이 같은 문자열 하나를 쓰게 한다.
// max < 0 은 가변 인자다.
type spec struct {
	line     string
	describe string
	min, max int
}

type runFunc func(*cobra.Command, []string) error

func leaf(s spec, run runFunc) *cobra.Command {
	fields := strings.Fields(s.line)
	c := &cobra.Command{
		Use:           fields[1],
		Short:         s.describe,
		Args:          cobra.ArbitraryArgs,
		Annotations:   map[string]string{"line": s.line},
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(c *cobra.Command, args []string) error {
			if len(args) < s.min || (s.max >= 0 && len(args) > s.max) {
				return fmt.Errorf("usage: ncp %s", s.line)
			}
			return run(c, args)
		},
	}
	return c
}

func service(name, describe string, subs ...*cobra.Command) *cobra.Command {
	c := &cobra.Command{
		Use:           name,
		Short:         describe,
		Args:          cobra.ArbitraryArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(c *cobra.Command, _ []string) error {
			names := make([]string, 0, len(c.Commands()))
			for _, sc := range c.Commands() {
				names = append(names, sc.Name())
			}
			return fmt.Errorf("usage: ncp %s <%s>", name, strings.Join(names, " | "))
		},
	}
	c.AddCommand(subs...)
	return c
}

// usage 문자열은 전부 ASCII 라 %-Ns 패딩이 글자 수와 일치한다. describe 는 한글이
// 섞이지만 줄 끝에만 오므로 패딩 대상이 아니다 — %-Ns 는 바이트를 세므로 한글에 쓰면 어긋난다.
func renderUsage(root *cobra.Command) string {
	var b strings.Builder
	b.WriteString("사용법: ncp [--json] <service> <command> [args...]\n\n")
	for _, svc := range root.Commands() {
		if svc.Hidden {
			continue
		}
		fmt.Fprintf(&b, "  %-10s %s\n", svc.Name(), svc.Short)
		for _, c := range svc.Commands() {
			fmt.Fprintf(&b, "    %-36s %s\n", c.Annotations["line"], c.Short)
		}
	}
	b.WriteString("\n옵션:     --json  결과를 JSON 으로 출력 (안내·경고는 stderr 로 분리된다)\n")
	b.WriteString("          값 인자에 '-' 를 주면 stdin 에서 읽는다 (`ncp secret set foo -`)\n")
	b.WriteString("\n환경변수: NCLOUD_ACCESS_KEY / NCLOUD_SECRET_KEY / NCP_REGION(기본 KR)\n")
	b.WriteString("          NCLOUD_SITE(기본 public) — " + strings.Join(api.SiteNames(), " | ") + " (키를 발급한 사이트)\n")
	// 기본 엔드포인트로는 KMS 격리 키 시크릿이 조용히 안 보인다. 증상이 무증상이라 여기 노출한다.
	b.WriteString("          NCP_SECRETMANAGER_ENDPOINT — KMS 격리 키·일본 리전 (.env.example 참조)")
	return b.String()
}

// pflag 와 node:util parseArgs 의 문장이 다르다. 오타를 positional 로 흘리지 않는다는 성질은
// 양쪽이 같으므로 문장만 맞춘다.
func rewriteFlagError(err error) error {
	m := err.Error()
	if rest, ok := strings.CutPrefix(m, "unknown flag: "); ok {
		return unknownOption(rest)
	}
	if rest, ok := strings.CutPrefix(m, "unknown shorthand flag: "); ok {
		if i := strings.LastIndex(rest, " in "); i >= 0 {
			return unknownOption(rest[i+len(" in "):])
		}
	}
	return err
}

func unknownOption(flag string) error {
	return fmt.Errorf(
		"Unknown option '%s'. To specify a positional argument starting with a '-', "+
			"place it at the end of the command after '--', as in '-- %q'", flag, flag)
}
