#!/usr/bin/env bash
set -euo pipefail

# A fresh clone can have only the remote branch.
revision() {
  local ref=$1
  if ! git show-ref --verify --quiet "refs/heads/$ref" && git show-ref --verify --quiet "refs/remotes/origin/$ref"; then
    ref="origin/$ref"
  fi
  git rev-parse --verify --end-of-options "$ref^{commit}"
}

main=$(revision main)
# A new file in the core is shared by default. Each branch supplies its
# own configuration, driver rules, commands, module and operations guide.
core=()
while IFS= read -r -d '' file; do
  case $file in
    .agents/rules/database.md) continue ;;
    internal/platform/config/config.go|internal/platform/config/config_test.go|internal/app/driver_test.go) continue ;;
  esac
  core+=("$file")
done < <(git ls-tree -rz --name-only "$main" -- internal AGENTS.md .agents/skills .agents/rules \
  justfile .tool-versions .github/workflows tools.mod tools.sum maintenance .gitattributes docs/third-party/inter)
(( ${#core[@]} > 0 ))

if [[ $1 == working ]]; then
  git diff --exit-code --name-status "$(revision "$2")" -- "${core[@]}"
  echo "Shared files match $2."
  exit
fi

postgres=$(revision postgres)
sqlite=$(revision sqlite)
for branch in postgres sqlite; do
  ref=${!branch}
  if ! git merge-base --is-ancestor "$main" "$ref"; then
    echo "Merge main into $branch first." >&2
    exit 1
  fi
  git cat-file -e "$ref:internal/note/$branch.go"
  git diff --exit-code --name-status "$main" "$ref" -- "${core[@]}"
  echo "$branch contains main and matches its shared files."
done

# Both applications also share the integration tests and the entry
# points for the repositories and the worker.
git diff --exit-code --name-status "$postgres" "$sqlite" -- internal branch.just \
  ':(exclude)internal/platform/database' ':(exclude)internal/platform/queue' \
  ':(exclude)internal/platform/config/config.go' ':(exclude)internal/platform/config/config_test.go' \
  ':(exclude)internal/testdb' ':(exclude,glob)internal/*/postgres*.go' \
  ':(exclude,glob)internal/*/sqlite*.go' \
  ':(exclude)internal/app/schema_test.go' ':(exclude)internal/app/worker_test.go'
echo "Shared integration tests and application code match."
bash maintenance/exports.sh "$postgres" "$sqlite"
