package redaction

import (
	"strings"
	"testing"
)

func TestOnlyCredentialHeadersAreMasked(t *testing.T) {
	src := `http:
  middlewares:
    secure-headers:
      headers:
        customResponseHeaders:
          X-Robots-Tag: none,noarchive
          X-XSS-Protection: "0"
          server: ""
          Set-Cookie: session=abc
        customRequestHeaders:
          Authorization: Bearer s3cr3t
          X-Api-Key: k3y
          X-Auth-Token: t0k
          X-Forwarded-Proto: https
`
	got := YAML([]byte(src))
	for _, want := range []string{"X-Robots-Tag: none,noarchive", `X-XSS-Protection: "0"`, `server: ""`, "X-Forwarded-Proto: https"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	for _, secret := range []string{"session=abc", "s3cr3t", "k3y", "t0k"} {
		if strings.Contains(got, secret) {
			t.Errorf("%q leaked in:\n%s", secret, got)
		}
	}

	api := Value(map[string]any{"type": "headers", "spec": map[string]any{
		"customResponseHeaders": map[string]any{"X-Robots-Tag": "none", "Cookie": "a=b"},
	}}).(map[string]any)["spec"].(map[string]any)["customResponseHeaders"].(map[string]any)
	if api["X-Robots-Tag"] != "none" || api["Cookie"] != "[redacted]" {
		t.Errorf("API spec headers = %v", api)
	}
}
