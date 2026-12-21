FROM node:22-alpine AS frontend

WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ ./
RUN npm run build

FROM golang:1.23-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend /src/web/dist ./web/dist
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/openai-mcp .
RUN mkdir -p /data && chown 65532:65532 /data

FROM gcr.io/distroless/static-debian12:nonroot

WORKDIR /app
COPY --from=build --chown=65532:65532 /out/openai-mcp /app/openai-mcp
COPY --from=build --chown=65532:65532 /data /data

ENV MCP_ADDR=0.0.0.0:8080 \
    CONSOLE_ADDR=0.0.0.0:8081 \
    CONFIG_FILE=/data/config.json

VOLUME ["/data"]
EXPOSE 8080 8081
ENTRYPOINT ["/app/openai-mcp"]
