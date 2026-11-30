FROM golang:1.26.11-alpine3.23@sha256:23f198931d4bd83b4f5a613bd75656257ae8bf832dcbc2db80e1050b5219ca2a AS builder

WORKDIR /app

COPY go.mod go.sum ./

RUN go mod download

COPY . ./

# No cgo dependencies in this phase.
RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags='-w -s' \
    -o /bin/api ./cmd/api

FROM alpine:3.24

RUN apk --no-cache add ca-certificates curl

COPY --from=builder /bin/api /bin/api

USER 65534:65534

EXPOSE 3001

ENV PORT=3001

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD curl -f http://localhost:${PORT:-3001}/health || exit 1

CMD ["/bin/api"]
