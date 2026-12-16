package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sangwoo-kr/ncp-cli/internal/api"
)

func (a *App) objectStorage() (*api.ObjectStorage, error) {
	return api.NewObjectStorage(a.client, a.region)
}

type objectGetResult struct {
	Bucket       string `json:"bucket"`
	Key          string `json:"key"`
	Path         string `json:"path"`
	Bytes        int64  `json:"bytes"`
	ETag         string `json:"etag"`
	ContentType  string `json:"contentType"`
	LastModified string `json:"lastModified"`
}

type objectPutResult struct {
	Bucket      string `json:"bucket"`
	Key         string `json:"key"`
	Bytes       int64  `json:"bytes"`
	ETag        string `json:"etag"`
	ContentType string `json:"contentType"`
}

type objectDeleteResult struct {
	Bucket  string `json:"bucket"`
	Key     string `json:"key"`
	Deleted bool   `json:"deleted"`
}

func newObject(app *App) *cobra.Command {
	withStorage := func(s spec, run func(*cobra.Command, *api.ObjectStorage, []string) error) *cobra.Command {
		return leaf(s, func(c *cobra.Command, args []string) error {
			if err := requireNonEmpty(s, args); err != nil {
				return err
			}
			store, err := app.objectStorage()
			if err != nil {
				return err
			}
			return run(c, store, args)
		})
	}

	return service("object", "Object Storage — 버킷·오브젝트 조회, 업로드·다운로드·삭제 (NCP 문서의 오퍼레이션만 쓴다)",
		withStorage(spec{line: "object buckets", describe: "버킷 목록 — 계정 전체", min: 0, max: 0},
			func(c *cobra.Command, store *api.ObjectStorage, _ []string) error {
				buckets, err := store.Buckets(c.Context())
				if err != nil {
					return err
				}
				return app.emit(c, buckets, func(w io.Writer) { renderObjectBuckets(w, buckets) })
			}),

		withStorage(spec{line: "object ls <bucket> [prefix] [marker]", describe: "prefix 아래 한 단계('/' 기준) — 1000개씩, 다음 페이지는 출력 끝의 marker 로", min: 1, max: 3},
			func(c *cobra.Command, store *api.ObjectStorage, args []string) error {
				d, err := store.List(c.Context(), args[0], arg(args, 1), arg(args, 2))
				if err != nil {
					return err
				}
				return app.emit(c, d, func(w io.Writer) { renderObjectList(w, args[0], arg(args, 1), d) })
			}),

		withStorage(spec{line: "object stat <bucket> <key>", describe: "오브젝트 메타데이터 — 크기·타입·ETag·수정 시각·x-amz-meta-*", min: 2, max: 2},
			func(c *cobra.Command, store *api.ObjectStorage, args []string) error {
				h, err := store.Head(c.Context(), args[0], args[1])
				if err != nil {
					return err
				}
				return app.emit(c, h, func(w io.Writer) { renderObjectStat(w, h) })
			}),

		withStorage(spec{line: "object get <bucket> <key> <path|->", describe: "다운로드 — 디렉터리를 주면 키의 파일 이름으로, '-' 는 stdout (--json 불가)", min: 3, max: 3},
			func(c *cobra.Command, store *api.ObjectStorage, args []string) error {
				bucket, key, dest := args[0], args[1], args[2]
				if dest == "-" {
					if app.JSON {
						return errors.New("'-' 는 오브젝트 원문을 stdout 으로 흘린다 — --json 과 함께 쓸 수 없다")
					}
					_, _, err := store.Get(c.Context(), bucket, key, c.OutOrStdout())
					return err
				}
				res, err := downloadObject(c, store, bucket, key, dest)
				if err != nil {
					return err
				}
				return app.emit(c, res, func(w io.Writer) {
					fmt.Fprintf(w, "다운로드 %s/%s → %s (%s bytes)\n", bucket, key, res.Path, grouped(float64(res.Bytes), 0))
				})
			}),

		withStorage(spec{line: "object put <bucket> <key> <path|->", describe: "업로드 — 같은 키는 덮어쓴다, 단일 요청(멀티파트 미지원), '-' 는 stdin", min: 3, max: 3},
			func(c *cobra.Command, store *api.ObjectStorage, args []string) error {
				bucket, key := args[0], args[1]
				body, size, closeBody, err := openUpload(c, args[2])
				if err != nil {
					return err
				}
				defer closeBody()
				contentType := objectContentType(key)
				etag, err := store.Put(c.Context(), bucket, key, body, size, contentType)
				if err != nil {
					return err
				}
				res := objectPutResult{Bucket: bucket, Key: key, Bytes: size, ETag: etag, ContentType: contentType}
				return app.emit(c, res, func(w io.Writer) {
					fmt.Fprintf(w, "업로드 %s/%s (%s bytes, %s) etag=%s\n", bucket, key, grouped(float64(size), 0), contentType, etag)
				})
			}),

		withStorage(spec{line: "object rm <bucket> <key>", describe: "오브젝트 삭제 — 없는 키는 에러 (S3 는 없는 키에도 성공을 준다)", min: 2, max: 2},
			func(c *cobra.Command, store *api.ObjectStorage, args []string) error {
				if err := store.Delete(c.Context(), args[0], args[1]); err != nil {
					return err
				}
				res := objectDeleteResult{Bucket: args[0], Key: args[1], Deleted: true}
				return app.emit(c, res, func(w io.Writer) { fmt.Fprintf(w, "삭제 %s/%s\n", args[0], args[1]) })
			}),

		withStorage(spec{line: "object acl <bucket> [key]", describe: "ACL — key 를 생략하면 버킷", min: 1, max: 2},
			func(c *cobra.Command, store *api.ObjectStorage, args []string) error {
				d, err := store.ACL(c.Context(), args[0], arg(args, 1))
				if err != nil {
					return err
				}
				return app.emit(c, d, func(w io.Writer) { renderObjectACL(w, d) })
			}),

		withStorage(spec{line: "object cors <bucket>", describe: "버킷 CORS 규칙", min: 1, max: 1},
			func(c *cobra.Command, store *api.ObjectStorage, args []string) error {
				rules, err := store.CORS(c.Context(), args[0])
				if err != nil {
					return err
				}
				return app.emit(c, rules, func(w io.Writer) { renderObjectCORS(w, rules) })
			}),

		withStorage(spec{line: "object uploads <bucket>", describe: "완료되지 않은 멀티파트 업로드 — 남은 파트도 용량을 차지한다", min: 1, max: 1},
			func(c *cobra.Command, store *api.ObjectStorage, args []string) error {
				d, err := store.Uploads(c.Context(), args[0])
				if err != nil {
					return err
				}
				return app.emit(c, d, func(w io.Writer) { renderObjectUploads(w, d) })
			}),
	)
}

// downloadObject 는 같은 디렉터리의 임시 파일에 받은 뒤 이름을 바꾼다. 중간에 끊기면 대상
// 파일이 반쯤 쓰인 채 남지 않는다.
func downloadObject(c *cobra.Command, store *api.ObjectStorage, bucket, key, dest string) (objectGetResult, error) {
	if st, err := os.Stat(dest); err == nil && st.IsDir() {
		name := path.Base(key)
		if name == "/" || name == "." || strings.HasSuffix(key, "/") {
			return objectGetResult{}, fmt.Errorf("키 '%s' 에서 파일 이름을 정할 수 없다 — 파일 경로를 준다", key)
		}
		dest = filepath.Join(dest, name)
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".ncp-object-*")
	if err != nil {
		return objectGetResult{}, err
	}
	defer os.Remove(tmp.Name())

	h, n, err := store.Get(c.Context(), bucket, key, tmp)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return objectGetResult{}, err
	}
	if err := os.Rename(tmp.Name(), dest); err != nil {
		return objectGetResult{}, err
	}
	return objectGetResult{
		Bucket: bucket, Key: key, Path: dest, Bytes: n,
		ETag:        strings.Trim(api.Str(h, "etag"), `"`),
		ContentType: api.Str(h, "content-type"), LastModified: api.Str(h, "last-modified"),
	}, nil
}

// openUpload 는 크기를 먼저 안다 — 단일 PUT 은 Content-Length 가 필수이고, 모르면 net/http 가
// chunked 로 보내 NCP 가 거부한다. stdin 은 그래서 메모리에 다 읽는다.
func openUpload(c *cobra.Command, src string) (io.Reader, int64, func(), error) {
	if src == "-" {
		if f, ok := c.InOrStdin().(*os.File); ok {
			if st, err := f.Stat(); err == nil && st.Mode()&os.ModeCharDevice != 0 {
				return nil, 0, nil, errors.New("stdin 이 터미널이다 — '-' 는 파이프나 리다이렉트로 내용을 받는다")
			}
		}
		b, err := io.ReadAll(c.InOrStdin())
		if err != nil {
			return nil, 0, nil, err
		}
		return bytes.NewReader(b), int64(len(b)), func() {}, nil
	}
	f, err := os.Open(src)
	if err != nil {
		return nil, 0, nil, err
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		f.Close()
		return nil, 0, nil, fmt.Errorf("'%s' 는 일반 파일이 아니다", src)
	}
	return f, st.Size(), func() { f.Close() }, nil
}

// objectContentType 은 키의 확장자로 정한다. 정하지 않으면 NCP 가 binary/octet-stream 으로
// 저장해 웹으로 서빙할 때 다운로드로 떨어진다.
func objectContentType(key string) string {
	if t := mime.TypeByExtension(path.Ext(key)); t != "" {
		return t
	}
	return "application/octet-stream"
}

func renderObjectBuckets(w io.Writer, buckets []map[string]any) {
	if len(buckets) == 0 {
		fmt.Fprintln(w, "(버킷 없음)")
		return
	}
	for _, b := range buckets {
		fmt.Fprintf(w, "%-24s %s\n", api.Str(b, "CreationDate"), api.Str(b, "Name"))
	}
}

func renderObjectList(w io.Writer, bucket, prefix string, d map[string]any) {
	prefixes, contents := api.Objs(d, "CommonPrefixes"), api.Objs(d, "Contents")
	if len(prefixes) == 0 && len(contents) == 0 {
		fmt.Fprintln(w, "(오브젝트 없음)")
		return
	}
	for _, p := range prefixes {
		fmt.Fprintf(w, "%-24s %14s  %s\n", "", "PRE", printable(api.Str(p, "Prefix")))
	}
	for _, o := range contents {
		size, _ := strconv.ParseFloat(api.Str(o, "Size"), 64)
		fmt.Fprintf(w, "%-24s %14s  %s\n", api.Str(o, "LastModified"), grouped(size, 0), printable(api.Str(o, "Key")))
	}
	if api.Str(d, "IsTruncated") == "true" {
		fmt.Fprintf(w, "(%d개까지 — 다음 페이지: ncp object ls %s %s %s)\n", api.ObjectListPage,
			shellQuote(bucket), shellQuote(prefix), shellQuote(api.Str(d, "NextMarker")))
	}
}

func renderObjectStat(w io.Writer, h map[string]any) {
	r := rows{w: w, width: 14}
	size, _ := strconv.ParseFloat(api.Str(h, "content-length"), 64)
	r.putf("size", "%s bytes", grouped(size, 0))
	r.put("type", api.Str(h, "content-type"))
	r.put("etag", strings.Trim(api.Str(h, "etag"), `"`))
	r.put("lastModified", api.Str(h, "last-modified"))
	var meta []string
	for k := range h {
		if strings.HasPrefix(k, "x-amz-meta-") {
			meta = append(meta, k)
		}
	}
	slices.Sort(meta)
	for _, k := range meta {
		r.put("meta", strings.TrimPrefix(k, "x-amz-meta-")+"="+printable(api.Str(h, k)))
	}
}

func renderObjectACL(w io.Writer, d map[string]any) {
	fmt.Fprintf(w, "owner  %s\n", api.Str(d, "Owner", "ID"))
	for _, g := range api.Objs(d, "AccessControlList", "Grant") {
		grantee := api.Obj(g, "Grantee")
		who := api.Str(grantee, "ID")
		if uri := api.Str(grantee, "URI"); uri != "" {
			who = uri
		}
		fmt.Fprintf(w, "%-13s %-14s %s\n", api.Str(g, "Permission"), api.Str(grantee, "@type"), who)
	}
}

func renderObjectCORS(w io.Writer, rules []map[string]any) {
	if len(rules) == 0 {
		fmt.Fprintln(w, "(CORS 규칙 없음)")
		return
	}
	for _, r := range rules {
		line := fmt.Sprintf("origins=%s methods=%s", strings.Join(api.StrList(r, "AllowedOrigin"), ","),
			strings.Join(api.StrList(r, "AllowedMethod"), ","))
		if h := api.StrList(r, "AllowedHeader"); len(h) > 0 {
			line += " headers=" + strings.Join(h, ",")
		}
		if h := api.StrList(r, "ExposeHeader"); len(h) > 0 {
			line += " expose=" + strings.Join(h, ",")
		}
		if m := api.Str(r, "MaxAgeSeconds"); m != "" {
			line += " maxAge=" + m
		}
		fmt.Fprintln(w, line)
	}
}

func renderObjectUploads(w io.Writer, d map[string]any) {
	uploads := api.Objs(d, "Upload")
	if len(uploads) == 0 {
		fmt.Fprintln(w, "(진행 중인 멀티파트 업로드 없음)")
		return
	}
	for _, u := range uploads {
		fmt.Fprintf(w, "%-24s %s  uploadId=%s\n", api.Str(u, "Initiated"), printable(api.Str(u, "Key")), api.Str(u, "UploadId"))
	}
	if api.Str(d, "IsTruncated") == "true" {
		fmt.Fprintf(w, "(%d건까지만 표시)\n", len(uploads))
	}
}

var shellSafe = regexp.MustCompile(`^[A-Za-z0-9._/:=@%+-]+$`)

// shellQuote 는 다음 페이지 안내를 그대로 복사해 붙여도 되게 한다. 빈 prefix 도 빈 따옴표 쌍으로
// 자리를 지켜야 marker 가 prefix 자리로 밀리지 않는다.
func shellQuote(s string) string {
	if shellSafe.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
