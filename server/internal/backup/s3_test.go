package backup

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	s3Access = "TESTACCESS"
	s3Secret = "test-secret-key-of-the-fake"
)

// fakeS3 is a storage as this package uses one: it checks each signature and
// each body, keeps objects and parts.
type fakeS3 struct {
	*httptest.Server
	mu      sync.Mutex
	objects map[string][]byte
	uploads map[string]map[int][]byte
	fail    func(r *http.Request) int // a status to answer instead
	badDone bool                      // the end of an upload answers 200 with an error
	calls   []string
}

func newFakeS3(t *testing.T) *fakeS3 {
	f := &fakeS3{objects: map[string][]byte{}, uploads: map[string]map[int][]byte{}}
	f.Server = httptest.NewServer(f)
	t.Cleanup(f.Close)
	pause, single, part := s3Pause, singlePut, partSize
	s3Pause = time.Millisecond
	t.Cleanup(func() { s3Pause, singlePut, partSize = pause, single, part })
	return f
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, err := io.ReadAll(r.Body)
	f.calls = append(f.calls, r.Method+" "+r.URL.RequestURI())
	refuse := func(status int, code string) {
		w.WriteHeader(status)
		fmt.Fprintf(w, `<Error><Code>%s</Code><Message>no</Message></Error>`, code)
	}
	if err != nil {
		return
	}
	if f.fail != nil {
		if st := f.fail(r); st != 0 {
			refuse(st, "Failure")
			return
		}
	}
	// The same signature, made from what arrived.
	sum := sha256.Sum256(body)
	at, _ := time.Parse("20060102T150405Z", r.Header.Get("X-Amz-Date"))
	again := &http.Request{Method: r.Method, URL: &url.URL{Host: r.Host, Path: r.URL.Path, RawPath: r.URL.RawPath, RawQuery: r.URL.RawQuery}, Header: http.Header{}}
	signV4(again, s3Access, s3Secret, "eu-test-1", hex.EncodeToString(sum[:]), at)
	if again.Header.Get("Authorization") != r.Header.Get("Authorization") {
		refuse(403, "SignatureDoesNotMatch")
		return
	}
	key, inBucket := strings.CutPrefix(r.URL.Path, "/bucket/")
	if !inBucket {
		refuse(404, "NoSuchBucket")
		return
	}
	q := r.URL.Query()
	upload := q.Get("uploadId")
	switch {
	case r.Method == "GET" && key == "":
		var names []string
		for k := range f.objects {
			if strings.HasPrefix(k, q.Get("prefix")) && k > q.Get("continuation-token") {
				names = append(names, k)
			}
		}
		sort.Strings(names)
		more := len(names) > 2 // short pages: the next ones must be asked for
		if more {
			names = names[:2]
		}
		fmt.Fprintf(w, "<ListBucketResult><IsTruncated>%v</IsTruncated>", more)
		if more {
			fmt.Fprintf(w, "<NextContinuationToken>%s</NextContinuationToken>", names[1])
		}
		for _, k := range names {
			fmt.Fprintf(w, "<Contents><Key>%s</Key><Size>%d</Size></Contents>", k, len(f.objects[k]))
		}
		fmt.Fprint(w, "</ListBucketResult>")
	case r.Method == "GET":
		if b, ok := f.objects[key]; ok {
			_, _ = w.Write(b)
		} else {
			refuse(404, "NoSuchKey")
		}
	case r.Method == "POST" && q.Has("uploads"):
		up := fmt.Sprintf("up+%d/=", len(f.calls))
		f.uploads[up] = map[int][]byte{}
		fmt.Fprintf(w, "<InitiateMultipartUploadResult><UploadId>%s</UploadId></InitiateMultipartUploadResult>", up)
	case r.Method == "PUT" && upload != "":
		var n int
		fmt.Sscan(q.Get("partNumber"), &n)
		f.uploads[upload][n] = body
		w.Header().Set("ETag", fmt.Sprintf(`"part-%d"`, n))
	case r.Method == "POST" && upload != "":
		if f.badDone {
			fmt.Fprint(w, "<Error><Code>InternalError</Code></Error>")
			return
		}
		var done struct {
			Part []struct {
				PartNumber int
				ETag       string
			}
		}
		if xml.Unmarshal(body, &done) != nil || len(done.Part) != len(f.uploads[upload]) {
			refuse(400, "MalformedXML")
			return
		}
		var all []byte
		for i, p := range done.Part {
			if p.PartNumber != i+1 || p.ETag != fmt.Sprintf(`"part-%d"`, i+1) {
				refuse(400, "InvalidPart")
				return
			}
			all = append(all, f.uploads[upload][i+1]...)
		}
		f.objects[key] = all
		delete(f.uploads, upload)
		fmt.Fprint(w, "<CompleteMultipartUploadResult/>")
	case r.Method == "DELETE" && upload != "":
		delete(f.uploads, upload)
		w.WriteHeader(204)
	case r.Method == "PUT":
		f.objects[key] = body
	case r.Method == "DELETE":
		delete(f.objects, key)
		w.WriteHeader(204)
	default:
		refuse(405, "MethodNotAllowed")
	}
}

func (f *fakeS3) config() S3Config {
	return S3Config{Endpoint: f.URL, Region: "eu-test-1", Bucket: "bucket", Prefix: "home/pf", AccessKey: s3Access}
}

func (f *fakeS3) target(t *testing.T) *S3 {
	t.Helper()
	s, err := NewS3(f.config(), s3Secret)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestS3KeepsListsAndGives(t *testing.T) {
	f := newFakeS3(t)
	singlePut, partSize = 10, 4
	s := f.target(t)
	ctx := t.Context()
	if err := s.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	if len(f.objects) != 0 {
		t.Fatalf("the trial leaves %v", f.objects)
	}
	now := time.Date(2026, 12, 1, 4, 0, 0, 0, time.UTC)
	for i, content := range []string{"short", "a longer one, by parts", "exactly 12 b", "x", "y"} {
		a := archive(t, "aaaaaaaa", now.AddDate(0, 0, i), content)
		if err := s.Put(ctx, a); err != nil {
			t.Fatalf("%q: %v", content, err)
		}
		r, err := s.Get(ctx, a.Name)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r)
		r.Close()
		if string(b) != content {
			t.Fatalf("%q came back as %q", content, b)
		}
	}
	if len(f.uploads) != 0 {
		t.Fatal("an upload stays open")
	}
	f.objects["home/pf/notes.txt"] = []byte("not ours")
	list, err := s.List(ctx, ServerPrefix("aaaaaaaa"))
	if err != nil || len(list) != 5 || list[0].Size != 5 {
		t.Fatalf("list: %v %v", list, err)
	}
	if err := s.Remove(ctx, list[0].Name); err != nil || len(f.objects) != 5 {
		t.Fatalf("remove: %v, %d objects", err, len(f.objects))
	}
	if err := s.Remove(ctx, "notes.txt"); err == nil {
		t.Fatal("a file that is not a backup was removed")
	}
}

func TestS3Failures(t *testing.T) {
	f := newFakeS3(t)
	singlePut, partSize = 10, 4
	ctx := t.Context()
	s := f.target(t)
	a := archive(t, "aaaaaaaa", time.Now(), "a longer one, by parts")

	// One failure on the way is made up for.
	once := true
	f.fail = func(r *http.Request) int {
		if once && r.URL.Query().Get("partNumber") == "2" {
			once = false
			return 503
		}
		return 0
	}
	if err := s.Put(ctx, a); err != nil {
		t.Fatalf("one failure: %v", err)
	}
	clear(f.objects)

	// A lasting one leaves neither an object nor parts.
	f.fail = func(r *http.Request) int {
		if r.URL.Query().Get("partNumber") == "3" {
			return 500
		}
		return 0
	}
	if err := s.Put(ctx, a); err == nil || len(f.objects) != 0 || len(f.uploads) != 0 {
		t.Fatalf("lasting failure: %v, objects %d, uploads %d", err, len(f.objects), len(f.uploads))
	}
	f.fail, f.badDone = nil, true
	if err := s.Put(ctx, a); err == nil || len(f.objects) != 0 || len(f.uploads) != 0 {
		t.Fatalf("error under a 200: %v", err)
	}

	bad, _ := NewS3(f.config(), "another secret")
	if err := bad.Prepare(ctx); ReasonOf(err, "") != S3Denied {
		t.Fatalf("wrong secret: %v", err)
	}
	cfg := f.config()
	cfg.Bucket = "elsewhere"
	none, _ := NewS3(cfg, s3Secret)
	if err := none.Prepare(ctx); ReasonOf(err, "") != S3NoBucket {
		t.Fatalf("no bucket: %v", err)
	}
	f.Close()
	if err := s.Prepare(ctx); ReasonOf(err, "") != S3Unreachable {
		t.Fatalf("no storage: %v", err)
	}
	for _, e := range []string{"", "ftp://x", "https://user:pw@x", "https://x/bucket", "https://x?a=b"} {
		cfg.Endpoint = e
		if _, err := cfg.Check(); ReasonOf(err, "") != S3Invalid {
			t.Errorf("%q accepted", e)
		}
	}
}

// The examples of Amazon's documentation for signature version 4.
func TestSignatureOfTheDocumentation(t *testing.T) {
	at := time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct{ url, rng, want string }{
		{"https://examplebucket.s3.amazonaws.com/test.txt", "bytes=0-9", "f0e8bdb87c964420e857bd35b5d6ed310bd44f0170aba48dd91039c6036bdb41"},
		{"https://examplebucket.s3.amazonaws.com/?max-keys=2&prefix=J", "", "34b48302e7b5fa45bde8084f4b7868a86f0a534bc59db6670ed5711ef69dc6f7"},
	} {
		r, _ := http.NewRequest("GET", c.url, nil)
		if c.rng != "" {
			r.Header.Set("Range", c.rng)
		}
		signV4(r, "AKIAIOSFODNN7EXAMPLE", "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", "us-east-1", emptySHA256, at)
		if got := r.Header.Get("Authorization"); !strings.HasSuffix(got, "Signature="+c.want) {
			t.Errorf("%s: %s", c.url, got)
		}
	}
}
