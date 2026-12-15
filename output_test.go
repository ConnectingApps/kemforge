package main

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fakeResponse(body string, hdr http.Header) *http.Response {
	if hdr == nil {
		hdr = http.Header{}
	}
	return &http.Response{
		Status: "200 OK", StatusCode: 200, ProtoMajor: 1, ProtoMinor: 1,
		Header: hdr, Body: io.NopCloser(strings.NewReader(body)),
	}
}

func fakeRequest(rawURL string) *http.Request {
	req, _ := http.NewRequest("GET", rawURL, nil)
	req.Header.Set("User-Agent", "kemforge/1.0")
	return req
}

func TestWriteResponseStdout(t *testing.T) {
	out := captureStdout(t, func() {
		WriteResponse(fakeResponse("hello", nil), fakeRequest("http://e/"), Options{}, time.Now())
	})
	if out != "hello" {
		t.Errorf("got %q", out)
	}
}

func TestWriteResponseIncludeAndHead(t *testing.T) {
	hdr := http.Header{"X-Test": {"1"}}
	out := captureStdout(t, func() {
		WriteResponse(fakeResponse("body", hdr), fakeRequest("http://e/"), Options{IncludeHdr: true}, time.Now())
	})
	if !strings.HasPrefix(out, "HTTP/1.1 200 OK\r\n") || !strings.Contains(out, "X-Test: 1\r\n\r\nbody") {
		t.Errorf("-i: %q", out)
	}
	out = captureStdout(t, func() {
		WriteResponse(fakeResponse("body", hdr), fakeRequest("http://e/"), Options{HeadReq: true}, time.Now())
	})
	if !strings.Contains(out, "X-Test: 1") || strings.Contains(out, "body") {
		t.Errorf("-I: %q", out)
	}
}

func TestWriteResponseOutputFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "out.txt")
	WriteResponse(fakeResponse("content", nil), fakeRequest("http://e/"), Options{OutputFile: p}, time.Now())
	if got := readFile(t, p); got != "content" {
		t.Errorf("-o: %q", got)
	}
	// A second write truncates.
	WriteResponse(fakeResponse("new", nil), fakeRequest("http://e/"), Options{OutputFile: p}, time.Now())
	if got := readFile(t, p); got != "new" {
		t.Errorf("-o truncate: %q", got)
	}
	// Resume appends.
	WriteResponse(fakeResponse("+more", nil), fakeRequest("http://e/"), Options{OutputFile: p, AutoResume: true}, time.Now())
	if got := readFile(t, p); got != "new+more" {
		t.Errorf("-C - append: %q", got)
	}
}

func TestWriteResponseDevNull(t *testing.T) {
	for _, name := range []string{"/dev/null", "NUL"} {
		out := captureStdout(t, func() {
			WriteResponse(fakeResponse("x", nil), fakeRequest("http://e/"), Options{OutputFile: name}, time.Now())
		})
		if out != "" {
			t.Errorf("%s: output leaked to stdout: %q", name, out)
		}
	}
}

func TestWriteResponseRemoteName(t *testing.T) {
	cases := []struct {
		name, url string
		hdr       http.Header
		opts      Options
		want      string
	}{
		{"-O uses URL path", "http://e/dir/file.tar.gz?x=1", nil, Options{RemoteOut: true}, "file.tar.gz"},
		{"-O root is index.html", "http://e/", nil, Options{RemoteOut: true}, "index.html"},
		{"-OJ uses header", "http://e/dl", http.Header{"Content-Disposition": {`attachment; filename="report.pdf"`}}, Options{RemoteOut: true, RemoteHeaderName: true}, "report.pdf"},
		{"-OJ without header falls back", "http://e/dl", nil, Options{RemoteOut: true, RemoteHeaderName: true}, "dl"},
		{"-O ignores header without -J", "http://e/dl", http.Header{"Content-Disposition": {`attachment; filename="x"`}}, Options{RemoteOut: true}, "dl"},
	}
	for _, c := range cases {
		dir := t.TempDir()
		t.Chdir(dir)
		WriteResponse(fakeResponse("data", c.hdr), fakeRequest(c.url), c.opts, time.Now())
		if got := readFile(t, filepath.Join(dir, c.want)); got != "data" {
			t.Errorf("%s: %q", c.name, got)
		}
	}
}

func TestWriteResponseOutputDirAndCreateDirs(t *testing.T) {
	root := t.TempDir()
	opts := Options{OutputFile: "f.txt", OutputDir: filepath.Join(root, "a", "b"), CreateDirs: true}
	WriteResponse(fakeResponse("nested", nil), fakeRequest("http://e/"), opts, time.Now())
	if got := readFile(t, filepath.Join(root, "a", "b", "f.txt")); got != "nested" {
		t.Errorf("got %q", got)
	}
}

func TestWriteResponseRemoteTime(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	lm := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	hdr := http.Header{"Last-Modified": {lm.Format(http.TimeFormat)}}
	WriteResponse(fakeResponse("x", hdr), fakeRequest("http://e/"), Options{OutputFile: p, RemoteTime: true}, time.Now())
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(lm) {
		t.Errorf("mtime %v, want %v", info.ModTime(), lm)
	}
}

func TestWriteResponseCompressed(t *testing.T) {
	var gz bytes.Buffer
	gw := gzip.NewWriter(&gz)
	_, _ = gw.Write([]byte("gzipped"))
	_ = gw.Close()
	var zl bytes.Buffer
	zw := zlib.NewWriter(&zl)
	_, _ = zw.Write([]byte("deflated"))
	_ = zw.Close()

	cases := []struct{ enc, body, want string }{
		{"gzip", gz.String(), "gzipped"},
		{"deflate", zl.String(), "deflated"},
		{"identity", "plain", "plain"},
	}
	for _, c := range cases {
		hdr := http.Header{"Content-Encoding": {c.enc}}
		out := captureStdout(t, func() {
			WriteResponse(fakeResponse(c.body, hdr), fakeRequest("http://e/"), Options{Compressed: true}, time.Now())
		})
		if out != c.want {
			t.Errorf("%s: got %q", c.enc, out)
		}
	}
	// Without --compressed the body is passed through untouched.
	out := captureStdout(t, func() {
		WriteResponse(fakeResponse(gz.String(), http.Header{"Content-Encoding": {"gzip"}}), fakeRequest("http://e/"), Options{}, time.Now())
	})
	if out != gz.String() {
		t.Error("body should not be decoded without --compressed")
	}
}

func TestWriteResponseWriteOut(t *testing.T) {
	hdr := http.Header{"Content-Type": {"text/html"}}
	opts := Options{OutputFile: "/dev/null", WriteOut: `%{http_code} %{size_download} %{url_effective} %{content_type} %{remote_ip}\n`}
	out := captureStdout(t, func() {
		WriteResponse(fakeResponse("12345", hdr), fakeRequest("http://host.example/p"), opts, time.Now())
	})
	if out != "200 5 http://host.example/p text/html host.example\n" {
		t.Errorf("got %q", out)
	}
	out = captureStdout(t, func() {
		WriteResponse(fakeResponse("", nil), fakeRequest("http://e/"), Options{OutputFile: "/dev/null", WriteOut: "%{time_total}"}, time.Now())
	})
	if !strings.Contains(out, ".") {
		t.Errorf("time_total: %q", out)
	}
}

func TestWriteResponseDumpHeaderAndTrace(t *testing.T) {
	dir := t.TempDir()
	dump := filepath.Join(dir, "headers")
	trace := filepath.Join(dir, "trace")
	hdr := http.Header{"X-Resp": {"r"}}
	req := fakeRequest("http://e/path")
	opts := Options{OutputFile: "/dev/null", DumpHeader: dump, TraceAscii: trace}
	WriteResponse(fakeResponse("b", hdr), req, opts, time.Now())

	if got := readFile(t, dump); !strings.HasPrefix(got, "HTTP/1.1 200 OK\r\n") || !strings.Contains(got, "X-Resp: r\r\n") {
		t.Errorf("dump header: %q", got)
	}
	got := readFile(t, trace)
	for _, want := range []string{"== Info: Connected to e", "> GET /path HTTP/1.1", "> User-Agent: kemforge/1.0", "< HTTP/1.1 200 OK", "< X-Resp: r"} {
		if !strings.Contains(got, want) {
			t.Errorf("trace missing %q in:\n%s", want, got)
		}
	}
}

func TestWriteResponseMaxFileSizeUnderLimit(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	WriteResponse(fakeResponse("small", nil), fakeRequest("http://e/"), Options{OutputFile: p, MaxFileSize: 100}, time.Now())
	if got := readFile(t, p); got != "small" {
		t.Errorf("got %q", got)
	}
}

func TestCountingWriter(t *testing.T) {
	var buf bytes.Buffer
	cw := &countingWriter{w: &buf, limit: 5}
	n, err := cw.Write([]byte("abc"))
	if n != 3 || err != nil {
		t.Fatalf("first write: %d %v", n, err)
	}
	n, err = cw.Write([]byte("defgh"))
	if n != 2 || err != io.EOF || buf.String() != "abcde" {
		t.Fatalf("second write: %d %v %q", n, err, buf.String())
	}
	if n, err = cw.Write([]byte("x")); n != 0 || err != io.EOF {
		t.Fatalf("over limit: %d %v", n, err)
	}
}

func TestRateLimitedReader(t *testing.T) {
	r := &rateLimitedReader{r: strings.NewReader(strings.Repeat("x", 100)), bytesPerSec: 1000}
	start := time.Now()
	b, _ := io.ReadAll(r)
	if len(b) != 100 {
		t.Fatalf("read %d bytes", len(b))
	}
	if el := time.Since(start); el < 90*time.Millisecond {
		t.Errorf("100 bytes at 1000 B/s took only %v", el)
	}
}

type slowReader struct{ n int }

func (s *slowReader) Read(p []byte) (int, error) {
	time.Sleep(20 * time.Millisecond)
	if s.n == 0 {
		return 0, io.EOF
	}
	s.n--
	p[0] = 'x'
	return 1, nil
}

func TestSpeedLimitedReader(t *testing.T) {
	// Too slow: about 50 B/s against a 1000 B/s minimum over 0.05s.
	r := &speedLimitedReader{r: &slowReader{n: 100}, limit: 1000, time: 0.05}
	if _, err := io.ReadAll(r); err == nil || err.Error() != "speed limit exceeded" {
		t.Errorf("expected speed limit error, got %v", err)
	}
	// Fast enough.
	r = &speedLimitedReader{r: strings.NewReader(strings.Repeat("x", 1000)), limit: 1, time: 0}
	if b, err := io.ReadAll(r); err != nil || len(b) != 1000 {
		t.Errorf("fast reader: %d %v", len(b), err)
	}
}

func TestLogVerbose(t *testing.T) {
	r, w, _ := os.Pipe()
	old := os.Stderr
	os.Stderr = w
	req := fakeRequest("http://e/x?y=1")
	LogVerboseRequest(req, "GET")
	LogVerboseResponse(fakeResponse("", http.Header{"X-A": {"1"}}))
	os.Stderr = old
	_ = w.Close()
	b, _ := io.ReadAll(r)
	got := string(b)
	for _, want := range []string{"> GET /x?y=1 HTTP/1.1\r\n", "> Host: e\r\n", "> User-Agent: kemforge/1.0\r\n", "< HTTP/1.1 200 OK\r\n", "< X-A: 1\r\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
}
