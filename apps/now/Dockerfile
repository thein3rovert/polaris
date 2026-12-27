# Multi-stage Dockerfile for polaris/apps/now (pure-Go single binary + SQLite)
# Build from repository root: docker build -f apps/now/Dockerfile -t polaris-now .

FROM golang:1.24.6-alpine AS builder
WORKDIR /src

RUN go install github.com/a-h/templ/cmd/templ@v0.3.943

COPY go.mod go.sum ./
RUN go mod download

COPY pkg ./pkg
COPY apps/now ./apps/now

RUN templ generate \
    && CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /polaris-now ./apps/now

FROM alpine:3.21 AS runtime
RUN apk add --no-cache ca-certificates tzdata \
    && adduser -D -u 1000 polaris \
    && mkdir -p /data/uploads \
    && chown -R polaris:polaris /data

COPY --from=builder /polaris-now /usr/local/bin/polaris-now

USER polaris
VOLUME ["/data"]
ENV NOW_ADDR=:3535 \
    NOW_DB_PATH=/data/now.db \
    NOW_UPLOADS_DIR=/data/uploads
EXPOSE 3535

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -qO- http://127.0.0.1:3535/healthz || exit 1

ENTRYPOINT ["/usr/local/bin/polaris-now"]
