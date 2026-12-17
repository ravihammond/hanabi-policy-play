# All stages build from the checked-in Hanabi Live source.
FROM postgres:16-bookworm AS database
COPY install/database_schema.sql /docker-entrypoint-initdb.d/01-hanabi.sql

FROM node:22-bookworm AS client
WORKDIR /opt/hanabi-live
COPY package.json package-lock.json .npmrc ./
RUN --mount=type=cache,target=/root/.npm npm ci --ignore-scripts --no-audit --no-fund
COPY tsconfig*.json VERSION ./
COPY packages/client packages/client
COPY packages/data packages/data
COPY packages/game packages/game
COPY public public
# The localhost UI and the Go server must agree on the numeric client version.
RUN mkdir -p public/js/bundles \
 && cp VERSION public/js/bundles/version.txt \
 && printf 'module.exports = { VERSION: "%s" };\n' "$(cat VERSION)" > packages/data/src/version.js \
 && npm run build-client

FROM golang:1.24-bookworm AS backend
WORKDIR /opt/hanabi-live/server/src
COPY server/src/ ./
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -o /hanabi-live .

FROM debian:bookworm-slim AS server
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates wget \
 && rm -rf /var/lib/apt/lists/*
WORKDIR /opt/hanabi-live
COPY packages/game/src/json packages/game/src/json
COPY packages/server/src/json packages/server/src/json
COPY server/src/views server/src/views
COPY LICENSE ./
COPY --from=client /opt/hanabi-live/public public
COPY --from=backend /hanabi-live ./hanabi-live
RUN mkdir -p logs
ENTRYPOINT ["./hanabi-live"]
