package process

import (
	"archive-deacidification-chamber/internal/domain"
	"time"
)

// CalibrationResolver finds the exact frozen calibration version for a source.
type CalibrationResolver interface {
	Calibration(source domain.Source, version string) (domain.Calibration, bool)
}

// EvidenceOutcome describes the action the service must commit atomically.
type EvidenceOutcome string

const (
	OutcomePending    EvidenceOutcome = "pending"
	OutcomeSatisfied  EvidenceOutcome = "satisfied"
	OutcomePause      EvidenceOutcome = "pause"
	OutcomeQuarantine EvidenceOutcome = "quarantine"
)

// Assessment is a deterministic evaluation of one complete persisted window.
type Assessment struct {
	Outcome       EvidenceOutcome
	Values        []domain.EvidenceValue
	StableFrom    time.Time
	FailureSource domain.Source
	ReasonCode    string
}

// Evaluator verifies completeness, freshness, calibration, and stage ranges.
type Evaluator struct {
	clock        Clock
	calibrations CalibrationResolver
}

// NewEvaluator constructs the evidence decision component.
func NewEvaluator(clock Clock, calibrations CalibrationResolver) *Evaluator {
	return &Evaluator{clock: clock, calibrations: calibrations}
}

// Evaluate applies all sensor interlocks using only the injected clock.
func (e *Evaluator) Evaluate(batch domain.TreatmentBatch, recipe domain.ProcessRecipe, window domain.SampleWindow) (Assessment, error) {
	if e == nil || e.clock == nil || e.calibrations == nil {
		return Assessment{}, domain.NewError(domain.CodeValidation, "evaluator", "evaluator dependencies are missing")
	}
	rule, ok := recipe.Rule(batch.Stage)
	if !ok {
		return Assessment{}, domain.NewError(domain.CodeInvalidTransition, "stage", "stage has no evidence rule")
	}
	now := e.clock.Now().UTC()
	values := make([]domain.EvidenceValue, 0, len(domain.RequiredSources))
	for _, source := range domain.RequiredSources {
		sample, exists := window.Samples[source]
		if !exists {
			return Assessment{}, domain.NewError(domain.CodeMissingSource, string(source), "required source is absent from window")
		}
		observed := sample.ObservedAt.UTC()
		if observed.After(now) {
			return Assessment{}, domain.NewError(domain.CodeFutureSample, string(source), "sample timestamp is later than the service clock")
		}
		if now.Sub(observed) > recipe.Freshness {
			return Assessment{}, domain.NewError(domain.CodeStaleSample, string(source), "sample age exceeds recipe freshness")
		}
		version := batch.CalibrationVersions[source]
		calibration, exists := e.calibrations.Calibration(source, version)
		if !exists {
			return Assessment{}, domain.NewError(domain.CodeValidation, string(source), "frozen calibration version is unavailable")
		}
		quantity, err := calibration.Apply(sample.RawValue)
		if err != nil {
			return Assessment{}, err
		}
		value := domain.EvidenceValue{Source: source, Sequence: sample.Sequence, ObservedAt: observed, Quantity: quantity}
		values = append(values, value)
		if !rule.SevereAllowed[source].Contains(quantity) {
			return Assessment{
				Outcome: OutcomeQuarantine, Values: values, FailureSource: source,
				ReasonCode: "severe_" + string(source),
			}, nil
		}
		if !rule.Allowed[source].Contains(quantity) {
			return Assessment{
				Outcome: OutcomePause, Values: values, FailureSource: source,
				ReasonCode: "interlock_" + string(source),
			}, nil
		}
	}

	stableFrom := now
	if batch.StableSince != nil {
		stableFrom = batch.StableSince.UTC()
	}
	if now.Sub(stableFrom) < rule.StableFor {
		return Assessment{Outcome: OutcomePending, Values: values, StableFrom: stableFrom, ReasonCode: string(domain.CodeStabilityPending)}, nil
	}
	return Assessment{Outcome: OutcomeSatisfied, Values: values, StableFrom: stableFrom, ReasonCode: "interlocks_satisfied"}, nil
}
