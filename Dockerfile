# Build stage
FROM golang:1.25.5-alpine3.23 AS builder

WORKDIR /app

# Copy go mod files
COPY go.mod go.sum ./
RUN go mod download

# Copy source code
COPY . .

# Build application
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o whatsapp-mcp

# Runtime stage
FROM alpine:3.23

RUN apk --no-cache add ca-certificates curl tzdata

WORKDIR /app

# Copy binary from builder
COPY --from=builder /app/whatsapp-mcp .

# Expose MCP server port
EXPOSE 8080

# Run application
CMD ["./whatsapp-mcp"]
