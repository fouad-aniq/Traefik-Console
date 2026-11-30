// Package domains encodes Console-owned domain preferences, outside Traefik's
// watched directory. Ownership stays in SQLite; active preferences have a
// deterministic, secret-free file representation protected by the engine journal.
package domains

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"

	"github.com/traefik-console/internal/models"
	"gopkg.in/yaml.v3"
)

type settings struct {
	Main        string   `yaml:"main"`
	SANs        []string `yaml:"sans,omitempty"`
	Method      string   `yaml:"method"`
	Resolver    string   `yaml:"resolver,omitempty"`
	Certificate string   `yaml:"certificate,omitempty"`
	Options     string   `yaml:"options,omitempty"`
	// Compatibility field: probe selection only, never router configuration.
	ProbeEntryPoint string `yaml:"probe_entry_point,omitempty"`
}

// Render writes the committed domain rows. Computed health, usage and secret
// material are never part of this document.
func Render(rows []models.ConfigItemRow) ([]byte, error) {
	doc := struct {
		Version int                 `yaml:"version"`
		Domains map[string]settings `yaml:"domains"`
	}{Version: 1, Domains: map[string]settings{}}
	for _, row := range rows {
		if row.Kind != models.KindDomain || len(row.Payload) == 0 {
			continue
		}
		var cfg models.DomainConfig
		if err := json.Unmarshal(row.Payload, &cfg); err != nil {
			return nil, err
		}
		doc.Domains[row.Name] = settings{Main: cfg.Main, SANs: cfg.SANs, Method: cfg.Method, Resolver: cfg.Resolver, Certificate: cfg.Certificate, Options: cfg.Options, ProbeEntryPoint: cfg.EntryPoint}
	}
	return yaml.Marshal(doc)
}

// Parse reads a domains document written by Render, or edited by hand in the
// same shape, back into domain settings sorted by name. Unknown keys are refused
// so a typo is reported instead of silently dropped.
func Parse(b []byte) ([]models.DomainConfig, error) {
	var doc struct {
		Version int                 `yaml:"version"`
		Domains map[string]settings `yaml:"domains"`
	}
	decoder := yaml.NewDecoder(bytes.NewReader(b))
	decoder.KnownFields(true)
	if err := decoder.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return []models.DomainConfig{}, nil
		}
		return nil, err
	}
	if doc.Version != 1 {
		return nil, fmt.Errorf("unsupported version %d (expected 1)", doc.Version)
	}
	out := make([]models.DomainConfig, 0, len(doc.Domains))
	for name, d := range doc.Domains {
		out = append(out, models.DomainConfig{Name: name, Main: d.Main, SANs: d.SANs, Method: d.Method, Resolver: d.Resolver, Certificate: d.Certificate, Options: d.Options, EntryPoint: d.ProbeEntryPoint})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
