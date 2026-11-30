package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Page addresses load the app (its index); assets and the API keep their own routes.
func TestPageAddressesServeTheApp(t *testing.T) {
	web := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("web:" + r.URL.Path)) })
	mux := (&Server{deps: Dependencies{Web: web}}).routes()
	for path, want := range map[string]string{
		"/": "web:/", "/routers": "web:/", "/changes/history/12": "web:/", "/settings/security/providers/new": "web:/",
		"/login?error=x": "web:/", "/assets/app.js": "web:/assets/app.js",
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Body.String() != want {
			t.Fatalf("%s: %d %q", path, w.Code, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/nothing-here", nil))
	if w.Code != 404 {
		t.Fatalf("unknown path: %d", w.Code)
	}
}
