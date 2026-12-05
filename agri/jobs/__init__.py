"""Jobs called by Airflow tasks and by `python -m agri`."""

from agri.jobs.assessment import assess_all
from agri.jobs.fkg import sync_all
from agri.jobs.geospatial import compute_ndvi, load_parcels
from agri.jobs.loan_risk import refresh_all as refresh_loan_risk
from agri.jobs.rag import index_corpus
from agri.jobs.weather import fetch_and_store, list_targets

__all__ = [
    "assess_all",
    "compute_ndvi",
    "fetch_and_store",
    "index_corpus",
    "list_targets",
    "load_parcels",
    "refresh_loan_risk",
    "sync_all",
]
