#!/bin/bash
set -euo pipefail
export AIRFLOW_HOME=/opt/airflow
export AIRFLOW__CORE__DAGS_FOLDER=/opt/airflow/project/airflow/dags
export AIRFLOW__CORE__LOAD_EXAMPLES=false
export AIRFLOW__CORE__EXECUTOR=SequentialExecutor
export PYTHONPATH=/opt/airflow/project
export DATABASE_URL=postgresql://postgres:postgres@host.docker.internal:5432/agri
export OLLAMA_BASE_URL=http://host.docker.internal:11434
export HOME=/home/airflow
export PATH="/home/airflow/.local/bin:${PATH}"
if ! /home/airflow/.local/bin/python -c "import agri, psycopg, rasterio" >/dev/null 2>&1; then
  /home/airflow/.local/bin/pip install --no-cache-dir -e /opt/airflow/project --upgrade-strategy only-if-needed
fi
exec /bin/su --preserve-environment -s /bin/bash -c 'exec airflow standalone' airflow
