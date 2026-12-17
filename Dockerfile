# The local game API was added to a public fork of Hanabi Live.
# Fetch only the revision that supports injected deals and individual seats.
FROM node:22-bookworm AS source
WORKDIR /opt/hanabi-live
ARG REV=65fd05ac75ffc71e32b310e61b37da6bc19e26eb
RUN git init -q \
 && git fetch -q --depth 1 https://github.com/ravihammond/hanabi-live.git "$REV" \
 && git checkout -q --detach "$REV" \
 && test "$(git rev-parse HEAD)" = "$REV"

FROM postgres:16-bookworm AS database
COPY --from=source /opt/hanabi-live/install/database_schema.sql /docker-entrypoint-initdb.d/01-hanabi.sql

FROM source AS client
RUN --mount=type=cache,target=/root/.npm \
    npm ci --ignore-scripts --no-audit --no-fund \
 && cp .env.example .env \
 && packages/client/build_client.sh

FROM golang:1.24-bookworm AS backend
WORKDIR /opt/hanabi-live/server/src
COPY --from=source /opt/hanabi-live/server/src/ ./
# Omit legacy administrative handlers. Localhost cookies are shared across
# ports, so leave any other Hanabi Live server's session cookie alone.
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    sed -i -E '/httpRouter\.(POST|GET)\(/d' http_localhost.go \
 && sed -i 's/"hanabi\.sid"/"policyplay.sid"/' http.go \
 && CGO_ENABLED=0 go build -o /hanabi-live .

FROM debian:bookworm-slim AS server
RUN apt-get update \
 && apt-get install -y --no-install-recommends git ca-certificates wget \
 && rm -rf /var/lib/apt/lists/*
WORKDIR /opt/hanabi-live
COPY --from=source /opt/hanabi-live/.git .git
COPY --from=source /opt/hanabi-live/packages/data packages/data
COPY --from=source /opt/hanabi-live/packages/game packages/game
COPY --from=source /opt/hanabi-live/packages/server/src/json packages/server/src/json
COPY --from=source /opt/hanabi-live/server/src/views server/src/views
COPY --from=source /opt/hanabi-live/misc misc
COPY --from=client /opt/hanabi-live/public public
COPY --from=backend /hanabi-live ./hanabi-live
# The localhost template uses the unversioned bundle name.
RUN touch .env && mkdir -p logs ongoing_tables \
 && cd public/js/bundles && ln -s "main.$(cat version.txt).min.js" main.min.js
ENTRYPOINT ["./hanabi-live"]
