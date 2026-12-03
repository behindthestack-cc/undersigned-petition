FROM golang:1.26.1-bookworm

# Install system dependencies
RUN apt-get update && apt-get install -y \
  ca-certificates \
  git \
  curl \
  jq \
  && rm -rf /var/lib/apt/lists/*

# Install Node.js 22 (Guardrail JS tests, CSS build, Smoke Suite)
RUN curl -fsSL https://deb.nodesource.com/setup_22.x | bash - \
  && apt-get install -y nodejs \
  && rm -rf /var/lib/apt/lists/*

# Playwright pin: PLAYWRIGHT_VERSION must match @playwright/test in package-lock.json.
# `sandcastle docker build-image` passes only UID/GID build args and its build
# context is this Runner dir, so the lockfile can't be read at build time. A
# mismatch fails loudly with Playwright's "Executable doesn't exist" error.
ARG PLAYWRIGHT_VERSION=1.65.2

# Chromium system deps (root)
RUN npx -y playwright@${PLAYWRIGHT_VERSION} install-deps chromium \
  && rm -rf /var/lib/apt/lists/*

# Install GitHub CLI
RUN curl -fsSL https://cli.github.com/packages/githubcli-archive-keyring.gpg \
  | dd of=/usr/share/keyrings/githubcli-archive-keyring.gpg \
  && echo "deb [arch=$(dpkg --print-architecture) signed-by=/usr/share/keyrings/githubcli-archive-keyring.gpg] https://cli.github.com/packages stable main" \
  | tee /etc/apt/sources.list.d/github-cli.list > /dev/null \
  && apt-get update && apt-get install -y gh \
  && rm -rf /var/lib/apt/lists/*

# Build-args for UID/GID alignment: sandcastle docker build-image
# defaults these to the host user's UID/GID so image-built files
# and bind-mounted files share an owner without runtime chown.
ARG AGENT_UID=1000
ARG AGENT_GID=1000

# Create a non-root agent user aligned to the host UID/GID.
RUN groupadd -o -g $AGENT_GID agent \
  && useradd -o -u $AGENT_UID -g $AGENT_GID -d /home/agent -m -s /bin/bash agent
USER ${AGENT_UID}:${AGENT_GID}

# Chromium build (agent user)
RUN npx -y playwright@${PLAYWRIGHT_VERSION} install chromium

# Install Claude Code CLI
RUN curl -fsSL https://claude.ai/install.sh | bash

# Add Claude to PATH
ENV PATH="/usr/local/go/bin:/home/agent/.local/bin:$PATH"

WORKDIR /home/agent

# In worktree sandbox mode, Sandcastle bind-mounts the git worktree at /home/agent/workspace
# and overrides the working directory to /home/agent/workspace at container start.
# Structure your Dockerfile so that /home/agent/workspace can serve as the project root.
ENTRYPOINT ["sleep", "infinity"]
