package storage

import (
	"archive-deacidification-chamber/internal/domain"
	"context"
	"encoding/json"
)

// Events provides a durable non-blocking cursor over committed process events.
func (s *SQLiteRepository) Events(ctx context.Context, batchID string, after int64) ([]domain.Event, error) {
	if _, err := s.Batch(ctx, batchID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT sequence, type, occurred_at, data
        FROM events WHERE batch_id = ? AND sequence > ? ORDER BY sequence`, batchID, after)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := make([]domain.Event, 0)
	for rows.Next() {
		var event domain.Event
		var occurred string
		var data []byte
		if err := rows.Scan(&event.Sequence, &event.Type, &occurred, &data); err != nil {
			return nil, err
		}
		event.BatchID = batchID
		event.At, err = parseTime(occurred)
		if err != nil {
			return nil, err
		}
		event.Data = append(json.RawMessage(nil), data...)
		events = append(events, event)
	}
	return events, rows.Err()
}
