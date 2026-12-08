"""Command line for the same functions the Airflow tasks call."""

from __future__ import annotations

import argparse
import logging


def _configure() -> None:
    logging.basicConfig(level=logging.INFO, format="%(levelname)s %(name)s: %(message)s")


def _check() -> int:
    from agri.config import get_settings
    from agri.db import connect

    settings = get_settings()
    print(f"database: {settings.database_summary()}")
    print(f"agromonitoring: {'key set' if settings.agromonitoring_configured else 'key missing'}")
    print(f"agromonitoring url: {settings.agromonitoring_base_url}")
    models = ", ".join(settings.ollama_llm_models) or settings.ollama_llm_model
    print(
        f"ollama: {settings.ollama_base_url} "
        f"model={settings.ollama_llm_model} models=[{models}] embed={settings.ollama_embed_model}"
    )
    print(f"parcels: {settings.parcels_path} exists={settings.parcels_path.is_file()}")
    print(f"cog: {settings.cog_path} exists={settings.cog_path.is_file()}")
    print(f"corpus: {settings.corpus_dir}")
    print(f"martin: {settings.martin_public_url}")
    print(f"titiler: {settings.titiler_public_url}")
    try:
        with connect() as conn:
            row = conn.execute("SELECT PostGIS_Version() AS version").fetchone()
        print(f"database connection ok, postgis {row['version']}")
    except Exception as exc:
        print(f"database connection failed: {exc}")
        return 1
    return 0


def _pipeline() -> int:
    from agri.config import get_settings
    from agri.db import apply_schema
    from agri.jobs.assessment import assess_all
    from agri.jobs.geospatial import compute_ndvi, load_parcels
    from agri.jobs.weather import ingest_all

    apply_schema()
    print(f"parcels loaded: {load_parcels()}")
    print(f"ndvi rows: {compute_ndvi()}")
    if get_settings().agromonitoring_configured:
        print(f"weather rows: {ingest_all()}")
    else:
        print("AGROMONITORING_API_KEY is empty, so weather was not fetched. Assessment will assume moisture 0.5.")
    print(f"assessments: {assess_all()}")
    from agri.jobs.loan_risk import refresh_all as refresh_loan_risk

    print(f"loan_risk: {refresh_loan_risk()}")
    from agri.jobs.fkg import sync_all

    print(f"fkg: {sync_all()}")
    return 0


def _serve() -> int:
    print("The query API is the Go server in server/. From the project root:")
    print("  cd server")
    print("  go run ./cmd")
    return 0


def main() -> None:
    _configure()
    parser = argparse.ArgumentParser(description="Precision agriculture prototype")
    sub = parser.add_subparsers(dest="command", required=True)
    sub.add_parser("check", help="Show config and try the database")
    sub.add_parser("init-db", help="Create tables in the database from DATABASE_URL")
    sub.add_parser("geospatial", help="Load parcels and compute NDVI")
    sub.add_parser("weather", help="Fetch AgroMonitoring weather and soil for every parcel and store it")
    sub.add_parser("assess", help="Write fuzzy assessments from stored NDVI and weather")
    sub.add_parser(
        "fkg",
        help="Sync FKG nodes and managed edges (stress, cause, risk, NDVI trend, grows, adjacency, near-stress)",
    )
    sub.add_parser(
        "risk",
        help="Rebuild seasonal history + rule-based loan-risk scores (parcel_season_history / parcel_loan_risk)",
    )
    sub.add_parser("index", help="Embed agronomy notes into Postgres with Ollama")
    sub.add_parser(
        "pipeline",
        help="Schema, parcels, NDVI, weather if configured, assess, FKG sync, then loan-risk refresh",
    )
    sub.add_parser("serve", help="Print how to start the Go query API")
    args = parser.parse_args()

    if args.command == "check":
        raise SystemExit(_check())
    if args.command == "init-db":
        from agri.db import apply_schema

        apply_schema()
        print("schema applied")
        return
    if args.command == "geospatial":
        from agri.jobs.geospatial import compute_ndvi, load_parcels

        print(f"parcels loaded: {load_parcels()}")
        print(f"ndvi rows: {compute_ndvi()}")
        return
    if args.command == "weather":
        from agri.jobs.weather import ingest_all

        print(f"weather rows: {ingest_all()}")
        return
    if args.command == "assess":
        from agri.jobs.assessment import assess_all

        print(f"assessments: {assess_all()}")
        return
    if args.command == "fkg":
        from agri.jobs.fkg import sync_all

        print(f"fkg: {sync_all()}")
        return
    if args.command == "risk":
        from agri.jobs.loan_risk import refresh_all as refresh_loan_risk

        print(f"loan_risk: {refresh_loan_risk()}")
        return
    if args.command == "index":
        from agri.jobs.rag import index_corpus

        print(f"chunks indexed: {index_corpus()}")
        return
    if args.command == "pipeline":
        raise SystemExit(_pipeline())
    if args.command == "serve":
        raise SystemExit(_serve())


if __name__ == "__main__":
    main()
