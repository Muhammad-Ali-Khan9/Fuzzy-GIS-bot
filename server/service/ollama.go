package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"agri-api/config"
)

var (
	errNotFound  = errors.New("not found")
	thinkBlockRe = regexp.MustCompile(`(?is)<(?:think|thinking)>.*?</(?:think|thinking)>`)
	fenceBlockRe = regexp.MustCompile("(?is)```(?:json)?\\s*(\\{.*?\\})\\s*```")
	thinkOpenRe  = regexp.MustCompile(`(?is)<(?:think|thinking)>`)
)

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
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"summary":        map[string]string{"type": "string"},
			"evidence":       map[string]any{"type": "array", "items": map[string]string{"type": "string"}},
			"note_alignment": map[string]string{"type": "string"},
		},
		"required": []string{"summary", "evidence", "note_alignment"},
	}
	return chatJSONWithSchema(ctx, cfg, model, system, user, schema, 768)
}

func chatReplyJSON(ctx context.Context, cfg config.Settings, model, system, user string) (map[string]any, error) {
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"reply": map[string]string{"type": "string"},
		},
		"required": []string{"reply"},
	}
	return chatJSONWithSchema(ctx, cfg, model, system, user, schema, 384)
}

func chatJSONWithSchema(ctx context.Context, cfg config.Settings, model, system, user string, schema map[string]any, numPredict int) (map[string]any, error) {
	if strings.TrimSpace(model) == "" {
		model = cfg.OllamaLLM
	}
	if numPredict <= 0 {
		numPredict = 512
	}
	// think:false is top-level so reasoning models do not burn num_predict on hidden thinking.
	body, err := postJSON(ctx, cfg.OllamaBaseURL+"/api/chat", map[string]any{
		"model":  model,
		"stream": false,
		"think":  false,
		"format": schema,
		"options": map[string]any{
			"num_ctx":     4096,
			"num_predict": numPredict,
			"temperature": 0.2,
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
			Content  string `json:"content"`
			Thinking string `json:"thinking"`
		} `json:"message"`
		DoneReason string `json:"done_reason"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, err
	}
	content := strings.TrimSpace(response.Message.Content)
	if content == "" {
		content = strings.TrimSpace(response.Message.Thinking)
	}
	answer, parseErr := parseModelJSON(content)
	if parseErr != nil {
		return nil, fmt.Errorf("ollama did not return JSON: %w (done_reason=%s)", parseErr, response.DoneReason)
	}
	return answer, nil
}

func parseModelJSON(content string) (map[string]any, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, errors.New("empty model content")
	}
	// qwen3 and similar may wrap reasoning; strip before parsing.
	content = thinkBlockRe.ReplaceAllString(content, "")
	if loc := thinkOpenRe.FindStringIndex(content); loc != nil {
		// Truncation can leave an unclosed think block; keep any JSON after it.
		tail := content[loc[0]:]
		if brace := strings.Index(tail, "{"); brace >= 0 {
			content = content[:loc[0]] + tail[brace:]
		} else {
			content = content[:loc[0]]
		}
	}
	content = strings.TrimSpace(content)
	if match := fenceBlockRe.FindStringSubmatch(content); len(match) == 2 {
		content = strings.TrimSpace(match[1])
	}
	var answer map[string]any
	if err := json.Unmarshal([]byte(content), &answer); err == nil {
		return answer, nil
	}
	extracted := extractJSONObject(content)
	if extracted == "" {
		return nil, errors.New("unexpected end of JSON input")
	}
	if err := json.Unmarshal([]byte(extracted), &answer); err != nil {
		// Truncated generations often stop mid-string; try a light repair.
		if repaired := repairTruncatedJSON(extracted); repaired != "" {
			if err2 := json.Unmarshal([]byte(repaired), &answer); err2 == nil {
				return answer, nil
			}
		}
		return nil, err
	}
	return answer, nil
}

func extractJSONObject(content string) string {
	start := strings.Index(content, "{")
	if start < 0 {
		return ""
	}
	depth := 0
	inString := false
	escape := false
	for i := start; i < len(content); i++ {
		ch := content[i]
		if inString {
			if escape {
				escape = false
				continue
			}
			if ch == '\\' {
				escape = true
				continue
			}
			if ch == '"' {
				inString = false
			}
			continue
		}
		switch ch {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return content[start : i+1]
			}
		}
	}
	// Incomplete object — return from first brace for repair attempts.
	return content[start:]
}

func repairTruncatedJSON(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || !strings.HasPrefix(raw, "{") {
		return ""
	}
	// Close an open string if truncation happened mid-value.
	inString := false
	escape := false
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if inString {
			if escape {
				escape = false
				continue
			}
			if ch == '\\' {
				escape = true
				continue
			}
			if ch == '"' {
				inString = false
			}
			continue
		}
		if ch == '"' {
			inString = true
		}
	}
	if inString {
		raw += `"`
	}
	// Drop a trailing comma before closing.
	raw = strings.TrimRight(raw, " \t\r\n")
	raw = strings.TrimRight(raw, ",")
	openBrace := strings.Count(raw, "{") - strings.Count(raw, "}")
	openBracket := strings.Count(raw, "[") - strings.Count(raw, "]")
	for openBracket > 0 {
		raw += "]"
		openBracket--
	}
	for openBrace > 0 {
		raw += "}"
		openBrace--
	}
	return raw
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
