package status

import (
	"encoding/json"
	"testing"
)

// Traefik's API leaves out false, empty and zero fields (omitempty). A middleware
// saved with "frameDeny": false must still count as loaded.
func TestFalseAndEmptyFieldsMatchWhatTraefikLeavesOut(t *testing.T) {
	var want, traefik any
	_ = json.Unmarshal([]byte(`{"headers":{"contentTypeNosniff":true,"frameDeny":false,"sslRedirect":false,
		"customResponseHeaders":{"server":"","X-XSS-Protection":"0"},"accessControlAllowMethods":[],
		"customRequestHeaders":{},"stsSeconds":63072000,"hostsProxyHeaders":null,"accessControlMaxAge":0}}`), &want)
	_ = json.Unmarshal([]byte(`{"headers":{"contentTypeNosniff":true,
		"customResponseHeaders":{"server":"","X-XSS-Protection":"0"},"stsSeconds":63072000}}`), &traefik)
	if !desiredSubset(want, traefik, "") {
		t.Fatal("false/empty/zero fields that Traefik omits should match")
	}

	// A real difference is still a difference.
	var other any
	_ = json.Unmarshal([]byte(`{"headers":{"contentTypeNosniff":true,"frameDeny":true,
		"customResponseHeaders":{"server":"","X-XSS-Protection":"0"},"stsSeconds":63072000}}`), &other)
	if desiredSubset(want, other, "") {
		t.Fatal("frameDeny false must not match frameDeny true")
	}
	_ = json.Unmarshal([]byte(`{"headers":{"contentTypeNosniff":true}}`), &other)
	var nonzero any
	_ = json.Unmarshal([]byte(`{"headers":{"contentTypeNosniff":true,"frameDeny":true}}`), &nonzero)
	if desiredSubset(nonzero, other, "") {
		t.Fatal("a true field Traefik doesn't report is not loaded")
	}
}
