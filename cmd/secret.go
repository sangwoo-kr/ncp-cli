package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/sangwoo-kr/ncp-cli/internal/api"
)

// secret 엔드포인트 파싱은 커맨드 실행 시점에 한다. 초기화 시점에 하면 usage 와 무관한
// 서비스의 오설정으로 CLI 전체가 죽는다.
func (a *App) secret() (*api.Secret, error) {
	return api.NewSecret(a.client, a.cfg.Get("NCP_SECRETMANAGER_ENDPOINT", ""))
}

func newSecret(app *App) *cobra.Command {
	// enable / disable / rm / rm-cancel 은 전부 "POST 한 방 → secretStatus 전이" 형태다.
	// 상태 기계가 비대칭이라 다음 명령 안내를 after 로 붙인다.
	transition := func(s spec, action string, hint func(ref string) string) *cobra.Command {
		return leaf(s, func(c *cobra.Command, args []string) error {
			svc, err := app.secret()
			if err != nil {
				return err
			}
			ref := arg(args, 0)
			id, err := svc.ResolveID(c.Context(), ref)
			if err != nil {
				return err
			}
			d, err := svc.Transition(c.Context(), id, action)
			if err != nil {
				return err
			}
			return app.emit(c, d, func(w io.Writer) { renderSecretTransition(w, ref, d, hint) })
		})
	}

	return service("secret", "Secret Manager — 시크릿 조회·값 변경·lifecycle",
		leaf(spec{line: "secret list", describe: "시크릿 목록 (값은 노출하지 않는다)", min: 0, max: 0},
			func(c *cobra.Command, _ []string) error {
				svc, err := app.secret()
				if err != nil {
					return err
				}
				secrets, err := svc.List(c.Context())
				if err != nil {
					return err
				}
				return app.emit(c, secrets, func(w io.Writer) { renderSecretList(w, secrets) })
			}),

		leaf(spec{line: "secret get <name|id>", describe: "시크릿 상세 — 상태·교체·보호키 (값은 노출하지 않는다)", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				svc, err := app.secret()
				if err != nil {
					return err
				}
				id, err := svc.ResolveID(c.Context(), arg(args, 0))
				if err != nil {
					return err
				}
				d, err := svc.Get(c.Context(), id)
				if err != nil {
					return err
				}
				return app.emit(c, d, func(w io.Writer) { renderSecret(w, d) })
			}),

		leaf(spec{line: "secret logs <name|id> [from] [to]", describe: "시크릿 이용 로그 — 기본 최근 7d, 시각은 ISO 8601 또는 24h·7d", min: 0, max: 3},
			func(c *cobra.Command, args []string) error {
				start, end, err := timeWindow(arg(args, 1), arg(args, 2), "7d", time.Now())
				if err != nil {
					return err
				}
				svc, err := app.secret()
				if err != nil {
					return err
				}
				id, err := svc.ResolveID(c.Context(), arg(args, 0))
				if err != nil {
					return err
				}
				logs, err := svc.Logs(c.Context(), id, start, end)
				if err != nil {
					return err
				}
				return app.emit(c, logs, func(w io.Writer) { renderSecretLogs(w, logs) })
			}),

		leaf(spec{line: "secret triggers", describe: "자동 교체 트리거(Cloud Functions) 목록과 연결된 시크릿 수", min: 0, max: 0},
			func(c *cobra.Command, _ []string) error {
				svc, err := app.secret()
				if err != nil {
					return err
				}
				triggers, err := svc.Triggers(c.Context())
				if err != nil {
					return err
				}
				return app.emit(c, triggers, func(w io.Writer) { renderSecretTriggers(w, triggers) })
			}),

		leaf(spec{line: "secret keys", describe: "보호 키로 지정할 수 있는 KMS 키 목록", min: 0, max: 0},
			func(c *cobra.Command, _ []string) error {
				svc, err := app.secret()
				if err != nil {
					return err
				}
				keys, err := svc.ProtectionKeys(c.Context())
				if err != nil {
					return err
				}
				return app.emit(c, keys, func(w io.Writer) { renderSecretKeys(w, keys) })
			}),

		leaf(spec{line: "secret value <name|id> [jsonKey]", describe: "ACTIVE 스테이지 값을 평문 출력 — 값을 노출하는 유일한 커맨드", min: 0, max: 2},
			func(c *cobra.Command, args []string) error {
				svc, err := app.secret()
				if err != nil {
					return err
				}
				ref := arg(args, 0)
				id, err := svc.ResolveID(c.Context(), ref)
				if err != nil {
					return err
				}
				d, err := svc.Values(c.Context(), id)
				if err != nil {
					return err
				}
				active := api.At(d, "decryptedSecretChain", "active")
				if active == nil {
					return fmt.Errorf("'%s' 에 ACTIVE 스테이지 값이 없다", ref)
				}
				if len(args) < 2 {
					line := api.AsStr(active)
					return app.emit(c, active, func(w io.Writer) { fmt.Fprintln(w, line) })
				}
				v, err := pickJSONKey(api.AsStr(active), args[1])
				if err != nil {
					return err
				}
				// 중첩 객체를 그대로 찍으면 '[object Object]' 류가 파이프로 흘러간다.
				line := compactJSON(v)
				if s, ok := v.(string); ok {
					line = s
				}
				return app.emit(c, v, func(w io.Writer) { fmt.Fprintln(w, line) })
			}),

		leaf(spec{line: "secret set <name|id> <value|->", describe: "ACTIVE 스테이지 값만 변경 (previous/pending 을 건드리지 않는다)", min: 2, max: 2},
			func(c *cobra.Command, args []string) error {
				svc, err := app.secret()
				if err != nil {
					return err
				}
				// stdin 을 API 왕복보다 먼저 읽는다 — TTY 오사용이 조회 후가 아니라 즉시 드러난다.
				value, err := valueOrStdin(c, args[1])
				if err != nil {
					return err
				}
				id, err := svc.ResolveID(c.Context(), args[0])
				if err != nil {
					return err
				}
				if err := svc.SetActive(c.Context(), id, value); err != nil {
					return err
				}
				// 응답은 암호화된 값(ncpkms:v1:…)을 되돌려준다. 사람 출력도 --json 도 그것을 싣지 않는다.
				return app.emit(c, secretSetResult{SecretID: id, Stage: "ACTIVE", Updated: true},
					func(w io.Writer) { fmt.Fprintf(w, "%s ACTIVE 스테이지 값 변경됨\n", args[0]) })
			}),

		leaf(spec{line: "secret memo <name|id> <text>", describe: "시크릿 설명 수정", min: 2, max: -1},
			func(c *cobra.Command, args []string) error {
				svc, err := app.secret()
				if err != nil {
					return err
				}
				id, err := svc.ResolveID(c.Context(), args[0])
				if err != nil {
					return err
				}
				memo, err := svc.SetMemo(c.Context(), id, strings.Join(args[1:], " "))
				if err != nil {
					return err
				}
				return app.emit(c, secretMemoResult{SecretID: id, Memo: memo},
					func(w io.Writer) { fmt.Fprintf(w, "%s memo: %s\n", args[0], memo) })
			}),

		leaf(spec{line: "secret create <name> <value|-> [memo]", describe: "BASIC 시크릿 생성 — 자동 교체 없음, 기본 보호 키", min: 2, max: -1},
			func(c *cobra.Command, args []string) error {
				svc, err := app.secret()
				if err != nil {
					return err
				}
				name := args[0]
				if err := api.AssertSecretName(name); err != nil {
					return err
				}
				value, err := valueOrStdin(c, args[1])
				if err != nil {
					return err
				}
				if err := api.AssertSecretValue(value); err != nil {
					return err
				}
				d, err := svc.Create(c.Context(), name, value, strings.Join(args[2:], " "))
				if err != nil {
					return err
				}
				// 응답 전체가 아니라 식별 필드만 싣는다 — 생성 응답이 값을 되돌려주더라도 새지 않는다.
				res := secretCreateResult{
					SecretID:     api.Str(d, "secretId"),
					SecretName:   api.Str(d, "secretName"),
					SecretStatus: api.Str(d, "secretStatus"),
				}
				return app.emit(c, res, func(w io.Writer) {
					fmt.Fprintf(w, "created %s [%s] secretId=%s\n", res.SecretName, res.SecretStatus, res.SecretID)
				})
			}),

		transition(spec{line: "secret enable <name|id>", describe: "이용 재개 (DISABLE 상태만 가능)", min: 0, max: 1},
			"enable", nil),

		transition(spec{line: "secret disable <name|id>", describe: "이용 일시 중지 (ENABLE 상태만 가능)", min: 0, max: 1},
			"disable", nil),

		transition(spec{line: "secret rm <name|id>", describe: "삭제 요청 — REVOKE 로 전이. 즉시 파기가 아니다", min: 0, max: 1},
			"request-deletion", secretRmHint),

		transition(spec{line: "secret rm-cancel <name|id>", describe: "삭제 요청 취소 — DISABLE 로 복구 (ENABLE 아님)", min: 0, max: 1},
			"cancel-deletion", secretRmCancelHint),

		leaf(spec{line: "secret rotation-on <name|id> [days] [trigger]", describe: "자동 교체 설정 — 주기 1~730일(기본 90), 연결된 트리거가 없으면 트리거 필수", min: 0, max: 3},
			func(c *cobra.Command, args []string) error { return runSecretRotationOn(app, c, args) }),

		leaf(spec{line: "secret rotation-off <name|id>", describe: "자동 교체 해제", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				svc, err := app.secret()
				if err != nil {
					return err
				}
				ref := arg(args, 0)
				id, err := svc.ResolveID(c.Context(), ref)
				if err != nil {
					return err
				}
				d, err := svc.DisableAutoRotation(c.Context(), id)
				if err != nil {
					return err
				}
				res := secretRotationResult{SecretID: id, AutoRotationYN: api.Str(d, "autoRotationYN")}
				return app.emit(c, res, func(w io.Writer) { fmt.Fprintf(w, "%s 자동 교체 해제됨\n", ref) })
			}),

		leaf(spec{line: "secret rotation-cancel <name|id>", describe: "진행 중(ROTATING)인 교체 작업 취소", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				svc, err := app.secret()
				if err != nil {
					return err
				}
				ref := arg(args, 0)
				id, err := svc.ResolveID(c.Context(), ref)
				if err != nil {
					return err
				}
				if err := svc.CancelRotation(c.Context(), id); err != nil {
					return err
				}
				return app.emit(c, secretRotationCancelResult{SecretID: id, Cancelled: true}, func(w io.Writer) {
					fmt.Fprintf(w, "%s 교체 작업 취소됨\n", ref)
					fmt.Fprintf(w, "상태 확인: ncp secret get %s\n", ref)
				})
			}),
	)
}

// runSecretRotationOn — 트리거는 연결된 것이 없을 때만 필수다. 그 판정에 상세 조회가 필요해
// 변이 전에 한 번 읽는다(문서상 조건부 필수).
func runSecretRotationOn(app *App, c *cobra.Command, args []string) error {
	days := 0
	if s := arg(args, 1); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil {
			return fmt.Errorf("days 는 정수여야 한다: '%s'", s)
		}
		if err := api.AssertRotationPeriod(n); err != nil {
			return err
		}
		days = n
	}

	svc, err := app.secret()
	if err != nil {
		return err
	}
	ref := arg(args, 0)
	id, err := svc.ResolveID(c.Context(), ref)
	if err != nil {
		return err
	}

	triggerID := ""
	if t := arg(args, 2); t != "" {
		if triggerID, err = svc.ResolveTriggerID(c.Context(), t); err != nil {
			return err
		}
	} else {
		d, err := svc.Get(c.Context(), id)
		if err != nil {
			return err
		}
		if !api.Truthy(d, "trigger", "id") {
			return fmt.Errorf("'%s' 에 연결된 트리거가 없다 — 트리거를 지정할 것: ncp secret rotation-on %s <days> <trigger>  (목록: ncp secret triggers)", ref, ref)
		}
	}

	d, err := svc.EnableAutoRotation(c.Context(), id, days, triggerID)
	if err != nil {
		return err
	}
	res := secretRotationResult{
		SecretID:           id,
		AutoRotationYN:     api.Str(d, "autoRotationYN"),
		AutoRotationPeriod: api.Str(d, "autoRotationPeriod"),
		TriggerID:          api.Str(d, "trigger", "id"),
		TriggerName:        api.Str(d, "trigger", "name"),
	}
	if api.Truthy(d, "nextRotationDate") {
		res.NextRotationDate = tsISO(d, "nextRotationDate")
	}
	return app.emit(c, res, func(w io.Writer) { renderSecretRotationOn(w, ref, res) })
}

func renderSecretRotationOn(w io.Writer, ref string, res secretRotationResult) {
	fmt.Fprintf(w, "%s 자동 교체 설정됨 — %s일 주기, 다음 교체 %s\n", ref, orDash(res.AutoRotationPeriod), orDash(res.NextRotationDate))
	if res.TriggerID != "" {
		fmt.Fprintf(w, "trigger %s (%s)\n", res.TriggerName, res.TriggerID)
	}
}

type secretRotationResult struct {
	SecretID           string `json:"secretId"`
	AutoRotationYN     string `json:"autoRotationYN"`
	AutoRotationPeriod string `json:"autoRotationPeriod,omitempty"`
	NextRotationDate   string `json:"nextRotationDate,omitempty"`
	TriggerID          string `json:"triggerId,omitempty"`
	TriggerName        string `json:"triggerName,omitempty"`
}

type secretRotationCancelResult struct {
	SecretID  string `json:"secretId"`
	Cancelled bool   `json:"cancelled"`
}

func renderSecretLogs(w io.Writer, logs []map[string]any) {
	if len(logs) == 0 {
		fmt.Fprintln(w, "(로그 없음)")
		return
	}
	for _, l := range logs {
		fmt.Fprintf(w, "%s %s %s by %s %s\n",
			api.Str(l, "timestamp"), api.Str(l, "data", "api", "action"), api.Str(l, "data", "api", "result"),
			dash(l, "data", "requestor", "requestType"), dash(l, "data", "requestor", "ip"))
	}
}

func renderSecretTriggers(w io.Writer, triggers []map[string]any) {
	if len(triggers) == 0 {
		fmt.Fprintln(w, "(트리거 없음 — 자동 교체에는 Cloud Functions 트리거가 필요하다)")
		return
	}
	for _, t := range triggers {
		var actions []string
		for _, a := range api.Objs(t, "actionList") {
			actions = append(actions, api.Str(a, "name"))
		}
		fmt.Fprintf(w, "%s id=%s %s/%s linked=%d actions=%s\n",
			api.Str(t, "name"), api.Str(t, "id"), api.Str(t, "platform"), api.Str(t, "region"),
			len(api.Arr(t, "linkedSecretList")), orDash(strings.Join(actions, ",")))
	}
}

// 기본 키(keyId 0)는 keyStatus·keyType·keyTag 를 빈 문자열로 준다(실호출 확인).
func renderSecretKeys(w io.Writer, keys []map[string]any) {
	if len(keys) == 0 {
		fmt.Fprintln(w, "(키 없음)")
		return
	}
	for _, k := range keys {
		fmt.Fprintf(w, "%s [%s] %s boundary=%s keyId=%s tag=%s\n",
			api.Str(k, "keyName"), orDash(api.Str(k, "keyStatus")), orDash(api.Str(k, "keyType")),
			orDash(api.Str(k, "kmsBoundaryType")), api.Str(k, "keyId"), orDash(api.Str(k, "keyTag")))
	}
}

// 상태 기계가 비대칭이다 — cancel-deletion 은 ENABLE 이 아니라 DISABLE 로 복구한다.
// 안내가 없으면 사용자가 다음 수를 못 찾는다.
func secretRmHint(ref string) string {
	return fmt.Sprintf("복구: ncp secret rm-cancel %s  ('get' 의 destroy at 까지)", ref)
}

func secretRmCancelHint(ref string) string {
	return fmt.Sprintf("이용 재개: ncp secret enable %s", ref)
}

func renderSecretTransition(w io.Writer, ref string, d map[string]any, hint func(string) string) {
	fmt.Fprintf(w, "%s → %s (%s)\n", ref, api.Str(d, "secretStatus"), tsISO(d, "updateDate"))
	if hint != nil {
		fmt.Fprintln(w, hint(ref))
	}
}

// 변이 페이로드는 구조체다 — 정의한 필드 외에는 새어나갈 수 없다.
type secretSetResult struct {
	SecretID string `json:"secretId"`
	Stage    string `json:"stage"`
	Updated  bool   `json:"updated"`
}

type secretMemoResult struct {
	SecretID string `json:"secretId"`
	Memo     string `json:"memo"`
}

type secretCreateResult struct {
	SecretID     string `json:"secretId"`
	SecretName   string `json:"secretName"`
	SecretStatus string `json:"secretStatus"`
}

// 값은 보통 `{"password":"..."}` 처럼 JSON 문자열로 이중 인코딩돼 온다.
func pickJSONKey(value, key string) (any, error) {
	dec := json.NewDecoder(strings.NewReader(value))
	dec.UseNumber()
	var parsed any
	if err := dec.Decode(&parsed); err != nil {
		return nil, fmt.Errorf("값이 JSON 이 아니라 키 '%s' 를 뽑을 수 없다 — jsonKey 없이 호출할 것", key)
	}
	obj, ok := parsed.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("키 '%s' 가 값에 없다", key)
	}
	v, ok := obj[key]
	if !ok {
		return nil, fmt.Errorf("키 '%s' 가 값에 없다", key)
	}
	return v, nil
}

func renderSecretList(w io.Writer, secrets []map[string]any) {
	if len(secrets) == 0 {
		fmt.Fprintln(w, "(시크릿 없음)")
		return
	}
	for _, s := range secrets {
		fmt.Fprintf(w, "%s [%s] %s region=%s created=%s secretId=%s\n",
			api.Str(s, "secretName"), api.Str(s, "secretStatus"), api.Str(s, "secretType"),
			api.Str(s, "region"), tsISO(s, "registerDate"), api.Str(s, "secretId"))
	}
}

func renderSecret(w io.Writer, d map[string]any) {
	r := rows{w: w, width: 14}

	r.put("name", api.Str(d, "secretName"))
	r.put("secretId", api.Str(d, "secretId"))
	r.put("status", api.Str(d, "secretStatus"))
	r.put("type", api.Str(d, "secretType"))
	r.put("region", api.Str(d, "region"))
	r.put("memo", orDash(api.Str(d, "memo")))
	r.put("created", tsISO(d, "registerDate"))
	r.put("updated", tsISO(d, "updateDate"))
	// 삭제 예정(REVOKE)일 때만 온다. 이 시점에 자동 파기되므로 복구 마감 시한이다.
	if api.Truthy(d, "expectedDestroyDate") {
		r.put("destroy at", tsISO(d, "expectedDestroyDate"))
	}

	if api.Str(d, "autoRotationYN") == "Y" {
		r.putf("autoRotation", "Y (%s일)", api.Str(d, "autoRotationPeriod"))
		r.put("next rotation", tsISO(d, "nextRotationDate"))
	} else {
		r.put("autoRotation", "N")
	}
	r.put("rotationPhase", dash(d, "rotationPhase"))
	if api.Truthy(d, "trigger", "id") {
		r.putf("trigger", "%s (%s)", api.Str(d, "trigger", "name"), api.Str(d, "trigger", "id"))
	}

	// kmsKeyName 은 USER_MANAGED_KEY 일 때만 온다 — DEFAULT 에서 빈 칸을 남기지 않는다.
	if k := api.Obj(d, "protectionKey"); k != nil {
		parts := []string{}
		for _, p := range []string{api.Str(k, "type"), api.Str(k, "kmsKeyName"), "boundary=" + dash(k, "kmsBoundaryType")} {
			if p != "" {
				parts = append(parts, p)
			}
		}
		r.put("protectionKey", strings.Join(parts, " "))
	}
}
