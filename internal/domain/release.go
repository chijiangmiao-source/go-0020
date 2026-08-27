package domain

import "time"

// RetestReading is a surface-pH observation from one independently named point.
type RetestReading struct {
	BatchID    string    `json:"batch_id"`
	Point      string    `json:"point"`
	Value      Quantity  `json:"value"`
	RecordedAt time.Time `json:"recorded_at"`
}

// ReleaseCertificate is unique per batch and can be consumed exactly once.
type ReleaseCertificate struct {
	ID                    string     `json:"id"`
	BatchID               string     `json:"batch_id"`
	Digest                string     `json:"digest"`
	IssuedAt              time.Time  `json:"issued_at"`
	ConsumedAt            *time.Time `json:"consumed_at,omitempty"`
	ConsumeIdempotencyKey string     `json:"-"`
}

// Clone prevents mutation of the persisted consumption time.
func (c ReleaseCertificate) Clone() ReleaseCertificate {
	clone := c
	if c.ConsumedAt != nil {
		value := *c.ConsumedAt
		clone.ConsumedAt = &value
	}
	return clone
}
