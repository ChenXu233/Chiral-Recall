# 训练数据落盘

> **状态**：`DATASET_ENABLED` 默认关闭。开启后才有文件产生。
> **读者**：想把代理转发过的对话收成训练集的人

## 一句话

代理本来就要读完整的请求和响应，顺手存一份干净样本。关掉就是纯粹的诊断代理，什么都不多写。

## 打开

```bash
DATASET_ENABLED=true \
DATASET_DIR=/data/dataset \
UPSTREAM_URL=https://api.deepseek.com \
./bin/chiral-recall
```

启动日志会打一行 `dataset recording enabled: writing clean sequences to /data/dataset`。没这行就是没开。

| 变量 | 默认 | 说明 |
|---|---|---|
| `DATASET_ENABLED` | `false` | 唯一开关。不设或设成 `false` 时 recorder 为 nil，请求路径上连一次判断都不做 |
| `DATASET_DIR` | `$DATA_DIR/dataset` | 输出目录，首次真正写入时才创建 |

## 输出

每个会话一个 `<session_id>.jsonl`，一行一条样本，追加写。`session_id` 就是响应头里那个 `X-Chiral-Session-Id`，可以直接和 Dashboard 里的会话对上。

```json
{"session_id":"sess_9ccc957ac058d31","turn":2,"provider":"openai","model":"deepseek-chat",
 "created_at":"2026-12-09T16:02:11Z",
 "messages":[
   {"role":"user","content":"你好"},
   {"role":"assistant","content":"你好，有什么可以帮你？"},
   {"role":"user","content":"继续"}
 ],
 "tools":[{"type":"function","function":{"name":"get_weather","parameters":{}}}],
 "finish_reason":"stop",
 "usage":{"input_tokens":10,"output_tokens":5}}
```

| 字段 | 含义 |
|---|---|
| `messages` | 这一轮模型看到的**完整**消息列表，末尾追加它实际返回的 assistant 消息 |
| `tools` | 请求里的工具定义，原样保留；没有则为空 |
| `finish_reason` | 上游给的结束原因 |
| `usage` | 上游报的 token 用量，没报则为 null |
| `turn` | 会话内的轮次号 |

assistant 消息按 provider 的线格式写，所以拿 OpenAI SDK / Anthropic SDK 的结构体都能直接反序列化：

- OpenAI-compatible：`content` + `reasoning_content` + `tool_calls`
- Anthropic：`content` 是块数组，`thinking` / `text` / `tool_use`

Anthropic 的 system prompt 在协议里是顶层字段，落盘时折成开头的 `system` 消息，这样所有记录的消息布局一致。

## 什么算「干净」

一条坏样本比少一条样本糟糕。判据分成两种后果：

### 污染整个会话

| 原因 | 触发 |
|---|---|
| `model_changed` | 同一会话里换了模型 |
| `reasoning_mode_changed` | 同一会话里思考模式变了 |

这两项不在消息体里。一旦变过，后面拼出来的对话已经不能说明「同一个模型在同样条件下会怎么答」，所以从这一轮起该会话不再收录。思考模式的判定：回复里带 reasoning 内容，或请求带非 `none` 的 `reasoning_effort` / 开启的 `thinking`。

### 只丢当前这一轮

| 原因 | 触发 |
|---|---|
| `not_append_only` | 上一轮的 prompt 不再是本轮前缀（客户端改写了历史） |
| `optimizer_rewrite` | `OPTIMIZER_MODE` 改写过程请求 |
| `upstream_status` | 上游非 200 |
| `empty_reply` | 没有补全内容（错误响应、空流） |
| `truncated_reply` | 结束原因是 `length` / `max_tokens` |
| `no_model` | 请求里没有 model |

每条样本自带完整对话，所以单轮丢弃不影响前后的样本。

工具调用循环（assistant 出 `tool_calls`，客户端回 `tool` 消息，再请求）是 append-only 的，正常收录。

跳过原因打在日志里：

```
dataset skip sess_9ccc957ac058d31/2: not_append_only
```

## 接到训练脚本

JSONL 一行一例，`messages` 已经是 chat 格式：

```python
import json

def load(path):
    with open(path) as f:
        for line in f:
            sample = json.loads(line)
            yield sample["messages"]   # [{"role": ..., "content": ...}, ...]

# 按会话切训练 / 验证集，别把同一段对话拆到两边
by_session = {}
for path in Path("/data/dataset").glob("*.jsonl"):
    by_session[path.stem] = list(load(path))
```

想只留带思考过程的样本，过滤 `messages[-1].get("reasoning_content")`（Anthropic 侧看 `content` 里的 `thinking` 块）。

## 注意

这是把用户 prompt 原样写到磁盘的功能。多人共用一套部署时先想清楚谁有权限读 `DATASET_DIR`；不需要了就设 `DATASET_ENABLED=false`，或者直接删掉目录。
