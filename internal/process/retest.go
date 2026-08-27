package process

import (
	"archive-deacidification-chamber/internal/domain"
	"strings"
)

// RetestValidator enforces independent points and the inclusive pH interval.
type RetestValidator struct{}

// ValidateReading checks one named reading without requiring the final point count.
func (RetestValidator) ValidateReading(recipe domain.ProcessRecipe, reading domain.RetestReading) (domain.RetestReading, error) {
	point := strings.TrimSpace(reading.Point)
	if point == "" {
		return domain.RetestReading{}, domain.NewError(domain.CodeValidation, "point", "retest point is required")
	}
	if !recipe.RetestRange.Contains(reading.Value) {
		return domain.RetestReading{}, domain.NewError(domain.CodeOutOfRange, "value", "retest value is outside the inclusive recipe range")
	}
	reading.Point = point
	return reading, nil
}

// Validate returns the unique accepted readings in deterministic input order.
func (RetestValidator) Validate(recipe domain.ProcessRecipe, readings []domain.RetestReading) ([]domain.RetestReading, error) {
	accepted := make([]domain.RetestReading, 0, len(readings))
	seen := make(map[string]struct{}, len(readings))
	for _, reading := range readings {
		validated, err := (RetestValidator{}).ValidateReading(recipe, reading)
		if err != nil {
			return nil, err
		}
		point := validated.Point
		if _, duplicate := seen[point]; duplicate {
			continue
		}
		seen[point] = struct{}{}
		accepted = append(accepted, validated)
	}
	if len(accepted) < recipe.RequiredRetestPoints {
		return nil, domain.NewError(domain.CodeRetestInsufficient, "readings", "not enough independent retest points")
	}
	return accepted, nil
}
