package httpapi

import (
	"archive-deacidification-chamber/internal/domain"
	"archive-deacidification-chamber/internal/service"
	"time"
)

type createBatchRequest struct {
	ID                  string                   `json:"id"`
	MaterialCategory    string                   `json:"material_category"`
	LoadCount           int64                    `json:"load_count"`
	RecipeVersion       string                   `json:"recipe_version"`
	CalibrationVersions map[domain.Source]string `json:"calibration_versions"`
}

func (r createBatchRequest) command() service.CreateBatchRequest {
	return service.CreateBatchRequest{
		ID: r.ID, MaterialCategory: r.MaterialCategory, LoadCount: r.LoadCount,
		RecipeVersion: r.RecipeVersion, CalibrationVersions: r.CalibrationVersions,
	}
}

type submitSampleRequest struct {
	Source          domain.Source `json:"source"`
	Sequence        int64         `json:"sequence"`
	Window          int64         `json:"window"`
	ObservedAt      time.Time     `json:"observed_at"`
	RawValue        int64         `json:"raw_value"`
	IdempotencyKey  string        `json:"idempotency_key"`
	ExpectedVersion int64         `json:"expected_version"`
}

func (r submitSampleRequest) command() service.SubmitSampleRequest {
	return service.SubmitSampleRequest{
		Source: r.Source, Sequence: r.Sequence, Window: r.Window, ObservedAt: r.ObservedAt,
		RawValue: r.RawValue, IdempotencyKey: r.IdempotencyKey, ExpectedVersion: r.ExpectedVersion,
	}
}

type resumeRequest struct {
	Acknowledgement string `json:"acknowledgement"`
}

type retestRequest struct {
	Readings []domain.RetestReading `json:"readings"`
}

type consumeRequest struct {
	IdempotencyKey string `json:"idempotency_key"`
}
