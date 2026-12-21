FROM golang:1.27.5 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# The SQLite driver is pure Go, so the binary needs no C library.
# The logs and the metrics show VERSION. The context has no .git, so pass
# --build-arg VERSION="$(git rev-parse --short=12 HEAD)".
ARG VERSION
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /bin/app ./cmd/api
RUN mkdir -m 0700 /data

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /bin/app /app
# The nonroot user (65532) writes the database. An empty named volume at
# /data gets this owner and the mode 0700. A bind mount needs a host
# directory that 65532 can write.
COPY --from=build --chown=65532:65532 --chmod=0700 /data /data
# The app listens on localhost by default. A container must listen on all
# interfaces, or the published port cannot reach it. ENVIRONMENT stays
# unset, so the image runs as production. Mount a volume at /data, or the
# database goes away with the container.
ENV HOST=0.0.0.0
ENV DATABASE_PATH=/data/app.db
EXPOSE 8080
ENTRYPOINT ["/app"]
