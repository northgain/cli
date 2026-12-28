ARG BASE
FROM ${BASE}

# The checks run go test -race, which needs a C compiler.
RUN apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends gcc libc6-dev \
    && rm -rf /var/lib/apt/lists/*

# go:v1.27.1
COPY --from=golang:1.27.1-trixie@sha256:8f58fd67ea075142d947a60e0caa4317746a55118d312f027793d382c7741734 /usr/local/go /usr/local/go
# golangci-lint:v2.16.0
COPY --from=golangci/golangci-lint:v2.16.0@sha256:8e228091f8898f4c47250baee41ec2a45efe3a4e8d34872a3d041b05ce86ff93 /usr/bin/golangci-lint /usr/local/bin/golangci-lint
# Boot sets the agent's PATH, which does not hold Go's own folder.
RUN ln -s /usr/local/go/bin/go /usr/local/go/bin/gofmt /usr/local/bin/

# An agent has no Docker, so scripts/check.sh leaves the tests that need it to CI.
ENV CHECK_WITHOUT_DOCKER=1
