package installer

import (
	"fmt"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/plugins/manifest"
)

// resolve checks the plugin's dependencies against the installed plugins
// (ADR 0074): each one installed, at a version in its range, and none
// leading back to the plugin. It returns the installed manifests of the
// dependencies, in the manifest's order.
func (s *Service) resolve(got manifest.Manifest) ([]manifest.Manifest, error) {
	deps := make([]manifest.Manifest, 0, len(got.Dependencies))
	for _, dep := range got.Dependencies {
		installed, ok, err := s.installed(dep.ID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, refuse(errcode.PluginDependencyMissing, "dependency", dep.ID, "range", dep.Version)
		}
		if !manifest.Satisfies(dep.Version, installed.Version) {
			return nil, refuse(errcode.PluginDependencyIncompatible,
				"dependency", dep.ID, "range", dep.Version, "installed", installed.Version)
		}
		deps = append(deps, installed)
	}
	seen := map[string]bool{}
	for i, dep := range deps {
		cycle, err := s.reaches(dep, got.ID, seen)
		if err != nil {
			return nil, err
		}
		if cycle {
			d := got.Dependencies[i]
			return nil, refuse(errcode.PluginDependencyCycle, "dependency", d.ID, "range", d.Version)
		}
	}
	return deps, nil
}

// reaches reports whether target is among the installed dependencies of m,
// at any depth. A dependency no longer installed ends that path: the
// install of target is not where it is reported. seen keeps the plugins
// already walked, so a cycle among the installed plugins terminates.
func (s *Service) reaches(m manifest.Manifest, target string, seen map[string]bool) (bool, error) {
	if seen[m.ID] {
		return false, nil
	}
	seen[m.ID] = true
	for _, dep := range m.Dependencies {
		if dep.ID == target {
			return true, nil
		}
		next, ok, err := s.installed(dep.ID)
		if err != nil {
			return false, err
		}
		if !ok {
			continue
		}
		found, err := s.reaches(next, target, seen)
		if err != nil || found {
			return found, err
		}
	}
	return false, nil
}

func refuse(code errcode.Code, params ...string) error {
	return fmt.Errorf("installer: %w", errcode.New(code, params...))
}
