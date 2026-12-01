.DEFAULT_GOAL := start

.PHONY: start stop tiles api web airflow ollama

start: tiles api web airflow ollama
	@echo Map     http://127.0.0.1:3001
	@echo API     http://127.0.0.1:8000
	@echo Martin  http://127.0.0.1:3000/catalog
	@echo TiTiler http://127.0.0.1:8081
	@echo Airflow http://127.0.0.1:8080
	@echo Ollama  http://127.0.0.1:11434
	@echo Postgres stays outside this file. Start that yourself.

stop:
	powershell -NoProfile -ExecutionPolicy Bypass -File scripts/services.ps1 -Action stop
	-docker stop agri-airflow
	-docker stop ollama
	docker compose stop

tiles:
	docker compose up -d martin titiler

airflow:
	powershell -NoProfile -ExecutionPolicy Bypass -File scripts/services.ps1 -Action airflow

ollama:
	powershell -NoProfile -ExecutionPolicy Bypass -File scripts/services.ps1 -Action ollama

api:
	powershell -NoProfile -ExecutionPolicy Bypass -File scripts/services.ps1 -Action api

web:
	powershell -NoProfile -ExecutionPolicy Bypass -File scripts/services.ps1 -Action web
