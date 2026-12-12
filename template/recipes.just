# Create an independent project from main (PostgreSQL) or sqlite.
new variant module directory:
  @bash template/new.sh "$1" "$2" "$3"

# Compare the shared files in this checkout with another Git revision.
core-check ref:
  @bash template/core.sh check "$1"

# Stage only the shared changes of one commit for review.
core-pick commit:
  @bash template/core.sh pick "$1"

# Check the shared files and build both starter projects.
templates:
  @bash template/test.sh
