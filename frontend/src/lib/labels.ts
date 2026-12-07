/**
 * 术语 → 人话。
 *
 * 界面上的英文标识（provider 字段、prompt_diff kind）不能删，那是排查时对得上
 * 日志与 API 的唯一凭据；但旁边必须有一句中文解释，否则第一次打开的人不知道
 * "partial_hit" 到底算不算坏消息。
 */

export interface Term {
  /** 紧凑显示，贴在徽片上 */
  short: string;
  /** 悬停 / 详情里的一句解释 */
  hint: string;
  /** 视觉语气，决定用哪个语义色 */
  tone: 'neutral' | 'accent' | 'ok' | 'warn' | 'danger' | 'violet';
}

/** 单轮结果：命中 / 部分命中 / 未命中 / 没有 usage */
export function hitVerdict(turn: {
  cache_hit: boolean | null;
  token_usage?: { cached_input_tokens: number; input_tokens: number };
}): Term {
  if (turn.cache_hit === null) {
    return { short: '无数据', hint: '这一轮没有 provider usage，命中率不计入统计', tone: 'neutral' };
  }
  if (turn.cache_hit) {
    const cached = turn.token_usage?.cached_input_tokens ?? 0;
    const input = turn.token_usage?.input_tokens ?? 0;
    if (input > 0 && cached < input) {
      return {
        short: '部分命中',
        hint: `缓存命中 ${cached} / ${input} token，未命中部分是新增的尾部`,
        tone: 'warn',
      };
    }
    return { short: '命中', hint: '本轮 prompt 前缀整段命中缓存', tone: 'ok' };
  }
  return { short: '未命中', hint: 'provider 报告本轮没有复用任何缓存', tone: 'danger' };
}

const CAUSE: Record<string, Term> = {
  hit: { short: '前缀命中', hint: '上一轮的前缀被整段复用；本轮新增的尾部本来就不该命中', tone: 'ok' },
  partial_hit: { short: '部分命中', hint: '前缀命中，尾部是新内容，属正常增长', tone: 'warn' },
  provider_side: { short: 'provider 侧', hint: 'prompt 与上一轮一致却未命中，问题在上游（TTL、路由、持久化）', tone: 'violet' },
  first_turn: { short: '首轮', hint: '会话第一轮必然未命中，不计入浪费', tone: 'neutral' },
  no_usage: { short: '无 usage', hint: '响应没带缓存计费字段，无法判断', tone: 'neutral' },
  suffix_changed: { short: '尾部改写', hint: '变化发生在 prompt 末尾，只有尾部需要重新计算', tone: 'danger' },
  mid_history_changed: { short: '中段改写', hint: '变化发生在历史消息中间，从该点之后全部失效', tone: 'danger' },
  system_changed: { short: 'system 变化', hint: 'system 消息被改写，整个前缀失效', tone: 'danger' },
  tools_order_changed: { short: '工具顺序', hint: '工具定义顺序变了，前缀失效', tone: 'danger' },
  tools_definition_changed: { short: '工具定义', hint: '某个工具的定义内容变了，前缀失效', tone: 'danger' },
  model_changed: { short: '换模型', hint: '同一会话切换了 model，缓存不跨模型共享', tone: 'danger' },
  cache_control_changed: { short: '缓存标记', hint: 'cache_control 的位置或数量变了', tone: 'danger' },
  tool_choice_changed: { short: 'tool_choice', hint: 'tool_choice 参与前缀，改动会导致失效', tone: 'danger' },
  dynamic_content: { short: '动态内容', hint: '前缀里混进了时间戳 / request-id 这类每次都变的内容', tone: 'danger' },
  unknown: { short: '未知', hint: '规则还解释不了这次未命中', tone: 'neutral' },
};

export function causeTerm(reason: string | null | undefined): Term {
  if (!reason) return { short: '—', hint: '没有记录成因', tone: 'neutral' };
  return CAUSE[reason] ?? { short: reason.replace(/_/g, ' '), hint: '未收录的成因，原样显示', tone: 'neutral' };
}

const PROMPT_KIND: Record<string, Term> = {
  identical: { short: '完全一致', hint: 'prompt 与上一轮逐字节相同；此时未命中只可能是 provider 侧问题', tone: 'ok' },
  append_only: { short: '只追加', hint: '上一轮 prompt 是本轮的前缀，理论上应命中上一单元', tone: 'ok' },
  http_only: { short: '仅 HTTP 层', hint: '只有顶层 JSON 字节布局不同，不是缓存键，别当成原因', tone: 'neutral' },
  system_changed: { short: 'system 变化', hint: 'system 消息变了', tone: 'danger' },
  tools_order_changed: { short: '工具顺序变化', hint: 'tools 数组顺序被调整', tone: 'danger' },
  tools_definition_changed: { short: '工具定义变化', hint: 'tools 内容被改写', tone: 'danger' },
  suffix_changed: { short: '尾部变化', hint: '变化位于 prompt 末尾', tone: 'warn' },
  mid_history_changed: { short: '中段变化', hint: '变化位于历史消息中间', tone: 'danger' },
  model_changed: { short: '模型变化', hint: 'model 字段变了', tone: 'danger' },
  cache_control_changed: { short: '缓存标记变化', hint: 'cache_control 变了', tone: 'warn' },
  tool_choice_changed: { short: 'tool_choice 变化', hint: 'tool_choice 变了', tone: 'warn' },
  dynamic_content: { short: '动态内容', hint: '前缀里有每次都变的内容', tone: 'danger' },
  first_turn: { short: '首轮', hint: '没有上一轮可比', tone: 'neutral' },
  unknown: { short: '未分类', hint: '暂未归入已知分类', tone: 'neutral' },
};

export function promptKindTerm(kind: string | null | undefined): Term {
  if (!kind) return { short: '—', hint: '没有 prompt 对比结果', tone: 'neutral' };
  return PROMPT_KIND[kind] ?? { short: kind.replace(/_/g, ' '), hint: '未收录的分类，原样显示', tone: 'neutral' };
}

/** 缓存单元类型（本地预测模型的内部概念） */
export function unitKindLabel(kind: string | null | undefined): string {
  if (!kind) return '未知单元';
  const map: Record<string, string> = {
    request_end: '请求结尾单元',
    output_end: '输出结尾单元',
    common_prefix: '公共前缀单元',
    fixed_interval: '固定间隔单元',
  };
  return map[kind] ?? kind.replace(/_/g, ' ');
}

/** 语义风险：修复建议会不会改变模型看到的内容 */
export function riskTerm(risk: string): Term {
  if (risk === 'none') return { short: '不改语义', hint: '只是重排 / 标记，模型读到的 prompt 不变', tone: 'ok' };
  if (risk === 'low') return { short: '仅顺序', hint: '只改了顺序，内容不变', tone: 'warn' };
  return { short: '改变语义', hint: '会改变模型读到的内容，必须自己确认', tone: 'danger' };
}

/** client id 质量 */
export function clientQualityTerm(quality: string): Term {
  if (quality === 'valid') return { short: 'client 稳定', hint: '客户端自报的会话 ID 稳定，可用于 append-only 重挂载', tone: 'ok' };
  if (quality === 'unstable') return { short: 'client 抖动', hint: '同一会话中途换了 ID，重挂载可能失效', tone: 'warn' };
  if (quality === 'conflict') return { short: 'client 冲突', hint: '这个 ID 同时被别的会话占用，不能信', tone: 'danger' };
  if (quality === 'fake') return { short: 'client 伪造', hint: 'ID 被大量会话复用，视为不可信', tone: 'danger' };
  return { short: `client ${quality}`, hint: '未知的 client id 质量', tone: 'neutral' };
}

export function confidenceTerm(confidence: string | null | undefined): Term {
  if (confidence === 'high') return { short: '高', hint: '有多轮观测证据支撑', tone: 'ok' };
  if (confidence === 'low') return { short: '低', hint: '样本太少，结论随时可能被推翻', tone: 'warn' };
  if (confidence === 'none') return { short: '无', hint: '还没有可用的命中样本', tone: 'neutral' };
  return { short: confidence ?? '未知', hint: '未知置信度', tone: 'neutral' };
}

export function byteSourceLabel(source: string | undefined): string {
  if (source === 'inferred') return '本部署实测';
  if (source === 'declared' || source === 'documented') return '官方文档';
  return '未知来源';
}

/** 修复动作类型：中文短标签；英文标识仍放在 title 里方便对日志。 */
const REPAIR_KIND: Record<string, { short: string; hint: string }> = {
  nothing: { short: '无需改动', hint: '这一轮没有能在请求里做的修复' },
  add_breakpoint: { short: '加缓存标记', hint: '在稳定前缀末尾加一个 cache_control' },
  move_breakpoint: { short: '挪缓存标记', hint: '把 cache_control 挪到真正稳定的边界上' },
  reorder_tools: { short: '恢复工具顺序', hint: 'tools 块按上一轮的顺序发；只改顺序，不改内容' },
  keep_unit_prefix: { short: '保住前缀', hint: '共享前缀别动，把变化追加到尾部' },
  evict_dynamic_content: { short: '移出动态内容', hint: '把时间戳 / request-id 挪出前缀' },
  below_minimum: { short: '低于门槛', hint: '前缀太短，达不到 provider 的最小可缓存长度' },
  provider_side: { short: 'provider 侧', hint: '前缀没变却没命中，问题在上游而不是请求' },
};

export function repairKindTerm(kind: string): { short: string; hint: string } {
  return REPAIR_KIND[kind] ?? { short: kind.replace(/_/g, ' '), hint: '未收录的动作类型，原样显示' };
}
