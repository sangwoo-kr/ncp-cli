package cmd

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sangwoo-kr/ncp-cli/internal/api"
)

// 그룹 커맨드. 등록 순서는 newSubaccount 가 정한다.
func groupCommands(app *App) []*cobra.Command {
	sa := func() *api.SubAccount { return api.NewSubAccount(app.client) }

	return []*cobra.Command{
		leaf(spec{line: "subaccount group-get <groupName|groupId>", describe: "그룹 상세 — 소속 서브 계정·정책 포함", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				id, err := sa().ResolveGroupID(c.Context(), arg(args, 0))
				if err != nil {
					return err
				}
				d, err := sa().Group(c.Context(), id)
				if err != nil {
					return err
				}
				return app.emit(c, d, func(w io.Writer) { renderGroup(w, d) })
			}),

		leaf(spec{line: "subaccount group-create <groupName>", describe: "그룹 생성 — 서브 계정은 group-member-add, 정책은 group-policy-add 로", min: 1, max: 1},
			func(c *cobra.Command, args []string) error {
				name := args[0]
				d, err := sa().CreateGroup(c.Context(), name)
				if err != nil {
					return err
				}
				id := api.Str(d, "id")
				return app.emit(c, groupCreateResult{GroupName: name, GroupID: id}, func(w io.Writer) {
					fmt.Fprintf(w, "created %s id=%s\n", name, id)
					fmt.Fprintf(w, "계정 추가: ncp subaccount group-member-add %s <loginId>\n", name)
					fmt.Fprintf(w, "정책 부여: ncp subaccount group-policy-add %s <policyName>\n", name)
				})
			}),

		leaf(spec{line: "subaccount group-rm <groupName|groupId>", describe: "그룹 삭제 — 되돌릴 수 없다", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				ref := arg(args, 0)
				id, err := sa().ResolveGroupID(c.Context(), ref)
				if err != nil {
					return err
				}
				if err := sa().DeleteGroup(c.Context(), id); err != nil {
					return err
				}
				return app.emit(c, groupDeleteResult{GroupID: id, Deleted: true},
					func(w io.Writer) { fmt.Fprintf(w, "%s 삭제됨\n", ref) })
			}),

		groupMemberOp(app, spec{line: "subaccount group-member-add <groupName|groupId> <loginId|id>...", describe: "그룹에 서브 계정 추가 — 서브 계정당 그룹 10개까지", min: 2, max: -1}, true),
		groupMemberOp(app, spec{line: "subaccount group-member-rm <groupName|groupId> <loginId|id>...", describe: "그룹에서 서브 계정 제외", min: 2, max: -1}, false),

		groupPolicyOp(app, spec{line: "subaccount group-policy-add <groupName|groupId> <policyName|policyId>...", describe: "그룹에 정책 할당", min: 2, max: -1}, true),
		groupPolicyOp(app, spec{line: "subaccount group-policy-rm <groupName|groupId> <policyName|policyId>...", describe: "그룹에서 정책 해제", min: 2, max: -1}, false),
	}
}

func groupMemberOp(app *App, s spec, attach bool) *cobra.Command {
	verb := "제외됨"
	if attach {
		verb = "추가됨"
	}
	return leaf(s, func(c *cobra.Command, args []string) error {
		sa := api.NewSubAccount(app.client)
		id, err := sa.ResolveGroupID(c.Context(), args[0])
		if err != nil {
			return err
		}
		accountIDs, err := sa.ResolveAccountIDs(c.Context(), args[1:])
		if err != nil {
			return err
		}
		if err := sa.SetGroupMembers(c.Context(), id, accountIDs, attach); err != nil {
			return err
		}
		return app.emit(c, groupMemberResult{GroupID: id, SubAccountIDList: accountIDs}, func(w io.Writer) {
			fmt.Fprintf(w, "%s 서브 계정 %s: %s\n", args[0], verb, strings.Join(args[1:], ", "))
		})
	})
}

func groupPolicyOp(app *App, s spec, attach bool) *cobra.Command {
	verb := "해제됨"
	if attach {
		verb = "할당됨"
	}
	return leaf(s, func(c *cobra.Command, args []string) error {
		sa := api.NewSubAccount(app.client)
		id, err := sa.ResolveGroupID(c.Context(), args[0])
		if err != nil {
			return err
		}
		policyIDs, err := sa.ResolvePolicyIDs(c.Context(), args[1:])
		if err != nil {
			return err
		}
		if err := sa.SetGroupPolicies(c.Context(), id, policyIDs, attach); err != nil {
			return err
		}
		return app.emit(c, policyOpResult{ID: id, PolicyIDList: policyIDs}, func(w io.Writer) {
			fmt.Fprintf(w, "%s 정책 %s: %s\n", args[0], verb, strings.Join(args[1:], ", "))
		})
	})
}

type groupCreateResult struct {
	GroupName string `json:"groupName"`
	GroupID   string `json:"groupId"`
}

type groupDeleteResult struct {
	GroupID string `json:"groupId"`
	Deleted bool   `json:"deleted"`
}

type groupMemberResult struct {
	GroupID          string   `json:"groupId"`
	SubAccountIDList []string `json:"subAccountIdList"`
}

func renderGroup(w io.Writer, d map[string]any) {
	r := rows{w: w, width: 12}

	r.put("groupName", api.Str(d, "groupName"))
	r.put("groupId", api.Str(d, "groupId"))
	r.put("nrn", api.Str(d, "nrn"))
	for _, a := range api.Objs(d, "subAccounts") {
		r.putf("member", "%s %s id=%s", api.Str(a, "loginId"), api.Str(a, "name"), api.Str(a, "subAccountId"))
	}
	for _, p := range api.Objs(d, "policies") {
		r.putf("policy", "%s [%s] id=%s", api.Str(p, "policyName"), api.Str(p, "policyType"), api.Str(p, "policyId"))
	}
}
