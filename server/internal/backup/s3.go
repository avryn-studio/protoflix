package backup

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/platform/outbound"
)

// S3Config is a bucket of an S3-compatible storage.
type S3Config struct {
	Endpoint  string `json:"endpoint"` // https://s3.example.com, without the bucket
	Region    string `json:"region"`
	Bucket    string `json:"bucket"`
	Prefix    string `json:"prefix,omitempty"` // a folder of the bucket, without slashes at its ends
	AccessKey string `json:"access_key_id"`
}

const (
	s3MaxResponse = 4 << 20
	s3Tries       = 3
)

// Beyond singlePut, an archive goes by parts of partSize. Variables: tests
// make them small.
var (
	singlePut int64 = 64 << 20
	partSize  int64 = 64 << 20
	s3Pause         = 2 * time.Second
)

var (
	bucketRe = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
	regionRe = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)
	prefixRe = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]*(/[A-Za-z0-9_-][A-Za-z0-9._-]*)*$`)
	accessRe = regexp.MustCompile(`^[\x21-\x7e]{1,256}$`)
)

// Check validates and tidies the configuration.
func (c S3Config) Check() (S3Config, error) {
	c.Endpoint, c.Region, c.Bucket = strings.TrimSpace(c.Endpoint), strings.TrimSpace(c.Region), strings.TrimSpace(c.Bucket)
	c.Prefix, c.AccessKey = strings.Trim(strings.TrimSpace(c.Prefix), "/"), strings.TrimSpace(c.AccessKey)
	if c.Region == "" {
		c.Region = "us-east-1" // what storages without regions expect
	}
	bad := func(what string) (S3Config, error) { return c, fault(S3Invalid, errors.New(what)) }
	u, err := url.Parse(c.Endpoint)
	switch {
	case err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http"):
		return bad("endpoint: an https:// address is expected")
	case u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "":
		return bad("endpoint: the address of the storage alone is expected, without the bucket")
	case !bucketRe.MatchString(c.Bucket) || strings.Contains(c.Bucket, ".."):
		return bad("bucket: not a bucket's name")
	case !regionRe.MatchString(c.Region):
		return bad("region: not a region's name")
	case c.Prefix != "" && (len(c.Prefix) > 200 || !prefixRe.MatchString(c.Prefix)):
		return bad("prefix: letters, digits, dots, dashes and slashes only")
	case !accessRe.MatchString(c.AccessKey):
		return bad("access key: missing")
	}
	c.Endpoint = u.Scheme + "://" + u.Host
	return c, nil
}

// S3 keeps backups in a bucket.
type S3 struct {
	cfg    S3Config
	secret string
	client *outbound.Client
	now    func() time.Time
}

// NewS3 returns the target of a configuration. A plain http:// address is
// reached only on the local network.
func NewS3(cfg S3Config, secret string) (*S3, error) {
	cfg, err := cfg.Check()
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return nil, fault(S3Invalid, errors.New("secret key: missing"))
	}
	plain := strings.HasPrefix(cfg.Endpoint, "http://")
	return &S3{cfg: cfg, secret: secret, now: time.Now, client: outbound.New(outbound.Options{
		AnyHost: true, LocalNetwork: true, OnlyLocal: plain, AllowHTTP: plain,
		NoRedirects: true, Stream: true, Timeout: 2 * time.Minute})}, nil
}

// address gives the URL of a key. Amazon's own storage wants the bucket in the
// host's name; every other takes it in the path.
func (s *S3) address(key string, q url.Values) *url.URL {
	u, _ := url.Parse(s.cfg.Endpoint) // checked
	p := "/" + key
	if strings.HasSuffix(u.Hostname(), ".amazonaws.com") && !strings.Contains(s.cfg.Bucket, ".") {
		u.Host = s.cfg.Bucket + "." + u.Host
	} else {
		p = "/" + s.cfg.Bucket + p
	}
	u.Path, u.RawPath = p, awsEscape(p, false)
	u.RawQuery = awsQuery(q)
	return u
}

func (s *S3) key(name string) string {
	if s.cfg.Prefix == "" {
		return name
	}
	return s.cfg.Prefix + "/" + name
}

const emptySHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

// send makes one signed request. The body is sent as a stream; its SHA-256 is
// signed, so the storage refuses a body altered on the way.
func (s *S3) send(ctx context.Context, method string, u *url.URL, body io.Reader, size int64, sum string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.URL = u
	if size > 0 {
		req.Body, req.ContentLength = io.NopCloser(body), size
	} else {
		sum = emptySHA256
	}
	signV4(req, s.cfg.AccessKey, s.secret, s.cfg.Region, sum, s.now())
	resp, err := s.client.Do(ctx, req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fault(S3Unreachable, err)
	}
	return resp, nil
}

// call makes a request, tried again when the network or the storage fails, and
// returns the whole answer. body gives a fresh reader at each try.
func (s *S3) call(ctx context.Context, method string, u *url.URL, body func() io.Reader, size int64, sum string) (http.Header, []byte, error) {
	for try := 1; ; try++ {
		var rd io.Reader
		if size > 0 {
			rd = body()
		}
		resp, err := s.send(ctx, method, u, rd, size, sum)
		var h http.Header
		var b []byte
		again := err != nil
		if err == nil {
			b, err = io.ReadAll(io.LimitReader(resp.Body, s3MaxResponse))
			resp.Body.Close()
			h = resp.Header
			switch {
			case err != nil:
				err, again = fault(S3Unreachable, err), true
			case resp.StatusCode/100 != 2:
				err = s3Fault(resp.StatusCode, b)
				again = resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests
			}
		}
		if err == nil || !again || try == s3Tries || ctx.Err() != nil {
			return h, b, err
		}
		select {
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		case <-time.After(time.Duration(try) * s3Pause):
		}
	}
}

// s3Fault reads an error's code. The message is the storage's and may repeat
// the request: only the code is kept.
func s3Fault(status int, body []byte) error {
	var e struct{ Code string }
	_ = xml.Unmarshal(body, &e)
	if !regexp.MustCompile(`^[A-Za-z0-9]{1,64}$`).MatchString(e.Code) {
		e.Code = ""
	}
	err := fmt.Errorf("HTTP %d %s", status, e.Code)
	switch {
	case e.Code == "NoSuchBucket":
		return fault(S3NoBucket, err)
	case e.Code == "QuotaExceeded" || status == http.StatusInsufficientStorage:
		return fault(DestinationFull, err)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return fault(S3Denied, err)
	}
	return fault(S3Refused, err)
}

// Prepare writes, lists and removes a small object: the three rights a backup
// needs.
func (s *S3) Prepare(ctx context.Context) error {
	const name = "protoflix-write-test"
	if err := s.putBytes(ctx, name, []byte("ProtoFlix checks that it can write here.\n")); err != nil {
		return err
	}
	if _, err := s.List(ctx, ""); err != nil {
		return err
	}
	return s.remove(ctx, name)
}

func (s *S3) putBytes(ctx context.Context, name string, b []byte) error {
	sum := sha256.Sum256(b)
	_, _, err := s.call(ctx, http.MethodPut, s.address(s.key(name), nil), func() io.Reader { return bytes.NewReader(b) }, int64(len(b)), hex.EncodeToString(sum[:]))
	return err
}

// Put sends the archive, then reads its size back. An object shows only once
// complete, whichever way it goes.
func (s *S3) Put(ctx context.Context, a Archive) error {
	f, err := os.Open(a.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	if a.Size <= singlePut {
		_, _, err = s.call(ctx, http.MethodPut, s.address(s.key(a.Name), nil),
			func() io.Reader { return io.NewSectionReader(f, 0, a.Size) }, a.Size, hex.EncodeToString(a.SHA256[:]))
	} else {
		err = s.putParts(ctx, f, a)
	}
	if err != nil {
		return err
	}
	list, err := s.List(ctx, a.Name)
	if err != nil {
		return err
	}
	if len(list) != 1 || list[0].Size != a.Size {
		_ = s.remove(context.WithoutCancel(ctx), a.Name)
		return fault(VerifyFailed, errors.New("the object kept has not the size sent"))
	}
	return nil
}

type completedPart struct {
	PartNumber int
	ETag       string
}

func (s *S3) putParts(ctx context.Context, f *os.File, a Archive) (err error) {
	key := s.key(a.Name)
	_, b, err := s.call(ctx, http.MethodPost, s.address(key, url.Values{"uploads": {""}}), nil, 0, "")
	if err != nil {
		return err
	}
	var started struct{ UploadId string }
	if xml.Unmarshal(b, &started) != nil || started.UploadId == "" {
		return fault(S3Refused, errors.New("no upload id"))
	}
	defer func() {
		if err != nil { // parts left behind would be paid for
			end, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			defer cancel()
			_, _, _ = s.call(end, http.MethodDelete, s.address(key, url.Values{"uploadId": {started.UploadId}}), nil, 0, "")
		}
	}()
	size := partSize
	for a.Size > size*10_000 { // the most parts a storage takes
		size *= 2
	}
	var done struct {
		XMLName xml.Name        `xml:"CompleteMultipartUpload"`
		Part    []completedPart `xml:"Part"`
	}
	for n, off := 1, int64(0); off < a.Size; n, off = n+1, off+size {
		length := min(size, a.Size-off)
		part := func() io.Reader { return io.NewSectionReader(f, off, length) }
		h := sha256.New()
		if _, err := io.Copy(h, &ctxReader{ctx, part()}); err != nil {
			return err
		}
		q := url.Values{"partNumber": {strconv.Itoa(n)}, "uploadId": {started.UploadId}}
		head, _, err := s.call(ctx, http.MethodPut, s.address(key, q), part, length, hex.EncodeToString(h.Sum(nil)))
		if err != nil {
			return err
		}
		done.Part = append(done.Part, completedPart{n, head.Get("ETag")})
	}
	body, err := xml.Marshal(done)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(body)
	_, b, err = s.call(ctx, http.MethodPost, s.address(key, url.Values{"uploadId": {started.UploadId}}),
		func() io.Reader { return bytes.NewReader(body) }, int64(len(body)), hex.EncodeToString(sum[:]))
	if err != nil {
		return err
	}
	// This answer may say 200 and hold an error.
	var root struct{ XMLName xml.Name }
	if xml.Unmarshal(b, &root) != nil || root.XMLName.Local != "CompleteMultipartUploadResult" {
		return s3Fault(http.StatusOK, b)
	}
	return nil
}

// List reads the bucket under the prefix, page by page.
func (s *S3) List(ctx context.Context, prefix string) ([]Copy, error) {
	var all []Copy
	base := s.key("")
	token := ""
	for range 100 {
		q := url.Values{"list-type": {"2"}, "prefix": {base + prefix}}
		if token != "" {
			q.Set("continuation-token", token)
		}
		u := s.address("", q)
		_, b, err := s.call(ctx, http.MethodGet, u, nil, 0, "")
		if err != nil {
			return nil, err
		}
		var page struct {
			IsTruncated           bool
			NextContinuationToken string
			Contents              []struct {
				Key  string
				Size int64
			}
		}
		if err := xml.Unmarshal(b, &page); err != nil {
			return nil, fault(S3Refused, errors.New("the list is not one"))
		}
		for _, o := range page.Contents {
			all = append(all, Copy{Name: strings.TrimPrefix(o.Key, base), Size: o.Size})
		}
		if !page.IsTruncated || page.NextContinuationToken == "" {
			break
		}
		token = page.NextContinuationToken
	}
	return ours(all, prefix), nil
}

// Remove deletes a backup, and nothing else.
func (s *S3) Remove(ctx context.Context, name string) error {
	if !nameRe.MatchString(name) {
		return fmt.Errorf("%q is not a backup", name)
	}
	return s.remove(ctx, name)
}

func (s *S3) remove(ctx context.Context, name string) error {
	_, _, err := s.call(ctx, http.MethodDelete, s.address(s.key(name), nil), nil, 0, "")
	return err
}

// Get downloads a backup.
func (s *S3) Get(ctx context.Context, name string) (io.ReadCloser, error) {
	if !nameRe.MatchString(name) {
		return nil, fmt.Errorf("%q is not a backup", name)
	}
	resp, err := s.send(ctx, http.MethodGet, s.address(s.key(name), nil), nil, 0, "")
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, s3MaxResponse))
		return nil, s3Fault(resp.StatusCode, b)
	}
	return resp.Body, nil
}

/* ---------- Signature, version 4 ---------- */

// awsEscape percent-encodes as the signature wants: all but unreserved
// characters, and the slashes of a path.
func awsEscape(s string, slash bool) string {
	var b strings.Builder
	for i := range len(s) {
		c := s[i]
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.IndexByte("-_.~", c) >= 0 || c == '/' && !slash {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func awsQuery(q url.Values) string {
	var parts []string
	for k, vs := range q {
		for _, v := range vs {
			parts = append(parts, awsEscape(k, true)+"="+awsEscape(v, true))
		}
	}
	sort.Strings(parts)
	return strings.Join(parts, "&")
}

func mac(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}

// signV4 signs a request: its method, address, host, every header already set,
// the date and the SHA-256 of its body.
func signV4(r *http.Request, access, secret, region, bodySHA256 string, now time.Time) {
	stamp := now.UTC().Format("20060102T150405Z")
	day := stamp[:8]
	r.Header.Set("X-Amz-Date", stamp)
	r.Header.Set("X-Amz-Content-Sha256", bodySHA256)

	headers := map[string]string{"host": r.URL.Host}
	names := []string{"host"}
	for k, v := range r.Header {
		n := strings.ToLower(k)
		names = append(names, n)
		headers[n] = strings.TrimSpace(strings.Join(v, ","))
	}
	sort.Strings(names)
	var canon strings.Builder
	for _, n := range names {
		canon.WriteString(n + ":" + headers[n] + "\n")
	}
	signed := strings.Join(names, ";")
	p := r.URL.EscapedPath()
	if p == "" {
		p = "/"
	}
	request := strings.Join([]string{r.Method, p, awsQuery(r.URL.Query()), canon.String(), signed, bodySHA256}, "\n")
	scope := day + "/" + region + "/s3/aws4_request"
	sum := sha256.Sum256([]byte(request))
	toSign := "AWS4-HMAC-SHA256\n" + stamp + "\n" + scope + "\n" + hex.EncodeToString(sum[:])
	key := mac(mac(mac(mac([]byte("AWS4"+secret), day), region), "s3"), "aws4_request")
	r.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+access+"/"+scope+",SignedHeaders="+signed+",Signature="+hex.EncodeToString(mac(key, toSign)))
}
