# Start the API, the worker, and PostgreSQL.
compose:
  VERSION="$(git rev-parse --short=12 HEAD 2>/dev/null || true)" docker compose up --build api worker postgres

# Run the API on the host. Start PostgreSQL first. The host recipes use
# ENVIRONMENT=development when .env and the shell do not set it, because
# the app defaults to production. The API also writes JSON log lines to
# .logs/api.jsonl and serves /metrics on localhost:6060.
app:
  ENVIRONMENT="${ENVIRONMENT:-development}" LOG_FILE="${LOG_FILE:-.logs/api.jsonl}" DEBUG_ADDR="${DEBUG_ADDR:-localhost:6060}" go run ./cmd/api

# Run the background worker on the host. Start PostgreSQL first. The
# worker writes .logs/worker.jsonl and serves /metrics on localhost:6061.
worker:
  ENVIRONMENT="${ENVIRONMENT:-development}" LOG_FILE=.logs/worker.jsonl DEBUG_ADDR="${WORKER_DEBUG_ADDR:-localhost:6061}" go run ./cmd/api worker

# Print the log records of the running app as JSON lines: the files of
# `just app` and `just worker`, or else the logs of `just compose`.
logs:
  #!/usr/bin/env bash
  set -euo pipefail
  if compgen -G ".logs/*.jsonl" > /dev/null; then
    cat .logs/*.jsonl
  else
    docker compose logs --no-color --no-log-prefix api worker
  fi

# Wait for the database before the tests start.
_test-db:
  docker compose up -d --wait postgres-test
