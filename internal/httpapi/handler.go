// Package httpapi maps the stable application contract to documented JSON routes.
package httpapi

import (
	"archive-deacidification-chamber/internal/domain"
	"archive-deacidification-chamber/internal/service"
	"archive-deacidification-chamber/internal/storage"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
)

// Application lists every process capability reachable from the web entry point.
type Application interface {
	CreateBatch(context.Context, service.CreateBatchRequest) (domain.TreatmentBatch, error)
	Batch(context.Context, string) (domain.TreatmentBatch, error)
	SubmitSample(context.Context, string, service.SubmitSampleRequest) (domain.SampleReceipt, error)
	Advance(context.Context, string) (service.AdvanceResult, error)
	Resume(context.Context, string, string) (domain.TreatmentBatch, error)
	AddRetests(context.Context, string, []domain.RetestReading) ([]domain.RetestReading, error)
	Release(context.Context, string) (domain.ReleaseCertificate, bool, error)
	ConsumeCertificate(context.Context, string, string) (storage.ConsumeResult, error)
	Events(context.Context, string, int64) ([]domain.Event, error)
}

// New returns the complete API and embedded frontend handler.
func New(application Application) http.Handler {
	api := &api{application: application}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", serveIndex)
	mux.HandleFunc("GET /healthz", health)
	mux.HandleFunc("GET /app.js", serveApp)
	mux.HandleFunc("GET /styles.css", serveStyles)
	mux.HandleFunc("POST /api/v1/batches", api.createBatch)
	mux.HandleFunc("GET /api/v1/batches/{id}", api.getBatch)
	mux.HandleFunc("POST /api/v1/batches/{id}/samples", api.submitSample)
	mux.HandleFunc("POST /api/v1/batches/{id}/advance", api.advance)
	mux.HandleFunc("POST /api/v1/batches/{id}/resume", api.resume)
	mux.HandleFunc("POST /api/v1/batches/{id}/retests", api.addRetests)
	mux.HandleFunc("POST /api/v1/batches/{id}/release", api.release)
	mux.HandleFunc("GET /api/v1/batches/{id}/events", api.events)
	mux.HandleFunc("POST /api/v1/certificates/{id}/consume", api.consume)
	return securityHeaders(mux)
}

func health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type api struct{ application Application }

func (a *api) createBatch(w http.ResponseWriter, r *http.Request) {
	var request createBatchRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, err)
		return
	}
	batch, err := a.application.CreateBatch(r.Context(), request.command())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, batch)
}

func (a *api) getBatch(w http.ResponseWriter, r *http.Request) {
	batch, err := a.application.Batch(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, batch)
}

func (a *api) submitSample(w http.ResponseWriter, r *http.Request) {
	var request submitSampleRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, err)
		return
	}
	receipt, err := a.application.SubmitSample(r.Context(), r.PathValue("id"), request.command())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, receipt)
}

func (a *api) advance(w http.ResponseWriter, r *http.Request) {
	result, err := a.application.Advance(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *api) resume(w http.ResponseWriter, r *http.Request) {
	var request resumeRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, err)
		return
	}
	batch, err := a.application.Resume(r.Context(), r.PathValue("id"), request.Acknowledgement)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, batch)
}

func (a *api) addRetests(w http.ResponseWriter, r *http.Request) {
	var request retestRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, err)
		return
	}
	readings, err := a.application.AddRetests(r.Context(), r.PathValue("id"), request.Readings)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"readings": readings})
}

func (a *api) release(w http.ResponseWriter, r *http.Request) {
	certificate, replayed, err := a.application.Release(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"certificate": certificate, "replayed": replayed})
}

func (a *api) consume(w http.ResponseWriter, r *http.Request) {
	var request consumeRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, err)
		return
	}
	result, err := a.application.ConsumeCertificate(r.Context(), r.PathValue("id"), request.IdempotencyKey)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *api) events(w http.ResponseWriter, r *http.Request) {
	after := int64(0)
	if raw := r.URL.Query().Get("after"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			writeError(w, domain.NewError(domain.CodeValidation, "after", "event cursor must be an integer"))
			return
		}
		after = parsed
	}
	events, err := a.application.Events(r.Context(), r.PathValue("id"), after)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": events})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return domain.NewError(domain.CodeValidation, "body", "request body must be valid JSON")
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return domain.NewError(domain.CodeValidation, "body", "request body must contain one JSON value")
	}
	return nil
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src 'self'; script-src 'self'; style-src 'self'")
		next.ServeHTTP(w, r)
	})
}
