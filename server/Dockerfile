# Docs Server Dockerfile
# Ultra-lightweight documentation server

FROM golang:1.26-alpine AS builder

WORKDIR /app

# Copy go mod files
COPY go.mod go.sum ./
RUN go mod download

# Copy source
COPY server/ ./server/
COPY docs/ ./docs/
COPY README.md CONTRIBUTING.md CHANGELOG.md SECURITY.md ./

# Build
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /docs-server ./server/

# Final stage - minimal image
FROM alpine:3.19

WORKDIR /app

# Copy binary and docs
COPY --from=builder /docs-server /app/docs-server
COPY --from=builder /app/docs /app/docs
COPY --from=builder /app/README.md /app/CONTRIBUTING.md /app/CHANGELOG.md /app/SECURITY.md /app/

EXPOSE 3000

ENTRYPOINT ["/app/docs-server"]
CMD ["-port", "3000", "-docs", "/app/docs", "-root", "/app"]
