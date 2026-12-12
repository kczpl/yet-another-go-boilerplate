# Compare this checkout with the shared files of a branch.
core-check ref="main":
  @bash maintenance/check.sh working "$1"

# Check the history and the shared files of all three branches.
templates:
  @bash maintenance/check.sh templates
