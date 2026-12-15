package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestURLEncodeArg(t *testing.T) {
	file := filepath.Join(t.TempDir(), "v.txt")
	if err := os.WriteFile(file, []byte("a&b c"), 0600); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"hello world":  "hello%20world",
		"=a=b&c":       "a%3Db%26c",
		"name=a b&c=d": "name=a%20b%26c%3Dd",
		"name=":        "name=",
		"@" + file:     "a%26b%20c",
		"name@" + file: "name=a%26b%20c",
		"q=ünïcode/+":  "q=%C3%BCn%C3%AFcode%2F%2B",
		"plain":        "plain",
	}
	for in, want := range cases {
		if got := urlEncodeArg(in); got != want {
			t.Errorf("urlEncodeArg(%q) = %q, want %q", in, got, want)
		}
	}
}

// --data-urlencode without -G sends a urlencoded POST body, combined with -d.
func TestDataURLEncodePost(t *testing.T) {
	req := NewHTTPRequest(Options{DataArgs: []string{"a=1"}, URLEncodeArgs: []string{"q=x y"}}, "http://e/")
	if req.Method != "POST" {
		t.Errorf("method %s, want POST", req.Method)
	}
	if ct := req.Header.Get("Content-Type"); ct != "application/x-www-form-urlencoded" {
		t.Errorf("content type %q", ct)
	}
	b, _ := io.ReadAll(req.Body)
	if string(b) != "a=1&q=x%20y" {
		t.Errorf("body %q", b)
	}
	if req := NewHTTPRequest(Options{URLEncodeArgs: []string{"q=1"}}, "http://e/"); req.Method != "POST" {
		t.Errorf("--data-urlencode alone: method %s, want POST", req.Method)
	}
}
