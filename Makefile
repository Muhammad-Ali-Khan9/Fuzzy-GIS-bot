.DEFAULT_GOAL := start

.PHONY: start stop tiles api web airflow ollama models

# Pick the host shell by OS: Windows → PowerShell, macOS → zsh, Linux → bash.
ifeq ($(OS),Windows_NT)
  RUN_SVC = powershell -NoProfile -ExecutionPolicy Bypass -File scripts/services.ps1 -Action
else
  UNAME_S := $(shell uname -s 2>/dev/null || echo Linux)
  ifeq ($(UNAME_S),Darwin)
    RUN_SVC = SERVICES_SHELL=zsh zsh scripts/services.sh
  else
    RUN_SVC = SERVICES_SHELL=bash bash scripts/services.sh
  endif
endif

# Ollama starts last and pulls every model in OLLAMA_LLM_MODELS plus OLLAMA_EMBED_MODEL.
start: tiles api web airflow ollama
	@echo Map     http://127.0.0.1:3001
	@echo API     http://127.0.0.1:8000
	@echo Martin  http://127.0.0.1:3000/catalog
	@echo TiTiler http://127.0.0.1:8081
	@echo Airflow http://127.0.0.1:8080
	@echo Ollama  http://127.0.0.1:11434
	@echo Postgres stays outside this file. Start that yourself.

stop:
	$(RUN_SVC) stop
	-docker stop agri-airflow
	-docker stop ollama
	docker compose stop

tiles:
	docker compose up -d martin titiler

airflow:
	$(RUN_SVC) airflow

ollama:
	$(RUN_SVC) ollama

models:
	$(RUN_SVC) models

api:
	$(RUN_SVC) api

web:
	$(RUN_SVC) web
