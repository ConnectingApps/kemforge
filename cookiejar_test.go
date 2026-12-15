package main

import (
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

func newJar() *simpleCookieJar {
	return &simpleCookieJar{entries: map[string]map[string]*http.Cookie{}}
}

func cookieNames(cs []*http.Cookie) []string {
	var n []string
	for _, c := range cs {
		n = append(n, c.Name+"="+c.Value)
	}
	sort.Strings(n)
	return n
}

func mustURL(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		panic(err)
	}
	return u
}

func TestCookieJarHostScoping(t *testing.T) {
	jar := newJar()
	jar.SetCookies(mustURL("http://a.example/"), []*http.Cookie{{Name: "x", Value: "1"}})
	if got := cookieNames(jar.Cookies(mustURL("http://a.example:8080/page"))); strings.Join(got, ",") != "x=1" {
		t.Errorf("same host other port: %v", got)
	}
	if got := jar.Cookies(mustURL("http://b.example/")); len(got) != 0 {
		t.Errorf("cookie leaked to other host: %v", got)
	}
}

func TestCookieJarOverwriteByName(t *testing.T) {
	jar := newJar()
	u := mustURL("http://a/")
	jar.SetCookies(u, []*http.Cookie{{Name: "x", Value: "1"}})
	jar.SetCookies(u, []*http.Cookie{{Name: "x", Value: "2"}, {Name: "y", Value: "3"}})
	if got := strings.Join(cookieNames(jar.Cookies(u)), ","); got != "x=2,y=3" {
		t.Errorf("got %s", got)
	}
}

func TestCookieJarPathAndExpiry(t *testing.T) {
	jar := newJar()
	u := mustURL("http://a/")
	jar.SetCookies(u, []*http.Cookie{
		{Name: "api", Value: "1", Path: "/api"},
		{Name: "old", Value: "1", Expires: time.Now().Add(-time.Hour)},
		{Name: "fresh", Value: "1", Expires: time.Now().Add(time.Hour)},
		{Name: "session", Value: "1"},
	})
	if got := strings.Join(cookieNames(jar.Cookies(mustURL("http://a/api/v1"))), ","); got != "api=1,fresh=1,session=1" {
		t.Errorf("/api/v1: %s", got)
	}
	if got := strings.Join(cookieNames(jar.Cookies(mustURL("http://a/other"))), ","); got != "fresh=1,session=1" {
		t.Errorf("/other: %s", got)
	}
}

func TestCookieJarAllCookies(t *testing.T) {
	jar := newJar()
	jar.SetCookies(mustURL("http://a/"), []*http.Cookie{{Name: "x", Value: "1"}})
	jar.SetCookies(mustURL("http://b/"), []*http.Cookie{{Name: "y", Value: "2"}})
	if got := strings.Join(cookieNames(jar.AllCookies()), ","); got != "x=1,y=2" {
		t.Errorf("got %s", got)
	}
}

func TestCookieFileRoundTrip(t *testing.T) {
	jar := newJar()
	exp := time.Unix(2000000000, 0)
	jar.SetCookies(mustURL("https://a.example/"), []*http.Cookie{
		{Name: "sid", Value: "abc", Path: "/app", Secure: true, Expires: exp},
		{Name: "plain", Value: "v"},
	})
	p := filepath.Join(t.TempDir(), "jar.txt")
	saveCookiesFromJar(jar, p)

	content := readFile(t, p)
	if !strings.HasPrefix(content, "# Netscape HTTP Cookie File\n") {
		t.Errorf("missing header: %q", content)
	}
	for _, line := range []string{
		"a.example\tTRUE\t/app\tTRUE\t2000000000\tsid\tabc",
		"a.example\tTRUE\t/\tFALSE\t0\tplain\tv",
	} {
		if !strings.Contains(content, line) {
			t.Errorf("missing line %q in:\n%s", line, content)
		}
	}

	loaded := newJar()
	loadCookiesIntoJar(loaded, p, mustURL("https://a.example/"))
	if got := strings.Join(cookieNames(loaded.Cookies(mustURL("https://a.example/app/x"))), ","); got != "plain=v,sid=abc" {
		t.Errorf("reloaded: %s", got)
	}
}

func TestLoadCookiesIgnoresJunk(t *testing.T) {
	p := writeTemp(t, "cookies", "# comment\n\nnot\ttabs\tenough\nh\tTRUE\t/\tFALSE\t0\tok\t1\n")
	jar := newJar()
	loadCookiesIntoJar(jar, p, mustURL("http://h/"))
	if got := strings.Join(cookieNames(jar.AllCookies()), ","); got != "ok=1" {
		t.Errorf("got %s", got)
	}
	loadCookiesIntoJar(jar, "/nonexistent/cookies", mustURL("http://h/"))
}

// http://host (no path) must match cookies with Path "/".
func TestCookieJarEmptyURLPath(t *testing.T) {
	jar := newJar()
	jar.SetCookies(mustURL("http://a/"), []*http.Cookie{{Name: "x", Value: "1", Path: "/"}})
	if got := jar.Cookies(mustURL("http://a")); len(got) != 1 {
		t.Errorf("cookie not sent for URL without path: %v", got)
	}
}
