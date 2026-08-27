FROM golang:1.25-alpine
WORKDIR /workspace
RUN apk add --no-cache ca-certificates git wget
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN GOTOOLCHAIN=local go build ./cmd/server
ENV LEGAL_ADDR=:8080 LEGAL_DATABASE_PATH=/workspace/data/legal_translation.db GOTOOLCHAIN=local
EXPOSE 8080
HEALTHCHECK --interval=5s --timeout=2s --start-period=3s --retries=12 CMD wget -qO- http://127.0.0.1:8080/healthz >/dev/null || exit 1
ENTRYPOINT ["go", "run", "./cmd/server"]
