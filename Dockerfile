# Stage 1: Build Vue 3 frontend
FROM node:22-alpine AS frontend-builder
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ ./
RUN npm run build

# Stage 2: Build pure-Go static backend (no CGO required)
FROM golang:1.23-alpine AS backend-builder
WORKDIR /src/backend
ENV CGO_ENABLED=0
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN go build -ldflags="-s -w" -o /out/mystdio-deck .

# Stage 3: Minimal runtime image
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app

COPY --from=backend-builder /out/mystdio-deck /app/mystdio-deck
COPY --from=frontend-builder /src/frontend/dist /app/dist

ENV PORT=8080 \
    DATA_DIR=/app/data \
    STATIC_DIR=/app/dist \
    GIN_MODE=release

EXPOSE 8080
VOLUME ["/app/data"]

ENTRYPOINT ["/app/mystdio-deck"]
