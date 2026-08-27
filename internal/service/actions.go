package service

import (
	"archive-deacidification-chamber/internal/domain"
	"archive-deacidification-chamber/internal/process"
	"archive-deacidification-chamber/internal/storage"
	"context"
	"time"
)

// AdvanceResult reports the current state and any locked immutable digest.
type AdvanceResult struct {
	Batch          domain.TreatmentBatch `json:"batch"`
	SnapshotDigest string                `json:"snapshot_digest,omitempty"`
	StableFrom     *time.Time            `json:"stable_from,omitempty"`
}

// Advance evaluates the newest complete evidence and commits exactly one outcome.
func (s *Service) Advance(ctx context.Context, batchID string) (AdvanceResult, error) {
	batch, recipe, window, assessment, err := s.assess(ctx, batchID)
	if err != nil {
		if batch.ID != "" && batch.StableSince != nil && resetsStability(err) {
			updated := batch.Clone()
			updated.StableSince = nil
			updated.UpdatedAt = s.clock.Now().UTC()
			transition := domain.Transition{
				BatchID: batch.ID, From: batch.Stage, To: batch.Stage,
				ReasonCode: "stability_reset", OccurredAt: updated.UpdatedAt,
			}
			if _, commitErr := s.repository.CommitState(ctx, storage.StateCommit{
				ExpectedVersion: batch.Version, Batch: updated, Transition: transition,
			}); commitErr != nil {
				return AdvanceResult{}, commitErr
			}
		}
		return AdvanceResult{}, err
	}
	now := s.clock.Now().UTC()
	switch assessment.Outcome {
	case process.OutcomePending:
		if batch.StableSince == nil {
			updated := batch.Clone()
			stableFrom := assessment.StableFrom.UTC()
			updated.StableSince = &stableFrom
			updated.UpdatedAt = now
			transition := domain.Transition{
				BatchID: batch.ID, From: batch.Stage, To: batch.Stage,
				ReasonCode: "stability_started", OccurredAt: now,
			}
			updated, err = s.repository.CommitState(ctx, storage.StateCommit{
				ExpectedVersion: batch.Version, Batch: updated, Transition: transition,
			})
			if err != nil {
				return AdvanceResult{}, err
			}
			batch = updated
		}
		return AdvanceResult{Batch: batch, StableFrom: batch.StableSince}, domain.NewError(domain.CodeStabilityPending, "stable_for", "continuous stable duration has not elapsed")
	case process.OutcomePause:
		updated, transition, machineErr := s.machine.Pause(batch, now, assessment.ReasonCode)
		if machineErr != nil {
			return AdvanceResult{}, machineErr
		}
		committed, commitErr := s.repository.CommitState(ctx, storage.StateCommit{ExpectedVersion: batch.Version, Batch: updated, Transition: transition})
		if commitErr != nil {
			return AdvanceResult{}, commitErr
		}
		return AdvanceResult{Batch: committed}, domain.NewError(domain.CodePaused, string(assessment.FailureSource), "interlock left its allowed range")
	case process.OutcomeQuarantine:
		updated, transition, machineErr := s.machine.Quarantine(batch, now, assessment.ReasonCode)
		if machineErr != nil {
			return AdvanceResult{}, machineErr
		}
		committed, commitErr := s.repository.CommitState(ctx, storage.StateCommit{ExpectedVersion: batch.Version, Batch: updated, Transition: transition})
		if commitErr != nil {
			return AdvanceResult{}, commitErr
		}
		return AdvanceResult{Batch: committed}, domain.NewError(domain.CodeQuarantined, string(assessment.FailureSource), "severe safety range was breached")
	case process.OutcomeSatisfied:
		return s.advanceSatisfied(ctx, batch, recipe, window, assessment, now)
	default:
		return AdvanceResult{}, domain.NewError(domain.CodeValidation, "assessment", "unsupported evidence outcome")
	}
}

func resetsStability(err error) bool {
	return domain.HasCode(err, domain.CodeMissingSource) ||
		domain.HasCode(err, domain.CodeStaleSample) ||
		domain.HasCode(err, domain.CodeFutureSample)
}

func (s *Service) advanceSatisfied(ctx context.Context, batch domain.TreatmentBatch, recipe domain.ProcessRecipe, window domain.SampleWindow, assessment process.Assessment, now time.Time) (AdvanceResult, error) {
	snapshot, err := domain.NewEvidenceSnapshot(batch.ID, batch.Stage, window.Number, assessment.StableFrom, now, assessment.Values)
	if err != nil {
		return AdvanceResult{}, err
	}
	updated, transition, err := s.machine.Advance(batch, recipe, now, assessment.ReasonCode)
	if err != nil {
		return AdvanceResult{}, err
	}
	transition.SnapshotDigest = snapshot.Digest
	transition.Window = window.Number
	committed, err := s.repository.CommitState(ctx, storage.StateCommit{
		ExpectedVersion: batch.Version, Batch: updated, Transition: transition, Snapshot: &snapshot,
	})
	if domain.HasCode(err, domain.CodeVersionConflict) {
		winner, readErr := s.repository.Batch(ctx, batch.ID)
		if readErr == nil && winner.Stage != batch.Stage {
			return AdvanceResult{Batch: winner}, nil
		}
	}
	if err != nil {
		return AdvanceResult{}, err
	}
	return AdvanceResult{Batch: committed, SnapshotDigest: snapshot.Digest}, nil
}

// Resume acknowledges a pause and restarts continuous stability at its checkpoint.
func (s *Service) Resume(ctx context.Context, batchID, acknowledgement string) (domain.TreatmentBatch, error) {
	batch, err := s.repository.Batch(ctx, batchID)
	if err != nil {
		return domain.TreatmentBatch{}, err
	}
	updated, transition, err := s.machine.Resume(batch, s.clock.Now().UTC(), acknowledgement)
	if err != nil {
		return domain.TreatmentBatch{}, err
	}
	return s.repository.CommitState(ctx, storage.StateCommit{
		ExpectedVersion: batch.Version, Batch: updated, Transition: transition,
	})
}

func (s *Service) assess(ctx context.Context, batchID string) (domain.TreatmentBatch, domain.ProcessRecipe, domain.SampleWindow, process.Assessment, error) {
	batch, err := s.repository.Batch(ctx, batchID)
	if err != nil {
		return domain.TreatmentBatch{}, domain.ProcessRecipe{}, domain.SampleWindow{}, process.Assessment{}, err
	}
	if batch.Stage == domain.StagePaused {
		return batch, domain.ProcessRecipe{}, domain.SampleWindow{}, process.Assessment{}, domain.NewError(domain.CodePaused, "stage", "batch requires operator acknowledgement")
	}
	if batch.IsTerminal() {
		return batch, domain.ProcessRecipe{}, domain.SampleWindow{}, process.Assessment{}, domain.NewError(domain.CodeInvalidTransition, "stage", "terminal batch cannot advance")
	}
	recipe, exists := s.catalog.Recipe(batch.RecipeVersion)
	if !exists {
		return batch, domain.ProcessRecipe{}, domain.SampleWindow{}, process.Assessment{}, domain.NewError(domain.CodeUnknownRecipe, "recipe_version", "frozen recipe is unavailable")
	}
	window, err := s.repository.LatestCompleteWindow(ctx, batch.ID, domain.RequiredSources)
	if err != nil {
		return batch, recipe, domain.SampleWindow{}, process.Assessment{}, err
	}
	assessment, err := s.evaluator.Evaluate(batch, recipe, window)
	return batch, recipe, window, assessment, err
}
