"""Daily field pipeline.

Trigger from the Airflow UI. With no schedule, nothing calls AgroMonitoring
until you run this DAG. If AGROMONITORING_API_KEY is empty, the weather tasks
skip and the assessment still runs from NDVI.
"""

from __future__ import annotations

import sys
from datetime import datetime, timedelta
from pathlib import Path

from airflow.decorators import dag, task
from airflow.utils.task_group import TaskGroup
from airflow.utils.trigger_rule import TriggerRule

ROOT = Path(__file__).resolve().parents[2]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))


@dag(
    dag_id="precision_ag_pipeline",
    description="Create tables, load parcels and NDVI, store AgroMonitoring weather and soil, write fuzzy assessments, sync FKG, refresh loan risk.",
    schedule=None,
    start_date=datetime(2026, 1, 1),
    catchup=False,
    max_active_runs=1,
    default_args={
        "owner": "agri",
        "retries": 1,
        "retry_delay": timedelta(minutes=2),
    },
    tags=["precision-ag"],
)
def precision_ag_pipeline():
    @task
    def ensure_schema() -> None:
        from agri.db import apply_schema

        apply_schema()

    @task
    def load_parcels() -> int:
        from agri.jobs.geospatial import load_parcels as run

        return run()

    @task
    def zonal_ndvi() -> int:
        from agri.jobs.geospatial import compute_ndvi

        return compute_ndvi()

    @task
    def list_weather_targets() -> list[dict]:
        from agri.jobs.weather import list_targets

        return list_targets()

    @task(max_active_tis_per_dag=1, retries=2, retry_delay=timedelta(minutes=1))
    def store_weather(target: dict) -> str:
        from airflow.exceptions import AirflowSkipException

        from agri.config import get_settings

        if not get_settings().agromonitoring_configured:
            raise AirflowSkipException(
                "AGROMONITORING_API_KEY is empty. Set it in .env and rerun this DAG to store weather."
            )
        from agri.jobs.weather import fetch_and_store

        return fetch_and_store(target)

    @task(trigger_rule=TriggerRule.NONE_FAILED_MIN_ONE_SUCCESS)
    def assess_parcels() -> int:
        from agri.jobs.assessment import assess_all

        return assess_all()

    @task
    def sync_fkg() -> dict:
        from agri.jobs.fkg import sync_all

        return sync_all()

    @task
    def refresh_loan_risk() -> dict:
        from agri.jobs.loan_risk import refresh_all

        return refresh_all()

    ready = ensure_schema()
    with TaskGroup("geospatial"):
        loaded = load_parcels()
        ndvi = zonal_ndvi()
        loaded >> ndvi

    with TaskGroup("weather"):
        targets = list_weather_targets()
        stored = store_weather.expand(target=targets)

    ready >> loaded >> targets
    assessed = assess_parcels()
    ndvi >> assessed
    stored >> assessed
    risk = refresh_loan_risk()
    fkg = sync_fkg()
    assessed >> risk >> fkg


precision_ag_pipeline()
