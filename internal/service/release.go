package service

import (
	"archive-deacidification-chamber/internal/domain"
	"archive-deacidification-chamber/internal/process"
	"archive-deacidification-chamber/internal/storage"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
)

// AddRetests validates and records independent named surface-pH readings.
func (s *Service) AddRetests(ctx context.Context, batchID string, readings []domain.RetestReading) ([]domain.RetestReading, error) {
	batch, err := s.repository.Batch(ctx, batchID)
	if err != nil {
		return nil, err
	}
	if batch.Stage != domain.StageRetest {
		return nil, domain.NewError(domain.CodeInvalidTransition, "stage", "retests are accepted only in the retest stage")
	}
	recipe, exists := s.catalog.Recipe(batch.RecipeVersion)
	if !exists {
		return nil, domain.NewError(domain.CodeUnknownRecipe, "recipe_version", "frozen recipe is unavailable")
	}
	now := s.clock.Now().UTC()
	accepted := make([]domain.RetestReading, 0, len(readings))
	for _, reading := range readings {
		reading.BatchID = batchID
		reading.RecordedAt = now
		validated, validateErr := s.retests.ValidateReading(recipe, reading)
		if validateErr != nil {
			return nil, validateErr
		}
		accepted = append(accepted, validated)
		if err := s.repository.AddRetests(ctx, batchID, []domain.RetestReading{validated}, now); err != nil {
			return nil, err
		}
	}
	if len(accepted) == 0 {
		return nil, domain.NewError(domain.CodeValidation, "readings", "at least one retest reading is required")
	}
	return s.repository.Retests(ctx, batchID)
}

// Release validates persisted independent retests and atomically issues the unique credential.
func (s *Service) Release(ctx context.Context, batchID string) (domain.ReleaseCertificate, bool, error) {
	current, err := s.repository.Batch(ctx, batchID)
	if err != nil {
		return domain.ReleaseCertificate{}, false, err
	}
	if current.Stage == domain.StageReleased {
		certificate, certificateErr := s.repository.CertificateForBatch(ctx, batchID)
		return certificate, true, certificateErr
	}
	batch, recipe, _, assessment, err := s.assess(ctx, batchID)
	if err != nil {
		return domain.ReleaseCertificate{}, false, err
	}
	if batch.Stage != domain.StageRetest {
		return domain.ReleaseCertificate{}, false, domain.NewError(domain.CodeReleaseUnavailable, "stage", "batch has not reached retest")
	}
	if assessment.Outcome != process.OutcomeSatisfied {
		_, advanceErr := s.Advance(ctx, batchID)
		if advanceErr != nil {
			return domain.ReleaseCertificate{}, false, advanceErr
		}
		return domain.ReleaseCertificate{}, false, domain.NewError(domain.CodeReleaseUnavailable, "evidence", "safe chamber conditions are not continuously satisfied")
	}
	readings, err := s.repository.Retests(ctx, batchID)
	if err != nil {
		return domain.ReleaseCertificate{}, false, err
	}
	validated, err := s.retests.Validate(recipe, readings)
	if err != nil {
		return domain.ReleaseCertificate{}, false, err
	}
	encoded, err := json.Marshal(struct {
		BatchID  string                 `json:"batch_id"`
		Readings []domain.RetestReading `json:"readings"`
	}{BatchID: batchID, Readings: validated})
	if err != nil {
		return domain.ReleaseCertificate{}, false, err
	}
	digest := sha256.Sum256(encoded)
	id, err := s.ids.NewID("cert")
	if err != nil {
		return domain.ReleaseCertificate{}, false, err
	}
	now := s.clock.Now().UTC()
	certificate := domain.ReleaseCertificate{
		ID: id, BatchID: batchID, Digest: hex.EncodeToString(digest[:]), IssuedAt: now,
	}
	updated, transition, err := s.machine.Release(batch, now)
	if err != nil {
		return domain.ReleaseCertificate{}, false, err
	}
	return s.repository.CommitRelease(ctx, storage.ReleaseCommit{
		ExpectedVersion: batch.Version, Batch: updated, Transition: transition, Certificate: certificate,
	})
}

// ConsumeCertificate performs the single-use release handoff with idempotent winner replay.
func (s *Service) ConsumeCertificate(ctx context.Context, certificateID, key string) (storage.ConsumeResult, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return storage.ConsumeResult{}, domain.NewError(domain.CodeValidation, "idempotency_key", "idempotency key is required")
	}
	return s.repository.ConsumeCertificate(ctx, certificateID, key, s.clock.Now().UTC())
}
