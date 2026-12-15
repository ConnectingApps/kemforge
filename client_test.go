package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// After a redirect to another host, a digest challenge from that host must not be answered.
func TestDigestNotSentToRedirectHost(t *testing.T) {
	var leaked bool
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.Header.Get("Authorization"), "Digest") {
			leaked = true
			return
		}
		w.Header().Set("WWW-Authenticate", `Digest realm="x", nonce="abc", qop="auth"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer evil.Close()
	origin := httptest.NewServer(http.RedirectHandler(evil.URL, http.StatusFound))
	defer origin.Close()

	opts := Options{DigestAuth: true, BasicAuth: "user:secret", FollowRedirs: true, TargetURLs: []string{origin.URL}}
	client, _ := BuildClient(opts)
	resp, err := client.Get(origin.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if leaked {
		t.Fatal("digest credentials were sent to the redirect host")
	}
}
