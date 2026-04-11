FROM golang:1.22-alpine AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o mcp-pipeline .

# ── Runtime image ──────────────────────────────────────────────────────────────
FROM alpine:3.19

WORKDIR /app

# Create uploads directory for PDF files
RUN mkdir -p /tmp/uploads

COPY --from=builder /app/mcp-pipeline .

EXPOSE 8081

CMD ["./mcp-pipeline"]
