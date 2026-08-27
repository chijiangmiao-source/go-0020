package domain

import "time"

// Stage is a persisted process state.
type Stage string

const (
	StageDraft       Stage = "draft"
	StagePrecheck    Stage = "precheck"
	StageReplacement Stage = "replacement"
	StageSoaking     Stage = "soaking"
	StageCirculation Stage = "circulation"
	StageDraining    Stage = "draining"
	StageRetest      Stage = "retest"
	StageReleased    Stage = "released"
	StagePaused      Stage = "paused"
	StageQuarantined Stage = "quarantined"
	StageEnded       Stage = "ended"
)

// ProcessStages is the only normal forward path through the chamber process.
var ProcessStages = []Stage{
	StagePrecheck,
	StageReplacement,
	StageSoaking,
	StageCirculation,
	StageDraining,
	StageRetest,
}

// TreatmentBatch holds restart-critical state and the frozen recipe/calibration versions.
type TreatmentBatch struct {
	ID                  string            `json:"id"`
	MaterialCategory    string            `json:"material_category"`
	LoadCount           int64             `json:"load_count"`
	RecipeVersion       string            `json:"recipe_version"`
	CalibrationVersions map[Source]string `json:"calibration_versions"`
	Stage               Stage             `json:"stage"`
	Checkpoint          Stage             `json:"checkpoint"`
	Version             int64             `json:"version"`
	Frozen              bool              `json:"frozen"`
	StableSince         *time.Time        `json:"stable_since,omitempty"`
	PauseReason         string            `json:"pause_reason,omitempty"`
	TerminalReason      string            `json:"terminal_reason,omitempty"`
	CreatedAt           time.Time         `json:"created_at"`
	UpdatedAt           time.Time         `json:"updated_at"`
}

// Clone prevents callers from mutating persisted maps and time pointers.
func (b TreatmentBatch) Clone() TreatmentBatch {
	clone := b
	clone.CalibrationVersions = make(map[Source]string, len(b.CalibrationVersions))
	for source, version := range b.CalibrationVersions {
		clone.CalibrationVersions[source] = version
	}
	if b.StableSince != nil {
		value := *b.StableSince
		clone.StableSince = &value
	}
	return clone
}

// IsTerminal identifies states that delayed messages cannot rewrite.
func (b TreatmentBatch) IsTerminal() bool {
	return b.Stage == StageQuarantined || b.Stage == StageReleased || b.Stage == StageEnded
}
