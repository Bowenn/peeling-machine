# syntax=docker/dockerfile:1
#
# Peeling Machine in a container, for CI service containers and the like
# (docs/ci.md). Three stages: the GUI (pnpm), the binary (CGO_ENABLED=0,
# the SQLite store is pure Go), then a minimal runtime that runs as a
# non-root user.
#
#   docker build -t peeling-machine .
#   docker run --rm -p 127.0.0.1:8080:8080 -p 127.0.0.1:9090:9090 peeling-machine

ARG NODE_VERSION=24
ARG GO_VERSION=1.27

FROM node:${NODE_VERSION}-alpine AS gui
ARG PNPM_VERSION=12.21.0
RUN npm install -g pnpm@${PNPM_VERSION}
WORKDIR /src/web
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm run build

FROM golang:${GO_VERSION}-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# The real GUI replaces the placeholder page the repository keeps.
COPY --from=gui /src/web/dist ./web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/peeling-machine ./cmd/peeling-machine \
    && mkdir -p /out/data

# distroless/static has the CA roots upstream TLS needs, and a nonroot
# user (65532). No shell: health checks go through the API (docs/ci.md).
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/peeling-machine /usr/local/bin/peeling-machine
# /data holds the CA, the API token and the HAR written on shutdown.
COPY --from=build --chown=65532:65532 /out/data /data
USER 65532:65532
EXPOSE 8080 9090
ENTRYPOINT ["/usr/local/bin/peeling-machine"]
# Inside the container the ports bind every interface, or nothing outside
# it could connect: publish them on 127.0.0.1 (or keep them on the CI
# network) and keep the token in /data private. SIGTERM (docker stop)
# writes /data/capture.har.
CMD ["run", "--proxy-addr", "0.0.0.0:8080", "--api-addr", "0.0.0.0:9090", "--ca-dir", "/data", "--har", "/data/capture.har", "--summary"]
