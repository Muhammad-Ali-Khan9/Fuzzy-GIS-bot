package service

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"agri-api/repo"
)

var ErrUnknownChat = errors.New("unknown chat")

type chatMessageIn struct {
	ID     string          `json:"id"`
	Role   string          `json:"role"`
	Kind   *string         `json:"kind"`
	Text   *string         `json:"text"`
	Answer json.RawMessage `json:"answer"`
}

type chatThreadIn struct {
	ID          string          `json:"id"`
	Title       string          `json:"title"`
	ParcelID    *string         `json:"parcel_id"`
	ParcelLabel *string         `json:"parcel_label"`
	Messages    []chatMessageIn `json:"messages"`
	CreatedAt   *time.Time      `json:"created_at"`
	UpdatedAt   *time.Time      `json:"updated_at"`
}

func (s *Service) ListChats(ctx context.Context) ([]map[string]any, error) {
	rows, err := s.repo.ListChatThreads(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, chatThreadJSON(row))
	}
	return out, nil
}

func (s *Service) GetChat(ctx context.Context, id string) (map[string]any, error) {
	row, err := s.repo.GetChatThread(ctx, id)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, ErrUnknownChat
	}
	return chatThreadJSON(*row), nil
}

func (s *Service) SaveChat(ctx context.Context, raw []byte) (map[string]any, error) {
	var body chatThreadIn
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, err
	}
	if body.ID == "" || body.Title == "" {
		return nil, errors.New("id and title are required")
	}
	now := time.Now().UTC()
	created := now
	updated := now
	if body.CreatedAt != nil {
		created = body.CreatedAt.UTC()
	}
	if body.UpdatedAt != nil {
		updated = body.UpdatedAt.UTC()
	}
	messages := make([]repo.ChatMessageRow, 0, len(body.Messages))
	for i, message := range body.Messages {
		if message.ID == "" || message.Role == "" {
			return nil, errors.New("each message needs id and role")
		}
		row := repo.ChatMessageRow{
			ID:   message.ID,
			Role: message.Role,
			Kind: message.Kind,
			Body: message.Text,
			Pos:  i,
		}
		if len(message.Answer) > 0 && string(message.Answer) != "null" {
			row.Answer = append([]byte(nil), message.Answer...)
		}
		messages = append(messages, row)
	}
	thread := repo.ChatThreadRow{
		ID:          body.ID,
		Title:       body.Title,
		ParcelID:    body.ParcelID,
		ParcelLabel: body.ParcelLabel,
		CreatedAt:   created,
		UpdatedAt:   updated,
		Messages:    messages,
	}
	if err := s.repo.SaveChatThread(ctx, thread); err != nil {
		return nil, err
	}
	return s.GetChat(ctx, body.ID)
}

func (s *Service) DeleteChat(ctx context.Context, id string) error {
	ok, err := s.repo.DeleteChatThread(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return ErrUnknownChat
	}
	return nil
}

func chatThreadJSON(row repo.ChatThreadRow) map[string]any {
	messages := make([]map[string]any, 0, len(row.Messages))
	for _, message := range row.Messages {
		item := map[string]any{
			"id":   message.ID,
			"role": message.Role,
		}
		if message.Kind != nil {
			item["kind"] = *message.Kind
		}
		if message.Body != nil {
			item["text"] = *message.Body
		}
		if len(message.Answer) > 0 {
			var answer any
			if err := json.Unmarshal(message.Answer, &answer); err == nil {
				item["answer"] = answer
			}
		}
		messages = append(messages, item)
	}
	return map[string]any{
		"id":           row.ID,
		"title":        row.Title,
		"parcel_id":    row.ParcelID,
		"parcel_label": row.ParcelLabel,
		"messages":     messages,
		"created_at":   row.CreatedAt.UTC().Format(time.RFC3339Nano),
		"updated_at":   row.UpdatedAt.UTC().Format(time.RFC3339Nano),
	}
}
