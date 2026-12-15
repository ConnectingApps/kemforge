package main

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// run executes one request the way main does, with stdout and stderr silenced.
func run(t *testing.T, opts Options, u string) (int, string) {
	t.Helper()
	devnull, _ := os.Open(os.DevNull)
	oldErr := os.Stderr
	os.Stderr = devnull
	defer func() { os.Stderr = oldErr; _ = devnull.Close() }()
	var code int
	out := captureStdout(t, func() {
		client, jar := BuildClient(opts)
		code = executeRequest(opts, client, jar, u)
	})
	return code, out
}

func TestExecuteRequestBasic(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_, _ = io.WriteString(w, r.Method+" "+r.URL.RequestURI()+" "+string(b))
	}))
	defer srv.Close()

	code, out := run(t, Options{UserAgent: "kemforge/1.0"}, srv.URL+"/x")
	if code != 0 || out != "GET /x " {
		t.Errorf("GET: %d %q", code, out)
	}
	code, out = run(t, Options{DataArgs: []string{"a=1"}}, srv.URL+"/p")
	if code != 0 || out != "POST /p a=1" {
		t.Errorf("POST: %d %q", code, out)
	}
	code, out = run(t, Options{GetMode: true, DataArgs: []string{"a=1"}}, srv.URL+"/g")
	if code != 0 || out != "GET /g?a=1 " {
		t.Errorf("-G: %d %q", code, out)
	}
	code, out = run(t, Options{Method: "DELETE", Verbose: true}, srv.URL+"/d")
	if code != 0 || out != "DELETE /d " {
		t.Errorf("-X DELETE: %d %q", code, out)
	}
}

func TestExecuteRequestFail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusNotFound)
	}))
	defer srv.Close()

	if code, out := run(t, Options{FailOnError: true}, srv.URL); code != 22 || out != "" {
		t.Errorf("-f: %d %q", code, out)
	}
	if code, out := run(t, Options{}, srv.URL); code != 0 || !strings.Contains(out, "nope") {
		t.Errorf("without -f errors are output: %d %q", code, out)
	}
}

func TestExecuteRequestRetry(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		opts     Options
		wantHits int32
	}{
		{"503 retried", 503, Options{RetryCount: 2}, 3},
		{"429 retried", 429, Options{RetryCount: 1}, 2},
		{"408 retried", 408, Options{RetryCount: 1}, 2},
		{"404 not retried", 404, Options{RetryCount: 2}, 1},
		{"404 retried with --retry-all-errors", 404, Options{RetryCount: 2, RetryAllErrors: true}, 3},
		{"no --retry no retry", 503, Options{}, 1},
	}
	for _, c := range cases {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			w.WriteHeader(c.status)
		}))
		c.opts.RetryDelay = 0.001
		c.opts.Silent = true
		run(t, c.opts, srv.URL)
		srv.Close()
		if hits.Load() != c.wantHits {
			t.Errorf("%s: %d requests, want %d", c.name, hits.Load(), c.wantHits)
		}
	}
}

func TestExecuteRequestRetryRecovers(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) < 3 {
			w.WriteHeader(503)
			return
		}
		_, _ = io.WriteString(w, "recovered")
	}))
	defer srv.Close()
	if code, out := run(t, Options{RetryCount: 5, RetryDelay: 0.001, Silent: true}, srv.URL); code != 0 || out != "recovered" {
		t.Errorf("got %d %q", code, out)
	}
}

func closedPortURL(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	return "http://" + addr + "/"
}

func TestExecuteRequestConnectionRefused(t *testing.T) {
	u := closedPortURL(t)
	if code, _ := run(t, Options{Silent: true}, u); code != 7 {
		t.Errorf("refused: exit %d, want 7", code)
	}
	if code, _ := run(t, Options{Silent: true, RetryCount: 2, RetryDelay: 0.001, RetryConnRefused: true}, u); code != 7 {
		t.Errorf("refused after retries: exit %d, want 7", code)
	}
}

func TestExecuteRequestTimeout(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-block
	}))
	defer srv.Close()
	defer close(block)
	if code, _ := run(t, Options{Silent: true, MaxTime: 0.05}, srv.URL); code != 28 {
		t.Errorf("-m: exit %d, want 28", code)
	}
}

func TestExecuteRequestCookies(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Cookie")
		http.SetCookie(w, &http.Cookie{Name: "new", Value: "v"})
	}))
	defer srv.Close()

	host := strings.Split(strings.TrimPrefix(srv.URL, "http://"), ":")[0]
	in := writeTemp(t, "in.txt", host+"\tFALSE\t/\tFALSE\t0\tsent\tyes\n")
	jarFile := filepath.Join(t.TempDir(), "jar.txt")
	if code, _ := run(t, Options{CookieEnable: true, CookieFile: in, CookieJar: jarFile}, srv.URL); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got != "sent=yes" {
		t.Errorf("-b file cookie not sent: %q", got)
	}
	saved := readFile(t, jarFile)
	if !strings.Contains(saved, "\tnew\tv") || !strings.Contains(saved, "\tsent\tyes") {
		t.Errorf("-c jar: %q", saved)
	}
}

func TestExecuteRequestTLSInfo(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "tls")
	}))
	defer srv.Close()

	r, w, _ := os.Pipe()
	oldErr := os.Stderr
	os.Stderr = w
	var code int
	out := captureStdout(t, func() {
		opts := Options{Insecure: true}
		client, jar := BuildClient(opts)
		code = executeRequest(opts, client, jar, srv.URL)
	})
	os.Stderr = oldErr
	_ = w.Close()
	errOut, _ := io.ReadAll(r)
	if code != 0 || out != "tls" {
		t.Errorf("got %d %q", code, out)
	}
	for _, want := range []string{"* TLS DATA:", "* TlsVersion: 1.3", "* KeyExchangeGroup:"} {
		if !strings.Contains(string(errOut), want) {
			t.Errorf("stderr missing %q: %q", want, errOut)
		}
	}
}
