<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://cnb.cool/ChenXu233/Chiral-Recall/-/git/raw/master/docs/logo/logo-lockup-dark.svg">
    <img src="docs/logo/logo-lockup.svg" width="260" alt="Chiral-Recall">
  </picture>
</p>

<p align="center">LLM API 反向代理，用于诊断 prompt 前缀缓存未命中的位置与成因。</p>

默认不修改请求，以响应 usage 里的缓存计费字段为事实来源，在本地按消息、工具定义重建缓存前缀单元，给出未命中的起始点。主要适配前缀命中即缓存的 OpenAI-compatible 上游（DeepSeek 为主），同时兼容 Anthropic Messages API 与普通 OpenAI-compatible 网关。

**目录**：[当前状态](#当前状态) · [前缀缓存的判定规则](#前缀缓存的判定规则) · [快速开始](#快速开始) · [能力](#能力) · [配置](#配置) · [训练数据](#训练数据) · [API](#api) · [项目结构](#项目结构) · [开发](#开发) · [文档](#文档) · [许可](#许可)

---

## 当前状态

- **兼容层**：已实现。`/v1/chat/completions` 诊断、全路径 passthrough、流式转发、DeepSeek / OpenAI / Anthropic usage 解析、append-only 会话归属、会话命中统计。
- **算法层**：请求前缀 DAG、DeepSeek 四种缓存单元（request_end / output_end / common_prefix / fixed_interval）、prompt-visible diff 与最早分歧均已实现。`fixed_interval` 默认关闭，按校准建议开启。
- **优化层**：S0–S2 已实现，S3 不实现，默认 `off`。S0 只观察；S1 只重排 tools；S2 保留 baseline 消息前缀并追加变化尾部，会改变语义，需显式开启。设计与边界见 [白皮书](docs/whitepaper.md)。
- **Dashboard**：Vue 3 实现的完整界面，覆盖会话 / KPI / turn / prompt diff / 成因 / 校准 / 优化预览，九个视图，亮暗双主题。

> 本地预测属于估算值，实际命中量以响应 usage 为准。两者不一致时 Dashboard 展示偏差，不做隐藏。

---

## 前缀缓存的判定规则

LLM 提供商通常只复用从 prompt 开头起连续的 token 前缀：

| Provider | 缓存机制 | 响应字段 |
|---|---|---|
| DeepSeek | 自动磁盘缓存，按缓存前缀单元完整匹配 | `prompt_cache_hit_tokens` / `prompt_cache_miss_tokens` |
| OpenAI | cache breakpoint 之间的前缀 | `prompt_tokens_details.cached_tokens` |
| Anthropic | `cache_control` 标记的前缀 | `cache_read_input_tokens` / `cache_creation_input_tokens` |

前缀里任意 token 变化后，从变化点到末尾都无法复用。常见的未命中原因：

- system 中注入时间戳 / request-id；
- 工具定义或工具顺序变化；
- 历史消息被编辑 / 重排；
- 同一会话切换 model；
- Anthropic 的 `cache_control` 位置变化；
- provider 侧 TTL、缓存单元未持久化或路由变化。

对主流解析型 API，下列差异不影响前缀命中：

- 顶层 JSON key 顺序；
- 字符串外的空白 / 缩进 / 换行；
- 等价的 JSON 转义；
- `temperature`、`max_tokens`、`stream` 等采样与传输参数。

旧版本将 HTTP 字节差异计为未命中原因，给出的建议具有误导性。当前实现将其归入 `http_only` 证据，不参与原因排序。

---

## 快速开始

### 预编译包

每个 tag 在 [Releases](https://cnb.cool/ChenXu233/Chiral-Recall/-/releases) 发布安装包：

| 平台 | 架构 | 文件 |
|------|------|------|
| Linux | amd64 / arm64 / armv7 | `chiral-recall-linux-{amd64,arm64,armv7}.tar.gz` |
| macOS | Intel / Apple Silicon | `chiral-recall-darwin-{amd64,arm64}.tar.gz` |
| Windows | amd64 / arm64 | `chiral-recall-windows-{amd64,arm64}.zip` |

```bash
tar xzf chiral-recall-linux-amd64.tar.gz
UPSTREAM_URL=https://api.deepseek.com ./chiral-recall-linux-amd64/chiral-recall
```

### Docker

```bash
docker run -d \
  -p 9881:9881 \
  -v ./data:/data \
  -e UPSTREAM_URL=https://api.deepseek.com \
  chiral-recall:latest
```

代理不持有 API 密钥，客户端自带的 `Authorization` / `x-api-key` 原样透传。

### 从源码

```bash
make build          # 前端 + 后端，前端产物 embed 进二进制
UPSTREAM_URL=https://api.deepseek.com ./bin/chiral-recall
```

> 单独构建后端需先有前端产物（`frontend/dist` 被 gitignore）；全新克隆后直接执行 `make build-backend` 会因缺少 embed 文件失败。

### 客户端接入

只改 `base_url`：

```python
from openai import OpenAI

client = OpenAI(
    base_url="http://localhost:9881",   # 代理
    api_key="sk-...",                  # 原样透传
)

resp = client.chat.completions.create(
    model="deepseek-chat",
    messages=[{"role": "user", "content": "hello"}],
    stream=True,
)
```

`UPSTREAM_URL` 可写 `https://api.deepseek.com` 或 `https://api.deepseek.com/v1`，代理会避免拼出 `/v1/v1/...`。

Anthropic：

```python
from anthropic import Anthropic

client = Anthropic(base_url="http://localhost:9881")
```

### Dashboard

浏览器打开 `http://localhost:9881/dashboard`：

![Dashboard 概览（亮色）](docs/guide/images/01-dashboard-overview.png)

界面按结论、证据、动作三层组织：左侧选择会话，默认停在**概览**（判断结论、最大浪费、成因画像、预测可信度），选中单轮后可切换到解释单轮的视图。九个视图收在会话页标签条，位置固定，数据未到达时置灰并说明缺失字段：概览 / 成因 / 怎么修 / prompt 变化 / 字节 diff / 优化器 / 准确性 / 缓存规则 / 花费。

右上角可切换**跟随系统 / 亮色 / 暗色**，选择写入 `localStorage`。样式由 `frontend/src/styles/tokens.css` 的语义令牌驱动，组件只写布局。更多截图与字段说明见 [Dashboard 指南](docs/guide/dashboard.md)。

---

## 能力

### 接入与兼容

| 能力 | 状态 |
|---|---|
| OpenAI-compatible `/v1/chat/completions` 诊断 | ✅ |
| Anthropic `/v1/messages` 诊断 | ✅ |
| 全路径 passthrough（`/v1/models`、`/v1/responses`、`/v1/embeddings`、`/v1/files`、`count_tokens`…） | ✅ |
| 流式 SSE 转发（逐块 flush、状态码与 headers 透传） | ✅ |
| 不持有密钥（`Authorization` / `x-api-key` 原样透传） | ✅ |

### 命中数据

| 能力 | 状态 |
|---|---|
| DeepSeek `prompt_cache_hit_tokens` / `prompt_cache_miss_tokens` | ✅ |
| OpenAI 嵌套 `prompt_tokens_details.cached_tokens` | ✅ |
| Anthropic `cache_read` / `cache_creation`（含 SSE） | ✅ |
| append-only 多轮会话归属 | ✅ |
| 会话命中 / 未知 / token 统计落库 | ✅ |

### 缓存模型

| 能力 | 状态 |
|---|---|
| 请求前缀 DAG / 分支 | ✅ |
| DeepSeek 缓存单元模型（request_end / output_end / common_prefix / fixed_interval） | ✅ 四种单元均已实现；fixed_interval 默认关闭，按校准建议开启 |
| 预测命中与 actual 校准 | ✅ 每 turn 记录预测单元，聚合 observed / MAE / bias / 分单元类型 / block 对齐 |
| 缓存规则反推 | ✅ 从 usage 反推 block / 最小可缓存长度 / TTL 区间 / 稳定前缀，不做猜测（`/api/sessions/{id}/cache-rule`、`/api/cache-rule`） |

### 诊断与修复

| 能力 | 状态 |
|---|---|
| prompt-visible diff / 最早分歧 | ✅ API + Dashboard `prompt 变化` Tab |
| 成因分类与排名 | ✅ turn 级 `cache_reason`（hit / partial / provider_side / prompt diff）+ `/api/sessions/{id}/causes` |
| 缓存修复计划 | ✅ 按 provider 族给出排序后的修复动作、语义风险与可回收 token（`/api/turns/{id}/repair-plan`） |
| 安全优化器（S0–S2） | ✅ 已实现；默认 off，S2 会改变语义；baseline TTL 校验 + what-if 预览 |

### 身份与成本

| 能力 | 状态 |
|---|---|
| 上游身份传播 | ✅ OpenAI `prompt_cache_key`（缺省填充）、xAI `x-grok-conv-id`、Anthropic `diagnostics.previous_message_id`；DeepSeek 不注入 |
| 客户端会话 alias | ✅ 读取 `X-Chiral-Session-Id` / `X-Client-Session-Id` / `X-Conversation-Id`；append-only 重挂载 + valid/unstable/conflict/fake 质量，缓解 TTL 拆分 |
| 成本估算 | ✅ `PRICE_*` 配置 + `/api/sessions/{id}/cost` + Dashboard `花费` Tab（价格由部署方填写，非官方报价） |

### 界面

| 能力 | 状态 |
|---|---|
| 九视图（概览 / 成因 / 怎么修 / prompt 变化 / 字节 diff / 优化器 / 准确性 / 缓存规则 / 花费） | ✅ 位置固定，数据未到达时置灰并说明缺失字段 |
| 亮 / 暗双主题 | ✅ 跟随系统 / 亮色 / 暗色三态，样式由 `tokens.css` 的语义令牌驱动 |
| 会话侧栏 | ✅ 搜索 + 按最近 / 命中率 / 浪费排序 + 分页 `加载更多` |
| 实时刷新 | ✅ `/api/events` SSE 推送新 turn；断开时回退 15s 轮询 |
| 可分享链接 | ✅ 地址栏记住 `#session=…&turn=…&tab=…` |

---

## 配置

| 变量 | 默认值 | 说明 |
|---|---|---|
| `UPSTREAM_URL` | _(必需)_ | 上游 API 地址；可带 `/v1` 或自定义 base path |
| `PORT` | `9881` | 代理监听端口 |
| `DATA_DIR` | `/data` | SQLite 与 blob 存储目录 |
| `TTL_SECONDS` | `86400` | **本地 radix tree** 的会话归属 TTL（24h），与 provider 缓存 TTL 无关。调小会让暂停较久的对话被拆成新 session |
| `UNIT_TTL_SECONDS` | `21600` | 本地缓存单元模型的 TTL（DeepSeek best-effort，默认 6 小时） |
| `UNIT_INTERVAL_TOKENS` | `0` | 启用 `fixed_interval` 单元的 token 步长；provider 未公开 block size，默认关闭，先看校准里的 `suggested_block` |
| `UPSTREAM_PROVIDER` | _(空 = 自动识别)_ | `deepseek` / `openai`（含 `openai-compatible`）/ `xai` / `anthropic`；留空按 host 自动识别，URL 是网关时显式指定。决定上游身份传播方式 |
| `PRICE_INPUT_PER_M` | `0` | 每 1M 非缓存输入 token 的价格；为 0 时成本功能关闭 |
| `PRICE_CACHED_INPUT_PER_M` | `0` | 每 1M 缓存命中输入 token 的价格 |
| `PRICE_CACHE_WRITE_PER_M` | `0` | 每 1M cache write token 的价格；不填时按输入价计算 |
| `PRICE_OUTPUT_PER_M` | `0` | 每 1M 输出 token 的价格 |
| `PRICE_CURRENCY` | `USD` | 成本展示币种（仅展示，不做汇率换算） |
| `OPTIMIZER_MODE` | `off` | `off` / `s0` / `s1` / `s2`；S2 会保留 baseline 前缀并追加尾部，改变语义 |
| `ENABLE_OPTIMIZER` | `false` | 已废弃；true 映射到 `OPTIMIZER_MODE=s2` |
| `DATASET_ENABLED` | `false` | 把干净会话按轮写成 JSONL 训练数据；**默认关闭**。开启后 prompt 与补全会落到本地磁盘 |
| `DATASET_DIR` | `$DATA_DIR/dataset` | 训练数据目录，每个会话一个 `<session_id>.jsonl` |

> DeepSeek 的缓存 TTL 由 provider 决定（通常几小时到几天，best-effort），无需用 `TTL_SECONDS` 对齐。
>
> 流式请求的命中统计依赖上游返回 usage。DeepSeek 流式需在请求里带 `stream_options: {"include_usage": true}`（或由客户端 SDK 设置）；未携带时本轮记为 `UNKNOWN`，不会误记成 MISS。

---

## 训练数据

代理本来就要读完整的请求和响应，顺便存一份训练数据只是多写一个文件。默认关闭：不设 `DATASET_ENABLED=true` 就不会打开任何文件。

```bash
DATASET_ENABLED=true DATASET_DIR=/data/dataset UPSTREAM_URL=https://api.deepseek.com ./bin/chiral-recall
```

输出是每个会话一个 JSONL，一行一条样本。样本 = **这一轮模型看到的完整消息列表 + 它实际返回的 assistant 消息**，所以能直接喂给微调脚本：

```json
{"session_id":"sess_...","turn":2,"provider":"openai","model":"deepseek-chat",
 "created_at":"2026-12-09T16:02:11Z",
 "messages":[{"role":"user","content":"你好"},{"role":"assistant","content":"你好，有什么可以帮你？"},{"role":"user","content":"继续"}],
 "finish_reason":"stop","usage":{"input_tokens":10,"output_tokens":5}}
```

assistant 消息按 provider 的线格式写：OpenAI-compatible 是 `content` / `reasoning_content` / `tool_calls`，Anthropic 是 `thinking` / `text` / `tool_use` 块。

**只收干净序列。** 训练数据里一条坏链比少一条链糟糕得多。拒绝分两类：

会**污染整个会话**的（此后该会话一律不收）：

| 跳过原因 | 触发条件 |
|---|---|
| `model_changed` | 同一会话里换了模型 |
| `reasoning_mode_changed` | 同一会话里思考模式变了（回复带/不带 reasoning，或请求的 `reasoning_effort` / `thinking` 变了） |

这两项不在消息体里，一旦变过，后续轮次已经无法说明「同一个模型在同样条件下会怎么答」，链就断了。

只**丢弃当前这一轮**的（后面的轮次照收）：

| 跳过原因 | 触发条件 |
|---|---|
| `not_append_only` | 客户端改写了历史（上一轮的 prompt 不再是本轮前缀） |
| `optimizer_rewrite` | `OPTIMIZER_MODE` 改写过程请求，落盘的就不再是客户端原话 |
| `upstream_status` | 上游非 200 |
| `empty_reply` / `truncated_reply` | 没有补全内容，或被 `length` / `max_tokens` 截断 |
| `no_model` | 请求里没有 model |

每条样本自带完整对话，所以单轮丢弃不会毁掉前后样本。

回合制工具调用（assistant 出 `tool_calls` → 客户端回 `tool` 消息）是 append-only 的，会被正常收录。

> 这是把用户 prompt 写到磁盘的功能。多人共用一套部署时，先想清楚谁能读到 `DATASET_DIR`。

---

## API

### 代理入口

| 方法 | 路径 | 说明 |
|---|---|---|
| `POST` | `/v1/chat/completions` | OpenAI-compatible 诊断入口；响应带 `X-Chiral-Session-Id` |
| `POST` | `/v1/messages` | Anthropic 诊断入口 |
| `GET` | `/health` | 健康检查 |
| 其他 | `/*` | 原样透传到 `UPSTREAM_URL` |

> `/v1/responses` 目前为 passthrough，可正常转发但无诊断。诊断覆盖 chat completions 与 messages。

### 会话

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/api/sessions?limit=50&offset=0` | 会话列表（limit 1..200，返回 total；Dashboard 支持加载更多与 `实时` 刷新） |
| `GET` | `/api/sessions/{id}` | 会话 + turns |
| `GET` | `/api/sessions/{id}/calibration` | 预测与 actual 校准：覆盖率、MAE、bias、分单元类型、block 对齐 |
| `GET` | `/api/sessions/{id}/causes` | 成因排名：reason + prompt diff 维度、turn 数、wasted tokens |
| `GET` | `/api/sessions/{id}/cost` | 按配置价格估算 actual / full / saved / wasted |
| `GET` | `/api/sessions/{id}/cache-rule` | 规则表 + 从 usage 反推的 block / 最小长度 / TTL 区间 / 稳定前缀（标注 declared/inferred；`exact_hits` 表示 provider 上报精确值、不存在 block） |
| `GET` | `/api/cache-rule?provider=&model=` | 部署级：跨会话合并反推，区间只会收紧 |
| `GET` | `/api/events?session_id=` | SSE：每完成一轮推送 `{session_id, turn}`，15s 心跳；Dashboard `实时` 使用 |

### 轮次

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/api/turns/{id}/diff` | turn 间字节 diff；无 diff 时返回 `null` |
| `GET` | `/api/turns/{id}/prompt-diff` | prompt-visible diff 与最早分歧；无上一轮时返回 `null` |
| `GET` | `/api/turns/{id}/optimized-diff` | raw 与 optimized 对比；未优化时返回 `null` |
| `GET` | `/api/turns/{id}/optimizer-preview?mode=s1\|s2` | what-if 优化预览（不发送上游）：是否应用、baseline、prompt / byte diff |
| `GET` | `/api/turns/{id}/repair-plan` | 修复计划：按 provider 族给出动作、语义风险、可回收 token；只出计划，不改请求 |

### 规格

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/swagger.json`（别名 `/openapi.json`） | 内置 OpenAPI 2.0 spec，与 `docs/swagger.json` 同源 |

---

## 项目结构

```text
cmd/proxy/          # 程序入口
internal/
  adapter/          # OpenAI / Anthropic 解码与编码
  attrib/           # 会话归属（append-only fast path + 旧三阶段 fallback）
  cache/            # 本地 radix tree（模拟前缀索引）
  cacherule/        # provider 缓存规则表（族 / 最小长度 / block / breakpoint）
  cacheunit/        # 缓存单元模型（request_end / common_prefix …）
  calib/            # 预测与 actual 校准
  cause/            # turn 级成因分类
  clientid/         # 客户端会话 alias（只存哈希）
  cost/             # 价格换算
  dataset/          # 训练数据落盘（干净序列过滤 + JSONL），默认关闭
  diff/             # 字节级 diff（证据层）
  identity/         # 上游身份传播
  lineage/          # 请求前缀 DAG 持久化
  optimizer/        # 实验性优化器（默认关闭）
  promptdiff/       # prompt-visible diff 与最早分歧
  promptview/       # prompt 可见视图（规范化、哈希、公共前缀）
  repair/           # 修复计划器（动作 + 语义风险 + 可回收 token）
  reverse/          # 从 usage 反推缓存分区（block、最小长度、TTL 区间、稳定前缀）
  server/           # 代理、passthrough、流式、Dashboard API
  storage/          # SQLite 元数据 + 文件 blob
  types/            # 内部请求 / turn / usage 类型
  usage/            # OpenAI / DeepSeek / Anthropic usage + SSE 解析
frontend/           # Vue 3 + Vite Dashboard
docs/
  whitepaper.md     # 设计与算法
  guide/            # Dashboard 指南与截图
  logo/             # 品牌标记（SVG / 预览，清单见 logo/README.md）
  swagger.*         # 手维护的 OpenAPI spec
```

---

## 开发

```bash
make build          # 前端 + 后端
make build-backend  # 仅后端（需已有 frontend/dist）
make test           # go test -count=1 ./...
make docker         # 构建镜像
```

开发模式：

```bash
# 终端 1
cd frontend && npm run dev

# 终端 2
UPSTREAM_URL=https://api.deepseek.com go run ./cmd/proxy
```

Vite dev server 的 `/api` 代理指向 `http://localhost:9881`。

改动 API 结构后执行 `make generate-api`：先校验 `docs/swagger.json`，再生成前端 typed client。

CI 与发版流程见 [docs/ci.md](docs/ci.md)。

---

## 文档

- [设计与算法（白皮书）](docs/whitepaper.md)：真实缓存模型、前缀 DAG、单元模型、diff、优化器安全边界
- [Dashboard 指南](docs/guide/dashboard.md)：界面、字段与已知限制
- [训练数据](docs/guide/dataset.md)：落盘格式、过滤规则、怎么接到训练脚本
- [构建与发版](docs/ci.md)：仓库分工、流水线、密钥
- [品牌标记](docs/logo/README.md)：标记与字标的变体、配色
- [OpenAPI Spec](docs/swagger.yaml)：运行时提供 `docs/swagger.json`，`swagger.yaml` 供人阅读，两者路径与定义由测试强制对齐

---

## 许可

[MIT](LICENSE) © 2026 ChenXu233

可自由使用、修改与商用，分发时保留版权声明和许可声明；软件按原样提供，不附带任何担保。
