# ncp-cli

**English** | [한국어](./README.ko.md)

A minimal-dependency Go **signing layer, CLI, and API reference** for NAVER Cloud Platform (NCP). Built with Go 1.25+ and Cobra as its sole external dependency.

> This project is not affiliated with, built by, or endorsed by NAVER Cloud Corp. NAVER Cloud Platform, NCP, and ncloud are trademarks of NAVER Cloud Corp. and are used here descriptively to identify the target APIs. All other product names and trademarks (including AWS, Amazon S3, and Akamai) are the property of their respective owners. This software is provided as-is; use at your own risk, especially for mutating or destructive operations.

Across NCP services, every `*.apigw.ntruss.com` endpoint shares a single HMAC-SHA256 v2 authentication scheme implemented once in `internal/api/sign.go` and `internal/api/client.go`. Object Storage uses S3-compatible AWS SigV4 implemented directly on Go stdlib in `internal/api/sigv4.go`—with no AWS SDK—calling only operations documented by NCP.

## Highlights

- **15 NCP Services, 184+ Endpoints:** Covers `vpc`, `acg`, `server`, `pg` (Cloud DB for PostgreSQL), `secret` (Secret Manager), `edge` (Global Edge), `subaccount`, `nks` (Kubernetes Service), `billing`, `insight` (Cloud Insight), `logs` (Cloud Log Analytics), `functions` (Cloud Functions), `object` (Object Storage), `tracer` (Cloud Activity Tracer), and `sens` (Simple & Easy Notification Service: projects and mail).
- **Commercial & Government Sites:** Switch between `public` and `gov` gateways via `NCLOUD_SITE=public|gov` with centralized site/region routing (`internal/api/site.go`).
- **Scriptable & Safe by Default:** Structured `--json` output on stdout (warnings/errors on stderr), stdin (`-`) piping for secrets so credentials never leak into `argv` or shell history, and automatic secret redaction across both human and `--json` payloads.
- **Audited API Coverage:** `docs/api-coverage/` tracks implementation status across tracked NCP services, with an offline summary tool (`tools/apicheck`).
- **Bundled Agent Skill:** Ships `skills/ncp-cli/SKILL.md` so AI coding agents (Claude Code, Codex CLI, OpenCode) use `ncp` directly for NCP workflows.

## Installation

```sh
go install github.com/sangwoo-kr/ncp-cli@latest   # install into $GOBIN (binary: ncp-cli)
# Or build from a local clone as `ncp`:
go build -o ncp .
```

Requires Go 1.25+. The only external dependency is [`github.com/spf13/cobra`](https://github.com/spf13/cobra).

## Agent Skill

`skills/ncp-cli/` teaches coding agents (Claude Code, Codex CLI, etc.) to use `ncp` instead of guessing AWS CLI commands on NCP tasks.

```sh
npx skills add sangwoo-kr/ncp-cli -g --all
# Or from a local clone (re-run after editing the skill):
npx skills add . -g --all
```

## Quick Start

```sh
cp .env.example .env       # set NCLOUD_ACCESS_KEY / NCLOUD_SECRET_KEY
./ncp                      # list services and commands
./ncp vpc list             # smoke-test credentials, signing, and connectivity
```

## Configuration

Settings are resolved in the following order (empty strings are treated as **unset**):

```text
Shell env  →  $NCP_ENV_FILE  →  ./.env  →  ~/.config/ncp/env  →  Defaults
```

Only the **first existing file** is loaded. Setting `$NCP_ENV_FILE` to a nonexistent path fails fast as a misconfiguration, whereas missing default paths are ignored silently so CI works with environment variables alone. For a global installation, copy `.env.example` to `~/.config/ncp/env`.

| Variable | Required | Default | Purpose |
|---|---|---|---|
| `NCLOUD_ACCESS_KEY` | Yes | – | Signs every API request |
| `NCLOUD_SECRET_KEY` | Yes | – | Signs every API request |
| `NCLOUD_SITE` | | `public` | Site that issued the key (`public` or `gov`). Per-service host & region table in [`docs/auth.md`](docs/auth.md) |
| `NCP_REGION` | | `KR` | Default `regionCode` for `vpc list`, base path for `nks`/`logs`, host for `functions`/`object`. Commercial: `KR`/`SGN`/`JPN`/`USWN`/`DEN`; Gov: `KR`/`KRS` (availability varies by service) |
| `NCP_SECRETMANAGER_ENDPOINT` | | `https://ocapi-kr.ncloud.com/secretmanager` (`public`) | Host + base path for `secret`. Rejected pre-flight on `gov` where Secret Manager is unavailable |
| `GLOBAL_EDGE_SECRET_KEY` | `edge sign` only | – | HMAC key for Global Edge signed URL tokens |
| `NCP_ENV_FILE` | | – | Explicit path to an env file |

Credentials are validated lazily—running `ncp`, `ncp --help`, or `ncp <service>` prints usage without requiring keys.

## Authentication & Signing

`*.apigw.ntruss.com` services authenticate every request with static IAM keys (no login endpoint, refresh flow, or local token cache):

```text
HmacSHA256("{METHOD} {path+query}\n{timestamp}\n{accessKey}") → base64
Headers: x-ncp-apigw-timestamp / x-ncp-iam-access-key / x-ncp-apigw-signature-v2
```

Object Storage signs requests with AWS SigV4 (`Authorization: AWS4-HMAC-SHA256 …`) using the same keys. See [`docs/auth.md`](docs/auth.md) for signing rules, response envelopes, pagination differences, and S3 compatibility constraints.

## Scripting & `--json` Output

Pass `--json` to receive unwrapped JSON on stdout while warnings and errors go to stderr (exit code `1` on failure):

```sh
./ncp --json vpc list | jq '.[].subnetList[].subnetNo'
printf '%s' '{"PASSWORD":"..."}' | ./ncp secret set mysecret -   # keeps secret out of argv/ps
```

Passing `-` as a value argument reads from stdin (stripping a single trailing newline) so secrets never appear in shell history or `ps` output.

For security, fields redacted in human output—Global Edge `tokenKey`, encrypted Secret Manager values, Sub Account auto-generated passwords, Log Analytics agent `configKey`, rotation `jobToken`, and Cloud Functions default parameter values, action source code, and GitHub access tokens—are also stripped from `--json` payloads.

## Supported Services & Examples

```sh
./ncp vpc list                                  # VPCs and subnets
./ncp vpc routes                                # route tables with subnets and routes
./ncp vpc route-get main-private-table          # single route table by name or routeTableNo
./ncp vpc nacl-get 12345                        # NACL rules & subnets (same pattern for subnet-get, nat-get)
./ncp acg get web-acg                           # ACG inbound/outbound rules
./ncp server list                               # VPC servers (including NKS workers), IPs, return protection
./ncp server get app-w                          # server details and NICs (name or serverInstanceNo)
./ncp server stop app-w app-x                   # stop multiple servers in one request
./ncp server protect app-w off                  # toggle return protection (on|off)
./ncp pg get prod-pg                            # PostgreSQL roles, zones, storage, backup settings
./ncp pg logs prod-pg                           # DB server log files (defaults to Primary)
printf '%s' "$PW" | ./ncp pg user-add prod-pg app_rw cidr=10.0.0.0/16 password=-
./ncp pg user-set prod-pg app_rw replication=off
./ncp secret list                               # list secrets without exposing values
./ncp secret value db-cred password             # fetch a single key from the ACTIVE secret value
./ncp secret logs db-cred 30d                   # access logs (ISO 8601 or relative 24h/7d/30d)
./ncp secret rotation-on db-cred 30 rotator     # enable automatic rotation with trigger
./ncp edge purge cdn '/static/*.png'            # purge type inferred from target pattern
./ncp edge sign cdn '/img/*' 600                # issue signed URL token
./ncp edge stats cdn 7d                         # requests, traffic, and offload stats
./ncp edge cert 69                              # certificate SAN, serial, and linked edges
./ncp subaccount policies NCP_VPC               # search managed policies by name
./ncp subaccount policy-validate policy.json    # pre-flight policy validation (exit 1 if invalid)
./ncp subaccount policy-create policy.json      # create custom policy ('-' reads from stdin)
./ncp subaccount group-get devs                 # group members and policies
./ncp subaccount group-member-add devs bot-a    # add sub-accounts to a group
./ncp subaccount last-access deploy-bot         # last login/key usage and idle days
./ncp nks kubeconfig prod > kubeconfig.yaml     # raw kubeconfig to stdout, warnings to stderr
./ncp nks images KVM                            # list node images for nks specs
./ncp nks scale prod pool-1 2..5                # autoscale range (single number fixes node count)
./ncp billing products 202608 202609            # per-service billing cost (up to 3 months)
./ncp insight query 'server(vpc)' avg_cpu_used_rto instanceNo=12345678 from=6h
./ncp insight rules                             # list Event Rules across system products
./ncp insight event 9f3c2a7e 1234567890         # event details (eventId ruleId)
./ncp insight maintenance                       # upcoming maintenance windows (next 30 days)
./ncp logs search q=error type=cdb_postgresql limit=50
./ncp logs servers nks                          # log collection targets and status (server|baremetal|nks)
./ncp logs capacity                             # plan, retention period, and storage usage
./ncp functions actions                         # list actions across all packages (parameter keys only)
./ncp functions activations my-pkg/handler      # last 50 activations
echo '{"name":"x"}' | ./ncp functions invoke handler -
./ncp object ls my-bucket logs/2026/            # single-level listing with next-page marker hint
./ncp object get my-bucket logs/a.txt .         # download to directory or '-' for stdout
tar czf - dist | ./ncp object put my-bucket dist.tgz -
./ncp tracer list from=7d                       # recent 100 Cloud Activity Tracer records (90-day retention)
./ncp sens projects                             # SENS projects and their mail serviceId
./ncp sens mail-send main request.json body=mail.html   # irreversible; prints the accepted requestId only
./ncp sens mail-request-get main <requestId>    # delivery status and per-status counts
./ncp sens mail-get main <requestId> <mailId>   # per-recipient result codes
```

`sens mail-send` takes the [request body](https://api.ncloud-docs.com/docs/sens-mail-request-create) as JSON from a file or stdin (`-`). Unknown fields are rejected, and `body=<file|->` fills in the mail body:

```json
{
  "senderAddress": "no-reply@example.com",
  "title": "Hello ${name}",
  "recipients": [{ "address": "user@example.com", "parameters": { "name": "User" } }]
}
```

- `${key}` is filled from `parameters`; a missing key rejects the request. `#{RECIPIENT_NAME}`-style tags are filled by NCP. `ncp` sends both untouched. A tag left in the final content fails with `CONTENT_HAS_TAG_FORM`.
- A `202` only means the request was accepted. Check the result with `mail-request-get`.
- Sender domain registration and SPF/DKIM verification are console-only.

Run `./ncp` with no arguments to see the complete command tree.

## Architecture

| Path | Role |
|---|---|
| `main.go` | Signal handling, `ncp: <msg>` formatting, exit code `1` |
| `cmd/root.go` | Cobra wiring, usage tree, routing and flag error handling |
| `cmd/<service>.go` | Command definitions, argument validation, human-readable rendering |
| `internal/api/client.go` | Core HTTP client (**unchanged as new services are added**) |
| `internal/api/sign.go` | NCP API Gateway signature v2 + `encodeURIComponent` |
| `internal/api/sigv4.go` | AWS SigV4 signing + `uriEncode` for Object Storage |
| `internal/api/objectstorage.go` | Object Storage requests, XML parsing, and error mapping |
| `internal/api/site.go` | Commercial (`public`) and government (`gov`) host/region/service registry |
| `internal/api/errors.go` | Common apigw error envelope and HTTP failure formatting |
| `internal/api/resolve.go` | Name-to-ID resolution with zero/ambiguous-match guards |
| `internal/api/<service>.go` | Service-specific paths, response unwrapping, and API methods |
| `internal/config` | Env precedence and `.env` parser |
| `internal/output` | Single branch point between human rendering and `--json` |
| `docs/auth.md` | Signing rules, response envelopes, and NCP API pitfalls |
| `docs/adding-a-service.md` | End-to-end recipe from official docs to verified service module |
| `docs/api-coverage/` | Official API documentation coverage matrix and workflow |
| `tools/apicheck/` | Standalone offline coverage report tool |
| `skills/ncp-cli/` | Bundled Agent Skill for AI coding agents |

## API Coverage

Implementation status for tracked services is maintained in `docs/api-coverage/`:

```sh
go run ./tools/apicheck report   # offline coverage summary
```

See [`docs/api-coverage/README.md`](docs/api-coverage/README.md) for status definitions and update conventions.

## Adding a Service

Follow [`docs/adding-a-service.md`](docs/adding-a-service.md) for the complete workflow (fetching official `.md` specs, mapping endpoints, and live verification). On the Go side, every service is two files:

```text
internal/api/<name>.go   paths, envelope unwrapping, and typed API methods
cmd/<name>.go            commands, argument checks, rendering, registered in cmd/root.go
```

Signing and timeouts live in `api.Client`; never re-implement HMAC inside a service module. Emit all command output through `output.Emit(w, jsonMode, data, render)` so human and `--json` modes never drift.

## Development & Testing

```sh
go build ./...
go vet ./...
go test ./...
gofmt -l .        # must produce no output
```

All unit tests run completely offline: `internal/api` verifies signed requests against `httptest.Server` and golden signature vectors, while `cmd` executes the root Cobra command against captured buffers.

```sh
./ncp --help            # usage tree
./ncp vpc list          # live smoke test (credentials, signing, connectivity)
./ncp --json vpc list   # verify JSON output
```

## License

[MIT](./LICENSE) — see [`THIRD_PARTY_LICENSES`](./THIRD_PARTY_LICENSES) for third-party dependency notices.
