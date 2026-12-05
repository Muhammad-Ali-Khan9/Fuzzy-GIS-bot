"""Local Ollama client. The server is already running; this only calls it."""

from __future__ import annotations

import httpx

from agri.config import get_settings


def embed_text(text: str) -> list[float]:
    settings = get_settings()
    base = settings.ollama_base_url
    with httpx.Client(timeout=120) as client:
        response = client.post(
            f"{base}/api/embed",
            json={"model": settings.ollama_embed_model, "input": text},
        )
        if response.status_code == 404:
            response = client.post(
                f"{base}/api/embeddings",
                json={"model": settings.ollama_embed_model, "prompt": text},
            )
        response.raise_for_status()
        body = response.json()
    if "embeddings" in body:
        return [float(value) for value in body["embeddings"][0]]
    return [float(value) for value in body["embedding"]]


def chat_json(system: str, user: str) -> str:
    settings = get_settings()
    schema = {
        "type": "object",
        "properties": {
            "diagnosis": {"type": "string"},
            "confidence": {"type": "number"},
            "evidence": {"type": "array", "items": {"type": "string"}},
            "action": {"type": "string"},
            "history": {"type": "string"},
        },
        "required": ["diagnosis", "confidence", "evidence", "action", "history"],
    }
    with httpx.Client(timeout=180) as client:
        response = client.post(
            f"{settings.ollama_base_url}/api/chat",
            json={
                "model": settings.ollama_llm_model,
                "stream": False,
                "format": schema,
                "options": {"num_ctx": 2048, "num_predict": 256},
                "messages": [
                    {"role": "system", "content": system},
                    {"role": "user", "content": user},
                ],
            },
        )
        response.raise_for_status()
        return response.json()["message"]["content"]
