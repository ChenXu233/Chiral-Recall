<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://cnb.cool/ChenXu233/Chiral-Recall/-/git/raw/master/docs/logo/logo-mark-dark.svg">
    <img src="docs/logo/logo-mark.svg" width="88" alt="Chiral-Recall">
  </picture>
</p>

<h1 align="center">Chiral-Recall</h1>

<p align="center"><b>让每一次前缀缓存未命中都说得清。</b></p>

Chiral-Recall 是一个 LLM API 反向代理，专门诊断 **prompt 前缀缓存** 为什么没有命中。它默认不修改请求，只把上游返回的缓存计费字段当作事实，在本地重建缓存前缀单元，告诉你「这一次 Miss 是从哪条消息 / 哪个工具定义开始的」。

重点适配 **DeepSeek 这类「前缀命中即缓存」的 OpenAI-compatible 上游**，同时兼容 Anthropic Messages API 和普通 OpenAI-compatible 网关。

**目录**：[名字与标记](#名字与标记) · [当前状态](#当前状态) · [为什么是前缀缓存](#为什么是前缀缓存) · [快速开始](#快速开始) · [能力](#能力) · [配置](#配置) · [API](#api) · [项目结构](#项目结构) · [开发](#开发) · [文档](#文档) · [许可](#许可)

---

## 名字与标记

上面的标记画的是一个**手性中心**：中间一个原子，四个取代基互不相同——两根实线键，一根实心楔形键（朝向观察者），一根虚楔形键（背向观察者）。这是化学里画手性分子的标准画法，也是 chiral 的字面意思：镜像过来对不上。

缓存前缀是同一回事。内容看着没变，可只要在某个位置岔开一步，后面整段就再也复用不了；能复用的只有岔开之前那一段，那就是 **Recall**。所以项目叫 Chiral-Recall：手性的那部分，和找回来的那部分。

没有底色，没有渐变。中心原子跟主题文字色走（亮色下是深色、暗色下换成浅色），四个取代基用 `frontend/src/styles/tokens.css` 里的品牌色——蓝 `#2f6bff`、紫 `#6d3fe0`、青 `#47bfff`、琥珀 `#f59e0b`。

| 文件 | 用途 |
|---|---|
| `docs/logo/logo-mark.svg` | 主标记（透明底，中心原子 `currentColor`） |
| `docs/logo/logo-mark-dark.svg` | 暗色底用，中心原子改为 `#e3e9f1` |
| `docs/logo/logo-mark-mono.svg` | 单色，全部 `currentColor` |
| `docs/logo/logo-lockup.svg` / `logo-lockup-dark.svg` | 标记 + 字标，亮 / 暗两版 |
| `docs/logo/logo-preview.png` | [尺寸阶梯与全部形态预览](docs/logo/logo-preview.png) |

`frontend/public/favicon.svg` 与 Dashboard 顶栏用的是同一套路径，没有第二份。

---

## 当前状态

- **兼容层**：已实现。`/v1/chat/completions` 诊断、全路径 passthrough、流式转发、DeepSeek / OpenAI / Anthropic usage 解析、append-only 会话归属、会话命中统计。
- **算法层**：请求前缀 DAG、DeepSeek 四种缓存单元（request_end / output_end / common_prefix / fixed_interval）、prompt-visible diff 与最早分歧均已实现；`fixed_interval` 默认关闭，按校准建议开。
- **优化层**：S0–S2 已实现，S3 明确不做，默认 `off`。S0 只观察；S1 只重排 tools；S2 保留 baseline 消息前缀并追加变化尾部，会改变语义，需显式开启。设计与边界见 [白皮书](docs/whitepaper.md)。
- **Dashboard**：会话 / KPI / turn / prompt diff / 成因 / 校准 / 优化预览的完整界面（Vue 3），九视图 + 亮暗双主题。

> 本地预测是**预测**，不是事实。实际命中一律以响应 usage 为准；两者不一致时，Dashboard 显示误差，而不是把它藏起来。

---

## 为什么是前缀缓存

LLM 提供商通常只复用从 prompt 开头开始的连续 token 前缀：

| Provider | 缓存机制 | 响应字段 |
|---|---|---|
| DeepSeek | 自动磁盘缓存，按「缓存前缀单元」完整匹配 | `prompt_cache_hit_tokens` / `prompt_cache_miss_tokens` |
| OpenAI | cache breakpoint 之间的前缀 | `prompt_tokens_details.cached_tokens` |
| Anthropic | `cache_control` 标记的前缀 | `cache_read_input_tokens` / `cache_creation_input_tokens` |

前缀里任何一个 token 变化，从该点之后都无法复用。真正导致 Miss 的通常是：

- system 里注入了时间戳 / request-id；
- 工具定义或工具顺序变化；
- 历史消息被编辑 / 重排；
- 同一会话切换 model；
- Anthropic 的 `cache_control` 位置变化；
- provider 侧 TTL / 缓存单元未持久化 / 路由变化。

**不**导致 Miss 的（对主流解析型 API）：

- 顶层 JSON key 顺序；
- 字符串外的空白 / 缩进 / 换行；
- 等价的 JSON 转义；
- `temperature`、`max_tokens`、`stream` 等采样 / 传输参数。

旧版本把这些 HTTP 字节差异当成 Miss 原因，会给出「看起来很有用、实际误导」的建议。现在它们归为 `http_only` 证据，不进入原因排序。

---

## 快速开始

### 预编译包

每个 tag 会在 [Releases](https://cnb.cool/ChenXu233/Chiral-Recall/-/releases) 发布安装包：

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

代理不持有任何 API 密钥，客户端自带的 `Authorization` / `x-api-key` 原样透传。

### 从源码

```bash
make build          # 前端 + 后端，前端产物 embed 进二进制
UPSTREAM_URL=https://api.deepseek.com ./bin/chiral-recall
```

> 只跑后端需要先有前端产物（`frontend/dist` 被 gitignore），`make build-backend` 在 fresh clone 上会因为没有 embed 文件而失败。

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

`UPSTREAM_URL` 可以写成 `https://api.deepseek.com` 或 `https://api.deepseek.com/v1`，代理会避免拼出 `/v1/v1/...`。

Anthropic：

```python
from anthropic import Anthropic

client = Anthropic(base_url="http://localhost:9881")
```

### Dashboard

浏览器打开 `http://localhost:9881/dashboard`：

![Dashboard 概览（亮色）](docs/guide/images/01-dashboard-overview.png)

界面按「结论 → 证据 → 动作」组织，三步能看到答案：左边选会话 → 默认停在**概览**（一句话判断 + 最大浪费 + 成因画像 + 预测可信度）→ 点某一轮落到能解释它的视图。九个视图收在会话页的标签条里、位置固定（数据没到就置灰并说明缺什么）：概览 / 成因 / 怎么修 / prompt 变化 / 字节 diff / 优化器 / 准确性 / 缓存规则 / 花费。

右上角可切换**跟随系统 / 亮色 / 暗色**，选择记在 `localStorage`。样式全部由 `frontend/src/styles/tokens.css` 的语义令牌驱动，组件只写布局。更多截图与字段说明见 [Dashboard 指南](docs/guide/dashboard.md)。

---

## 能力

### 接入与兼容

| 能力 | 状态 |
|---|---|
| OpenAI-compatible `/v1/chat/completions` 诊断 | ✅ |
| Anthropic `/v1/messages` 诊断 | ✅ |
| 全路径 passthrough（`/v1/models`、`/v1/responses`、`/v1/embeddings`、`/v1/files`、`count_tokens`…） | ✅ |
| 流式 SSE 转发（逐块 flush、状态码 / headers 透传） | ✅ |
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
| 预测命中 vs actual 校准 | ✅ 每 turn 记录预测单元，聚合 observed / MAE / bias / 分单元类型 / block 对齐 |
| 缓存规则反推 | ✅ 从 usage 反推 block / 最小可缓存长度 / TTL 区间 / 稳定前缀，不猜（`/api/sessions/{id}/cache-rule`、`/api/cache-rule`） |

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
| 成本估算 | ✅ `PRICE_*` 配置 + `/api/sessions/{id}/cost` + Dashboard `花费` Tab（价格为部署方填写，不是官方价） |

### 界面

| 能力 | 状态 |
|---|---|
| 九视图（概览 / 成因 / 怎么修 / prompt 变化 / 字节 diff / 优化器 / 准确性 / 缓存规则 / 花费） | ✅ 位置固定，数据没到就置灰并说明缺什么 |
| 亮 / 暗双主题 | ✅ 跟随系统 / 亮色 / 暗色三态，样式全部由 `tokens.css` 的语义令牌驱动 |
| 会话侧栏 | ✅ 搜索 + 按最近 / 命中率 / 浪费排序 + 分页 `加载更多` |
| 实时刷新 | ✅ `/api/events` SSE 推送新 turn；断开时回退 15s 轮询 |
| 可分享链接 | ✅ 地址栏记住 `#session=…&turn=…&tab=…` |

---

## 配置

| 变量 | 默认值 | 说明 |
|---|---|---|
| `UPSTREAM_URL` | _(必需)_ | 上游 API 地址；可带 `/v1` 或自定义 base path |
| `PORT` | `9881` | 代理监听端口 |
| `DATA_DIR` | `/data` | SQLite + blob 存储目录 |
| `TTL_SECONDS` | `86400` | **本地 radix tree** 的会话归属 TTL（24h），不是 provider 的缓存 TTL。调小会让暂停较久的对话被拆成新 session |
| `UNIT_TTL_SECONDS` | `21600` | 本地缓存单元模型的 TTL（DeepSeek best-effort，默认 6 小时） |
| `UNIT_INTERVAL_TOKENS` | `0` | 启用 `fixed_interval` 单元的 token 步长；provider 未公开 block size，默认关闭，先看校准里的 `suggested_block` |
| `UPSTREAM_PROVIDER` | （自动） | `deepseek` / `openai`（含 `openai-compatible`）/ `xai` / `anthropic`；留空按 host 自动识别，URL 是网关时显式指定。决定上游身份传播方式 |
| `PRICE_INPUT_PER_M` | `0` | 每 1M 非缓存输入 token 的价格；为 0 时成本功能关闭 |
| `PRICE_CACHED_INPUT_PER_M` | `0` | 每 1M 缓存命中输入 token 的价格 |
| `PRICE_CACHE_WRITE_PER_M` | `0` | 每 1M cache write token 的价格；不填时按输入价计算 |
| `PRICE_OUTPUT_PER_M` | `0` | 每 1M 输出 token 的价格 |
| `PRICE_CURRENCY` | `USD` | 成本展示币种（仅展示，不做汇率换算） |
| `OPTIMIZER_MODE` | `off` | `off` / `s0` / `s1` / `s2`；S2 会保留 baseline 前缀并追加尾部，改变语义 |
| `ENABLE_OPTIMIZER` | `false` | 已废弃；true 映射到 `OPTIMIZER_MODE=s2` |

> DeepSeek 的缓存 TTL 由 provider 决定（通常几小时到几天，best-effort），不要用 `TTL_SECONDS` 去对齐它。
>
> 流式请求的命中统计依赖上游返回 usage。DeepSeek 流式需要在请求里带 `stream_options: {"include_usage": true}`（或由客户端 SDK 设置）；否则该 turn 会显示 `UNKNOWN`，不会被误记成 MISS。

---

## API

### 代理入口

| 方法 | 路径 | 说明 |
|---|---|---|
| `POST` | `/v1/chat/completions` | OpenAI-compatible 诊断入口；响应带 `X-Chiral-Session-Id` |
| `POST` | `/v1/messages` | Anthropic 诊断入口 |
| `GET` | `/health` | 健康检查 |
| 其他 | `/*` | 原样透传到 `UPSTREAM_URL` |

> `/v1/responses` 目前是 passthrough（能跑，但暂无诊断）。诊断只覆盖 chat completions / messages。

### 会话

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/api/sessions?limit=50&offset=0` | 会话列表（limit 1..200，返回 total；Dashboard 支持加载更多与 `实时` 刷新） |
| `GET` | `/api/sessions/{id}` | 会话 + turns |
| `GET` | `/api/sessions/{id}/calibration` | 预测 vs actual 校准：覆盖率、MAE、bias、分单元类型、block 对齐 |
| `GET` | `/api/sessions/{id}/causes` | 成因排名：reason + prompt diff 维度、turn 数、wasted tokens |
| `GET` | `/api/sessions/{id}/cost` | 按配置价格估算 actual / full / saved / wasted |
| `GET` | `/api/sessions/{id}/cache-rule` | 规则表 + 从 usage 反推的 block / 最小长度 / TTL 区间 / 稳定前缀（标注 declared/inferred，`exact_hits` 表示该 provider 报精确值、不存在 block） |
| `GET` | `/api/cache-rule?provider=&model=` | 部署级：跨会话合并反推（区间只会收紧） |
| `GET` | `/api/events?session_id=` | SSE：每完成一轮推送 `{session_id, turn}`，15s 心跳；Dashboard `实时` 使用它 |

### 轮次

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/api/turns/{id}/diff` | turn 间字节 diff；无 diff 时返回 `null` |
| `GET` | `/api/turns/{id}/prompt-diff` | prompt-visible diff + 最早分歧；无上一轮时返回 `null` |
| `GET` | `/api/turns/{id}/optimized-diff` | raw vs optimized；未优化时返回 `null` |
| `GET` | `/api/turns/{id}/optimizer-preview?mode=s1\|s2` | what-if 优化预览（不发送上游）：是否应用、baseline、prompt / byte diff |
| `GET` | `/api/turns/{id}/repair-plan` | 修复计划：按 provider 族给出动作、语义风险、可回收 token；只出计划不改请求 |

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
  calib/            # 预测 vs actual 校准
  cause/            # turn 级成因分类
  clientid/         # 客户端会话 alias（只存哈希）
  cost/             # 价格换算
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
  logo/             # 品牌标记（SVG / 预览）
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

改了 API 结构时跑 `make generate-api`：先校验 `docs/swagger.json`，再由它生成前端 typed client。

CI / 发版见 [docs/ci.md](docs/ci.md)。

---

## 文档

- [设计与算法（白皮书）](docs/whitepaper.md) —— 真实缓存模型、前缀 DAG、单元模型、diff、优化器安全边界
- [Dashboard 指南](docs/guide/dashboard.md) —— 界面、字段与已知限制
- [构建与发版](docs/ci.md) —— 仓库分工、流水线、密钥
- [OpenAPI Spec](docs/swagger.yaml) —— `docs/swagger.json` 是运行时提供的那份，`swagger.yaml` 是给人读的镜像，两者路径与定义由测试强制对齐

---

## 许可

[MIT](LICENSE) © 2026 ChenXu233

随便用、随便改、随便商用，改完分发时保留版权声明和许可声明即可；软件按原样提供，不附带任何担保。
