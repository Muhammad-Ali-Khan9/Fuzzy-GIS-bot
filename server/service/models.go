package service

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

var modelHints = map[string]string{
	"llama3.2:3b": "Fast entity/relation style answers; light VRAM",
	"qwen3:4b":    "Strong structured JSON and instruction following",
	"phi4-mini":   "Sharper reasoning when notes or signals conflict",
	"gemma4:e4b":  "Richer extraction; keep prompts short on 4 GB GPUs",
}

// ListChatModels returns allowlisted chat models and whether Ollama has them pulled.
func (s *Service) ListChatModels(ctx context.Context) map[string]any {
	installed := s.ollamaInstalledModels(ctx)
	models := make([]map[string]any, 0, len(s.cfg.OllamaLLMs))
	for _, id := range s.cfg.OllamaLLMs {
		available := true
		if len(installed) > 0 {
			available = installed[id] || installed[stripTag(id)]
		}
		models = append(models, map[string]any{
			"id":        id,
			"label":     modelHints[id],
			"available": available,
		})
	}
	return map[string]any{
		"default": s.cfg.OllamaLLM,
		"embed":   s.cfg.OllamaEmbed,
		"models":  models,
	}
}

func (s *Service) ollamaInstalledModels(ctx context.Context) map[string]bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.cfg.OllamaBaseURL+"/api/tags", nil)
	if err != nil {
		return nil
	}
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil
	}
	defer response.Body.Close()
	if response.StatusCode >= 300 {
		return nil
	}
	var body struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		return nil
	}
	out := map[string]bool{}
	for _, model := range body.Models {
		name := strings.TrimSpace(model.Name)
		if name == "" {
			continue
		}
		out[name] = true
		out[stripTag(name)] = true
	}
	return out
}

func stripTag(name string) string {
	if i := strings.IndexByte(name, ':'); i >= 0 {
		return name[:i]
	}
	return name
}
