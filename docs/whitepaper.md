# Chiral-Recall

## 让每一次缓存未命中都一目了然


### 摘要

Chiral-Recall 是一个开源的 HTTP 反向代理，旨在解决 LLM 提示词缓存场景中“缓存未命中原因不可见”的核心痛点。通过本地模拟上游缓存的匹配机制、三阶段 Session 自动聚类、基于 Git diff 的字节级差异可视化，以及基于基准请求的确定性优化器，该工具让开发者能够精确诊断每一次缓存 Miss 的根本原因。此外，Chiral-Recall 还内置了轻量级的本地模型训练器，将每个 Session 的请求-响应轨迹转化为训练数据，让用户训练属于自己的小模型，使其“理解”你的所有项目上下文。


### 一、问题陈述

LLM 提示词缓存的工作原理：从提示词开头开始的连续 Token 序列如果与之前的请求完全一致，即可复用。一旦前缀中的任何一个字节发生变化，整个缓存失效。

在实际的 Agent 会话中，缓存未命中频繁发生，且原因极其隐蔽：

- **顶层结构顺序漂移**：`system`、`messages`、`tools`、`tool_choice` 等段在 JSON 对象中的排列顺序被打乱
- **工具列表顺序漂移**：同一个工具集，两次请求中工具定义的排列顺序不同
- **历史消息顺序错乱**：同一组历史消息，两次请求中排列顺序不同
- **历史消息编码差异**：换行符、转义、空格处理不同
- **动态内容注入**：时间戳、会话 ID、随机数嵌入提示词
- **模板渲染非确定性**：同样的模板渲染出不同的字符串
- **模型或参数变动**：同一会话中切换模型或调整 temperature

最致命的问题是：这些 Miss 是“沉默”的。SDK 不会告诉你“这一次没命中是因为 tools 顺序变了”。开发者只知道成本上涨、延迟增加，却无法定位原因。

#### 现有方案的缺陷

| 方案类型 | 代表 | 能做什么 | 不能做什么 |
|---------|------|---------|-----------|
| 命中率监控 | vLLM metrics、catop-cachehit | 告诉你“命中率是多少” | 不告诉你“为什么没命中” |
| 离线分析 | vLLM analyze-prefix-cache | 预分析数据集是否缓存友好 | 无法诊断运行中的会话 |
| 专用诊断 | Anthropic Cache Diagnostics | 告诉你“哪一类变了” | 不告诉“具体哪里变了”，且限定 Claude |
| 审计工具 | Cachecatch | 发现缓存破坏者 | 离线报告，非实时 |
| 专用代理 | Sors、Permafrost | 特定场景优化 | 不通用、不提供诊断、不活跃 |

**市场上没有任何工具能做到**：在代理层面实时拦截请求，精确到字节级别地告诉你“这一次 Miss 是因为第 N 个字节从 X 变成了 Y”，同时不依赖任何外部标识。


### 二、设计目标

1. **零代码侵入**：纯代理模式，修改客户端 `base_url` 即可接入
2. **通用性**：同时支持 OpenAI 和 Anthropic 的 API
3. **Docker 优先**：一键部署，开箱即用
4. **字节级 Diff 可视化**：精确展示每次 Miss 的差异位置和上下文，基于 Git diff
5. **本地模拟缓存**：在代理层模拟上游缓存的匹配机制，对比诊断
6. **TTL 对齐**：模拟缓存的 TTL 与上游缓存 TTL 对齐，避免误判
7. **优化前后对比**：同时存储原始请求和优化后请求，量化优化效果
8. **最小干预原则**：仅修改 `messages` 数组内容，其他字段完全透传
9. **个人化模型训练**：将每个 Session 转化为训练数据，训练专属小模型
10. **无需外部服务**：纯本地运行，无任何外部 API 调用


### 三、核心设计

#### 3.1 多提供商适配层

代理内置适配层，统一处理 OpenAI 和 Anthropic 的 API 差异：

| 特性 | OpenAI | Anthropic |
|------|--------|-----------|
| 请求格式 | Chat Completions API | Messages API |
| 缓存启用 | 自动（prompt ≥ 1024 tokens） | 手动（需 `cache_control` 标记） |
| 缓存 TTL | 默认较短，最高 24h | 5 分钟或 1 小时 |
| 命中指标 | `usage.prompt_tokens_details.cached_tokens` | `usage.cache_read_input_tokens` |
| 写入指标 | 无明确字段 | `usage.cache_creation_input_tokens` |

适配层将两种请求统一转换为内部标准格式，用于 Session 归属和 Diff 诊断，但在转发上游时保留原始格式。

#### 3.2 本地模拟缓存

在代理层维护一个内存中的 Radix Tree（压缩前缀树），存储所有活跃会话的请求前缀字节序列，用于模拟上游 LLM 提供商的缓存匹配行为。

每个叶子节点存储：
- `session_id`
- `turn_id`
- 原始请求的哈希值（用于定位 blob）
- 最后访问时间（用于 TTL 清理）

当新请求到达时，代理先在本地 Radix Tree 中做最长公共前缀（LCP）匹配：
- 完全匹配（LCP == len(S)）：模拟 HIT
- 部分匹配（LCP > 阈值）：模拟 MISS，记录匹配到的前缀，以及该前缀下可能关联的多个 Session 候选
- 无匹配：模拟 MISS，且无法通过前缀获得任何候选

#### 3.3 对比诊断：模拟缓存 vs 上游实际缓存

将本地模拟结果与上游响应中返回的实际缓存状态进行对比，诊断异常：

| 对比结果 | 诊断结论 |
|---------|---------|
| 模拟 HIT + 上游 HIT | 正常，缓存工作一致 |
| 模拟 HIT + 上游 MISS | 异常：可能是上游缓存 TTL 已过期，或上游缓存机制差异 |
| 模拟 MISS + 上游 MISS | 正常，确实不命中，需要优化提示词 |
| 模拟 MISS + 上游 HIT | 异常：代理序列化方式与上游不一致 |

#### 3.4 Session 归属策略：三阶段归属

**核心观察**：

同一个逻辑会话中，`system`、`messages`、`tools` 等段的内容在语义上是稳定的，但在字节级可能发生两类变化：

1. **结构性顺序变化**：顶层段或同层元素的排列顺序被打乱
2. **动态内容注入**：时间戳、session id、随机数等动态值嵌入到 `content` 中

这两种变化都会导致缓存 Miss，但**会话本身并未改变**。因此，归属判定必须分阶段进行，既要容忍这些变化，又要保证性能。

**归属流程（三阶段）**：

**第一阶段：LCP 快速匹配（候选过滤）**

在 Radix Tree 中查找当前请求序列化字符串 S 的最长公共前缀，收集所有匹配的候选 Session。

- 如果无任何候选 → 直接新建 Session（无共享上下文）
- 如果仅有一个候选 → 直接归属
- 如果有多个候选 → 进入第二阶段

**第二阶段：剔除最新 prompt 后的内容集哈希匹配**

将 S 解析为结构化对象，提取稳定内容集（**剔除最新一条 user 消息后**）：

- `model` 的哈希
- `system` 内容的哈希
- `messages` 中**除最后一条 user 外**的历史消息哈希集合（忽略顺序）
- `tools` 集合的哈希（按 name + schema，忽略顺序）
- `tool_choice` 的哈希（若有）

对候选 Session 的上一个请求做同样提取，比对：

- 所有项**全部匹配** → 直接归属
- **仅一项不匹配** → 进入第三阶段（定位到具体不匹配的段）
- 多于一项不匹配 → 排除该候选

**第三阶段：局部段级别的 n-gram 相似度判定**

当第二阶段发现仅有一个段不匹配时，对该段单独进行顺序敏感的 n-gram 相似度计算。

- 定位到不匹配的段（如 `messages[3].content` 或 `tools[1]`）
- 仅对该段的字符串内容提取字符级 5-gram 计算 Jaccard 相似度
- 相似度 ≥ 80% → 归属为该 Session，标记为 `dynamic_content`
- 相似度 < 80% → 新建 Session

**为什么是局部段级而非全局？**

| 对比方式 | 计算复杂度 | 是否准确 |
|---------|-----------|---------|
| 全局 n-gram | O(L1 × L2)，大文本时爆炸 | 受无关长文本干扰 |
| 局部段 n-gram | 仅 O(段长度²)，通常 < 1KB | 精准定位到变化源 |

**阈值可配置**：
- `SESSION_SIMILARITY_THRESHOLD`：n-gram 相似度阈值，默认 0.80

**示例对比**：

| 场景 | LCP | 内容集匹配（剔除新 prompt） | n-gram | 归属结果 |
|------|-----|---------------------------|--------|---------|
| 正常同一会话，新 user 消息 | 有候选 | 三项全匹配 | 跳过 | 同一 Session |
| 工具顺序变化 | 有候选 | 三项全匹配 | 跳过 | 同一 Session |
| 时间戳变化 | 有候选 | 两项匹配（仅 content 不匹配） | ≥80% | 同一 Session |
| 切换模型 | 无候选 | 不适用 | 不适用 | 新建 Session |
| 完全不同的会话 | 无候选 | 不适用 | 不适用 | 新建 Session |

#### 3.5 Diff 引擎（基于 Git diff）——归属与 Diff 分离

**关键原则**：归属判定和 Diff 展示是**两个独立的事情**。

| 环节 | 用途 | 处理对象 |
|------|------|---------|
| 归属判定 | 机器判定是否同一 Session | 局部段 n-gram / 哈希集合 |
| Diff 展示 | 人眼查看具体变化 | 完整原始字节序列 |

无论归属判定通过哪个阶段完成，最终都会生成一份完整的 Git diff 报告：

- 对比对象：当前请求的原始字节序列 vs 该 Session 上一次请求的原始字节序列
- 对比方式：unified diff（逐字节/逐行）
- 展示内容：所有差异，包括结构顺序变化、列表元素顺序变化、动态内容、空白字符变化等

**实现方式**：使用 Go 的 `sergi/go-diff` 库，生成 unified diff 格式的输出。

**示例输出**：
```diff
--- a/turn_12_raw.json
+++ b/turn_13_raw.json
@@ -1,6 +1,6 @@
 {
   "system": "你是一个助手",
-  "tools": [{"name":"write_file"}, {"name":"read_file"}],
+  "tools": [{"name":"read_file"}, {"name":"write_file"}],
   "messages": [...]
 }
```

**差异类型自动分类（解析 diff 行 + JSON 路径）**：

| 差异类型 | 判定规则 |
|---------|---------|
| `structure_order_changed` | 变更涉及顶层字段的排列顺序 |
| `tools_order_changed` | 变更在 tools 数组内，仅涉及元素顺序 |
| `tools_definition_changed` | 变更在 tools 数组内，涉及定义内容 |
| `messages_order_changed` | 变更在 messages 数组内，仅涉及元素顺序 |
| `message_content_changed` | 变更在某条消息的 content 字段 |
| `system_prompt_changed` | 变更在 system 字段 |
| `model_changed` | 变更在顶层 model 字段 |
| `parameter_changed` | 变更在 temperature、max_tokens 等参数 |
| `whitespace_only` | diff 仅包含空白字符变更 |
| `dynamic_content` | 变更包含时间戳、UUID 等动态模式 |

#### 3.6 确定性优化器（可选，默认关闭）

优化器的核心逻辑：**以基准请求的结构为模板，将当前请求的内容映射进去，同时处理动态内容和工具顺序**。

**数据来源**：

从当前 Session 的数据库中获取**最近一次 `upstream_cache_hit = true` 的请求**作为基准（baseline）。如果不存在命中记录，则跳过优化（或使用通用确定性排序作为降级方案）。

**优化流程**：

1. **结构映射**  
   当前请求的各段内容保持不变，但按基准请求的**排列顺序**重新排列。

2. **工具确定性重排**  
   对 `tools` 数组按 `name` 字段做字典序排序。

3. **动态内容识别与追加**  
   将当前请求与基准请求进行逐条对比，识别出**变化的部分**。

   **优化操作**：
   - **用基准请求的消息恢复前缀**（上游缓存的是基准的字节）
   - **将当前请求中变化或新增的消息追加到 messages 数组末尾**

   示例：
   ```
   基准请求（已命中缓存）：
   messages: [
     {role: "user", content: "今天是2026-07-23，请帮我写代码"}
   ]

   当前请求（会 miss）：
   messages: [
     {role: "user", content: "今天是2026-07-24，请帮我写代码"}
   ]

   优化后：
   messages: [
     {role: "user", content: "今天是2026-07-23，请帮我写代码"},  ← 恢复基准前缀
     {role: "user", content: "今天是2026-07-24，请帮我写代码"}   ← 变化追加到末尾
   ]
   ```

   **原理**：上游缓存匹配的是基准请求的字节前缀。如果变化消息留在原位，前缀被破坏，上游仍然 MISS。用基准内容恢复前缀后，上游前缀匹配成功 → HIT，模型在末尾看到最新内容。

4. **优化记录保存**  
   - 每个 Turn 同时存储 `raw_request` 和 `optimized_request`
   - Dashboard 中并排展示优化前后的对比（Git diff）

**局限**：优化器不修改 `system` 字段。当 `system` 变更导致上游缓存失效后，在新的 `system` 前缀被上游缓存之前，优化器无法恢复命中率。这是预期行为——`system` 是会话级别的稳定上下文，不应频繁变更。

**降级策略**：如果 Session 尚无命中记录，则使用通用确定性排序（按 `name` 排序 `tools`、固定顶层字段顺序）作为降级方案。

#### 3.7 TTL 与缓存清理

Session 的 TTL 与上游缓存 TTL 对齐（默认 300 秒，可配置）。TTL 过期后，该 Session 的所有路径从内存 Radix Tree 中移除，但历史数据保留在持久化存储中供查询。

后台协程定期扫描（每 30 秒），移除过期的树节点。

#### 3.8 最小干预原则

代理的核心职责是**诊断**而非**改造**。转发给上游的请求遵循以下原则：

- **只改 `messages` 数组**：仅对 `messages` 中的 `content` 字段进行必要的确定性改造
- **其他字段完全透传**：`model`、`temperature`、`max_tokens`、`tools`、`tool_choice`、`response_format` 等所有其他字段**原封不动**转发


### 四、本地模型训练器（Local Model Trainer）

这是 Chiral-Recall 的个人化插件功能。每个 Session 的请求-响应轨迹天然构成了一个高质量的训练数据集——包含用户的 prompt、工具的调用序列、以及模型的响应。

#### 4.1 数据收集

每个 Turn 自动记录以下结构化数据：

```json
{
  "session_id": "ses_abc123",
  "turn_id": 42,
  "timestamp": "2026-07-23T14:32:05Z",
  "input": {
    "system": "你是一个编程助手",
    "messages": [...],
    "tools": [...]
  },
  "output": {
    "response": "...",
    "tool_calls": [...]
  },
  "metadata": {
    "cache_hit": false,
    "diff_type": "tools_order_changed",
    "provider": "openai",
    "model": "gpt-4o"
  }
}
```

**数据格式标准化**：所有 Session 数据统一转换为 Alpaca/ShareGPT 格式，兼容主流微调框架（LLaMA-Factory、Axolotl、Unsloth 等）。

#### 4.2 训练触发

支持两种训练触发方式：

| 触发方式 | 说明 | 适用场景 |
|---------|------|---------|
| **手动触发** | 用户通过 CLI 命令 `chiral-recall train` 手动触发 | 积累到一定数量后一次性训练 |
| **定时触发** | 按配置的时间间隔自动检查并触发增量训练 | 持续积累、渐进式更新 |

训练完成后，自动记录模型版本、训练集大小、loss 曲线等元数据。

#### 4.3 模型输出

训练产出为轻量级小模型（1B-7B 参数），部署在本地：

| 部署方式 | 适用场景 |
|---------|---------|
| Ollama 集成 | 一键导入，`ollama run chiral-recall` |
| llama.cpp GGUF 格式 | 纯 CPU 推理，资源受限环境 |
| Transformers 格式 | 开发调试 |

#### 4.4 插件特性

- **默认关闭**：通过 `ENABLE_LOCAL_MODEL=false`（默认）控制，不影响核心代理性能
- **数据隐私**：所有数据 100% 留在本地，永不外传
- **增量训练**：支持在已有模型基础上增量训练，无需重新从零开始
- **小参数量**：训练 1B-3B 小模型，消费级 GPU（6-8GB 显存）即可完成
- **个人专属**：模型学会的是“你的代码风格”、“你的项目结构”、“你的常用工具调用模式”

#### 4.5 与 Chiral-Recall 的协同

训练好的小模型可以与 Chiral-Recall 形成正向循环：

```
Chiral-Recall 收集 Session 数据
        ↓
训练本地小模型（学习你的项目上下文）
        ↓
小模型辅助优化器：预测当前请求应该映射到哪个基准结构
        ↓
更高的缓存命中率
        ↓
更高质量的 Session 数据
        ↓
小模型持续进化
```


### 五、存储架构

采用分层存储方案：

| 层级 | 存储内容 | 存储方案 | 用途 |
|------|---------|---------|------|
| L1 | 请求前缀索引 | 内存 Radix Tree | 实时 LCP 匹配 |
| L2 | 完整请求体 | 文件系统（按 session/turn 分层） | Diff 展示、归属判断 |
| L3 | 元数据 | SQLite | 结构化查询、Dashboard 聚合 |
| L4 | 训练数据集 | 文件系统（JSONL 格式） | 本地模型训练 |

存储目录结构：
```
/data/
  ├── meta.db                    # SQLite: sessions + turns 元数据
  ├── blobs/
  │     └── {session_id}/{turn_id}_*.json
  ├── datasets/                  # 训练数据集
  │     ├── raw/                 # 原始 Turn 数据
  │     └── formatted/           # Alpaca/ShareGPT 格式
  └── models/                    # 训练产出的小模型
        ├── checkpoint-latest/
        └── releases/
```


### 六、Web Dashboard

纯静态 HTML + JavaScript：

- 左侧：所有会话列表，显示 Turn 数量、命中率、总成本、提供商
- 右侧：选中会话的 Turn 时间线
- Diff 详情：Side-by-side 差异视图
- 优化对比：优化前 vs 优化后的并排展示
- 训练状态：数据集大小、训练进度、模型版本
- 导出功能：导出 Session 完整报告 / 训练数据集


### 七、部署与使用

#### Docker 部署

```bash
docker run -d \
  -p 9881:9881 \
  -v ./data:/data \
  -e PROVIDER=openai \
  -e UPSTREAM_URL=https://api.openai.com/v1 \
  -e OPENAI_API_KEY=sk-xxx \
  -e TTL_SECONDS=300 \
  -e ENABLE_LOCAL_MODEL=false \
  chiral-recall:latest
```

环境变量说明：

| 变量 | 默认值 | 描述 |
|------|--------|------|
| `PROVIDER` | (必需) | `openai` 或 `anthropic` |
| `UPSTREAM_URL` | (必需) | LLM 提供商 API 地址 |
| `OPENAI_API_KEY` | (条件必需) | OpenAI API 密钥 |
| `ANTHROPIC_API_KEY` | (条件必需) | Anthropic API 密钥 |
| `TTL_SECONDS` | 300 | Session TTL |
| `SESSION_SIMILARITY_THRESHOLD` | 0.80 | n-gram 相似度阈值 |
| `ENABLE_OPTIMIZER` | false | 是否启用优化器 |
| `ENABLE_LOCAL_MODEL` | false | 是否启用本地模型训练器 |

#### 客户端接入

仅需修改一行配置：

```python
# OpenAI
client = OpenAI(base_url="http://localhost:9881")

# Anthropic  
client = Anthropic(base_url="http://localhost:9881")
```

#### Dashboard 访问

浏览器打开 `http://localhost:9881/dashboard`


### 八、与现有方案的对比

| 功能 | Chiral-Recall | Sors | catop | Cachecatch | vLLM metrics |
|------|---------------|------|-------|------------|--------------|
| 开源代理 | ✅ | ✅ | ❌ | ❌ | ❌ |
| Docker 部署 | ✅ | ❌ | ❌ | ❌ | ✅ |
| 零代码接入 | ✅ | ✅ | ❌ | ❌ | ❌ |
| 多提供商支持 | ✅ | ❌ | ❌ | ❌ | ❌ |
| 本地模拟缓存 | ✅ | ❌ | ❌ | ❌ | ❌ |
| Git diff 可视化 | ✅ | ❌ | ❌ | ❌ | ❌ |
| 三阶段归属 | ✅ | ❌ | ❌ | ❌ | ❌ |
| 基于基准的优化器 | ✅ | ❌ | ❌ | ❌ | ❌ |
| 个人化模型训练 | ✅ | ❌ | ❌ | ❌ | ❌ |
| 无需外部服务 | ✅ | ✅ | ✅ | ✅ | ✅ |


### 九、技术选型

| 组件 | 选型 | 理由 |
|------|------|------|
| 语言 | Go | 轻量、并发高、Docker 友好 |
| HTTP 框架 | 标准库 net/http | 无外部依赖 |
| 内存缓存 | radixtree | 内存效率高 |
| Diff 引擎 | sergi/go-diff | 复用成熟的 diff 算法 |
| 元数据存储 | SQLite | 嵌入式、零运维 |
| 长文本存储 | 文件系统 | 无大小限制 |
| 模型训练 | LLaMA-Factory / Unsloth | 主流微调框架 |
| 模型部署 | Ollama / llama.cpp | 本地推理 |
| 前端 | 静态 HTML + diff2html | 无需构建工具 |
| 部署 | Docker + 挂载卷 | 一键启动 |


### 十、结论

Chiral-Recall 填补了市场上一个真实存在的空白：一个通用的、Docker 化的、能精确到字节级别展示每次缓存未命中原因并自动进行对比诊断的代理。同时，它通过本地模型训练器，将诊断过程中积累的 Session 数据转化为个人专属的小模型，形成“诊断 → 积累 → 学习 → 优化”的正向循环。

> **“Misses are silent.”**
>
> **Chiral-Recall 的使命：让 Miss 不再沉默。**
