package crowdsec

import (
	"context"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

// decisionCacheTTL bounds how stale a page can be. CrowdSec's decision list has no
// paging (a blocklist alone holds thousands of entries), so it is read once and
// every page, filter and sort is served from that copy until it expires, a decision
// is added or removed, or the person asks to refresh.
const decisionCacheTTL = 30 * time.Second

// unknownRemaining marks a duration CrowdSec returned in a form that cannot be read.
const unknownRemaining = time.Duration(math.MinInt64)

type decisionCache struct {
	mu        sync.Mutex
	items     []CrowdSecDecision
	remaining []time.Duration // parsed Duration of each item at fetchedAt, or unknownRemaining
	fetchedAt time.Time
}

func (c *decisionCache) invalidate() {
	c.mu.Lock()
	c.items, c.remaining, c.fetchedAt = nil, nil, time.Time{}
	c.mu.Unlock()
}

// DecisionQuery selects one page of decisions. Sort is value, type, origin,
// scope, scenario or remaining.
type DecisionQuery struct {
	Search   string
	Type     string
	Origin   string
	Scope    string
	Scenario string
	Sort     string
	Desc     bool
	Limit    int
	Offset   int
	Refresh  bool
}

// PagedDecision is a decision with the time left to it when the page was built.
type PagedDecision struct {
	ID       int64  `json:"id"`
	Origin   string `json:"origin"`
	Type     string `json:"type"`
	Scope    string `json:"scope"`
	Value    string `json:"value"`
	Duration string `json:"duration"`
	Scenario string `json:"scenario"`
	// RemainingSeconds is -1 when CrowdSec's duration could not be read.
	RemainingSeconds int64 `json:"remaining_seconds"`
}

func pagedDecision(d CrowdSecDecision, left int64) PagedDecision {
	return PagedDecision{ID: d.ID, Origin: d.Origin, Type: d.Type, Scope: d.Scope, Value: d.Value, Duration: d.Duration, Scenario: d.Scenario, RemainingSeconds: left}
}

// FacetCount is one filter value and how many decisions have it (before filtering).
type FacetCount struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

type DecisionFacets struct {
	Types     []FacetCount `json:"types"`
	Origins   []FacetCount `json:"origins"`
	Scopes    []FacetCount `json:"scopes"`
	Scenarios []FacetCount `json:"scenarios"`
}

type DecisionPage struct {
	Items []PagedDecision `json:"items"`
	// Total matches the filters; All is every active decision.
	Total     int            `json:"total"`
	All       int            `json:"all"`
	Limit     int            `json:"limit"`
	Offset    int            `json:"offset"`
	Facets    DecisionFacets `json:"facets"`
	FetchedAt string         `json:"fetched_at"`
}

var decisionSorts = map[string]bool{"": true, "value": true, "type": true, "origin": true, "scope": true, "scenario": true, "remaining": true}

// ValidDecisionSort reports whether a sort column is supported.
func ValidDecisionSort(column string) bool { return decisionSorts[column] }

// ListDecisionsPage returns one filtered, sorted page of the active decisions.
func (m *crowdsecManager) ListDecisionsPage(ctx context.Context, q DecisionQuery) (*DecisionPage, error) {
	items, remaining, fetchedAt, err := m.cachedDecisions(ctx, q.Refresh)
	if err != nil {
		return nil, err
	}
	elapsed := time.Since(fetchedAt)

	rows := make([]PagedDecision, 0, len(items))
	types, origins, scopes, scenarios := map[string]int{}, map[string]int{}, map[string]int{}, map[string]int{}
	search := strings.ToLower(strings.TrimSpace(q.Search))
	for i, d := range items {
		left := int64(-1)
		if remaining[i] != unknownRemaining {
			if r := remaining[i] - elapsed; r > 0 {
				left = int64(r / time.Second)
			} else {
				continue // expired since it was read
			}
		}
		types[d.Type]++
		origins[d.Origin]++
		scopes[d.Scope]++
		scenarios[d.Scenario]++
		if (q.Type != "" && d.Type != q.Type) || (q.Origin != "" && d.Origin != q.Origin) || (q.Scope != "" && d.Scope != q.Scope) ||
			(q.Scenario != "" && d.Scenario != q.Scenario) {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(d.Value+" "+d.Scenario+" "+d.Origin+" "+d.Type+" "+d.Scope), search) {
			continue
		}
		rows = append(rows, pagedDecision(d, left))
	}
	all := 0
	for _, n := range types {
		all += n
	}

	key := func(r PagedDecision) string {
		switch q.Sort {
		case "type":
			return r.Type
		case "origin":
			return r.Origin
		case "scope":
			return r.Scope
		case "scenario":
			return r.Scenario
		}
		return r.Value
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if q.Sort == "remaining" {
			if a.RemainingSeconds != b.RemainingSeconds {
				return (a.RemainingSeconds < b.RemainingSeconds) != q.Desc
			}
		} else if ka, kb := key(a), key(b); ka != kb {
			return naturalLess(ka, kb) != q.Desc
		}
		return a.ID < b.ID
	})

	page := &DecisionPage{Total: len(rows), All: all, Limit: q.Limit, Offset: q.Offset, FetchedAt: fetchedAt.UTC().Format(time.RFC3339)}
	page.Facets = DecisionFacets{Types: facetList(types), Origins: facetList(origins), Scopes: facetList(scopes), Scenarios: facetList(scenarios)}
	if q.Offset < len(rows) {
		end := min(q.Offset+q.Limit, len(rows))
		page.Items = rows[q.Offset:end]
	} else {
		page.Items = []PagedDecision{}
	}
	return page, nil
}

func (m *crowdsecManager) cachedDecisions(ctx context.Context, refresh bool) ([]CrowdSecDecision, []time.Duration, time.Time, error) {
	c := &m.decisionCache
	c.mu.Lock()
	defer c.mu.Unlock()
	if !refresh && c.items != nil && time.Since(c.fetchedAt) < decisionCacheTTL {
		return c.items, c.remaining, c.fetchedAt, nil
	}
	items, err := m.ListDecisions(ctx)
	if err != nil {
		return nil, nil, time.Time{}, err
	}
	if items == nil {
		items = []CrowdSecDecision{}
	}
	remaining := make([]time.Duration, len(items))
	for i, d := range items {
		remaining[i] = unknownRemaining
		if parsed, e := time.ParseDuration(d.Duration); e == nil {
			remaining[i] = parsed
		}
	}
	c.items, c.remaining, c.fetchedAt = items, remaining, time.Now()
	return c.items, c.remaining, c.fetchedAt, nil
}

func facetList(counts map[string]int) []FacetCount {
	out := make([]FacetCount, 0, len(counts))
	for v, n := range counts {
		if v != "" {
			out = append(out, FacetCount{Value: v, Count: n})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Value < out[j].Value
	})
	return out
}

// naturalLess orders text with embedded numbers by value, so 10.0.0.9 comes before 10.0.0.10.
func naturalLess(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	for a != "" && b != "" {
		da, db := leadingDigits(a), leadingDigits(b)
		if da != "" && db != "" {
			na, nb := strings.TrimLeft(da, "0"), strings.TrimLeft(db, "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			a, b = a[len(da):], b[len(db):]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func leadingDigits(s string) string {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return s[:i]
}
