package cmd

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sangwoo-kr/ncp-cli/internal/api"
)

// 역할 커맨드. 등록 순서는 newSubaccount 가 정한다.
func roleCommands(app *App) []*cobra.Command {
	sa := func() *api.SubAccount { return api.NewSubAccount(app.client) }

	// role-enable / role-disable 은 같은 PUT 에 쿼리 active 만 다르다 (바디가 아니라 쿼리다).
	roleState := func(s spec, active bool) *cobra.Command {
		return leaf(s, func(c *cobra.Command, args []string) error {
			ref := arg(args, 0)
			id, err := sa().ResolveRoleID(c.Context(), ref)
			if err != nil {
				return err
			}
			if err := sa().SetRoleState(c.Context(), id, active); err != nil {
				return err
			}
			return app.emit(c, roleStateResult{RoleNo: id, Active: active},
				func(w io.Writer) { fmt.Fprintf(w, "%s → %s\n", ref, activeWord(active)) })
		})
	}

	return []*cobra.Command{
		leaf(spec{line: "subaccount roles [searchWord]", describe: "역할 목록 — lastUse 로 미사용 역할을 가려낸다", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				word := arg(args, 0)
				roles, err := sa().Roles(c.Context(), word)
				if err != nil {
					return err
				}
				return app.emit(c, roles, func(w io.Writer) { renderRoles(w, roles, word) })
			}),

		leaf(spec{line: "subaccount role-get <roleName|roleNo>", describe: "역할 상세 — 정책·적용 대상 포함", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				id, err := sa().ResolveRoleID(c.Context(), arg(args, 0))
				if err != nil {
					return err
				}
				d, err := sa().Role(c.Context(), id)
				if err != nil {
					return err
				}
				return app.emit(c, d, func(w io.Writer) { renderRole(w, d) })
			}),

		leaf(spec{line: "subaccount role-create <roleName> <Server|Account|Service> [desc]", describe: "역할 생성 — 정책은 role-policy-add, 적용 대상은 콘솔에서", min: 2, max: -1},
			func(c *cobra.Command, args []string) error {
				name := args[0]
				roleType, err := api.NormalizeRoleType(args[1])
				if err != nil {
					return err
				}
				d, err := sa().CreateRole(c.Context(), name, roleType, strings.Join(args[2:], " "))
				if err != nil {
					return err
				}
				id := api.Str(d, "id")
				return app.emit(c, roleCreateResult{RoleName: name, RoleType: roleType, RoleNo: id}, func(w io.Writer) {
					fmt.Fprintf(w, "created %s [%s] id=%s\n", name, roleType, id)
					if roleType == "Account" {
						fmt.Fprintln(w, "session 3600s — 변경은 콘솔에서")
					}
					fmt.Fprintf(w, "정책 부여: ncp subaccount role-policy-add %s <policyName>\n", name)
				})
			}),

		leaf(spec{line: "subaccount role-rm <roleName|roleNo>", describe: "역할 삭제 — 되돌릴 수 없다", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				ref := arg(args, 0)
				id, err := sa().ResolveRoleID(c.Context(), ref)
				if err != nil {
					return err
				}
				if err := sa().DeleteRole(c.Context(), id); err != nil {
					return err
				}
				return app.emit(c, roleDeleteResult{RoleNo: id, Deleted: true},
					func(w io.Writer) { fmt.Fprintf(w, "%s 삭제됨\n", ref) })
			}),

		roleState(spec{line: "subaccount role-enable <roleName|roleNo>", describe: "역할 활성화", min: 0, max: 1}, true),
		roleState(spec{line: "subaccount role-disable <roleName|roleNo>", describe: "역할 비활성화 — Server 는 키 무효화, Account 는 강제 로그아웃, Service 는 앱 중단 가능", min: 0, max: 1}, false),

		policyOp(app, spec{line: "subaccount role-policy-add <roleName|roleNo> <policyName|policyId>...", describe: "역할에 정책 할당", min: 2, max: -1}, true, true),
		policyOp(app, spec{line: "subaccount role-policy-rm <roleName|roleNo> <policyName|policyId>...", describe: "역할에서 정책 해제", min: 2, max: -1}, false, true),
	}
}

type roleCreateResult struct {
	RoleName string `json:"roleName"`
	RoleType string `json:"roleType"`
	RoleNo   string `json:"roleNo"`
}

type roleDeleteResult struct {
	RoleNo  string `json:"roleNo"`
	Deleted bool   `json:"deleted"`
}

type roleStateResult struct {
	RoleNo string `json:"roleNo"`
	Active bool   `json:"active"`
}

func renderRoles(w io.Writer, roles []map[string]any, word string) {
	if len(roles) == 0 {
		if word != "" {
			fmt.Fprintf(w, "(역할 '%s' 검색 결과 없음)\n", word)
		} else {
			fmt.Fprintln(w, "(역할 없음)")
		}
		return
	}
	for _, r := range roles {
		fmt.Fprintf(w, "%s [%s] %s created=%s lastUse=%s id=%s\n",
			api.Str(r, "roleName"), api.Str(r, "roleType"), activeWord(api.Bool(r, "active")),
			api.Str(r, "createTime"), dash(r, "lastUseTime"), api.Str(r, "roleNo"))
	}
}

func renderRole(w io.Writer, d map[string]any) {
	r := rows{w: w, width: 14}

	r.put("roleName", api.Str(d, "roleName"))
	r.put("roleNo", api.Str(d, "roleNo"))
	r.put("type", api.Str(d, "roleType"))
	if api.Truthy(d, "sessionExpirationSec") {
		r.put("session", api.Str(d, "sessionExpirationSec")+"s")
	}
	r.put("active", activeWord(api.Bool(d, "active")))
	r.put("desc", orDash(api.Str(d, "descCont")))
	r.put("created", api.Str(d, "createTime"))
	r.put("modified", api.Str(d, "modifiedTime"))
	r.put("last use", dash(d, "lastUseTime"))
	r.put("nrn", api.Str(d, "nrn"))
	for _, p := range api.Objs(d, "policies") {
		r.putf("policy", "%s [%s] id=%s", api.Str(p, "policyName"), api.Str(p, "policyType"), api.Str(p, "policyId"))
	}
	// entityType/entityId 는 문서가 지원 종료 예정이라 밝혀 type/id 만 쓴다.
	for _, e := range api.Objs(d, "entities") {
		r.putf("entity", "%s %s", api.Str(e, "type"), api.Str(e, "id"))
	}
}
