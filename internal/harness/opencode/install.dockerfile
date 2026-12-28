# opencode:v2.6.3
ARG OPENCODE_VERSION=2.6.3
ARG OPENCODE_SHA256=f540910c70ee7c5e2cc866c2bf7c2877a1f53bdf40e2b110ec0fdc8c643915b0
RUN curl -fsSL -o /tmp/opencode.tar.gz "https://github.com/anomalyco/opencode/releases/download/v${OPENCODE_VERSION}/opencode-linux-arm64.tar.gz" \
    && echo "${OPENCODE_SHA256}  /tmp/opencode.tar.gz" | sha256sum -c - \
    && tar -xzf /tmp/opencode.tar.gz -C /usr/local/bin --no-same-owner opencode \
    && chmod 0755 /usr/local/bin/opencode \
    && rm /tmp/opencode.tar.gz
