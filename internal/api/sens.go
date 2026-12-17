// Simple & Easy Notification Service — signature v2 계열이고 host 에 path prefix 가 없어 서명은 공통
// 클라이언트 그대로다. 프로젝트(`/common/v2`)와 메일(`/mail/v2`)만 다룬다.
//
// 같은 host 인데 실패 본문이 둘이다. 프로젝트는 `error` 가 문자열이고 메일 v2 는 객체다(sensError).
//
// 공식 스펙: https://api.ncloud-docs.com/docs/sens-overview

package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	sensTimeout         = 20 * time.Second
	sensProjectPageSize = 100

	// SensMailPageSize 는 메일 목록 한 페이지다. 문서의 상한은 1000 이다.
	SensMailPageSize = 100

	sensMailServicePrefix = "ncp:mail:"
)

type Sens struct {
	c    *Client
	host string
}

func NewSens(c *Client) *Sens { return &Sens{c: c, host: c.site.apigw.sens} }

func (s *Sens) call(ctx context.Context, method, path string, body any) (any, error) {
	ctx, cancel := context.WithTimeout(ctx, sensTimeout)
	defer cancel()

	r, err := s.c.Request(ctx, s.host, method, path, body)
	if err != nil {
		return nil, err
	}
	return sensResult(r)
}

func (s *Sens) callObj(ctx context.Context, method, path string, body any) (map[string]any, error) {
	v, err := s.call(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	return sensObject(v)
}

func sensResult(r *Response) (any, error) {
	if err := sensError(r); err != nil {
		// 없는 projectId·serviceId 도 404 가 아니라 권한 오류로 온다(실호출 확인).
		if r.Status == http.StatusForbidden {
			return nil, fmt.Errorf("%w — 권한이 없거나 projectId·serviceId 가 틀렸다", err)
		}
		return nil, err
	}
	// 프로젝트 삭제의 성공은 204 + 빈 본문이다.
	if r.Status == http.StatusNoContent {
		return nil, nil
	}
	if err := httpFailure(r); err != nil {
		return nil, err
	}
	return r.JSON, nil
}

func sensObject(v any) (map[string]any, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("응답이 객체가 아니다: %s", truncate(AsStr(v), 200))
	}
	return m, nil
}

// sensError 는 두 실패 본문을 APIError 하나로 모은다.
//
//	프로젝트  { status, error: "Forbidden", message }
//	메일 v2   { error: { errorCode, message, detail?, fieldErrors? } }
//
// 게이트웨이가 만드는 실패는 메일과 같은 객체지만 상세가 `details` 다. 그것만 읽으면 메일의 사유가 사라진다.
func sensError(r *Response) error {
	m, ok := r.JSON.(map[string]any)
	if !ok {
		return nil
	}
	if name, isStr := m["error"].(string); isStr && name != "" {
		return &APIError{Code: Str(m, "status"), Message: name, Details: Str(m, "message")}
	}
	err := gatewayError(r)
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return err
	}
	var reasons []string
	for _, reason := range []string{apiErr.Details, Str(m, "error", "detail")} {
		if reason != "" {
			reasons = append(reasons, reason)
		}
	}
	for _, f := range Objs(m, "error", "fieldErrors") {
		reasons = append(reasons, Str(f, "field")+": "+Str(f, "message"))
	}
	apiErr.Details = strings.Join(reasons, " / ")
	return apiErr
}

// ── 프로젝트 ────────────────────────────────────────────────────────────────

const sensProjectsPath = "/common/v2/projects"

func sensProjectPath(id string) string { return sensProjectsPath + "/" + encodeURIComponent(id) }

// Projects 는 래퍼 없는 배열이다. 전체 건수가 응답에 없어 짧은 페이지에서 끝낸다. pageIndex 는 0-base 다.
func (s *Sens) Projects(ctx context.Context) ([]map[string]any, error) {
	out := []map[string]any{}
	for page := 0; ; page++ {
		v, err := s.call(ctx, "GET", fmt.Sprintf("%s?pageSize=%d&pageIndex=%d", sensProjectsPath, sensProjectPageSize, page), nil)
		if err != nil {
			return nil, err
		}
		if _, isArr := v.([]any); !isArr {
			return nil, fmt.Errorf("응답이 배열이 아니다: %s", truncate(AsStr(v), 200))
		}
		batch := AsObjs(v)
		out = append(out, batch...)
		if len(batch) < sensProjectPageSize {
			return out, nil
		}
	}
}

func (s *Sens) Project(ctx context.Context, id string) (map[string]any, error) {
	return s.callObj(ctx, "GET", sensProjectPath(id), nil)
}

func (s *Sens) projectByName(ctx context.Context, name string) (map[string]any, error) {
	if name == "" {
		return nil, errors.New("project 이름 또는 projectId 가 필요하다")
	}
	items, err := s.Projects(ctx)
	if err != nil {
		return nil, err
	}
	return PickOne(name, items, RefSpec{
		Kind: "project", Hint: "'ncp sens projects' 로 확인",
		NameKey: "projectName", IDKey: "projectId", IDLabel: "projectId",
		Detail: func(m map[string]any) string { return Str(m, "createTime") },
	})
}

func (s *Sens) ResolveProjectID(ctx context.Context, ref string) (string, error) {
	if LooksLikeUUID(ref) {
		return ref, nil
	}
	p, err := s.projectByName(ctx, ref)
	if err != nil {
		return "", err
	}
	return Str(p, "projectId"), nil
}

// SensProjectSettings 의 nil 은 "주지 않았다" 다.
type SensProjectSettings struct {
	Desc           *string
	SMS, Biz, Mail *bool
}

// useMail 은 조회 응답에는 오지만 생성·수정 문서에 없다. 요청하지 않았으면 보내지 않는다.
type sensProjectCreateBody struct {
	ProjectName  string  `json:"projectName"`
	ProjectDesc  *string `json:"projectDesc,omitempty"`
	UseKkoBizMsg *bool   `json:"useKkoBizMsg,omitempty"`
	UseSms       *bool   `json:"useSms,omitempty"`
	UseMail      *bool   `json:"useMail,omitempty"`
}

type sensProjectUpdateBody struct {
	ProjectDesc  *string `json:"projectDesc"`
	UseKkoBizMsg *bool   `json:"useKkoBizMsg"`
	UseSms       *bool   `json:"useSms"`
	UseMail      *bool   `json:"useMail,omitempty"`
}

func (s *Sens) CreateProject(ctx context.Context, name string, set SensProjectSettings) (map[string]any, error) {
	return s.callObj(ctx, "POST", sensProjectsPath, sensProjectCreateBody{
		ProjectName: name, ProjectDesc: set.Desc, UseKkoBizMsg: set.Biz, UseSms: set.SMS, UseMail: set.Mail,
	})
}

// UpdateProject 는 준 항목만 바꾼다. PUT 은 빠진 useSms·useKkoBizMsg 를 false 로 되돌리므로 set 의 빈
// 항목을 현재 값으로 채워 보낸다 — 호출 뒤 set 은 실제로 보낸 값이다. useMail 도 현재 값이 있으면
// 싣는다. 서버가 이 필드를 거부하면 에러로 보이지만, 빼고 보내서 메일이 꺼지면 보이지 않는다.
func (s *Sens) UpdateProject(ctx context.Context, id string, set *SensProjectSettings) (map[string]any, error) {
	cur, err := s.Project(ctx, id)
	if err != nil {
		return nil, err
	}
	if set.Desc == nil {
		desc := Str(cur, "projectDesc")
		set.Desc = &desc
	}
	for _, f := range []struct {
		key string
		dst **bool
	}{{"useKkoBizMsg", &set.Biz}, {"useSms", &set.SMS}, {"useMail", &set.Mail}} {
		if *f.dst != nil {
			continue
		}
		if v, isBool := cur[f.key].(bool); isBool {
			*f.dst = &v
		} else if f.key != "useMail" {
			return nil, fmt.Errorf("현재 %s 를 읽을 수 없어 수정하지 않았다 — 빼고 보내면 꺼진다", f.key)
		}
	}
	return s.callObj(ctx, "PUT", sensProjectPath(id), sensProjectUpdateBody{
		ProjectDesc: set.Desc, UseKkoBizMsg: set.Biz, UseSms: set.SMS, UseMail: set.Mail,
	})
}

func (s *Sens) DeleteProject(ctx context.Context, id string) error {
	_, err := s.call(ctx, "DELETE", sensProjectPath(id), nil)
	return err
}

// ── 메일 ────────────────────────────────────────────────────────────────────

type SensMail struct {
	*Sens
	base string
}

func NewSensMail(c *Client) (*SensMail, error) {
	if c.site.sensMail == "" {
		return nil, c.site.absent("SENS 메일 API")
	}
	return &SensMail{Sens: NewSens(c), base: c.site.sensMail}, nil
}

// ResolveServiceID 는 메일 serviceId(`ncp:mail:…`)를 그대로 받고, 아니면 프로젝트에서 찾는다.
func (s *SensMail) ResolveServiceID(ctx context.Context, ref string) (string, error) {
	if strings.HasPrefix(ref, sensMailServicePrefix) {
		return ref, nil
	}
	find := s.projectByName
	if LooksLikeUUID(ref) {
		find = s.Project
	}
	p, err := find(ctx, ref)
	if err != nil {
		return "", err
	}
	id := Str(p, "mailService", "serviceId")
	if id == "" {
		return "", fmt.Errorf("project '%s' 에 메일 서비스가 없다 — 콘솔 SENS > Project 에서 MAIL 을 켠다", ref)
	}
	return id, nil
}

// requestsPath 는 serviceId 의 ':' 를 인코딩하지 않는다. 문서의 요청 URL 이 그 모양이고, 서명 입력이 곧 URL 이다.
func (s *SensMail) requestsPath(serviceID string, segments ...string) string {
	p := s.base + "/services/" + strings.ReplaceAll(encodeURIComponent(serviceID), "%3A", ":") + "/requests"
	for _, seg := range segments {
		p += "/" + encodeURIComponent(seg)
	}
	return p
}

// SensMailFilter 의 빈 값은 보내지 않는다.
type SensMailFilter struct {
	// 접수 일시 구간. 발송 요청 목록에서만 쓴다.
	From, To  time.Time
	Status    []string
	Sender    string
	Recipient string
	Title     string
	Page      int
}

func (f SensMailFilter) query() string {
	var q []string
	add := func(key, v string) {
		if v != "" {
			q = append(q, key+"="+encodeURIComponent(v))
		}
	}
	if !f.From.IsZero() {
		add("fromDateTime", ISOSeconds(f.From))
		add("toDateTime", ISOSeconds(f.To))
	}
	// 여러 값은 키를 반복한다. 쉼표로 이은 값은 지원하지 않는다.
	for _, v := range f.Status {
		add("status", v)
	}
	add("senderAddress", f.Sender)
	add("recipientAddress", f.Recipient)
	add("title", f.Title)
	add("pageNo", strconv.Itoa(f.Page))
	add("pageSize", strconv.Itoa(SensMailPageSize))
	return strings.Join(q, "&")
}

func (s *SensMail) Requests(ctx context.Context, serviceID string, f SensMailFilter) (map[string]any, error) {
	return s.callObj(ctx, "GET", s.requestsPath(serviceID)+"?"+f.query(), nil)
}

// RequestStatus 의 응답은 종료 상태 전까지 다음 폴링 간격을 retry-after 헤더로 준다. Response 가 헤더를
// 담지 않아 쓰지 않는다 — 폴링하지 않고 한 번만 조회한다.
func (s *SensMail) RequestStatus(ctx context.Context, serviceID, requestID string) (map[string]any, error) {
	return s.callObj(ctx, "GET", s.requestsPath(serviceID, requestID), nil)
}

func (s *SensMail) Mails(ctx context.Context, serviceID, requestID string, f SensMailFilter) (map[string]any, error) {
	return s.callObj(ctx, "GET", s.requestsPath(serviceID, requestID, "mails")+"?"+f.query(), nil)
}

func (s *SensMail) Mail(ctx context.Context, serviceID, requestID, mailID string) (map[string]any, error) {
	return s.callObj(ctx, "GET", s.requestsPath(serviceID, requestID, "mails", mailID), nil)
}

// Send 의 성공은 접수(202)일 뿐이고 발송 결과는 RequestStatus 로 본다.
//
// 응답을 못 받았거나 5xx 면 접수됐는지 알 수 없다. 그대로 다시 보내면 같은 메일이 두 번 나가므로
// 에러가 확인 방법을 말한다. 수신자가 많으면 오래 걸릴 수 있어 Client 의 타임아웃만 쓴다.
func (s *SensMail) Send(ctx context.Context, serviceID string, m SensMailBody) (map[string]any, error) {
	unknown := func(err error) error {
		return fmt.Errorf("%w — 접수 여부를 알 수 없다. 다시 보내기 전에 'ncp sens mail-requests %s' 로 확인할 것", err, serviceID)
	}
	r, err := s.c.Request(ctx, s.host, "POST", s.requestsPath(serviceID), m)
	if err != nil {
		return nil, unknown(err)
	}
	v, err := sensResult(r)
	if err != nil {
		if r.Status >= 500 || r.OK {
			return nil, unknown(err)
		}
		return nil, err
	}
	d, err := sensObject(v)
	if err != nil {
		return nil, unknown(err)
	}
	if Str(d, "requestId") == "" {
		return nil, unknown(fmt.Errorf("응답에 requestId 가 없다: %s", truncate(r.Text, 200)))
	}
	return d, nil
}

// SensMailBody 는 메일 발송 요청 바디다 (sens-mail-request-create §요청 바디). bool 은 전부 포인터다 —
// individual 과 useBasicUnsubscribeMessage 의 기본값이 true 라 false 를 생략하면 뜻이 뒤집힌다.
type SensMailBody struct {
	SenderAddress              string              `json:"senderAddress,omitempty"`
	SenderName                 string              `json:"senderName,omitempty"`
	TemplateNo                 *int64              `json:"templateNo,omitempty"`
	Title                      string              `json:"title,omitempty"`
	Body                       string              `json:"body,omitempty"`
	Individual                 *bool               `json:"individual,omitempty"`
	ConfirmAndSend             *bool               `json:"confirmAndSend,omitempty"`
	Advertising                *bool               `json:"advertising,omitempty"`
	Parameters                 map[string]any      `json:"parameters,omitempty"`
	ReservationDateTime        string              `json:"reservationDateTime,omitempty"`
	AttachFileIDs              []string            `json:"attachFileIds,omitempty"`
	Recipients                 []SensMailRecipient `json:"recipients,omitempty"`
	RecipientGroupFilter       *SensMailGroups     `json:"recipientGroupFilter,omitempty"`
	UseBasicUnsubscribeMessage *bool               `json:"useBasicUnsubscribeMessage,omitempty"`
	UnsubscribeMessage         string              `json:"unsubscribeMessage,omitempty"`
}

type SensMailRecipient struct {
	Address    string         `json:"address"`
	Name       string         `json:"name,omitempty"`
	Type       string         `json:"type,omitempty"`
	Parameters map[string]any `json:"parameters,omitempty"`
}

type SensMailGroups struct {
	Operator string   `json:"operator,omitempty"`
	Groups   []string `json:"groups"`
}

// ParseSensMailBody 는 모르는 필드를 거부한다. `confirmAndSend` 나 `reservationDateTime` 의 오타를
// 버리면 확인·예약 없이 즉시 발송된다.
func ParseSensMailBody(r io.Reader) (SensMailBody, error) {
	var b SensMailBody
	err := decodeStrict(r, "메일 요청", &b)
	return b, err
}

// Validate 는 문서의 조건부 필수 규칙만 왕복 전에 본다. 길이·한도는 서버가 fieldErrors 로 답한다.
func (b SensMailBody) Validate() error {
	if b.TemplateNo == nil && (b.SenderAddress == "" || b.Title == "" || b.Body == "") {
		return errors.New("templateNo 가 없으면 senderAddress·title·body 가 모두 필요하다")
	}
	if len(b.Recipients) == 0 && b.RecipientGroupFilter == nil {
		return errors.New("recipients 나 recipientGroupFilter 가 필요하다")
	}
	individual := b.Individual == nil || *b.Individual
	if !individual && b.RecipientGroupFilter != nil {
		return errors.New("recipientGroupFilter 는 개인 발송(individual=true)에서만 쓴다")
	}
	hasTo := false
	for i, r := range b.Recipients {
		if r.Address == "" {
			return fmt.Errorf("recipients[%d].address 가 비었다", i)
		}
		// 옛 Cloud Outbound Mailer 의 받는 사람은 'R' 이었다.
		if !slices.Contains([]string{"", "TO", "CC", "BCC"}, r.Type) {
			return fmt.Errorf("recipients[%d].type 은 TO·CC·BCC 중 하나다: '%s'", i, r.Type)
		}
		isTo := r.Type == "" || r.Type == "TO"
		hasTo = hasTo || isTo
		if individual && !isTo {
			return fmt.Errorf("recipients[%d].type %s 는 individual=false 일 때만 쓴다 (기본값 true)", i, r.Type)
		}
	}
	if len(b.Recipients) > 0 && !hasTo {
		return errors.New("recipients 에 TO 수신자가 1명 이상 필요하다")
	}
	return nil
}
