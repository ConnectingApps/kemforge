package main

import (
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A server-chosen Content-Disposition filename must never escape the output directory.
func TestRemoteHeaderNameStaysInDir(t *testing.T) {
	for _, name := range []string{"../pwn", "../../pwn", "/tmp/pwn", `..\..\pwn`, "sub/../../pwn"} {
		root := t.TempDir()
		dir := filepath.Join(root, "out")
		if err := os.Mkdir(dir, 0755); err != nil {
			t.Fatal(err)
		}
		t.Chdir(dir)

		u, _ := url.Parse("http://example.com/file")
		req := &http.Request{URL: u, Method: "GET"}
		resp := &http.Response{
			StatusCode: 200, ProtoMajor: 1, ProtoMinor: 1,
			Header: http.Header{"Content-Disposition": {`attachment; filename="` + name + `"`}},
			Body:   io.NopCloser(strings.NewReader("evil")),
		}
		WriteResponse(resp, req, Options{RemoteOut: true, RemoteHeaderName: true}, time.Now())

		if _, err := os.Stat(filepath.Join(dir, "pwn")); err != nil {
			t.Errorf("%q: expected file written as out/pwn: %v", name, err)
		}
		if _, err := os.Stat(filepath.Join(root, "pwn")); err == nil {
			t.Errorf("%q: file escaped the output directory", name)
		}
	}
}
