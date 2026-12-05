package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"agri-api/config"
)

var errNotFound = errors.New("not found")

func embedText(ctx context.Context, cfg config.Settings, text string) ([]float64, error) {
	body, err := postJSON(ctx, cfg.OllamaBaseURL+"/api/embed", map[string]any{
		"model": cfg.OllamaEmbed,
		"input": text,
	}, 120*time.Second)
	if err == nil {
		var modern struct {
			Embeddings [][]float64 `json:"embeddings"`
		}
		if json.Unmarshal(body, &modern) == nil && len(modern.Embeddings) > 0 {
			return modern.Embeddings[0], nil
		}
	} else if !errors.Is(err, errNotFound) {
		return nil, err
	}
	legacyBody, err := postJSON(ctx, cfg.OllamaBaseURL+"/api/embeddings", map[string]any{
		"model":  cfg.OllamaEmbed,
		"prompt": text,
	}, 120*time.Second)
	if err != nil {
		return nil, err
	}
	var legacy struct {
		Embedding []float64 `json:"embedding"`
	}
	if err := json.Unmarshal(legacyBody, &legacy); err != nil || len(legacy.Embedding) == 0 {
		return nil, fmt.Errorf("ollama embed response had no vector")
	}
	return legacy.Embedding, nil
}

func chatJSON(ctx context.Context, cfg config.Settings, model, system, user string) (map[string]any, error) {
	if strings.TrimSpace(model) == "" {
		model = cfg.OllamaLLM
	}
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"diagnosis":      map[string]string{"type": "string"},
			"confidence":     map[string]string{"type": "number"},
			"summary":        map[string]string{"type": "string"},
			"reason":         map[string]string{"type": "string"},
			"evidence":       map[string]any{"type": "array", "items": map[string]string{"type": "string"}},
			"action":         map[string]string{"type": "string"},
			"history":        map[string]string{"type": "string"},
			"note_alignment": map[string]string{"type": "string"},
		},
		"required": []string{"diagnosis", "confidence", "summary", "reason", "evidence", "action", "history", "note_alignment"},
	}
	body, err := postJSON(ctx, cfg.OllamaBaseURL+"/api/chat", map[string]any{
		"model":  model,
		"stream": false,
		"format": schema,
		"options": map[string]any{
			"num_ctx":     2048,
			"num_predict": 256,
		},
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": user},
		},
	}, 240*time.Second)
	if err != nil {
		return nil, err
	}
	var response struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, err
	}
	var answer map[string]any
	if err := json.Unmarshal([]byte(response.Message.Content), &answer); err != nil {
		return nil, fmt.Errorf("ollama did not return JSON: %w", err)
	}
	return answer, nil
}

func postJSON(ctx context.Context, url string, payload any, timeout time.Duration) ([]byte, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, err
	}
	if response.StatusCode == http.StatusNotFound {
		return nil, errNotFound
	}
	if response.StatusCode >= 300 {
		return nil, fmt.Errorf("ollama %s: %s", response.Status, truncate(string(body), 300))
	}
	return body, nil
}
