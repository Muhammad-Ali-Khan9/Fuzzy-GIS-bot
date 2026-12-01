package repo

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type ChatMessageRow struct {
	ID     string
	Role   string
	Kind   *string
	Body   *string
	Answer []byte
	Pos    int
}

type ChatThreadRow struct {
	ID          string
	Title       string
	ParcelID    *string
	ParcelLabel *string
	CreatedAt   time.Time
	UpdatedAt   time.Time
	Messages    []ChatMessageRow
}

func (r *Repo) ListChatThreads(ctx context.Context) ([]ChatThreadRow, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, title, parcel_id, parcel_label, created_at, updated_at
		FROM chat_threads
		ORDER BY updated_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var threads []ChatThreadRow
	for rows.Next() {
		var row ChatThreadRow
		if err := rows.Scan(&row.ID, &row.Title, &row.ParcelID, &row.ParcelLabel, &row.CreatedAt, &row.UpdatedAt); err != nil {
			return nil, err
		}
		threads = append(threads, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range threads {
		messages, err := r.chatMessages(ctx, threads[i].ID)
		if err != nil {
			return nil, err
		}
		threads[i].Messages = messages
	}
	return threads, nil
}

func (r *Repo) GetChatThread(ctx context.Context, id string) (*ChatThreadRow, error) {
	var row ChatThreadRow
	err := r.pool.QueryRow(ctx, `
		SELECT id, title, parcel_id, parcel_label, created_at, updated_at
		FROM chat_threads
		WHERE id = $1
	`, id).Scan(&row.ID, &row.Title, &row.ParcelID, &row.ParcelLabel, &row.CreatedAt, &row.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	messages, err := r.chatMessages(ctx, id)
	if err != nil {
		return nil, err
	}
	row.Messages = messages
	return &row, nil
}

func (r *Repo) chatMessages(ctx context.Context, threadID string) ([]ChatMessageRow, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, role, kind, body, answer, position
		FROM chat_messages
		WHERE thread_id = $1
		ORDER BY position ASC, created_at ASC
	`, threadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ChatMessageRow
	for rows.Next() {
		var row ChatMessageRow
		if err := rows.Scan(&row.ID, &row.Role, &row.Kind, &row.Body, &row.Answer, &row.Pos); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (r *Repo) SaveChatThread(ctx context.Context, thread ChatThreadRow) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	_, err = tx.Exec(ctx, `
		INSERT INTO chat_threads (id, title, parcel_id, parcel_label, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (id) DO UPDATE SET
			title = EXCLUDED.title,
			parcel_id = EXCLUDED.parcel_id,
			parcel_label = EXCLUDED.parcel_label,
			updated_at = EXCLUDED.updated_at
	`, thread.ID, thread.Title, thread.ParcelID, thread.ParcelLabel, thread.CreatedAt, thread.UpdatedAt)
	if err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, `DELETE FROM chat_messages WHERE thread_id = $1`, thread.ID); err != nil {
		return err
	}
	for i, message := range thread.Messages {
		pos := message.Pos
		if pos == 0 {
			pos = i
		}
		var answer any
		if len(message.Answer) > 0 {
			answer = string(message.Answer)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO chat_messages (id, thread_id, role, kind, body, answer, position)
			VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7)
		`, message.ID, thread.ID, message.Role, message.Kind, message.Body, answer, pos); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (r *Repo) DeleteChatThread(ctx context.Context, id string) (bool, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM chat_threads WHERE id = $1`, id)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func EncodeAnswer(value any) ([]byte, error) {
	if value == nil {
		return nil, nil
	}
	return json.Marshal(value)
}
