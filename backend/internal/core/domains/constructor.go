package domains

import (
	"context"

	"github.com/traefik-console/internal/db"
	"github.com/traefik-console/internal/engine"
	"github.com/traefik-console/internal/models"
	"github.com/traefik-console/internal/traefik/status"
)

type domainManager struct {
	store        db.ItemReader
	files        staticConfigReader
	acmeObserver *status.ACMEObserver
	entryPoints  EntryPointLister

	probeTargets map[string]string
	applier      engine.Applier
}

// EntryPointLister lists Traefik's entrypoints (the Entrypoints page's list).
type EntryPointLister interface {
	ListEntryPoints(ctx context.Context) ([]models.UIResource[models.EntryPointConfig], error)
}

// Option configures a domain manager.
type Option func(*domainManager)

// WithACMEObserver reads Let's Encrypt certificates from Traefik's ACME storage.
func WithACMEObserver(o *status.ACMEObserver) Option {
	return func(m *domainManager) { m.acmeObserver = o }
}

// WithEntryPoints lets domains default to Traefik's HTTPS entrypoint, whatever its name.
func WithEntryPoints(l EntryPointLister) Option { return func(m *domainManager) { m.entryPoints = l } }

func NewDomainManager(store db.ItemReader, filesMgr staticConfigReader, probeTargets map[string]string, applier engine.Applier, opts ...Option) DomainManager {
	m := &domainManager{
		store: store,
		files: filesMgr,

		probeTargets: probeTargets,
		applier:      applier,
	}
	for _, o := range opts {
		o(m)
	}
	return m
}

type staticConfigReader interface{ ReadStaticConfig() ([]byte, error) }
