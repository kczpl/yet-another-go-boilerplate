#!/usr/bin/env bash
set -euo pipefail

# New features belong to both templates. Keep the adapters on their branch.
core=(
  internal cmd/api/debug.go cmd/api/debug_test.go
  justfile .tool-versions tools.mod tools.sum template .agents/skills .agents/rules/style.md
  ':(exclude)internal/platform/database'
  ':(exclude)internal/platform/queue'
  ':(exclude)internal/platform/config'
  ':(exclude)internal/testdb'
  ':(exclude,glob)internal/*/postgres*.go'
  ':(exclude,glob)internal/*/sqlite*.go'
  ':(exclude,glob)internal/*/jobs.go'
  ':(exclude)internal/app/schema_test.go'
  ':(exclude)internal/app/worker_test.go'
)

case $2 in
  main|sqlite) ref=$(bash template/branch.sh "$2") ;;
  *) ref=$(git rev-parse --verify --end-of-options "$2^{commit}") ;;
esac
case $1 in
  check)
    extra=$(git ls-files --others --exclude-standard -- "${core[@]}")
    if [[ -n $extra ]]; then
      printf 'Untracked shared files:\n%s\n' "$extra" >&2
    fi
    git diff --exit-code --name-status --no-renames "$ref" -- "${core[@]}"
    [[ -z $extra ]] || exit 1
    echo "Shared files match $2."
    ;;
  pick)
    status=$(git status --porcelain)
    if [[ -n $status ]]; then
      echo "Commit or set aside local changes first." >&2
      exit 1
    fi
    read -r commit parent more <<< "$(git rev-list -1 --parents "$ref")"
    if [[ -z $parent || -n $more ]]; then
      echo "Select a commit with exactly one parent." >&2
      exit 1
    fi
    # Disable rename detection so a move cannot cross the boundary.
    git diff --binary --no-renames --no-ext-diff --no-textconv --src-prefix=a/ --dst-prefix=b/ "$parent" "$commit" -- "${core[@]}" |
      git apply --index
    git diff --cached --stat
    ;;
  *) exit 2 ;;
esac
