# Dashboard 使用指南（原型）

> **状态**：当前 Dashboard 是原型，前端重写尚未开始。
> **日期**：2026-12-06
> **读者**：想现在就用现有界面看数据的人
> **口径**：界面展示的是代理记录的本地数据；缓存是否命中的事实以响应 usage 为准。

## 现在能做什么

浏览器打开 `http://localhost:9881/dashboard`：

![Dashboard 原型](images/01-dashboard-overview.png)

- **左侧**：会话列表。每个会话显示 Session ID、Provider、Model、Turn 数、命中率。
- **右上**：Turn 时间线。每个 Turn 显示编号、HIT / MISS / UNKNOWN、SIM 预测、diff 类型。
- **右下**：Diff 面板。`Raw vs Prev` 展示当前请求与上一轮的原始字节 diff；`Prompt` 展示 prompt-visible diff（分类、最早分歧、变更字段）；如果优化器生成了优化后请求，会出现 `Optimized` Tab。

## 怎么读这些字段

| 字段 | 含义 | 注意 |
|---|---|---|
| **HIT / MISS** | 上游 usage 里 `cached_tokens > 0` 为 HIT，usage 存在但为 0 为 MISS | 没有 usage 时显示 UNKNOWN，不要当 MISS |
| **SIM:HIT / SIM:MISS** | 本地 radix tree 的预测 | 只是预测；当前实现仍基于 LCP，不是 DeepSeek 的缓存单元模型 |
| **diff_type** | 字节级 diff 的分类 | 目前是证据层，不是最终原因；`http_only`（顶层 key 顺序 / 空白）不等于缓存 Miss |
| **Prompt** | prompt-visible diff 的分类与最早分歧 | `append_only` 表示只追加；`http_only` 表示只有 HTTP 字节变化；`provider_side` 需要结合 actual usage 判断 |
| **Hit Rate** | 会话内 HIT / (HIT + MISS) | 全是 UNKNOWN 时显示 `—`，不再是 0.0% |
| **+N / -N / N lines** | diff 行数统计 | 行数多不代表 Miss 严重，最早分歧才重要 |

## 当前实现的已知限制

- 会话归属只保证 **append-only** 对话正确；分叉 / 并行 / 中途改写仍可能拆会话。
- `SIM` 仍是 LCP 预测，不是 DeepSeek 的“缓存前缀单元”模型；与实际上游不一致是正常的。
- diff 是原始 JSON 字节 diff，不能直接说明“为什么 prompt 缓存没命中”；需要 prompt-visible diff。
- 没有自动刷新、搜索、分页、成本统计；会话列表最多 50 条。
- 前端是 4 个组件的原型，没有路由 / 查询缓存 / 测试。

## 接下来

真实算法（缓存前缀单元、请求前缀 DAG、prompt-visible diff、最早分歧、如实标注 predicted / actual）见 [../whitepaper.md](../whitepaper.md)。Dashboard 会在算法层和 API 契约稳定后重写；在此之前，不建议基于当前页面做自动化或对外演示。
