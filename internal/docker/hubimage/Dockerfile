# The hub is ng itself, compiled from the source ng carries, so go run and go build carry it too.
# Each digest is the index's, so the same line serves either chip.
# go:v1.27.1
FROM golang:1.27.1-alpine@sha256:8a5910f31396cd4d89662f56c68b3ae31d374308270a1c3bd96672ee5ed43414 AS hub
WORKDIR /src
COPY . ./
# Modules are fetched while the image builds and checked against go.sum; the cache keeps them for the next ng's hub.
RUN --mount=type=cache,target=/go/pkg/mod CGO_ENABLED=0 GOTOOLCHAIN=local go build -trimpath -ldflags="-s -w" -o /out/ng ./cmd/ng
# A new volume takes this folder's owner and mode, so the hub can write its store and nothing else can read it.
RUN install -d -o 65532 -g 65532 -m 0700 /out/data

FROM scratch
COPY --from=hub /out/ng /ng
COPY --from=hub --chown=65532:65532 /out/data /data
USER 65532:65532
HEALTHCHECK --interval=10s --timeout=5s --start-period=10s --retries=3 CMD ["/ng", "hub", "ping"]
ENTRYPOINT ["/ng", "hub", "serve", "--listen", ":7878", "--store", "/data/hub.db"]
