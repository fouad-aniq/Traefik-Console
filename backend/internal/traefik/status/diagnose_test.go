package status

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The start-up check tells a Traefik without an API route (404) from nothing listening.
func TestDiagnoseSaysWhyTheAPICannotBeRead(t *testing.T) {
	noAPI := httptest.NewServer(http.NotFoundHandler())
	defer noAPI.Close()
	if err := NewObservationClient(noAPI.URL).Diagnose(context.Background()); err == nil || !strings.Contains(err.Error(), "404") || !strings.Contains(err.Error(), "does not serve its API") {
		t.Fatalf("404: %v", err)
	}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/rawdata" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"routers":{}}`))
	}))
	if err := NewObservationClient(api.URL).Diagnose(context.Background()); err != nil {
		t.Fatalf("working API: %v", err)
	}
	api.Close()
	if err := NewObservationClient(api.URL).Diagnose(context.Background()); err == nil || !strings.Contains(err.Error(), "unreachable at "+api.URL) {
		t.Fatalf("nothing listening: %v", err)
	}
	if !strings.Contains(APIHint, "api@internal") || !strings.Contains(APIHint, "api.insecure") {
		t.Fatal(APIHint)
	}
}
