package cmd

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sangwoo-kr/ncp-cli/internal/api"
)

// 커맨드 등록 순서가 usage 트리와 `usage: ncp subaccount <a | b>` 에 그대로 노출된다.
// 역할 커맨드는 subaccount_role.go 에 있지만 순서는 여기서 정한다.
func newSubaccount(app *App) *cobra.Command {
	sa := func() *api.SubAccount { return api.NewSubAccount(app.client) }

	subs := []*cobra.Command{
		leaf(spec{line: "subaccount list", describe: "서브 계정 목록", min: 0, max: 0},
			func(c *cobra.Command, _ []string) error {
				accounts, err := sa().Accounts(c.Context())
				if err != nil {
					return err
				}
				return app.emit(c, accounts, func(w io.Writer) { renderAccountList(w, accounts) })
			}),

		leaf(spec{line: "subaccount get <loginId|id>", describe: "서브 계정 상세 — 접근 제한·그룹·정책 포함", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				id, err := sa().ResolveAccountID(c.Context(), arg(args, 0))
				if err != nil {
					return err
				}
				d, err := sa().Account(c.Context(), id)
				if err != nil {
					return err
				}
				return app.emit(c, d, func(w io.Writer) { renderAccount(w, d) })
			}),

		accountRead(app, spec{line: "subaccount console-access <loginId|id>", describe: "콘솔 접근 규칙 — 허용 IP 대역", min: 0, max: 1},
			(*api.SubAccount).ConsoleAccessRule, renderConsoleAccess),
		accountRead(app, spec{line: "subaccount api-access <loginId|id>", describe: "API 접근 규칙 — 허용 IP·VPC·서버", min: 0, max: 1},
			(*api.SubAccount).APIAccessRule, renderAPIAccess),
		accountRead(app, spec{line: "subaccount last-access <loginId|id>", describe: "최종 접속 — 로그인·Git 로그인·Access Key 마지막 사용", min: 0, max: 1},
			(*api.SubAccount).LastAccessSummary, renderLastAccess),

		leaf(spec{line: "subaccount create <loginId> <name> [memo]", describe: "API 전용 서브 계정 생성 — 콘솔 접근 없음, 정책은 policy-add 로 부여", min: 2, max: -1},
			func(c *cobra.Command, args []string) error {
				loginID, name := args[0], args[1]
				d, err := sa().CreateAccount(c.Context(), loginID, name, strings.Join(args[2:], " "))
				if err != nil {
					return err
				}
				// 응답의 generatedPassword 는 싣지 않는다 — 콘솔 접근이 없어 쓸 데가 없다.
				id := api.Str(d, "id")
				return app.emit(c, accountCreateResult{LoginID: loginID, SubAccountID: id}, func(w io.Writer) {
					fmt.Fprintf(w, "created %s id=%s\n", loginID, id)
					fmt.Fprintf(w, "정책 부여: ncp subaccount policy-add %s <policyName>\n", loginID)
					fmt.Fprintf(w, "키 발급:   ncp subaccount key-create %s\n", loginID)
				})
			}),

		leaf(spec{line: "subaccount rm <loginId|id>", describe: "서브 계정 삭제 — 되돌릴 수 없다", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				ref := arg(args, 0)
				id, err := sa().ResolveAccountID(c.Context(), ref)
				if err != nil {
					return err
				}
				if err := sa().DeleteAccount(c.Context(), id); err != nil {
					return err
				}
				return app.emit(c, accountDeleteResult{SubAccountID: id, Deleted: true},
					func(w io.Writer) { fmt.Fprintf(w, "%s 삭제됨\n", ref) })
			}),

		leaf(spec{line: "subaccount keys <loginId|id>", describe: "서브 계정 Access Key 목록 (Secret Key 는 조회 불가)", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				id, err := sa().ResolveAccountID(c.Context(), arg(args, 0))
				if err != nil {
					return err
				}
				keys, err := sa().Keys(c.Context(), id)
				if err != nil {
					return err
				}
				return app.emit(c, keys, func(w io.Writer) { renderKeys(w, keys) })
			}),

		leaf(spec{line: "subaccount key-create <loginId|id>", describe: "Access Key 발급 — Secret Key 는 이 출력에서만 볼 수 있다", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				id, err := sa().ResolveAccountID(c.Context(), arg(args, 0))
				if err != nil {
					return err
				}
				d, err := sa().CreateKey(c.Context(), id)
				if err != nil {
					return err
				}
				res := keyCreateResult{AccessKey: api.Str(d, "accessKey"), SecretKey: api.Str(d, "keySecret")}
				return app.emit(c, res, func(w io.Writer) {
					fmt.Fprintf(w, "accessKey  %s\n", res.AccessKey)
					fmt.Fprintf(w, "secretKey  %s\n", res.SecretKey)
				})
			}),

		// key-enable / key-disable 은 같은 PUT 에 active 만 다르다.
		keyState(app, spec{line: "subaccount key-enable <loginId|id> <accessKey>", describe: "Access Key 활성화", min: 2, max: 2}, true),
		keyState(app, spec{line: "subaccount key-disable <loginId|id> <accessKey>", describe: "Access Key 비활성화 — 삭제 전 안전 확인용", min: 2, max: 2}, false),

		leaf(spec{line: "subaccount key-rm <loginId|id> <accessKey>", describe: "Access Key 삭제 — 되돌릴 수 없다", min: 2, max: 2},
			func(c *cobra.Command, args []string) error {
				id, err := sa().ResolveAccountID(c.Context(), args[0])
				if err != nil {
					return err
				}
				if err := sa().DeleteKey(c.Context(), id, args[1]); err != nil {
					return err
				}
				return app.emit(c, keyDeleteResult{SubAccountID: id, AccessKey: args[1], Deleted: true},
					func(w io.Writer) { fmt.Fprintf(w, "%s 삭제됨\n", args[1]) })
			}),

		policyOp(app, spec{line: "subaccount policy-add <loginId|id> <policyName|policyId>...", describe: "서브 계정에 정책 할당", min: 2, max: -1}, true, false),
		policyOp(app, spec{line: "subaccount policy-rm <loginId|id> <policyName|policyId>...", describe: "서브 계정에서 정책 해제", min: 2, max: -1}, false, false),
	}

	subs = append(subs, roleCommands(app)...)

	subs = append(subs,
		leaf(spec{line: "subaccount groups", describe: "그룹 목록", min: 0, max: 0},
			func(c *cobra.Command, _ []string) error {
				groups, err := sa().Groups(c.Context())
				if err != nil {
					return err
				}
				return app.emit(c, groups, func(w io.Writer) { renderGroups(w, groups) })
			}),
	)
	subs = append(subs, groupCommands(app)...)

	subs = append(subs,
		leaf(spec{line: "subaccount policies [searchWord]", describe: "정책 목록 — 관리형 정책이 수백 개라 이름 검색 권장", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				word := arg(args, 0)
				policies, err := sa().Policies(c.Context(), word)
				if err != nil {
					return err
				}
				return app.emit(c, policies, func(w io.Writer) { renderPolicies(w, policies, word) })
			}),
	)
	subs = append(subs, policyCommands(app)...)

	return service("subaccount", "Sub Account — 서브 계정·역할·그룹·정책 조회, Access Key·정책·역할·그룹 관리", subs...)
}

func accountRead(app *App, s spec, get func(*api.SubAccount, context.Context, string) (map[string]any, error),
	render func(io.Writer, map[string]any)) *cobra.Command {
	return leaf(s, func(c *cobra.Command, args []string) error {
		sa := api.NewSubAccount(app.client)
		id, err := sa.ResolveAccountID(c.Context(), arg(args, 0))
		if err != nil {
			return err
		}
		d, err := get(sa, c.Context(), id)
		if err != nil {
			return err
		}
		return app.emit(c, d, func(w io.Writer) { render(w, d) })
	})
}

func keyState(app *App, s spec, active bool) *cobra.Command {
	return leaf(s, func(c *cobra.Command, args []string) error {
		sa := api.NewSubAccount(app.client)
		id, err := sa.ResolveAccountID(c.Context(), args[0])
		if err != nil {
			return err
		}
		if err := sa.SetKeyState(c.Context(), id, args[1], active); err != nil {
			return err
		}
		return app.emit(c, keyStateResult{SubAccountID: id, AccessKey: args[1], Active: active},
			func(w io.Writer) { fmt.Fprintf(w, "%s → %s\n", args[1], activeWord(active)) })
	})
}

// policyOp — 정책 할당/해제는 계정·역할 모두 `{ policyIdList }` 바디에 메서드만 다르다.
func policyOp(app *App, s spec, attach, forRole bool) *cobra.Command {
	verb := "해제됨"
	if attach {
		verb = "할당됨"
	}
	return leaf(s, func(c *cobra.Command, args []string) error {
		sa := api.NewSubAccount(app.client)

		var id string
		var err error
		if forRole {
			id, err = sa.ResolveRoleID(c.Context(), args[0])
		} else {
			id, err = sa.ResolveAccountID(c.Context(), args[0])
		}
		if err != nil {
			return err
		}

		policyIDs, err := sa.ResolvePolicyIDs(c.Context(), args[1:])
		if err != nil {
			return err
		}
		if forRole {
			err = sa.SetRolePolicies(c.Context(), id, policyIDs, attach)
		} else {
			err = sa.SetAccountPolicies(c.Context(), id, policyIDs, attach)
		}
		if err != nil {
			return err
		}
		return app.emit(c, policyOpResult{ID: id, PolicyIDList: policyIDs}, func(w io.Writer) {
			fmt.Fprintf(w, "%s 정책 %s: %s\n", args[0], verb, strings.Join(args[1:], ", "))
		})
	})
}

type accountCreateResult struct {
	LoginID      string `json:"loginId"`
	SubAccountID string `json:"subAccountId"`
}

type accountDeleteResult struct {
	SubAccountID string `json:"subAccountId"`
	Deleted      bool   `json:"deleted"`
}

type keyCreateResult struct {
	AccessKey string `json:"accessKey"`
	SecretKey string `json:"secretKey"`
}

type keyStateResult struct {
	SubAccountID string `json:"subAccountId"`
	AccessKey    string `json:"accessKey"`
	Active       bool   `json:"active"`
}

type keyDeleteResult struct {
	SubAccountID string `json:"subAccountId"`
	AccessKey    string `json:"accessKey"`
	Deleted      bool   `json:"deleted"`
}

type policyOpResult struct {
	ID           string   `json:"id"`
	PolicyIDList []string `json:"policyIdList"`
}

func accessSummary(d map[string]any) string {
	modes := []string{}
	if api.Bool(d, "canConsoleAccess") {
		modes = append(modes, "console")
	}
	if api.Bool(d, "canAPIGatewayAccess") {
		modes = append(modes, "api")
	}
	if len(modes) == 0 {
		return "-"
	}
	return strings.Join(modes, "+")
}

func renderAccountList(w io.Writer, accounts []map[string]any) {
	if len(accounts) == 0 {
		fmt.Fprintln(w, "(서브 계정 없음)")
		return
	}
	for _, a := range accounts {
		fmt.Fprintf(w, "%s [%s] %s access=%s created=%s id=%s\n",
			api.Str(a, "loginId"), activeWord(api.Bool(a, "active")), api.Str(a, "name"),
			accessSummary(a), api.Str(a, "createTime"), api.Str(a, "subAccountId"))
	}
}

func renderAccount(w io.Writer, d map[string]any) {
	r := rows{w: w, width: 14}

	r.put("loginId", api.Str(d, "loginId"))
	r.put("subAccountId", api.Str(d, "subAccountId"))
	r.put("name", api.Str(d, "name"))
	r.put("email", orDash(api.Str(d, "email")))
	r.put("active", activeWord(api.Bool(d, "active")))
	r.put("access", accessSummary(d))
	if api.Bool(d, "useConsolePermitIp") {
		r.put("console ip", strings.Join(api.StrList(d, "consolePermitIps"), ", "))
	}
	if api.Bool(d, "useApiAllowSource") {
		sources := []string{}
		for _, s := range api.Objs(d, "apiAllowSources") {
			sources = append(sources, api.Str(s, "type")+":"+api.Str(s, "source"))
		}
		r.put("api source", strings.Join(sources, ", "))
	}
	r.put("memo", orDash(api.Str(d, "memo")))
	r.put("created", api.Str(d, "createTime"))
	r.put("modified", api.Str(d, "modifiedTime"))
	r.put("last login", dash(d, "lastLoginTime"))
	r.put("nrn", api.Str(d, "nrn"))
	for _, g := range api.Objs(d, "groups") {
		r.putf("group", "%s id=%s", api.Str(g, "groupName"), api.Str(g, "groupId"))
	}
	for _, p := range api.Objs(d, "policies") {
		r.putf("policy", "%s [%s] id=%s", api.Str(p, "policyName"), api.Str(p, "policyType"), api.Str(p, "policyId"))
	}
}

func renderConsoleAccess(w io.Writer, d map[string]any) {
	if !api.Bool(d, "useConsolePermitIp") {
		fmt.Fprintln(w, "console ip  제한 없음")
		return
	}
	fmt.Fprintf(w, "console ip  %s\n", orDash(strings.Join(api.StrList(d, "consolePermitIps"), ", ")))
}

func renderAPIAccess(w io.Writer, d map[string]any) {
	if !api.Bool(d, "useApiAllowSource") {
		fmt.Fprintln(w, "api source  제한 없음")
		return
	}
	sources := api.Objs(d, "apiAllowSources")
	if len(sources) == 0 {
		fmt.Fprintln(w, "api source  -")
	}
	for _, s := range sources {
		fmt.Fprintf(w, "api source  %s %s\n", api.Str(s, "type"), api.Str(s, "source"))
	}
}

func renderLastAccess(w io.Writer, d map[string]any) {
	r := rows{w: w, width: 12}

	r.put("last login", dash(d, "lastLogin"))
	r.put("last git", dash(d, "lastGitLogin"))
	r.put("unused days", dash(d, "unusedDays"))
	keys := api.Objs(d, "lastAccessKeyUsed")
	if len(keys) == 0 {
		r.put("access key", "-")
	}
	for _, k := range keys {
		r.putf("access key", "%s used=%s", api.Str(k, "accessKey"), dash(k, "lastUsed"))
	}
}

func renderKeys(w io.Writer, keys []map[string]any) {
	if len(keys) == 0 {
		fmt.Fprintln(w, "(Access Key 없음)")
		return
	}
	for _, k := range keys {
		fmt.Fprintf(w, "%s [%s] created=%s\n",
			api.Str(k, "accessKey"), activeWord(api.Bool(k, "active")), api.Str(k, "createTime"))
	}
}

func renderGroups(w io.Writer, groups []map[string]any) {
	if len(groups) == 0 {
		fmt.Fprintln(w, "(그룹 없음)")
		return
	}
	for _, g := range groups {
		fmt.Fprintf(w, "%s id=%s\n", api.Str(g, "groupName"), api.Str(g, "groupId"))
	}
}

func renderPolicies(w io.Writer, policies []map[string]any, word string) {
	if len(policies) == 0 {
		if word != "" {
			fmt.Fprintf(w, "(정책 '%s' 검색 결과 없음)\n", word)
		} else {
			fmt.Fprintln(w, "(정책 없음)")
		}
		return
	}
	for _, p := range policies {
		fmt.Fprintf(w, "%s [%s] id=%s\n", api.Str(p, "policyName"), api.Str(p, "policyType"), api.Str(p, "policyId"))
		if desc := api.Str(p, "policyDesc"); desc != "" {
			fmt.Fprintf(w, "  %s\n", desc)
		}
	}
}
