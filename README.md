# Chiral-Recall

> **让每一次缓存未命中都一目了然。**

- **主仓库（开发 / CI / 发版编译）**：<https://cnb.cool/ChenXu233/Chiral-Recall>
- **镜像仓库（被动同步 / 编译）**：<https://github.com/ChenXu233/Chiral-Recall>

> 构建与发版流程见 [docs/ci.md](docs/ci.md)。

Chiral-Recall 是一个开源的 HTTP 反向代理，专门诊断 LLM 提示词缓存"为什么没命中"。它在代理层实时拦截请求，本地模拟上游缓存匹配机制，精确到字节级别告诉你"这一次 Miss 是因为第 N 个字节从 X 变成了 Y"，同时不依赖任何外部标识。

---

## 命名由来

名字来自《死亡搁浅》(Death Stranding)。

- **Chiral（开罗尔）**：游戏中连接生者与冥滩的反物质网络。开罗尔网络让隔离的世界重新连为一体。
- **Recall（召回 / 遣返）**：把滞留在冥滩的灵魂送回生者世界。

LLM 提示词缓存的 Miss 是"沉默的"——请求发出去了，缓存没命中，钱花了、延迟涨了，但没有任何机制告诉你为什么。这些丢失的命中就像滞留在冥滩的货物。

**Chiral-Recall 的使命：通过开罗尔网络，把丢失在冥滩的 Cache 命中找回来。**

> Misses are silent. Chiral-Recall makes them speak.

---

## 为什么存在

LLM 提示词缓存的工作原理：从开头开始的连续 Token 序列与之前的请求完全一致即可复用；前缀中任何一个字节变化，整个缓存失效。

在实际的 Agent 会话中，缓存未命中频繁且隐蔽：

- 顶层 JSON 字段顺序漂移（`system` / `messages` / `tools` 顺序被打乱）
- 工具列表顺序、历史消息顺序错乱
- 换行符、转义、空格处理差异
- 时间戳、会话 ID 等动态内容注入前缀
- 模板渲染非确定性

**最致命的是这些 Miss 是沉默的**——SDK 不会告诉你"这次没命中是因为 tools 顺序变了"。开发者只看到成本上涨、延迟增加，却无法定位原因。

市场上现有方案只能告诉你"命中率是多少"，没有任何工具能在代理层面实时、精确到字节地告诉你"为什么没命中"。Chiral-Recall 填补的就是这个空白。

> 想了解完整的设计原理与对比，见 [白皮书](docs/whitepaper.md)。

---

## 核心能力

| 能力 | 说明 |
|------|------|
| **零代码接入** | 纯代理模式，客户端只改 `base_url` |
| **多提供商支持** | 同时适配 OpenAI 和 Anthropic 的 API |
| **本地模拟缓存** | 内存 Radix Tree 模拟上游匹配机制，TTL 对齐 |
| **三阶段 Session 归属** | 精确定位每个请求属于哪个会话 |
| **字节级 Diff 可视化** | 基于 Git diff，精确展示每次 Miss 的差异位置 |
| **基准请求优化器** | 以会话首个请求为基准，后续请求对齐结构以提升命中率 |
| **Docker 优先** | 一键部署，开箱即用 |
| **无需外部服务** | 纯本地运行，无任何外部 API 调用 |

---

## 快速开始

### Docker 部署

```bash
# 直接拉 CNB 制品库里的镜像（推荐）
docker pull docker.cnb.cool/chenxu233/chiral-recall:latest

# 或从源码构建
docker build -t chiral-recall:latest .
docker run -d \
  -p 9881:9881 \
  -v ./data:/data \
  -e UPSTREAM_URL=https://api.anthropic.com \
  chiral-recall:latest
```

> 代理不持有任何 API 密钥。客户端请求自带的 `Authorization` / `x-api-key` 头会被原样透传到上游。

### 客户端接入

修改一行 `base_url`，无需改动其他代码：

```python
# OpenAI
client = OpenAI(base_url="http://localhost:9881/v1")

# Anthropic
client = Anthropic(base_url="http://localhost:9881")
```

### Dashboard

浏览器打开 `http://localhost:9881/dashboard`：

![Dashboard 概览](docs/guide/images/01-dashboard-overview.png)

- 左侧：会话列表，显示 Turn 数量、命中率、Provider/Model
- 右侧上：Turn 时间线，HIT/MISS + 本地模拟命中对比
- 右侧下：字节级 Diff 可视化 + 优化器对比 Tab

→ [完整 Dashboard 使用指南](docs/guide/dashboard.md)

---

## 配置项

通过环境变量配置。以下以代码 `loadConfig()` 为准：

| 变量 | 默认值 | 描述 |
|------|--------|------|
| `UPSTREAM_URL` | _(必需)_ | LLM 提供商 API 地址 |
| `PORT` | `9881` | 代理监听端口 |
| `DATA_DIR` | `/data` | 数据存储目录（SQLite + Blob） |
| `TTL_SECONDS` | `300` | Session TTL，与上游缓存对齐 |
| `ENABLE_OPTIMIZER` | `false` | 是否启用基准请求优化器 |

---

## API 概览

| 方法 | 路径 | 说明 |
|------|------|------|
| `GET` | `/api/sessions` | 列出所有会话及缓存统计 |
| `GET` | `/api/sessions/{id}` | 获取会话详情（含所有 Turn） |
| `GET` | `/api/turns/{id}/diff` | 获取 Turn 间 Diff（格式：`sessionID_turnNumber`） |

完整 OpenAPI 规范见 [`docs/swagger.yaml`](docs/swagger.yaml)。

---

## 项目结构

```
cmd/proxy/          # 程序入口
internal/
  adapter/          # OpenAI / Anthropic 适配层
  cache/            # Radix Tree 本地模拟缓存
  attrib/           # 三阶段 Session 归属
  diff/             # Git diff 可视化引擎
  optimizer/        # 基准请求优化器
  storage/          # SQLite 元数据 + 文件系统 Blob 存储
  server/           # HTTP 代理 + Dashboard 服务
frontend/           # Vue 3 + Vite Dashboard
docs/               # 白皮书、OpenAPI spec
```

---

## 开发

```bash
# 一键构建（前端 + 后端，前端 embed 进二进制）
make build

# 仅后端
make build-backend

# 跑全部测试
make test

# Docker 构建
make docker

# 重新生成 OpenAPI spec + 前端 typed client
make generate-api

# 开发模式（两个终端）
# 终端 1: cd frontend && npm run dev
# 终端 2: go run ./cmd/proxy
make dev
```

技术栈：Go 1.25 + 标准库 `net/http` + SQLite + Vue 3 + Vite。

### CI / 发版

- **主场在 CNB**（[`.cnb.yml`](.cnb.yml)）：`master` push 跑构建 + 测试并同步到 GitHub；`v*` tag 跑 GoReleaser 打包、发布 CNB Release、推送 Docker 镜像（`docker.cnb.cool/chenxu233/chiral-recall`）。
- **GitHub 被动编译**（[`.github/workflows/ci.yml`](.github/workflows/ci.yml)）：代码由 CNB 同步过去，GitHub 侧只做编译校验，tag 时额外产出 GitHub Release。
- 发版：`git tag v0.2.0 && git push origin v0.2.0`。

→ 细节见 [docs/ci.md](docs/ci.md)。

---

## 文档

- [构建与发版 — 仓库分工、CNB 流水线、密钥配置](docs/ci.md)
- [白皮书 — 完整设计原理、架构、对比](docs/whitepaper.md)
- [OpenAPI Spec](docs/swagger.yaml)

---

## License

待定（项目根目录暂无 LICENSE 文件）。
