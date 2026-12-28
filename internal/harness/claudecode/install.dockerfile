# claude-code:v2.1.345
ARG CLAUDE_CODE_VERSION=2.1.345
ARG CLAUDE_CODE_SHA256=15c947b38f057fae24a172a02f236e5d08dab8377f2c7b152c41905f59975ac1
RUN curl -fsSL -o /usr/local/bin/claude "https://downloads.claude.ai/claude-code-releases/${CLAUDE_CODE_VERSION}/linux-arm64/claude" \
    && echo "${CLAUDE_CODE_SHA256}  /usr/local/bin/claude" | sha256sum -c - \
    && chmod 0755 /usr/local/bin/claude
