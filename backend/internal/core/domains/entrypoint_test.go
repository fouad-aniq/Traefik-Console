package domains

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/traefik-console/internal/models"
)

// A Traefik whose HTTPS entrypoint is called web-secure, as in many existing setups.
type fakeEntryPoints []string

func (f fakeEntryPoints) ListEntryPoints(context.Context) ([]models.UIResource[models.EntryPointConfig], error) {
	out := []models.UIResource[models.EntryPointConfig]{}
	for _, name := range f {
		c := models.EntryPointConfig{Name: name, Protocol: "tcp", Port: 8080}
		if name == "web-secure" {
			c.Port, c.HTTP = 443, &models.EntryPointHTTP{TLS: &models.EntryPointTLS{}}
		}
		out = append(out, models.UIResource[models.EntryPointConfig]{Name: name, Config: c})
	}
	return out, nil
}

func TestNewDomainsUseTraefiksHTTPSEntryPoint(t *testing.T) {
	store := newStubStore(dnsResolverRow(t, "le", "dns01"))
	mgr := NewDomainManager(store, stubFiles{}, nil, fakeApplier{store}, WithEntryPoints(fakeEntryPoints{"traefik", "web-secure"}))
	if _, err := mgr.SaveDomain(context.Background(), "zone", models.DomainConfig{Main: "example.com", Method: "resolver", Resolver: "le"}, models.WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	var saved models.DomainConfig
	_ = json.Unmarshal(store.items["domain:zone"].Payload, &saved)
	if saved.EntryPoint != "web-secure" {
		t.Fatalf("entrypoint %q", saved.EntryPoint)
	}
	// Without a known HTTPS entrypoint, the bundles' name stays the default.
	store = newStubStore(dnsResolverRow(t, "le", "dns01"))
	mgr = NewDomainManager(store, stubFiles{}, nil, fakeApplier{store})
	if _, err := mgr.SaveDomain(context.Background(), "zone", models.DomainConfig{Main: "example.com", Method: "resolver", Resolver: "le"}, models.WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal(store.items["domain:zone"].Payload, &saved)
	if saved.EntryPoint != "websecure" {
		t.Fatalf("default entrypoint %q", saved.EntryPoint)
	}
}

// Domains saved by older versions say "websecure" even where Traefik calls it web-secure: the
// check still connects, to the HTTPS entrypoint's target.
func TestCheckFindsTheTargetOfAnOlderDomain(t *testing.T) {
	srv := startTLSTarget(t, "portainer.example.com")
	rows := []*models.ConfigItemRow{zoneRow(t, "example.com"), routerRow(t, "portainer", "zone", "portainer.example.com")}
	for name, setup := range map[string]struct {
		targets map[string]string
		eps     EntryPointLister
	}{
		"the HTTPS entrypoint's target": {map[string]string{"web-secure": srv.addr, "other": "127.0.0.1:1"}, fakeEntryPoints{"traefik", "web-secure", "other"}},
		"the only target":               {map[string]string{"web-secure": srv.addr}, nil},
	} {
		store := newStubStore(rows...)
		mgr := NewDomainManager(store, stubFiles{}, setup.targets, fakeApplier{store}, WithEntryPoints(setup.eps))
		res, err := mgr.ProbeDomain(context.Background(), "zone")
		if err != nil || res.State != "observed" || res.Address != srv.addr {
			t.Fatalf("%s: %+v %v", name, res, err)
		}
	}
}

// An entrypoint Traefik has, but with no target, is never checked through another listener.
func TestCheckSaysWhichTargetIsMissing(t *testing.T) {
	srv := startTLSTarget(t, "portainer.example.com")
	zone := activeRow(t, models.KindDomain, "zone", models.DomainConfig{Name: "zone", Main: "example.com", Method: "resolver", Resolver: "le", EntryPoint: "internal"})
	store := newStubStore(zone, routerRow(t, "portainer", "zone", "portainer.example.com"))
	mgr := NewDomainManager(store, stubFiles{}, map[string]string{"web-secure": srv.addr}, fakeApplier{store}, WithEntryPoints(fakeEntryPoints{"web-secure", "internal"}))
	res, err := mgr.ProbeDomain(context.Background(), "zone")
	if err != nil || res.State != "unreachable" || !strings.Contains(res.Error, "TRAEFIK_PROBE_TARGETS (internal=host:port)") || srv.lastSNI() != "" {
		t.Fatalf("%+v %v", res, err)
	}
}
