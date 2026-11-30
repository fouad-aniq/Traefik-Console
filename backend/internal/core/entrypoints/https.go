package entrypoints

import "github.com/traefik-console/internal/models"

// HTTPSEntryPoint picks the entrypoint web traffic with TLS arrives on: one that sets TLS for its
// routers, else one declared as https, else one on port 443 or 8443. Entrypoints that only redirect
// and UDP ones are skipped. "" when none qualifies.
func HTTPSEntryPoint(eps []models.UIResource[models.EntryPointConfig]) string {
	best, bestScore := "", 0
	for _, e := range eps {
		c := e.Config
		if c.Protocol == "udp" || (c.HTTP != nil && c.HTTP.Redirect != nil) {
			continue
		}
		score := 0
		switch {
		case c.HTTP != nil && c.HTTP.TLS != nil:
			score = 3
		case c.Kind == "https":
			score = 2
		case c.Port == 443 || c.Port == 8443:
			score = 1
		}
		name := c.Name
		if name == "" {
			name = e.Name
		}
		if score > bestScore || (score == bestScore && score > 0 && name < best) {
			best, bestScore = name, score
		}
	}
	return best
}
