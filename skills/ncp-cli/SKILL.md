---
name: ncp-cli
description: >
  네이버 클라우드 플랫폼(NCP, ncloud) 리소스를 조회·조작할 때 aws CLI나 직접 서명한 REST 호출보다
  먼저 `ncp`(ncp-cli)를 쓰게 하는 스킬. VPC·ACG·서버·Cloud DB for PostgreSQL·Secret Manager·Global Edge·Sub
  Account·NKS·청구 비용·Cloud Insight·Cloud Log Analytics·Cloud Functions·Object Storage·Cloud Activity
  Tracer(작업 내역)·SENS(프로젝트·메일 발송)를 다루고, 계정(env 파일)·사이트(민간·공공)·리전 선택, 미구현 기능 판정, 쓰기 커맨드 확인
  절차, NCP 특유의 오류 해석을 담는다.
  "NCP 리소스 확인해", "ncloud 서버 목록", "ACG 규칙 봐줘", "NKS 클러스터 상태", "Object Storage 버킷 확인", "버킷에 파일 올려", "Cloud Functions 실행 이력",
  "시크릿 값 확인", "엣지 퍼지", "NCP 비용", "서브 계정 권한", "누가 지웠는지 작업 내역", "SENS 메일 발송", "메일 발송 결과 확인", "ncp-cli", "check NCP resources",
  "naver cloud bucket", "ncloud cli" 등에서 트리거. NCP 작업 중 aws CLI·curl 서명 호출을 쓰려 할 때도
  트리거.
---

# ncp-cli

NCP 작업은 `ncp` 를 먼저 쓴다. Object Storage 는 S3 부분 호환이라 aws CLI 가 NCP 문서에 없는
요청을 보내 미지원·인증 오류로 실패하는 경우가 많다. `ncp` 는 NCP 문서에 있는 요청만 보내고,
오류에 확인 지점을 붙인다.

## 절차

1. **커맨드를 찾는다.** `ncp` (인자 없이)가 전체 usage 트리다. 이 스킬에 목록을 옮겨 두지 않는다 —
   usage 가 항상 최신이다. 기계 처리는 `ncp --json ...` 로 받는다(결과 stdout, 안내·에러 stderr, 실패 exit 1).
2. **바이너리가 최신인지 본다.** usage 에 필요한 서비스가 없으면 설치본이 오래된 것일 수 있다.
   `ncp-cli` 레포에서 `git pull` 후 `go build -o ~/.local/bin/ncp .`(또는 `PATH` 상의 설치 경로)로
   다시 빌드하거나, `go install github.com/sangwoo-kr/ncp-cli@latest` 로 갱신하고 확인한다.
3. **계정과 리전을 고른다.** 계정마다 env 파일이 따로 있다 — `ls ~/.config/ncp/` 로 이름만 보고,
   `NCP_ENV_FILE=~/.config/ncp/<name>.env ncp ...` 로 고른다. 파일 내용은 키라서 읽거나 출력하지 않는다.
   공공(gov) 계정은 env 파일에 `NCLOUD_SITE=gov` 가 있어야 모든 커맨드가 공공 host 로 간다(없으면 `public`).
   리전은 `NCP_REGION`(기본 `KR`; 민간 `SGN`·`JPN`·`USWN`·`DEN`, 공공 `KRS`)이다. 어느 계정인지 모르면 후보 계정에
   읽기 커맨드를 돌려 대상 리소스가 있는 쪽을 찾는다.
4. **없는 기능이면 멈추고 말한다.** `ncp` 에 없으면 공식 CLI `ncloud help` 를 본다(server·vpc·DB 계열).
   둘 다 없으면 aws CLI·직접 REST 로 넘어가기 **전에** 그 사실과 대체 수단을 사용자에게 먼저 밝힌다.
   무엇이 미구현인지는 레포의 `docs/api-coverage/coverage.tsv` 에서 `not-implemented`·`out-of-scope` 행으로 본다.
5. **쓰기 커맨드는 확인 후 실행한다.** usage 설명이 추가·삭제·변경·실행·기동/정지인 커맨드
   (`acg rule-add`, `server stop`, `secret set`, `nks scale`, `edge purge`, `functions invoke`,
   `object put`·`rm`, `sens mail-send`·`project-rm` 등)는 공유 상태를 바꾼다. 사용자가 그 동작을 지시하지 않았으면 대상과 영향을 말하고 묻는다.

## Gotchas

- **`401 This account is not allowed` 는 키와 사이트가 어긋난 것이다.** 공공 계정 env 파일에 `NCLOUD_SITE=gov` 가
  빠졌을 수 있다. env 파일은 사용자가 고치므로 그 사실을 알린다.
- **공공에는 Secret Manager 와 SENS 메일이 없고, 공공 Cloud Functions 는 `KR` 만이다.** `ncp` 가 요청 전에 거부한다.
  다른 엔드포인트로 우회하지 않는다. 공공 Cloud Functions 는 Classic 플랫폼 전용이라 VPC 계정은
  `invalid platform type` 을 받는다 — 재시도로 풀리지 않는다.
- **Object Storage `InvalidAccessKeyId` 는 키보다 리전부터 의심한다.** KR 에서 맞는 키가 SGN·JPN
  엔드포인트에서는 이 코드를 받았다. `NCP_REGION` 을 확인한다.
- **버킷 업로드가 Cloud Functions 를 실행할 수 있다.** 버킷 이벤트 규칙에 트리거가 걸려 있으면
  `object put` 한 번에 액션이 돈다. 테스트 업로드 전에 `ncp functions triggers` → `ncp functions trigger <name>`
  의 `objectStorageLink` 로 그 버킷이 걸려 있는지 본다.
- **빈 결과는 "없음" 의 증거가 아니다.** Secret Manager 는 엔드포인트(`NCP_SECRETMANAGER_ENDPOINT`)가
  KMS 격리/전역 키와 안 맞으면 빈 목록을 준다. Cloud Insight·Cloud Log Analytics·Global Edge 통계는 틀린
  조건이나 기간에 에러 없이 빈 결과를 준다. `tracer list nrn=` 은 이 계정에 없는 리소스면 빈 결과다.
  빈 결과면 조건을 의심하고 범위를 밝혀 보고한다.
- **목록은 일부만 올 수 있다.** `object ls` 는 '/' 한 단계·1000개씩이고 잘리면 끝 줄에 다음 페이지 명령을
  찍는다. `functions activations` 는 최근 50건과 전체 건수만 본다. `tracer list` 는 100건씩이고 `--json` 이면
  `hasMore`·`totalElements` 로 본다. `--json` 은 다음 페이지 명령을 찍지 않으니 `from=`·`to=` 를 절대 시각으로 고정하고
  `page=` 만 올린다(`24h` 같은 상대값은 페이지마다 구간이 밀린다). 전체를 단정하기 전에 끝 줄을 읽는다.
- **`--json` 에는 사람 출력이 감춘 비밀이 없다.** Cloud Functions 기본 파라미터는 `parameterKeys`(키 이름)로
  바뀌어 온다. 값이 필요하면 출처(Secret Manager 등)를 따로 조회한다.
- **`sens mail-send` 성공은 접수일 뿐이고 되돌릴 수 없다.** 결과는 `sens mail-request-get`, 수신자별 원인은
  `sens mail-get` 의 `sendResultCode` 로 본다. "접수 여부를 알 수 없다" 에러를 받으면 다시 보내지 말고
  `sens mail-requests` 부터 확인한다. 발송 전에 수신자·발신 주소·건수를 사용자에게 보인다.
- **메일의 `${이름}` 은 `parameters` 로 채우는 치환 변수, `#{이름}` 은 NCP 가 채우는 태그다.** 값이 없는 `${...}` 는
  요청이 거절되고, 태그가 남으면 `CONTENT_HAS_TAG_FORM` 으로 실패한다. 셸에서 쓸 때는 작은따옴표나 `<<'EOF'` 로
  감싼다 — 큰따옴표 안의 `${이름}` 은 셸이 먼저 빈 값으로 바꾼다.
- **`SEND_BLOCK_ADDRESS` 는 앞선 영구 실패로 차단된 주소다.** 계정의 모든 프로젝트에 적용되고 기본 7일 유지된다.
  해제는 콘솔에서만 된다. 없는 주소로 시험 발송하지 않는다.
- **SENS 발신 도메인 등록과 SPF·DKIM 인증은 콘솔 작업이다.** API 가 없으니 사용자에게 안내한다.
- **SENS 프로젝트를 만들거나 고친 뒤에는 `mail=` 값을 확인한다.** 생성·수정 문서에 `useMail` 이 없어 서버가 무시할 수
  있다. stderr 에 `useMail` 경고가 뜨면 메일이 꺼졌을 수 있으니 `sens project-get` 으로 보고 콘솔에서 켜게 안내한다.
- **SENS 의 403 은 권한 부족과 틀린 id 를 구분하지 않는다.** `sens projects` 로 `projectId`·`serviceId` 부터 대조한다.
- **SENS 서브 계정 권한은 조회와 발송이 따로다.** 발송은 `Execute/sendMessage`(프로젝트 단위로 좁힐 수 있다),
  프로젝트 이름 해석은 `View/getProjectList`(좁힐 수 없다)가 필요하다. 목록 권한이 없으면 이름 대신 `serviceId` 를 준다.
- **`sens mail-get --json` 에는 본문·수신자 주소·요청 IP 원문이 있다.** 로그나 이슈에 그대로 붙이지 않는다.
- **`object get <b> <k> -` 는 원문을 stdout 으로 흘린다.** `--json` 과 함께 쓸 수 없다.

## 고칠 곳이 보이면

문서와 다른 실동작이나 빠진 기능을 찾으면 ncp-cli 레포에서 고친다 — 절차는 레포의 `CLAUDE.md` 와
`docs/adding-a-service.md`. 다른 작업 중이었다면 범위를 넓히기 전에 사용자에게 묻는다.
