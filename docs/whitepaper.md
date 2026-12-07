# Chiral-Recall：前缀缓存诊断的设计与算法

> **状态**：设计稿（已决议，分阶段实施）
> **日期**：2026-12-06
> **读者**：实现者、维护者、想理解缓存诊断原理的使用者
> **口径**：DeepSeek 缓存规则来自官方 Context Caching 文档（2026-12）；OpenAI / Anthropic 规则来自各自官方文档；本地预测是近似值，**实际命中以响应 usage 为准**。

---

## 目录

1. [一句话与边界](#1-一句话与边界)
2. [Provider 缓存模型](#2-provider-缓存模型)
3. [Prompt View：什么才算“变了”](#3-prompt-view什么才算变了)
4. [请求前缀 DAG 与 Session 身份](#4-请求前缀-dag-与-session-身份)
5. [缓存单元模型与规则反推](#5-缓存单元模型与规则反推)
6. [差异诊断：从“字节”回到“前缀”](#6-差异诊断从字节回到前缀)
7. [优化器：前缀保持，语义安全](#7-优化器前缀保持语义安全)
8. [观测、数据模型与 API](#8-观测数据模型与-api)
9. [并发、一致性与流式](#9-并发一致性与流式)
10. [验证方法](#10-验证方法)
11. [实现状态与路线](#11-实现状态与路线)
12. [参考](#12-参考)

---

## 1. 一句话与边界

Chiral-Recall 是一个 LLM API 反向代理。它把上游响应里的缓存计费字段作为**唯一事实来源**，在本地重建“哪些 prompt 前缀已经被缓存”，解释每次请求为什么命中或未命中，并在语义安全的边界内做前缀保持优化。

三条边界：

- **不改语义**：默认只观测、不修改请求。优化器必须显式开启，且只做可证明不改变对话语义的变换。
- **不持有密钥**：`Authorization` / `x-api-key` 原样透传。
- **不假装精确**：本地预测标为 `predicted`；上游 usage 标为 `actual`。两者冲突时，以 actual 为准，并记录预测误差。

这个项目不是“通用 HTTP diff 工具”，也不是“训练一个小模型来理解你的项目”。它只回答一个问题：

> 这一次请求的 prompt 前缀，为什么没有复用上一次已经缓存的那一段？

---

## 2. Provider 缓存模型

不同 provider 的缓存机制不同，不能用一套“字节 LCP”硬套。下表是适配层的设计基线。

| Provider | 缓存单位 | 命中条件 | 命中字段 | 备注 |
|---|---|---|---|---|
| DeepSeek | 缓存前缀单元（cache prefix unit） | 当前 prompt **完整包含**一个已持久化的单元 | `prompt_cache_hit_tokens` / `prompt_cache_miss_tokens` | 自动开启；best-effort；单元有持久化时机 |
| OpenAI | cache breakpoint 之间的前缀 | 最长的、已写入的、匹配的 breakpoint 前缀 | `prompt_tokens_details.cached_tokens`（5.6+ 另有 `cache_write_tokens`） | 首 1,024 token 必须逐字节相同；≤5.5 命中数按 128 token 取整，5.6+ 精确；`prompt_cache_key` 只影响路由 |
| Anthropic | `cache_control` 标记的可缓存前缀 | 标记之前的累计前缀 ≥ 该模型最小值 | 读取 `cache_read_input_tokens`；写入 `cache_creation_input_tokens` | 最小长度**按模型** 512 / 1,024 / 2,048 / 4,096；最多 4 个 checkpoint；5 分钟 / 1 小时 TTL |
| OpenAI-compatible（Moonshot、Qwen、GLM、OpenRouter、vLLM…） | 由上游实现决定 | 以 usage 为准 | 通常是 `cached_tokens` 或 `prompt_cache_hit_tokens` | 适配层做字段归一化，不假设具体规则 |

### 2.1 DeepSeek（主目标）

DeepSeek 的 Context Caching 是自动的、磁盘上的、best-effort 的。官方文档的关键规则：

1. **缓存前缀单元**是独立、完整的单位。后续请求只有**完整匹配**某个单元，才算命中；不是“任意 LCP 都能命中”。
2. 单元在以下时机持久化：
   - 请求边界：用户输入结束位置、模型输出结束位置；
   - 公共前缀检测：多个请求共享一段前缀时，系统会把这段公共前缀持久化为独立单元；
   - 固定 token 间隔：长输入 / 长输出会按固定间隔切出单元。
3. 例：第一轮 `A+B`，第二轮 `A+B+C` 可以完整匹配 `A+B` 单元；第二轮 `A+C` 不能匹配 `A+B`，但系统会检测到公共前缀 `A` 并持久化；第三轮 `A+D` 可以命中 `A`。
4. usage 里返回 `prompt_cache_hit_tokens` 与 `prompt_cache_miss_tokens`。
5. 缓存构建需要数秒；不再使用时通常几小时到几天内清理。**不是 300 秒 TTL。**
6. 官方**没有公开**最小可缓存长度，也没有公开固定间隔的步长。所以规则表里 DeepSeek
   的这两个数字留空（0 = 未知），由反推层从真实 usage 给出上下界。填一个没出处的
   数字，会让预测器对一个不存在的最小长度设门。

因此，对 DeepSeek 来说：

- 本地模拟不能只用“当前请求与上一请求的 LCP 长度 ≥ 200 字节”判断命中；必须模拟**单元**。
- 追加型对话（`A+B` → `A+B+C`）天然命中上一轮的 `A+B` 单元；不需要优化器。
- 真正需要优化的是“前缀被中途改掉”的情况，例如 system 里注入时间戳、tools 顺序变化、历史消息被编辑。
- **不要向上游注入 `prompt_cache_key` 或 session id**：DeepSeek 不靠这个字段做缓存；多出来的字段没有收益，还可能被严格网关拒绝。

### 2.2 OpenAI

OpenAI 的缓存主体是 **cache breakpoint** 标记的前缀。请求可以显式放置 breakpoint，也可以让服务端隐式放置。命中时返回 `usage.prompt_tokens_details.cached_tokens`。

- 命中门槛是**两条同时满足**：prompt ≥ 1,024 token，且**前 1,024 token 逐字节相同**。第一个
  1,024 token 里差一个字符就是完全 miss（`cached_tokens` 为 0）。
- **128 token 取整只到 GPT-5.5**：≤5.5 的模型在首个 1,024 token 之后，命中数按 128 token
  递增取整；**GPT-5.6 及以后不再取整**，报的是精确命中数，并且额外报 `cache_write_tokens`。
  这条差异直接决定预测器要不要量化：对 5.6 还按 128 取整，会把精确值改成一个更小的假数。
- 保留时间：`in_memory`（默认）通常在最后一次使用后 5–10 分钟内清理、最迟 1 小时内清掉；
  `prompt_cache_retention: "24h"` 才是更长的窗口。所以“OpenAI 有固定 TTL”是错的，
  它是“典型 5–10 分钟、上限 1 小时”的 best-effort 清理。
- `prompt_cache_key` 是**路由 / 分区键**：同一组请求用同一个 key，有助于落到同一台缓存机器；它不是“缓存内容”本身，也不保证命中。官方建议同一 key 控制在约 15 RPM，高流量按稳定映射分区。
- GPT-5.6 及以后，路由自动化增强，`prompt_cache_key` 对缓存路由不再必需；但它仍可用于分账 / 隔离缓存探测。
- 对 OpenAI 兼容上游（Azure、xAI、OpenRouter、vLLM…），字段可能不同：xAI 的 `x-grok-conv-id` 与 `prompt_cache_key` 等价，body 优先。

### 2.3 Anthropic

Anthropic 的缓存是**显式**的：`cache_control` 标记可缓存前缀，TTL 为 5 分钟或 1 小时；命中返回 `cache_read_input_tokens`，写入返回 `cache_creation_input_tokens`。

- **最小长度是按模型给的，不是一个数**：官方原文是「Minimums currently range from
  512 to 4,096 tokens per cache checkpoint」。实际取值分三档：新一代（Sonnet 5.5 /
  Opus 5 / Haiku 5.5…）512；多数 4.x（Sonnet 5 / Sonnet 4.6 / Opus 4.8）1,024；
  长上下文档（Haiku 4.5、Opus 4.5–4.7）4,096；老 Haiku 3 / 3.5 是 2,048。
  把整个 Anthropic 一律当 1,024，会让 Haiku 4.5 的修复计划在 3,000 token 的前缀上
  承诺命中——而它其实什么都没写进缓存。
- **最小长度是“标记之前的累计前缀”**，不是两条 checkpoint 之间的距离。官方明确写了
  「There is no minimum number of tokens required between cache checkpoints」，所以
  两个 checkpoint 挨得很近也是合法的，只要每个 checkpoint 之前的总前缀够长。
- 标记加太早不会报错，只是**什么都不缓存**：`inference still succeeds, but your prefix isn't cached`。
  这正是修复计划要用 `blocker` 说明的场景。
- 最多 4 个 checkpoint；1 小时 TTL 的条目必须排在 5 分钟之前；TTL 每次命中都会重置。
- 写缓存的计价高于输入：5 分钟写入 1.25x、1 小时写入 2x，读命中打折。
- `metadata.user_id` 是滥用追踪标识，**不是缓存键**。把它说成“提升命中”是误导。
- 真正有价值的是 `diagnostics.previous_message_id`：把上一轮响应的 `msg_...` 传回去，响应会带 `diagnostics.cache_miss_reason`，由官方解释缓存前缀为什么没有复用。这是比本地模拟更可靠的事实。
- 对 Anthropic 的“session 身份”，最自然的上游载体是 `previous_message_id`，不是 `metadata.user_id`。

### 2.4 统一 usage 归一化

不同 provider 的字段必须归一化成同一组指标，才能比较和聚合：

| 归一化字段 | OpenAI | DeepSeek | Anthropic |
|---|---|---|---|
| `prompt_tokens` | `prompt_tokens` | `prompt_tokens` | `input_tokens + cache_read_input_tokens + cache_creation_input_tokens` |
| `cached_tokens` | `prompt_tokens_details.cached_tokens` | `prompt_cache_hit_tokens` | `cache_read_input_tokens` |
| `cache_write_tokens` | 无 | 无 | `cache_creation_input_tokens` |
| `output_tokens` | `completion_tokens` | `completion_tokens` | `output_tokens` |

> 注意：Anthropic 的 `input_tokens` 不含 cache read/write；OpenAI 的 `prompt_tokens` 含 cached。两者不能直接相加。

---

## 3. Prompt View：什么才算“变了”

### 3.1 定义

`PromptView` 是 provider 真正拿去组装 prompt 的逻辑结构：

```text
PromptView {
  provider, model,
  system,                      // Anthropic 顶层；OpenAI 可能是 system 消息
  messages[],                  // 有序；role + content（字符串或内容块）
  tools[],                     // 有序；name + schema + 其他定义字段
  tool_choice,
  cache_control,               // Anthropic
  response_format?,            // 是否进入 prompt 由 provider 决定
}
```

**不进入 PromptView 的东西**：

- 顶层 JSON key 的顺序；
- 字符串外的空白、缩进、换行；
- 等价的 JSON 转义（`\u4e2d` 与“中”）；
- `temperature`、`max_tokens`、`stream`、`top_p` 等采样 / 传输参数；
- HTTP header、query string、请求时间。

这些可以进入 `HttpView`（用于字节级证据），但**不能单独作为 cache miss 的原因**。主流 provider 都是解析 JSON 后组装 prompt；把顶层 key 顺序变化标成“miss 原因”会产生看似有用、实际误导的建议。

### 3.2 规范化与哈希

- `prompt_hash = HMAC-SHA256(salt, canonical(PromptView))`，用于身份 / 去重。
- `canonical` 保留消息顺序、工具顺序、内容字节；不做排序。
- **动态内容归一化只用于 session 身份**（时间戳、UUID、request-id 等替换为占位符），**绝不用于缓存命中模拟**：上游看到的是原始内容，归一化后的哈希不能代表 token 前缀。
- session id 使用 HMAC + 本地 salt，避免可预测哈希被用于跨用户缓存探测。

### 3.3 两个 diff 层

1. **`prompt_diff`**：结构化、逻辑层；决定“是否可能 miss、从哪里开始 miss”。主视图。
2. **`byte_diff`**：原始 JSON 字节 diff；证据层。只在需要定位转义 / 编码问题时展开。

任何“原因”结论必须来自 `prompt_diff`；`byte_diff` 只能解释“为什么字节不同”，不能单独解释“为什么缓存没命中”。

---

## 4. 请求前缀 DAG 与 Session 身份

### 4.1 为什么需要 DAG

旧的三阶段归属把“消息集合哈希”当作 session 判据，但缓存是**顺序敏感**的；而且正常对话每轮都会多一条 assistant 消息，集合哈希必然不匹配。结果是：长回复拆 session，短回复被误标 `dynamic_content`。

正确的模型是**请求前缀 DAG**：

- 每个请求是一个节点；
- 节点的 parent 是“它的 prompt 是当前 prompt 的**严格前缀**”的最近节点；
- session 是从根到叶的路径；
- 分支 = 同一前缀下出现不同后缀（regenerate、换问题、并行子 agent）。

### 4.2 节点与边

```text
Node {
  request_id,          // HMAC(canonical PromptView)
  session_id,          // 根节点 id（稳定）
  parent_id,           // 最长前缀父节点；无则为 null
  branch_id,           // 分叉标识
  turn_number,         // 从根到该节点的深度
  prompt_hash,
  prompt_tokens,       // 来自响应 usage，若未知则 null
  created_at,
}
```

Parent 选择顺序：

1. **Append-only 精确匹配**：当前 `messages` 的前 N 条与候选节点逐条相等，且 system/model 相等；取 turn 最大者。
2. **最长公共 prompt 前缀**：按 `PromptView` 的规范字节 / token 前缀匹配；超过最小单元长度才认为同会话。
3. **客户端 alias**：如果客户端提供了稳定 ID，且它的历史前缀与当前兼容，可以把它作为 alias；**不直接用客户端 ID 当 session id**。
4. 都不满足 → 新根节点（新 session）。

### 4.3 Session ID

- 根节点 ID 即 session id：`cr_s_<base32(HMAC(salt, canonical_root_prompt)[:16])>`。
- 后续轮次继承根 ID；不因 prefix 变化而改变。
- `prefix_id` 是当前节点 prompt 的哈希，用于定位“从哪一轮开始分叉”。
- `client_session_id` 只作为 alias / 质量标记：`absent | valid | unstable | conflict | fake`。

已实现：

- 从 `X-Chiral-Session-Id`（客户端可回传代理返回的 session id）、`X-Chiral-Client-Session`、`X-Client-Session-Id`、`X-Conversation-Id` 读取 alias；只存 `SHA-256(domain || alias)`，不落原文、不发给上游。
- attribution 命中 alias 时先尝试**只追加**地挂回该 session（不信任 alias 直接改归属）；挂回失败才走正常 DAG。
- 质量判定：无 alias = `absent`；同一 session 出现多个 alias = `unstable`；alias 已属于别的 session 且当前请求与它不兼容 = `conflict`；同一 alias 累计 ≥3 次冲突 = `fake`。
- alias 的作用是缓解 radix TTL 过期后的 session 拆分，**不是**缓存命中判据。

### 4.4 三阶段 / n-gram 的定位

n-gram 相似度仍然有用，但只用于：

- 前缀完全断裂后，判断“这是不是同一个对话的编辑版本”；
- 作为 UI 的“可能相关会话”提示。

它**不能**作为缓存命中判据，也不能覆盖真正的 diff 类型。旧实现里 `diffType = "dynamic_content"` 会覆盖真实 diff，这是错误的；新实现只把 n-gram 结果放在 `session_confidence` 字段。

### 4.5 并发

- 每个 session 一把锁；节点创建、turn 编号、unit 持久化在同一临界区。
- `turn_number` 来自 DAG 深度，不是全局计数器；并行 tool call 不会撞号。
- SQLite 使用 WAL + busy timeout；backfill 失败要记录并重试，不能吞。

### 4.6 上游身份传播（provider-specific）

“session id”不是一个跨 provider 通用的字段。代理只在对应 provider 有真实机制时传播；没有机制时，session id 只用于本地观测。

| Provider | 字段 / 头 | 真实作用 | 策略 |
|---|---|---|---|
| DeepSeek | 无 | 纯前缀单元缓存，不认 session id / prompt_cache_key | **不注入**；session id 只用于本地 |
| OpenAI-compatible（OpenAI、Azure、OpenRouter、vLLM…） | `prompt_cache_key` | 缓存路由 / 分区；不是命中保证 | 缺省时填；稳定会话级；不要每请求换 |
| xAI | `x-grok-conv-id` 头或 `prompt_cache_key` | 与 prompt_cache_key 等价，body 优先 | 可选；二选一即可 |
| Anthropic | `diagnostics.previous_message_id` | 官方返回 `cache_miss_reason` | 强烈建议；保存上一条 `msg_...`，同分支才注入 |
| Anthropic | `metadata.user_id` | 滥用追踪，不是缓存键 | 仅缺省时填；不要承诺提升命中 |
| 任意 | `X-Chiral-Session-Id` | 可观测 / 客户端复用 | 响应头返回；请求头可回传 |

实现状态：

- 上游身份族由 `UPSTREAM_PROVIDER`（`auto|deepseek|openai|xai|anthropic`）或 `UPSTREAM_URL` host 自动判定；无法识别时**不注入**，避免严格网关拒绝未知字段。
- OpenAI-compatible：仅在 body 缺失 `prompt_cache_key` 时填入本地 session id（内容哈希），客户端已有值一律保留。
- xAI：仅在既无 `x-grok-conv-id` 头也无 `prompt_cache_key` 时填头。
- Anthropic：仅当 DAG parent 与本请求**同分支**且父 turn 已保存 response id 时，填 `diagnostics.previous_message_id`；regenerate 不跨分支注入。
- DeepSeek：不注入任何身份字段。
- 所有诊断响应返回 `X-Chiral-Session-Id`；turn 落库 `identity_injection` 与 `response_id`，便于核对“注入是否真的发生”。
- 仍待补：客户端 ID 的 alias / 质量标记（`absent|valid|unstable|fake|conflict`）。

规则：

- 只发送 **HMAC(salt, session_id)** 的短形式，不发送原始客户端 ID；客户端 ID 只作为 alias / 质量标记。
- `prompt_cache_key` 默认只在缺失时填（`fill`）；客户端已有稳定值时保留。只有发现它“每请求都变 / 与同一前缀冲突”时才在显式配置下替换。
- DeepSeek 请求不要加任何身份字段；多出来的字段对缓存没有收益。
- Anthropic 的 `previous_message_id` 必须属于同一条分支；客户端 regenerate / 重试时不要跨分支注入。

---

## 5. 缓存单元模型与规则反推

这是整个项目的核心。没有 tokenizer 时，模型是**近似**的；有 tokenizer 时，模型是**精确**的。两种模式都保留，UI 必须区分。

### 5.1 单元定义

```text
CacheUnit {
  unit_id,
  session_id,
  kind: request_end | output_end | common_prefix | fixed_interval,
  token_len,          // 单元 token 长度（精确或估计）
  bytes,              // 单元的规范 prompt 字节（前 token_len 对应的字节；近似模式存完整前缀）
  created_at,
  expires_at,
  confidence: exact | anchored | approximate,
}
```

- `request_end`：一次成功请求的完整 prompt（用户输入结束位置）。长度 = 响应的 `prompt_tokens`，置信度 `exact`。
- `output_end`：prompt + 模型输出。实现取当前 prompt 中**最后一条 assistant 消息结束处**为字节边界；只有当前 prompt 以父 prompt 为前缀（append-only）时才记录，长度锚定为 `父 prompt_tokens + 父 completion_tokens`，置信度 `anchored`。客户端把 assistant 消息重新拼回时可能重新 token 化，所以不标 `exact`。
- `common_prefix`：两个请求的公共前缀。DeepSeek 在 `A+B` / `A+C` 之后会持久化 `A`，对应这个类型。本地门槛是 256 **字节**（`SetMinCommonBytes`），不是某个 token 最小值——DeepSeek 的最小可缓存长度官方没公开，拿一个编出来的 token 数当门槛，等于用猜测筛掉真实的公共前缀。
- `fixed_interval`：把 prompt 从起始方向按固定 token 间隔切成单元（只取前 `max` 个边界；尾部边界已被精确的 `request_end` 覆盖）。provider 未公开 block size，所以默认关闭，由 `UNIT_INTERVAL_TOKENS` 显式开启，置信度 `approximate`；校准接口用实际命中 token 的整除比例给出 `suggested_block`。

### 5.2 命中判定

对当前请求的 prompt token 序列 `P`：

```text
matched = { u in units : u.expires_at > now
                       and len(u) <= len(P)
                       and P[0:len(u)] == u.tokens }
hit_tokens = max(len(u) for u in matched)   // 最长匹配单元
miss_tokens = prompt_tokens - hit_tokens
```

- 单元是前缀，最长的匹配单元包含所有更短的匹配；所以取 `max`，不是求和。
- 若没有任何单元匹配，`hit_tokens = 0`。
- 预测结果标 `predicted`；与响应里的 `prompt_cache_hit_tokens` 对比，记录误差。
- **门控**：命中先过规则表——低于 provider 最小可缓存长度的匹配直接判 0（它不可能被
  缓存过）；需要取整的 provider 再把估算值按 block 量化。
- **量化只对会取整的 provider 生效**（`exact_hits = false`）：Anthropic 存的是被标记的
  整段、DeepSeek 存的是完整单元、GPT-5.6+ 报精确值，对它们做整除取整只会把一个对的
  估算改错。

### 5.2.1 量化的正确形状

OpenAI 的规则是「首个 1,024 token 之后按 128 token 递增」：

```text
hit = 1,024 + floor((estimate - 1,024) / 128) * 128    // estimate >= 1,024
```

而不是 `floor(estimate / 128) * 128`。两者的差别在边界上很扎眼：估算 1,150 时，
正确值 1,024，朴素取整给 1,024（碰巧对）；估算 1,151 时正确值仍是 1,024，朴素取整
给 1,152——凭空造出了最小长度以下的粒度。OpenAI 文档也解释了为什么是 1,024 而不是
0：前 1,024 token 不是“按 block 命中”，而是要么全命中、要么完全不命中。

### 5.3 Token 化模式

| 模式 | 输入 | 精度 | 用途 |
|---|---|---|---|
| `exact` | provider tokenizer | 精确 token 边界 | 生产级预测；需要适配器 |
| `anchored` | 响应 `prompt_tokens` + 字节公共前缀比例 | ± 几 % | 无 tokenizer 时的默认 |
| `approximate` | 字节 / 4 或字符估算 | 低 | 只用于展示“大致位置” |

**anchored 模式**的做法：

1. 用上一次响应的 `prompt_tokens` 作为该请求 prompt 的 token 长度锚点。
2. 计算当前 prompt 与单元 bytes 的**字节公共前缀** `b`。
3. 估计 `unit_tokens ≈ round(unit_token_len * b / len(unit_bytes))`，并标记误差范围。
4. 只用它判断“是否很可能命中”，不用于计费。

### 5.4 单元持久化与 TTL

- 单元只在**成功响应**之后创建；请求失败 / 4xx 不创建。
- DeepSeek 缓存构建需要数秒：刚返回的单元在下一请求立刻到达时可能还没持久化；模型要有 `persist_delay`（例如 2–10 秒）并把这段时间内的预测标为 `uncertain`。
- TTL 按 provider：
  - DeepSeek：小时到天（配置，默认 6 小时；不保证）。
  - OpenAI：`in_memory` 默认最后一次使用后典型 5–10 分钟清理、最迟 1 小时内清掉；
    `prompt_cache_retention: "24h"` 才是长窗口。没有“固定 TTL”这回事，本地只能记作
    自动 / best-effort。
  - Anthropic：5 分钟或 1 小时。
- 过期单元不删除历史，只标记 `expired`；重新命中时复活。

### 5.5 为什么不能只用 LCP

旧实现 `simulatedHit = LCP >= 200 bytes` 有三个错误：

1. **长度阈值错**：200 字节不是任何 provider 的最小缓存长度。
2. **匹配对象错**：LCP 是“任意公共前缀”，而 DeepSeek 要求“完整匹配缓存单元”。
3. **时序错**：在 `Insert` 之后算 LCP，会匹配到自己；必须先算预测，再插入。

新模型必须回答“匹配了哪个单元、这个单元是否已持久化、是否过期”，而不是“公共前缀有多长”。

### 5.6 校准

每次响应后把 `predicted_hit_tokens` 与实际 `prompt_cache_hit_tokens` 一起落库，并记录**命中的是哪种单元**（`predicted_unit_kind`）。`GET /api/sessions/{id}/calibration` 聚合：

```text
coverage      = 有 usage 的 turn 数 / 总 turn 数
actual_hit_rate / predicted_hit_rate = 命中 token / prompt token
mean_abs_error_tokens = mean(|predicted - actual|)
bias_tokens           = mean(predicted - actual)
hit_accuracy          = (predicted > 0) == (actual > 0) 的比例
by_kind               = 按单元类型分别统计 over / under / exact
block_alignment       = actual 命中 token 能被 16/32/64/…/1024 整除的比例
suggested_block       = 观测到 ≥5 次命中且整除比例 ≥80% 时的候选 block size
```

同时返回 `hints`：覆盖率不足、预测长期偏高/偏低、命中判定不一致时给出直白说明。界面必须显示“这些是 predicted，usage 才是事实”；偏差大时明确写“本地预测不可信”。

`suggested_block` 只用来决定是否开启 `UNIT_INTERVAL_TOKENS`，不能反过来修改历史 turn。

### 5.7 反向推断：从 usage 反推分区规则

前六节假定你**知道** provider 的规则。实际部署里更常见的是：只拿到一个
OpenAI-compatible 网关地址，不知道它背的是谁、block 多大、最小可缓存多长。

反推层（`internal/reverse`）只做一件事：把 provider 自己报的数字变成规则，且
**每个数字都带区间和出处**，绝不猜。

| 反推量 | 证据 | 结论形式 |
|---|---|---|
| block 粒度 | 只有会取整的 provider 有 block；其命中 token 必须被真实 block 整除 | `exact_hits` 标记“不适用”；否则 `block_upper_tokens` + `block_divisors`（能同时整除的候选全列出来） |
| 最小可缓存长度 | 最小命中 token 是上界；稳定前缀却 miss 的长度是下界 | `min_cache_tokens_upper` / `_lower` |
| TTL | 稳定前缀在 gap G 仍命中 ⇒ TTL ≥ G；同前缀在 gap G miss ⇒ TTL < G | `ttl_lower_seconds` / `ttl_upper_seconds` + `ttl_reason` |
| 稳定前缀 | 所有观测 prompt 的**字节**公共前缀 | `stable_prefix_bytes`（量出来的，不是估出来的） |
| 分词率 | 任一有命中且有 prompt 的 turn：prompt_tokens / 字节数 | `tokens_per_byte` |

几条硬规则：

- **先问 provider 会不会取整**：只有“按 block 取整”的缓存才配谈 block。Anthropic 的
  标记缓存存的是被标记的那一整段，DeepSeek 存的是完整单元，两者报的都是**精确**长度；
  GPT-5.6 起 OpenAI 也不再取整。对这类 provider 扫整除关系是算术巧合，反推直接标
  `exact_hits: true` 并跳过 divisor 扫描，置信度也不再等 block 被钉死。
- **命中数互斥即无解**：若观测到的命中数找不到任何已知 stride 能同时整除，返回
  “未知”，不给近似值。
- **候选多于一个要说出来**：1024/2048 两个命中同时被 1024 和 128 整除，就只能说
  “block 是 1024 或它更细的约数”，不能拍板。
- **命中数少就降置信度**：< 3 个命中、或（对会取整的 provider）block 仍有多个候选，
  置信度停在 `low`。
- **规则表只记有出处的值**：`internal/cacherule` 里每个数字标 `declared` /
  `documented` / `inferred`；反推得到的值覆盖文档值，文档值填补反推还没覆盖的部分。
  但 `exact_hits` 的 provider 不接受"反推出来的 block"——把算术巧合写回规则表，
  等于用观测数据伪造 provider 的语义。
- **模型行按最长前缀匹配**：`claude-sonnet-5-5`（512）必须压过 `claude-sonnet-5`
  （1,024），两者都压过 `*`。新增一行更精确的模型不必挪动旧行的位置。
- **模型名优先于适配器名**：DeepSeek 模型走的是 OpenAI-compatible 路径，适配器说
  `openai`，缓存行为却是 prefix-unit；按适配器套 breakpoint 规则会得出完全相反的结论。

### 5.8 修复计划：先出计划，再谈改写

反推给出“分区长什么样”，修复层（`internal/repair`）回答“那我该怎么改”。
两者都只读：`GET /api/turns/{id}/repair-plan` 返回计划，不改请求、不发上游。

按 provider 族决定动作集合：

| 族 | 首要动作 | 语义风险 | 说明 |
|---|---|---|---|
| `explicit`（Anthropic） | 在稳定前缀末尾放 / 移动 `cache_control` | none | 标记只影响缓存，不改 prompt 文本 |
| `breakpoint`（OpenAI / xAI） | 保持前缀字节稳定 + 路由键不变 | none | 前缀已经是命中条件，能改的只有“别动它” |
| `prefix_unit`（DeepSeek） | 保留共享前缀，把变化作为新尾部追加 | medium | 模型会看到不同的文本，必须显式标注 |
| `unknown` | 保持前缀稳定 | none | 没有规则就不承诺 |

计划的三个字段是它可以被采信的原因：

- `expected_recovered_tokens`：按稳定前缀 token 数减去已有命中，**封顶在 wasted
  tokens**；
- `blocker`：稳定前缀低于 provider 最小可缓存长度时，计划直接写“标记在那里什么都
  不会缓存”，并把可回收 token 归零，而不是画一个大饼；
- `semantic_risk`：`none`（不改 prompt 文本）/`low`（只改顺序）/`medium`（模型读到
  不同内容）。S3 那类“改写历史消息”的动作不会被计划出来。

另外两条不做的事：

- 计划不会把 `cache_control` 标在会漂移的尾部（每轮都变的消息会让每次写都是新前缀）；
- 计划不会建议增加标记来换命中：写缓存有溢价（Anthropic 约 1.25x 输入价，1h TTL 约
  2x），标记只在前缀被复用时才划算，这条会写进 `notes`。

---

## 6. 差异诊断：从“字节”回到“前缀”

### 6.1 结构化 diff

`prompt_diff` 输出：

```text
PromptDiff {
  kind: append_only | suffix_changed | mid_history_changed |
        system_changed | tools_changed | model_changed |
        cache_control_changed | dynamic_content | http_only | provider_side,
  first_divergence: {
    path: "messages[3].content" | "tools[2].function.parameters" | "system",
    message_index?, tool_index?,
    char_offset, estimated_token_offset,
    old, new
  },
  changes: [...]
}
```

### 6.2 分类表

| 类型 | 判定 | 是否可能造成 miss | 建议 |
|---|---|---|---|
| `append_only` | 旧消息逐条不变，只在尾部新增 | 否（应命中上一单元） | 什么都不做 |
| `suffix_changed` | 只有最后一条 / 尾部消息变化 | 是，命中到上一单元为止 | 保留前缀，尾部追加 |
| `mid_history_changed` | 中间消息内容 / 顺序变化 | 是，从该点起全 miss | 修客户端；不要自动重写 |
| `system_changed` | system 文本变化 | 是，通常全 miss | 把动态内容移出 system |
| `tools_changed` | 工具定义 / 顺序变化 | 是，从 tools 开始 miss | 固定 tools 顺序与定义 |
| `model_changed` | model 变化 | 是（不同缓存域） | 不要在同一会话切模型 |
| `cache_control_changed` | Anthropic breakpoint 变化 | 是 | 稳定 breakpoint |
| `dynamic_content` | 变化叶子含时间戳 / UUID / session id | 是（真实前缀变化） | 移出前缀，或接受 |
| `http_only` | 只有顶层 key 顺序 / 空白 / 转义变化 | **否** | 不要展示为 miss 原因 |
| `provider_side` | 无 prompt 变化但 actual miss | 是（TTL / 单元未持久化 / 路由 / best-effort） | 标注 provider 侧原因，不要甩锅给用户 |

### 6.3 最早分歧

缓存是前缀匹配，所以**最早**的 prompt-visible 变化决定 miss 起点；后面的变化可能是“陪跑”。原因排序必须按 `first_divergence` 的位置，而不是按 diff 行数或“哪个字段看起来更严重”。

对比对象必须是**客户端实际看到的上一条请求**（turn N-1），而不是 DAG parent：parent 按定义是当前 prompt 的严格前缀，拿它做 diff 结果永远是 `append_only`，会把“改写最后一条消息”错判成“只追加”。只有 turn N-1 缺失（分支跳号）时才回退到 DAG parent。

如果 `prompt_diff` 为空但 actual miss：

- 检查单元是否过期 / 未持久化 / persist_delay；
- 检查 provider 是否按 machine / user / key 隔离；
- 检查 `prompt_cache_key` 是否变化（OpenAI 路由）；
- 标 `provider_side`，并保留 actual usage 作为唯一结论。

落地方式：

- 每个 turn 落库 `prompt_diff_kind`、`cache_reason`、`provider_cache_miss_reason`（上游 diagnostics 有就保留原文）；
- 判定顺序：没有 usage → `no_usage`；actual 命中 → `hit` / `partial_hit`（以 usage 为准，优先于任何 diff）；首轮 → `first_turn`；无 prompt 变化（`identical` / `http_only` / `append_only`）→ `provider_side`；其余按 prompt diff 类型；
- `GET /api/sessions/{id}/causes` 按 `(reason, prompt_diff_kind)` 聚合 turn 数与 wasted tokens（`prompt_tokens - cached_tokens`）；首轮和无 usage 的 turn 不计入 wasted；
- Dashboard 的 Causes Tab 按 wasted tokens 排序；turn 卡片直接显示单轮原因，悬停可看 prompt diff 与 provider 自述原因。

### 6.4 字节级证据

`byte_diff` 仍然保留：

- 定位 JSON 转义、编码、BOM、换行差异；
- 展示“第 N 个字节”给需要的人；
- **不参与原因分类**，除非 provider 明确按原始字节缓存（少数自建网关）。

---

## 7. 优化器：前缀保持，语义安全

### 7.1 目标

让当前请求**完整包含**一个已持久化的缓存单元，同时不改变模型看到的语义。注意：不是“让字节更像”，而是“让 token 前缀包含单元”。

### 7.2 安全等级

| 等级 | 操作 | 默认 | 语义风险 |
|---|---|---|---|
| **S0** | 什么都不做 | 是 | 无 |
| **S1** | 按 baseline 的 tools 顺序 / 结构重排 | 可配置 | 低（tool 顺序可能影响模型行为） |
| **S2** | baseline 前缀 + 追加新的尾部消息 | 显式开启 | 中（模型会看到旧上下文 + 新问题） |
| **S3** | 改写历史消息 / 把变化内容插到前缀 | 禁止自动 | 高（破坏 tool 调用配对、重复内容） |

### 7.3 S2 的正确形式

如果当前请求是 `A+B+C'`，而 `A+B` 是已命中单元：

- 保留 `A+B` 的完整消息；
- 把 `C'` 作为**新的尾部 user 消息**追加；
- 不要让 `C'` 替换 `C` 后仍声称前缀是 `A+B`（那会破坏单元）；
- 明确告诉用户：模型看到的是 `A+B+C'`，不是原来的 `A+B+C`；在需要严格语义时不要开启。

如果变化在中间（`A+B'+C`），S2 也不能假装前缀没变；只能：

- 保留 `A`（如果 `A` 是单元），把 `B'+C` 追加到后面；或
- 不优化，提示用户修复上游。

### 7.4 前置条件

- baseline 必须是**actual hit** 的请求，不是 predicted；
- baseline 的单元必须未过期、已持久化；
- 当前请求与 baseline 的 `system` / `model` 必须相同；
- tool call / tool result 必须成对保留；
- 输出必须带 diff 预览和“语义已改变”标记；
- 默认关闭。

实现方式：

- baseline = 当前 turn 之前**最近一个 actual hit** 的请求；predicted hit 不能当 baseline；
- baseline 的 age 必须小于 `UNIT_TTL_SECONDS`，否则拒绝并给出 `baseline unit expired`；
- baseline 的 `system` / `model` / tool 集合 / `tool_choice` 由优化器再次校验，不匹配就不改写；
- persist_delay 不做硬门槛（usage 无法证明单元已落盘），在预览里展示 baseline 年龄供判断；
- `GET /api/turns/{id}/optimizer-preview?mode=s1|s2` 返回 what-if 结果、prompt diff 与 byte diff，Dashboard `Optimizer` Tab 可直接查看；**预览不会向上游发送任何请求**。

### 7.5 旧实现的问题

旧 `appendChangedMessages` 用 baseline 的消息前缀 + 把“不同的消息”追加到末尾。它有三个问题：

1. 可能重复同一条消息；
2. 可能把 assistant tool_use 与 tool result 拆开；
3. 可能让模型看到“旧内容 + 新内容”的重复上下文。

新实现不允许默认开启这种变换；S2 必须按“消息对”重组，并通过 tool 配对校验。

---

## 8. 观测、数据模型与 API

### 8.1 表

```text
sessions(id, root_request_id, provider, model,
         client_session_id, client_quality,
         created_at, last_seen,
         turn_count, cache_hits, cache_misses, cache_unknown,
         prompt_tokens, cached_tokens, cache_write_tokens, output_tokens)

requests(request_id, session_id, parent_id, branch_id, turn_number,
         prompt_hash, prompt_tokens, created_at)

turns(turn_id, request_id, response_id, status,
      prompt_tokens, cached_tokens, cache_write_tokens, output_tokens,
      cache_hit, predicted_hit_tokens, diff_kind, cache_miss_reason,
      latency_ms, created_at)

cache_units(unit_id, session_id, kind, token_len, bytes,
            created_at, expires_at, confidence)

provider_events(id, request_id, provider, kind, payload, created_at)
```

### 8.2 指标

- `actual_cache_ratio = cached_tokens / prompt_tokens`（unknown 时 null）；
- `predicted_cache_ratio`；
- `prediction_error`；
- `wasted_tokens = prompt_tokens - cached_tokens`；
- `cost_saved` / `cost_wasted`（价格表可配置）；
- `session_fragmentation`：一个真实对话被拆成多个 session 的比例；
- `cause_ranking`：按最早分歧聚合。

### 8.3 API

- `GET /api/sessions?limit=&offset=`：分页（已实现 limit/offset/total；筛选在 Dashboard 本地完成）；
- `GET /api/sessions/{id}`：session + turns + unit 摘要；
- `GET /api/turns/{id}`：usage、prompt_diff、byte_diff、cache units；
- `GET /api/turns/{id}/diff?mode=prompt|bytes|optimized`；
- `GET /api/sessions/{id}/calibration`：预测 vs actual 校准（已实现）；
- `GET /api/sessions/{id}/causes`：成因排名与 wasted tokens（已实现）；
- `GET /api/sessions/{id}/cache-rule`：规则表 + 反推结果（已实现）；
- `GET /api/turns/{id}/repair-plan`：修复计划（已实现，只读）；
- `GET /api/sessions/{id}/cost`：按配置价格估算 actual / full / saved / wasted（已实现）；
- `GET /api/turns/{id}/optimizer-preview?mode=s1|s2`：优化 what-if 预览（已实现）；
- `GET /api/units?session_id=`：单元时间线；
- `GET /api/stats/overview`：聚合；
- `GET /api/events?session_id=`：SSE 实时 tail（已实现，EventHub + 15s 心跳）。

所有 `200` 的 diff 接口在“无 diff”时返回 JSON `null`，不返回 `{diff:null,message}` 这种混合 envelope；前端按 nullable 处理。

### 8.4 Dashboard 原则

- 先回答“为什么 miss”，再回答“差了多少字节”；
- 每个 turn 显示：actual hit ratio、predicted、first divergence、cause、cost；
- `unknown` 显示为灰色，不要伪装成 MISS；
- 原始 ANSI 不直接渲染；后端返回结构化 hunks；
- 预测与实际不一致时，显示误差，不隐藏。

---

## 9. 并发、一致性与流式

- **Attribution**：per-session mutex；DAG 节点创建原子；turn number 来自深度。
- **Radix / prompt index**：读写锁；RemoveExpired 与 Insert 互斥。
- **SQLite**：WAL + busy_timeout；单写连接；backfill 失败记录并重试。
- **Streaming**：
  - 用请求体的 `stream` 字段 + `Accept` 判定，不用字符串 `"stream: true"` 猜测；
  - 透传上游状态码 / headers；
  - 逐块 flush；
  - 解析 OpenAI final usage chunk、Anthropic `message_start` / `message_delta`、DeepSeek final usage；
  - usage 未到达时 turn 状态为 `pending` / `unknown`，不要先写 MISS；
  - 流式结束后再计算 diff / 聚合。
- **幂等**：同一 request_id 重试不重复创建节点 / unit；backfill 可重入。

---

## 10. 验证方法

### 10.1 Golden replay

录制真实客户端（DeepSeek 官方 SDK、Claude Code、Codex、Cline、Aider）的请求 / 响应（脱敏），回放代理，断言：

- 一个真实对话 → 一个 session、N 个 turn；
- append-only 轮次不出现 `dynamic_content`；
- `A+B` → `A+B+C` 预测命中上一单元；
- `A+B` → `A+C` 不命中 `A+B`；两次后公共前缀 `A` 可被 `A+D` 命中；
- streaming / non-streaming 的 usage 结果一致；
- 顶层 key 重排 / 空白变化 → `http_only`，不进入 cause ranking；
- system 时间戳变化 → `dynamic_content` + 真实 miss；
- 优化器关闭时，转发字节与客户端请求一致（除代理必要的 header / framing）；
- 命中数找不到公共约数时，反推返回“未知 block”，不返回近似值；
- 稳定前缀低于 provider 最小长度时，修复计划给出 blocker 且可回收 token 为 0；
- `repair-plan` 对不存在的 turn 返回 404，而不是一份看起来健康的空计划。

### 10.2 指标目标（不是当前结果）

- append-only 会话碎片率：0；
- predicted vs actual 的 hit-token 误差：目标 < 5%（按 provider 校准后）；
- 误判原因率：目标 < 1%（以 actual miss + prompt_diff 为金标）；
- 代理额外延迟：p50 < 5ms（不含上游）；
- 关掉优化器时，语义零改变。

### 10.3 反例测试

- 在 `Insert` 之后算 LCP → 恒真；必须有回归测试防止。
- 两个不同对话共享 system + 第一问 → 不能被硬合并。
- 并行 tool call → turn number 不撞、blob 不覆盖。
- SSE 没有 usage → `unknown`，不是 MISS。

---

## 11. 实现状态与路线

| 能力 | 状态 |
|---|---|
| OpenAI-compatible `/v1/chat/completions` 诊断 | 已实现 |
| 全路径 passthrough（`/v1/models`、`/v1/responses`、count_tokens…） | 已实现 |
| 流式转发 + DeepSeek / OpenAI / Anthropic usage 解析 | 已实现 |
| session 命中统计落库、unknown 计数 | 已实现 |
| append-only 会话归属 fast path | 已实现（临时） |
| 请求前缀 DAG / 分支 | 已实现（基础版） |
| 缓存单元模型（request_end / output_end / common_prefix / fixed_interval） | 已实现；fixed_interval 默认关闭，按校准建议开启 |
| predicted vs actual 校准 | 已实现聚合 API + Dashboard 校准条；记录预测单元类型、MAE、bias、block 对齐 |
| prompt-visible diff / 最早分歧 | 已实现 API（`/api/turns/{id}/prompt-diff`）+ Dashboard `Prompt` Tab |
| 成因分类与排名 | 已实现：turn 级 `cache_reason` + provider diagnostics；`/api/sessions/{id}/causes` 聚合 wasted tokens |
| 成本换算 | 已实现：部署方配置 `PRICE_*` 后，`/api/sessions/{id}/cost` 与 Dashboard `Cost` Tab 给出 approximate actual / saved / wasted |
| 轮次级实时推送 | 已实现：EventHub + `GET /api/events` SSE；Dashboard `Live` 推送新 turn 并刷新会话/校准/成因/成本 |
| 安全优化器（S0–S2） | 已实现；默认 off，S2 显式开启且会改变语义；baseline TTL 校验与 what-if 预览已实现 |
| 三层身份（session / prefix / client） | 上游传播 + client alias 重挂载与质量标记（valid / unstable / conflict / fake）均已实现 |
| 缓存规则反推 | 已实现：`internal/cacherule` 规则表 + `internal/reverse` 反推（block 区间、最小长度上下界、TTL 区间、稳定前缀、分词率），带 evidence/warnings；`/api/sessions/{id}/cache-rule` 与 calibration 响应 |
| 修复计划器 | 已实现：`internal/repair` 按 provider 族出计划（动作 / 语义风险 / 可回收 token / blocker），`/api/turns/{id}/repair-plan`；只出计划不改请求 |
| Dashboard 重写 | 已重写：会话/KPI/轮次 + Raw / Prompt / Optimizer / Causes / Calibration 视图 |

路线：

1. **兼容层**：OpenAI-compatible 路由 / 流式 / usage / passthrough / append-only / 统计。
2. **算法层**：PromptView、请求 DAG、DeepSeek 四种缓存单元、校准聚合（已落地；`fixed_interval` 需显式开启）。
3. **诊断层**：prompt_diff、最早分歧、cause ranking、成本换算、轮次级 SSE 推送均已实现（API + Dashboard Causes/Cost Tabs + Live）。
4. **优化层**：S0–S2、baseline/unit TTL 校验、what-if 预览（API + Optimizer Tab）已实现；S3 明确不做。
5. **UI**：已重写 Dashboard（原因 → 证据 → 成本）；后续补成本换算与实时刷新。

明确的 non-goals：

- 不再把“顶层 JSON key 顺序 / 空白”当作 cache miss 原因；
- 不再用“LCP ≥ 200 字节”判断命中；
- 不再把 `metadata.user_id` 说成缓存键；
- 不在没有 tokenizer 的情况下声称精确 token 级预测；
- 不默认开启会改变语义的优化。

---

## 12. 参考

- DeepSeek Context Caching: <https://api-docs.deepseek.com/guides/kv_cache>
- DeepSeek Chat Completions: <https://api-docs.deepseek.com/api/create-chat-completion>
- OpenAI Prompt caching: <https://developers.openai.com/api/docs/guides/prompt-caching>
- xAI Prompt caching: <https://docs.grok.com/developers/advanced-api-usage/prompt-caching/maximizing-cache-hits>
- Anthropic Messages (metadata / diagnostics): <https://platform.claude.com/docs/en/api/messages/create>
