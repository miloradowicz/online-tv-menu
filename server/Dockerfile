# syntax=docker/dockerfile:1
# The server's image (SPEC §14.6): a static Go binary on distroless, running as a non-root user.
# Build context: server/, through an allow-list .dockerignore (SPEC §14.1). Base images are pinned
# by digest; Dependabot moves the pins.

FROM golang:1.27.5-trixie@sha256:0927a69e8e51ee2a7c8a9eebd81faf0dc9b363f3192a7e84f8c9b41635565f3c AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd ./cmd
COPY internal ./internal
# Static (no C library), without local paths or debug data. The version the server reports comes from
# the environment at run time (SPEC §14.6), not from the build.
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=build /out/server /server
# nonroot is uid 65532; the secrets folder on the host belongs to it (SPEC §3.6).
USER nonroot:nonroot
# Admin listener (internal network only) and TV listener (SPEC §3.5).
EXPOSE 8080 8443
ENTRYPOINT ["/server"]
# Docker's health check: the binary's own subcommand (SPEC §14.6), with the container's configuration.
# Its two checks wait up to 5 s each, so the timeout is above 10 s.
HEALTHCHECK --interval=10s --timeout=12s --start-period=30s --retries=3 CMD ["/server", "healthcheck"]
