# Build stage
FROM golang:1.27.4-alpine AS builder

WORKDIR /app

# Install dependencies
RUN apk add --no-cache git

# Copy go mod files
COPY go.mod go.sum ./
RUN go mod download

# Copy source code
COPY . .

# Build binaries
RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o main ./cmd/api
RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o backfill ./cmd/backfill

# Final stage
FROM alpine:latest

# Install dependencies: make, curl (for migrate), ca-certificates, tzdata,
# and postgresql-client for migrations/seeds.
RUN apk --no-cache add \
    ca-certificates \
    tzdata \
    make \
    curl \
    postgresql-client

# Install golang-migrate: pinned version, HTTPS-only (TLS >= 1.2, no protocol
# downgrade on redirects), verified against the release's published SHA256.
RUN curl -fsSL --proto '=https' --tlsv1.2 -o /tmp/migrate.tar.gz \
      https://github.com/golang-migrate/migrate/releases/download/v4.20.1/migrate.linux-amd64.tar.gz && \
    echo "b1e13121d4178b7804a9fb29dca62d57b732390f7e5ae33f2cd65e9b192e1bd4  /tmp/migrate.tar.gz" | sha256sum -c - && \
    tar -C /tmp -xzf /tmp/migrate.tar.gz && \
    mv /tmp/migrate /usr/local/bin/

WORKDIR /root/

# Copy binaries from builder
COPY --from=builder /app/main .
COPY --from=builder /app/backfill .

# Copy migration files, seed files, and Makefile for automated migrations
COPY internal/database/migrations ./internal/database/migrations
COPY internal/database/seeds ./internal/database/seeds
COPY Makefile .

# Create storage directory
RUN mkdir -p /root/storage

# Expose port
EXPOSE 8080

# Run migrations and start the application
CMD ["sh", "-c", "make migrate-up && make seed && ./main"]
