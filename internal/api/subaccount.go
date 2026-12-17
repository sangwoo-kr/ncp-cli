// Sub Account — signature v2 계열이고 host 에 path prefix 가 없어 서명은 공통 클라이언트 그대로다.
//
// 응답 봉투는 이 repo 에서 네 번째 형태다. 성공 응답이 래퍼 없이 페이로드 그대로 오고
// (목록은 `{ page, totalPages, items, isLast }`, Access Key 조회는 배열), 실패는
// `{ errorCode, message }` 다. 변이 계열만 `{ success, id?, message? }` 를(정책·그룹 연결은
// 대상별 배열로) 주는데 개요 §응답 상태 코드가 HTTP 200 에 실패를 실을 수 있다고 명시하므로
// success 를 따로 검사한다.
//
// 공식 스펙: https://api.ncloud-docs.com/docs/management-subaccount
// External Access API 는 host 가 다르다(`externalaccess.apigw.ntruss.com`) — 여기 범위 밖.

package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

const (
	subAccountTimeout = 20 * time.Second
)

type SubAccount struct {
	c    *Client
	host string
}

func NewSubAccount(c *Client) *SubAccount {
	return &SubAccount{c: c, host: c.site.apigw.subAccount}
}

func (s *SubAccount) call(ctx context.Context, method, path string, body any) (any, error) {
	v, err := s.callNoSuccessCheck(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	// 상태코드만 보면 삭제 실패가 성공 메시지가 된다. 정책·그룹 연결 계열은 대상마다
	// `[{ success, id, name }]` 배열로 답하므로 원소도 본다.
	items := AsObjs(v)
	if m, isObj := v.(map[string]any); isObj {
		items = []map[string]any{m}
	}
	for _, m := range items {
		if ok, isBool := m["success"].(bool); isBool && !ok {
			msg := Str(m, "message")
			if msg == "" {
				msg = compact(m)
			}
			return nil, &APIError{Raw: msg}
		}
	}
	return v, nil
}

// callNoSuccessCheck 는 success 검사를 뺀 call 이다. 정책 유효성 확인은 유효하지 않은 정책을
// `{ success: false, details }` 로 답하는데, 그것은 실패가 아니라 조회 결과다.
func (s *SubAccount) callNoSuccessCheck(ctx context.Context, method, path string, body any) (any, error) {
	ctx, cancel := context.WithTimeout(ctx, subAccountTimeout)
	defer cancel()

	r, err := s.c.Request(ctx, s.host, method, path, body)
	if err != nil {
		return nil, err
	}
	// 실패는 { errorCode, message } 로 온다. 4xx 원문 text 보다 구체적이라 HTTP 검사보다 먼저 본다.
	if m, isObj := r.JSON.(map[string]any); isObj {
		if code, has := m["errorCode"]; has {
			return nil, &APIError{Raw: strings.TrimSpace(AsStr(code) + " " + Str(m, "message"))}
		}
	}
	if !r.OK || r.JSON == nil {
		return nil, &HTTPError{Status: r.Status, Text: r.Text}
	}
	return r.JSON, nil
}

func (s *SubAccount) callObj(ctx context.Context, method, path string, body any) (map[string]any, error) {
	v, err := s.call(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("응답이 객체가 아니다: %s", truncate(AsStr(v), 200))
	}
	return m, nil
}

// listAll 은 목록 계열 공통 페이지네이션이다. page 는 **0-base** 다 — Secret Manager 의
// pageNo 는 1-base 라 복사해 오면 첫 페이지를 두 번 읽는다. 서비스마다 다르다.
func (s *SubAccount) listAll(ctx context.Context, path, query string) ([]map[string]any, error) {
	if query != "" {
		query += "&"
	}
	out := []map[string]any{}
	for page := 0; ; page++ {
		d, err := s.callObj(ctx, "GET", fmt.Sprintf("%s?%spage=%d&size=100", path, query, page), nil)
		if err != nil {
			return nil, err
		}
		batch := Objs(d, "items")
		out = append(out, batch...)

		// isLast 가 안 오는 응답 변형에서 무한 루프가 되지 않게, 마지막 판정을 보수적으로 한다.
		last := true
		if v, ok := d["isLast"].(bool); ok {
			last = v
		}
		if len(batch) == 0 || last {
			return out, nil
		}
	}
}

func accountPath(id, suffix string) string {
	return "/api/v1/sub-accounts/" + encodeURIComponent(id) + suffix
}

func rolePath(id, suffix string) string {
	return "/api/v1/roles/" + encodeURIComponent(id) + suffix
}

// NormalizeRoleType — 문서가 역할 타입 오입력을 400 으로 거부하므로 API 왕복 전에 로컬에서
// 걸러낸다. SSO 역할은 Ncloud Single Sign-On 서비스에서만 만들 수 있어 여기 없다.
func NormalizeRoleType(s string) (string, error) {
	switch strings.ToLower(s) {
	case "server":
		return "Server", nil
	case "account":
		return "Account", nil
	case "service":
		return "Service", nil
	}
	return "", fmt.Errorf("role type 은 Server|Account|Service 중 하나여야 한다: '%s'", s)
}

// subAccountId·groupId·policyId 는 전부 UUID 형식이다. loginId 도 hex 와 '-' 만으로 지을 수는
// 있어 문자열 공간이 이론상 겹치지만, UUID 꼴이면 아이디로 읽는다 — 그런 loginId 는 목록에서
// 아이디를 얻어 쓰면 된다.

func (s *SubAccount) ResolveAccountID(ctx context.Context, ref string) (string, error) {
	if ref == "" {
		return "", errors.New("loginId 또는 subAccountId 가 필요하다")
	}
	if LooksLikeUUID(ref) {
		return ref, nil
	}
	// searchWord 검색은 부분 일치라 정확 일치로 다시 거른다. loginId 는 중복 생성이 안 되므로
	// 매치는 0 또는 1개다.
	items, err := s.listAll(ctx, "/api/v1/sub-accounts", "searchColumn=loginId&searchWord="+encodeURIComponent(ref))
	if err != nil {
		return "", err
	}
	m, err := PickOne(ref, items, RefSpec{
		Kind: "sub account", Hint: "'ncp subaccount list' 로 확인",
		NameKey: "loginId", First: true,
	})
	if err != nil {
		return "", err
	}
	return Str(m, "subAccountId"), nil
}

func (s *SubAccount) ResolveRoleID(ctx context.Context, ref string) (string, error) {
	if ref == "" {
		return "", errors.New("role 이름 또는 roleNo 가 필요하다")
	}
	if LooksLikeUUID(ref) {
		return ref, nil
	}
	// 역할 이름은 중복 생성이 안 되므로(중복 시 9011) 매치는 0 또는 1개다.
	items, err := s.listAll(ctx, "/api/v1/roles", "searchColumn=roleName&searchWord="+encodeURIComponent(ref))
	if err != nil {
		return "", err
	}
	m, err := PickOne(ref, items, RefSpec{
		Kind: "role", Hint: "'ncp subaccount roles' 로 확인",
		NameKey: "roleName", First: true,
	})
	if err != nil {
		return "", err
	}
	return Str(m, "roleNo"), nil
}

func (s *SubAccount) ResolvePolicyID(ctx context.Context, ref string) (string, error) {
	if ref == "" {
		return "", errors.New("policy 이름 또는 policyId 가 필요하다")
	}
	if LooksLikeUUID(ref) {
		return ref, nil
	}
	items, err := s.listAll(ctx, "/api/v1/policies", "searchColumn=policyName&searchWord="+encodeURIComponent(ref))
	if err != nil {
		return "", err
	}
	// 관리형과 사용자 정의 정책의 이름이 겹치면 어느 권한을 줬는지 모르는 채로 성공한다.
	m, err := PickOne(ref, items, RefSpec{
		Kind: "policy", Hint: fmt.Sprintf("'ncp subaccount policies %s' 로 확인", ref),
		NameKey: "policyName", IDKey: "policyId", IDLabel: "policyId",
		Detail: func(m map[string]any) string { return "[" + Str(m, "policyType") + "]" },
	})
	if err != nil {
		return "", err
	}
	return Str(m, "policyId"), nil
}

// ResolveGroupID — 그룹 목록에는 검색 파라미터가 없어 전체를 받아 정확 일치로 고른다.
// 그룹 이름의 중복 생성 가능 여부는 문서에 없으므로 중복이면 groupId 를 요구한다.
func (s *SubAccount) ResolveGroupID(ctx context.Context, ref string) (string, error) {
	if ref == "" {
		return "", errors.New("group 이름 또는 groupId 가 필요하다")
	}
	if LooksLikeUUID(ref) {
		return ref, nil
	}
	items, err := s.Groups(ctx)
	if err != nil {
		return "", err
	}
	m, err := PickOne(ref, items, RefSpec{
		Kind: "group", Hint: "'ncp subaccount groups' 로 확인",
		NameKey: "groupName", IDKey: "groupId", IDLabel: "groupId",
		Detail: func(map[string]any) string { return "" },
	})
	if err != nil {
		return "", err
	}
	return Str(m, "groupId"), nil
}

func (s *SubAccount) ResolveAccountIDs(ctx context.Context, refs []string) ([]string, error) {
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		id, err := s.ResolveAccountID(ctx, ref)
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}

func (s *SubAccount) ResolvePolicyIDs(ctx context.Context, refs []string) ([]string, error) {
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		id, err := s.ResolvePolicyID(ctx, ref)
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}

func (s *SubAccount) Accounts(ctx context.Context) ([]map[string]any, error) {
	return s.listAll(ctx, "/api/v1/sub-accounts", "")
}

func (s *SubAccount) Account(ctx context.Context, id string) (map[string]any, error) {
	return s.callObj(ctx, "GET", accountPath(id, ""), nil)
}

func (s *SubAccount) CreateAccount(ctx context.Context, loginID, name, memo string) (map[string]any, error) {
	// 콘솔 없는 API 전용 계정. needPasswordGenerate=true 로 조건부 필수인 password 를 피한다 —
	// 콘솔 접근이 없어 생성된 비밀번호는 쓸 데가 없으므로 응답의 generatedPassword 도 쓰지 않는다.
	return s.callObj(ctx, "POST", "/api/v1/sub-accounts", subAccountCreateBody{
		LoginID:              loginID,
		Name:                 name,
		CanAPIGatewayAccess:  true,
		CanConsoleAccess:     false,
		NeedPasswordGenerate: true,
		NeedPasswordReset:    false,
		Memo:                 memo,
	})
}

func (s *SubAccount) DeleteAccount(ctx context.Context, id string) error {
	_, err := s.call(ctx, "DELETE", accountPath(id, ""), nil)
	return err
}

func (s *SubAccount) ConsoleAccessRule(ctx context.Context, id string) (map[string]any, error) {
	return s.callObj(ctx, "GET", accountPath(id, "/access-rules/console"), nil)
}

func (s *SubAccount) APIAccessRule(ctx context.Context, id string) (map[string]any, error) {
	return s.callObj(ctx, "GET", accountPath(id, "/access-rules/api"), nil)
}

// LastAccessSummary 의 경로 prefix 는 /sub-accounts 가 아니라 /users 다.
func (s *SubAccount) LastAccessSummary(ctx context.Context, id string) (map[string]any, error) {
	return s.callObj(ctx, "GET", "/api/v1/users/"+encodeURIComponent(id)+"/last-access-summary", nil)
}

func (s *SubAccount) Keys(ctx context.Context, id string) ([]map[string]any, error) {
	v, err := s.call(ctx, "GET", accountPath(id, "/access-keys"), nil)
	if err != nil {
		return nil, err
	}
	return AsObjs(v), nil
}

func (s *SubAccount) CreateKey(ctx context.Context, id string) (map[string]any, error) {
	return s.callObj(ctx, "POST", accountPath(id, "/access-keys"), nil)
}

func (s *SubAccount) SetKeyState(ctx context.Context, id, accessKey string, active bool) error {
	_, err := s.call(ctx, "PUT", accountPath(id, "/access-keys"),
		accessKeyStateBody{AccessKey: accessKey, Active: active})
	return err
}

func (s *SubAccount) DeleteKey(ctx context.Context, id, accessKey string) error {
	_, err := s.call(ctx, "DELETE", accountPath(id, "/access-keys"), accessKeyBody{AccessKey: accessKey})
	return err
}

// 정책 할당/해제는 계정·역할 모두 `{ policyIdList }` 바디에 메서드만 다르다. API 가 배열을
// 받으므로 커맨드도 여러 정책을 한 번에 받는다.
func (s *SubAccount) SetAccountPolicies(ctx context.Context, id string, policyIDs []string, attach bool) error {
	return s.setPolicies(ctx, accountPath(id, "/policies"), policyIDs, attach)
}

func (s *SubAccount) SetRolePolicies(ctx context.Context, id string, policyIDs []string, attach bool) error {
	return s.setPolicies(ctx, rolePath(id, "/policies"), policyIDs, attach)
}

func (s *SubAccount) SetGroupPolicies(ctx context.Context, id string, policyIDs []string, attach bool) error {
	return s.setPolicies(ctx, groupPath(id, "/policies"), policyIDs, attach)
}

func (s *SubAccount) setPolicies(ctx context.Context, path string, policyIDs []string, attach bool) error {
	method := "DELETE"
	if attach {
		method = "POST"
	}
	_, err := s.call(ctx, method, path, policyListBody{PolicyIDList: policyIDs})
	return err
}

func (s *SubAccount) Roles(ctx context.Context, searchWord string) ([]map[string]any, error) {
	q := ""
	if searchWord != "" {
		q = "searchColumn=roleName&searchWord=" + encodeURIComponent(searchWord)
	}
	return s.listAll(ctx, "/api/v1/roles", q)
}

func (s *SubAccount) Role(ctx context.Context, id string) (map[string]any, error) {
	return s.callObj(ctx, "GET", rolePath(id, ""), nil)
}

func (s *SubAccount) CreateRole(ctx context.Context, name, roleType, desc string) (map[string]any, error) {
	body := roleCreateBody{RoleName: name, RoleType: roleType, DescCont: desc}
	// sessionExpirationSec 은 Account 타입만 필수이고 다른 타입은 거부된다(에러 9002).
	// 허용값 600|1800|3600|10800 중 콘솔 기본에 해당하는 3600 을 쓴다.
	if roleType == "Account" {
		body.SessionExpirationSec = 3600
	}
	return s.callObj(ctx, "POST", "/api/v1/roles", body)
}

func (s *SubAccount) DeleteRole(ctx context.Context, id string) error {
	_, err := s.call(ctx, "DELETE", rolePath(id, ""), nil)
	return err
}

// SetRoleState 는 상태를 **쿼리** active 로 보낸다 (suspendrole §요청 쿼리 파라미터).
// 바디로 보내면 쿼리가 비어 필수 파라미터 누락이 된다.
func (s *SubAccount) SetRoleState(ctx context.Context, id string, active bool) error {
	_, err := s.call(ctx, "PUT", rolePath(id, fmt.Sprintf("/enable?active=%t", active)), nil)
	return err
}

func (s *SubAccount) Groups(ctx context.Context) ([]map[string]any, error) {
	return s.listAll(ctx, "/api/v1/groups", "")
}

func groupPath(id, suffix string) string {
	return "/api/v1/groups/" + encodeURIComponent(id) + suffix
}

func (s *SubAccount) Group(ctx context.Context, id string) (map[string]any, error) {
	return s.callObj(ctx, "GET", groupPath(id, ""), nil)
}

// CreateGroup 은 tags 를 보내지 않는다 — 태그는 범위 밖이다.
func (s *SubAccount) CreateGroup(ctx context.Context, name string) (map[string]any, error) {
	return s.callObj(ctx, "POST", "/api/v1/groups", groupCreateBody{GroupName: name})
}

func (s *SubAccount) DeleteGroup(ctx context.Context, id string) error {
	_, err := s.call(ctx, "DELETE", groupPath(id, ""), nil)
	return err
}

// SetGroupMembers 는 그룹 기준 API 다 (attach/detachsubaccounttogroup). 서브 계정 기준인
// add/deletesubaccountfromgroup 은 같은 연결을 반대 방향에서 groupIdList 로 받는다.
func (s *SubAccount) SetGroupMembers(ctx context.Context, id string, accountIDs []string, attach bool) error {
	method := "DELETE"
	if attach {
		method = "POST"
	}
	_, err := s.call(ctx, method, groupPath(id, "/sub-accounts"), subAccountListBody{SubAccountIDList: accountIDs})
	return err
}

func (s *SubAccount) Policies(ctx context.Context, searchWord string) ([]map[string]any, error) {
	q := ""
	if searchWord != "" {
		q = "searchColumn=policyName&searchWord=" + encodeURIComponent(searchWord)
	}
	return s.listAll(ctx, "/api/v1/policies", q)
}

func policyPath(id, suffix string) string {
	return "/api/v1/policies/" + encodeURIComponent(id) + suffix
}

// Policy 는 권한 본문까지 받는다. withPermissions 를 빼면 기본값 false 라 permissions 가 없다.
func (s *SubAccount) Policy(ctx context.Context, id string) (map[string]any, error) {
	return s.callObj(ctx, "GET", policyPath(id, "?withPermissions=true"), nil)
}

// CreatePolicy 의 응답은 validationResult 를 함께 준다. 성공 응답은 policyId 를 반드시 담으므로
// 그것이 없으면 유효성 실패로 보고 결과를 에러에 싣는다.
func (s *SubAccount) CreatePolicy(ctx context.Context, body PolicyBody) (map[string]any, error) {
	d, err := s.callObj(ctx, "POST", "/api/v1/policies", body)
	if err != nil {
		return nil, err
	}
	if Str(d, "policyId") == "" {
		return nil, &APIError{Raw: "정책이 생성되지 않았다 — " + compact(d)}
	}
	return d, nil
}

// UpdatePolicy 는 permissions 를 통째로 바꾼다. description 을 빼면 기존 설명이 남는다(실호출 확인).
// 수정 바디에는 policyName·tags 가 없다 — 이름은 바꿀 수 없고 태그는 별도 API 다.
func (s *SubAccount) UpdatePolicy(ctx context.Context, id string, body PolicyBody) (map[string]any, error) {
	if len(body.Tags) > 0 {
		return nil, errors.New("tags 는 정책 수정으로 바꿀 수 없다 — 파일에서 tags 를 뺀다")
	}
	d, err := s.callObj(ctx, "PUT", policyPath(id, ""), policyUpdateBody{
		Description: body.Description, Permissions: body.Permissions,
	})
	if err != nil {
		return nil, err
	}
	if Str(d, "policyId") == "" {
		return nil, &APIError{Raw: "정책이 수정되지 않았다 — " + compact(d)}
	}
	return d, nil
}

// ValidatePolicy 의 URI 는 단수형 /policy/validation 이다. 문서의 curl 예시
// (/policy/{id}?withPermissions=true)는 요청 형식 표와 다르고, 표가 맞다.
func (s *SubAccount) ValidatePolicy(ctx context.Context, body PolicyBody) (map[string]any, error) {
	// 유효성 확인 바디에는 tags 가 없다.
	v, err := s.callNoSuccessCheck(ctx, "POST", "/api/v1/policy/validation", policyValidateBody{
		PolicyName: body.PolicyName, Description: body.Description, Permissions: body.Permissions,
	})
	if err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("응답이 객체가 아니다: %s", truncate(AsStr(v), 200))
	}
	return m, nil
}

// DeletePolicy — 서브 계정·그룹·역할에 할당된 정책은 삭제되지 않는다.
// 다른 삭제와 달리 성공 응답이 `{ success }` 없는 빈 본문의 200 이다(실호출 확인).
func (s *SubAccount) DeletePolicy(ctx context.Context, id string) error {
	_, err := s.call(ctx, "DELETE", policyPath(id, ""), nil)
	var he *HTTPError
	if errors.As(err, &he) && he.Status == 200 && strings.TrimSpace(he.Text) == "" {
		return nil
	}
	return err
}

// ParsePolicyBody 는 모르는 필드를 거부한다 — 오타(`resourceNrn`, `conditon`)로 condition 이 빠진
// 정책은 의도보다 넓은 권한으로 생성까지 성공한다.
func ParsePolicyBody(r io.Reader) (PolicyBody, error) {
	var b PolicyBody
	err := decodeStrict(r, "정책", &b)
	return b, err
}

// PolicyBody 는 정책 생성 요청 바디다 (createpolicy §요청 바디).
type PolicyBody struct {
	PolicyName  string             `json:"policyName"`
	Description string             `json:"description,omitempty"`
	Permissions []PolicyPermission `json:"permissions"`
	Tags        map[string]string  `json:"tags,omitempty"`
}

type PolicyPermission struct {
	Effect  string         `json:"effect"`
	Targets []PolicyTarget `json:"targets"`
	// 값은 배열이 문서 형식이지만 서버는 단일 문자열도 받는다(유효성 확인 실호출). 형식 판정은 서버에 맡긴다.
	Condition map[string]map[string]any `json:"condition,omitempty"`
}

type PolicyTarget struct {
	Product      string   `json:"product"`
	Actions      []string `json:"actions"`
	ResourceNrns []string `json:"resourceNrns"`
}

type policyUpdateBody struct {
	Description string             `json:"description,omitempty"`
	Permissions []PolicyPermission `json:"permissions"`
}

type policyValidateBody struct {
	PolicyName  string             `json:"policyName"`
	Description string             `json:"description,omitempty"`
	Permissions []PolicyPermission `json:"permissions"`
}

type subAccountCreateBody struct {
	LoginID              string `json:"loginId"`
	Name                 string `json:"name"`
	CanAPIGatewayAccess  bool   `json:"canAPIGatewayAccess"`
	CanConsoleAccess     bool   `json:"canConsoleAccess"`
	NeedPasswordGenerate bool   `json:"needPasswordGenerate"`
	NeedPasswordReset    bool   `json:"needPasswordReset"`
	Memo                 string `json:"memo,omitempty"`
}

type accessKeyStateBody struct {
	AccessKey string `json:"accessKey"`
	Active    bool   `json:"active"`
}

type accessKeyBody struct {
	AccessKey string `json:"accessKey"`
}

type policyListBody struct {
	PolicyIDList []string `json:"policyIdList"`
}

type subAccountListBody struct {
	SubAccountIDList []string `json:"subAccountIdList"`
}

type groupCreateBody struct {
	GroupName string `json:"groupName"`
}

type roleCreateBody struct {
	RoleName             string `json:"roleName"`
	RoleType             string `json:"roleType"`
	SessionExpirationSec int    `json:"sessionExpirationSec,omitempty"`
	DescCont             string `json:"descCont,omitempty"`
}
