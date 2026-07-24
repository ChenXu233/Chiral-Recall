# Dashboard 使用指南

## 目录

- [1. 概述](#1-概述)
- [2. 会话列表](#2-会话列表)
- [3. Turn 时间线](#3-turn-时间线)
- [4. Diff 可视化](#4-diff-可视化)
- [5. 优化器对比](#5-优化器对比)

---

## 1. 概述

Dashboard 是 Chiral-Recall 的可视化界面，浏览器打开 `http://localhost:9881/dashboard` 即可访问。它把代理记录的每一条请求、缓存命中/未命中、以及 Miss 的根因 Diff 全部展示出来。

![Dashboard 全局概览](images/01-dashboard-overview.png)

界面分左右两栏：

| 区域 | 作用 |
|------|------|
| **左侧面板** | 会话列表，列出所有被追踪的 LLM 调用会话 |
| **右侧面板** | 选中会话后，展示 Turn 时间线 + Diff 详情 |

---

## 2. 会话列表

左侧面板列出所有会话。每个会话卡片显示以下信息：

![会话列表](images/02-session-list.png)

| 字段 | 说明 |
|------|------|
| **Session ID** | 会话唯一标识，如 `sess_23c6f962e0f0de6` |
| **Provider** | 提供商徽章（如 `anthropic`） |
| **Model** | 模型徽章（如 `deepseek-v4-flash`） |
| **Turns** | 该会话的 Turn 数量 |
| **Hit Rate** | 缓存命中率，如 `Hit 50.0%` |

点击任意会话卡片，右侧面板会加载该会话的详情。

---

## 3. Turn 时间线

选中会话后，右上面板展示 Turn 时间线，按时间倒序排列：

![Turn 时间线](images/03-turn-timeline.png)

每个 Turn 条目包含：

| 字段 | 说明 |
|------|------|
| **#N** | Turn 编号，按会话内顺序递增 |
| **HIT / MISS** | 该 Turn 实际的缓存命中状态 |
| **SIM:HIT / SIM:MISS** | 本地 Radix Tree 模拟的命中结果 |
| **diff_type** | Diff 分类（如 `whitespace_only`、`structure_order_changed`），未分类时显示 `—` |

当 SIM 显示 HIT 但实际 MISS 时，说明上游缓存可被优化——Diff 面板会展示具体原因。

---

## 4. Diff 可视化

点击任意 Turn 条目，右下面板加载字节级 Diff：

![Diff 可视化](images/04-diff-viewer.png)

Diff 面板包含：

| 元素 | 说明 |
|------|------|
| **diff_type 徽章** | Miss 类型分类（如 `unknown`、`whitespace_only`） |
| **可优化 / 不可优化 / 未分类** | 该 Miss 是否能被优化器自动修复 |
| **+N / -N / N lines** | 增删行数及总行数统计 |
| **Diff 正文** | Git diff 格式，红色为删除、绿色为新增、`@@` 为 hunk 头 |

Diff 正文直接展示当前请求与上一个命中请求的字节差异，是定位缓存未命中根因的核心信息。

---

## 5. 优化器对比

当优化器对某个 Miss 有修复方案时，Diff 面板顶部会出现 **Optimized** Tab：

![优化器对比](images/05-optimized-tab.png)

| Tab | 说明 |
|-----|------|
| **Raw vs Prev** | 当前请求与上一命中请求的原始 Diff |
| **Optimized** | 优化器重排后的 Diff——展示修复后的请求结构 |

切换 Tab 可以对比原始请求和优化后请求的差异，直观看到优化器做了什么调整（如 Tools 顺序对齐、历史消息重排等）。

> **注意**：Optimized Tab 仅在优化器生效时出现。如果 Miss 类型不可自动优化（如 `unknown`），该 Tab 不会显示。
