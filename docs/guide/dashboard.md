# Dashboard 使用指南

> **状态**：界面已重构（Vue 3）。数据来自代理本地记录；缓存是否命中的事实以响应 usage 为准。
> **日期**：2026-12-07
> **读者**：想用 Dashboard 排查「为什么没命中 / 命中了多少」的人

## 先看这里：界面按什么顺序回答问题

打开 `http://localhost:9881/dashboard` 之后，界面只做一件事的入口：**让你在三步内看到答案**。

1. **左边选会话** —— 每个卡片直接给命中率、轮数与 cached/prompt token，并按「最近 / 命中率 / 浪费」排序。
2. **默认停在「概览」** —— 一句话判断这个会话的缓存状态，然后列出「最大浪费」的几轮、最贵的成因、预测可信度、钱。
3. **点某一轮** —— 右侧落到能解释它的视图：优先「怎么修」，其次「prompt 变化」，最后才是「字节 diff」。

顶部只有品牌、`实时` 开关和主题切换。九个视图被收进会话页的标签条，并且**位置固定**：
数据还没到的时候标签是灰的（悬停告诉你差什么），而不是整块消失——位置乱跳比少一个标签更难用。

地址栏会记住 `#session=…&turn=…&tab=…`，刷新或把链接发给同事都能回到同一屏。

## 亮色 / 暗色

两张图是同一屏的两种主题（`-dark` 后缀即暗色版本）：

右上角三态切换：**跟随系统 → 亮色 → 暗色**。选择存在 `localStorage`（键名 `cr-theme`），
首屏会在 HTML 里先应用一次，暗色用户不会看到白闪。

样式结构：

| 文件 | 职责 |
|---|---|
| `src/styles/tokens.css` | 唯一的调色板。语义令牌 `--cr-*`，亮色为默认，暗色通过 `prefers-color-scheme` 与 `:root[data-theme="dark"]` 两处定义 |
| `src/styles/base.css` | 重置、排版、原子类（`.cr-btn` / `.cr-input` / `.cr-chip` / `.cr-kpi` / `.cr-kv` / `.cr-table` / `.cr-bar` / `.cr-stack` / `.cr-segmented` / `.cr-code` / `.cr-empty` …） |
| `src/composables/useTheme.ts` | 主题单例：读写存储、监听系统偏好、解析当前生效的明暗 |
| 各组件 `<style scoped>` | 只写布局，颜色一律 `var(--cr-*)` |

加一套新主题（比如高对比度）只需要在 `tokens.css` 里补一组同名变量，组件不用动。

## 布局

上面亮色、下面暗色，同一屏、同一份数据：

![会话视图（亮色）](images/01-dashboard-overview.png)

![会话视图（暗色）](images/01-dashboard-overview-dark.png)

- **左侧栏**：搜索、排序切换（最近 / 命中率 / 浪费）、会话列表（`加载更多` 分页，`实时` 走 SSE）。每张卡片把命中率做成最大的字 + 一根条，其余（轮数、cached/prompt token）退到旁边。窄于 960px 时变成一条横向滑动的会话带。
- **会话头**：左边的环是命中率，中间一句话结论 + 一条「命中 / 部分命中 / 未命中 / 无 usage」的分布条，右边四个数（命中 token、浪费 token、轮次、缓存省下）。不再铺五张一样大的 KPI 卡——那样第一眼看到的是五个数字，而不是「这个会话好不好」。
- **中间轮次列**：最新在上。每轮显示编号、命中结论、成因（英文标识可对照日志）、实际 / 预测 token 与占比条。「实际」是 usage 事实，「预测」是本地估算，两者分开摆。窄屏同样变成横向滑条。
- **右侧详情**：标签条固定九项，按「问题」而不是按接口排列。窄于 560px 时标签与上一轮 / 下一轮导航分成两行，九个视图都点得到。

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

标签从左到右是「先看结论，再追证据」的顺序。灰掉的标签会在悬停时说明缺什么数据。

### 概览

默认视图。一句「下一步看哪一轮」+ 四块卡片（会话头已经给过这个会话的结论，这里不再重复同一句话）：

- **最大浪费**：本轮未命中 token 排前五，每行带一根占比条，点一行直接跳到对应视图；
- **成因画像**：浪费最多的成因、中文解释、涉及轮数；
- **预测 vs 实际**：预测与实际命中率画成两条同刻度的条，高估还是低估一眼看出来，再给平均误差与「预测可信 / 以 usage 为准」；
- **钱**：仅在配置了 `PRICE_*` 时出现。

### 成因

按 `(成因, prompt diff)` 聚合的轮次与 wasted token，附占比条。首轮与无 usage 的轮次不计入浪费合计，部分命中只计未命中的尾部。

### 怎么修

针对单轮的计划，**只出计划不改请求**：

- **可以做的事**：按收益排序（最划算的在前面），每个动作标语义风险（`不改语义` / `仅顺序` / `改变语义`）与能回收多少 token；
- **做不成的动作**：连同原因一起列出。例如「稳定前缀约 900 token，低于该模型 4096 的最低可缓存长度，标在那里什么都不会缓存」——Anthropic 加标记加早了不会报错，只是静默不缓存，所以这条必须显式写出来；
- 可回收 token 是估算，且封顶在本轮浪费上；任何会改变 prompt 的动作都会单独标注。

### prompt 变化

![prompt-visible diff](images/03-prompt-diff.png)

这是**判断原因的第一现场**，比字节 diff 有用得多：

- `append_only`：只追加，上一轮 prompt 是本轮前缀，本应命中——这里没命中，问题在 provider 侧；
- `suffix_changed` / `mid_history_changed`：尾部 / 中段改写，最早分歧位置决定 miss 起点；
- `system_changed` / `tools_*` / `model_changed`：前缀结构变化；
- `http_only`：只有顶层 JSON 字节不同，**不是**缓存键，别当成原因去修；
- `identical`：prompt 完全一致，此时未命中只能是 TTL / 落盘 / 路由。

每个分类下面都有一句中文解释，不用背术语表。对比对象优先 `turn N-1`（客户端实际看到的上一条），缺失时才回退到 DAG parent。

### 字节 diff

原始 JSON 的逐行 unified diff。用来定位转义、编码、空白、字段顺序这类**证据**；不要仅凭它判断缓存原因。

### 优化器

![optimizer preview](images/04-optimizer-preview.png)

- 如果该轮实际被优化过，先显示 raw vs optimized 的字节 diff；
- 否则可以点 `S1 · 重排工具` 或 `S2 · 保留 baseline 前缀` 做 what-if 预览：是否应用、原因、baseline 轮次与年龄、改写后 prompt diff、字节 diff；
- 预览**不会**向上游发送请求；S2 会改变模型看到的上下文，界面会再提醒一次。

### 准确性

![calibration](images/05-calibration.png)

- 实际 / 预测命中率、平均绝对误差、覆盖率、偏差、命中判定准确率；
- 偏差超过 ±50 token/轮时，下面直接写「预测偏高：本地模型以为能命中，实际没有」，而不是让人自己读符号；
- 按缓存单元类型拆分；block 对齐给出候选与占比，足够样本时给出 `suggested_block`；
- hints：覆盖率不足、预测长期偏高/偏低等直白提示。

### 缓存规则

provider 的缓存分区到底长什么样：

- **block 大小**：所有观测到的命中 token 都能被哪些 block 整除。只剩一个候选才显示确定值，剩多个明确写「尚未收敛」。provider 本身报**精确**命中数时显示「不适用 · 直报精确值」——Anthropic 存的是整段标记、DeepSeek 存完整单元，对这些 provider 扫整除关系只是算术巧合；
- **最小可缓存**：命中过的最小值给上界，稳定前缀却 miss 的长度给下界，合成区间；只有上界时写 `≤ N`；
- **保留期**：稳定前缀在 gap G 仍命中 ⇒ TTL ≥ G；同前缀在 gap G miss ⇒ TTL < G；
- **稳定前缀**：所有观测 prompt 的字节公共前缀（量出来的）；
- **置信度 / 证据 / 矛盾之处**：每个结论的来源，以及互相冲突的地方。

数字下方标「本部署实测」或「官方文档」；两者都有时以实测为准。

最小可缓存长度**是 per-model 的**：Anthropic 官方给的是「512 到 4,096 之间」，实际是新一代 512、多数 4.x 1,024、长上下文档 4,096、老 Haiku 2,048。看到小前缀被判 miss 先核对模型那一档。

### 花费

![cost](images/06-cost.png)

按配置的每 1M token 价格展示：缓存省下的钱、实际花费、相对「全部命中」的浪费、按轮次明细和费率表。价格由部署方填写；未配置时明确显示「没有开启成本统计」，不会编造数字。

## 已知限制

- 会话归属依赖本地 radix tree（`TTL_SECONDS`，默认 24h）；暂停超过 TTL 的对话会被拆成新 session。客户端可以带 `X-Client-Session-Id` / `X-Conversation-Id` 等 alias 帮助 append-only 重挂载，但 alias 不保证正确，界面会标质量。
- 预测依赖响应 usage 落库。流式 DeepSeek 请求没有 `stream_options.include_usage` 时，该轮是 UNKNOWN，也不会产生新单元。
- 无 tokenizer 时单元长度是 anchored / approximate；与上游不完全一致是正常的。
- `实时` 通过 `/api/events` SSE 推送新 turn：选中的会话会刷新轮次/校准/成因/成本，其他会话只刷新列表；SSE 断开时回退到 15 秒轮询。成本需要配置 `PRICE_*`。
- 前端没有路由与单元测试；类型检查与构建通过（`npm run build`）。
- 主题只覆盖亮 / 暗两种；高对比度、跟随系统字体大小等尚未处理。

## 相关

真实算法（缓存单元、请求 DAG、prompt diff、成因分类、S0–S2）见 [../whitepaper.md](../whitepaper.md)。
