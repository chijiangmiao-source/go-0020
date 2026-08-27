package service

import (
	"archive-deacidification-chamber/internal/domain"
	"archive-deacidification-chamber/internal/storage"
	"context"
	"strings"
	"time"
)

// SubmitSampleRequest is the device-facing optimistic and idempotent command.
type SubmitSampleRequest struct {
	Source          domain.Source
	Sequence        int64
	Window          int64
	ObservedAt      time.Time
	RawValue        int64
	IdempotencyKey  string
	ExpectedVersion int64
}

// SubmitSample validates the frozen source and delegates one atomic aggregate update.
func (s *Service) SubmitSample(ctx context.Context, batchID string, request SubmitSampleRequest) (domain.SampleReceipt, error) {
	if request.Source == "" || request.Sequence <= 0 || request.Window <= 0 || request.ObservedAt.IsZero() {
		return domain.SampleReceipt{}, domain.NewError(domain.CodeValidation, "sample", "source, positive sequence/window, and observed time are required")
	}
	request.IdempotencyKey = strings.TrimSpace(request.IdempotencyKey)
	if request.IdempotencyKey == "" || request.ExpectedVersion < 0 {
		return domain.SampleReceipt{}, domain.NewError(domain.CodeValidation, "idempotency_key", "idempotency key and nonnegative expected version are required")
	}
	batch, err := s.repository.Batch(ctx, batchID)
	if err != nil {
		return domain.SampleReceipt{}, err
	}
	if _, exists := batch.CalibrationVersions[request.Source]; !exists {
		return domain.SampleReceipt{}, domain.NewError(domain.CodeValidation, "source", "source is not frozen onto this batch")
	}
	sample := domain.SensorSample{
		BatchID: batchID, Source: request.Source, Sequence: request.Sequence,
		Window: request.Window, ObservedAt: request.ObservedAt.UTC(), RawValue: request.RawValue,
		IdempotencyKey: request.IdempotencyKey,
	}
	return s.repository.SubmitSample(ctx, storage.SubmitSampleCommand{
		Sample: sample, ExpectedVersion: request.ExpectedVersion, RequiredSources: domain.RequiredSources,
	})
}
