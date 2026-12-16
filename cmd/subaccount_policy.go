package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sangwoo-kr/ncp-cli/internal/api"
)

// 사용자 정의 정책 커맨드. 등록 순서는 newSubaccount 가 정한다.
// policy-rm 은 이미 "서브 계정에서 정책 해제" 라 정책 삭제는 policy-delete 다.
func policyCommands(app *App) []*cobra.Command {
	sa := func() *api.SubAccount { return api.NewSubAccount(app.client) }

	return []*cobra.Command{
		leaf(spec{line: "subaccount policy-get <policyName|policyId>", describe: "정책 상세 — NRN·권한 본문 포함", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				id, err := sa().ResolvePolicyID(c.Context(), arg(args, 0))
				if err != nil {
					return err
				}
				d, err := sa().Policy(c.Context(), id)
				if err != nil {
					return err
				}
				return app.emit(c, d, func(w io.Writer) { renderPolicy(w, d) })
			}),

		leaf(spec{line: "subaccount policy-validate <file|->", describe: "정책 JSON 유효성 확인 — 생성하지 않는다. 유효하지 않으면 exit 1", min: 1, max: 1},
			func(c *cobra.Command, args []string) error {
				body, err := readPolicyBody(c, args[0])
				if err != nil {
					return err
				}
				d, err := sa().ValidatePolicy(c.Context(), body)
				if err != nil {
					return err
				}
				if err := app.emit(c, d, func(w io.Writer) { renderPolicyValidation(w, d) }); err != nil {
					return err
				}
				if !api.Bool(d, "success") {
					return fmt.Errorf("정책 '%s' 유효하지 않음", body.PolicyName)
				}
				return nil
			}),

		leaf(spec{line: "subaccount policy-create <file|->", describe: "사용자 정의 정책 생성 — 본문은 createpolicy 요청 바디 JSON", min: 1, max: 1},
			func(c *cobra.Command, args []string) error {
				body, err := readPolicyBody(c, args[0])
				if err != nil {
					return err
				}
				d, err := sa().CreatePolicy(c.Context(), body)
				if err != nil {
					return err
				}
				res := policyWriteResult{
					PolicyID:          api.Str(d, "policyId"),
					PolicyName:        api.Str(d, "policyName"),
					ValidationDetails: api.Objs(d, "validationResult", "details"),
				}
				return app.emit(c, res, func(w io.Writer) {
					fmt.Fprintf(w, "created %s id=%s\n", res.PolicyName, res.PolicyID)
					renderValidationDetails(w, res.ValidationDetails)
					fmt.Fprintf(w, "확인:      ncp subaccount policy-get %s\n", res.PolicyName)
					fmt.Fprintf(w, "정책 부여: ncp subaccount policy-add <loginId> %s\n", res.PolicyName)
				})
			}),

		leaf(spec{line: "subaccount policy-update <file|->", describe: "정책 권한·설명 교체 — 대상은 파일의 policyName, 할당된 정책도 바꿀 수 있다", min: 1, max: 1},
			func(c *cobra.Command, args []string) error {
				body, err := readPolicyBody(c, args[0])
				if err != nil {
					return err
				}
				id, err := sa().ResolvePolicyID(c.Context(), body.PolicyName)
				if err != nil {
					return err
				}
				d, err := sa().UpdatePolicy(c.Context(), id, body)
				if err != nil {
					return err
				}
				res := policyWriteResult{
					PolicyID:          api.Str(d, "policyId"),
					PolicyName:        body.PolicyName,
					ValidationDetails: api.Objs(d, "validationResult", "details"),
				}
				return app.emit(c, res, func(w io.Writer) {
					fmt.Fprintf(w, "updated %s id=%s\n", res.PolicyName, res.PolicyID)
					renderValidationDetails(w, res.ValidationDetails)
				})
			}),

		leaf(spec{line: "subaccount policy-delete <policyName|policyId>", describe: "사용자 정의 정책 삭제 — 할당된 정책은 먼저 해제해야 한다", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				ref := arg(args, 0)
				id, err := sa().ResolvePolicyID(c.Context(), ref)
				if err != nil {
					return err
				}
				if err := sa().DeletePolicy(c.Context(), id); err != nil {
					return err
				}
				return app.emit(c, policyDeleteResult{PolicyID: id, Deleted: true},
					func(w io.Writer) { fmt.Fprintf(w, "%s 삭제됨\n", ref) })
			}),
	}
}

// readPolicyBody 는 파일 경로 또는 '-'(stdin) 에서 정책 JSON 을 읽는다.
func readPolicyBody(c *cobra.Command, src string) (api.PolicyBody, error) {
	if src == "-" {
		s, err := readStdin(c.InOrStdin())
		if err != nil {
			return api.PolicyBody{}, err
		}
		return api.ParsePolicyBody(strings.NewReader(s))
	}
	f, err := os.Open(src)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return api.PolicyBody{}, fmt.Errorf("정책 파일 '%s' 없음", src)
		}
		return api.PolicyBody{}, err
	}
	defer f.Close()
	return api.ParsePolicyBody(f)
}

type policyWriteResult struct {
	PolicyID          string           `json:"policyId"`
	PolicyName        string           `json:"policyName"`
	ValidationDetails []map[string]any `json:"validationDetails,omitempty"`
}

type policyDeleteResult struct {
	PolicyID string `json:"policyId"`
	Deleted  bool   `json:"deleted"`
}

func renderPolicy(w io.Writer, d map[string]any) {
	r := rows{w: w, width: 12}

	r.put("policyName", api.Str(d, "policyName"))
	r.put("policyId", api.Str(d, "policyId"))
	r.put("type", api.Str(d, "policyType"))
	r.put("desc", orDash(api.Str(d, "policyDesc")))
	r.put("nrn", api.Str(d, "nrn"))
	for _, p := range api.Objs(d, "permissions") {
		effect := api.Str(p, "effect")
		for _, t := range api.Objs(p, "targets") {
			r.putf("permission", "%s %s %s on %s", effect, api.Str(t, "product"),
				strings.Join(api.StrList(t, "actions"), ","), strings.Join(api.StrList(t, "resourceNrns"), ","))
		}
		if cond := api.Obj(p, "condition"); len(cond) > 0 {
			r.put("  condition", compactJSON(cond))
		}
	}
}

func renderPolicyValidation(w io.Writer, d map[string]any) {
	if api.Bool(d, "success") {
		fmt.Fprintln(w, "valid")
	} else {
		fmt.Fprintln(w, "invalid")
	}
	renderValidationDetails(w, api.Objs(d, "details"))
}

func renderValidationDetails(w io.Writer, details []map[string]any) {
	for _, x := range details {
		loc := ""
		if l := api.Str(x, "location"); l != "" {
			loc = " at " + l
		}
		fmt.Fprintf(w, "  %s %s%s: %s\n", api.Str(x, "type"), api.Str(x, "code"), loc, api.Str(x, "message"))
	}
}
