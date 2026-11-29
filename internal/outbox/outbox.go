package outbox

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/segmentio/kafka-go"
)

type Writer struct{}

func NewWriter() *Writer { return &Writer{} }

type Event struct {
	ID            uuid.UUID       `json:"id"`
	Type          string          `json:"type"`
	Payload       json.RawMessage `json:"payload"`
	CorrelationID string          `json:"correlation_id"`
	CausationID   string          `json:"causation_id"`
	OccurredAt    time.Time       `json:"occurred_at"`
	Version       int             `json:"version"`
}

// Emit inserts an outbox row inside the caller's transaction.
func (w *Writer) Emit(ctx context.Context, tx pgx.Tx, eventType string, payload any) error {
	buf, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO outbox_events (id, event_type, payload, created_at)
		VALUES ($1,$2,$3, now())`,
		uuid.New(), eventType, buf)
	return err
}

type Relay struct {
	pool     *pgxpool.Pool
	writer   *kafka.Writer
	batch    int
	interval time.Duration
}

func NewRelay(pool *pgxpool.Pool, brokers []string) *Relay {
	return &Relay{
		pool:     pool,
		batch:    100,
		interval: 200 * time.Millisecond,
		writer: &kafka.Writer{
			Addr:         kafka.TCP(brokers...),
			Balancer:     &kafka.LeastBytes{},
			RequiredAcks: kafka.RequireAll,
		},
	}
}

func (r *Relay) Run(ctx context.Context) {
	t := time.NewTicker(r.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := r.publishBatch(ctx); err != nil {
				fmt.Printf("❌ Relay Error: %v\n", err) // <-- Add this
			}
		}
	}
}

func (r *Relay) publishBatch(ctx context.Context) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	rows, err := tx.Query(ctx, `
		SELECT id, event_type, payload
		FROM outbox_events
		WHERE published_at IS NULL
		ORDER BY created_at
		LIMIT $1
		FOR UPDATE SKIP LOCKED`, r.batch)
	if err != nil {
		return err
	}
	type row struct {
		id   uuid.UUID
		typ  string
		data []byte
	}
	var batch []row
	for rows.Next() {
		var rr row
		if err := rows.Scan(&rr.id, &rr.typ, &rr.data); err != nil {
			rows.Close()
			return err
		}
		batch = append(batch, rr)
	}
	rows.Close()
	if len(batch) == 0 {
		return tx.Commit(ctx)
	}

	msgs := make([]kafka.Message, 0, len(batch))
	for _, rr := range batch {
		env, _ := json.Marshal(Event{
			ID: rr.id, Type: rr.typ, Payload: rr.data,
			OccurredAt: time.Now().UTC(), Version: 1,
		})
		msgs = append(msgs, kafka.Message{
			Key: []byte(rr.typ), Value: env, Topic: rr.typ,
		})
	}
	if err := r.writer.WriteMessages(ctx, msgs...); err != nil {
		return err
	}
	for _, rr := range batch {
		if _, err := tx.Exec(ctx,
			`UPDATE outbox_events SET published_at=now() WHERE id=$1`, rr.id); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
