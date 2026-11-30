// Package consoleroute creates the Console's own service and route as managed resources, once.
//
// The Console creates a service and a route named "console" through the same managers as the
// Services and Routes pages: they are written to the YAML and the database and can then be edited
// like any other (middlewares, domain, certificate resolver...).
//
//   - When Traefik reports the bootstrap router of the shipped bundles (management.yml), the route
//     copies it, with a priority above it; the bootstrap router stays as a fallback.
//   - Otherwise the route is built from the Console's settings: every CONSOLE_HOST on the HTTPS entrypoint
//     found in Traefik's static configuration, to the Console at CONSOLE_UPSTREAM.
//
// Nothing is created when another route already serves one of the CONSOLE_HOST addresses.
package consoleroute

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/traefik-console/internal/core/entrypoints"
	"github.com/traefik-console/internal/models"
)

const (
	// Name of the managed service and route.
	Name = "console"
	// BootstrapName is the router and service in the shipped management.yml.
	BootstrapName = "console-bootstrap"
	// SettingKey remembers the seeding: a route the operator deleted or renamed is never recreated.
	SettingKey = "console_route_seeded"
)

type Settings interface {
	GetSetting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
}

type Services interface {
	ListServices(ctx context.Context) ([]models.UIResource[models.ServiceConfig], error)
	UpsertService(ctx context.Context, name string, input models.ServiceConfig, opts models.WriteOptions) (*models.WriteResult[models.ServiceConfig], error)
}

type EntryPoints interface {
	ListEntryPoints(ctx context.Context) ([]models.UIResource[models.EntryPointConfig], error)
}

// Config comes from the Console's settings.
type Config struct {
	Hosts    []string // CONSOLE_HOST (a port, if any, is dropped)
	Upstream string   // how Traefik reaches the Console, e.g. http://console:8081
}

type Routers interface {
	ListRouters(ctx context.Context) ([]models.UIResource[models.RouterConfig], error)
	UpsertRouter(ctx context.Context, name string, input models.RouterConfig, opts models.WriteOptions) (*models.WriteResult[models.RouterConfig], error)
}

// ErrNotReady means Traefik has not reported the bootstrap service yet; try again later.
var ErrNotReady = errors.New("console route: bootstrap service not observed yet")

var hostRule = regexp.MustCompile("^Host\\(`([^`]+)`\\)$")

func same(name, want string) bool { return strings.TrimSuffix(name, "@file") == want }

// Seed creates the managed service and route when they are due. It returns done=true when there
// is nothing left to do on this start: seeded now or earlier, a "console" route or another route
// for CONSOLE_HOST already exists, or there is nothing to build the route from.
func Seed(ctx context.Context, cfg Config, settings Settings, services Services, routers Routers, entryPoints EntryPoints) (bool, error) {
	if v, err := settings.GetSetting(ctx, SettingKey); err != nil {
		return false, err
	} else if v != "" {
		return true, nil
	}
	allRouters, err := routers.ListRouters(ctx)
	if err != nil {
		return false, err
	}
	var hosts []string
	for _, h := range cfg.Hosts {
		if h = hostOnly(h); h != "" && !slices.Contains(hosts, h) {
			hosts = append(hosts, h)
		}
	}
	var bootstrap *models.UIResource[models.RouterConfig]
	servedElsewhere := false
	for i, r := range allRouters {
		if same(r.Name, Name) {
			return true, settings.SetSetting(ctx, SettingKey, "existing")
		}
		if same(r.Name, BootstrapName) && r.Origin == "external" {
			bootstrap = &allRouters[i]
		} else if slices.ContainsFunc(hosts, func(h string) bool { return strings.Contains(r.Config.Rule, "`"+h+"`") }) {
			servedElsewhere = true
		}
	}
	var route models.RouterConfig
	var upstream []models.ServerEndpoint
	switch {
	case bootstrap != nil && bootstrap.Config.Rule != "":
		route = routeFrom(bootstrap.Config)
	case servedElsewhere:
		// The operator's own route (Docker labels, a file...) already serves the Console.
		return true, settings.SetSetting(ctx, SettingKey, "existing")
	case len(hosts) == 0 || cfg.Upstream == "":
		return true, nil
	default:
		eps, err := entryPoints.ListEntryPoints(ctx)
		if err != nil {
			return false, err
		}
		ep := entrypoints.HTTPSEntryPoint(eps)
		if ep == "" {
			return true, nil
		}
		route = models.RouterConfig{EntryPoints: []string{ep}, Domains: hosts, Service: Name, TLS: &models.RouterTLS{Enabled: true}}
		upstream = []models.ServerEndpoint{{URL: cfg.Upstream}}
	}
	allServices, err := services.ListServices(ctx)
	if err != nil {
		return false, err
	}
	var target, existing *models.UIResource[models.ServiceConfig]
	for i, s := range allServices {
		switch {
		case same(s.Name, Name):
			existing = &allServices[i]
		case same(s.Name, BootstrapName) && s.Origin == "external":
			target = &allServices[i]
		}
	}
	if existing == nil {
		if upstream == nil {
			if target == nil {
				return false, ErrNotReady
			}
			for _, s := range target.Config.Servers {
				if s.URL != "" {
					upstream = append(upstream, models.ServerEndpoint{URL: s.URL})
				}
			}
			if len(upstream) == 0 {
				return false, ErrNotReady
			}
		}
		if _, err = services.UpsertService(ctx, Name, models.ServiceConfig{Servers: upstream}, models.WriteOptions{}); err != nil {
			return false, err
		}
	}
	if _, err = routers.UpsertRouter(ctx, Name, route, models.WriteOptions{}); err != nil {
		return false, err
	}
	return true, settings.SetSetting(ctx, SettingKey, "seeded")
}

func hostOnly(h string) string {
	h = strings.TrimSpace(h)
	if strings.Contains(h, ":") && !strings.HasPrefix(h, "[") {
		h, _, _ = strings.Cut(h, ":")
	}
	return h
}

// routeFrom copies the bootstrap router: same match, entry points and TLS, the managed service, and
// a priority above the bootstrap router (whose default priority is its rule length).
func routeFrom(b models.RouterConfig) models.RouterConfig {
	out := models.RouterConfig{
		EntryPoints: append([]string(nil), b.EntryPoints...),
		Service:     Name,
		Priority:    len(b.Rule) + 1,
	}
	if b.Priority >= out.Priority {
		out.Priority = b.Priority + 1
	}
	if domains := ruleHosts(b.Rule); domains != nil {
		out.Domains = domains
	} else {
		out.CustomRule = b.Rule
	}
	if b.TLS != nil {
		out.TLS = &models.RouterTLS{Enabled: true, CertResolver: b.TLS.CertResolver, Options: b.TLS.Options}
	}
	return out
}

// ruleHosts reads a rule made only of Host(`a`) || Host(`b`)..., as the bootstrap router writes
// for several CONSOLE_HOST addresses. Any other rule returns nil.
func ruleHosts(rule string) []string {
	var out []string
	for _, part := range strings.Split(rule, "||") {
		m := hostRule.FindStringSubmatch(strings.TrimSpace(part))
		if m == nil {
			return nil
		}
		out = append(out, m[1])
	}
	return out
}

// Run seeds in the background, retrying while Traefik is not ready or a write fails (for example
// while another operation runs), until done or ctx ends.
func Run(ctx context.Context, cfg Config, settings Settings, services Services, routers Routers, entryPoints EntryPoints, every time.Duration, attempts int, logf func(string, ...any)) {
	for i := 0; i < attempts; i++ {
		done, err := Seed(ctx, cfg, settings, services, routers, entryPoints)
		if done {
			if err != nil {
				logf("console route: %v", err)
			}
			return
		}
		if i == attempts-1 {
			logf("console route not created after %d attempts: %v", attempts, err)
			return
		}
		timer := time.NewTimer(every)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
