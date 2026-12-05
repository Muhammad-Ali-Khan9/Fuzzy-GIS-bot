#!/usr/bin/env bash
# Start/stop local api/web helpers and Docker Ollama/Airflow sidecars.
# Invoked as: bash scripts/services.sh <action>  (Linux)
#             zsh  scripts/services.sh <action>  (macOS)
set -euo pipefail

ACTION="${1:-}"
if [[ -z "$ACTION" ]]; then
  echo "usage: $0 {api|web|airflow|ollama|models|stop}" >&2
  exit 2
fi

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
RUN="$ROOT/.run"
mkdir -p "$RUN"

# Prefer the shell that launched this script for background jobs.
LAUNCHER="${SERVICES_SHELL:-bash}"
if [[ -n "${ZSH_VERSION:-}" ]]; then
  LAUNCHER=zsh
elif [[ -n "${BASH_VERSION:-}" ]]; then
  LAUNCHER=bash
fi

dotenv_value() {
  local name="$1"
  local fallback="$2"
  local file="$ROOT/.env"
  local line key value
  if [[ ! -f "$file" ]]; then
    printf '%s' "$fallback"
    return
  fi
  while IFS= read -r line || [[ -n "$line" ]]; do
    line="${line#"${line%%[![:space:]]*}"}"
    [[ -z "$line" || "$line" == \#* ]] && continue
    key="${line%%=*}"
    key="${key%"${key##*[![:space:]]}"}"
    [[ "$key" != "$name" ]] && continue
    value="${line#*=}"
    value="${value#"${value%%[![:space:]]*}"}"
    value="${value%"${value##*[![:space:]]}"}"
    value="${value#\"}"
    value="${value%\"}"
    value="${value#\'}"
    value="${value%\'}"
    if [[ -n "$value" ]]; then
      printf '%s' "$value"
      return
    fi
  done <"$file"
  printf '%s' "$fallback"
}

# Prints one model name per line: chat allowlist + embed model.
configured_models() {
  local default_chat chat_list embed
  default_chat="$(dotenv_value OLLAMA_LLM_MODEL "llama3.2:3b")"
  chat_list="$(dotenv_value OLLAMA_LLM_MODELS "llama3.2:3b,qwen3:4b,phi4-mini,gemma4:e4b")"
  embed="$(dotenv_value OLLAMA_EMBED_MODEL "nomic-embed-text")"

  printf '%s\n' "$default_chat"
  printf '%s' "$chat_list" | tr ',' '\n'
  printf '%s\n' "$embed"
}

unique_models() {
  configured_models | sed 's/^[[:space:]]*//;s/[[:space:]]*$//' | awk 'NF && !seen[$0]++'
}

wait_ollama_ready() {
  local timeout_sec="${1:-60}"
  local i=0
  while [[ $i -lt $timeout_sec ]]; do
    if curl -fsS --max-time 3 "http://127.0.0.1:11434/api/tags" >/dev/null 2>&1; then
      return 0
    fi
    sleep 1
    i=$((i + 1))
  done
  echo "Ollama did not become ready on http://127.0.0.1:11434 within ${timeout_sec}s" >&2
  return 1
}

ensure_ollama_models() {
  wait_ollama_ready
  local list model
  list="$(unique_models | paste -sd, - | sed 's/,/, /g')"
  echo "Pulling Ollama models: $list"
  while IFS= read -r model; do
    [[ -z "$model" ]] && continue
    echo "  ollama pull $model"
    docker exec ollama ollama pull "$model"
  done < <(unique_models)
  echo "Ollama models ready"
}

is_running() {
  local name="$1"
  local pid_file="$RUN/$name.pid"
  [[ -f "$pid_file" ]] || return 1
  local proc_id
  proc_id="$(tr -d '[:space:]' <"$pid_file")"
  [[ -n "$proc_id" ]] || return 1
  kill -0 "$proc_id" 2>/dev/null
}

start_logged() {
  local name="$1"
  local workdir="$2"
  shift 2
  local cmd="$*"
  local pid_file="$RUN/$name.pid"
  local out_log="$RUN/$name.out.log"
  local err_log="$RUN/$name.err.log"

  if is_running "$name"; then
    echo "$name already running ($(tr -d '[:space:]' <"$pid_file"))"
    return 0
  fi

  (
    cd "$workdir"
    nohup "$LAUNCHER" -lc "$cmd" >"$out_log" 2>"$err_log" </dev/null &
    echo $! >"$pid_file"
  )
  echo "$name started ($(tr -d '[:space:]' <"$pid_file"))"
}

stop_logged() {
  local name="$1"
  local pid_file="$RUN/$name.pid"
  [[ -f "$pid_file" ]] || return 0
  local proc_id
  proc_id="$(tr -d '[:space:]' <"$pid_file")"
  if [[ -n "$proc_id" ]] && kill -0 "$proc_id" 2>/dev/null; then
    kill "$proc_id" 2>/dev/null || true
    sleep 1
    if kill -0 "$proc_id" 2>/dev/null; then
      kill -9 "$proc_id" 2>/dev/null || true
    fi
  fi
  rm -f "$pid_file"
  echo "$name stopped"
}

ensure_ollama_container() {
  if docker ps -aq -f "name=^ollama$" | grep -q .; then
    docker start ollama >/dev/null
    echo "ollama started"
  else
    (cd "$ROOT" && docker compose up -d ollama)
    echo "ollama created"
  fi
}

case "$ACTION" in
  api)
    start_logged api "$ROOT/server" "go run ./cmd"
    ;;
  web)
    if [[ ! -d "$ROOT/web/node_modules" ]]; then
      (cd "$ROOT/web" && npm install)
    fi
    start_logged web "$ROOT/web" "npm run dev"
    ;;
  airflow)
    if docker ps -aq -f "name=^agri-airflow$" | grep -q .; then
      docker start agri-airflow >/dev/null
      echo "airflow started"
    else
      (cd "$ROOT" && docker compose up -d airflow)
      echo "airflow created"
    fi
    ;;
  ollama)
    ensure_ollama_container
    ensure_ollama_models
    ;;
  models)
    if ! docker ps -q -f "name=^ollama$" | grep -q .; then
      ensure_ollama_container
      echo "ollama started for model pull"
    fi
    ensure_ollama_models
    ;;
  stop)
    stop_logged web
    stop_logged api
    ;;
  *)
    echo "unknown action: $ACTION" >&2
    echo "usage: $0 {api|web|airflow|ollama|models|stop}" >&2
    exit 2
    ;;
esac
