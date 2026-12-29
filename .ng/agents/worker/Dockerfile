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
# gh:v2.108.0
ARG GH_VERSION=2.108.0
ARG GH_SHA256_AMD64=09e70fd99387e52be0194131aafbac111d3404970ccc0a936f77654bba5f691e
ARG GH_SHA256_ARM64=46bb1b078dc84ce817b6a14dc1eeb3e1d7c7e6c16f61a84b73ed8a2f4466df02
RUN arch=$(dpkg --print-architecture) \
    && case "$arch" in amd64) sum=$GH_SHA256_AMD64 ;; arm64) sum=$GH_SHA256_ARM64 ;; *) echo "gh has no pinned sum for $arch" >&2; exit 1 ;; esac \
    && curl -fsSL -o /tmp/gh.tar.gz "https://github.com/cli/cli/releases/download/v${GH_VERSION}/gh_${GH_VERSION}_linux_${arch}.tar.gz" \
    && echo "${sum}  /tmp/gh.tar.gz" | sha256sum -c - \
    && tar -xzf /tmp/gh.tar.gz -C /usr/local/bin --no-same-owner --strip-components=2 "gh_${GH_VERSION}_linux_${arch}/bin/gh" \
    && chmod 0755 /usr/local/bin/gh \
    && rm /tmp/gh.tar.gz
# Boot sets the agent's PATH, which does not hold Go's own folder.
RUN ln -s /usr/local/go/bin/go /usr/local/go/bin/gofmt /usr/local/bin/

# An agent has no Docker, so scripts/check.sh leaves the tests that need it to CI.
ENV CHECK_WITHOUT_DOCKER=1
