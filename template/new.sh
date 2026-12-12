#!/usr/bin/env bash
set -euo pipefail

commit=$(bash template/branch.sh "$1")
module=$2
dest=$3
if [[ $dest != /* ]]; then
  dest=$PWD/$dest
fi
if [[ ! $module =~ ^[a-zA-Z0-9][a-zA-Z0-9._~/-]*$ || $module == *..* || $module == *//* || $module == */ ]]; then
  echo "Use a Go module path such as example.org/shop." >&2
  exit 2
fi

if ! git cat-file -e "$commit:template/recipes.just"; then
  echo "Update the selected branch to a version with the template commands." >&2
  exit 1
fi

# Create the directory first. Never reuse an existing directory.
mkdir -- "$dest"
trap 'rm -rf -- "$dest"' EXIT
git archive "$commit" -- . ':!template' ':!.env' ':!.logs' ':!data' ':!backups' ':!bin' |
  tar -x -C "$dest"
(
  cd -- "$dest"
  export GOWORK=off
  old=$(go list -m)
  go mod edit -module="$module" go.mod
  go mod edit -module="$module" tools.mod
  # Replace the module prefix only in the Go sources.
  find cmd internal migrations -name '*.go' -type f -exec sed -i.bak "s|${old//./\\.}/|$module/|g" {} +
  find cmd internal migrations -name '*.go.bak' -delete
  sed -i.bak "/^import 'template\\/recipes.just'$/d" justfile
  sed -i.bak '/^<!-- template-only -->$/,/^<!-- end-template -->$/d' README.md AGENTS.md
  sed "1s|^# .*|# $module|" README.md > README.md.tmp
  mv README.md.tmp README.md
  rm -- justfile.bak README.md.bak AGENTS.md.bak
  go list -mod=readonly ./... >/dev/null
  git init -q -b main
)
trap - EXIT
printf 'Created %s from %s at %.12s in %s.\n' "$module" "$1" "$commit" "$dest"
