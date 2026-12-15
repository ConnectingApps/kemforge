package main

import (
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func reqBody(t *testing.T, opts Options) (string, string) {
	t.Helper()
	r, ct := buildRequestBody(opts)
	if r == nil {
		return "", ct
	}
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(b), ct
}

func basicAuth(user, pass string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
}

func TestNewHTTPRequestMethod(t *testing.T) {
	cases := []struct {
		name string
		opts Options
		want string
	}{
		{"default GET", Options{}, "GET"},
		{"-I is HEAD", Options{HeadReq: true}, "HEAD"},
		{"-d is POST", Options{DataArgs: []string{"a=1"}}, "POST"},
		{"--data-binary is POST", Options{DataBinary: []string{"a"}}, "POST"},
		{"--data-raw is POST", Options{DataRaw: []string{"a"}}, "POST"},
		{"-F is POST", Options{FormArgs: []string{"a=1"}}, "POST"},
		{"--form-string is POST", Options{FormStringArgs: []string{"a=1"}}, "POST"},
		{"--json is POST", Options{JSONData: "{}"}, "POST"},
		{"-T is PUT", Options{UploadFile: writeTemp(t, "up", "x")}, "PUT"},
		{"-G wins over -d", Options{GetMode: true, DataArgs: []string{"a=1"}}, "GET"},
		{"-X wins", Options{Method: "PATCH", DataArgs: []string{"a=1"}}, "PATCH"},
	}
	for _, c := range cases {
		if got := NewHTTPRequest(c.opts, "http://example.com").Method; got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

func TestNewHTTPRequestAddsScheme(t *testing.T) {
	if got := NewHTTPRequest(Options{}, "example.com/x").URL.String(); got != "http://example.com/x" {
		t.Errorf("got %s", got)
	}
}

func TestNewHTTPRequestGetModeQuery(t *testing.T) {
	opts := Options{GetMode: true, URLEncodeArgs: []string{"q=a b"}, DataArgs: []string{"x=1", "flag"}}
	req := NewHTTPRequest(opts, "http://example.com/s?keep=1")
	q := req.URL.Query()
	if q.Get("q") != "a b" || q.Get("x") != "1" || !q.Has("flag") || q.Get("keep") != "1" {
		t.Errorf("query: %s", req.URL.RawQuery)
	}
	if req.Body != nil {
		t.Error("-G must not send a body")
	}
}

func TestNewHTTPRequestHeaders(t *testing.T) {
	opts := Options{
		UserAgent: "ua/1", Referer: "http://ref",
		Headers: []string{"X-Multi: 1", "X-Multi: 2", "User-Agent: custom", "Accept:", "Host: virtual.example", "no-colon"},
	}
	req := NewHTTPRequest(opts, "http://example.com")
	if req.Header.Get("User-Agent") != "custom" {
		t.Errorf("-H User-Agent should override -A: %q", req.Header.Get("User-Agent"))
	}
	if req.Header.Get("Referer") != "http://ref" {
		t.Error("referer not set")
	}
	if _, ok := req.Header["Accept"]; ok {
		t.Error("'Accept:' with empty value should remove the header")
	}
	if got := req.Header.Values("X-Multi"); len(got) != 2 {
		t.Errorf("repeated header should be added twice: %v", got)
	}
	if req.Host != "virtual.example" {
		t.Errorf("Host header should set req.Host: %q", req.Host)
	}
}

func TestNewHTTPRequestAcceptAndContentType(t *testing.T) {
	if got := NewHTTPRequest(Options{}, "http://e").Header.Get("Accept"); got != "*/*" {
		t.Errorf("default accept: %q", got)
	}
	req := NewHTTPRequest(Options{JSONData: `{"a":1}`}, "http://e")
	if req.Header.Get("Accept") != "application/json" || req.Header.Get("Content-Type") != "application/json" {
		t.Errorf("--json headers: %v", req.Header)
	}
	req = NewHTTPRequest(Options{DataArgs: []string{"a=1"}, Headers: []string{"Content-Type: text/plain"}}, "http://e")
	if got := req.Header.Get("Content-Type"); got != "text/plain" {
		t.Errorf("-H Content-Type should override: %q", got)
	}
}

func TestNewHTTPRequestAuth(t *testing.T) {
	cases := []struct {
		name string
		opts Options
		url  string
		want string
	}{
		{"-u user:pass", Options{BasicAuth: "u:p"}, "http://e", basicAuth("u", "p")},
		{"-u user only", Options{BasicAuth: "u"}, "http://e", basicAuth("u", "")},
		{"password with colon", Options{BasicAuth: "u:p:q"}, "http://e", basicAuth("u", "p:q")},
		{"credentials in URL", Options{}, "http://uu:pp@e", basicAuth("uu", "pp")},
		{"--digest leaves it to the transport", Options{BasicAuth: "u:p", DigestAuth: true}, "http://e", ""},
	}
	for _, c := range cases {
		if got := NewHTTPRequest(c.opts, c.url).Header.Get("Authorization"); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestNewHTTPRequestNetrc(t *testing.T) {
	netrc := writeTemp(t, "netrc", "machine other.example login x password y\nmachine example.com\n  login nu\n  password np\n")
	req := NewHTTPRequest(Options{NetrcFile: netrc}, "http://example.com/")
	if got := req.Header.Get("Authorization"); got != basicAuth("nu", "np") {
		t.Errorf("netrc auth: %q", got)
	}
	// -u wins over netrc.
	req = NewHTTPRequest(Options{NetrcFile: netrc, BasicAuth: "u:p"}, "http://example.com/")
	if got := req.Header.Get("Authorization"); got != basicAuth("u", "p") {
		t.Errorf("-u should win over netrc: %q", got)
	}
	// -n reads ~/.netrc.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := os.WriteFile(filepath.Join(home, ".netrc"), []byte("machine example.com login hu password hp"), 0600); err != nil {
		t.Fatal(err)
	}
	req = NewHTTPRequest(Options{Netrc: true}, "http://example.com/")
	if got := req.Header.Get("Authorization"); got != basicAuth("hu", "hp") {
		t.Errorf("-n auth: %q", got)
	}
}

func TestLoadNetrc(t *testing.T) {
	p := writeTemp(t, "netrc", "machine a login ua password pa machine b login ub\nmachine c password pc")
	cases := map[string][2]string{"a": {"ua", "pa"}, "b": {"ub", ""}, "c": {"", "pc"}, "missing": {"", ""}}
	for host, want := range cases {
		u, p2 := loadNetrc(p, host)
		if u != want[0] || p2 != want[1] {
			t.Errorf("%s: got %q/%q, want %v", host, u, p2, want)
		}
	}
	if u, _ := loadNetrc("/nonexistent/netrc", "a"); u != "" {
		t.Error("missing netrc should return nothing")
	}
}

func TestNewHTTPRequestRangeAndConditions(t *testing.T) {
	if got := NewHTTPRequest(Options{RangeHeader: "0-99"}, "http://e").Header.Get("Range"); got != "bytes=0-99" {
		t.Errorf("-r: %q", got)
	}
	if got := NewHTTPRequest(Options{ResumeOffset: 42}, "http://e").Header.Get("Range"); got != "bytes=42-" {
		t.Errorf("-C 42: %q", got)
	}
	partial := writeTemp(t, "partial", "12345")
	if got := NewHTTPRequest(Options{AutoResume: true, OutputFile: partial}, "http://e").Header.Get("Range"); got != "bytes=5-" {
		t.Errorf("-C -: %q", got)
	}
	if got := NewHTTPRequest(Options{AutoResume: true, OutputFile: partial + ".none"}, "http://e").Header.Get("Range"); got != "" {
		t.Errorf("-C - with no file: %q", got)
	}
	date := "Mon, 02 Jan 2006 15:04:05 GMT"
	if got := NewHTTPRequest(Options{TimeCond: date}, "http://e").Header.Get("If-Modified-Since"); got != date {
		t.Errorf("-z: %q", got)
	}
	if got := NewHTTPRequest(Options{Compressed: true}, "http://e").Header.Get("Accept-Encoding"); got != "gzip, deflate" {
		t.Errorf("--compressed: %q", got)
	}
}

func TestBuildRequestBodyData(t *testing.T) {
	file := writeTemp(t, "data", "line1\nline2\r\n")
	cases := []struct {
		name string
		opts Options
		want string
	}{
		{"-d literal keeps newlines", Options{DataArgs: []string{"a=1\nb"}}, "a=1\nb"},
		{"-d joined with &", Options{DataArgs: []string{"a=1", "b=2"}}, "a=1&b=2"},
		{"-d @file strips newlines", Options{DataArgs: []string{"@" + file}}, "line1line2"},
		{"--data-binary @file keeps bytes", Options{DataBinary: []string{"@" + file}}, "line1\nline2\r\n"},
		{"--data-binary literal", Options{DataBinary: []string{"x\ny"}}, "x\ny"},
		{"--data-raw does not read @", Options{DataRaw: []string{"@" + file}}, "@" + file},
		{"mixed in order -d, binary, raw", Options{DataArgs: []string{"a"}, DataBinary: []string{"b"}, DataRaw: []string{"c"}}, "a&b&c"},
	}
	for _, c := range cases {
		body, ct := reqBody(t, c.opts)
		if body != c.want || ct != "application/x-www-form-urlencoded" {
			t.Errorf("%s: got %q (%s), want %q", c.name, body, ct, c.want)
		}
	}
}

func TestBuildRequestBodyJSON(t *testing.T) {
	body, ct := reqBody(t, Options{JSONData: `{"a":1}`})
	if body != `{"a":1}` || ct != "application/json" {
		t.Errorf("--json literal: %q %q", body, ct)
	}
	f := writeTemp(t, "j.json", `{"from":"file"}`)
	if body, _ := reqBody(t, Options{JSONData: "@" + f}); body != `{"from":"file"}` {
		t.Errorf("--json @file: %q", body)
	}
}

func TestBuildRequestBodyUpload(t *testing.T) {
	f := writeTemp(t, "up.bin", "binary\x00data")
	body, ct := reqBody(t, Options{UploadFile: f})
	if body != "binary\x00data" || ct != "" {
		t.Errorf("-T: %q %q", body, ct)
	}
}

func TestBuildRequestBodyNone(t *testing.T) {
	if r, ct := buildRequestBody(Options{}); r != nil || ct != "" {
		t.Error("no data should give no body")
	}
}

func TestBuildRequestBodyMultipart(t *testing.T) {
	file := writeTemp(t, "photo.png", "PNGDATA")
	opts := Options{
		FormArgs: []string{
			"name=value",
			"upload=@" + file,
			"typed=@" + file + ";type=image/png;filename=renamed.png",
			"meta=text;type=text/plain",
			"named=text;filename=n.txt",
			"bad-no-equals",
		},
		FormStringArgs: []string{"literal=@not-a-file;type=x"},
	}
	body, ct := reqBody(t, opts)
	mt, params, err := mime.ParseMediaType(ct)
	if err != nil || mt != "multipart/form-data" {
		t.Fatalf("content type %q: %v", ct, err)
	}
	type part struct{ file, ctype, data string }
	parts := map[string]part{}
	mr := multipart.NewReader(strings.NewReader(body), params["boundary"])
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(p)
		parts[p.FormName()] = part{p.FileName(), p.Header.Get("Content-Type"), string(b)}
	}
	want := map[string]part{
		"name":    {"", "", "value"},
		"upload":  {"photo.png", "application/octet-stream", "PNGDATA"},
		"typed":   {"renamed.png", "image/png", "PNGDATA"},
		"meta":    {"", "text/plain", "text"},
		"named":   {"n.txt", "", "text"},
		"literal": {"", "", "@not-a-file;type=x"},
	}
	for k, w := range want {
		if parts[k] != w {
			t.Errorf("part %s: got %+v, want %+v", k, parts[k], w)
		}
	}
	if len(parts) != len(want) {
		t.Errorf("unexpected parts: %v", parts)
	}
}
