# Build context is the repository root:
#   docker build -f backend/Dockerfile -t pockewallet .

# ---- Stage 1: build the PWA -------------------------------------------------
FROM node:26-slim AS web

WORKDIR /app

# Inlined into the static bundle at build time (passed via compose build args).
ARG VITE_OAUTH_ISSUER
ARG VITE_CLIENT_ID
ARG VITE_REDIRECT
ENV VITE_OAUTH_ISSUER=${VITE_OAUTH_ISSUER} \
    VITE_CLIENT_ID=${VITE_CLIENT_ID} \
    VITE_REDIRECT=${VITE_REDIRECT}

COPY package.json package-lock.json ./
RUN npm ci --no-audit --no-fund

COPY index.html vite.config.ts tsconfig.json tsconfig.app.json tsconfig.node.json ./
COPY public ./public
COPY src ./src
RUN npm run build


# ---- Stage 2: build the Go backend ------------------------------------------
FROM golang:1.26 AS build

WORKDIR /src/backend

COPY backend/go.mod backend/go.sum ./
RUN go mod download

COPY backend/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/pockewallet .


# ---- Stage 3: runtime --------------------------------------------------------
FROM alpine:3.21

RUN apk add --no-cache ca-certificates su-exec \
    && adduser -D -H -u 10001 app

COPY --from=build /out/pockewallet /usr/local/bin/pockewallet
COPY --from=web /app/dist /app/dist
COPY backend/docker-entrypoint.sh /usr/local/bin/docker-entrypoint.sh

RUN chmod +x /usr/local/bin/docker-entrypoint.sh \
    && mkdir -p /data && chown app:app /data

ENV HTTP_ADDRESS=:8080 \
    STATIC_PATH=/app/dist \
    SQLITE_PATH=/data/pockewallet.db

VOLUME /data
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -qO- http://127.0.0.1:8080/health || exit 1

# Starts as root only to fix /data ownership (Docker creates missing bind-mount
# directories as root), then drops privileges to the app user via su-exec.
ENTRYPOINT ["/usr/local/bin/docker-entrypoint.sh"]
CMD ["/usr/local/bin/pockewallet"]
