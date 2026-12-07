# Dashboard 使用指南

> **状态**：界面已重写（Vue 3）。数据来自代理本地记录；缓存是否命中的事实以响应 usage 为准。
> **日期**：2026-12-07
> **读者**：想用 Dashboard 排查“为什么没命中 / 命中了多少”的人

## 布局

浏览器打开 `http://localhost:9881/dashboard`。

![会话视图](images/02-dashboard-session.png)

- **左侧栏**：品牌、搜索框、会话列表（支持 `Load more` 分页与 `Live` SSE 推送）。每个会话显示短 ID、更新时间、provider / model、turn 数、cached / prompt token、任意命中率与一条命中率进度条。
- **顶部 KPI**：会话命中率（任意 cached > 0 即 HIT）、cached / prompt token、wasted token、turn 数。
- **中间 turn 列表**：最新在上。每轮显示编号、HIT / MISS / UNKNOWN、单轮成因、字节级 diff 类型、provider 报告的 cached / prompt token 与本地预测命中 token（`P`）。
- **右侧详情**：`Raw vs Prev`、`Prompt`、`Optimizer`、`Causes`、`Rule`、`Repair`、`Calibration`、`Cost` 视图，按需出现。

## 字段

| 字段 | 含义 | 注意 |
|---|---|---|
| **HIT / MISS / UNKNOWN** | usage 存在且 cached > 0 为 HIT；usage 存在但为 0 为 MISS；没有 usage 为 UNKNOWN | UNKNOWN 不是 MISS |
| **hit / partial / provider / first / suffix…** | 单轮成因：完整命中、部分命中、首轮、provider 侧 miss、尾部/中段变化等 | 悬停可看 prompt diff 与 provider 自述原因 |
| **P:N** | 本地缓存单元模型预测命中的 token 数 | 预测值；悬停可看命中的单元类型 |
| **C:N** | provider usage 报告的实际命中 token 数 | 只有它计入账单与命中率 |
| **diff_type** | 原始 JSON 字节 diff 的分类 | 证据层；`http_only` 不是 miss 原因 |
| **wasted** | prompt_token - cached_token | 首轮与无 usage 的轮次不计入成因排名 |
| **client id: valid / unstable / conflict / fake** | 客户端 alias 的质量：稳定、中途换 ID、ID 被别的会话占用、ID 被大量复用 | alias 只用于 append-only 重挂载；不参与命中判定 |
| **MAE / bias** | 预测与实际命中 token 的绝对误差 / 带符号偏差 | 偏差大时以 usage 为准 |
| **Cost saved / wasted** | 按 `PRICE_*` 配置估算的金额 | 估算不是发票；价格未配置时不显示金额 |

## 视图

### Raw vs Prev

当前请求与上一轮原始 JSON 的字节 diff（逐行 unified diff）。用于定位转义、编码、空白、字段顺序等字节级证据；**不要**仅凭它判断缓存原因。

### Prompt

![prompt-visible diff](images/03-prompt-diff.png)

prompt-visible 分类与最早分歧：

- `append_only`：只追加；上一轮 prompt 是前缀，理论上应命中上一单元；
- `suffix_changed` / `mid_history_changed`：尾部 / 中段改写，最早分歧位置决定 miss 起点；
- `system_changed` / `tools_*` / `model_changed`：前缀结构变化；
- `http_only`：只有顶层 JSON 字节不同，不是缓存键；
- `identical`：prompt 完全一致。

对比对象优先 `turn N-1`（客户端实际看到的上一条），缺失时才回退到 DAG parent。

### Optimizer

![optimizer preview](images/04-optimizer-preview.png)

- 如果该轮实际被优化过，先显示 raw vs optimized 的字节 diff；
- 否则可以点 `S1 · reorder tools` 或 `S2 · keep baseline prefix` 做 what-if 预览：是否应用、原因、baseline turn 与年龄、改写后 prompt diff、字节 diff；
- 预览**不会**向上游发送请求；S2 会改变模型看到的上下文，默认不要开启。

### Causes

按 `(成因, prompt diff)` 聚合的 turn 数与 wasted tokens，按浪费排序。首轮与无 usage 的轮次不计入浪费合计，部分命中只计未命中的尾部。

### Cost

![cost](images/06-cost.png)

按配置的每 1M token 价格展示：缓存省下的钱、实际花费、相对“全部命中”的浪费、按轮次明细和费率表。价格由部署方填写；未配置时明确显示“关闭”，不会编造数字。

### Rule

provider 的缓存分区到底长什么样。左半是规则表（family、最小可缓存长度、block、breakpoint 上限），右半是从**本部署的 usage** 反推出来的数字：

- **Block size**：所有观测到的命中 token 都能被哪些 block 整除。只剩一个候选才显示成确定值，剩多个就明确写 `not pinned down`。provider 本身报**精确**命中数时显示 `n/a (exact hits)`——Anthropic 存的是被标记的整段、DeepSeek 存的是完整单元、GPT-5.6 起 OpenAI 也不再按 128 取整，对这些 provider 扫整除关系只是算术巧合；
- **Minimum cacheable**：最小命中 token 是上界，稳定前缀却 miss 的长度是下界，两者一起给区间；只有上界时写 `≤ N`；
- **Retention**：稳定前缀在 gap G 仍命中 ⇒ TTL ≥ G；同前缀在 gap G miss ⇒ TTL < G；
- **Stable prefix**：所有观测 prompt 的字节公共前缀（量出来的，不是估的）；
- **Confidence**：零命中是 `none`；命中 < 3 个是 `low`；会取整的 provider 若 block 仍有多个候选也停在 `low`；长度/保留期都有证据才到 `high`；
- **Evidence / Warnings**：每个结论的来源与互相矛盾之处，例如“区间自相矛盾，说明保留期不是固定 TTL”。

数字右上角标注 `observed here` 或 `from docs`；两者都有时以观测值为准，但 `exact_hits` 的 provider 不接受“反推出来的 block”。

最小可缓存长度**是 per-model 的**：Anthropic 官方给的是「512 到 4,096 之间」，实际上是
新一代 512、多数 4.x 1,024、长上下文档 4,096、老 Haiku 2,048。看到小前缀被判 miss 时，
先核对模型那一档，不要以为是 bug。

### Repair

针对单轮的修复计划，**只出计划不改请求**：

- **Wasted / Recoverable**：本轮浪费多少 token，最好的单个动作能回收多少（封顶在 wasted）；
- **Options**：按 provider 族给出动作。Anthropic 是“在稳定前缀末尾放 / 移动 `cache_control`”，OpenAI / xAI 是“保持前缀字节稳定并固定路由键”，DeepSeek 是“保留共享前缀，把变化作为新尾部追加”；
- **语义风险**：`no semantic change`（不改 prompt 文本）、`order only`、`changes what the model reads`；
- **Blocked**：做不成的动作连同原因一起列出，例如“稳定前缀约 900 token，低于该模型 4,096 的最低可缓存长度，标在那里什么都不会缓存”，此时可回收 token 归零。Anthropic 加标记加早了不会报错，只是静默不缓存，blocker 就是为这种情况写的。

计划从不会给出“改写历史消息”这类动作。

### Calibration

![calibration](images/05-calibration.png)

- 实际命中率 / 预测命中率、平均绝对误差、覆盖率、bias、命中判定准确率；
- 按缓存单元类型（request_end / output_end / common_prefix / fixed_interval）拆分；
- block 对齐：实际命中 token 能被哪些 block size 整除，足够样本时给出 `suggested_block`，可据此设置 `UNIT_INTERVAL_TOKENS`；
- hints：覆盖率不足、预测长期偏高/偏低等直白提示。

## 已知限制

- 会话归属依赖本地 radix tree（`TTL_SECONDS`，默认 24h）；暂停超过 TTL 的对话会被拆成新 session。客户端可以带 `X-Client-Session-Id` / `X-Conversation-Id` 等 alias 帮助 append-only 重挂载，但 alias 不保证正确，界面会标质量。
- 预测依赖响应 usage 落库。流式 DeepSeek 请求没有 `stream_options.include_usage` 时，该轮是 UNKNOWN，也不会产生新单元。
- 无 tokenizer 时单元长度是 anchored / approximate；与上游不完全一致是正常的。
- `Live` 通过 `/api/events` SSE 推送新 turn：选中的会话会刷新轮次/校准/成因/成本，其他会话只刷新列表；SSE 断开时回退到 15 秒轮询。成本需要配置 `PRICE_*`。
- 前端没有路由与单元测试；类型检查与构建通过（`npm run build`）。

## 相关

真实算法（缓存单元、请求 DAG、prompt diff、成因分类、S0–S2）见 [../whitepaper.md](../whitepaper.md)。
