package engine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/traefik-console/internal/models"
)

func domainRow(name, main, ep string) models.ConfigItemRow {
	raw, _ := json.Marshal(models.DomainConfig{Name: name, Main: main, SANs: []string{"www." + main}, Method: "resolver", Resolver: "le", EntryPoint: ep, State: "verified"})
	return models.ConfigItemRow{ID: "domain:" + name, Kind: models.KindDomain, Name: name, Scope: models.ScopeDynamic, Payload: raw}
}

func (f *fixture) domain(t *testing.T, name string) *models.DomainConfig {
	t.Helper()
	row := f.item(t, models.KindDomain, name)
	if row == nil {
		return nil
	}
	var d models.DomainConfig
	if e := json.Unmarshal(row.Payload, &d); e != nil {
		t.Fatal(e)
	}
	return &d
}

// Editing console-domains.yml by hand and adopting it must change the domains:
// otherwise the page keeps the old values and the next write puts them back.
func TestAdoptReadsAnEditedDomainsFileBack(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.apply(t, upsert(resolverRow(t, "le", "ops@example.invalid")))
	f.apply(t, upsert(domainRow("example-com", "example.com", "websecure"), domainRow("example-org", "example.org", "websecure")))

	file, e := f.files.ReadConsoleDomainsConfig()
	if e != nil {
		t.Fatal(e)
	}
	edited := strings.Replace(string(file), "probe_entry_point: websecure", "probe_entry_point: web-secure", 1)
	if e = f.files.WriteConsoleDomainsConfig([]byte(edited)); e != nil {
		t.Fatal(e)
	}
	if state, _ := f.ops.State(ctx); !state.Drifted {
		t.Fatal("setup: the edit should be reported as drift")
	}
	if _, e = f.ops.Adopt(ctx); e != nil {
		t.Fatal(e)
	}
	if d := f.domain(t, "example-com"); d == nil || d.EntryPoint != "web-secure" || d.State != "configured_unverified" {
		t.Fatalf("edited domain = %+v", d)
	}
	if d := f.domain(t, "example-org"); d == nil || d.EntryPoint != "websecure" || d.State != "verified" {
		t.Fatalf("untouched domain changed: %+v", d)
	}
	if state, _ := f.ops.State(ctx); state.Drifted {
		t.Fatal("still drifted after adopting")
	}

	// The next write keeps the edit instead of restoring the old value.
	f.apply(t, upsert(serviceRow("app", "http://app.invalid")))
	if after, _ := f.files.ReadConsoleDomainsConfig(); !strings.Contains(string(after), "probe_entry_point: web-secure") {
		t.Fatalf("the next write lost the adopted edit:\n%s", after)
	}
}

func TestAdoptRefusesADomainsFileItCannotUse(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.apply(t, upsert(resolverRow(t, "le", "ops@example.invalid")))
	f.apply(t, upsert(domainRow("example-com", "example.com", "websecure")))
	for _, bad := range []string{
		"version: 1\ndomains:\n  example-com:\n    main: example.com\n    method: resolver\n    resolver: missing\n",
		"version: 1\ndomains:\n  example-com:\n    main: example.com\n    method: resolver\n    resolver: le\n    entrypoint: web-secure\n",
	} {
		if e := f.files.WriteConsoleDomainsConfig([]byte(bad)); e != nil {
			t.Fatal(e)
		}
		if _, e := f.ops.Adopt(ctx); !errors.Is(e, ErrDomainsFileInvalid) {
			t.Fatalf("Adopt(%q) = %v, want ErrDomainsFileInvalid", bad, e)
		}
		if state, _ := f.ops.State(ctx); !state.Drifted {
			t.Fatal("a refused adopt must leave the drift in place")
		}
		if d := f.domain(t, "example-com"); d == nil || d.Resolver != "le" {
			t.Fatalf("a refused adopt changed the domain: %+v", d)
		}
	}
}
