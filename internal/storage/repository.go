// Package storage defines atomic persistence boundaries and the durable SQLite adapter.
package storage

import (
	"archive-deacidification-chamber/internal/domain"
	"context"
	"time"
)

// SubmitSampleCommand protects a window aggregate with its expected version.
type SubmitSampleCommand struct {
	Sample          domain.SensorSample
	ExpectedVersion int64
	RequiredSources []domain.Source
}

// StateCommit groups a batch version change with its transition and optional evidence lock.
type StateCommit struct {
	ExpectedVersion int64
	Batch           domain.TreatmentBatch
	Transition      domain.Transition
	Snapshot        *domain.EvidenceSnapshot
}

// ReleaseCommit atomically issues the unique certificate and enters the released state.
type ReleaseCommit struct {
	ExpectedVersion int64
	Batch           domain.TreatmentBatch
	Transition      domain.Transition
	Certificate     domain.ReleaseCertificate
}

// ConsumeResult distinguishes the winning consumption from its idempotent replay.
type ConsumeResult struct {
	Certificate domain.ReleaseCertificate `json:"certificate"`
	Replayed    bool                      `json:"replayed"`
}

// Repository is the stable SQLite-adapter contract for restart-critical process data.
// Each mutating method is one transaction and must leave no partial state on error.
type Repository interface {
	CreateBatch(context.Context, domain.TreatmentBatch) error
	Batch(context.Context, string) (domain.TreatmentBatch, error)
	SubmitSample(context.Context, SubmitSampleCommand) (domain.SampleReceipt, error)
	LatestCompleteWindow(context.Context, string, []domain.Source) (domain.SampleWindow, error)
	CommitState(context.Context, StateCommit) (domain.TreatmentBatch, error)
	Snapshot(context.Context, string, domain.Stage) (domain.EvidenceSnapshot, error)
	AddRetests(context.Context, string, []domain.RetestReading, time.Time) error
	Retests(context.Context, string) ([]domain.RetestReading, error)
	CommitRelease(context.Context, ReleaseCommit) (domain.ReleaseCertificate, bool, error)
	Certificate(context.Context, string) (domain.ReleaseCertificate, error)
	CertificateForBatch(context.Context, string) (domain.ReleaseCertificate, error)
	ConsumeCertificate(context.Context, string, string, time.Time) (ConsumeResult, error)
	Events(context.Context, string, int64) ([]domain.Event, error)
}
