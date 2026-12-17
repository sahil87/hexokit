package hosts

import "testing"

func TestParseLinkFailureCode(t *testing.T) {
	cases := []struct {
		raw     string
		want    LinkFailureCode
		wantErr bool
	}{
		{"", LinkFailureNone, false},
		{"peer_unreachable", LinkFailurePeerUnreachable, false},
		{"peer_forbidden", LinkFailurePeerForbidden, false},
		{"unknown", LinkFailureNone, true},
		{"PEER_UNREACHABLE", LinkFailureNone, true},
	}
	for _, tc := range cases {
		got, err := ParseLinkFailureCode(tc.raw)
		if (err != nil) != tc.wantErr {
			t.Errorf("ParseLinkFailureCode(%q) err = %v, wantErr %v", tc.raw, err, tc.wantErr)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseLinkFailureCode(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestFormatFallbackAddCommand(t *testing.T) {
	cases := []struct {
		selfURL string
		name    string
		want    string
	}{
		{"https://hk-dev-ws-sahil-05.bat-ordinal.ts.net", "", "xk hosts add https://hk-dev-ws-sahil-05.bat-ordinal.ts.net"},
		{"https://hk-dev-ws-sahil-05.bat-ordinal.ts.net", "ws-05", "xk hosts add https://hk-dev-ws-sahil-05.bat-ordinal.ts.net --name ws-05"},
		{"  https://hk-b.tail1234.ts.net  ", "  box-b  ", "xk hosts add https://hk-b.tail1234.ts.net --name box-b"},
		{"", "ws-05", ""},
		{"   ", "", ""},
	}
	for _, tc := range cases {
		if got := FormatFallbackAddCommand(tc.selfURL, tc.name); got != tc.want {
			t.Errorf("FormatFallbackAddCommand(%q, %q) = %q, want %q", tc.selfURL, tc.name, got, tc.want)
		}
	}
}
