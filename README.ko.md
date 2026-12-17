# ncp-cli

[English](./README.md) | **한국어**

NAVER Cloud Platform API를 다루기 위한 **서명 계층 · CLI · 사용법 레퍼런스**. Go + Cobra.

> 네이버클라우드가 만들거나 보증한 도구가 아니다. NAVER Cloud Platform, NCP, ncloud 는
> 네이버클라우드 주식회사의 상표이며, 이 저장소는 그 API 를 호출하기 위해 이름을 서술적으로만
> 쓴다. AWS, Amazon S3, Akamai 를 포함한 그 밖의 제품명·상표는 각 소유자의 자산이다.
> 이 소프트웨어는 있는 그대로(as-is) 제공되며, 특히 리소스 변경·삭제 커맨드 실행에 따른 책임은
> 사용자에게 있다.

NCP는 서비스가 달라도 `*.apigw.ntruss.com` 계열이면 인증 규약이 동일하다. 그 한 벌을
`internal/api/sign.go` · `client.go`에 두고, 서비스 모듈은 host와 path만 다르게 준다.
Object Storage 는 S3 호환 API 라 AWS SigV4 를 `internal/api/sigv4.go` 에 따로 둔다 — AWS SDK 없이
stdlib 로, NCP 가 문서화한 오퍼레이션만 부른다.

## 설치

```sh
go install github.com/sangwoo-kr/ncp-cli@latest   # $GOBIN 에 설치 (바이너리명: ncp-cli)
# 또는 로컬 클론에서 `ncp` 이름으로 빌드:
go build -o ncp .
```

Go 1.25+. 외부 의존성은 Cobra 하나다.

## 에이전트 스킬

`skills/ncp-cli/` 는 에이전트(Claude Code·Codex 등)가 NCP 작업에서 aws CLI 대신 `ncp` 를 먼저 쓰게 하는
스킬이다. GitHub에서 바로 설치하거나 레포 루트에서 전역 설치한다. 설치본은 복사본이라 스킬을 고치면 다시 실행한다.

```sh
npx skills add sangwoo-kr/ncp-cli -g --all
# 또는 로컬 클론에서:
npx skills add . -g --all
```

## 셋업

```sh
cp .env.example .env       # NCLOUD_ACCESS_KEY / NCLOUD_SECRET_KEY 입력
./ncp                      # 서비스·커맨드 목록
./ncp vpc list             # 자격증명·서명·네트워크 도달성 확인
```

## 설정

조회 순서는 다음과 같고, 빈 문자열은 **미설정**으로 취급한다.

```text
셸 환경변수  →  $NCP_ENV_FILE  →  ./.env  →  ~/.config/ncp/env  →  기본값
```

파일은 **처음 찾은 하나만** 읽는다. `$NCP_ENV_FILE` 을 지정했는데 파일이 없으면 오설정으로 보고
에러를 내지만, 자동 탐색 위치는 없어도 조용히 넘어간다 — CI에서는 환경변수만으로 동작한다.
설치형으로 쓰려면 `.env.example` 을 `~/.config/ncp/env` 로 복사한다.

| 변수 | 필수 | 기본 | 쓰는 곳 |
|---|---|---|---|
| `NCLOUD_ACCESS_KEY` | O | – | 모든 요청 서명 |
| `NCLOUD_SECRET_KEY` | O | – | 모든 요청 서명 |
| `NCLOUD_SITE` | | `public` | 키를 발급한 사이트(`public`·`gov`). 모든 서비스의 host·리전 표 — [`docs/auth.md`](docs/auth.md) §사이트 |
| `NCP_REGION` | | `KR` | `vpc list` 기본 regionCode, `nks`·`logs` base path, `functions`·`object` host. 리전은 민간 `KR`·`SGN`·`JPN`·`USWN`·`DEN`, 공공 `KR`·`KRS` 이고 서비스마다 지원 범위가 다르다 |
| `NCP_SECRETMANAGER_ENDPOINT` | | `https://ocapi-kr.ncloud.com/secretmanager` (민간) | `secret` host + base path. 공공에는 Secret Manager 가 없어 값을 줘도 요청 전에 거부한다 |
| `GLOBAL_EDGE_SECRET_KEY` | `edge sign` 만 | – | 서명 URL 토큰 HMAC 키 |
| `NCP_ENV_FILE` | | – | 설정 파일 경로 명시 지정 |

자격증명은 **커맨드를 실제로 실행할 때만** 요구한다. 키 없이도 `ncp`, `ncp --help`,
`ncp <service>` 의 usage는 뜬다.

## 인증

`*.apigw.ntruss.com` 계열은 정적 키 두 개로 요청마다 서명한다. 로그인 API·refresh token·토큰
저장이 없다.

```text
HmacSHA256("{METHOD} {path+query}\n{timestamp}\n{accessKey}") → base64
헤더  x-ncp-apigw-timestamp / x-ncp-iam-access-key / x-ncp-apigw-signature-v2
```

Object Storage 는 같은 키로 AWS SigV4 서명을 한다(`Authorization: AWS4-HMAC-SHA256 …`). NCP 문서에
없는 S3 요청 형태(체크섬 헤더, chunked 본문 등)를 보내지 않는 이유는 [`docs/auth.md`](docs/auth.md) §S3.

규약과 함정은 [`docs/auth.md`](docs/auth.md) — 새 서비스를 붙이기 전에 읽을 것.

## 프로그램에서 쓰기

사람이 읽는 표 대신 언랩된 응답을 그대로 받으려면 `--json` 을 준다. 결과는 stdout, 경고와 에러는
stderr, 실패는 exit 1이므로 파이프와 exit code만으로 성공을 판정할 수 있다.

```sh
./ncp --json vpc list | jq '.[].subnetList[].subnetNo'
printf '%s' '{"PASSWORD":"..."}' | ./ncp secret set mysecret -   # 값이 argv에 남지 않는다
```

값 인자에 `-` 를 주면 stdin에서 읽고 끝 개행 하나를 벗긴다. 시크릿을 argv로 넘기면 셸 히스토리와
같은 호스트의 `ps` 출력에 남으므로 이 경로를 쓴다.

`--json` 페이로드는 조회 계열은 언랩된 응답 그대로, 변이 계열은 식별 필드만 담은 객체다. 사람용
출력이 감추는 값(엣지의 `tokenKey`, 시크릿의 암호화된 값, 서브 계정의 자동 생성 비밀번호,
로그 수집 에이전트의 `configKey`, 시크릿 교체 작업의 `jobToken`, Cloud Functions 의 기본 파라미터 값·
액션 코드·GitHub 액세스 토큰)은 `--json` 에도 실리지 않는다.

## 커맨드 예시

```sh
./ncp vpc list                                  # VPC + subnet
./ncp vpc routes                                # 라우트 테이블별 subnet·라우트
./ncp vpc route-get main-private-table          # 라우트 테이블 하나 (이름 또는 routeTableNo)
./ncp vpc nacl-get 12345                        # NACL 규칙·적용 subnet (subnet-get·nat-get 등도 같은 꼴)
./ncp acg get web-acg                           # ACG inbound/outbound 규칙
./ncp server list                               # 서버(NKS 워커 포함)·IP·반납 보호
./ncp server get app-w                          # 서버 상세와 NIC (이름 또는 serverInstanceNo)
./ncp server stop app-w app-x                   # 여러 대를 한 요청으로 — 상태 전이는 비동기
./ncp server protect app-w off                  # 반납 보호 해제 (on|off 외의 값은 거부)
./ncp pg get prod-pg                            # PostgreSQL 서버별 역할·존·스토리지·백업 설정
./ncp pg logs prod-pg                           # DB 서버 로그 파일 (서버를 생략하면 Primary)
printf '%s' "$PW" | ./ncp pg user-add prod-pg app_rw cidr=10.0.0.0/16 password=-   # 비밀번호는 stdin 으로만
./ncp pg user-set prod-pg app_rw replication=off  # 준 항목만 바꾼다
./ncp secret list                               # 시크릿 목록 (값 미노출)
./ncp secret value db-cred password             # ACTIVE 값에서 키 하나만
./ncp secret logs db-cred 30d                   # 이용 로그 (기간은 ISO 8601 또는 24h·7d)
./ncp secret rotation-on db-cred 30 rotator     # 자동 교체 — 연결된 트리거가 없으면 트리거 필수 (ncp secret triggers)
./ncp edge purge cdn '/static/*.png'            # 유형을 대상 형식에서 판별
./ncp edge sign cdn '/img/*' 600                # 서명 URL 토큰
./ncp edge stats cdn 7d                         # 요청·트래픽·오프로드 (기간은 ISO 8601 또는 24h·7d)
./ncp edge cert 69                              # 인증서 SAN·일련 번호·연결된 엣지 (slotId 는 ncp edge certs)
./ncp subaccount policies NCP_VPC               # 관리형 정책이 수백 개라 이름 검색
./ncp subaccount policy-validate policy.json    # 생성 전 확인 — 유효하지 않으면 exit 1
./ncp subaccount policy-create policy.json      # 본문은 createpolicy 요청 바디 JSON ('-' 는 stdin)
./ncp subaccount group-get devs                 # 그룹의 소속 서브 계정·정책 (이름 또는 groupId)
./ncp subaccount group-member-add devs bot-a    # 그룹 기준으로 서브 계정 여러 개를 한 요청에
./ncp subaccount last-access deploy-bot         # 마지막 로그인·Access Key 사용 시각과 미사용 일수
./ncp nks kubeconfig prod > kubeconfig.yaml     # 원문은 stdout, 경고는 stderr
./ncp nks images KVM                            # value 를 '|' 뒤까지 그대로 nks specs 에 넘긴다
./ncp nks scale prod pool-1 2..5                # 노드풀 오토스케일 범위 (숫자 하나면 오토스케일을 끄고 고정)
./ncp billing products 202608 202609            # 서비스별 청구 비용 (최대 3개월)
./ncp insight query 'server(vpc)' avg_cpu_used_rto instanceNo=12345678 from=6h
./ncp insight rules                             # Event Rule — system 상품 전체 (상품을 주면 그 상품만, 상세는 insight rule)
./ncp insight event 9f3c2a7e 1234567890         # 이벤트 상세 (eventId ruleId) — 두 id 는 insight events 출력에 있다
./ncp insight maintenance                       # 지금부터 30일 안에 끝나는 유지 보수 일정
./ncp logs search q=error type=cdb_postgresql limit=50
./ncp logs servers nks                          # 로그 수집 대상과 수집 설정 상태 (server|baremetal|nks)
./ncp logs capacity                             # 요금제·보관 기간·저장 용량 사용량
./ncp functions actions                         # 모든 패키지의 액션 (기본 파라미터는 키 이름만)
./ncp functions activations my-pkg/handler      # 최근 실행 이력 50건 (패키지 없는 액션은 이름만)
echo '{"name":"x"}' | ./ncp functions invoke handler -   # 25초 안에 안 끝나면 activationId 만 온다
./ncp object ls my-bucket logs/2026/            # prefix 아래 한 단계 — 잘리면 끝 줄에 다음 페이지 명령
./ncp object get my-bucket logs/a.txt .         # 디렉터리를 주면 키의 파일 이름으로 받는다 ('-' 는 stdout)
tar czf - dist | ./ncp object put my-bucket dist.tgz -   # stdin 업로드 (같은 키는 덮어쓴다)
./ncp tracer list from=7d                       # 작업 내역 최신순 100건 — 더 있으면 끝 줄에 다음 페이지 명령 (보관 90일)
./ncp sens projects                             # SENS 프로젝트와 메일 serviceId
./ncp sens mail-send main request.json body=mail.html   # 메일 발송 요청 — 되돌릴 수 없다. 접수된 requestId 만 나온다
./ncp sens mail-request-get main <requestId>    # 발송 상태와 상태별 건수
./ncp sens mail-get main <requestId> <mailId>   # 수신자별 결과 코드
```

`sens mail-send` 는 [발송 요청 바디](https://api.ncloud-docs.com/docs/sens-mail-request-create) JSON 을 파일이나
stdin(`-`)으로 받는다. 모르는 필드는 거부하고, 메일 본문은 `body=<file|->` 로 따로 줄 수 있다.

```json
{
  "senderAddress": "no-reply@example.com",
  "title": "${name} 님께",
  "recipients": [{ "address": "user@example.com", "parameters": { "name": "사용자" } }]
}
```

- `${이름}` 은 `parameters` 값으로 치환되고, 값이 없으면 요청이 거절된다. `#{RECIPIENT_NAME}` 같은 태그는 NCP 가
  채운다. `ncp` 는 둘 다 그대로 보낸다. 최종 내용에 태그가 남으면 `CONTENT_HAS_TAG_FORM` 으로 발송이 실패한다.
- `202` 는 접수일 뿐이다. 결과는 `mail-request-get` 으로 확인한다.
- 발신 도메인 등록과 SPF·DKIM 인증은 콘솔에서만 한다.

전체 목록은 `./ncp`.

## 구조

| 경로 | 역할 |
|---|---|
| `main.go` | 신호 처리, `ncp: <msg>` / exit 1 |
| `cmd/root.go` | Cobra wiring, usage 트리, 라우팅·flag 에러 |
| `cmd/<service>.go` | 커맨드 정의, 인자 검증, 사람용 렌더링 |
| `internal/api/client.go` | HTTP 요청. **서비스가 늘어도 여기는 안 늘어난다** |
| `internal/api/sign.go` | signature v2 서명 + `encodeURIComponent` |
| `internal/api/sigv4.go` | Object Storage 용 AWS SigV4 서명 + `uriEncode` |
| `internal/api/objectstorage.go` | Object Storage 요청·XML 변환·에러 번역 (`client.go` 를 거치지 않는다) |
| `internal/api/errors.go` | apigw 공통 error 봉투와 HTTP 실패 문장 |
| `internal/api/resolve.go` | 이름→ID 해석의 0개·다중 판정 |
| `internal/api/<service>.go` | 서비스별 host·path·봉투 언랩 |
| `internal/config` | 설정 조회 순서와 `.env` 파싱 |
| `internal/output` | 사람용 출력과 `--json` 의 유일한 분기점 |
| `docs/auth.md` | 인증 규약과 함정 |
| `docs/adding-a-service.md` | 공식 문서 → 서비스 모듈 변환 레시피 |
| `docs/api-coverage/` | 공식 API 문서 대조표와 갱신 워크플로우 |
| `tools/apicheck/` | 오프라인 커버리지 집계 도구 (CLI 바이너리와 별개) |
| `skills/ncp-cli/` | 에이전트용 전역 스킬 — NCP 작업에서 `ncp` 를 먼저 쓰게 한다 |

## 어떤 API 가 빠져 있나

추적 대상 서비스의 엔드포인트별 구현 현황을 `docs/api-coverage/` 에 대조표로 들고 있다.

```sh
go run ./tools/apicheck report   # 네트워크 없이 서비스별 집계
```

분류 기준과 갱신 절차는 **[`docs/api-coverage/README.md`](docs/api-coverage/README.md)**.

## 서비스 추가

전체 절차는 **[`docs/adding-a-service.md`](docs/adding-a-service.md)** — 공식 문서를 `.md`
엔드포인트로 확보하는 법부터 실호출 검증까지. 코드 쪽만 보면 두 파일이다.

```text
internal/api/<name>.go   host + 봉투 언랩 + 메서드
cmd/<name>.go            커맨드 정의 + 사람용 렌더링,  cmd/root.go 의 AddCommand 에 등록
```

서명과 타임아웃은 `api.Client` 가 갖고 있고, 응답 봉투의 에러 검사는 서비스 모듈의 몫이다 —
봉투가 서비스 계열마다 다르다. 서비스 모듈에서 HMAC을 다시 짜지 말 것.

stdout은 `output.Emit(w, jsonMode, data, render)` 한 번으로 낸다. 사람용 출력과 `--json` 이 갈리는
자리가 여기뿐이라야 한쪽만 고쳐지는 드리프트가 생기지 않는다.

## 개발

```sh
go build ./...
go vet ./...
go test ./...
gofmt -l .        # 출력이 비어야 한다
```

테스트는 네트워크에 의존하지 않는다. `internal/api` 는 `httptest.Server` 가 요청을 기록하며
서명을 재계산해 요청 URL과 대조하고, `cmd` 는 root 커맨드를 버퍼에 붙여 실행한다.

```sh
./ncp --help            # usage 트리
./ncp vpc list          # 자격증명·서명·도달성 실호출
./ncp --json vpc list   # 페이로드가 유효한 JSON 인지
```

## 라이선스

[MIT](./LICENSE) — 서드파티 의존성 라이선스 고지는 [`THIRD_PARTY_LICENSES`](./THIRD_PARTY_LICENSES)를 본다.
