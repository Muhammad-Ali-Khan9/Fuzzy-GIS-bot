package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

var DefaultLLMModels = []string{
	"llama3.2:3b",
	"qwen3:4b",
	"phi4-mini",
	"gemma4:e4b",
}

type Settings struct {
	DatabaseURL      string
	AgroKey          string
	OllamaBaseURL    string
	OllamaLLM        string
	OllamaLLMs       []string
	OllamaEmbed      string
	MartinPublicURL  string
	TitilerPublicURL string
	CogInternalURL   string
	Addr             string
	Root             string
	// Research defaults for risk-adjusted working-capital loan sizing (USD).
	LoanUSDPerHa          float64
	LoanAnnualInterest    float64
	LoanSeasonYearFraction float64
}

func Load() Settings {
	root := projectRoot()
	_ = godotenv.Load(filepath.Join(root, ".env"))
	llm := env("OLLAMA_LLM_MODEL", "llama3.2:3b")
	models := parseModelList(env("OLLAMA_LLM_MODELS", strings.Join(DefaultLLMModels, ",")))
	if len(models) == 0 {
		models = append([]string{}, DefaultLLMModels...)
	}
	models = ensureModel(models, llm)
	return Settings{
		DatabaseURL:            env("DATABASE_URL", "postgresql://postgres:postgres@localhost:5432/agri"),
		AgroKey:                os.Getenv("AGROMONITORING_API_KEY"),
		OllamaBaseURL:          strings.TrimRight(env("OLLAMA_BASE_URL", "http://localhost:11434"), "/"),
		OllamaLLM:              llm,
		OllamaLLMs:             models,
		OllamaEmbed:            env("OLLAMA_EMBED_MODEL", "nomic-embed-text"),
		MartinPublicURL:        strings.TrimRight(env("MARTIN_PUBLIC_URL", "http://localhost:3000"), "/"),
		TitilerPublicURL:       strings.TrimRight(env("TITILER_PUBLIC_URL", "http://localhost:8081"), "/"),
		CogInternalURL:         env("COG_INTERNAL_URL", "file:///data/ndvi_sample.tif"),
		Addr:                   env("API_ADDR", "127.0.0.1:8000"),
		Root:                   root,
		LoanUSDPerHa:           envFloat("LOAN_USD_PER_HA", 650),
		LoanAnnualInterest:     envFloat("LOAN_ANNUAL_INTEREST", 0.12),
		LoanSeasonYearFraction: envFloat("LOAN_SEASON_YEAR_FRACTION", 0.5),
	}
}

func (s Settings) AgroConfigured() bool {
	return strings.TrimSpace(s.AgroKey) != ""
}

// ResolveLLM returns an allowlisted chat model. Empty requested → default.
func (s Settings) ResolveLLM(requested string) (string, error) {
	requested = strings.TrimSpace(requested)
	if requested == "" {
		return s.OllamaLLM, nil
	}
	for _, model := range s.OllamaLLMs {
		if model == requested {
			return model, nil
		}
	}
	return "", fmt.Errorf("model %q is not in OLLAMA_LLM_MODELS", requested)
}

func parseModelList(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	seen := map[string]bool{}
	for _, part := range parts {
		name := strings.TrimSpace(part)
		if name == "" || seen[name] {
			continue
		}
		// Embed model is not a chat picker option.
		if name == "nomic-embed-text" || strings.Contains(name, "embed") {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

func ensureModel(models []string, required string) []string {
	required = strings.TrimSpace(required)
	if required == "" {
		return models
	}
	for _, model := range models {
		if model == required {
			return models
		}
	}
	return append([]string{required}, models...)
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func envFloat(name string, fallback float64) float64 {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback
	}
	parsed, err := strconv.ParseFloat(raw, 64)
	if err != nil || parsed < 0 {
		return fallback
	}
	return parsed
}

func projectRoot() string {
	if root := os.Getenv("AGRI_ROOT"); root != "" {
		return root
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "."
	}
	if _, err := os.Stat(filepath.Join(cwd, "sql", "001_init.sql")); err == nil {
		return cwd
	}
	parent := filepath.Dir(cwd)
	if _, err := os.Stat(filepath.Join(parent, "sql", "001_init.sql")); err == nil {
		return parent
	}
	return cwd
}
