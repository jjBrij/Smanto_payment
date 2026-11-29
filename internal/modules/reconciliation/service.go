package reconciliation

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Exception struct {
	ID            uuid.UUID `json:"id"`
	Category      string    `json:"category"`
	ReferenceType string    `json:"reference_type"`
	ReferenceID   string    `json:"reference_id"`
	Details       []byte    `json:"details"`
	Status        string    `json:"status"`
}

type Service struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Service { return &Service{pool} }

// Raise creates a reconciliation exception.
func (s *Service) Raise(ctx context.Context, cat, refType, refID string, details []byte) (uuid.UUID, error) {
	id := uuid.New()
	_, err := s.pool.Exec(ctx, `
		INSERT INTO reconciliation_exceptions (id, category, reference_type, reference_id, details, status, created_at)
		VALUES ($1,$2,$3,$4,$5,'open', now())`,
		id, cat, refType, refID, details)
	return id, err
}

func (s *Service) List(ctx context.Context, status string, limit int) ([]Exception, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, category, reference_type, reference_id, details, status
		FROM reconciliation_exceptions
		WHERE ($1 = '' OR status=$1)
		ORDER BY created_at DESC
		LIMIT $2`, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Exception
	for rows.Next() {
		var e Exception
		if err := rows.Scan(&e.ID, &e.Category, &e.ReferenceType, &e.ReferenceID, &e.Details, &e.Status); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
