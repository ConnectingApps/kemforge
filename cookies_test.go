package main

import (
	"net/http"
	"net/url"
	"testing"
)

// A Secure cookie must never be sent over plain http.
func TestSecureCookieNotSentOverHTTP(t *testing.T) {
	jar := &simpleCookieJar{entries: map[string]map[string]*http.Cookie{}}
	httpsURL, _ := url.Parse("https://example.com/")
	httpURL, _ := url.Parse("http://example.com/")
	jar.SetCookies(httpsURL, []*http.Cookie{{Name: "session", Value: "s", Secure: true}})

	if got := jar.Cookies(httpURL); len(got) != 0 {
		t.Fatalf("secure cookie sent over http: %v", got)
	}
	if got := jar.Cookies(httpsURL); len(got) != 1 {
		t.Fatalf("secure cookie missing over https: %v", got)
	}
}
