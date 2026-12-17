# CLAUDE.md

NAVER Cloud Platform API 래퍼 · CLI · 사용법 레퍼런스. Go 1.25+, Cobra, 그 외 stdlib.

## 설계 원칙

- **서명은 체계마다 한 곳에만 존재한다.** apigw 의 signature v2 는 `internal/api/sign.go` 의
  `Sign()` 과 `client.go` 의 `Request()`, Object Storage 의 SigV4 는 `sigv4.go` 의 `signV4()` 와
  `objectstorage.go` 의 `do()` 가 유일한 구현이다. 서비스 모듈이 늘어도 이 파일들은 늘지 않는다.
  서비스에서 HMAC을 다시 구현하면 리뷰에서 반려한다.
- **`pathWithQuery` 는 쪼개지 않는다.** 서명 입력과 요청 URL이 같은 문자열 하나에서 나와야 한다
  (근거: `docs/auth.md` §함정 1, `internal/api/sign_test.go`).
- **의존성 최소.** Cobra 하나로 끝낸다. Viper·Resty·Zap·Wire·Validator 를 넣지 않는다.
  이 선은 명시적 논의 없이 넘지 않는다.
- **커맨드는 lazy 하게 자격증명을 요구한다.** 키 없이도 usage가 떠야 한다
  (`cmd/root.go` 의 `PersistentPreRunE` + `HasSubCommands()` 가드).
- **조회는 `map[string]any`, 변이 페이로드는 구조체.** 조회 응답을 구조체로 받으면 정의하지
  않은 필드가 조용히 사라지는데 `--json` 은 응답 원문을 흘리는 계약이다. 변이는 반대로
  구조체가 비밀 누출을 타입으로 막는다.

## 어떤 API 가 빠져 있나

`docs/api-coverage/` 가 구현 현황 대조표다. `go run ./tools/apicheck report` 로 네트워크 없이
서비스별 집계를 본다. 포맷과 절차는 `docs/api-coverage/README.md`.

새 API 를 붙였거나 범위 판단을 바꿨으면 `coverage.tsv` 의 해당 행도 함께 고친다. 공식 문서의 원문
제목·설명·자동 수집 산출물(`inventory.tsv` 등)은 커밋하지 않는다(약관 제26조⑫).

## 에이전트 스킬

`skills/ncp-cli/SKILL.md` 는 다른 프로젝트의 에이전트가 NCP 작업에서 `ncp` 를 먼저 쓰게 하는 전역
스킬이다. 전역 설치본은 복사본이라, 고쳤으면 레포 루트에서 `npx skills add . -g --all` 로 다시 설치한다.
커맨드 목록은 옮겨 적지 않는다 — `ncp` usage 가 원본이다. 스킬에는 언제 쓰는지와 함정만 둔다.

## 서비스 추가 절차

**`docs/adding-a-service.md` 를 열고 그대로 따른다.** 공식 문서 확보 방법(`.md` 엔드포인트,
`llms.txt` 인덱스), 문서→코드 매핑 표, NCP 공통 API 문법, 완료 체크리스트가 거기 있다.

## 하지 말 것

- 서비스 파일에 host 상수나 사이트 분기(`if site == gov`) 두기 — 사이트별 host·리전 표·Functions 규약·서비스
  유무는 `internal/api/site.go` 의 `sites` 한 곳이 소유한다. 새 서비스는 모든 사이트 profile 에 값을 넣는다
- Object Storage를 `internal/api/client.go` 로 호출하려는 시도 — apigw가 아니라 S3 호환이라
  서명 체계가 다르다. `objectstorage.go` 의 `do()` 를 쓴다
- SigV4 경로에 `encodeURIComponent()` 쓰기 — 비예약 문자 집합이 달라 `!*'()` 가 든 키만
  `SignatureDoesNotMatch` 가 된다. `sigv4.go` 의 `uriEncode()` 를 쓴다
- Object Storage 에 NCP 문서에 없는 S3 동작 끼우기 — virtual-host URL, `x-amz-checksum-*`, 길이 모르는
  chunked 본문, 응답 `Date` 로 시계 보정(NCP 가 1970년 Date 를 싣는다). 근거는 `docs/auth.md` §S3
- `url.Values.Encode()` / `url.URL.Query()` 를 서명 경로에 끼우기 — **키를 알파벳 정렬하고 값을
  재인코딩한다.** 전량 401이 되고 증상이 자격증명 오류와 구분되지 않는다
- `url.QueryEscape` / `url.PathEscape` 로 쿼리 값 인코딩 — 전자는 공백을 `+` 로, 후자는 `&` 를
  그대로 둔다. `internal/api/sign.go` 의 `encodeURIComponent()` 를 쓴다
- 응답 디코딩에서 `UseNumber()` 를 빼기 — `registerDate: 1753065580243` 이 float64 를 거쳐
  `1.753065580243e+12` 로 재직렬화된다
- 요청 바디·`--json` 출력에서 `SetEscapeHTML(false)` 를 빼기 — `&` 를 담은 시크릿 값이
  `\u0026` 로 저장되어 쓰는 쪽에서만 드러난다
- `url.Parse` 결과를 에러만 보고 믿기 — 스킴 없는 문자열을 relative URL 로 통과시킨다.
  `Scheme` 과 `Host` 를 직접 본다 (`internal/api/secret.go` 의 `SplitEndpoint()`)
- 공식 문서를 `.md` 없이 curl — SPA 셸만 온다. slug 추측도 금지 (`llms.txt` 로 확인)
- 응답 상태코드만 보고 성공 판정 — NCP는 200 본문에 `error` 를 실어 보낸다
  (`internal/api/errors.go` 의 `checkEnvelope()`)
- path 가 붙은 엔드포인트(`ocapi-*.ncloud.com/secretmanager` 등)를 `host` 로 통째로 넘기기 —
  서명 입력에서 prefix 가 빠져 401 이 된다 (`docs/auth.md` §함정 4)
- Secret Manager 값 변경에 `PUT /values` 사용 — **요청 바디에 없는 스테이지를 삭제한다.**
  `previous`(롤백 자산)와 `pending`(진행 중인 교체 상태)이 날아간다. `PUT /values/active` 를 쓴다
- 한 서비스의 봉투 언랩을 다른 서비스에 복사 — 계열마다 다르다. 표는 `docs/auth.md` §응답 봉투
- 4xx + 서비스 고유 실패 본문(Billing `responseError`, Cloud Insight `{ code, msg }`, Cloud Log Analytics `code != 0`, SENS 프로젝트의 문자열 `error`)을 `checkEnvelope()` 뒤에서 검사 — 그 함수가
  HTTP 실패를 먼저 확정해 `HTTP 400 — <원문>` 으로 뭉갠다. `gatewayError()` 와 `httpFailure()` 사이에 끼운다
- 페이지네이션 규약 복사 — Secret Manager 는 `pageNo` 1-base, Sub Account 는 `page` 0-base 다.
  종료 판정도 서비스마다 다르다 (`docs/auth.md` §페이지네이션)
- 커맨드에서 stdout 에 직접 쓰기 — 출력 분기는 `internal/output` 의 `Emit` 한 곳뿐이다.
  우회하면 `--json` stdout 에 사람용 텍스트가 섞여 파서가 깨진다. 예외는 `object get <b> <k> -`
  하나다 — 오브젝트 원문 스트림이라 `Emit` 에 담을 수 없고, `--json` 과 함께 쓰면 거부한다
- 응답 원문을 `--json` 페이로드로 그대로 흘리기 — 사람 출력이 감춘 비밀이 되살아난다.
  Global Edge 상세 조회는 `edgeAuth.tokenKey`(서명 URL 위조 키)를 평문으로 주고, Secret Manager
  변이 응답은 값을 되돌려준다. Cloud Functions 상세 조회는 기본 파라미터 값·`exec.code`·GitHub
  `accessToken` 을 준다. `internal/api/edge.go` 의 `WithoutTokenKey()`,
  `functions.go` 의 `WithoutFunctionSecrets()` 를 따른다
- 한글이 섞인 문자열에 `%-Ns` 패딩 — 바이트를 세므로 정렬이 어긋난다.
  패딩 대상 키는 전부 ASCII 로 유지한다
- `cobra.EnableCommandSorting` 을 되살리기 — 커맨드 **등록 순서**가 usage 트리와
  `usage: ncp vpc <a | b>` 에 그대로 노출된다
- `cobra.ExactArgs` 류로 인자 개수 검증 — 메시지가 `accepts 2 arg(s)` 로 바뀐다.
  `spec{min, max}` 가 `usage: ncp <line>` 을 낸다
- 통계·로그 API 의 빈 결과를 "없음" 으로 믿기 — Cloud Insight 는 틀린 metric·dimension·보관 기간
  밖 조회를, Cloud Log Analytics 는 초 단위 시각을, Global Edge 통계는 730일 초과 기간을 에러 없이
  빈 결과로 돌려준다. 검증은 왕복 전에 한다 (`api.ValidateQuery`, `api.PickInterval`, `api.EdgeStatsWindow`)
- `.env` 나 실제 키를 커밋 — `.gitignore` 로 막혀 있지만 `git add -f` 로 뚫지 말 것
- 공식 문서 원문이나 `inventory.tsv` 같은 수집 산출물을 `git add -f` 로 커밋 — 재배포 대상이 아니다
- 공식 문서의 설명 문장을 이 repo 문서에 전재 — 사실(host·URI·오타)을 서술하고 원문은 링크한다
- 문서에 사용자별 절대경로 기재 — repo-relative로 쓴다

## 검증

```sh
go test ./...            # 서명·토큰 골든 벡터, 요청 형태, 출력 분기 (네트워크 불필요)
go vet ./...
gofmt -l .               # 출력이 비어야 한다
go build -o ncp .
./ncp vpc list           # 자격증명·서명·도달성 실호출
./ncp --json vpc list    # 페이로드가 유효한 JSON 인지
```

## 참조

- [인증키 / 시그니처 생성](https://api.ncloud-docs.com/docs/common-ncpapi) — 원문은 `.md` 접미사
- 전체 문서 인덱스: `https://api.ncloud-docs.com/llms.txt` (grep 으로 좁혀 쓸 것)
- 사용 가이드(`guide.ncloud-docs.com`)는 공식 웹사이트에서 브라우저로 직접 확인한다
- 인증 규약과 함정: [`docs/auth.md`](docs/auth.md)
- 문서 확보·매핑 절차: [`docs/adding-a-service.md`](docs/adding-a-service.md)
