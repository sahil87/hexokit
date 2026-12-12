package loginshell

import "testing"

func TestParsePasswd(t *testing.T) {
	cases := []struct {
		in        string
		want      string
		wantFound bool
	}{
		{"sahil:x:1000:1000:Sahil,,,:/home/sahil:/usr/bin/fish\n", "/usr/bin/fish", true},
		{"sahil:x:1000:1000::/home/sahil:\n", "", true},
		{"garbage", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		if got, found := ParsePasswd([]byte(c.in)); got != c.want || found != c.wantFound {
			t.Errorf("ParsePasswd(%q) = %q, %v; want %q, %v", c.in, got, found, c.want, c.wantFound)
		}
	}
}

func TestParseDscl(t *testing.T) {
	cases := []struct {
		in     string
		want   string
		wantOK bool
	}{
		{"UserShell: /bin/zsh\n", "/bin/zsh", true},
		{"RealName: X\nUserShell:   /opt/homebrew/bin/fish  \n", "/opt/homebrew/bin/fish", true},
		{"UserShell: zsh\n", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		if got, ok := ParseDscl([]byte(c.in)); got != c.want || ok != c.wantOK {
			t.Errorf("ParseDscl(%q) = %q, %v; want %q, %v", c.in, got, ok, c.want, c.wantOK)
		}
	}
}
