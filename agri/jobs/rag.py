"""Embed the local agronomy notes with Ollama and store the vectors in Postgres."""

from __future__ import annotations

import logging

from agri.config import get_settings
from agri.db import connect
from agri.ollama import embed_text

logger = logging.getLogger(__name__)


def _parse_note(path) -> tuple[str, str]:
    text = path.read_text(encoding="utf-8").strip()
    cause = path.stem
    lines = text.splitlines()
    if lines and lines[0].lower().startswith("cause:"):
        cause = lines[0].split(":", 1)[1].strip()
        body = "\n".join(lines[1:]).strip()
    else:
        body = text
    return cause, body


def index_corpus() -> int:
    settings = get_settings()
    files = sorted(settings.corpus_dir.glob("*.md"))
    if not files:
        raise FileNotFoundError(f"No markdown notes in {settings.corpus_dir}")
    written = 0
    with connect() as conn:
        for path in files:
            cause, body = _parse_note(path)
            vector = embed_text(f"{cause}\n{body}")
            conn.execute(
                """
                INSERT INTO agronomy_chunks (id, cause, source_file, body, embedding)
                VALUES (%s, %s, %s, %s, %s::double precision[])
                """,
                (path.stem, cause, path.name, body, vector),
            )
            written += 1
            logger.info("Indexed %s (%s dims) as %s", path.name, len(vector), cause)
        conn.commit()
    return written
