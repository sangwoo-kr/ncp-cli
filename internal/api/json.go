// map[string]any 경로 접근자. 중간 경로가 없어도 에러 없이 빈 값을 준다.
//
// 조회 응답을 구조체로 받지 않는 이유: `--json` 이 응답 원문을 그대로 흘리는 계약이라,
// 정의하지 않은 필드가 조용히 사라지면 안 된다. 변이 응답은 반대로 구조체를 써서
// 정의한 필드 외에는 새어나갈 수 없게 한다.

package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// At 은 경로를 따라간 값이다. 중간이 객체가 아니거나 키가 없으면 nil 이다.
func At(m map[string]any, path ...string) any {
	var cur any = m
	for _, k := range path {
		o, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur, ok = o[k]
		if !ok {
			return nil
		}
	}
	return cur
}

// Str 은 경로의 값을 문자열로 만든다. 누락·null 은 빈 문자열이다.
func Str(m map[string]any, path ...string) string { return AsStr(At(m, path...)) }

func AsStr(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case json.Number:
		return t.String()
	case bool:
		if t {
			return "true"
		}
		return "false"
	default:
		return compact(t)
	}
}

// Num 은 경로의 숫자를 float64 로 준다. 누락·null·숫자가 아닌 값은 0 이다.
func Num(m map[string]any, path ...string) float64 { return AsNum(At(m, path...)) }

func AsNum(v any) float64 {
	n, ok := v.(json.Number)
	if !ok {
		return 0
	}
	f, err := n.Float64()
	if err != nil {
		return 0
	}
	return f
}

func Obj(m map[string]any, path ...string) map[string]any {
	o, _ := At(m, path...).(map[string]any)
	return o
}

func Arr(m map[string]any, path ...string) []any {
	a, _ := At(m, path...).([]any)
	return a
}

// Objs 는 경로의 배열을 객체 목록으로 준다. 객체가 아닌 원소는 버린다.
func Objs(m map[string]any, path ...string) []map[string]any { return AsObjs(At(m, path...)) }

func AsObjs(v any) []map[string]any {
	// 서비스가 조회 결과를 다른 객체에 붙여 넣은 경우(vpc routes 의 routeList 등)는 이미 이 타입이다.
	if o, ok := v.([]map[string]any); ok {
		return o
	}
	a, _ := v.([]any)
	out := make([]map[string]any, 0, len(a))
	for _, e := range a {
		if o, ok := e.(map[string]any); ok {
			out = append(out, o)
		}
	}
	return out
}

func Bool(m map[string]any, path ...string) bool {
	b, _ := At(m, path...).(bool)
	return b
}

// Truthy 는 0·""·false·null·누락을 거짓으로 판정한다. expectedDestroyDate 같은 필드가 0 으로
// 올 때 "있음" 으로 읽지 않기 위해 필요하다.
func Truthy(m map[string]any, path ...string) bool {
	switch t := At(m, path...).(type) {
	case nil:
		return false
	case string:
		return t != ""
	case bool:
		return t
	case json.Number:
		f, err := t.Float64()
		return err != nil || f != 0
	default:
		return true
	}
}

// StrList 는 경로의 배열을 문자열 목록으로 준다 (subnetNoList 등).
func StrList(m map[string]any, path ...string) []string {
	a := Arr(m, path...)
	out := make([]string, 0, len(a))
	for _, e := range a {
		out = append(out, AsStr(e))
	}
	return out
}

// decodeStrict 는 사용자가 쓴 요청 JSON 을 구조체로 읽는다. 모르는 필드를 거부한다 — 구조체 디코딩은
// 오타 필드를 조용히 버리고, 그 필드가 빠진 변이는 의도와 다른 내용으로 성공한다. what 은 에러의 주어다.
func decodeStrict(r io.Reader, what string, v any) error {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	// 숫자를 입력 그대로 보낸다 — float64 를 거치면 2^53 을 넘는 정수가 바뀐다.
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("%s JSON 을 읽을 수 없다: %w", what, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New(what + " JSON 뒤에 다른 내용이 있다 — 객체 하나만 둔다")
	}
	return nil
}
