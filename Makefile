.PHONY: build build-frontend build-backend test docker clean generate-api dev

# 一键构建全部
build: build-frontend build-backend

# 前端构建
build-frontend:
	cd frontend && npm ci && npm run build

# 后端构建（含 embed 前端产物）
build-backend:
	CGO_ENABLED=1 go build -ldflags="-s -w" -trimpath -o bin/chiral-recall ./cmd/proxy

# 跑全部测试
test:
	go test -count=1 ./...

# Docker 构建
docker:
	docker build -t chiral-recall:latest .

# 清理
clean:
	rm -rf bin/ frontend/dist/ frontend/node_modules/

# 生成 OpenAPI spec + typed client
generate-api:
	swag init -g cmd/proxy/main.go -o docs
	cd frontend && npm run generate:api

# 开发模式提示
dev:
	@echo "Terminal 1: cd frontend && npm run dev"
	@echo "Terminal 2: go run ./cmd/proxy"
