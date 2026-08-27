package domain

import "time"

// Source identifies a required evidence stream.
type Source string

const (
	SourcePressure      Source = "pressure"
	SourceTemperature   Source = "temperature"
	SourceHumidity      Source = "humidity"
	SourceConcentration Source = "concentration"
	SourcePump          Source = "pump"
)

// RequiredSources is the canonical multi-sensor interlock order.
var RequiredSources = []Source{
	SourcePressure,
	SourceTemperature,
	SourceHumidity,
	SourceConcentration,
	SourcePump,
}

// StageRule defines acceptable and severe safety envelopes for one stage.
type StageRule struct {
	Allowed       map[Source]Range `json:"allowed"`
	SevereAllowed map[Source]Range `json:"severe_allowed"`
	StableFor     time.Duration    `json:"stable_for"`
}

// ProcessRecipe is an immutable, published process definition selected by version.
type ProcessRecipe struct {
	Version              string              `json:"version"`
	Published            bool                `json:"published"`
	Stages               []Stage             `json:"stages"`
	Rules                map[Stage]StageRule `json:"rules"`
	Freshness            time.Duration       `json:"freshness"`
	RetestRange          Range               `json:"retest_range"`
	RequiredRetestPoints int                 `json:"required_retest_points"`
}

// Validate ensures the recipe can safely be frozen onto a batch.
func (r ProcessRecipe) Validate() error {
	if r.Version == "" || !r.Published {
		return NewError(CodeIncompleteRecipe, "recipe", "recipe must be versioned and published")
	}
	if r.Freshness < 0 || r.RequiredRetestPoints <= 0 {
		return NewError(CodeIncompleteRecipe, "recipe", "freshness and retest count are invalid")
	}
	if err := r.RetestRange.Validate("recipe.retest_range"); err != nil {
		return err
	}
	if len(r.Stages) == 0 {
		return NewError(CodeIncompleteRecipe, "recipe.stages", "at least one stage is required")
	}
	seen := make(map[Stage]struct{}, len(r.Stages))
	for _, stage := range r.Stages {
		if _, duplicate := seen[stage]; duplicate {
			return NewError(CodeIncompleteRecipe, "recipe.stages", "stage is duplicated")
		}
		seen[stage] = struct{}{}
		rule, exists := r.Rules[stage]
		if !exists || rule.StableFor < 0 {
			return NewError(CodeIncompleteRecipe, "recipe.rules", "stage rule is missing or invalid")
		}
		for _, source := range RequiredSources {
			allowed, ok := rule.Allowed[source]
			severe, severeOK := rule.SevereAllowed[source]
			if !ok || !severeOK {
				return NewError(CodeIncompleteRecipe, "recipe.rules", "required source range is missing")
			}
			if err := allowed.Validate("recipe.rules.allowed"); err != nil {
				return err
			}
			if err := severe.Validate("recipe.rules.severe_allowed"); err != nil {
				return err
			}
			if allowed.Unit != severe.Unit || allowed.Min < severe.Min || allowed.Max > severe.Max {
				return NewError(CodeIncompleteRecipe, "recipe.rules", "allowed range must be inside severe safety range")
			}
		}
	}
	return nil
}

// Rule returns the immutable rule for a process stage.
func (r ProcessRecipe) Rule(stage Stage) (StageRule, bool) {
	rule, ok := r.Rules[stage]
	return rule, ok
}

// Clone isolates the maps and slices of a published recipe catalog entry.
func (r ProcessRecipe) Clone() ProcessRecipe {
	clone := r
	clone.Stages = append([]Stage(nil), r.Stages...)
	clone.Rules = make(map[Stage]StageRule, len(r.Rules))
	for stage, rule := range r.Rules {
		copyRule := StageRule{
			Allowed:       make(map[Source]Range, len(rule.Allowed)),
			SevereAllowed: make(map[Source]Range, len(rule.SevereAllowed)),
			StableFor:     rule.StableFor,
		}
		for source, interval := range rule.Allowed {
			copyRule.Allowed[source] = interval
		}
		for source, interval := range rule.SevereAllowed {
			copyRule.SevereAllowed[source] = interval
		}
		clone.Rules[stage] = copyRule
	}
	return clone
}
