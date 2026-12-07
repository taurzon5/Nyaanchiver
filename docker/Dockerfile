# Stage 1: Build frontend (must be first!)
FROM oven/bun:alpine AS frontend-builder

WORKDIR /build

# Copy frontend files
COPY src/internal/frontend/package.json src/internal/frontend/bun.lock* ./
RUN bun install --frozen-lockfile

COPY src/internal/frontend/ ./
RUN bun run build

# Stage 2: Build Go daemon (frontend is embedded)
FROM golang:1.27-alpine AS go-builder

WORKDIR /build

# Copy go mod files for dependency caching
COPY go.mod go.sum ./
RUN go mod download

# Copy source code
COPY . .

# Copy frontend dist from frontend-builder (needed for embed)
COPY --from=frontend-builder /build/dist ./src/internal/frontend/dist

# Build daemon binary (frontend is embedded via //go:embed)
RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o /app/daemon ./src/cmd/daemon

# Stage 3a: Runtime with the in-app browser (the in-app browser spec, step 2; decisions/189): Debian, because
# KasmVNC has no build for Alpine 3.24. Chosen in compose with NYAANCHIVER_IMAGE_TARGET=runtime-browser; the
# default build stays the small Alpine image below, which must remain the LAST stage (CI and a plain
# `docker build` build the last one). firefox-esr: only ESR loads the app's unsigned gathering
# add-on; matchbox keeps Firefox the size of the page; fonts-noto-cjk for Japanese release names.
# KasmVNC is pinned, checked against the sha256 its GitHub release publishes per architecture.
FROM debian:trixie-slim AS runtime-browser

ARG TARGETARCH
ARG KASMVNC_VERSION=1.5.2
ARG KASMVNC_SHA256_AMD64=6ed957163275088a5ce52b525f82f145014e3289699d576ce26745a4249407f8
ARG KASMVNC_SHA256_ARM64=904615b506c517242f3da3ff2eacd349013fc8cdb2dc205e5e4dad4ec6f62fa9

RUN set -eu; \
    arch="${TARGETARCH:-$(dpkg --print-architecture)}"; \
    case "$arch" in \
        amd64) sum="$KASMVNC_SHA256_AMD64" ;; \
        arm64) sum="$KASMVNC_SHA256_ARM64" ;; \
        *) echo "no KasmVNC build for $arch" >&2; exit 1 ;; \
    esac; \
    apt-get update; \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
        ca-certificates tzdata bash wget \
        firefox-esr matchbox-window-manager bubblewrap fonts-noto-cjk; \
    deb="/tmp/kasmvncserver_debian_trixie_${KASMVNC_VERSION}_${arch}.deb"; \
    wget -q -O "$deb" "https://github.com/kasmtech/KasmVNC/releases/download/v${KASMVNC_VERSION}/kasmvncserver_debian_trixie_${KASMVNC_VERSION}_${arch}.deb"; \
    echo "$sum  $deb" | sha256sum -c -; \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends "$deb"; \
    rm -rf "$deb" /var/lib/apt/lists/*

WORKDIR /app
COPY --from=go-builder /app/daemon .
COPY docker/entrypoint.sh /docker-entrypoint.sh
RUN chmod +x /docker-entrypoint.sh && mkdir -p /app/data
EXPOSE 8091
ENV ENVIRONMENT=prod
ENV PORT=:8091
ENV HOME=/app/data
# PORT is ":8091", "8091" or "host:8091": the check takes the port after the last colon.
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
    CMD port="${PORT##*:}"; wget -qO- "http://localhost:${port:-8091}/api/v1/status" >/dev/null || exit 1
ENTRYPOINT ["/docker-entrypoint.sh"]
CMD ["./daemon"]

# Stage 3: Runtime
FROM alpine:3.24 AS runtime

# Update package index and install dependencies with retry logic
# Retry up to 3 times to handle transient DNS/network issues
RUN for i in 1 2 3; do \
        apk update --no-cache && \
        apk add --no-cache --update-cache ca-certificates tzdata bash wget && \
        break || sleep 5; \
    done

WORKDIR /app

# Copy daemon binary (frontend is already embedded)
COPY --from=go-builder /app/daemon .

# Copy entrypoint script
COPY docker/entrypoint.sh /docker-entrypoint.sh
RUN chmod +x /docker-entrypoint.sh

# Create data directory for configs, episodes, logs
RUN mkdir -p /app/data

# Expose port
EXPOSE 8091

# Set environment variables
ENV ENVIRONMENT=prod
ENV PORT=:8091
# The data dir is $HOME/.nyaanchiver (internal/datadir). HOME points into /app/data so the
# state lands in the volume and the daemon reads the config.json entrypoint.sh writes there.
# Without it root used /root (lost with the container) and any other user got HOME=/ (not writable).
ENV HOME=/app/data

# PORT is ":8091", "8091" or "host:8091" (the daemon takes all three): the check takes the port
# after the last colon, so the URL is http://localhost:8091/... for each.
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
    CMD port="${PORT##*:}"; wget -qO- "http://localhost:${port:-8091}/api/v1/status" >/dev/null || exit 1

# Use entrypoint script
ENTRYPOINT ["/docker-entrypoint.sh"]

# Run daemon
CMD ["./daemon"]
