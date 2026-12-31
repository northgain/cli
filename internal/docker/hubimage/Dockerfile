# The hub is ng itself, compiled from the source ng carries, so go run and go build carry it too.
# Each digest is the index's, so the same line serves either chip.
# go:v1.27.5
FROM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS hub
WORKDIR /src
COPY . ./
# The version of the ng that made this image, which the hub reports to every agent; go build alone would say (devel).
ARG NG_VERSION
# Modules are fetched fresh and checked against go.sum. No cache mount: any Dockerfile built on this Docker could rewrite a cached module.
RUN CGO_ENABLED=0 GOTOOLCHAIN=local go build -trimpath -ldflags="-s -w -X main.stamped=${NG_VERSION}" -o /out/ng ./cmd/ng
# A new volume takes this folder's owner and mode, so the hub can write its store and nothing else can read it.
RUN install -d -o 65532 -g 65532 -m 0700 /out/data

FROM scratch
COPY --from=hub /out/ng /ng
COPY --from=hub --chown=65532:65532 /out/data /data
USER 65532:65532
HEALTHCHECK --interval=10s --timeout=5s --start-period=10s --retries=3 CMD ["/ng", "hub", "ping"]
ENTRYPOINT ["/ng", "hub", "serve", "--listen", ":7878", "--store", "/data/hub.db"]
