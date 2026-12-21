# Start the app in Docker. The SQLite file lives in the app_data volume.
# Compose defaults to production, so this local recipe uses development
# when .env and the shell do not set ENVIRONMENT.
compose:
  VERSION="$(git rev-parse --short=12 HEAD 2>/dev/null || true)" ENVIRONMENT="${ENVIRONMENT:-development}" docker compose up --build api

# Run the app on the host: the HTTP server and the background worker in
# one process. The SQLite file is data/app.db. The host recipes use
# ENVIRONMENT=development when .env and the shell do not set it, because
# the app defaults to production. The app also writes JSON log lines to
# .logs/api.jsonl and serves /metrics on localhost:6060.
app:
  ENVIRONMENT="${ENVIRONMENT:-development}" LOG_FILE="${LOG_FILE:-.logs/api.jsonl}" DEBUG_ADDR="${DEBUG_ADDR:-localhost:6060}" go run ./cmd/api

# Print the log records of the running app as JSON lines: the file of
# `just app`, or else the logs of `just compose`.
logs:
  #!/usr/bin/env bash
  set -euo pipefail
  if compgen -G ".logs/*.jsonl" > /dev/null; then
    cat .logs/*.jsonl
  else
    docker compose logs --no-color --no-log-prefix api
  fi

# Write a consistent copy of the database to a new file. The app can run
# at the same time.
backup file:
  ENVIRONMENT="${ENVIRONMENT:-development}" go run ./cmd/api backup "$1"

# Each test opens its own database file.
_test-db:
