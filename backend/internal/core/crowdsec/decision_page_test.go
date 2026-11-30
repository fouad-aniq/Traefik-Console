package crowdsec

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestDecisionPagesComeFromOneReadOfCrowdSec(t *testing.T) {
	var reads atomic.Int32
	var decisions []CrowdSecDecision
	for i := 1; i <= 120; i++ {
		d := CrowdSecDecision{ID: int64(i), Type: "ban", Scope: "Ip", Origin: "lists", Value: fmt.Sprintf("10.0.0.%d", i), Duration: fmt.Sprintf("%dh", i), Scenario: "firehol"}
		if i%10 == 0 {
			d.Origin, d.Scenario, d.Type = "crowdsec", "http-probing", "captcha"
		}
		decisions = append(decisions, d)
	}
	decisions = append(decisions, CrowdSecDecision{ID: 999, Type: "ban", Scope: "Range", Origin: "cscli", Value: "192.0.2.0/24", Duration: "-3s", Scenario: "manual"})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/decisions" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		reads.Add(1)
		_ = json.NewEncoder(w).Encode(decisions)
	}))
	defer server.Close()
	m := &crowdsecManager{store: noIntegration{}, secrets: noSecret{}, defaultLAPIURL: server.URL,
		settings: Settings{APIKey: "bouncer-secret", AlertLimit: 500}, httpClient: server.Client()}
	ctx := context.Background()

	page, err := m.ListDecisionsPage(ctx, DecisionQuery{Limit: 25})
	if err != nil {
		t.Fatal(err)
	}
	// The already-expired decision (-3s) is left out.
	if page.Total != 120 || page.All != 120 || len(page.Items) != 25 || page.Items[1].Value != "10.0.0.2" || page.Items[9].Value != "10.0.0.10" {
		t.Fatalf("first page = total %d all %d items %d (%v, %v)", page.Total, page.All, len(page.Items), page.Items[1].Value, page.Items[9].Value)
	}
	if page.Items[0].RemainingSeconds < 3590 || page.Items[0].RemainingSeconds > 3600 {
		t.Fatalf("remaining = %d", page.Items[0].RemainingSeconds)
	}
	if len(page.Facets.Types) != 2 || page.Facets.Types[0] != (FacetCount{"ban", 108}) || page.Facets.Origins[1] != (FacetCount{"crowdsec", 12}) {
		t.Fatalf("facets = %+v", page.Facets)
	}

	last, _ := m.ListDecisionsPage(ctx, DecisionQuery{Limit: 25, Offset: 100})
	if len(last.Items) != 20 {
		t.Fatalf("last page has %d items", len(last.Items))
	}
	filtered, _ := m.ListDecisionsPage(ctx, DecisionQuery{Type: "captcha", Search: "probing", Sort: "remaining", Desc: true, Limit: 5})
	if filtered.Total != 12 || filtered.All != 120 || filtered.Items[0].ID != 120 || filtered.Items[4].ID != 80 {
		t.Fatalf("filtered = %+v", filtered)
	}
	byScenario, _ := m.ListDecisionsPage(ctx, DecisionQuery{Scenario: "http-probing", Limit: 25})
	if byScenario.Total != 12 || byScenario.Facets.Scenarios[0] != (FacetCount{"firehol", 108}) || byScenario.Facets.Scenarios[1] != (FacetCount{"http-probing", 12}) {
		t.Fatalf("scenario filter = total %d, facets %+v", byScenario.Total, byScenario.Facets.Scenarios)
	}
	if reads.Load() != 1 {
		t.Fatalf("CrowdSec was read %d times for four pages", reads.Load())
	}

	if _, err = m.ListDecisionsPage(ctx, DecisionQuery{Limit: 25, Refresh: true}); err != nil || reads.Load() != 2 {
		t.Fatalf("refresh did not read CrowdSec again (%d reads, %v)", reads.Load(), err)
	}
	m.decisionCache.invalidate()
	if _, _ = m.ListDecisionsPage(ctx, DecisionQuery{Limit: 25}); reads.Load() != 3 {
		t.Fatalf("an invalidated cache was reused (%d reads)", reads.Load())
	}
}

func TestNaturalOrderSortsAddressesByValue(t *testing.T) {
	if !naturalLess("10.0.0.9", "10.0.0.10") || naturalLess("10.0.0.10", "10.0.0.9") || !naturalLess("a2", "b1") || !naturalLess("ab", "abc") {
		t.Fatal("natural order is wrong")
	}
}
