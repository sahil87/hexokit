package shellq

import "testing"

func TestQuoteArgvBare(t *testing.T) {
	cases := []struct {
		in   []string
		want string
	}{
		{nil, ""},
		{[]string{"codex", "-m", "gpt-6-astra", "-c", "model_reasoning_effort=high"}, "codex -m gpt-6-astra -c 'model_reasoning_effort=high'"},
		{[]string{"claude", "--dangerously-skip-permissions", "-n", "my repo"}, "claude --dangerously-skip-permissions -n 'my repo'"},
		{[]string{"/opt/bin/claude", "--model", "Kimi 3.1 Pro"}, "/opt/bin/claude --model 'Kimi 3.1 Pro'"},
		{[]string{"a", "it's", "$HOME", ""}, `a 'it'\''s' '$HOME' ''`},
	}
	for _, tc := range cases {
		if got := QuoteArgvBare(tc.in); got != tc.want {
			t.Errorf("QuoteArgvBare(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
