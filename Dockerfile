FROM golang:1.27.5 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# The logs and the metrics show VERSION. The context has no .git, so pass
# --build-arg VERSION="$(git rev-parse --short=12 HEAD)".
ARG VERSION
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /bin/app ./cmd/api

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /bin/app /app
# The app listens on localhost by default. A container must listen on all
# interfaces, or the published port cannot reach it. ENVIRONMENT stays
# unset, so the image runs as production.
ENV HOST=0.0.0.0
EXPOSE 8080
ENTRYPOINT ["/app"]
