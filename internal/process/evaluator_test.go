package process_test

import (
	"archive-deacidification-chamber/internal/domain"
	"archive-deacidification-chamber/internal/process"
	"testing"
	"time"
)

type fakeClock struct{ now time.Time }

func (c *fakeClock) Now() time.Time { return c.now }

type calibrationMap map[domain.Source]domain.Calibration

func (m calibrationMap) Calibration(source domain.Source, version string) (domain.Calibration, bool) {
	calibration, ok := m[source]
	return calibration, ok && calibration.Version == version
}

func TestEvaluatorFreshnessBoundary(t *testing.T) {
	now := time.Date(2026, 8, 27, 10, 0, 0, 0, time.UTC)
	clock := &fakeClock{now: now}
	evaluator := process.NewEvaluator(clock, testCalibrations())
	recipe := testRecipe(0)
	window := testWindow(now.Add(-recipe.Freshness), nil)
	assessment, err := evaluator.Evaluate(testBatch(), recipe, window)
	if err != nil || assessment.Outcome != process.OutcomeSatisfied {
		t.Fatalf("age equal to freshness must pass: assessment=%+v err=%v", assessment, err)
	}
	clock.now = clock.now.Add(time.Nanosecond)
	if _, err := evaluator.Evaluate(testBatch(), recipe, window); !domain.HasCode(err, domain.CodeStaleSample) {
		t.Fatalf("one time unit beyond freshness must fail, got %v", err)
	}
}

func TestEvaluatorEndpointAndOneUnitPause(t *testing.T) {
	now := time.Date(2026, 8, 27, 10, 0, 0, 0, time.UTC)
	evaluator := process.NewEvaluator(&fakeClock{now: now}, testCalibrations())
	recipe := testRecipe(0)
	atEndpoint := testWindow(now, map[domain.Source]int64{domain.SourceHumidity: 10})
	assessment, err := evaluator.Evaluate(testBatch(), recipe, atEndpoint)
	if err != nil || assessment.Outcome != process.OutcomeSatisfied {
		t.Fatalf("closed endpoint should pass: %+v %v", assessment, err)
	}
	oneOutside := testWindow(now, map[domain.Source]int64{domain.SourceHumidity: 11})
	assessment, err = evaluator.Evaluate(testBatch(), recipe, oneOutside)
	if err != nil || assessment.Outcome != process.OutcomePause || assessment.FailureSource != domain.SourceHumidity {
		t.Fatalf("one unit outside should pause humidity: %+v %v", assessment, err)
	}
}

func TestEvaluatorSevereBreachQuarantines(t *testing.T) {
	now := time.Date(2026, 8, 27, 10, 0, 0, 0, time.UTC)
	evaluator := process.NewEvaluator(&fakeClock{now: now}, testCalibrations())
	window := testWindow(now, map[domain.Source]int64{domain.SourceConcentration: 21})
	assessment, err := evaluator.Evaluate(testBatch(), testRecipe(0), window)
	if err != nil || assessment.Outcome != process.OutcomeQuarantine {
		t.Fatalf("severe concentration should quarantine: %+v %v", assessment, err)
	}
}

func TestMachinePauseResumeAndTerminalIsolation(t *testing.T) {
	machine := process.Machine{}
	now := time.Date(2026, 8, 27, 10, 0, 0, 0, time.UTC)
	batch := testBatch()
	paused, _, err := machine.Pause(batch, now, "humidity")
	if err != nil || paused.Stage != domain.StagePaused || paused.Checkpoint != domain.StagePrecheck {
		t.Fatalf("pause failed: %+v %v", paused, err)
	}
	resumed, _, err := machine.Resume(paused, now, "confirmed")
	if err != nil || resumed.Stage != domain.StagePrecheck || resumed.StableSince != nil {
		t.Fatalf("resume failed: %+v %v", resumed, err)
	}
	quarantined, _, err := machine.Quarantine(resumed, now, "severe_concentration")
	if err != nil || quarantined.Stage != domain.StageQuarantined {
		t.Fatalf("quarantine failed: %+v %v", quarantined, err)
	}
	if _, _, err := machine.Resume(quarantined, now, "confirmed"); !domain.HasCode(err, domain.CodeInvalidTransition) {
		t.Fatalf("quarantine must be irreversible, got %v", err)
	}
}

func TestRetestValidatorCountsDistinctPoints(t *testing.T) {
	recipe := testRecipe(0)
	recipe.RetestRange = domain.Range{Min: 7000, Max: 8500, Unit: domain.UnitMilliPH}
	recipe.RequiredRetestPoints = 3
	readings := []domain.RetestReading{
		{Point: "A", Value: domain.Quantity{Value: 7000, Unit: domain.UnitMilliPH}},
		{Point: "A", Value: domain.Quantity{Value: 7500, Unit: domain.UnitMilliPH}},
		{Point: "B", Value: domain.Quantity{Value: 8500, Unit: domain.UnitMilliPH}},
	}
	if _, err := (process.RetestValidator{}).Validate(recipe, readings); !domain.HasCode(err, domain.CodeRetestInsufficient) {
		t.Fatalf("duplicate point must not satisfy count, got %v", err)
	}
	readings = append(readings, domain.RetestReading{Point: "C", Value: domain.Quantity{Value: 7500, Unit: domain.UnitMilliPH}})
	if accepted, err := (process.RetestValidator{}).Validate(recipe, readings); err != nil || len(accepted) != 3 {
		t.Fatalf("inclusive endpoints and three points should pass: %d %v", len(accepted), err)
	}
}

func testRecipe(stableFor time.Duration) domain.ProcessRecipe {
	units := map[domain.Source]domain.Unit{
		domain.SourcePressure: domain.UnitPascal, domain.SourceTemperature: domain.UnitMilliCelsius,
		domain.SourceHumidity: domain.UnitMilliPercent, domain.SourceConcentration: domain.UnitPPM,
		domain.SourcePump: domain.UnitPumpState,
	}
	allowed := make(map[domain.Source]domain.Range)
	severe := make(map[domain.Source]domain.Range)
	for _, source := range domain.RequiredSources {
		allowed[source] = domain.Range{Min: 0, Max: 10, Unit: units[source]}
		severe[source] = domain.Range{Min: -10, Max: 20, Unit: units[source]}
	}
	return domain.ProcessRecipe{
		Version: "test-v1", Published: true, Stages: []domain.Stage{domain.StagePrecheck, domain.StageRetest},
		Rules: map[domain.Stage]domain.StageRule{
			domain.StagePrecheck: {Allowed: allowed, SevereAllowed: severe, StableFor: stableFor},
			domain.StageRetest:   {Allowed: allowed, SevereAllowed: severe, StableFor: stableFor},
		},
		Freshness: time.Minute, RetestRange: domain.Range{Min: 0, Max: 10, Unit: domain.UnitMilliPH}, RequiredRetestPoints: 1,
	}
}

func testCalibrations() calibrationMap {
	units := map[domain.Source]domain.Unit{
		domain.SourcePressure: domain.UnitPascal, domain.SourceTemperature: domain.UnitMilliCelsius,
		domain.SourceHumidity: domain.UnitMilliPercent, domain.SourceConcentration: domain.UnitPPM,
		domain.SourcePump: domain.UnitPumpState,
	}
	result := make(calibrationMap)
	for _, source := range domain.RequiredSources {
		result[source] = domain.Calibration{
			Source: source, Version: "v1", Numerator: 1, Denominator: 1,
			InputMin: -100, InputMax: 100, Unit: units[source], Rounding: domain.RoundTowardZero, Enabled: true,
		}
	}
	return result
}

func testBatch() domain.TreatmentBatch {
	versions := make(map[domain.Source]string)
	for _, source := range domain.RequiredSources {
		versions[source] = "v1"
	}
	return domain.TreatmentBatch{ID: "b1", RecipeVersion: "test-v1", CalibrationVersions: versions, Stage: domain.StagePrecheck, Checkpoint: domain.StagePrecheck}
}

func testWindow(at time.Time, overrides map[domain.Source]int64) domain.SampleWindow {
	window := domain.SampleWindow{BatchID: "b1", Number: 1, Samples: make(map[domain.Source]domain.SensorSample)}
	for index, source := range domain.RequiredSources {
		value := int64(5)
		if override, ok := overrides[source]; ok {
			value = override
		}
		window.Samples[source] = domain.SensorSample{BatchID: "b1", Source: source, Sequence: int64(index + 1), Window: 1, ObservedAt: at, RawValue: value}
	}
	return window
}
