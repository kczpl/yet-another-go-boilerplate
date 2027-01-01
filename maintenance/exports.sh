#!/usr/bin/env bash
# Test both applications after a clean export and a module rename.
set -euo pipefail

scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
unset COMPOSE_FILE COMPOSE_PROFILES COMPOSE_PROJECT_NAME POSTGRES_TEST_PORT TEST_DATABASE_URL
for branch in postgres sqlite; do
  ref=$1
  shift
  dest="$scratch/$branch"
  git init -q -b main "$dest"
  git archive "$ref" | tar -xf - -C "$dest"
  (
    cd "$dest"
    for path in maintenance .env .gitattributes .github/workflows/templates.yml; do
      if [[ -e $path ]]; then echo "Unexpected export: $path" >&2; exit 1; fi
    done
    test -f .github/workflows/ci.yml
    grep -q 'package-ecosystem: gomod' .github/dependabot.yml
    if grep -q 'target-branch:' .github/dependabot.yml; then exit 1; fi
    old=$(go list -m)
    # Replace the literal module name in source, module files and documentation.
    find . -type f \( -name '*.go' -o -name '*.md' -o -name '*.mod' \) -print0 |
      OLD="$old" xargs -0 perl -pi -e 's/\Q$ENV{OLD}\E/example.org\/catalog/g'
    [[ $(go list -m) == example.org/catalog ]]
    [[ $(go list -modfile=tools.mod -m) == example.org/catalog ]]
    just setup
    if [[ $branch == postgres ]]; then
      export COMPOSE_PROJECT_NAME="export-postgres-$$"
      trap 'docker compose --profile test down --volumes' EXIT
    fi
    just lint types complexity build test
    echo "$branch export passed."
  )
done
