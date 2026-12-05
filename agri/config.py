"""Paths and environment. Secrets stay in the environment, never in code."""

from __future__ import annotations

import os
from dataclasses import dataclass
from pathlib import Path
from urllib.parse import urlparse

from dotenv import load_dotenv

ROOT = Path(__file__).resolve().parents[1]
load_dotenv(ROOT / ".env")


def _path(name: str, default: str) -> Path:
    raw = os.environ.get(name, default)
    path = Path(raw)
    if not path.is_absolute():
        path = ROOT / path
    return path


@dataclass(frozen=True)
class Settings:
    database_url: str
    agromonitoring_api_key: str
    agromonitoring_base_url: str
    ollama_base_url: str
    ollama_llm_model: str
    ollama_llm_models: tuple[str, ...]
    ollama_embed_model: str
    parcels_path: Path
    cog_path: Path
    corpus_dir: Path
    martin_public_url: str
    titiler_public_url: str
    cog_internal_url: str

    @property
    def agromonitoring_configured(self) -> bool:
        return bool(self.agromonitoring_api_key.strip())

    def database_summary(self) -> str:
        parsed = urlparse(self.database_url)
        database = parsed.path.lstrip("/") or "(none)"
        host = parsed.hostname or "(none)"
        port = parsed.port or 5432
        user = parsed.username or "(none)"
        return f"{user}@{host}:{port}/{database}"


def get_settings() -> Settings:
    return Settings(
        database_url=os.environ.get(
            "DATABASE_URL",
            "postgresql://postgres:postgres@localhost:5432/agri",
        ),
        agromonitoring_api_key=os.environ.get("AGROMONITORING_API_KEY", ""),
        agromonitoring_base_url=os.environ.get(
            "AGROMONITORING_BASE_URL",
            "https://api.agromonitoring.com/agro/1.0",
        ).rstrip("/"),
        ollama_base_url=os.environ.get("OLLAMA_BASE_URL", "http://localhost:11434").rstrip("/"),
        ollama_llm_model=os.environ.get("OLLAMA_LLM_MODEL", "llama3.2:3b"),
        ollama_llm_models=tuple(
            part.strip()
            for part in os.environ.get(
                "OLLAMA_LLM_MODELS",
                "llama3.2:3b,qwen3:4b,phi4-mini,gemma4:e4b",
            ).split(",")
            if part.strip() and "embed" not in part.strip()
        ),
        ollama_embed_model=os.environ.get("OLLAMA_EMBED_MODEL", "nomic-embed-text"),
        parcels_path=_path("PARCELS_PATH", "data/parcels.geojson"),
        cog_path=_path("COG_PATH", "data/ndvi_sample.tif"),
        corpus_dir=_path("CORPUS_DIR", "data/corpus"),
        martin_public_url=os.environ.get("MARTIN_PUBLIC_URL", "http://localhost:3000").rstrip("/"),
        titiler_public_url=os.environ.get("TITILER_PUBLIC_URL", "http://localhost:8081").rstrip("/"),
        cog_internal_url=os.environ.get("COG_INTERNAL_URL", "file:///data/ndvi_sample.tif"),
    )
