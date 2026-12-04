# syntax=docker/dockerfile:1.7
# Happy People API. Multi-stage, static binary, non-root, no secrets baked in.
FROM golang:1.26.11-alpine3.23 AS build
ENV CGO_ENABLED=0 GOFLAGS=-trimpath
WORKDIR /src
COPY go.mod go.sum ./
COPY third_party ./third_party
RUN go mod download && go mod verify
COPY . .
RUN go build -ldflags "-s -w" -o /out/crayhr .

FROM alpine:3.23
RUN apk add --no-cache ca-certificates tzdata \
 && addgroup -S -g 10001 cray && adduser -S -u 10001 -G cray -H -h /app cray \
 && mkdir -p /data/storage/app /data/storage/learning && chown -R 10001:10001 /data
WORKDIR /app
COPY --from=build /out/crayhr /app/crayhr
# Configuration comes from environment variables only (see .env.example); no .env file is shipped.
USER 10001:10001
# Uploads, payroll files and learning files live under /data. Mount the Railway volume at /data.
ENV APP_ENV=production APP_HOST=0.0.0.0 STORAGE_DIR=/data/storage PAYROLL_STORAGE_DIR=/data/storage/app LEARNING_STORAGE_DIR=/data/storage/learning
EXPOSE 3000
HEALTHCHECK --interval=30s --timeout=3s --start-period=20s --retries=3 \
  CMD wget -qO- "http://127.0.0.1:${PORT:-3000}/healthz" >/dev/null || exit 1
# Runs pending migrations (advisory locked, safe with several replicas), then serves on $PORT.
CMD ["/bin/sh", "-c", "/app/crayhr migrate && exec /app/crayhr serve"]
