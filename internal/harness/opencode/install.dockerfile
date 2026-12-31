# opencode:v2.7.0
ARG OPENCODE_VERSION=2.7.0
ARG OPENCODE_SHA256=15ed34ebf68256a86b808ccbd99d32e9ab654186487c06d8199acb662edb498a
RUN curl -fsSL -o /tmp/opencode.tar.gz "https://github.com/anomalyco/opencode/releases/download/v${OPENCODE_VERSION}/opencode-linux-arm64.tar.gz" \
    && echo "${OPENCODE_SHA256}  /tmp/opencode.tar.gz" | sha256sum -c - \
    && tar -xzf /tmp/opencode.tar.gz -C /usr/local/bin --no-same-owner opencode \
    && chmod 0755 /usr/local/bin/opencode \
    && rm /tmp/opencode.tar.gz
# ng reads the conversation OpenCode saves in its SQLite database with sqlite3, read-only.
RUN apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends sqlite3 \
    && rm -rf /var/lib/apt/lists/*
