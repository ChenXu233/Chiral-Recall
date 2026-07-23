# Stage 1: 构建前端
FROM node:20-alpine AS frontend-build
WORKDIR /app/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ ./
RUN npm run build

# Stage 2: 构建后端
FROM golang:1.24-alpine AS backend-build
RUN apk add --no-cache gcc musl-dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend-build /app/frontend/dist ./frontend/dist
RUN CGO_ENABLED=1 go build -ldflags="-s -w" -trimpath -o /chiral-recall ./cmd/proxy

# Stage 3: 最终镜像
FROM alpine:3.20
RUN apk add --no-cache ca-certificates
COPY --from=backend-build /chiral-recall /usr/local/bin/
EXPOSE 9000
ENTRYPOINT ["/usr/local/bin/chiral-recall"]
