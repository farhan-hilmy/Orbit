# Orbit: one image serving the API and the built web UI.

FROM node:24-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.26-alpine AS api
WORKDIR /src
ENV GOWORK=off CGO_ENABLED=0
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN go build -trimpath -ldflags="-s -w" -o /out/orbit ./cmd/orbit

FROM alpine:3.22
RUN adduser -D -H -u 10001 orbit
WORKDIR /app
COPY --from=api /out/orbit /app/orbit
COPY --from=web /web/dist /app/web
USER orbit
ENV ORBIT_HTTP_ADDR=:8080 ORBIT_STATIC_DIR=/app/web
EXPOSE 8080
ENTRYPOINT ["/app/orbit"]
