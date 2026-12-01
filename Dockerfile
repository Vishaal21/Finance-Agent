FROM node:22-bookworm-slim AS frontend-build
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/index.html frontend/tsconfig.json frontend/vite.config.ts ./
COPY frontend/public ./public
COPY frontend/src ./src
COPY backend/internal/portfolio/example.json /src/backend/internal/portfolio/example.json
RUN npm run build

FROM golang:1.25-bookworm AS backend-build
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/cmd ./cmd
COPY backend/internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -buildvcs=false -o /portfolio-lens ./cmd/server

FROM scratch
COPY --from=backend-build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=backend-build /portfolio-lens /portfolio-lens
COPY --from=frontend-build /src/frontend/dist /app/frontend
ENV HTTP_ADDR=0.0.0.0:8080 FRONTEND_DIST_DIR=/app/frontend
EXPOSE 8080
USER 65532:65532
ENTRYPOINT ["/portfolio-lens"]
