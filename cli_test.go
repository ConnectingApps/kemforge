package main

import (
	"reflect"
	"testing"
)

func parseOne(t *testing.T, args ...string) Options {
	t.Helper()
	all := ParseArgs(append(args, "http://example.com"))
	if len(all) != 1 {
		t.Fatalf("expected 1 option set, got %d", len(all))
	}
	return all[0]
}

func TestParseArgsBoolFlags(t *testing.T) {
	cases := []struct {
		flag string
		get  func(Options) bool
	}{
		{"-s", func(o Options) bool { return o.Silent }},
		{"--silent", func(o Options) bool { return o.Silent }},
		{"-S", func(o Options) bool { return o.ShowErrors }},
		{"--show-error", func(o Options) bool { return o.ShowErrors }},
		{"-v", func(o Options) bool { return o.Verbose }},
		{"--verbose", func(o Options) bool { return o.Verbose }},
		{"-I", func(o Options) bool { return o.HeadReq }},
		{"--head", func(o Options) bool { return o.HeadReq }},
		{"-i", func(o Options) bool { return o.IncludeHdr }},
		{"--include", func(o Options) bool { return o.IncludeHdr }},
		{"-L", func(o Options) bool { return o.FollowRedirs }},
		{"--location", func(o Options) bool { return o.FollowRedirs }},
		{"-k", func(o Options) bool { return o.Insecure }},
		{"--insecure", func(o Options) bool { return o.Insecure }},
		{"--compressed", func(o Options) bool { return o.Compressed }},
		{"-G", func(o Options) bool { return o.GetMode }},
		{"--get", func(o Options) bool { return o.GetMode }},
		{"-Z", func(o Options) bool { return o.Parallel }},
		{"--parallel", func(o Options) bool { return o.Parallel }},
		{"-O", func(o Options) bool { return o.RemoteOut }},
		{"--remote-name", func(o Options) bool { return o.RemoteOut }},
		{"-J", func(o Options) bool { return o.RemoteHeaderName }},
		{"-R", func(o Options) bool { return o.RemoteTime }},
		{"--create-dirs", func(o Options) bool { return o.CreateDirs }},
		{"--post301", func(o Options) bool { return o.Post301 }},
		{"--post302", func(o Options) bool { return o.Post302 }},
		{"--post303", func(o Options) bool { return o.Post303 }},
		{"--location-trusted", func(o Options) bool { return o.LocationTrusted }},
		{"--http1.1", func(o Options) bool { return o.HTTP11 }},
		{"-f", func(o Options) bool { return o.FailOnError }},
		{"--fail", func(o Options) bool { return o.FailOnError }},
		{"--digest", func(o Options) bool { return o.DigestAuth }},
		{"-n", func(o Options) bool { return o.Netrc }},
		{"-4", func(o Options) bool { return o.IPv4 }},
		{"-6", func(o Options) bool { return o.IPv6 }},
		{"--retry-connrefused", func(o Options) bool { return o.RetryConnRefused }},
		{"--retry-all-errors", func(o Options) bool { return o.RetryAllErrors }},
		{"--fail-early", func(o Options) bool { return o.FailEarly }},
		{"--help", func(o Options) bool { return o.ShowHelp }},
		{"--manual", func(o Options) bool { return o.ShowManual }},
		{"--version", func(o Options) bool { return o.ShowVersion }},
	}
	for _, c := range cases {
		if !c.get(parseOne(t, c.flag)) {
			t.Errorf("%s: flag not set", c.flag)
		}
	}
	o := parseOne(t, "-sS")
	if !o.Silent || !o.ShowErrors {
		t.Error("-sS should set silent and show-error")
	}
}

func TestParseArgsStringFlags(t *testing.T) {
	cases := []struct {
		flag, val string
		get       func(Options) string
	}{
		{"-X", "PATCH", func(o Options) string { return o.Method }},
		{"--request", "DELETE", func(o Options) string { return o.Method }},
		{"-A", "agent/1", func(o Options) string { return o.UserAgent }},
		{"-o", "out.txt", func(o Options) string { return o.OutputFile }},
		{"-w", "%{http_code}", func(o Options) string { return o.WriteOut }},
		{"-c", "jar.txt", func(o Options) string { return o.CookieJar }},
		{"-b", "cookies.txt", func(o Options) string { return o.CookieFile }},
		{"-e", "http://ref", func(o Options) string { return o.Referer }},
		{"-u", "u:p", func(o Options) string { return o.BasicAuth }},
		{"-x", "http://proxy:3128", func(o Options) string { return o.ProxyURL }},
		{"--proxy-user", "pu:pp", func(o Options) string { return o.ProxyUser }},
		{"--noproxy", "localhost", func(o Options) string { return o.NoProxy }},
		{"--json", `{"a":1}`, func(o Options) string { return o.JSONData }},
		{"-D", "headers.txt", func(o Options) string { return o.DumpHeader }},
		{"-T", "upload.bin", func(o Options) string { return o.UploadFile }},
		{"-r", "0-99", func(o Options) string { return o.RangeHeader }},
		{"--key", "key.pem", func(o Options) string { return o.KeyFile }},
		{"--pass", "secret", func(o Options) string { return o.Pass }},
		{"--netrc-file", "netrc", func(o Options) string { return o.NetrcFile }},
		{"--unix-socket", "/tmp/s.sock", func(o Options) string { return o.UnixSocket }},
		{"-z", "Mon, 02 Jan 2006 15:04:05 GMT", func(o Options) string { return o.TimeCond }},
		{"--trace-ascii", "trace.txt", func(o Options) string { return o.TraceAscii }},
		{"--doh-url", "https://doh", func(o Options) string { return o.DohURL }},
		{"--interface", "lo0", func(o Options) string { return o.Interface }},
		{"--output-dir", "dl", func(o Options) string { return o.OutputDir }},
		{"--cacert", "ca.pem", func(o Options) string { return o.CACert }},
		{"--pinnedpubkey", "sha256//abc", func(o Options) string { return o.PinnedPubKey }},
	}
	for _, c := range cases {
		if got := c.get(parseOne(t, c.flag, c.val)); got != c.val {
			t.Errorf("%s: got %q, want %q", c.flag, got, c.val)
		}
	}
	if o := parseOne(t, "-b", "x"); !o.CookieEnable {
		t.Error("-b should enable cookies")
	}
}

func TestParseArgsNumericFlags(t *testing.T) {
	o := parseOne(t, "--retry", "3", "--retry-delay", "0.5", "--max-redirs", "7",
		"--connect-timeout", "2.5", "-m", "9", "--speed-time", "4", "--speed-limit", "1k",
		"--max-filesize", "2M", "--limit-rate", "10k", "-C", "100")
	if o.RetryCount != 3 || o.RetryDelay != 0.5 || o.MaxRedirs != 7 || o.ConnectTmout != 2.5 ||
		o.MaxTime != 9 || o.SpeedTime != 4 || o.SpeedLimit != 1024 || o.MaxFileSize != 2*1024*1024 ||
		o.LimitRate != 10*1024 || o.ResumeOffset != 100 {
		t.Errorf("numeric flags parsed wrong: %+v", o)
	}
	if o := parseOne(t, "-C", "-"); !o.AutoResume {
		t.Error("-C - should set auto resume")
	}
}

func TestParseArgsRepeatableFlags(t *testing.T) {
	o := parseOne(t, "-H", "A: 1", "-H", "B: 2", "-d", "a=1", "-d", "b=2", "--data-binary", "@f",
		"--data-raw", "@raw", "-F", "f=1", "--form-string", "s=@x", "--data-urlencode", "q=a b",
		"--resolve", "h:80:127.0.0.1", "-o", "one", "-o", "two")
	check := func(name string, got, want []string) {
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", name, got, want)
		}
	}
	check("headers", o.Headers, []string{"A: 1", "B: 2"})
	check("data", o.DataArgs, []string{"a=1", "b=2"})
	check("data-binary", o.DataBinary, []string{"@f"})
	check("data-raw", o.DataRaw, []string{"@raw"})
	check("form", o.FormArgs, []string{"f=1"})
	check("form-string", o.FormStringArgs, []string{"s=@x"})
	check("data-urlencode", o.URLEncodeArgs, []string{"q=a b"})
	check("resolve", o.ResolveArgs, []string{"h:80:127.0.0.1"})
	check("outputs", o.OutputFiles, []string{"one", "two"})
	if o.OutputFile != "two" {
		t.Errorf("last -o wins for OutputFile, got %q", o.OutputFile)
	}
}

func TestParseArgsCertPassword(t *testing.T) {
	cases := []struct{ in, file, pass string }{
		{"client.pem", "client.pem", ""},
		{"client.pem:pw", "client.pem", "pw"},
		{"./client.pem", "./client.pem", ""},
		{"/abs/client.pem", "/abs/client.pem", ""},
		{`C:\certs\client.pem:pw`, `C:\certs\client.pem`, "pw"},
		{`C:\certs\client.pem`, `C:\certs\client.pem`, ""},
	}
	for _, c := range cases {
		o := parseOne(t, "-E", c.in)
		if o.CertFile != c.file || o.Pass != c.pass {
			t.Errorf("-E %q: got file=%q pass=%q", c.in, o.CertFile, o.Pass)
		}
	}
}

func TestParseArgsDefaultsAndURLs(t *testing.T) {
	all := ParseArgs([]string{"http://a", "--unknown-flag", "http://b"})
	if all[0].UserAgent != "kemforge/1.0" {
		t.Errorf("default user agent: %q", all[0].UserAgent)
	}
	if !reflect.DeepEqual(all[0].TargetURLs, []string{"http://a", "http://b"}) {
		t.Errorf("urls: %v", all[0].TargetURLs)
	}
}

func TestParseArgsNext(t *testing.T) {
	all := ParseArgs([]string{"-X", "POST", "http://a", "--next", "http://b"})
	if len(all) != 2 {
		t.Fatalf("expected 2 option sets, got %d", len(all))
	}
	if all[0].Method != "POST" || all[1].Method != "" {
		t.Errorf("--next must reset options: %q %q", all[0].Method, all[1].Method)
	}
	if all[1].UserAgent != "kemforge/1.0" || all[1].TargetURLs[0] != "http://b" {
		t.Errorf("second set wrong: %+v", all[1])
	}
}

func TestParseArgsHelpWithoutURL(t *testing.T) {
	for _, f := range []string{"--help", "--version", "--manual"} {
		if all := ParseArgs([]string{f}); len(all) != 1 {
			t.Errorf("%s should parse without a URL", f)
		}
	}
}

func TestParseConfigFile(t *testing.T) {
	cfg := writeTemp(t, "cfg", "# comment\n\nurl = \"http://cfg.example\"\nheader = \"X-A: 1\"\nuser-agent = cfg-agent\nreferer = http://ref\nunknown = x\n")
	all := ParseArgs([]string{"-K", cfg})
	o := all[0]
	if !reflect.DeepEqual(o.TargetURLs, []string{"http://cfg.example"}) || !reflect.DeepEqual(o.Headers, []string{"X-A: 1"}) ||
		o.UserAgent != "cfg-agent" || o.Referer != "http://ref" {
		t.Errorf("config parsed wrong: %+v", o)
	}

	// A missing config file is ignored.
	var opts Options
	parseConfigFile(&opts, "/nonexistent/kemforge.cfg")
	if len(opts.TargetURLs) != 0 {
		t.Error("missing config should change nothing")
	}
}

func TestParseRate(t *testing.T) {
	cases := map[string]int64{"100": 100, "1k": 1024, "1K": 1024, "2m": 2 << 20, "1G": 1 << 30, "junk": 0}
	for in, want := range cases {
		if got := parseRate(in); got != want {
			t.Errorf("parseRate(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestExpandGlob(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"http://h/plain", []string{"http://h/plain"}},
		{"http://h/{a,b}", []string{"http://h/a", "http://h/b"}},
		{"http://h/{a,b}/{x,y}", []string{"http://h/a/x", "http://h/a/y", "http://h/b/x", "http://h/b/y"}},
		{"http://h/[1-3]", []string{"http://h/1", "http://h/2", "http://h/3"}},
		{"http://h/[08-10]", []string{"http://h/08", "http://h/09", "http://h/10"}},
		{"http://h/[a-c]", []string{"http://h/a", "http://h/b", "http://h/c"}},
		{"http://h/[abc]", []string{"http://h/[abc]"}},
		{"http://h/[ab-cd]", []string{"http://h/[ab-cd]"}},
		{"http://[::1]/", []string{"http://[::1]/"}},
	}
	for _, c := range cases {
		if got := expandGlob(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("expandGlob(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}
