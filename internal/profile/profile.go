// Does:  Keeps the built-in and custom keyword profiles and resolves a custom profile that extends a built-in.
// Holds: LoadProfile returns a copy, so a caller that reassigns a field never changes the stored profile.

package profile

import (
	"fmt"
	"sort"

	"github.com/ul0gic/ctsnare/internal/domain"
)

type Manager struct {
	profiles map[string]domain.Profile
}

func NewManager(customProfiles map[string]domain.Profile) *Manager {
	m := &Manager{
		profiles: make(map[string]domain.Profile),
	}

	builtins := make(map[string]domain.Profile)
	for _, p := range builtinProfiles() {
		builtins[p.Name] = p
		m.profiles[p.Name] = p
	}

	for name, custom := range customProfiles {
		m.profiles[name] = resolveProfile(name, custom, builtins)
	}

	return m
}

func (m *Manager) LoadProfile(name string) (*domain.Profile, error) {
	p, ok := m.profiles[name]
	if !ok {
		return nil, fmt.Errorf("unknown profile %q; available: %v", name, m.ListProfiles())
	}
	return &p, nil
}

func (m *Manager) ListProfiles() []string {
	names := make([]string, 0, len(m.profiles))
	for name := range m.profiles {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func resolveProfile(name string, custom domain.Profile, builtins map[string]domain.Profile) domain.Profile {
	baseName := custom.Base()
	if base, ok := builtins[baseName]; ok {
		description := custom.Description
		// Why: A profile written in the older form holds "extends:<base>" in its description, which is no description.
		if custom.Extends == "" || description == "" {
			description = "Custom profile extending " + baseName
		}
		return domain.Profile{
			Name:           name,
			BrandKeywords:  mergeUnique(base.BrandKeywords, custom.BrandKeywords),
			Keywords:       mergeUnique(base.Keywords, custom.Keywords),
			SuspiciousTLDs: mergeUnique(base.SuspiciousTLDs, custom.SuspiciousTLDs),
			SkipSuffixes:   mergeUnique(base.SkipSuffixes, custom.SkipSuffixes),
			Description:    description,
			Extends:        baseName,
		}
	}

	result := custom
	if result.Name == "" {
		result.Name = name
	}
	return result
}
