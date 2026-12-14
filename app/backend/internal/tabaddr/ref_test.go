package tabaddr

import "testing"

func TestParseRefKind(t *testing.T) {
	for _, k := range []RefKind{RefURL, RefHostShort, RefWorkspaceShort, RefBare} {
		got, err := ParseRefKind(k.String())
		if err != nil || got != k {
			t.Fatalf("ParseRefKind(%q) = %q, %v; want %q", k, got, err, k)
		}
	}
	if _, err := ParseRefKind("unknown"); err == nil {
		t.Fatal("ParseRefKind(\"unknown\") = nil error, want rejection")
	}
}

func TestParseRefAccepted(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want Ref
	}{
		{
			name: "empty",
			in:   "",
			want: Ref{Kind: RefBare},
		},
		{
			name: "canonical url",
			in:   "https://hk-loom2.tail1234.ts.net/hexokit/12",
			want: Ref{Kind: RefURL, Origin: "https://hk-loom2.tail1234.ts.net", Host: "hk-loom2.tail1234.ts.net", Server: "hexokit", WindowID: "@12"},
		},
		{
			name: "url uppercase default port encoded at and pane fragment",
			in:   "HTTPS://HK-Loom2.tail1234.ts.net:443/hexokit/%4012#%7",
			want: Ref{Kind: RefURL, Origin: "https://hk-loom2.tail1234.ts.net", Host: "hk-loom2.tail1234.ts.net", Server: "hexokit", WindowID: "@12", PaneID: "%7"},
		},
		{
			name: "url literal at sign and multi-digit pane",
			in:   "http://127.0.0.1:6124/work/@3#%12",
			want: Ref{Kind: RefURL, Origin: "http://127.0.0.1:6124", Host: "127.0.0.1", Server: "work", WindowID: "@3", PaneID: "%12"},
		},
		{
			name: "url http default port 80 and ipv6",
			in:   "http://[::1]:80/default/5",
			want: Ref{Kind: RefURL, Origin: "http://[::1]", Host: "::1", Server: "default", WindowID: "@5"},
		},
		{
			name: "workspace short window",
			in:   "hexokit/@12",
			want: Ref{Kind: RefWorkspaceShort, Server: "hexokit", WindowID: "@12"},
		},
		{
			name: "workspace short pane",
			in:   "hexokit/%7",
			want: Ref{Kind: RefWorkspaceShort, Server: "hexokit", PaneID: "%7"},
		},
		{
			name: "workspace short web slot",
			in:   "hexokit/@12/web/3",
			want: Ref{Kind: RefWorkspaceShort, Server: "hexokit", WindowID: "@12", Surface: "web", Index: 3},
		},
		{
			name: "host short window",
			in:   "loom2/hexokit/@12",
			want: Ref{Kind: RefHostShort, Host: "loom2", Server: "hexokit", WindowID: "@12"},
		},
		{
			name: "host short pane",
			in:   "loom2/hexokit/%7",
			want: Ref{Kind: RefHostShort, Host: "loom2", Server: "hexokit", PaneID: "%7"},
		},
		{
			name: "host short web slot",
			in:   "loom2/hexokit/@12/web/3",
			want: Ref{Kind: RefHostShort, Host: "loom2", Server: "hexokit", WindowID: "@12", Surface: "web", Index: 3},
		},
		{
			name: "bare window",
			in:   "@12",
			want: Ref{Kind: RefBare, WindowID: "@12"},
		},
		{
			name: "bare pane",
			in:   "%7",
			want: Ref{Kind: RefBare, PaneID: "%7"},
		},
		{
			name: "bare window web slot",
			in:   "@12/web/3",
			want: Ref{Kind: RefBare, WindowID: "@12", Surface: "web", Index: 3},
		},
		{
			name: "bare surface",
			in:   "web",
			want: Ref{Kind: RefBare, Surface: "web"},
		},
		{
			name: "bare surface slot",
			in:   "web/3",
			want: Ref{Kind: RefBare, Surface: "web", Index: 3},
		},
		{
			name: "bare slot integer",
			in:   "3",
			want: Ref{Kind: RefBare, Surface: "web", Index: 3},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseRef(tt.in)
			if err != nil {
				t.Fatalf("ParseRef(%q): %v", tt.in, err)
			}
			if got != tt.want {
				t.Fatalf("ParseRef(%q) = %+v, want %+v", tt.in, got, tt.want)
			}
		})
	}
}

func TestParseRefRejections(t *testing.T) {
	bad := []string{
		"https://user:pass@box.ts.net/hexokit/12",
		"https://user@box.ts.net/hexokit/12",
		"ftp://box.ts.net/hexokit/12",
		"rk://box/hexokit/12",
		"https://box.ts.net",
		"https://box.ts.net/",
		"https://box.ts.net/hexokit",
		"https://box.ts.net/hexokit/",
		"https://box.ts.net/hexokit/12/",
		"https://box.ts.net/hexokit/12/extra",
		"https://box.ts.net//hexokit/12",
		"https://box.ts.net/hexokit/12?x=1",
		"https://box.ts.net/hexokit/12?",
		"https://box.ts.net/hexokit%2Fevil/12",
		"https://box.ts.net/bad.server/12",
		"https://box.ts.net/hexokit/abc",
		"https://box.ts.net/hexokit/@",
		"https://box.ts.net/hexokit/%254012",
		"https://box.ts.net/hexokit/12#",
		"https://box.ts.net/hexokit/12#foo",
		"https://box.ts.net/hexokit/12#@12",
		"https://box.ts.net/hexokit/12#%foo",
		" https://box.ts.net/hexokit/12",
		"https://box.ts.net/hexokit/12\n",
		"https://box.ts.net:99999/hexokit/12",
		"a/b/c/@12",
		"bad.host/hexokit/@12",
		"-badhost/hexokit/@12",
		"loom2/bad.server/@12",
		"hexokit/%7/web",
		"hexokit/@12/tty/2",
		"hexokit/@12/web/17",
		"hexokit/@12/@3",
		"hexokit/%7/%8",
		"/hexokit/@12",
		"hexokit/@12/",
		"hexokit//@12",
		"%7/web",
		"=sess:win",
		"sess:win",
	}
	for _, in := range bad {
		if got, err := ParseRef(in); err == nil {
			t.Errorf("ParseRef(%q) = %+v, want error", in, got)
		}
	}
}

func TestLooksLikeRef(t *testing.T) {
	yes := []string{
		"@12",
		"@12/web/2",
		"=work:agent",
		"http://127.0.0.1:6124/work/12",
		"HTTPS://hk-loom2.tail1234.ts.net/hexokit/12#%7",
		"hexokit/@12",
		"loom2/hexokit/@12",
		"hexokit/%7",
		"loom2/hexokit/%7",
	}
	for _, in := range yes {
		if !LooksLikeRef(in) {
			t.Errorf("LooksLikeRef(%q) = false, want true", in)
		}
	}

	no := []string{
		"",
		"tty",
		"web",
		"h(tty,web)",
		"v(tty,h(code,web))",
		"split:tty,web",
		"tab:@2",
		"h(tty,tab:@2)",
	}
	for _, in := range no {
		if LooksLikeRef(in) {
			t.Errorf("LooksLikeRef(%q) = true, want false", in)
		}
	}
}

func TestFormatCanonicalURLAndRoundTrip(t *testing.T) {
	got, err := FormatCanonicalURL("HTTPS://HK-Loom2.tail1234.ts.net:443/", "hexokit", "@12", "%7")
	if err != nil {
		t.Fatalf("FormatCanonicalURL: %v", err)
	}
	want := "https://hk-loom2.tail1234.ts.net/hexokit/12#%7"
	if got != want {
		t.Fatalf("FormatCanonicalURL = %q, want %q", got, want)
	}
	parsed, err := ParseRef(got)
	if err != nil {
		t.Fatalf("ParseRef(%q): %v", got, err)
	}
	if parsed.Kind != RefURL || parsed.Origin != "https://hk-loom2.tail1234.ts.net" || parsed.Server != "hexokit" || parsed.WindowID != "@12" || parsed.PaneID != "%7" {
		t.Fatalf("round-trip parsed = %+v", parsed)
	}

	noPane, err := FormatCanonicalURL("http://127.0.0.1:6124", "default", "@3", "")
	if err != nil {
		t.Fatalf("FormatCanonicalURL without pane: %v", err)
	}
	if noPane != "http://127.0.0.1:6124/default/3" {
		t.Fatalf("FormatCanonicalURL without pane = %q", noPane)
	}

	for _, bad := range []struct {
		origin, server, win, pane string
	}{
		{"", "hexokit", "@1", ""},
		{"https://u:p@box", "hexokit", "@1", ""},
		{"https://box", "bad.server", "@1", ""},
		{"https://box", "hexokit", "1", ""},
		{"https://box", "hexokit", "@1", "bad"},
	} {
		if out, err := FormatCanonicalURL(bad.origin, bad.server, bad.win, bad.pane); err == nil {
			t.Errorf("FormatCanonicalURL(%+v) = %q, want error", bad, out)
		}
	}
}

func TestFormatShort(t *testing.T) {
	if got := FormatShort("loom2", "hexokit", "@12", ""); got != "loom2/hexokit/@12" {
		t.Errorf("FormatShort = %q, want loom2/hexokit/@12", got)
	}
	if got := FormatShort("loom2", "hexokit", "@12", "%7"); got != "loom2/hexokit/%7" {
		t.Errorf("FormatShort with pane = %q, want loom2/hexokit/%%7", got)
	}
	if got := FormatShort("", "hexokit", "@12", ""); got != "hexokit/@12" {
		t.Errorf("FormatShort without host = %q, want hexokit/@12", got)
	}
}
