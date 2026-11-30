package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/traefik-console/internal/config/domains"
	"github.com/traefik-console/internal/models"
	"github.com/traefik-console/internal/traefik/routing"
	"github.com/traefik-console/internal/traefik/status"
)

// initializeDomainFile writes the console domains file once, the first time the
// console runs. A file that is missing or different later is reported as drift
// (and fixed by restore or adopt), never silently rewritten here.
func (c *operations) initializeDomainFile(ctx context.Context) error {
	b, err := c.files.ReadConsoleDomainsConfig()
	if err != nil {
		return err
	}
	if b == nil {
		initialized, err := c.store.GetSetting(ctx, "console_domains_initialized")
		if err != nil {
			return err
		}
		if initialized == "1" {
			return nil
		}
		rows, err := c.store.ListAllItems(ctx)
		if err != nil {
			return err
		}
		if b, err = renderDomains(rows); err != nil {
			return err
		}
		if err = c.files.WriteConsoleDomainsConfig(b); err != nil {
			return err
		}
	}
	return c.store.SetSetting(ctx, "console_domains_initialized", "1")
}

// ErrDomainsFileInvalid: an adopted console-domains.yml cannot become Console's domains.
var ErrDomainsFileInvalid = errors.New("console-domains.yml cannot be adopted")

type domainsFileError struct{ reason string }

func (e domainsFileError) Error() string { return ErrDomainsFileInvalid.Error() + ": " + e.reason }
func (e domainsFileError) Unwrap() error { return ErrDomainsFileInvalid }

var domainNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,62}$`)

// domainsFromFile turns an edited console-domains.yml into the domain changes that
// make Console's records match it. Fields the file does not hold (the verification
// state) are kept for unchanged domains. A domain still used by a router cannot
// be removed, and a referenced resolver or certificate must exist.
func domainsFromFile(items []models.ConfigItemRow, static, file []byte) (models.Mutation, error) {
	m := models.Mutation{Kind: models.OpAdopt, Summary: "Adopt console-domains.yml"}
	parsed, err := domains.Parse(file)
	if err != nil {
		return m, domainsFileError{err.Error()}
	}
	current := map[string]models.ConfigItemRow{}
	resolvers, certificates := map[string]bool{}, map[string]bool{}
	usedBy := map[string][]string{}
	for _, row := range items {
		switch row.Kind {
		case models.KindDomain:
			current[row.Name] = row
		case models.KindResolver:
			resolvers[row.Name] = true
		case models.KindTLS:
			certificates[row.Name] = true
		case models.KindRouter:
			var r models.RouterConfig
			if json.Unmarshal(row.Payload, &r) == nil {
				for _, d := range r.DomainNames() {
					usedBy[d] = append(usedBy[d], row.Name)
				}
			}
		}
	}
	if snap, e := status.DiscoverStatic(static); e == nil && snap != nil {
		for name := range snap.Resolvers {
			resolvers[name] = true
		}
	}

	inFile := map[string]bool{}
	for _, d := range parsed {
		inFile[d.Name] = true
		if !domainNamePattern.MatchString(d.Name) {
			return m, domainsFileError{fmt.Sprintf("%q is not a valid domain name (lowercase letters, digits, - and _)", d.Name)}
		}
		main, sans, e := routing.NormalizeSANs(d.Main, d.SANs)
		if e != nil {
			return m, domainsFileError{fmt.Sprintf("%s: %v", d.Name, e)}
		}
		d.Main, d.SANs = main, sans
		switch d.Method {
		case "resolver":
			if !resolvers[d.Resolver] {
				return m, domainsFileError{fmt.Sprintf("%s: resolver %q does not exist", d.Name, d.Resolver)}
			}
		case "files":
			if !certificates[d.Certificate] {
				return m, domainsFileError{fmt.Sprintf("%s: certificate %q does not exist", d.Name, d.Certificate)}
			}
		default:
			return m, domainsFileError{fmt.Sprintf("%s: method must be resolver or files", d.Name)}
		}

		d.State = "configured_unverified"
		if row, ok := current[d.Name]; ok {
			var before models.DomainConfig
			if json.Unmarshal(row.Payload, &before) == nil {
				d.State = before.State
				before.UsedBy, before.Usage, before.CertificateState = nil, nil, ""
				if reflect.DeepEqual(before, d) {
					continue
				}
				d.State = "configured_unverified"
			}
		}
		payload, e := json.Marshal(d)
		if e != nil {
			return m, e
		}
		m.Upserts = append(m.Upserts, models.ConfigItemRow{ID: "domain:" + d.Name, Kind: models.KindDomain, Name: d.Name, Scope: models.ScopeDynamic, Payload: payload})
	}
	names := make([]string, 0, len(current))
	for name := range current {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if inFile[name] {
			continue
		}
		if routers := usedBy[name]; len(routers) > 0 {
			return m, domainsFileError{fmt.Sprintf("%s is removed from the file but still used by %s", name, strings.Join(routers, ", "))}
		}
		m.Deletes = append(m.Deletes, models.ItemRef{Kind: models.KindDomain, Name: name})
	}
	return m, nil
}
