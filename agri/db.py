"""Postgres connection and schema apply. The database itself is started by you."""

from __future__ import annotations

from pathlib import Path

import psycopg
from psycopg.rows import dict_row

from agri.config import ROOT, get_settings

SCHEMA_PATH = ROOT / "sql" / "001_init.sql"
SQL_DIR = ROOT / "sql"


def connect() -> psycopg.Connection:
    return psycopg.connect(get_settings().database_url, row_factory=dict_row)


def _run_script(conn: psycopg.Connection, path: Path) -> None:
    script = path.read_text(encoding="utf-8")
    statements = [part.strip() for part in script.split(";") if part.strip()]
    for statement in statements:
        conn.execute(statement)


def apply_schema(path: Path | None = None) -> None:
    """Apply one SQL file, or every sql/*.sql migration in name order when path is omitted."""
    with connect() as conn:
        if path is not None:
            _run_script(conn, path)
        else:
            for script in sorted(SQL_DIR.glob("*.sql")):
                _run_script(conn, script)
        conn.commit()
