package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/sangwoo-kr/ncp-cli/internal/api"
)

func newPG(app *App) *cobra.Command {
	pg := func() *api.PG { return api.NewPG(app.client, app.region) }

	// ref 를 받는 커맨드는 min 0 이다. 인자가 없을 때의 메시지는 ResolveInstance 가 낸다.
	resolved := func(c *cobra.Command, args []string) (map[string]any, error) {
		return pg().ResolveInstance(c.Context(), arg(args, 0))
	}

	// perInstance 는 인스턴스 하나에 딸린 목록 조회다 — 이름 해석 후 instanceNo 로 부른다.
	perInstance := func(fetch func(*api.PG, context.Context, string) ([]map[string]any, error),
		render func(io.Writer, []map[string]any)) runFunc {
		return func(c *cobra.Command, args []string) error {
			inst, err := resolved(c, args)
			if err != nil {
				return err
			}
			items, err := fetch(pg(), c.Context(), api.Str(inst, "cloudPostgresqlInstanceNo"))
			if err != nil {
				return err
			}
			return app.emit(c, items, func(w io.Writer) { render(w, items) })
		}
	}

	// perServer 는 서버 단위 API(cloudPostgresqlServerInstanceNo)다. 서버를 생략하면 Primary 다.
	perServer := func(c *cobra.Command, args []string) (inst, server map[string]any, err error) {
		if inst, err = resolved(c, args); err != nil {
			return nil, nil, err
		}
		server, err = api.PickServer(inst, arg(args, 1))
		return inst, server, err
	}

	return service("pg", "Cloud DB for PostgreSQL — 인스턴스·백업·DB·사용자·서버 로그 조회, DB·사용자 관리, 재시작, 삭제",
		leaf(spec{line: "pg list", describe: "인스턴스 목록", min: 0, max: 0},
			func(c *cobra.Command, _ []string) error {
				items, err := pg().Instances(c.Context())
				if err != nil {
					return err
				}
				return app.emit(c, items, func(w io.Writer) { renderPGList(w, items, app.region) })
			}),

		leaf(spec{line: "pg get <name|instanceNo>", describe: "인스턴스 상세 — 서버별 역할·존·스토리지, 백업 설정, ACG", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				inst, err := resolved(c, args)
				if err != nil {
					return err
				}
				return app.emit(c, inst, func(w io.Writer) { renderPGInstance(w, inst) })
			}),

		// getCloudPostgresqlBackupList 는 인스턴스 번호를 받지 않는다 — 인자가 없으면 인스턴스별
		// 요약, 있으면 그 인스턴스의 백업 파일 목록(getCloudPostgresqlBackupDetailList)이다.
		leaf(spec{line: "pg backups [name|instanceNo]", describe: "인스턴스별 백업 요약, 인스턴스를 주면 백업 파일 목록", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				if len(args) == 0 {
					items, err := pg().Backups(c.Context())
					if err != nil {
						return err
					}
					return app.emit(c, items, func(w io.Writer) { renderPGBackups(w, items) })
				}
				return perInstance((*api.PG).BackupFiles, renderPGBackupFiles)(c, args)
			}),

		leaf(spec{line: "pg databases <name|instanceNo>", describe: "데이터베이스 목록", min: 0, max: 1},
			perInstance((*api.PG).Databases, renderPGDatabases)),

		leaf(spec{line: "pg users <name|instanceNo>", describe: "DB 사용자 목록 — 접근 CIDR·replication 권한", min: 0, max: 1},
			perInstance((*api.PG).Users, renderPGUsers)),

		leaf(spec{line: "pg logs <name|instanceNo> [server]", describe: "DB 서버 로그 파일 목록 — 서버를 생략하면 Primary", min: 0, max: 2},
			func(c *cobra.Command, args []string) error {
				_, server, err := perServer(c, args)
				if err != nil {
					return err
				}
				items, err := pg().ServerLogs(c.Context(), api.Str(server, "cloudPostgresqlServerInstanceNo"))
				if err != nil {
					return err
				}
				return app.emit(c, items, func(w io.Writer) { renderPGLogs(w, server, items) })
			}),

		leaf(spec{line: "pg versions", describe: "생성할 수 있는 엔진 버전 — 이미지 상품 코드", min: 0, max: 0},
			func(c *cobra.Command, _ []string) error {
				items, err := pg().ImageProducts(c.Context())
				if err != nil {
					return err
				}
				return app.emit(c, items, func(w io.Writer) { renderPGVersions(w, items) })
			}),

		leaf(spec{line: "pg specs <imageProductCode>", describe: "이미지(엔진 버전)에 쓸 수 있는 서버 스펙", min: 1, max: 1},
			func(c *cobra.Command, args []string) error {
				items, err := pg().Products(c.Context(), args[0])
				if err != nil {
					return err
				}
				return app.emit(c, items, func(w io.Writer) { renderPGSpecs(w, items) })
			}),

		leaf(spec{line: "pg vpcs", describe: "인스턴스를 만들 수 있는 VPC", min: 0, max: 0},
			func(c *cobra.Command, _ []string) error {
				items, err := pg().TargetVPCs(c.Context())
				if err != nil {
					return err
				}
				return app.emit(c, items, func(w io.Writer) { renderPGTargetVPCs(w, items, app.region) })
			}),

		leaf(spec{line: "pg subnets <vpc|vpcNo> <imageProductCode>", describe: "인스턴스를 만들 수 있는 subnet — 이미지 코드는 pg versions", min: 2, max: 2},
			func(c *cobra.Command, args []string) error {
				vpc, err := pg().ResolveTargetVPC(c.Context(), args[0])
				if err != nil {
					return err
				}
				items, err := pg().TargetSubnets(c.Context(), api.Str(vpc, "vpcNo"), args[1])
				if err != nil {
					return err
				}
				return app.emit(c, items, func(w io.Writer) { renderPGTargetSubnets(w, items) })
			}),

		leaf(spec{line: "pg buckets", describe: "백업·로그를 내보낼 수 있는 Object Storage 버킷", min: 0, max: 0},
			func(c *cobra.Command, _ []string) error {
				items, err := pg().Buckets(c.Context())
				if err != nil {
					return err
				}
				return app.emit(c, items, func(w io.Writer) { renderPGBuckets(w, items) })
			}),

		leaf(spec{line: "pg db-add <name|instanceNo> <owner> <db>...", describe: "데이터베이스 추가 — 한 요청에 최대 10개", min: 3, max: -1},
			func(c *cobra.Command, args []string) error {
				owner, dbs := args[1], args[2:]
				if err := checkPGUserName(owner); err != nil {
					return err
				}
				if err := checkPGNames(dbs, checkPGDatabaseName); err != nil {
					return err
				}
				inst, err := resolved(c, args)
				if err != nil {
					return err
				}
				res := pgDatabaseResult{InstanceNo: api.Str(inst, "cloudPostgresqlInstanceNo"), Action: "add", DatabaseNameList: dbs, Owner: owner}
				if err := pg().AddDatabases(c.Context(), res.InstanceNo, owner, dbs); err != nil {
					return err
				}
				return app.emit(c, res, func(w io.Writer) { renderPGNamesResult(w, "DB 추가 요청됨", res.InstanceNo, dbs, "pg databases") })
			}),

		leaf(spec{line: "pg db-rm <name|instanceNo> <db>...", describe: "데이터베이스 삭제 — 되돌릴 수 없다. 한 요청에 최대 10개", min: 2, max: -1},
			func(c *cobra.Command, args []string) error {
				dbs := args[1:]
				if err := checkPGNames(dbs, checkPGDatabaseName); err != nil {
					return err
				}
				inst, err := resolved(c, args)
				if err != nil {
					return err
				}
				res := pgDatabaseResult{InstanceNo: api.Str(inst, "cloudPostgresqlInstanceNo"), Action: "delete", DatabaseNameList: dbs}
				if err := pg().DeleteDatabases(c.Context(), res.InstanceNo, dbs); err != nil {
					return err
				}
				return app.emit(c, res, func(w io.Writer) { renderPGNamesResult(w, "DB 삭제 요청됨", res.InstanceNo, dbs, "pg databases") })
			}),

		leaf(spec{line: "pg user-add <name|instanceNo> <user> cidr=<cidr> password=- [replication=on|off]", describe: "DB 사용자 추가 — 비밀번호는 stdin 에서만 읽는다", min: 4, max: 5},
			func(c *cobra.Command, args []string) error {
				return runPGUser(app, c, args, true)
			}),

		leaf(spec{line: "pg user-set <name|instanceNo> <user> [cidr=<cidr>] [password=-] [replication=on|off]", describe: "DB 사용자 변경 — 준 항목만 바꾼다. 비밀번호는 stdin 에서만", min: 3, max: 5},
			func(c *cobra.Command, args []string) error {
				return runPGUser(app, c, args, false)
			}),

		leaf(spec{line: "pg user-rm <name|instanceNo> <user>...", describe: "DB 사용자 삭제 — 한 요청에 최대 10명", min: 2, max: -1},
			func(c *cobra.Command, args []string) error {
				users := args[1:]
				if err := checkPGNames(users, checkPGUserName); err != nil {
					return err
				}
				inst, err := resolved(c, args)
				if err != nil {
					return err
				}
				res := pgUserResult{InstanceNo: api.Str(inst, "cloudPostgresqlInstanceNo"), Action: "delete", UserNameList: users}
				if err := pg().DeleteUsers(c.Context(), res.InstanceNo, users); err != nil {
					return err
				}
				return app.emit(c, res, func(w io.Writer) {
					renderPGNamesResult(w, "사용자 삭제 요청됨", res.InstanceNo, users, "pg users")
				})
			}),

		leaf(spec{line: "pg reboot <name|instanceNo> [server]", describe: "DB 서버 재시작 — 서버를 생략하면 Primary. 서비스가 잠시 끊긴다", min: 0, max: 2},
			func(c *cobra.Command, args []string) error {
				inst, server, err := perServer(c, args)
				if err != nil {
					return err
				}
				if api.Str(server, "cloudPostgresqlServerRole", "code") == api.PGRoleSecondary {
					return fmt.Errorf("Secondary 서버는 재시작할 수 없다 (Standalone·Primary·Read Replica 만): %s",
						api.Str(server, "cloudPostgresqlServerName"))
				}
				res := pgRebootResult{
					InstanceNo:       api.Str(inst, "cloudPostgresqlInstanceNo"),
					ServerInstanceNo: api.Str(server, "cloudPostgresqlServerInstanceNo"),
					ServerName:       api.Str(server, "cloudPostgresqlServerName"),
				}
				if err := pg().Reboot(c.Context(), res.ServerInstanceNo); err != nil {
					return err
				}
				return app.emit(c, res, func(w io.Writer) { renderPGReboot(w, res, api.Str(server, "cloudPostgresqlServerRole", "codeName")) })
			}),

		leaf(spec{line: "pg rm <name|instanceNo>", describe: "인스턴스 삭제 — 되돌릴 수 없다. 반납 보호 중이면 거부된다(해제는 콘솔에서만)", min: 0, max: 1},
			func(c *cobra.Command, args []string) error {
				inst, err := resolved(c, args)
				if err != nil {
					return err
				}
				res := pgDeleteResult{
					InstanceNo:  api.Str(inst, "cloudPostgresqlInstanceNo"),
					ServiceName: api.Str(inst, "cloudPostgresqlServiceName"),
					Deleted:     true,
				}
				if err := pg().Delete(c.Context(), res.InstanceNo); err != nil {
					return err
				}
				return app.emit(c, res, func(w io.Writer) {
					fmt.Fprintf(w, "%s 삭제 요청됨 instanceNo=%s\n", res.ServiceName, res.InstanceNo)
				})
			}),
	)
}

type pgDeleteResult struct {
	InstanceNo  string `json:"cloudPostgresqlInstanceNo"`
	ServiceName string `json:"cloudPostgresqlServiceName"`
	Deleted     bool   `json:"deleted"`
}

// runPGUser — 순서가 계약이다. 인자 해석 → stdin → 로컬 검증을 끝낸 뒤에야 인스턴스를 조회한다.
// 비밀번호는 어떤 에러 문장에도 싣지 않는다. 인자 해석 에러가 인자 원문을 되울리지 않는 것도
// 그 때문이다 — `password=hunter2` 를 잘못 친 경우가 거기로 온다.
func runPGUser(app *App, c *cobra.Command, args []string, add bool) error {
	u := api.PGUser{Name: args[1]}
	readPassword := false
	for i, a := range args[2:] {
		k, v, _ := strings.Cut(a, "=")
		switch {
		case !strings.Contains(a, "="):
			return fmt.Errorf("%d번째 인자는 cidr= password=- replication= 중 하나다", i+3)
		case k == "cidr":
			if _, err := netip.ParsePrefix(v); err != nil {
				return fmt.Errorf("cidr 는 접속 허용 CIDR 다(예: 10.0.0.0/16, 단일 IP 는 /32): '%s'", v)
			}
			u.ClientCIDR = v
		case k == "password":
			if v != "-" {
				return errors.New("비밀번호는 argv 로 받지 않는다 — password=- 로 주고 stdin 으로 넘길 것")
			}
			readPassword = true
		case k == "replication":
			on, err := onOff("replication", v)
			if err != nil {
				return err
			}
			u.Replication = &on
		default:
			return fmt.Errorf("%d번째 인자는 cidr= password=- replication= 중 하나다", i+3)
		}
	}

	line := "pg user-set <name|instanceNo> <user> [cidr=<cidr>] [password=-] [replication=on|off]"
	if add {
		line = "pg user-add <name|instanceNo> <user> cidr=<cidr> password=- [replication=on|off]"
		if u.ClientCIDR == "" || !readPassword {
			return fmt.Errorf("usage: ncp %s", line)
		}
		if u.Replication == nil {
			off := false
			u.Replication = &off
		}
	} else if u.ClientCIDR == "" && !readPassword && u.Replication == nil {
		return fmt.Errorf("usage: ncp %s", line)
	}

	if err := checkPGUserName(u.Name); err != nil {
		return err
	}
	if readPassword {
		pw, err := readStdin(c.InOrStdin())
		if err != nil {
			return err
		}
		if err := checkPGPassword(pw, u.Name); err != nil {
			return err
		}
		u.Password = pw
	}

	svc := api.NewPG(app.client, app.region)
	inst, err := svc.ResolveInstance(c.Context(), args[0])
	if err != nil {
		return err
	}
	res := pgUserResult{
		InstanceNo: api.Str(inst, "cloudPostgresqlInstanceNo"), UserNameList: []string{u.Name},
		ClientCIDR: u.ClientCIDR, IsReplicationRole: u.Replication, PasswordSet: readPassword,
	}
	if add {
		res.Action = "add"
		err = svc.AddUser(c.Context(), res.InstanceNo, u)
	} else {
		res.Action = "change"
		err = svc.ChangeUser(c.Context(), res.InstanceNo, u)
	}
	if err != nil {
		return err
	}
	return app.emit(c, res, func(w io.Writer) { renderPGUserResult(w, res) })
}

func onOff(key, v string) (bool, error) {
	switch v {
	case "on":
		return true, nil
	case "off":
		return false, nil
	}
	return false, fmt.Errorf("%s 는 on 또는 off 다: '%s'", key, v)
}

var (
	pgUserNamePattern     = regexp.MustCompile(`^[a-z][a-z0-9_]{3,15}$`)
	pgDatabaseNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,29}$`)
)

// 예약어·미리 정의된 role 은 목록이 문서에 없어 API 에 맡긴다.
func checkPGUserName(name string) error {
	if !pgUserNamePattern.MatchString(name) {
		return fmt.Errorf("사용자 이름은 영문 소문자로 시작하는 소문자·숫자·'_' 4~16자다: '%s'", name)
	}
	return nil
}

func checkPGDatabaseName(name string) error {
	if !pgDatabaseNamePattern.MatchString(name) {
		return fmt.Errorf("DB 이름은 영문 소문자로 시작하는 소문자·숫자·'_' 1~30자다: '%s'", name)
	}
	return nil
}

func checkPGNames(names []string, check func(string) error) error {
	if len(names) > 10 {
		return fmt.Errorf("한 요청에 최대 10개다 (%d개)", len(names))
	}
	for _, n := range names {
		if err := check(n); err != nil {
			return err
		}
	}
	return nil
}

// checkPGPassword 는 문서 규칙을 왕복 전에 본다. 문장에 값을 싣지 않는다.
func checkPGPassword(pw, user string) error {
	rule := "비밀번호는 영문·숫자·특수문자를 각 1자 이상 포함한 8~20자이고, 공백과 ` & + \\ \" ' / 는 쓸 수 없다"
	if n := len(pw); n < 8 || n > 20 {
		return fmt.Errorf("%s (길이 %d)", rule, utf8.RuneCountInString(pw))
	}
	var letter, digit, special bool
	for _, r := range pw {
		switch {
		case r > '~' || r <= ' ' || strings.ContainsRune("`&+\\\"'/", r):
			return errors.New(rule)
		case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
			letter = true
		case r >= '0' && r <= '9':
			digit = true
		default:
			special = true
		}
	}
	if !letter || !digit || !special {
		return errors.New(rule)
	}
	if strings.Contains(pw, user) {
		return errors.New("비밀번호에 사용자 이름이 들어 있다")
	}
	return nil
}

// 변이 페이로드는 구조체다. 비밀번호는 필드가 없어 실릴 수 없고, 바꿨는지만 passwordSet 으로 남는다.
type pgUserResult struct {
	InstanceNo        string   `json:"cloudPostgresqlInstanceNo"`
	Action            string   `json:"action"`
	UserNameList      []string `json:"userNameList"`
	ClientCIDR        string   `json:"clientCidr,omitempty"`
	IsReplicationRole *bool    `json:"isReplicationRole,omitempty"`
	PasswordSet       bool     `json:"passwordSet,omitempty"`
}

type pgDatabaseResult struct {
	InstanceNo       string   `json:"cloudPostgresqlInstanceNo"`
	Action           string   `json:"action"`
	DatabaseNameList []string `json:"databaseNameList"`
	Owner            string   `json:"owner,omitempty"`
}

type pgRebootResult struct {
	InstanceNo       string `json:"cloudPostgresqlInstanceNo"`
	ServerInstanceNo string `json:"cloudPostgresqlServerInstanceNo"`
	ServerName       string `json:"cloudPostgresqlServerName"`
}

func renderPGNamesResult(w io.Writer, verb, instanceNo string, names []string, check string) {
	fmt.Fprintf(w, "%s: %s — instanceNo=%s\n", verb, strings.Join(names, ", "), instanceNo)
	fmt.Fprintf(w, "확인: ncp %s %s\n", check, instanceNo)
}

func renderPGUserResult(w io.Writer, r pgUserResult) {
	verb := "사용자 추가 요청됨"
	if r.Action == "change" {
		verb = "사용자 변경 요청됨"
	}
	var parts []string
	if r.ClientCIDR != "" {
		parts = append(parts, "cidr="+r.ClientCIDR)
	}
	if r.IsReplicationRole != nil {
		parts = append(parts, "replication="+yn(*r.IsReplicationRole))
	}
	if r.PasswordSet {
		parts = append(parts, "password=(stdin)")
	}
	fmt.Fprintf(w, "%s: %s %s — instanceNo=%s\n", verb, r.UserNameList[0], strings.Join(parts, " "), r.InstanceNo)
	fmt.Fprintf(w, "확인: ncp pg users %s\n", r.InstanceNo)
}

func renderPGReboot(w io.Writer, r pgRebootResult, role string) {
	fmt.Fprintf(w, "재시작 요청됨: %s (%s) serverNo=%s — instanceNo=%s\n", r.ServerName, role, r.ServerInstanceNo, r.InstanceNo)
	fmt.Fprintf(w, "상태 확인: ncp pg get %s\n", r.InstanceNo)
}

func renderPGLogs(w io.Writer, server map[string]any, items []map[string]any) {
	fmt.Fprintf(w, "# %s (%s) serverNo=%s\n", api.Str(server, "cloudPostgresqlServerName"),
		api.Str(server, "cloudPostgresqlServerRole", "codeName"), api.Str(server, "cloudPostgresqlServerInstanceNo"))
	if len(items) == 0 {
		fmt.Fprintln(w, "(로그 파일 없음)")
		return
	}
	for _, l := range items {
		fmt.Fprintf(w, "%s size=%s modified=%s\n", api.Str(l, "fileName"), size(l, "fileSize"), api.Str(l, "fileDate"))
	}
}

func renderPGTargetVPCs(w io.Writer, items []map[string]any, region string) {
	if len(items) == 0 {
		fmt.Fprintf(w, "(region %s 에 쓸 수 있는 VPC 없음)\n", region)
		return
	}
	for _, v := range items {
		fmt.Fprintf(w, "%s vpcNo=%s %s created=%s\n",
			api.Str(v, "vpcName"), api.Str(v, "vpcNo"), api.Str(v, "ipv4Cidr"), api.Str(v, "createdDate"))
	}
}

func renderPGTargetSubnets(w io.Writer, items []map[string]any) {
	if len(items) == 0 {
		fmt.Fprintln(w, "(쓸 수 있는 subnet 없음)")
		return
	}
	for _, s := range items {
		fmt.Fprintf(w, "%s subnetNo=%s %s %s public=%s\n",
			api.Str(s, "subnetName"), api.Str(s, "subnetNo"), api.Str(s, "zoneCode"), api.Str(s, "subnet"),
			yn(api.Bool(s, "isPublic")))
	}
}

// 버킷 필드는 문서의 필드 표가 bucket, 구문·예시가 bucketName 이다. 실물은 bucketName 이다.
func renderPGBuckets(w io.Writer, items []map[string]any) {
	if len(items) == 0 {
		fmt.Fprintln(w, "(버킷 없음)")
		return
	}
	for _, b := range items {
		fmt.Fprintln(w, api.Str(b, "bucketName"))
	}
}

func renderPGList(w io.Writer, items []map[string]any, region string) {
	if len(items) == 0 {
		fmt.Fprintf(w, "(region %s 에 PostgreSQL 인스턴스 없음)\n", region)
		return
	}
	for _, i := range items {
		// 목록 원소에는 엔진 버전이 없다 — 상세 조회에만 온다.
		fmt.Fprintf(w, "%s [%s] ha=%s multiZone=%s servers=%d instanceNo=%s\n",
			api.Str(i, "cloudPostgresqlServiceName"), api.Str(i, "cloudPostgresqlInstanceStatusName"),
			yn(api.Bool(i, "isHa")), yn(api.Bool(i, "isMultiZone")),
			len(api.Objs(i, "cloudPostgresqlServerInstanceList")), api.Str(i, "cloudPostgresqlInstanceNo"))
	}
}

func renderPGInstance(w io.Writer, i map[string]any) {
	r := rows{w: w, width: 14}
	backup := "N"
	if api.Bool(i, "isBackup") {
		backup = fmt.Sprintf("Y retention=%sd time=%s", api.Str(i, "backupFileRetentionPeriod"), dash(i, "backupTime"))
	}

	r.put("name", api.Str(i, "cloudPostgresqlServiceName"))
	r.put("instanceNo", api.Str(i, "cloudPostgresqlInstanceNo"))
	r.putf("status", "%s (op %s)", api.Str(i, "cloudPostgresqlInstanceStatusName"), api.Str(i, "cloudPostgresqlInstanceOperation", "code"))
	r.put("engine", dash(i, "engineVersion"))
	r.put("image", dash(i, "cloudPostgresqlImageProductCode"))
	r.put("generation", dash(i, "generationCode"))
	r.put("port", dash(i, "cloudPostgresqlPort"))
	r.putf("ha", "%s multiZone=%s", yn(api.Bool(i, "isHa")), yn(api.Bool(i, "isMultiZone")))
	r.put("backup", backup)
	r.put("acg", joinOrDash(api.StrList(i, "accessControlGroupNoList")))
	r.put("created", api.Str(i, "createDate"))
	for _, cfg := range api.StrList(i, "cloudPostgresqlConfigList") {
		r.put("config", cfg)
	}
	for _, s := range api.Objs(i, "cloudPostgresqlServerInstanceList") {
		r.putf("server", "%s %s [%s] zone=%s %s",
			api.Str(s, "cloudPostgresqlServerRole", "codeName"), api.Str(s, "cloudPostgresqlServerName"),
			api.Str(s, "cloudPostgresqlServerInstanceStatusName"), api.Str(s, "zoneCode"), dash(s, "privateDomain"))
		fmt.Fprintf(w, "%*s  spec=%s vcpu=%s mem=%s storage=%s/%s encrypted=%s serverNo=%s\n", r.width, "",
			dash(s, "cloudPostgresqlProductCode"), api.Str(s, "cpuCount"), size(s, "memorySize"),
			size(s, "usedDataStorageSize"), size(s, "dataStorageSize"),
			yn(api.Bool(s, "isStorageEncryption")), api.Str(s, "cloudPostgresqlServerInstanceNo"))
	}
}

func renderPGBackups(w io.Writer, items []map[string]any) {
	if len(items) == 0 {
		fmt.Fprintln(w, "(백업 없음)")
		return
	}
	for _, b := range items {
		fmt.Fprintf(w, "%s %s retention=%sd files=%s size=%s last=%s instanceNo=%s\n",
			api.Str(b, "cloudPostgresqlServiceName"), api.Str(b, "backupType"), api.Str(b, "backupRetention"),
			api.Str(b, "backupFileStorageCount"), size(b, "backupSize"), dash(b, "lastBackupDate"),
			api.Str(b, "cloudPostgresqlInstanceNo"))
	}
}

func renderPGBackupFiles(w io.Writer, items []map[string]any) {
	if len(items) == 0 {
		fmt.Fprintln(w, "(백업 파일 없음)")
		return
	}
	for _, b := range items {
		fmt.Fprintf(w, "%s %s..%s size=%s wal=%s\n",
			api.Str(b, "fileName"), api.Str(b, "startTime"), api.Str(b, "endTime"),
			size(b, "backupSize"), size(b, "archivedWalFileSize"))
	}
}

func renderPGDatabases(w io.Writer, items []map[string]any) {
	if len(items) == 0 {
		fmt.Fprintln(w, "(데이터베이스 없음)")
		return
	}
	for _, d := range items {
		fmt.Fprintf(w, "%s owner=%s\n", api.Str(d, "databaseName"), api.Str(d, "owner"))
	}
}

func renderPGUsers(w io.Writer, items []map[string]any) {
	if len(items) == 0 {
		fmt.Fprintln(w, "(사용자 없음)")
		return
	}
	for _, u := range items {
		fmt.Fprintf(w, "%s cidr=%s replication=%s\n",
			api.Str(u, "userName"), api.Str(u, "clientCidr"), yn(api.Bool(u, "isReplicationRole")))
	}
}

// 이미지 상품 코드는 엔진 버전마다 같은 값이 반복된다. 버전은 문서의 Product 타입에 없는
// engineVersionCode 로 온다.
func renderPGVersions(w io.Writer, items []map[string]any) {
	for _, p := range items {
		fmt.Fprintf(w, "%-8s %s %s  %s\n", api.Str(p, "engineVersionCode"), api.Str(p, "generationCode"),
			api.Str(p, "productCode"), api.Str(p, "productDescription"))
	}
}

func renderPGSpecs(w io.Writer, items []map[string]any) {
	for _, p := range items {
		fmt.Fprintf(w, "%s  %s vcpu=%s mem=%s\n",
			api.Str(p, "productCode"), api.Str(p, "productType", "code"), api.Str(p, "cpuCount"), size(p, "memorySize"))
	}
}

// size 는 바이트 필드를 GB·MB·KB 중 1 이상이 되는 가장 큰 단위로 낸다. 누락·null 은 '-' 다.
func size(m map[string]any, path ...string) string {
	n, err := strconv.ParseFloat(api.Str(m, path...), 64)
	if err != nil {
		return "-"
	}
	for _, u := range []struct {
		name string
		div  float64
	}{{"GB", 1 << 30}, {"MB", 1 << 20}, {"KB", 1 << 10}} {
		if n >= u.div {
			return strconv.FormatFloat(math.Round(n/u.div*10)/10, 'f', -1, 64) + u.name
		}
	}
	return strconv.FormatFloat(n, 'f', -1, 64) + "B"
}
