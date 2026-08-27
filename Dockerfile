FROM golang:1.25-alpine AS build
WORKDIR /src
RUN apk add --no-cache ca-certificates git
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/legal-translation-go ./cmd/server

FROM alpine:3.22
RUN apk add --no-cache ca-certificates wget && addgroup -S app && adduser -S -G app app
WORKDIR /app
COPY --from=build /out/legal-translation-go /app/legal-translation-go
RUN mkdir -p /app/data && chown -R app:app /app
USER app
ENV LEGAL_ADDR=:8080 LEGAL_DATABASE_PATH=/app/data/legal_translation.db
EXPOSE 8080
HEALTHCHECK --interval=5s --timeout=2s --start-period=3s --retries=12 CMD wget -qO- http://127.0.0.1:8080/healthz >/dev/null || exit 1
ENTRYPOINT ["/app/legal-translation-go"]
