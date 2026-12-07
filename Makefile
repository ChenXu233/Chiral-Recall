.PHONY: build build-frontend build-backend test docker clean generate-api docs-check dev

# 一键构建全部
build: build-frontend build-backend

# 前端构建
build-frontend:
	cd frontend && npm ci && npm run build

# 后端构建（含 embed 前端产物）
build-backend:
	CGO_ENABLED=0 go build -ldflags="-s -w" -trimpath -o bin/chiral-recall ./cmd/proxy

# 跑全部测试
test:
	go test -count=1 ./...

# Docker 构建
docker:
	docker build -t chiral-recall:latest .

# 清理
clean:
	rm -rf bin/ frontend/dist/ frontend/node_modules/

# 校验手维护的 OpenAPI spec，并生成前端 typed client
# docs/swagger.json 是唯一来源；docs/docs.go 只负责 embed 它。
generate-api: docs-check
	cd frontend && npm run generate:api

docs-check:
	go test ./docs

# 开发模式提示
dev:
	@echo "Terminal 1: cd frontend && npm run dev"
	@echo "Terminal 2: go run ./cmd/proxy"
