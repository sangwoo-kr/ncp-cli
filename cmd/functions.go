package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/sangwoo-kr/ncp-cli/internal/api"
)

func (a *App) functions() (*api.Functions, error) { return api.NewFunctions(a.client, a.region) }

func newFunctions(app *App) *cobra.Command {
	// 서비스 생성(리전 판정)과 ActionRef 파싱을 커맨드마다 반복하지 않는다.
	withAction := func(s spec, run func(*cobra.Command, *api.Functions, api.ActionRef, []string) error) *cobra.Command {
		return leaf(s, func(c *cobra.Command, args []string) error {
			if err := requireNonEmpty(s, args); err != nil {
				return err
			}
			ref, err := api.ParseActionRef(args[0])
			if err != nil {
				return err
			}
			fn, err := app.functions()
			if err != nil {
				return err
			}
			return run(c, fn, ref, args)
		})
	}
	withService := func(s spec, run func(*cobra.Command, *api.Functions, []string) error) *cobra.Command {
		return leaf(s, func(c *cobra.Command, args []string) error {
			if err := requireNonEmpty(s, args); err != nil {
				return err
			}
			fn, err := app.functions()
			if err != nil {
				return err
			}
			return run(c, fn, args)
		})
	}

	return service("functions", "Cloud Functions — 패키지·액션·트리거·실행 이력 조회, 액션 실행 (기본 파라미터 값과 코드는 노출하지 않는다)",
		withService(spec{line: "functions packages", describe: "패키지 목록", min: 0, max: 0},
			func(c *cobra.Command, fn *api.Functions, _ []string) error {
				pkgs, err := fn.Packages(c.Context())
				if err != nil {
					return err
				}
				return app.emit(c, pkgs, func(w io.Writer) { renderFunctionsPackages(w, pkgs) })
			}),

		withService(spec{line: "functions package <name>", describe: "패키지 상세 — 기본 파라미터는 키 이름만", min: 1, max: 1},
			func(c *cobra.Command, fn *api.Functions, args []string) error {
				d, err := fn.Package(c.Context(), args[0])
				if err != nil {
					return err
				}
				return app.emit(c, d, func(w io.Writer) { renderFunctionsPackage(w, d) })
			}),

		withService(spec{line: "functions actions [package]", describe: "액션 목록 — package 를 생략하면 모든 패키지", min: 0, max: 1},
			func(c *cobra.Command, fn *api.Functions, args []string) error {
				var actions []map[string]any
				var err error
				if pkg := arg(args, 0); pkg != "" {
					actions, err = fn.Actions(c.Context(), pkg)
				} else {
					actions, err = fn.AllActions(c.Context())
				}
				if err != nil {
					return err
				}
				return app.emit(c, actions, func(w io.Writer) { renderFunctionsActions(w, actions, arg(args, 0)) })
			}),

		withAction(spec{line: "functions action <[package/]action>", describe: "액션 상세 — 런타임·제한·VPC·파라미터 키 (코드는 출력하지 않는다)", min: 1, max: 1},
			func(c *cobra.Command, fn *api.Functions, ref api.ActionRef, _ []string) error {
				d, err := fn.Action(c.Context(), ref)
				if err != nil {
					return err
				}
				return app.emit(c, d, func(w io.Writer) { renderFunctionsAction(w, d) })
			}),

		withAction(spec{line: "functions invoke <[package/]action> [json|-]", describe: "액션 실행 — 런타임 파라미터는 JSON 객체, 25초 안에 안 끝나면 activationId 만 온다", min: 1, max: 2},
			func(c *cobra.Command, fn *api.Functions, ref api.ActionRef, args []string) error {
				params, err := invokeParams(c, arg(args, 1))
				if err != nil {
					return err
				}
				d, err := fn.Invoke(c.Context(), ref, params)
				if err != nil {
					return err
				}
				return app.emit(c, d, func(w io.Writer) { renderFunctionsInvoke(w, ref, d) })
			}),

		withService(spec{line: "functions triggers", describe: "트리거 목록", min: 0, max: 0},
			func(c *cobra.Command, fn *api.Functions, _ []string) error {
				triggers, err := fn.Triggers(c.Context())
				if err != nil {
					return err
				}
				return app.emit(c, triggers, func(w io.Writer) { renderFunctionsTriggers(w, triggers) })
			}),

		withService(spec{line: "functions trigger <name>", describe: "트리거 상세 — 연결 액션·실행 옵션", min: 1, max: 1},
			func(c *cobra.Command, fn *api.Functions, args []string) error {
				d, err := fn.Trigger(c.Context(), args[0])
				if err != nil {
					return err
				}
				return app.emit(c, d, func(w io.Writer) { renderFunctionsTrigger(w, d) })
			}),

		leaf(spec{line: "functions activations [[package/]action]", describe: "최근 실행 이력 50건 — 한 달 이내, action 을 생략하면 계정 전체", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				fn, err := app.functions()
				if err != nil {
					return err
				}
				var d map[string]any
				if a := arg(args, 0); a != "" {
					ref, err := api.ParseActionRef(a)
					if err != nil {
						return err
					}
					d, err = fn.ActionActivations(c.Context(), ref)
					if err != nil {
						return err
					}
				} else if d, err = fn.Activations(c.Context()); err != nil {
					return err
				}
				return app.emit(c, d, func(w io.Writer) { renderFunctionsActivations(w, d) })
			}),

		withAction(spec{line: "functions activation <[package/]action> <activationId>", describe: "실행 상세 — 결과·로그", min: 2, max: 2},
			func(c *cobra.Command, fn *api.Functions, ref api.ActionRef, args []string) error {
				d, err := fn.ActionActivation(c.Context(), ref, args[1])
				if err != nil {
					return err
				}
				return app.emit(c, d, func(w io.Writer) { renderFunctionsActivation(w, d) })
			}),

		withService(spec{line: "functions trigger-activations <trigger>", describe: "트리거 실행 이력 50건 — 한 달 이내", min: 1, max: 1},
			func(c *cobra.Command, fn *api.Functions, args []string) error {
				d, err := fn.TriggerActivations(c.Context(), args[0])
				if err != nil {
					return err
				}
				return app.emit(c, d, func(w io.Writer) { renderFunctionsActivations(w, d) })
			}),

		withService(spec{line: "functions trigger-activation <trigger> <activationId>", describe: "트리거 실행 상세", min: 2, max: 2},
			func(c *cobra.Command, fn *api.Functions, args []string) error {
				d, err := fn.TriggerActivation(c.Context(), args[0], args[1])
				if err != nil {
					return err
				}
				return app.emit(c, d, func(w io.Writer) { renderFunctionsActivation(w, d) })
			}),
	)
}

// invokeParams 는 인자나 stdin('-')의 JSON 을 객체인지만 확인하고 원문 그대로 넘긴다.
// 배열·문자열을 보내면 서버가 80316 으로 거부하는데, 왕복 전에 거르는 편이 원인이 잘 보인다.
func invokeParams(c *cobra.Command, v string) (json.RawMessage, error) {
	if v == "" {
		return nil, nil
	}
	s, err := valueOrStdin(c, v)
	if err != nil {
		return nil, err
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(s), &obj); err != nil || obj == nil {
		return nil, errors.New("런타임 파라미터는 JSON 객체다 — 예: '{\"name\":\"value\"}'")
	}
	return json.RawMessage(s), nil
}

func renderFunctionsPackages(w io.Writer, pkgs []map[string]any) {
	if len(pkgs) == 0 {
		fmt.Fprintln(w, "(패키지 없음)")
		return
	}
	for _, p := range pkgs {
		line := api.Str(p, "name")
		if d := api.Str(p, "description"); d != "" {
			line += "  " + printable(d)
		}
		fmt.Fprintln(w, line)
	}
}

func renderFunctionsPackage(w io.Writer, d map[string]any) {
	r := rows{w: w, width: 13}
	r.put("name", api.Str(d, "name"))
	r.put("description", printable(api.Str(d, "description")))
	r.put("platform", api.Str(d, "platform"))
	r.put("resourceId", api.Str(d, "resourceId"))
	r.put("actions", joinOrDash(api.StrList(d, "actions")))
	r.put("parameters", joinOrDash(api.StrList(d, "parameterKeys")))
}

func renderFunctionsActions(w io.Writer, actions []map[string]any, pkg string) {
	if len(actions) == 0 {
		fmt.Fprintln(w, "(액션 없음)")
		return
	}
	for _, a := range actions {
		name := api.Str(a, "name")
		// 전체 조회는 원소에 package 를 붙였다. 패키지 하나만 볼 때는 인자로 알고 있다.
		p := api.Str(a, "package")
		if p == "" {
			p = pkg
		}
		if p != "" && p != "-" {
			name = p + "/" + name
		}
		line := fmt.Sprintf("%s [%s] %s", name, actionKind(a), api.Str(a, "runtime"))
		if d := api.Str(a, "description"); d != "" {
			line += "  " + printable(d)
		}
		fmt.Fprintln(w, line)
	}
}

// actionKind 는 목록 원소의 유형이다. 공공 목록은 `type` 대신 `web`(bool)을 준다. 사이트가 아니라
// 응답 모양으로 고른다 — --json 은 원문 그대로라 api 에서 type 을 지어내지 않는다.
func actionKind(a map[string]any) string {
	if api.At(a, "type") == nil && api.At(a, "web") != nil {
		return "web=" + yn(api.Bool(a, "web"))
	}
	return api.Str(a, "type")
}

func renderFunctionsAction(w io.Writer, d map[string]any) {
	r := rows{w: w, width: 13}
	r.put("name", api.Str(d, "name"))
	r.put("path", api.Str(d, "path"))
	r.put("description", printable(api.Str(d, "description")))
	r.put("kind", api.Str(d, "exec", "kind"))
	if comps := api.StrList(d, "exec", "components"); len(comps) > 0 {
		r.put("components", joinOrDash(comps))
	} else {
		r.put("main", orDash(api.Str(d, "exec", "main")))
		r.put("binary", yn(api.Bool(d, "exec", "binary")))
	}
	if api.At(d, "limits") != nil {
		r.putf("limits", "memory=%sMB timeout=%sms", api.Str(d, "limits", "memory"), api.Str(d, "limits", "timeout"))
	}
	r.put("web", yn(api.Bool(d, "web")))
	if api.At(d, "vpc") != nil {
		r.put("vpc", vpcSummary(api.At(d, "vpc")))
	}
	r.put("resourceId", api.Str(d, "resourceId"))
	if f := api.Str(d, "sourceCodeFileName"); f != "" {
		r.putf("code", "%s (%s bytes)", f, api.Str(d, "sourceCodeBytes"))
	}
	r.put("parameters", joinOrDash(api.StrList(d, "parameterKeys")))
}

// 문서는 vpc 를 객체로 적었지만 실제 응답은 배열이다. 어느 쪽으로 와도 읽는다.
func vpcSummary(v any) string {
	list := api.AsObjs(v)
	if m, ok := v.(map[string]any); ok {
		list = []map[string]any{m}
	}
	out := make([]string, 0, len(list))
	for _, e := range list {
		out = append(out, fmt.Sprintf("vpcNo=%s subnetNo=%s", api.Str(e, "vpcNo"), api.Str(e, "subnetNo")))
	}
	return joinOrDash(out)
}

func renderFunctionsInvoke(w io.Writer, ref api.ActionRef, d map[string]any) {
	id := api.Str(d, "activationId")
	if api.At(d, "response") == nil {
		fmt.Fprintf(w, "실행 중 — activationId %s\n", id)
		fmt.Fprintf(w, "결과 확인: ncp functions activation %s %s\n", ref, id)
		return
	}
	renderFunctionsActivation(w, d)
}

func renderFunctionsTriggers(w io.Writer, triggers []map[string]any) {
	if len(triggers) == 0 {
		fmt.Fprintln(w, "(트리거 없음)")
		return
	}
	for _, t := range triggers {
		fmt.Fprintf(w, "%s [%s]\n", api.Str(t, "name"), api.Str(t, "type"))
	}
}

func renderFunctionsTrigger(w io.Writer, d map[string]any) {
	r := rows{w: w, width: 13}
	r.put("name", api.Str(d, "name"))
	r.put("type", api.Str(d, "type"))
	r.put("description", printable(api.Str(d, "description")))
	r.put("resourceId", api.Str(d, "resourceId"))
	r.put("actions", joinOrDash(api.StrList(d, "actions")))
	if api.At(d, "parameterKeys") != nil {
		r.put("parameters", joinOrDash(api.StrList(d, "parameterKeys")))
	}
	for _, o := range api.Objs(d, "execOption") {
		v := o["value"]
		text, ok := v.(string)
		if !ok {
			text = compactJSON(v)
		}
		r.put("option", api.Str(o, "key")+"="+printable(text))
	}
}

func renderFunctionsActivations(w io.Writer, d map[string]any) {
	list := api.Objs(d, "activations")
	total := api.Str(d, "totalCount")
	if len(list) == 0 {
		fmt.Fprintln(w, "(한 달 이내 실행 이력 없음)")
		return
	}
	for _, a := range list {
		line := fmt.Sprintf("%s [%s] %sms", api.Str(a, "activationId"), api.Str(a, "status"), api.Str(a, "duration"))
		if n := api.Str(a, "name"); n != "" {
			line += " " + n
		}
		if api.At(a, "start") != nil {
			line += " " + tsISO(a, "start")
		}
		fmt.Fprintln(w, line)
	}
	if n, err := strconv.Atoi(total); err == nil && n > len(list) {
		fmt.Fprintf(w, "(최근 %d건 / 전체 %d건)\n", len(list), n)
	}
}

func renderFunctionsActivation(w io.Writer, d map[string]any) {
	r := rows{w: w, width: 13}
	r.put("activationId", api.Str(d, "activationId"))
	r.put("name", api.Str(d, "name"))
	r.put("status", api.Str(d, "response", "status"))
	r.put("success", yn(api.Bool(d, "response", "success")))
	r.putf("duration", "%sms", api.Str(d, "duration"))
	r.put("start", tsISO(d, "start"))
	r.put("end", tsISO(d, "end"))
	r.put("result", printable(compactJSON(api.At(d, "response", "result"))))
	logs := api.StrList(d, "logs")
	if len(logs) == 0 {
		return
	}
	fmt.Fprintln(w, "logs")
	for _, l := range logs {
		fmt.Fprintln(w, "  "+printable(l))
	}
}
