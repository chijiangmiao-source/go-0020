// Package bootstrap provides the documented recipe and calibration wiring for the executable.
package bootstrap

import (
	"archive-deacidification-chamber/internal/domain"
	"time"
)

const DefaultRecipeVersion = "archive-paper-v1"

// DefaultRecipe is a published demonstration process with all required sensor interlocks.
func DefaultRecipe() domain.ProcessRecipe {
	stages := append([]domain.Stage(nil), domain.ProcessStages...)
	rules := make(map[domain.Stage]domain.StageRule, len(stages))
	for _, stage := range stages {
		rules[stage] = ruleFor(stage)
	}
	return domain.ProcessRecipe{
		Version: DefaultRecipeVersion, Published: true, Stages: stages, Rules: rules,
		Freshness:            2 * time.Minute,
		RetestRange:          domain.Range{Min: 7000, Max: 8500, Unit: domain.UnitMilliPH},
		RequiredRetestPoints: 3,
	}
}

func ruleFor(stage domain.Stage) domain.StageRule {
	allowed := map[domain.Source]domain.Range{
		domain.SourcePressure:      {Min: -500, Max: 500, Unit: domain.UnitPascal},
		domain.SourceTemperature:   {Min: 18000, Max: 26000, Unit: domain.UnitMilliCelsius},
		domain.SourceHumidity:      {Min: 35000, Max: 55000, Unit: domain.UnitMilliPercent},
		domain.SourceConcentration: {Min: 0, Max: 100, Unit: domain.UnitPPM},
		domain.SourcePump:          {Min: 0, Max: 0, Unit: domain.UnitPumpState},
	}
	switch stage {
	case domain.StageReplacement:
		allowed[domain.SourcePressure] = domain.Range{Min: -6000, Max: -2000, Unit: domain.UnitPascal}
	case domain.StageSoaking:
		allowed[domain.SourceConcentration] = domain.Range{Min: 40000, Max: 60000, Unit: domain.UnitPPM}
	case domain.StageCirculation:
		allowed[domain.SourceConcentration] = domain.Range{Min: 40000, Max: 60000, Unit: domain.UnitPPM}
		allowed[domain.SourcePump] = domain.Range{Min: 1, Max: 1, Unit: domain.UnitPumpState}
	case domain.StageDraining:
		allowed[domain.SourcePressure] = domain.Range{Min: -1000, Max: 1000, Unit: domain.UnitPascal}
		allowed[domain.SourceConcentration] = domain.Range{Min: 0, Max: 500, Unit: domain.UnitPPM}
	}
	return domain.StageRule{
		Allowed: allowed,
		SevereAllowed: map[domain.Source]domain.Range{
			domain.SourcePressure:      {Min: -12000, Max: 12000, Unit: domain.UnitPascal},
			domain.SourceTemperature:   {Min: 10000, Max: 35000, Unit: domain.UnitMilliCelsius},
			domain.SourceHumidity:      {Min: 20000, Max: 70000, Unit: domain.UnitMilliPercent},
			domain.SourceConcentration: {Min: 0, Max: 200000, Unit: domain.UnitPPM},
			domain.SourcePump:          {Min: 0, Max: 1, Unit: domain.UnitPumpState},
		},
		StableFor: 5 * time.Second,
	}
}

// DefaultCalibrations supplies enabled identity versions for every canonical source.
func DefaultCalibrations() []domain.Calibration {
	units := map[domain.Source]domain.Unit{
		domain.SourcePressure: domain.UnitPascal, domain.SourceTemperature: domain.UnitMilliCelsius,
		domain.SourceHumidity: domain.UnitMilliPercent, domain.SourceConcentration: domain.UnitPPM,
		domain.SourcePump: domain.UnitPumpState,
	}
	calibrations := make([]domain.Calibration, 0, len(domain.RequiredSources))
	for _, source := range domain.RequiredSources {
		calibrations = append(calibrations, domain.Calibration{
			Source: source, Version: "identity-v1", Numerator: 1, Denominator: 1,
			InputMin: -1_000_000_000, InputMax: 1_000_000_000,
			Unit: units[source], Rounding: domain.RoundTowardZero, Enabled: true,
		})
	}
	return calibrations
}

// DefaultCalibrationVersions is the frontend-ready frozen selection.
func DefaultCalibrationVersions() map[domain.Source]string {
	versions := make(map[domain.Source]string, len(domain.RequiredSources))
	for _, source := range domain.RequiredSources {
		versions[source] = "identity-v1"
	}
	return versions
}
