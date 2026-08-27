package domain

import "time"

// SensorSample is an immutable device submission before calibration.
type SensorSample struct {
	BatchID        string    `json:"batch_id"`
	Source         Source    `json:"source"`
	Sequence       int64     `json:"sequence"`
	Window         int64     `json:"window"`
	ObservedAt     time.Time `json:"observed_at"`
	RawValue       int64     `json:"raw_value"`
	IdempotencyKey string    `json:"idempotency_key"`
}

// SamePayload determines whether an idempotency replay is safe.
func (s SensorSample) SamePayload(other SensorSample) bool {
	return s.BatchID == other.BatchID &&
		s.Source == other.Source &&
		s.Sequence == other.Sequence &&
		s.Window == other.Window &&
		s.ObservedAt.Equal(other.ObservedAt) &&
		s.RawValue == other.RawValue
}

// SampleReceipt is persisted with the idempotency key.
type SampleReceipt struct {
	WindowVersion int64 `json:"window_version"`
	Replayed      bool  `json:"replayed"`
	Complete      bool  `json:"complete"`
}

// SampleWindow is the optimistic aggregate evaluated by the interlock.
type SampleWindow struct {
	BatchID string                  `json:"batch_id"`
	Number  int64                   `json:"number"`
	Version int64                   `json:"version"`
	Samples map[Source]SensorSample `json:"samples"`
}

// Complete reports whether every named source is present.
func (w SampleWindow) Complete(required []Source) bool {
	for _, source := range required {
		if _, ok := w.Samples[source]; !ok {
			return false
		}
	}
	return true
}

// Clone protects a persisted aggregate from caller mutation.
func (w SampleWindow) Clone() SampleWindow {
	clone := w
	clone.Samples = make(map[Source]SensorSample, len(w.Samples))
	for source, sample := range w.Samples {
		clone.Samples[source] = sample
	}
	return clone
}
