# syntax=docker/dockerfile:1

# ------------------------------------------------------------
# Stage 1: 前端构建（在构建平台原生执行，多架构构建时复用）
# ------------------------------------------------------------
FROM --platform=$BUILDPLATFORM node:20-alpine AS frontend-build
WORKDIR /app/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ ./
RUN npm run build

# ------------------------------------------------------------
# Stage 2: 后端构建（按 TARGETOS/TARGETARCH 交叉编译）
# ------------------------------------------------------------
FROM --platform=$BUILDPLATFORM golang:1.25-alpine AS backend-build
# 证书与时区数据在这里装好再拷给运行镜像：
# 运行镜像阶段不执行任何命令，多架构构建时无需 QEMU 模拟
RUN apk add --no-cache ca-certificates tzdata
ARG TARGETOS=linux
ARG TARGETARCH=amd64
ARG VERSION=dev
ARG COMMIT=none
ARG BUILD_DATE=unknown
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# 源码树里的 frontend/dist 被 .dockerignore 排除，这里从上一阶段补齐
COPY --from=frontend-build /app/frontend/dist ./frontend/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build \
      -trimpath \
      -ldflags="-s -w -X main.version=$VERSION -X main.commit=$COMMIT -X main.date=$BUILD_DATE" \
      -o /chiral-recall ./cmd/proxy

# ------------------------------------------------------------
# Stage 3: 运行镜像
# ------------------------------------------------------------
FROM alpine:3.20
COPY --from=backend-build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=backend-build /usr/share/zoneinfo /usr/share/zoneinfo
COPY --from=backend-build /chiral-recall /usr/local/bin/chiral-recall
EXPOSE 9881
ENTRYPOINT ["/usr/local/bin/chiral-recall"]
