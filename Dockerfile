# Multi-arch image (linux/amd64, linux/arm64). The frontend and Go binary are
# built on the build machine's own architecture and cross-compiled, which is
# much faster than building under emulation.

# 1. Frontend
FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# 2. Go binary (pure Go: no cgo, so cross-compiling just works)
FROM --platform=$BUILDPLATFORM golang:1.27-bookworm AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/watchparty ./cmd/watchparty

# 3. Runtime with ffmpeg (libx264, plus VAAPI/NVENC encoders on amd64)
FROM debian:bookworm-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends ffmpeg ca-certificates tzdata \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --system --uid 10001 --home /data watchparty \
 && mkdir -p /data && chown watchparty /data
COPY --from=build /out/watchparty /usr/local/bin/watchparty
USER watchparty
ENV WP_ADDR=:8080 WP_MOVIES_DIR=/movies WP_DATA_DIR=/data
EXPOSE 8080
VOLUME ["/data"]
ENTRYPOINT ["/usr/local/bin/watchparty"]
