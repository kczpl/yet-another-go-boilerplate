set dotenv-load
set positional-arguments

# tools.mod pins the versions of the check tools: staticcheck, errcheck,
# exhaustive, sloglint, deadcode, gocognit, and govulncheck. go.mod stays
# free of the tools. Update a tool with
# go get -tool -modfile=tools.mod <package>@<version>.
tool := "go tool -modfile=tools.mod"

# Never log a value under one of these keys. A key, a password, a token,
# a prompt, a state, or an answer can hold a secret or private text.
forbidden_log_keys := "password,password_hash,token,session_id,cookie,authorization,key,api_key,secret,prompt,state,answer,payload,email"

default:
  @just --list

# Start the app in Docker. The SQLite file lives in the app_data volume.
# Compose defaults to production, so this local recipe uses development
# when .env and the shell do not set ENVIRONMENT.
compose:
  ENVIRONMENT="${ENVIRONMENT:-development}" docker compose up --build api

# Run the app on the host: the HTTP server and the background worker in
# one process. The SQLite file is data/app.db. The host recipes use
# ENVIRONMENT=development when .env and the shell do not set it, because
# the app defaults to production.
app:
  ENVIRONMENT="${ENVIRONMENT:-development}" go run ./cmd/api

# Build the production binary.
build:
  CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/api ./cmd/api

# Format the code.
fmt:
  gofmt -l -w .

# Run the analyzers, check the module files, and check the format.
# - go fix -diff fails when a Go modernizer can update the code: run
#   go fix ./... to apply the changes.
# - staticcheck runs all checks, the style checks (ST) included.
# - errcheck finds an error that the code does not use. Handle the error.
#   errcheck-exclude.txt lists the calls that may drop their error.
# - exhaustive finds a switch on an enum type without a case for each
#   value. A default case does not count.
# - sloglint checks the slog calls: no global logger, snake_case keys, no
#   mix of key-value pairs and slog.Attr, and no forbidden key.
# - deadcode finds a function that main and the tests do not reach.
#   Remove the function.
# - go mod tidy -diff fails when go.mod or go.sum needs a change: run
#   go mod tidy. go mod verify checks the module cache against go.sum.
lint:
  go vet ./...
  go fix -diff ./...
  {{tool}} staticcheck -checks all ./...
  {{tool}} errcheck -exclude=errcheck-exclude.txt ./...
  {{tool}} exhaustive ./...
  {{tool}} sloglint -no-global=all -key-naming-case=snake -forbidden-keys={{forbidden_log_keys}} ./...
  @dead="$({{tool}} deadcode -test ./...)" || exit 1; if [ -n "$dead" ]; then echo "deadcode found unreachable functions:"; echo "$dead"; exit 1; fi
  go mod tidy -diff
  go mod verify
  @unformatted="$(gofmt -l .)"; if [ -n "$unformatted" ]; then echo "gofmt needed:"; echo "$unformatted"; exit 1; fi

# Compile all packages and tests without running them.
types:
  go test -race -run '^$' ./...

# Limit cognitive complexity to 10 in application code and test support.
complexity:
  {{tool}} gocognit -test=false -over 10 cmd internal migrations

# Run the tests. Each test gets its own SQLite file, so the tests need no
# server and no Docker. Always run them without the result cache. The
# tests run in a random order, so a test cannot depend on another test.
# A failed run prints its seed: just test -shuffle=<seed> runs that order again.
test *flags:
  go test -race -count=1 -shuffle=on ./... "$@"

# Run all the checks. The repository has no CI/CD pipeline, so run this
# recipe before each commit.
ci: lint types complexity test vulncheck

# Apply the migrations. App startup also applies them.
migrate:
  ENVIRONMENT="${ENVIRONMENT:-development}" go run ./cmd/api migrate

# Create an account and print its generated password.
adduser email name:
  ENVIRONMENT="${ENVIRONMENT:-development}" go run ./cmd/api adduser "$1" "$2"

# Write a consistent copy of the database to a new file. The app can run
# at the same time.
backup file:
  ENVIRONMENT="${ENVIRONMENT:-development}" go run ./cmd/api backup "$1"

# Create a migration file. Use a name such as create_toys_table.
makemigration name:
  #!/usr/bin/env bash
  set -euo pipefail
  if [[ ! "$1" =~ ^[a-z][a-z0-9_]*$ ]]; then
    echo "Use lowercase letters, digits, and underscores for the migration name." >&2
    exit 1
  fi
  file="migrations/$(date -u +%Y%m%d%H%M%S)_$1.sql"
  set -o noclobber
  printf -- '-- Write SQL that moves the schema forward.\n-- Never edit an applied file. Add a new file instead.\n\n' > "$file"
  echo "created $file"

# Change the accent color, for example: just theme "#2563eb". The command
# writes the color to style.css and to the favicon. The CSS picks black or
# white text on the accent. See .agents/rules/style.md.
theme accent:
  #!/usr/bin/env bash
  set -euo pipefail
  if [[ ! "$1" =~ ^#[0-9a-fA-F]{6}$ ]]; then
    echo "Use a color in the form #rrggbb." >&2
    exit 1
  fi
  accent="$(printf '%s' "$1" | tr '[:upper:]' '[:lower:]')"
  # A temporary file keeps the edit the same with GNU sed and BSD sed.
  edit() {
    sed -E "$1" "$2" > "$2.tmp"
    mv "$2.tmp" "$2"
  }
  edit "s/(--accent: )#[0-9a-f]{6}/\1$accent/" internal/platform/web/static/style.css
  edit "s/(fill=\")#[0-9a-f]{6}/\1$accent/" internal/platform/web/static/icon.svg
  echo "The accent is $accent."

# Check for known vulnerabilities with a pinned scanner and the live advisory database.
vulncheck:
  {{tool}} govulncheck ./...
