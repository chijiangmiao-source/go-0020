package domain

import (
	"encoding/json"
	"time"
)

// Event is a non-blocking, persistable record used for resumable UI reads.
type Event struct {
	Sequence int64           `json:"sequence"`
	BatchID  string          `json:"batch_id"`
	Type     string          `json:"type"`
	At       time.Time       `json:"at"`
	Data     json.RawMessage `json:"data,omitempty"`
}

// NewEvent marshals a typed event body at the transaction boundary.
func NewEvent(batchID, kind string, at time.Time, data any) (Event, error) {
	encoded, err := json.Marshal(data)
	if err != nil {
		return Event{}, err
	}
	return Event{BatchID: batchID, Type: kind, At: at.UTC(), Data: encoded}, nil
}
