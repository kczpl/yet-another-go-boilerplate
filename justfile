set dotenv-load
set positional-arguments

# tools.mod pins the versions of staticcheck, gocognit, and govulncheck.
# go.mod stays free of the tools. Update a tool with
# go get -tool -modfile=tools.mod <package>@<version>.
tool := "go tool -modfile=tools.mod"

default:
  @just --list

# Start the API, the worker, and PostgreSQL.
compose:
  docker compose up --build api worker postgres

# Run the API on the host. Start PostgreSQL first. The host recipes use
# ENVIRONMENT=development when .env and the shell do not set it, because
# the app defaults to production.
app:
  ENVIRONMENT="${ENVIRONMENT:-development}" go run ./cmd/api

# Run the background worker on the host. Start PostgreSQL first.
worker:
  ENVIRONMENT="${ENVIRONMENT:-development}" go run ./cmd/api worker

# Build the production binary.
build:
  CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/api ./cmd/api

# Format the code.
fmt:
  gofmt -l -w .

# Run the analyzers and check the format. go fix -diff fails when a Go
# modernizer can update the code: run go fix ./... to apply the changes.
# staticcheck runs all checks, the style checks (ST) included.
lint:
  go vet ./...
  go fix -diff ./...
  {{tool}} staticcheck -checks all ./...
  @unformatted="$(gofmt -l .)"; if [ -n "$unformatted" ]; then echo "gofmt needed:"; echo "$unformatted"; exit 1; fi

# Compile all packages and tests without a database.
types:
  go test -race -run '^$' ./...

# Limit cognitive complexity to 10 in application code and test support.
complexity:
  {{tool}} gocognit -test=false -over 10 cmd internal migrations

# Run the tests against PostgreSQL. Always run them without the result cache.
test *flags:
  docker compose up -d --wait postgres-test
  go test -race -count=1 ./... "$@"

# Run all the checks. The repository has no CI/CD pipeline, so run this
# recipe before each commit.
ci: lint types complexity test vulncheck

# Apply the migrations. App startup also applies them.
migrate:
  ENVIRONMENT="${ENVIRONMENT:-development}" go run ./cmd/api migrate

# Create an account and print its generated password.
adduser email name:
  ENVIRONMENT="${ENVIRONMENT:-development}" go run ./cmd/api adduser "$1" "$2"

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
