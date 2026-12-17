# NCP API 인증

NCP API는 인증 체계가 **두 갈래**다. 어느 쪽인지부터 판별해야 한다.

| 체계 | 대상 | 서명 | 이 repo에서 |
|---|---|---|---|
| **signature v2** | `*.apigw.ntruss.com`(공공 `*.apigw.gov-ntruss.com`) 계열 전부 | HmacSHA256 + 커스텀 헤더 3종 | `internal/api/sign.go` · `client.go` 가 담당 |
| **AWS SigV4** | Object Storage (S3 호환) | HmacSHA256 키 체인 + `Authorization` 헤더 | `internal/api/sigv4.go` · `objectstorage.go` 가 담당 — 아래 §S3 |

## signature v2

### 요청 헤더

| 헤더 | 필수 | 설명 |
|---|---|---|
| `x-ncp-apigw-timestamp` | O | Unix epoch 기준 **밀리초**. API Gateway 서버와 5분 이상 벌어지면 무효 |
| `x-ncp-iam-access-key` | O | 발급받은 Access Key (서브 계정 키 권장) |
| `x-ncp-apigw-signature-v2` | O | 아래 서명 문자열의 HmacSHA256 → Base64 |
| `Content-type` | 상황 | JSON 요청 시 `application/json` |

`http.Header.Set` 은 헤더 이름을 canonical form 으로 바꾼다. `client.go` 는 맵에 직접 넣어
소문자 이름을 그대로 보낸다 — 게이트웨이가 대소문자를 어떻게 다루는지 추측하지 않기 위해서다.

### 서명 문자열

```text
{METHOD} {path+query}\n{timestamp}\n{accessKey}
```

Secret Key를 HMAC 키로 SHA-256 해시 후 Base64 인코딩한다.

### 함정 1–3

1. **`path+query`는 실제 요청 URL과 바이트 단위로 일치해야 한다 — 쿼리 파라미터 순서 포함.**
   `?regionCode=KR&responseFormatType=json` 과 `?responseFormatType=json&regionCode=KR` 은
   같은 요청이지만 서명이 완전히 다르고, 서버는 후자를 401로 거부한다.
   `internal/api/sign_test.go` 가 이 성질을 골든 벡터로 고정해 둔다.
   → `Client.Request()` 가 `pathWithQuery` 를 **하나만** 받는 이유. URL 조립과 서명 입력을
   따로 만드는 코드를 작성할 수 없게 막는 설계다.

   **Go 에서는 더 위험하다.** `url.URL.Query()` / `url.Values.Encode()` 는 키를 알파벳
   정렬하고 값을 재인코딩한다. 서명 경로에 한 번 끼우면 전량 401이 되고, 증상이 자격증명
   오류와 구분되지 않는다. path+query 는 문자열로만 다룬다.
2. **timestamp는 초가 아니라 밀리초다.** 초를 넣으면 5분 skew 검사에 걸려 인증 실패한다.
3. **host는 서비스마다 다르지만 서명 규약은 같다.** 새 서비스를 붙일 때 서명 코드를 다시 짜지 말 것.

### 함정 4 — 엔드포인트에 path 가 붙는 경우

`ocapi-*.ncloud.com/secretmanager` 처럼 문서가 주는 "API URL" 에 path 가 포함된 서비스가 있다.
이 문자열을 `Client.Request()` 의 `host` 로 그대로 넘기면 요청 URL 에는 `/secretmanager` 가
들어가지만 **서명 입력에는 빠진다.** §함정 1 과 같은 갈라짐이고, 증상도 같은 401 이다.

`host` 는 origin 만 받고, path prefix 는 `pathWithQuery` **앞에** 붙여야 한다. 그래야 서명 입력과
요청 URL 이 계속 같은 문자열 하나에서 나온다. 구현은 `internal/api/secret.go` 의
`SplitEndpoint()` 이고, `sign_test.go` 가 prefix 포함 서명을 골든 벡터로 고정한다.

`ocapi` 게이트웨이가 prefix 를 **포함해** 서명을 검증한다는 것은 실호출로 확인한 사실이다
(`/secretmanager/api/v1/secrets?pageNo=1` 로 서명 → 200).

**Go 고유 함정**: `url.Parse("ocapi-kr.ncloud.com/secretmanager")` 는 **에러를 내지 않는다.**
스킴 없는 문자열을 relative URL 로 읽어 `Scheme` 이 빈 문자열이 된다. `Scheme` 과 `Host` 를
직접 검사해야 이 오설정이 조용히 통과하지 않는다.

### 함정 5 — 쿼리 값 인코딩

`url.QueryEscape` 는 공백을 `+` 로 바꾸고 `!~*'()` 를 퍼센트 인코딩한다. `url.PathEscape` 는
`&` 와 `=` 를 그대로 둔다. 어느 쪽도 JS `encodeURIComponent` 와 같지 않다. 서명 입력이 곧
URL 이라 근사치를 쓰면 조용한 401 이 되므로, `internal/api/sign.go` 가 직접 구현한다.

### 서비스별 host

민간(public) 사이트의 host 다. 공공은 §사이트, 코드의 원본은 `internal/api/site.go` 다.

| 서비스 | host | 비고 |
|---|---|---|
| 공통 API (VPC, Server, ACG 등) | `https://ncloud.apigw.ntruss.com` | 서비스 전용 host 없음 |
| Cloud DB for PostgreSQL | `https://ncloud.apigw.ntruss.com` | 공통 API host 에 `/vpostgresql/v2/` prefix. 목록 API 원소는 엔진 버전·도메인·백업 설정이 빠진 요약이라 상세 조회를 따로 부른다. 사용자 추가·변경은 비밀번호를 쿼리스트링으로 보낸다 — 전송 에러(`*url.Error`)가 URL 을 실으므로 에러에서 지운다 |
| Cloud Functions | `https://cloudfunctions.apigw.ntruss.com` | 싱가포르 `sg-`, 일본 `jp-` prefix. 같은 host 에 v2.0(`/api/v2`)과 v2.1(`/ncf/api/v2`)이 있고 v2.1 만 쓴다. 실행 API 는 액션이 끝날 때까지 응답을 붙잡으므로(기본 60초) `timeout=25000` 으로 Client 타임아웃보다 먼저 놓게 한다 |
| SENS | `https://sens.apigw.ntruss.com` | 프로젝트(`/common/v2`)와 메일(`/mail/v2`)만 구현한다. 실패 본문이 둘로 갈린다 — §응답 봉투. 메일 경로의 `serviceId`(`ncp:mail:<리전>:<번호>:<프로젝트 이름>`)는 `:` 를 인코딩하지 않은 채 서명하고 보낸다(실호출로 서명 통과 확인). 프로젝트 조회 응답의 `useMail`·`mailService` 는 문서에 없다. 프로젝트 수정(PUT)은 빠진 `useSms`·`useKkoBizMsg` 를 `false` 로 되돌린다. 없는 프로젝트·권한 없는 `serviceId` 는 404 가 아니라 403 이다. 발송의 202 는 접수일 뿐이고, 요청 조회는 종료 상태 전까지 폴링 간격을 `retry-after` 헤더로 준다(이 CLI 는 읽지 않는다) |
| Geolocation | `https://geolocation.apigw.ntruss.com` | |
| Cloud Outbound Mailer | `https://mail.apigw.ntruss.com` | 2026-09-17 SENS 로 통합됐다. 이관된 프로젝트만 12개월 동안 쓸 수 있어 구현하지 않는다 |
| Global Edge (CDN) | `https://edge.apigw.ntruss.com` | 응답 봉투가 `{ code, message, result }` — 성공은 `code: '0000'` |
| Sub Account | `https://subaccount.apigw.ntruss.com` | 응답이 래퍼 없는 REST — 실패는 `{ errorCode, message }`, 변이는 `{ success, ... }`. External Access 는 별도 host (`externalaccess.apigw.ntruss.com`) |
| NKS (Kubernetes Service) | `https://nks.apigw.ntruss.com` | 리전이 host 가 아니라 **URI path 에 박힌다** — KR `/vnks/v2`, 싱가포르 `/vnks/sgn-v2`, 일본 `/vnks/jpn-v2`. 응답은 래퍼 없는 REST |
| Billing (Cost and Usage) | `https://billingapi.apigw.ntruss.com` | base path `/billing/v1` 은 pathWithQuery 에 붙인다. 청구 월·사용일은 KST 기준 |
| Cloud Insight | `https://cw.apigw.ntruss.com` | base path `/cw_fea/real/cw/api`. 틀린 metric·dimension·보관 기간 밖 조회가 에러가 아니라 200 + `[]` 다. Event Rule·감시 대상 그룹 목록은 없는 `prodKey` 도, 이벤트 상세는 없는 id 도 200 + 빈 목록이다. 유지 보수 일정은 시각이 **ms** 이고(초는 에러 없이 0건) 구간 31일 이상은 400 이다 |
| Cloud Log Analytics | `https://cloudloganalytics.apigw.ntruss.com` | 리전이 URI 에 박힌다 — `/api/{kr,sgn,jpn,uswn,den}-v1`. 시각은 **ms** 다 — 초로 보내면 에러 없이 0건이다. 서비스를 쓰지 않는 리전은 봉투 없이 201 + 빈 본문이다. 수집 대상 서버 목록의 `collectingInfo.configKey` 는 에이전트 Install Key 라 `--json` 에서 뺀다 |
| Secret Manager (KR · KMS 격리 키) | `https://ocapi-kr.ncloud.com/secretmanager` | 기본값. **host 에 path 가 붙는다** — §함정 4 |
| Secret Manager (KR · KMS 전역 키) | `https://secretmanager.apigw.ntruss.com` | 레거시. 신규 시크릿은 전역 키를 선택할 수 없다 |
| Secret Manager (JPN) | `https://ocapi-jp.ncloud.com/secretmanager` | 격리 키만 지원 |
| Cloud Activity Tracer | `https://cloudactivitytracer.apigw.ntruss.com` | API 는 `POST /api/v1/activities` 하나. 시각은 **ms**. 보관 90일 — 구간 전체가 그 밖이면 에러 없이 200 + 빈 목록이라 왕복 전에 거부한다. 남의 계정·잘못된 형식의 `nrn` 은 403 `Unauthorized {0}.`, 이 계정에 없는 리소스의 `nrn` 은 빈 목록이다 |

리전 prefix 유무는 서비스마다 다르므로 각 서비스 공식 문서로 확인한다.

Secret Manager 는 **엔드포인트가 틀려도 401 이 아니라 200 + 빈 목록**을 준다. 격리 키 시크릿을
전역 키 엔드포인트로 조회하면 `totalCount: 0` 이 온다. 목록이 비면 자격증명을 의심하기 전에
`NCP_SECRETMANAGER_ENDPOINT` 를 확인한다.

## 응답 봉투 — 서비스 계열마다 다르다

`internal/api/errors.go` 의 `checkEnvelope()` 가 apigw **공통** 실패만 판정한다. 서비스별 봉투는
각 서비스 파일이 이어서 본다. 이 경계를 지키지 않으면 같은 문장이 서비스마다 복사되고 드리프트한다.

| 서비스 | 성공 봉투 | 추가 실패 검사 |
|---|---|---|
| VPC · Server (ACG · NIC 포함) · Cloud DB for PostgreSQL | `{action}Response.{resource}List` | 400 + `{ responseError: { returnCode, returnMessage } }` (**HTTP 검사보다 먼저**) |
| Secret Manager | `{ code, data }` → `data ?? {}` | 없음 |
| Global Edge | `{ code, message, result }` | `code != "0000"` (없는 인증서 슬롯은 403 으로 온다 — **HTTP 검사보다 먼저**) |
| Sub Account | 래퍼 없음. 목록 `{ page, items, isLast }`, 키 조회는 배열. 정책·그룹 연결 변이는 대상별 `[{ success, id, name }]` 배열. 정책 삭제는 빈 본문 200 | `errorCode` 존재(**HTTP 검사보다 먼저**), `success == false`(배열이면 원소마다) — 정책 유효성 확인만 예외로, `success: false` 가 확인 결과다 |
| NKS | 리소스 키 하나짜리 객체. addon 상세·IP ACL·OIDC 는 래퍼 없는 객체, 버전·서버 이미지·서버 스펙 조회는 맨몸 배열. 없는 access entry 는 404 가 아니라 200 + `{"accessEntry":{}}` | 없음 |
| Billing | `{action}Response.{resource}List` (VPC 와 같다) | 400 + `{ responseError: { returnCode, returnMessage } }` (**HTTP 검사보다 먼저**) |
| Cloud Insight | 래퍼 없음. 배열 또는 객체 | 4xx + `{ code, msg }` (**HTTP 검사보다 먼저**) |
| Cloud Log Analytics | `{ code, message, result }` — 성공은 `code: 0` | `code != 0` (400 으로도 온다 — **HTTP 검사보다 먼저**) |
| Cloud Functions | `{ content }` — 목록은 배열이거나 `content.{actions,triggers,activations}` | 없음 — 4xx + 공통 `error` 봉투라 `checkEnvelope()` 로 충분하다 |
| Cloud Activity Tracer | 래퍼 없음. `{ page, size, itemCount, hasMore, items }` + 문서에 없는 `totalElements`·`totalPages` | 없음 — 4xx + 공통 `error` 봉투(`errorCode` 가 숫자)라 `checkEnvelope()` 로 충분하다 |
| SENS | 래퍼 없음. 프로젝트 목록은 맨몸 배열, 삭제는 204 빈 본문. 메일 목록은 `{ requests \| mails, totalElements, totalPages, pageNo, pageSize }` | 프로젝트는 4xx + `{ status, error: "<이름>", message }` 로 `error` 가 **문자열**이라 `gatewayError()` 에 안 잡힌다(**HTTP 검사보다 먼저**). 메일은 공통 `error` 봉투지만 상세가 `details` 가 아니라 `detail`·`fieldErrors` 다 |
| Object Storage | XML. 루트 원소를 벗겨 객체로 바꾼다 — 값은 전부 문자열(`Size` 도), 속성은 `@이름`(ACL 의 `@type`), 목록 원소(`Contents`·`CommonPrefixes`·`Bucket`·`Grant`·`Upload` 등)는 하나여도 배열이고 비어도 `[]` 다 | 2xx 가 아니면 `<Error><Code>` (§S3) |

**검사 순서가 계약이다.** NCP 는 200 본문에도 `error` 를 실어 보내고, 4xx 일 때도 본문 `error` 가
원문 text 보다 구체적이다. HTTP 상태를 먼저 보면 4xx + error 케이스가 `HTTP 401 — <원문>` 으로
뭉개진다.

## 페이지네이션 — 서비스마다 반대다

| 서비스 | 첫 페이지 | 종료 판정 |
|---|---|---|
| Secret Manager | `pageNo=1` | `pageNo >= totalPageNo` |
| Secret Manager 로그 | `pageNo=1` (`pageSize=100`). 문서상 필드가 목록과 다르다 — `result` / `totalPage` (실물 미확인) | 짧은 페이지 또는 `pageNo >= totalPage` |
| Global Edge 인증서 · 인증서의 연결 엣지 | `pageNo=1` (`offset=50`). `pageNo=0` 도 첫 페이지고, 50 을 넘는 `offset` 은 에러 없이 50 으로 깎인다 | 빈 페이지 또는 누적 `>= pageable.totalCount` |
| Sub Account | `page=0` (`size=100`) | `isLast != false` |
| Billing | `pageNo=1` (`pageSize=1000`, 0 은 906) | 빈 페이지 또는 누적 `>= totalRows` |
| Cloud Insight 이벤트 | 바디 `pageNum=1` (`pageSize=100`) | 빈 페이지 또는 누적 `>= totalRecords` |
| Cloud Log Analytics 검색 | 바디 `pageNo=1` (`pageSize` 1~100, 총 1만 건 상한) | `isPaged == false` 또는 빈 페이지 |
| Cloud Log Analytics 수집 대상·내보내기 목록 | `pageNo=1` (`pageSize=100`) | 빈 페이지 또는 누적 `>= totalCount`. 여기서 `isPaged` 는 다음 페이지 유무가 아니다 — 한 페이지짜리·0건 목록도 `true` 다. 빈 목록은 `null` 이다 |
| Cloud Insight Event Rule 목록 | 바디 `pageNum=1` (`pageSize=100`) | 빈 페이지 또는 `pageNum >= totalPages` |
| Cloud Insight 유지 보수 일정 | `pageNum=1` (`pageSize=100`) | 빈 페이지 또는 `pageNum >= pageNumTotal` |
| NKS addon 목록 | `page=1` (`size=50`). `page=0` 은 에러 없이 1 로 바뀐다 | 빈 페이지 또는 누적 `>= totalCount` |
| Server 목록 (서버 · ACG · NIC · 로그인 키) | `pageNo=1` (`pageSize=1000`) | 짧은 페이지. `pageNo=0` 은 문서와 달리 ACG·NIC 은 빈 페이지, 서버·로그인 키는 1 과 같다. 서버 목록의 `totalRows` 는 페이지 건수다 |
| Cloud Functions 실행 이력 | `pageNo=1` (`pageSize=50`). 최신순이고 cron 하나로도 한 달에 수만 건이라 첫 페이지만 받는다 | - (첫 페이지와 `totalCount` 만 본다) |
| Cloud Activity Tracer | 바디 `page=0` (`size` ≤100). 최신순이고 한 달에 수천 건이라 페이지를 모으지 않는다 — 다음 페이지 명령을 절대 시각 구간으로 찍는다 | `hasMore == false` |
| SENS 프로젝트 | `pageIndex=0` (`pageSize=100`). 응답에 전체 건수가 없다 | 짧은 페이지 |
| SENS 발송 요청·메일 | `pageNo=0` (`pageSize` 1~1000, 기본 10). 최신순이고 페이지를 모으지 않는다 — 다음 페이지 명령을 절대 시각 구간으로 찍는다 | `pageNo + 1 >= totalPages` |
| Object Storage 오브젝트 목록 | `marker` 없이 시작 (`max-keys=1000`). 페이지를 자동으로 모으지 않는다 — 다음 페이지는 `NextMarker` 를 인자로 다시 부른다 | `IsTruncated == "false"`. `NextMarker` 가 없으면 마지막 키·prefix 가 다음 시작점이다 |
| PostgreSQL 서버 로그 | 페이징하지 않는다 — `pageNo` 없이 부르면 전량이 온다. 주면 **0-base** (`pageNo=1` 은 둘째 페이지) | - |

한쪽을 다른 쪽에 복사하면 첫 페이지를 두 번 읽거나 한 페이지를 빠뜨린다.

## S3 (Object Storage)

Object Storage는 apigw를 거치지 않는다. S3 호환 엔드포인트에 AWS SigV4로 접근하므로
`internal/api/client.go` 를 쓰지 않는다. 서명은 `internal/api/sigv4.go` 한 파일이 stdlib 로
구현하고, AWS 가 공개한 예시 네 개를 골든 벡터로 고정한다(`sigv4_test.go`). 자격증명은 같은
NCP Access Key / Secret Key 다.

민간 사이트의 표다. 공공은 §사이트.

| 리전 (`NCP_REGION`) | 엔드포인트 | 서명 scope 리전 |
|---|---|---|
| `KR` | `https://kr.object.ncloudstorage.com` | `kr-standard` |
| `USWN` | `https://us.object.ncloudstorage.com` | `us-standard` |
| `SGN` | `https://sg.object.ncloudstorage.com` | `sg-standard` |
| `JPN` | `https://jp.object.ncpstorage.com` — 일본만 도메인이 다르다 | `jp-standard` |
| `DEN` | `https://de.object.ncloudstorage.com` | `de-standard` |

KR 에서 정상인 같은 키가 SGN·JPN 엔드포인트에서는 `InvalidAccessKeyId` 를 받았다(실측). "인증이
잘못됐다" 로 읽히지만 키를 의심하기 전에 `NCP_REGION` 부터 본다.

### S3 호환은 부분 호환이다

범용 S3 도구(aws CLI·SDK)는 NCP 문서에 없는 요청 형태를 기본으로 보낸다. 이 CLI 는 문서에 적힌
형태만 쓴다.

- **문서에 있는 오퍼레이션만 부른다.** 목록은 ListObjects **V1**(`marker`)이다. 개요 문서는 V2 를
  지원하지 않는다고 적었지만 KR 에서 `list-type=2` 도 200 이다(실측) — 문서가 틀렸다. 기능이 같아
  두 문서가 모두 적은 V1 을 쓴다.
- **path-style URL 만 쓴다.** `https://kr.object.ncloudstorage.com/{bucket}/{key}`
- **체크섬 헤더(`x-amz-checksum-*`)와 `aws-chunked` 인코딩을 보내지 않는다.** 본문은
  `x-amz-content-sha256: UNSIGNED-PAYLOAD` 에 `Content-Length` 를 붙여 보낸다(NCP 문서 예시와 같다).
  길이를 모르는 본문은 net/http 가 chunked 로 보내므로, 업로드는 크기를 먼저 안다 — stdin 은 메모리에 읽는다.
- **응답 `Date` 로 시계 오차를 보정하지 않는다.** NCP 가 일부 응답(UploadPart 등)에
  `Date: Thu, 01 Jan 1970 00:00:00 GMT` 를 실어 보낸다. 그 값으로 skew 를 보정하는 SDK 는 이후 모든
  요청이 `RequestTimeTooSkewed(403)` 로 죽는다.

### 함정 — 인코딩과 정렬

- `UriEncode` 의 비예약 문자는 `A-Za-z0-9-._~` 뿐이다. `encodeURIComponent`(signature v2)는
  `!*'()` 를 그대로 두므로 재사용하면 그 문자가 든 키만 `SignatureDoesNotMatch` 가 된다.
  `/` 는 오브젝트 키 안에서만 그대로 두고 쿼리 값에서는 `%2F` 다.
- 쿼리는 **인코딩된 키** 순으로 정렬하고 같은 문자열을 URL 에 쓴다. `k=v` 문자열째로 정렬하면
  `=` 가 `-` 보다 뒤라 `a-b` 가 `a` 앞에 온다. 하위 리소스는 값이 빈 문자열이라 `?acl=` 다.
- 서명 입력과 요청 URL 이 같은 문자열 하나에서 나온다는 원칙은 signature v2 와 같다. 테스트
  하네스가 서버 쪽에서 **전송된** path·query 로 서명을 다시 계산해 대조한다.

### 에러

실패 본문은 `<Error><Code>…</Code><Message>…</Message></Error>` 다. 코드별로 이 CLI 의 확인 지점을
덧붙인다 — `SignatureDoesNotMatch` 는 키 짝, `InvalidAccessKeyId` 는 Access Key 와 `NCP_REGION`(위),
`AccessDenied` 는 서브 계정 정책·ACL, `NoSuchBucket` 은 버킷 이름과 `NCP_REGION`. HEAD 는 본문이 없어 404·403 을 상태 코드로만
말한다. 없는 키의 DELETE 도 204 라, 삭제는 HEAD 로 존재를 먼저 확인한다.

## 사이트 — 민간(public)·공공(gov)

키는 발급한 사이트의 게이트웨이에서만 통한다. 공공 키를 민간 host 로 보내면 `401 This account is
not allowed` 다. 그래서 사이트는 키와 같은 env 파일의 `NCLOUD_SITE`(`public` 기본, `gov`)로 고르고,
`cmd/app.go` 가 키보다 먼저 해석한다. 모르는 값(`fin` 포함)은 요청 전에 에러다.

서명 규약·헤더는 두 사이트가 같다([공공 인증 문서](https://api-gov.ncloud-docs.com/docs/common-ncpapi-ncpapi)).
다른 것은 host·리전·일부 프로토콜이고, 전부 `internal/api/site.go` 의 `sites` 한 곳에 있다. 서비스
파일은 `c.site` 를 읽기만 한다.

| 축 | 민간 | 공공 |
|---|---|---|
| apigw host | `<sub>.apigw.ntruss.com` | `<sub>.apigw.gov-ntruss.com` — ncloud·billingapi·cw·cloudloganalytics·cloudfunctions·subaccount·nks·edge·cloudactivitytracer·sens 전부 |
| 리전 | `KR` `SGN` `JPN` `USWN` `DEN` | `KR`(수도권) `KRS`(남부권) |
| NKS base path | `KR` `/vnks/v2`, `SGN` `/vnks/sgn-v2`, `JPN` `/vnks/jpn-v2` | `KR` `/vnks/v2`, `KRS` `/vnks/krs-v2` |
| Cloud Log Analytics 리전 세그먼트 | `kr` `sgn` `jpn` `uswn` `den` | `kr` `krs` |
| Object Storage | §S3 표 | `KR` `https://kr.object.gov-ncloudstorage.com` scope `gov-standard`, `KRS` `https://krs.object.gov-ncloudstorage.com` scope `gov2-standard` |
| Cloud Functions | 리전별 host, `/ncf/api/v2`, `?platform=vpc` | host 하나(`cloudfunctions.apigw.gov-ntruss.com`), `/api/v2`, platform 파라미터 없음, `KR` 만, 플랫폼은 Classic 만([사양](https://guide-gov.ncloud-docs.com/docs/cloudfunctions-spec)). Classic 을 쓰지 않는 계정은 platform 값과 무관하게 `422 80031 / Please try again later. / invalid platform type` 을 받는다(실호출) — `ncp` 가 원인을 덧붙인다. 액션 목록 원소는 `type` 대신 `web`(bool)을 주고 상세에 `vpc` 가 없다 |
| Secret Manager | `ocapi-kr` 기본 | 없다. `NCP_SECRETMANAGER_ENDPOINT` 를 줘도 요청 전에 거부한다 |
| SENS | 프로젝트, 메일(`/mail/v2`) | 프로젝트만. 메일 문서가 공공 인덱스에 없고 게이트웨이도 `/mail/v2` 에 404 다(2026-12-17 무인증 요청). [통합 안내](https://guide-gov.ncloud-docs.com/docs/sens-integrationguide)가 적은 통합 예정일이 같은 날이라 열릴 수 있다 — 401 로 바뀌면 `site.go` 의 gov `sensMail` 을 채운다 |
| kubeconfig 인증 안내 | guide 문서 | [guide-gov 문서](https://guide-gov.ncloud-docs.com/docs/k8s-iam-auth-kubeconfig) — ncp-iam-authenticator 에 `NCLOUD_API_GW=https://ncloud.apigw.gov-ntruss.com` 을 준다 |
| 그 외 구현 API | | 메서드·URI·요청 파라미터·응답 필드가 같다 |

사이트에 없는 서비스·리전은 네트워크 전에 에러다. 공공에서 `NCP_REGION=SGN` 을 주면 NKS·Cloud Log
Analytics·Cloud Functions·Object Storage 는 지원 목록과 함께 거부한다. `regionCode` 를 받는
VPC·Server·Cloud DB for PostgreSQL 은 값을 거르지 않고 그대로 서버에 보낸다.

**host 가 있는지는 DNS 로 판정하지 않는다.** DNS 가 와일드카드라 없는 서비스 이름도 풀린다. 키 없이
요청을 보내 게이트웨이가 401 을 주면 경로가 있고, 404 면 없다.

## 참조

- [인증키 / 시그니처 생성 가이드](https://api.ncloud-docs.com/docs/common-ncpapi)
  — LLM용 원문은 뒤에 `.md`: `https://api.ncloud-docs.com/docs/common-ncpapi.md`
- 전체 문서 인덱스: `https://api.ncloud-docs.com/llms.txt`
- 문서를 코드로 옮기는 절차: [`adding-a-service.md`](./adding-a-service.md)
