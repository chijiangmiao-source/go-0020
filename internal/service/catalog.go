package service

import (
	"archive-deacidification-chamber/internal/domain"
	"sync"
)

// Catalog is the published recipe and calibration registry used during version freeze.
type Catalog struct {
	mu           sync.RWMutex
	recipes      map[string]domain.ProcessRecipe
	calibrations map[domain.Source]map[string]domain.Calibration
}

// NewCatalog validates and copies versioned definitions.
func NewCatalog(recipes []domain.ProcessRecipe, calibrations []domain.Calibration) (*Catalog, error) {
	catalog := &Catalog{
		recipes:      make(map[string]domain.ProcessRecipe),
		calibrations: make(map[domain.Source]map[string]domain.Calibration),
	}
	for _, recipe := range recipes {
		if err := recipe.Validate(); err != nil {
			return nil, err
		}
		catalog.recipes[recipe.Version] = recipe.Clone()
	}
	for _, calibration := range calibrations {
		if err := calibration.Validate(); err != nil {
			return nil, err
		}
		versions := catalog.calibrations[calibration.Source]
		if versions == nil {
			versions = make(map[string]domain.Calibration)
			catalog.calibrations[calibration.Source] = versions
		}
		versions[calibration.Version] = calibration
	}
	return catalog, nil
}

// Recipe returns an isolated published recipe version.
func (c *Catalog) Recipe(version string) (domain.ProcessRecipe, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	recipe, ok := c.recipes[version]
	return recipe.Clone(), ok
}

// Calibration implements process.CalibrationResolver for a frozen version.
func (c *Catalog) Calibration(source domain.Source, version string) (domain.Calibration, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	calibration, ok := c.calibrations[source][version]
	return calibration, ok
}
