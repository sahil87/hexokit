package tailnet

import (
	"context"
	"errors"
	"testing"

	"hexokit/internal/testutil"
)

func TestDetectHostTailscaleServe(t *testing.T) {
	cases := []struct {
		name string
		port int
		json string
		err  error
		want string
	}{
		{
			name: "matches 127.0.0.1 without trailing slash",
			port: 6123,
			json: `{"Web":{"box.tail1234.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:6123"}}}}}`,
			want: "https://box.tail1234.ts.net",
		},
		{
			name: "matches localhost with trailing slash and trailing dot",
			port: 6123,
			json: `{"Web":{"box.tail1234.ts.net.:443":{"Handlers":{"/":{"Proxy":"http://localhost:6123/"}}}}}`,
			want: "https://box.tail1234.ts.net",
		},
		{
			name: "matches ipv6 loopback",
			port: 6123,
			json: `{"Web":{"box.tail1234.ts.net:443":{"Handlers":{"/":{"Proxy":"http://[::1]:6123"}}}}}`,
			want: "https://box.tail1234.ts.net",
		},
		{
			name: "matches foreground serve config",
			port: 6123,
			json: `{"Foreground":{"sess1":{"Web":{"fg.tail1234.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:6123"}}}}}}}`,
			want: "https://fg.tail1234.ts.net",
		},
		{
			name: "ignores non-443 port",
			port: 6123,
			json: `{"Web":{"box.tail1234.ts.net:8443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:6123"}}}}}`,
			want: "",
		},
		{
			name: "ignores different target port",
			port: 6123,
			json: `{"Web":{"box.tail1234.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:3000"}}}}}`,
			want: "",
		},
		{
			name: "ignores non-loopback target",
			port: 6123,
			json: `{"Web":{"box.tail1234.ts.net:443":{"Handlers":{"/":{"Proxy":"http://10.0.0.5:6123"}}}}}`,
			want: "",
		},
		{
			name: "handles command error silently",
			port: 6123,
			err:  errors.New("exit status 1"),
			want: "",
		},
		{
			name: "handles malformed json silently",
			port: 6123,
			json: `not-json`,
			want: "",
		},
		{
			name: "handles zero port",
			port: 0,
			json: `{"Web":{"box.tail1234.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:6123"}}}}}`,
			want: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := detectHostTailscaleServe(context.Background(), tc.port, func(context.Context) ([]byte, error) {
				if tc.err != nil {
					return nil, tc.err
				}
				return []byte(tc.json), nil
			})
			if got != tc.want {
				t.Errorf("detectHostTailscaleServe() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDetectHostTailscaleServeBinaryIntegration(t *testing.T) {
	t.Run("missing binary returns empty", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		if got := DetectHostTailscaleServe(context.Background(), 6123); got != "" {
			t.Errorf("got %q, want empty", got)
		}
	})

	t.Run("stub tailscale binary matches port", func(t *testing.T) {
		dir := t.TempDir()
		testutil.WriteStub(t, dir, "tailscale", "#!/bin/sh\nif [ \"$1\" = \"serve\" ] && [ \"$2\" = \"status\" ] && [ \"$3\" = \"--json\" ]; then\n  echo '{\"Web\":{\"box.tail1234.ts.net:443\":{\"Handlers\":{\"/\":{\"Proxy\":\"http://127.0.0.1:6123\"}}}}}'\n  exit 0\nfi\nexit 1\n")
		t.Setenv("PATH", dir)
		if got := DetectHostTailscaleServe(context.Background(), 6123); got != "https://box.tail1234.ts.net" {
			t.Errorf("got %q, want https://box.tail1234.ts.net", got)
		}
	})
}
