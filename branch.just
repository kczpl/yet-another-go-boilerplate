# Compile the shared packages.
build:
  CGO_ENABLED=0 go build ./...

# Run the core tests without a database.
test *flags:
  go test -race -count=1 -shuffle=on ./... "$@"

# Check the shared packages.
ci: lint types complexity build test vulncheck
