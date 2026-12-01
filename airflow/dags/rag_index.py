"""Embed agronomy notes. Run when the files in data/corpus change, not on every weather pull."""

from __future__ import annotations

import sys
from datetime import datetime
from pathlib import Path

from airflow.decorators import dag, task

ROOT = Path(__file__).resolve().parents[2]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))


@dag(
    dag_id="rag_index",
    description="Embed data/corpus into agronomy_chunks using the local Ollama embedding model.",
    schedule=None,
    start_date=datetime(2026, 1, 1),
    catchup=False,
    max_active_runs=1,
    tags=["precision-ag", "rag"],
)
def rag_index():
    @task(retries=1)
    def index_notes() -> int:
        from agri.jobs.rag import index_corpus

        return index_corpus()

    index_notes()


rag_index()
