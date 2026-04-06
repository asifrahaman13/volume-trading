# Service Watchlist: Pattern Detection Service
# ==========================================

# ---- Production Build ----
FROM golang:1.26-alpine AS builder

RUN apk add --no-cache git make gcc musl-dev

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/service_watchlist ./cmd/service_watchlist

# ---- Production Image ----
FROM alpine:3.19 AS production

RUN apk add --no-cache ca-certificates tzdata

WORKDIR /app

COPY --from=builder /bin/service_watchlist /app/service_watchlist
COPY configs/ /app/configs/

ENV TZ=UTC

ENTRYPOINT ["/app/service_watchlist"]
CMD ["--config", "/app/configs/service_watchlist.yaml"]

# ---- Development Image ----
FROM golang:1.26-alpine AS development

RUN apk add --no-cache git make gcc musl-dev

# Install air for hot reload
RUN go install github.com/air-verse/air@latest

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

# Source code will be mounted as volume
# Air config path (relative to mounted volume)
CMD ["air", "-c", "docker/.air.service_watchlist.toml"]
