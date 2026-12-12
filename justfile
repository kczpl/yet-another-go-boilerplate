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
# - go mod tidy -diff fails when go.mod or go.sum needs a change.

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
