package service

import (
	"archive-deacidification-chamber/internal/domain"
	"context"
	"strings"
)

// CreateBatchRequest is the version-freezing batch archive command.
type CreateBatchRequest struct {
	ID                  string
	MaterialCategory    string
	LoadCount           int64
	RecipeVersion       string
	CalibrationVersions map[domain.Source]string
}

// CreateBatch validates published definitions and starts the precheck stage frozen.
func (s *Service) CreateBatch(ctx context.Context, request CreateBatchRequest) (domain.TreatmentBatch, error) {
	if s == nil || s.repository == nil || s.catalog == nil || s.clock == nil {
		return domain.TreatmentBatch{}, domain.NewError(domain.CodeValidation, "service", "service dependencies are missing")
	}
	request.MaterialCategory = strings.TrimSpace(request.MaterialCategory)
	if request.MaterialCategory == "" || request.LoadCount <= 0 {
		return domain.TreatmentBatch{}, domain.NewError(domain.CodeValidation, "batch", "material category and positive load count are required")
	}
	recipe, exists := s.catalog.Recipe(request.RecipeVersion)
	if !exists {
		return domain.TreatmentBatch{}, domain.NewError(domain.CodeUnknownRecipe, "recipe_version", "published recipe version was not found")
	}
	if err := recipe.Validate(); err != nil {
		return domain.TreatmentBatch{}, err
	}
	versions := make(map[domain.Source]string, len(domain.RequiredSources))
	for _, source := range domain.RequiredSources {
		version := request.CalibrationVersions[source]
		calibration, ok := s.catalog.Calibration(source, version)
		if !ok {
			return domain.TreatmentBatch{}, domain.NewError(domain.CodeValidation, string(source), "calibration version was not found")
		}
		if err := calibration.Validate(); err != nil {
			return domain.TreatmentBatch{}, err
		}
		for _, stage := range recipe.Stages {
			rule, ok := recipe.Rule(stage)
			if !ok || rule.Allowed[source].Unit != calibration.Unit {
				return domain.TreatmentBatch{}, domain.NewError(domain.CodeIncompleteRecipe, string(source), "calibration unit does not match the recipe")
			}
		}
		versions[source] = version
	}
	id := strings.TrimSpace(request.ID)
	if id == "" {
		var err error
		id, err = s.ids.NewID("batch")
		if err != nil {
			return domain.TreatmentBatch{}, err
		}
	}
	now := s.clock.Now().UTC()
	batch := domain.TreatmentBatch{
		ID: id, MaterialCategory: request.MaterialCategory, LoadCount: request.LoadCount,
		RecipeVersion: recipe.Version, CalibrationVersions: versions,
		Stage: recipe.Stages[0], Checkpoint: recipe.Stages[0], Version: 1, Frozen: true,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := s.repository.CreateBatch(ctx, batch); err != nil {
		return domain.TreatmentBatch{}, err
	}
	return batch.Clone(), nil
}

// Batch returns current process state for the UI and operators.
func (s *Service) Batch(ctx context.Context, id string) (domain.TreatmentBatch, error) {
	return s.repository.Batch(ctx, id)
}

// Events returns persisted events strictly after the supplied cursor.
func (s *Service) Events(ctx context.Context, id string, after int64) ([]domain.Event, error) {
	if after < 0 {
		return nil, domain.NewError(domain.CodeValidation, "after", "event cursor cannot be negative")
	}
	return s.repository.Events(ctx, id, after)
}
