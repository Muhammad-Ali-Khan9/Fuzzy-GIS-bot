package config

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/joho/godotenv"
)

type Settings struct {
	DatabaseURL      string
	AgroKey          string
	OllamaBaseURL    string
	OllamaLLM        string
	OllamaEmbed      string
	MartinPublicURL  string
	TitilerPublicURL string
	CogInternalURL   string
	Addr             string
	Root             string
}

func Load() Settings {
	root := projectRoot()
	_ = godotenv.Load(filepath.Join(root, ".env"))
	return Settings{
		DatabaseURL:      env("DATABASE_URL", "postgresql://postgres:postgres@localhost:5432/agri"),
		AgroKey:          os.Getenv("AGROMONITORING_API_KEY"),
		OllamaBaseURL:    strings.TrimRight(env("OLLAMA_BASE_URL", "http://localhost:11434"), "/"),
		OllamaLLM:        env("OLLAMA_LLM_MODEL", "llama3.2:3b"),
		OllamaEmbed:      env("OLLAMA_EMBED_MODEL", "nomic-embed-text"),
		MartinPublicURL:  strings.TrimRight(env("MARTIN_PUBLIC_URL", "http://localhost:3000"), "/"),
		TitilerPublicURL: strings.TrimRight(env("TITILER_PUBLIC_URL", "http://localhost:8081"), "/"),
		CogInternalURL:   env("COG_INTERNAL_URL", "file:///data/ndvi_sample.tif"),
		Addr:             env("API_ADDR", "127.0.0.1:8000"),
		Root:             root,
	}
}

func (s Settings) AgroConfigured() bool {
	return strings.TrimSpace(s.AgroKey) != ""
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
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
