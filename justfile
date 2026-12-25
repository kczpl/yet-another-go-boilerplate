set dotenv-load
set positional-arguments
set shell := ["bash", "-euo", "pipefail", "-c"]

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

import 'branch.just'
import? 'maintenance/checks.just'

# Format the code.
fmt:
  gofmt -l -w .

# Check the import rules in production code and tests without a database.
architecture:
  go test -count=1 -run '^TestArchitecture' ./internal/app

# List the HTTP routes and their guards from the ServeMux declarations.
routes:
  #!/usr/bin/env bash
  set -euo pipefail
  files=(internal/app/app.go)
  for file in internal/*/http*.go; do
    [[ "$file" == *_test.go ]] || files+=("$file")
  done
  awk -F '"' '
    BEGIN {
      format = "%-7s %-24s %-12s %-10s %s\n"
      printf format, "METHOD", "PATTERN", "PACKAGE", "IDENTITY", "RATE LIMIT"
    }
    /[.]Handle\("/ && $2 != "/" {
      split(FILENAME, path, "/")
      split($2, route, " ")
      printf format, route[1], route[2], path[2], ($0 ~ /RequireIdentity\(/ ? "required" : "-"), ($0 ~ /\.Limit\(/ ? "yes" : "-")
    }
  ' "${files[@]}"

# Check the imports, Go code, modules and format.
lint: architecture
  @for file in .tool-versions tools.mod; do grep -Fxq "$(grep '^go ' go.mod)" "$file" || { echo "Match the Go version in $file to go.mod." >&2; exit 1; }; done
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

# Compile all packages and tests without a database.
types:
  go test -race -run '^$' ./...

# Limit cognitive complexity to 10 in application code and test support.
complexity:
  {{tool}} gocognit -test=false -exact-recursion -over 10 .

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
