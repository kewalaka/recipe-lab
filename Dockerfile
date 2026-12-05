# syntax=docker/dockerfile:1

FROM node:26-alpine AS frontend-builder
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ ./
RUN npm run build

FROM golang:1.27-alpine AS go-builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY frontend/embed.go ./frontend/embed.go
COPY --from=frontend-builder /src/frontend/dist ./frontend/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/recipelab ./cmd/recipelab

FROM litestream/litestream:0.5.18-scratch AS litestream

FROM alpine:3.24
RUN apk upgrade --no-cache \
  && apk add --no-cache ca-certificates tzdata \
  && addgroup -S recipelab \
  && adduser -S -G recipelab recipelab \
  && mkdir -p /data \
  && chown recipelab:recipelab /data

COPY --from=go-builder /out/recipelab /usr/local/bin/recipelab
COPY --from=litestream /usr/local/bin/litestream /usr/local/bin/litestream
COPY litestream.yml /etc/litestream.yml
COPY scripts/entrypoint.sh /usr/local/bin/entrypoint.sh
RUN chmod 755 /usr/local/bin/entrypoint.sh

ENV PORT=8080 \
    DB_PATH=/data/recipelab.db

EXPOSE 8080
USER recipelab
ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
