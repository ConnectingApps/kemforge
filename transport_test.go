package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/youmark/pkcs8"
)

func get(t *testing.T, client *http.Client, u string) (*http.Response, string) {
	t.Helper()
	resp, err := client.Get(u)
	if err != nil {
		t.Fatalf("GET %s: %v", u, err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func redirectChain() *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/r/", func(w http.ResponseWriter, r *http.Request) {
		var n int
		_, _ = fmt.Sscanf(strings.TrimPrefix(r.URL.Path, "/r/"), "%d", &n)
		if n <= 0 {
			_, _ = io.WriteString(w, "done")
			return
		}
		http.Redirect(w, r, fmt.Sprintf("/r/%d", n-1), http.StatusFound)
	})
	return httptest.NewServer(mux)
}

func TestRedirects(t *testing.T) {
	srv := redirectChain()
	defer srv.Close()

	client, _ := BuildClient(Options{})
	if resp, _ := get(t, client, srv.URL+"/r/2"); resp.StatusCode != http.StatusFound {
		t.Errorf("without -L redirects must not be followed: %d", resp.StatusCode)
	}

	client, _ = BuildClient(Options{FollowRedirs: true})
	if _, body := get(t, client, srv.URL+"/r/3"); body != "done" {
		t.Errorf("-L: %q", body)
	}

	client, _ = BuildClient(Options{FollowRedirs: true, MaxRedirs: 2})
	if _, err := client.Get(srv.URL + "/r/5"); err == nil || !strings.Contains(err.Error(), "maximum (2) redirects followed") {
		t.Errorf("--max-redirs: %v", err)
	}
}

func TestPostRedirects(t *testing.T) {
	var gotMethod, gotBody string
	mux := http.NewServeMux()
	mux.HandleFunc("/from/", func(w http.ResponseWriter, r *http.Request) {
		var code int
		_, _ = fmt.Sscanf(strings.TrimPrefix(r.URL.Path, "/from/"), "%d", &code)
		http.Redirect(w, r, "/to", code)
	})
	mux.HandleFunc("/to", func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	cases := []struct {
		code       int
		opts       Options
		wantMethod string
	}{
		{301, Options{}, "GET"},
		{301, Options{Post301: true}, "POST"},
		{302, Options{}, "GET"},
		{302, Options{Post302: true}, "POST"},
		{303, Options{}, "GET"},
		{303, Options{Post303: true}, "POST"},
	}
	for _, c := range cases {
		c.opts.FollowRedirs = true
		client, _ := BuildClient(c.opts)
		gotMethod, gotBody = "", ""
		resp, err := client.Post(fmt.Sprintf("%s/from/%d", srv.URL, c.code), "text/plain", strings.NewReader("payload"))
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if gotMethod != c.wantMethod {
			t.Errorf("%d %+v: method %s, want %s", c.code, c.opts, gotMethod, c.wantMethod)
		}
		if c.wantMethod == "POST" && gotBody != "payload" {
			t.Errorf("%d: body not re-sent: %q", c.code, gotBody)
		}
	}
}

func TestLocationTrusted(t *testing.T) {
	var gotAuth string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
	}))
	defer target.Close()
	// Different host name for the same server, so Go treats it as another host.
	other := strings.Replace(target.URL, "127.0.0.1", "localhost", 1)
	origin := httptest.NewServer(http.RedirectHandler(other, http.StatusFound))
	defer origin.Close()

	for _, trusted := range []bool{false, true} {
		gotAuth = ""
		client, _ := BuildClient(Options{FollowRedirs: true, LocationTrusted: trusted})
		req, _ := http.NewRequest("GET", origin.URL, nil)
		req.SetBasicAuth("u", "p")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if (gotAuth != "") != trusted {
			t.Errorf("location-trusted=%v: auth sent=%q", trusted, gotAuth)
		}
	}
}

func TestCookieJarAcrossRedirect(t *testing.T) {
	var gotCookie string
	mux := http.NewServeMux()
	mux.HandleFunc("/set", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "42", Path: "/"})
		http.Redirect(w, r, "/check", http.StatusFound)
	})
	mux.HandleFunc("/check", func(w http.ResponseWriter, r *http.Request) {
		gotCookie = r.Header.Get("Cookie")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	client, jar := BuildClient(Options{FollowRedirs: true, CookieEnable: true})
	if jar == nil {
		t.Fatal("-b should create a jar")
	}
	get(t, client, srv.URL+"/set")
	if gotCookie != "sid=42" {
		t.Errorf("cookie not sent after redirect: %q", gotCookie)
	}
	if _, j := BuildClient(Options{}); j != nil {
		t.Error("no jar without -b or -c")
	}
	if _, j := BuildClient(Options{CookieJar: "x"}); j == nil {
		t.Error("-c should create a jar")
	}
}

func TestDigestAuth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "Digest ") || !strings.Contains(auth, `username="user"`) {
			w.Header().Set("WWW-Authenticate", `Digest realm="test", nonce="abc123", qop="auth", algorithm=MD5`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()

	client, _ := BuildClient(Options{DigestAuth: true, BasicAuth: "user:pass", TargetURLs: []string{srv.URL}})
	if resp, body := get(t, client, srv.URL); resp.StatusCode != 200 || body != "ok" {
		t.Errorf("digest: %d %q", resp.StatusCode, body)
	}
}

func TestProxy(t *testing.T) {
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")
	var proxied string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxied = r.URL.String()
		if got := r.Header.Get("Proxy-Authorization"); got != basicAuth("pu", "pp") {
			t.Errorf("proxy auth: %q", got)
		}
		_, _ = io.WriteString(w, "via proxy")
	}))
	defer proxy.Close()

	client, _ := BuildClient(Options{ProxyURL: proxy.URL, ProxyUser: "pu:pp"})
	if _, body := get(t, client, "http://upstream.invalid/x"); body != "via proxy" || proxied != "http://upstream.invalid/x" {
		t.Errorf("-x: body=%q proxied=%q", body, proxied)
	}
}

func TestNoProxy(t *testing.T) {
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "direct")
	}))
	defer direct.Close()

	for _, np := range []string{"127.0.0.1", "*", " other, 127.0.0.1 "} {
		client, _ := BuildClient(Options{ProxyURL: "http://127.0.0.1:1", NoProxy: np})
		if _, body := get(t, client, direct.URL); body != "direct" {
			t.Errorf("--noproxy %q: %q", np, body)
		}
	}
}

func TestProxyFunctionDecisions(t *testing.T) {
	t.Setenv("ALL_PROXY", "http://allproxy:1")
	t.Setenv("NO_PROXY", "skip.example")
	client, _ := BuildClient(Options{})
	tr := client.Transport.(*http.Transport)
	check := func(host, want string) {
		got, err := tr.Proxy(&http.Request{URL: &url.URL{Scheme: "http", Host: host}})
		if err != nil {
			t.Fatal(err)
		}
		gs := ""
		if got != nil {
			gs = got.String()
		}
		if gs != want {
			t.Errorf("%s: proxy %q, want %q", host, gs, want)
		}
	}
	check("a.example", "http://allproxy:1")
	check("skip.example", "")
	check("sub.skip.example", "")
}

func TestResolve(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.Host)
	}))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))

	client, _ := BuildClient(Options{ResolveArgs: []string{"fake.invalid:" + port + ":127.0.0.1", "malformed"}})
	if _, body := get(t, client, "http://fake.invalid:"+port+"/"); body != "fake.invalid:"+port {
		t.Errorf("--resolve: %q", body)
	}
}

func TestUnixSocket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix sockets")
	}
	dir, err := os.MkdirTemp("", "kf")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	sock := filepath.Join(dir, "s")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "unix")
	})}
	go func() { _ = srv.Serve(l) }()
	defer func() { _ = srv.Close() }()

	client, _ := BuildClient(Options{UnixSocket: sock})
	if _, body := get(t, client, "http://localhost/"); body != "unix" {
		t.Errorf("--unix-socket: %q", body)
	}
}

func TestTimeouts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
	}))
	defer srv.Close()

	client, _ := BuildClient(Options{MaxTime: 0.05})
	if _, err := client.Get(srv.URL); err == nil {
		t.Error("-m should time out")
	}
	t.Setenv("KEMFORGE_DEFAULT_TIMEOUT", "50ms")
	client, _ = BuildClient(Options{})
	if client.Timeout != 50*time.Millisecond {
		t.Errorf("KEMFORGE_DEFAULT_TIMEOUT: %v", client.Timeout)
	}
}

func TestHTTPVersions(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.Proto)
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()

	client, _ := BuildClient(Options{Insecure: true})
	if _, body := get(t, client, srv.URL); body != "HTTP/2.0" {
		t.Errorf("default should negotiate HTTP/2: %q", body)
	}
	client, _ = BuildClient(Options{Insecure: true, HTTP11: true})
	if _, body := get(t, client, srv.URL); body != "HTTP/1.1" {
		t.Errorf("--http1.1: %q", body)
	}
}

func certPEM(srv *httptest.Server) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
}

func TestTLSVerification(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "secure")
	}))
	defer srv.Close()

	client, _ := BuildClient(Options{})
	if _, err := client.Get(srv.URL); err == nil {
		t.Error("self-signed cert must be rejected by default")
	}
	client, _ = BuildClient(Options{Insecure: true})
	if _, body := get(t, client, srv.URL); body != "secure" {
		t.Errorf("-k: %q", body)
	}
	ca := writeTemp(t, "ca.pem", string(certPEM(srv)))
	client, _ = BuildClient(Options{CACert: ca})
	if _, body := get(t, client, srv.URL); body != "secure" {
		t.Errorf("--cacert: %q", body)
	}
}

func TestPinnedPubKey(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	der, _ := x509.MarshalPKIXPublicKey(srv.Certificate().PublicKey)
	sum := sha256.Sum256(der)
	good := "sha256//" + base64.StdEncoding.EncodeToString(sum[:])
	bad := "sha256//" + base64.StdEncoding.EncodeToString(make([]byte, 32))
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		_ = os.WriteFile(p, data, 0600)
		return p
	}

	cases := []struct {
		name string
		pin  string
		ok   bool
	}{
		{"hash match", good, true},
		{"hash list match", bad + ";" + good, true},
		{"hash mismatch", bad, false},
		{"invalid base64 skipped", "sha256//!!!", false},
		{"PEM public key file", write("pub.pem", pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})), true},
		{"PEM certificate file", write("cert.pem", certPEM(srv)), true},
		{"DER file", write("pub.der", der), true},
		{"wrong key file", write("other.der", []byte("nope")), false},
		{"unsupported PEM type", write("x.pem", pem.EncodeToMemory(&pem.Block{Type: "FOO", Bytes: der})), false},
		{"missing file", filepath.Join(dir, "missing"), false},
	}
	for _, c := range cases {
		client, _ := BuildClient(Options{Insecure: true, PinnedPubKey: c.pin})
		resp, err := client.Get(srv.URL)
		if err == nil {
			_ = resp.Body.Close()
		}
		if (err == nil) != c.ok {
			t.Errorf("%s: err=%v, want ok=%v", c.name, err, c.ok)
		}
	}
}

// newKeyPair makes a self-signed client cert and returns cert PEM, the key, and its PKCS#8 DER.
func newKeyPair(t *testing.T) ([]byte, *ecdsa.PrivateKey, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "client"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	p8, _ := x509.MarshalPKCS8PrivateKey(key)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), key, p8
}

func TestLoadCertWithKey(t *testing.T) {
	cert, key, p8 := newKeyPair(t)
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		_ = os.WriteFile(p, data, 0600)
		return p
	}
	certFile := write("cert.pem", cert)
	plainKey := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: p8})

	encP8, err := pkcs8.MarshalPrivateKey(key, []byte("pw"), nil)
	if err != nil {
		t.Fatal(err)
	}
	//nolint:staticcheck // legacy PEM encryption is exactly what we need to test
	legacy, err := x509.EncryptPEMBlock(rand.Reader, "EC PRIVATE KEY", mustECDER(t, key), []byte("pw"), x509.PEMCipherAES256)
	if err != nil {
		t.Fatal(err)
	}
	//nolint:staticcheck
	legacyDES, err := x509.EncryptPEMBlock(rand.Reader, "EC PRIVATE KEY", mustECDER(t, key), []byte("pw"), x509.PEMCipher3DES)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name, certFile, keyFile, pass string
		ok                            bool
	}{
		{"plain key file", certFile, write("k.pem", plainKey), "", true},
		{"cert and key in one file", write("both.pem", append(append([]byte{}, cert...), plainKey...)), "", "", true},
		{"encrypted PKCS#8", certFile, write("enc.pem", pem.EncodeToMemory(&pem.Block{Type: "ENCRYPTED PRIVATE KEY", Bytes: encP8})), "pw", true},
		{"encrypted PKCS#8 wrong password", certFile, write("enc2.pem", pem.EncodeToMemory(&pem.Block{Type: "ENCRYPTED PRIVATE KEY", Bytes: encP8})), "bad", false},
		{"legacy AES-256 PEM", certFile, write("legacy.pem", pem.EncodeToMemory(legacy)), "pw", true},
		{"legacy 3DES PEM", certFile, write("legacy3.pem", pem.EncodeToMemory(legacyDES)), "pw", true},
		{"legacy wrong password", certFile, write("legacy4.pem", pem.EncodeToMemory(legacy)), "bad", false},
		{"missing cert", filepath.Join(dir, "none"), "", "", false},
		{"missing key", certFile, filepath.Join(dir, "none"), "", false},
	}
	for _, c := range cases {
		_, err := loadCertWithKey(c.certFile, c.keyFile, c.pass)
		if (err == nil) != c.ok {
			t.Errorf("%s: err=%v, want ok=%v", c.name, err, c.ok)
		}
	}
}

func mustECDER(t *testing.T, key *ecdsa.PrivateKey) []byte {
	t.Helper()
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

func TestDecryptLegacyPEMBlockErrors(t *testing.T) {
	cases := []struct {
		name string
		dek  string
		data []byte
	}{
		{"no DEK-Info", "", nil},
		{"malformed", "AES-128-CBC", nil},
		{"bad hex IV", "AES-128-CBC,zz", nil},
		{"unknown cipher", "RC4,00112233445566778899aabbccddeeff", nil},
		{"short IV", "AES-128-CBC,0011", nil},
		{"IV wrong size", "AES-128-CBC,0011223344556677", make([]byte, 16)},
		{"not block aligned", "AES-128-CBC,00112233445566778899aabbccddeeff", make([]byte, 15)},
		{"empty data", "DES-CBC,0011223344556677", nil},
	}
	for _, c := range cases {
		b := &pem.Block{Type: "RSA PRIVATE KEY", Headers: map[string]string{}, Bytes: c.data}
		if c.dek != "" {
			b.Headers["DEK-Info"] = c.dek
		}
		if _, err := decryptLegacyPEMBlock(b, []byte("pw")); err == nil {
			t.Errorf("%s: expected error", c.name)
		}
	}
}

func TestClientCertSentToServer(t *testing.T) {
	cert, _, p8 := newKeyPair(t)
	var gotCN string
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.TLS.PeerCertificates) > 0 {
			gotCN = r.TLS.PeerCertificates[0].Subject.CommonName
		}
	}))
	srv.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert}
	srv.StartTLS()
	defer srv.Close()

	certFile := writeTemp(t, "c.pem", string(cert))
	keyFile := writeTemp(t, "k.pem", string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: p8})))
	client, _ := BuildClient(Options{Insecure: true, CertFile: certFile, KeyFile: keyFile})
	get(t, client, srv.URL)
	if gotCN != "client" {
		t.Errorf("client cert not presented: %q", gotCN)
	}
}

func TestIPFamilyAndInterface(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()

	for _, opts := range []Options{{IPv4: true}, {Interface: "127.0.0.1"}} {
		client, _ := BuildClient(opts)
		if _, body := get(t, client, srv.URL); body != "ok" {
			t.Errorf("%+v: %q", opts, body)
		}
	}
	client, _ := BuildClient(Options{IPv6: true})
	if _, err := client.Get(srv.URL); err == nil {
		t.Error("-6 must not connect to an IPv4-only address")
	}
}
