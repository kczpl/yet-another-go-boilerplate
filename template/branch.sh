#!/usr/bin/env bash
set -euo pipefail

# Prefer the local branch. A fresh clone can have only the remote ref.
case $1 in
  main|pg) branch=main ;;
  sqlite) branch=sqlite ;;
  *) echo "Use main (PostgreSQL) or sqlite." >&2; exit 2 ;;
esac
local_ref=refs/heads/$branch
remote_ref=refs/remotes/origin/$branch
if ! git show-ref --verify --quiet "$local_ref"; then
  git rev-parse --verify "$remote_ref^{commit}"
elif git show-ref --verify --quiet "$remote_ref" && ! git merge-base --is-ancestor "$remote_ref" "$local_ref"; then
  echo "Update $branch first. It lacks commits from origin/$branch." >&2
  exit 1
else
  git rev-parse --verify "$local_ref^{commit}"
fi
