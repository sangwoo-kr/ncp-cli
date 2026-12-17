package cmd

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/sangwoo-kr/ncp-cli/internal/api"
)

func newSens(app *App) *cobra.Command {
	// 메일 커맨드는 첫 인자가 전부 메일 서비스다. 사이트 판정과 serviceId 해석을 반복하지 않는다.
	withMail := func(s spec, run func(c *cobra.Command, m *api.SensMail, serviceID string, args []string) error) *cobra.Command {
		return leaf(s, func(c *cobra.Command, args []string) error {
			if err := requireNonEmpty(s, args); err != nil {
				return err
			}
			m, err := api.NewSensMail(app.client)
			if err != nil {
				return err
			}
			return run(c, m, args[0], args[1:])
		})
	}

	return service("sens", "Simple & Easy Notification Service — 프로젝트 관리, 메일 발송 요청·결과 조회 (SMS·알림톡·브랜드 메시지는 없다)",
		leaf(spec{line: "sens projects", describe: "프로젝트 목록 — 서비스별 사용 여부와 메일 serviceId", min: 0, max: 0},
			func(c *cobra.Command, _ []string) error {
				projects, err := api.NewSens(app.client).Projects(c.Context())
				if err != nil {
					return err
				}
				return app.emit(c, projects, func(w io.Writer) { renderSensProjects(w, projects) })
			}),

		leaf(spec{line: "sens project-get <projectName|projectId>", describe: "프로젝트 상세", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				sens := api.NewSens(app.client)
				id, err := sens.ResolveProjectID(c.Context(), arg(args, 0))
				if err != nil {
					return err
				}
				d, err := sens.Project(c.Context(), id)
				if err != nil {
					return err
				}
				return app.emit(c, d, func(w io.Writer) { renderSensProject(w, d) })
			}),

		sensProjectWrite(app, spec{line: "sens project-create <projectName> [desc=] [mail=on|off] [sms=on|off] [biz=on|off]",
			describe: "프로젝트 생성 — 계정당 기본 1개이고 이름은 바꿀 수 없다. mail= 은 문서에 없는 필드라 결과의 mail 을 확인한다", min: 1, max: 5}, true),

		sensProjectWrite(app, spec{line: "sens project-update <projectName|projectId> [desc=] [mail=on|off] [sms=on|off] [biz=on|off]",
			describe: "프로젝트 설명·사용 서비스 변경 — 나머지는 현재 값을 읽어 다시 보낸다. mail 은 문서에 없는 필드라 결과의 mail 을 확인한다", min: 2, max: 5}, false),

		leaf(spec{line: "sens project-rm <projectName|projectId>", describe: "프로젝트 삭제 — 되돌릴 수 없다. 하위 메일·SMS·Biz Message 서비스도 함께 없어진다", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				sens := api.NewSens(app.client)
				ref := arg(args, 0)
				id, err := sens.ResolveProjectID(c.Context(), ref)
				if err != nil {
					return err
				}
				if err := sens.DeleteProject(c.Context(), id); err != nil {
					return err
				}
				return app.emit(c, sensProjectDeleteResult{ProjectID: id, Deleted: true},
					func(w io.Writer) { fmt.Fprintf(w, "%s 삭제됨\n", ref) })
			}),

		withMail(spec{line: "sens mail-send <projectName|serviceId> <request.json|-> [body=<file|->]",
			describe: "메일 발송 요청 — 되돌릴 수 없다. 요청은 sens-mail-request-create 바디 JSON, 본문은 body= 로 따로 줄 수 있다. 제목·본문의 ${이름} 은 parameters 에 값이 없으면 거절된다. 출력은 접수 결과일 뿐이고 발송 결과는 mail-request-get 으로 본다", min: 2, max: 3},
			func(c *cobra.Command, m *api.SensMail, ref string, args []string) error {
				body, err := readSensMail(c, args)
				if err != nil {
					return err
				}
				serviceID, err := m.ResolveServiceID(c.Context(), ref)
				if err != nil {
					return err
				}
				d, err := m.Send(c.Context(), serviceID, body)
				if err != nil {
					return err
				}
				res := sensMailSendResult{
					ServiceID: serviceID, RequestID: api.Str(d, "requestId"),
					RequestCount: int(api.Num(d, "requestCount")), CreateDateTime: api.Str(d, "createDateTime"),
				}
				return app.emit(c, res, func(w io.Writer) {
					fmt.Fprintf(w, "접수됨 requestId=%s mails=%d\n", res.RequestID, res.RequestCount)
					fmt.Fprintf(w, "발송 결과: ncp sens mail-request-get %s %s\n", shellQuote(ref), shellQuote(res.RequestID))
				})
			}),

		withMail(spec{line: "sens mail-requests <projectName|serviceId> [from=7d] [to=] [status=A,B] [sender=] [recipient=] [title=] [page=0]",
			describe: "발송 요청 목록 최신순 — 접수 일시 기준, 100건씩. 이력 보관은 최대 2개월", min: 1, max: -1},
			func(c *cobra.Command, m *api.SensMail, ref string, args []string) error {
				f, err := sensRequestFilter(args, time.Now())
				if err != nil {
					return err
				}
				serviceID, err := m.ResolveServiceID(c.Context(), ref)
				if err != nil {
					return err
				}
				d, err := m.Requests(c.Context(), serviceID, f)
				if err != nil {
					return err
				}
				return app.emit(c, d, func(w io.Writer) { renderSensRequests(w, ref, f, d) })
			}),

		withMail(spec{line: "sens mail-request-get <projectName|serviceId> <requestId>", describe: "발송 요청 상태와 상태별 건수 — 종료 상태는 COMPLETED·FAILED·PARTIAL_FAILED·CANCELED", min: 2, max: 2},
			func(c *cobra.Command, m *api.SensMail, ref string, args []string) error {
				serviceID, err := m.ResolveServiceID(c.Context(), ref)
				if err != nil {
					return err
				}
				d, err := m.RequestStatus(c.Context(), serviceID, args[0])
				if err != nil {
					return err
				}
				return app.emit(c, d, func(w io.Writer) { renderSensRequest(w, ref, d) })
			}),

		withMail(spec{line: "sens mails <projectName|serviceId> <requestId> [status=A,B] [recipient=] [title=] [page=0]",
			describe: "발송 요청에 속한 메일 목록 — 100건씩", min: 2, max: -1},
			func(c *cobra.Command, m *api.SensMail, ref string, args []string) error {
				opts, err := parseOptions(args[1:], []string{"status", "recipient", "title", "page"})
				if err != nil {
					return err
				}
				f, err := sensMailFilter(opts)
				if err != nil {
					return err
				}
				serviceID, err := m.ResolveServiceID(c.Context(), ref)
				if err != nil {
					return err
				}
				d, err := m.Mails(c.Context(), serviceID, args[0], f)
				if err != nil {
					return err
				}
				return app.emit(c, d, func(w io.Writer) { renderSensMails(w, ref, args[0], f, d) })
			}),

		withMail(spec{line: "sens mail-get <projectName|serviceId> <requestId> <mailId>", describe: "메일 상세 — 수신자별 결과와 실패 원인. 본문 원문은 --json 에만 있다", min: 3, max: 3},
			func(c *cobra.Command, m *api.SensMail, ref string, args []string) error {
				serviceID, err := m.ResolveServiceID(c.Context(), ref)
				if err != nil {
					return err
				}
				d, err := m.Mail(c.Context(), serviceID, args[0], args[1])
				if err != nil {
					return err
				}
				return app.emit(c, d, func(w io.Writer) { renderSensMail(w, d) })
			}),
	)
}

func sensProjectWrite(app *App, s spec, create bool) *cobra.Command {
	return leaf(s, func(c *cobra.Command, args []string) error {
		if err := requireNonEmpty(s, args[:1]); err != nil {
			return err
		}
		set, err := sensProjectSettings(args[1:])
		if err != nil {
			return err
		}
		sens := api.NewSens(app.client)
		verb := "created"
		var d map[string]any
		if create {
			d, err = sens.CreateProject(c.Context(), args[0], set)
		} else {
			verb = "updated"
			var id string
			if id, err = sens.ResolveProjectID(c.Context(), args[0]); err != nil {
				return err
			}
			d, err = sens.UpdateProject(c.Context(), id, &set)
		}
		if err != nil {
			return err
		}
		// 서버가 모르는 필드를 버리면 성공 응답에서 메일만 조용히 빠진다.
		if set.Mail != nil && api.At(d, "useMail") != *set.Mail {
			fmt.Fprintf(c.ErrOrStderr(), "useMail 을 %t 로 보냈는데 응답은 %s 다 — 'ncp sens project-get %s' 로 확인하고, 다르면 콘솔 SENS > Project 에서 바꾼다\n",
				*set.Mail, dash(d, "useMail"), args[0])
		}
		res := newSensProjectResult(d)
		return app.emit(c, res, func(w io.Writer) {
			fmt.Fprintf(w, "%s %s id=%s\n", verb, res.ProjectName, res.ProjectID)
			fmt.Fprintf(w, "  %s\n", sensUsage(d))
			if res.MailServiceID != "" {
				fmt.Fprintf(w, "  mail serviceId %s\n", res.MailServiceID)
			}
		})
	})
}

func sensProjectSettings(args []string) (api.SensProjectSettings, error) {
	var set api.SensProjectSettings
	opts, err := parseOptions(args, []string{"desc", "mail", "sms", "biz"})
	if err != nil {
		return set, err
	}
	if v, ok := opts["desc"]; ok {
		set.Desc = &v
	}
	for key, dst := range map[string]**bool{"mail": &set.Mail, "sms": &set.SMS, "biz": &set.Biz} {
		if v, ok := opts[key]; ok {
			on, err := onOff(key, v)
			if err != nil {
				return set, err
			}
			*dst = &on
		}
	}
	return set, nil
}

// readSensMail 은 요청 JSON 을 읽고, body= 가 있으면 그 파일을 본문으로 채운다. 내용은 바꾸지 않는다.
func readSensMail(c *cobra.Command, args []string) (api.SensMailBody, error) {
	opts, err := parseOptions(args[1:], []string{"body"})
	if err != nil {
		return api.SensMailBody{}, err
	}
	bodySrc, hasBody := opts["body"]
	if args[0] == "-" && bodySrc == "-" {
		return api.SensMailBody{}, errors.New("요청 JSON 과 본문을 둘 다 stdin 에서 읽을 수 없다 — 하나는 파일로 준다")
	}
	src, err := readSource(c, "메일 요청", args[0])
	if err != nil {
		return api.SensMailBody{}, err
	}
	m, err := api.ParseSensMailBody(strings.NewReader(src))
	if err != nil {
		return m, err
	}
	if hasBody {
		if m.Body != "" {
			return m, errors.New("요청 JSON 에 body 가 이미 있다 — body= 와 하나만 쓴다")
		}
		if m.Body, err = readSource(c, "메일 본문", bodySrc); err != nil {
			return m, err
		}
		// 빈 본문은 생략되고, templateNo 가 있으면 템플릿 본문이 대신 나간다.
		if strings.TrimSpace(m.Body) == "" {
			return m, fmt.Errorf("메일 본문 '%s' 이 비었다", bodySrc)
		}
	}
	return m, m.Validate()
}

func sensRequestFilter(args []string, now time.Time) (api.SensMailFilter, error) {
	opts, err := parseOptions(args, []string{"from", "to", "status", "sender", "recipient", "title", "page"})
	if err != nil {
		return api.SensMailFilter{}, err
	}
	f, err := sensMailFilter(opts)
	if err != nil {
		return f, err
	}
	start, end, err := timeWindow(opts["from"], opts["to"], "7d", now)
	if err != nil {
		return f, err
	}
	// 다음 페이지 명령이 찍는 초 단위 구간과 첫 요청의 구간을 맞춘다.
	f.From, f.To = start.Truncate(time.Second), end.Truncate(time.Second)
	return f, nil
}

func sensMailFilter(opts map[string]string) (api.SensMailFilter, error) {
	f := api.SensMailFilter{Sender: opts["sender"], Recipient: opts["recipient"], Title: opts["title"]}
	if v := opts["status"]; v != "" {
		f.Status = strings.Split(v, ",")
	}
	if v, ok := opts["page"]; ok {
		page, err := strconv.Atoi(v)
		if err != nil || page < 0 {
			return f, fmt.Errorf("page 는 0 이상 정수여야 한다: '%s'", v)
		}
		f.Page = page
	}
	return f, nil
}

type sensProjectResult struct {
	ProjectID    string `json:"projectId"`
	ProjectName  string `json:"projectName"`
	UseSms       bool   `json:"useSms"`
	UseKkoBizMsg bool   `json:"useKkoBizMsg"`
	// 문서에 없는 필드라 응답에 없으면 뺀다.
	UseMail       *bool  `json:"useMail,omitempty"`
	MailServiceID string `json:"mailServiceId,omitempty"`
}

func newSensProjectResult(d map[string]any) sensProjectResult {
	res := sensProjectResult{
		ProjectID: api.Str(d, "projectId"), ProjectName: api.Str(d, "projectName"),
		UseSms: api.Bool(d, "useSms"), UseKkoBizMsg: api.Bool(d, "useKkoBizMsg"),
		MailServiceID: api.Str(d, "mailService", "serviceId"),
	}
	if v, ok := d["useMail"].(bool); ok {
		res.UseMail = &v
	}
	return res
}

type sensProjectDeleteResult struct {
	ProjectID string `json:"projectId"`
	Deleted   bool   `json:"deleted"`
}

type sensMailSendResult struct {
	ServiceID      string `json:"serviceId"`
	RequestID      string `json:"requestId"`
	RequestCount   int    `json:"requestCount"`
	CreateDateTime string `json:"createDateTime"`
}

func sensUsage(p map[string]any) string {
	var parts []string
	for _, f := range [][2]string{{"mail", "useMail"}, {"sms", "useSms"}, {"biz", "useKkoBizMsg"}} {
		v := "-"
		if on, ok := p[f[1]].(bool); ok {
			v = yn(on)
		}
		parts = append(parts, f[0]+"="+v)
	}
	return strings.Join(parts, " ")
}

func renderSensProjects(w io.Writer, projects []map[string]any) {
	if len(projects) == 0 {
		fmt.Fprintln(w, "(프로젝트 없음)")
		return
	}
	for _, p := range projects {
		line := fmt.Sprintf("%s %s id=%s", api.Str(p, "projectName"), sensUsage(p), api.Str(p, "projectId"))
		if desc := api.Str(p, "projectDesc"); desc != "" {
			line += " " + printable(desc)
		}
		fmt.Fprintln(w, line)
		if id := api.Str(p, "mailService", "serviceId"); id != "" {
			fmt.Fprintf(w, "  mail serviceId %s\n", id)
		}
	}
}

func renderSensProject(w io.Writer, d map[string]any) {
	r := rows{w: w, width: 14}
	r.put("projectName", api.Str(d, "projectName"))
	r.put("projectId", api.Str(d, "projectId"))
	r.put("desc", orDash(printable(api.Str(d, "projectDesc"))))
	r.put("use", sensUsage(d))
	for _, f := range [][2]string{{"mail", "mailService"}, {"sms", "smsService"}, {"biz", "kkoBizMsgService"}} {
		if id := api.Str(d, f[1], "serviceId"); id != "" {
			r.put(f[0], "serviceId="+id)
		}
	}
	r.put("created", api.Str(d, "createTime"))
	r.put("updated", dash(d, "updateTime"))
}

func renderSensRequests(w io.Writer, ref string, f api.SensMailFilter, d map[string]any) {
	from, to := api.ISOSeconds(f.From), api.ISOSeconds(f.To)
	items := api.Objs(d, "requests")
	if len(items) == 0 {
		fmt.Fprintf(w, "(%s .. %s 발송 요청 없음 — 이력 보관은 최대 2개월)\n", from, to)
		return
	}
	for _, it := range items {
		line := fmt.Sprintf("%s %s %s from=%s mails=%s recipients=%s %s", api.Str(it, "createDateTime"), api.Str(it, "status"),
			api.Str(it, "requestId"), printable(api.Str(it, "senderAddress")),
			api.Str(it, "requestCount"), api.Str(it, "recipientCount"), api.Str(it, "dispatchType"))
		if at := api.Str(it, "reservationDateTime"); at != "" {
			line += " reserved=" + at
		}
		fmt.Fprintln(w, line)
	}
	sensNextPage(w, f, d, len(items), "ncp sens mail-requests "+shellQuote(ref)+" from="+from+" to="+to)
}

func renderSensRequest(w io.Writer, ref string, d map[string]any) {
	r := rows{w: w, width: 12}
	status := api.Str(d, "status")
	r.put("requestId", api.Str(d, "requestId"))
	r.put("status", status)
	r.put("created", api.Str(d, "createDateTime"))
	r.put("reserved", dash(d, "reservationDateTime"))
	r.putf("mails", "%s (발송 %s, 종료 %s)", api.Str(d, "requestCount"), api.Str(d, "sentCount"), api.Str(d, "finishCount"))
	for _, s := range api.Objs(d, "countsByStatus") {
		r.putf("count", "%s %s", api.Str(s, "status"), api.Str(s, "count"))
	}
	mails := fmt.Sprintf("ncp sens mails %s %s", shellQuote(ref), shellQuote(api.Str(d, "requestId")))
	switch {
	case !slices.Contains([]string{"COMPLETED", "FAILED", "PARTIAL_FAILED", "CANCELED"}, status):
		fmt.Fprintln(w, "(아직 끝나지 않았다 — 잠시 뒤 다시 조회한다)")
	case status == "FAILED" || status == "PARTIAL_FAILED":
		fmt.Fprintf(w, "실패한 메일: %s status=FAILED,PARTIAL_FAILED\n", mails)
	}
}

func renderSensMails(w io.Writer, ref, requestID string, f api.SensMailFilter, d map[string]any) {
	items := api.Objs(d, "mails")
	if len(items) == 0 {
		fmt.Fprintln(w, "(조건에 맞는 메일 없음)")
		return
	}
	for _, it := range items {
		to := printable(api.Str(it, "representativeRecipient"))
		if n := int(api.Num(it, "recipientCount")); n > 1 {
			to += fmt.Sprintf("(+%d)", n-1)
		}
		fmt.Fprintf(w, "%s %s %s to=%s %s\n", api.Str(it, "createDateTime"), api.Str(it, "status"),
			api.Str(it, "mailId"), to, printable(api.Str(it, "title")))
	}
	sensNextPage(w, f, d, len(items), "ncp sens mails "+shellQuote(ref)+" "+shellQuote(requestID))
}

// sensNextPage 는 base 에 필터를 그대로 다시 붙인다. 하나라도 빠지면 다음 페이지가 다른 목록이 된다.
func sensNextPage(w io.Writer, f api.SensMailFilter, d map[string]any, shown int, base string) {
	if f.Page+1 >= int(api.Num(d, "totalPages")) {
		return
	}
	for _, kv := range [][2]string{{"status", strings.Join(f.Status, ",")}, {"sender", f.Sender}, {"recipient", f.Recipient}, {"title", f.Title}} {
		if kv[1] != "" {
			base += " " + shellQuote(kv[0]+"="+kv[1])
		}
	}
	fmt.Fprintf(w, "(전체 %s건 중 %d건 — 다음 페이지: %s page=%d)\n", api.Str(d, "totalElements"), shown, base, f.Page+1)
}

// 코드만으로는 다음 행동이 안 보이는 결과의 안내.
var sensResultHints = map[string]string{
	"CONTENT_HAS_TAG_FORM": "제목·본문에 치환되지 않은 ${...} 나 #{...} 가 남았다",
	"SEND_BLOCK_ADDRESS":   "앞선 영구 실패로 계정 전체에서 차단된 주소다(기본 7일) — 해제는 콘솔 SENS > MAIL > Send block list 에서만 된다",
}

// 본문은 HTML 이라 크기만 찍는다 — 비밀이라 감추는 것이 아니므로 --json 에는 원문이 있다.
func renderSensMail(w io.Writer, d map[string]any) {
	r := rows{w: w, width: 12}
	r.put("mailId", api.Str(d, "mailId"))
	r.put("requestId", api.Str(d, "requestId"))
	r.put("status", api.Str(d, "status"))
	from := printable(api.Str(d, "senderAddress"))
	if name := api.Str(d, "senderName"); name != "" {
		from = printable(name) + " <" + from + ">"
	}
	r.put("from", from)
	r.put("title", printable(api.Str(d, "title")))
	r.putf("body", "%d bytes (원문은 --json)", len(api.Str(d, "body")))
	r.put("created", api.Str(d, "createDateTime"))
	r.put("reserved", dash(d, "reservationDateTime"))
	r.put("sent", dash(d, "sendDateTime"))
	for _, f := range api.Objs(d, "attachFiles") {
		r.putf("attach", "%s %s bytes id=%s", printable(api.Str(f, "fileName")), api.Str(f, "fileSize"), api.Str(f, "fileId"))
	}
	for _, to := range api.Objs(d, "recipients") {
		code := api.Str(to, "sendResultCode")
		line := fmt.Sprintf("%s %s %s %s retry=%s read=%s", api.Str(to, "type"), printable(api.Str(to, "address")),
			api.Str(to, "status"), orDash(code), api.Str(to, "retryCount"), yn(api.Bool(to, "received")))
		if msg := api.Str(to, "sendResultMessage"); msg != "" {
			line += " " + printable(msg)
		}
		r.put("recipient", line)
		if hint := sensResultHints[code]; hint != "" {
			r.put("", hint)
		}
	}
}
