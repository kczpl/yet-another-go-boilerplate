#!/usr/bin/env bash
set -euo pipefail

# Use the same committed branches as the project generator.
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
for branch in main sqlite; do
  just core-check "$branch"
  dir=$tmp/$branch
  just new "$branch" "example.org/$branch" "$dir"
  (
    cd "$dir"
    test ! -e template
    test ! -e bin
    test -f .env.example
    test ! -e .env
    test ! -e .logs
    test ! -e data
    test ! -e backups
    test -z "$(git remote)"
    if [[ $branch == main ]]; then
      grep -q '^require github.com/jackc/pgx/v5 ' go.mod
    else
      grep -q '^require modernc.org/sqlite ' go.mod
    fi
    test "$(go list -m)" = "example.org/$branch"
    test "$(go list -modfile=tools.mod -m)" = "example.org/$branch"
    go mod tidy -diff
    just architecture
    go test -run '^$' ./...
  )
done
if just new main example.org/duplicate "$tmp/main" 2>/dev/null; then
  echo "The generator accepted an existing directory." >&2
  exit 1
fi
test -f "$tmp/main/go.mod"
