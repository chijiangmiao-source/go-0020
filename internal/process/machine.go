package process

import (
	"archive-deacidification-chamber/internal/domain"
	"time"
)

// Machine enforces the one-way process path and pause/quarantine boundaries.
type Machine struct{}

// Advance moves a stable batch exactly one recipe stage forward.
func (Machine) Advance(batch domain.TreatmentBatch, recipe domain.ProcessRecipe, at time.Time, reason string) (domain.TreatmentBatch, domain.Transition, error) {
	if batch.IsTerminal() || batch.Stage == domain.StagePaused {
		return batch, domain.Transition{}, domain.NewError(domain.CodeInvalidTransition, "stage", "current state cannot advance")
	}
	next, ok := nextStage(recipe.Stages, batch.Stage)
	if !ok {
		return batch, domain.Transition{}, domain.NewError(domain.CodeInvalidTransition, "stage", "stage is not on the recipe path")
	}
	updated := batch.Clone()
	from := updated.Stage
	updated.Stage = next
	updated.Checkpoint = next
	updated.StableSince = nil
	updated.PauseReason = ""
	updated.UpdatedAt = at.UTC()
	return updated, domain.Transition{
		BatchID: batch.ID, From: from, To: next, ReasonCode: reason, OccurredAt: at.UTC(),
	}, nil
}

// Pause records the most recent process checkpoint and resets continuous stability.
func (Machine) Pause(batch domain.TreatmentBatch, at time.Time, reason string) (domain.TreatmentBatch, domain.Transition, error) {
	if batch.IsTerminal() || batch.Stage == domain.StagePaused {
		return batch, domain.Transition{}, domain.NewError(domain.CodeInvalidTransition, "stage", "current state cannot pause")
	}
	updated := batch.Clone()
	from := updated.Stage
	updated.Checkpoint = from
	updated.Stage = domain.StagePaused
	updated.PauseReason = reason
	updated.StableSince = nil
	updated.UpdatedAt = at.UTC()
	return updated, domain.Transition{
		BatchID: batch.ID, From: from, To: domain.StagePaused, ReasonCode: reason, OccurredAt: at.UTC(),
	}, nil
}

// Resume returns a paused batch to its checkpoint after operator acknowledgement.
func (Machine) Resume(batch domain.TreatmentBatch, at time.Time, acknowledgement string) (domain.TreatmentBatch, domain.Transition, error) {
	if batch.Stage != domain.StagePaused || batch.Checkpoint == "" || acknowledgement == "" {
		return batch, domain.Transition{}, domain.NewError(domain.CodeInvalidTransition, "acknowledgement", "paused batch and acknowledgement are required")
	}
	updated := batch.Clone()
	to := updated.Checkpoint
	updated.Stage = to
	updated.StableSince = nil
	updated.PauseReason = ""
	updated.UpdatedAt = at.UTC()
	return updated, domain.Transition{
		BatchID: batch.ID, From: domain.StagePaused, To: to, ReasonCode: acknowledgement, OccurredAt: at.UTC(),
	}, nil
}

// Quarantine enters the irreversible safety terminal state.
func (Machine) Quarantine(batch domain.TreatmentBatch, at time.Time, reason string) (domain.TreatmentBatch, domain.Transition, error) {
	if batch.IsTerminal() {
		return batch, domain.Transition{}, domain.NewError(domain.CodeInvalidTransition, "stage", "terminal state cannot be rewritten")
	}
	updated := batch.Clone()
	from := updated.Stage
	updated.Stage = domain.StageQuarantined
	updated.TerminalReason = reason
	updated.StableSince = nil
	updated.UpdatedAt = at.UTC()
	return updated, domain.Transition{
		BatchID: batch.ID, From: from, To: domain.StageQuarantined, ReasonCode: reason, OccurredAt: at.UTC(),
	}, nil
}

// Release enters the successful terminal state after safe evidence and retests pass.
func (Machine) Release(batch domain.TreatmentBatch, at time.Time) (domain.TreatmentBatch, domain.Transition, error) {
	if batch.Stage != domain.StageRetest {
		return batch, domain.Transition{}, domain.NewError(domain.CodeInvalidTransition, "stage", "only a retest batch can be released")
	}
	updated := batch.Clone()
	updated.Stage = domain.StageReleased
	updated.TerminalReason = "retests_passed"
	updated.StableSince = nil
	updated.UpdatedAt = at.UTC()
	return updated, domain.Transition{
		BatchID: batch.ID, From: domain.StageRetest, To: domain.StageReleased,
		ReasonCode: "retests_passed", OccurredAt: at.UTC(),
	}, nil
}

func nextStage(stages []domain.Stage, current domain.Stage) (domain.Stage, bool) {
	for index, stage := range stages {
		if stage != current {
			continue
		}
		if index+1 < len(stages) {
			return stages[index+1], true
		}
		return "", false
	}
	return "", false
}
