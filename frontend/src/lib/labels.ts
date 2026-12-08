/**
 * 术语 → 短语。
 *
 * 界面保留英文标识（provider 字段、prompt_diff kind），便于对照日志与 API；
 * hint 只补一句，术语能说清的就不要展开成解释。
 */

export interface Term {
  /** 紧凑显示，贴在徽片上 */
  short: string;
  /** 悬停 / 详情里的一句 */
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
    return { short: '无数据', hint: '无 provider usage，不计入命中率', tone: 'neutral' };
  }
  if (turn.cache_hit) {
    const cached = turn.token_usage?.cached_input_tokens ?? 0;
    const input = turn.token_usage?.input_tokens ?? 0;
    if (input > 0 && cached < input) {
      return { short: '部分命中', hint: `${cached} / ${input} token`, tone: 'warn' };
    }
    return { short: '命中', hint: '前缀整段复用', tone: 'ok' };
  }
  return { short: '未命中', hint: '零复用', tone: 'danger' };
}

const CAUSE: Record<string, Term> = {
  hit: { short: '前缀命中', hint: '上一轮单元整段复用', tone: 'ok' },
  partial_hit: { short: '部分命中', hint: '前缀命中，尾部新增', tone: 'warn' },
  provider_side: { short: 'provider 侧', hint: 'prompt 未变而上游未命中：TTL、路由或持久化', tone: 'violet' },
  first_turn: { short: '首轮', hint: '无可复用的上一轮', tone: 'neutral' },
  no_usage: { short: '无 usage', hint: '响应无缓存计费字段', tone: 'neutral' },
  suffix_changed: { short: '尾部改写', hint: '变化位于 prompt 末尾', tone: 'danger' },
  mid_history_changed: { short: '中段改写', hint: '变化位于历史消息中段，其后全部失效', tone: 'danger' },
  system_changed: { short: 'system 变化', hint: 'system 消息被改写', tone: 'danger' },
  tools_order_changed: { short: '工具顺序', hint: 'tools 数组顺序变化', tone: 'danger' },
  tools_definition_changed: { short: '工具定义', hint: 'tools 内容变化', tone: 'danger' },
  model_changed: { short: '换模型', hint: 'model 变化，缓存不跨模型', tone: 'danger' },
  cache_control_changed: { short: '缓存标记', hint: 'cache_control 位置或数量变化', tone: 'danger' },
  tool_choice_changed: { short: 'tool_choice', hint: 'tool_choice 参与前缀，改动即失效', tone: 'danger' },
  dynamic_content: { short: '动态内容', hint: '前缀含每轮变化的内容：时间戳、request-id', tone: 'danger' },
  unknown: { short: '未知', hint: '规则未覆盖', tone: 'neutral' },
};

export function causeTerm(reason: string | null | undefined): Term {
  if (!reason) return { short: '—', hint: '未记录成因', tone: 'neutral' };
  return CAUSE[reason] ?? { short: reason.replace(/_/g, ' '), hint: '未收录的成因', tone: 'neutral' };
}

const PROMPT_KIND: Record<string, Term> = {
  identical: { short: '完全一致', hint: '逐字节相同；此时未命中只在上游', tone: 'ok' },
  append_only: { short: '只追加', hint: '上一轮 prompt 是本轮前缀', tone: 'ok' },
  http_only: { short: '仅 HTTP 层', hint: '仅顶层 JSON 布局不同，不是缓存键', tone: 'neutral' },
  system_changed: { short: 'system 变化', hint: 'system 消息被改写', tone: 'danger' },
  tools_order_changed: { short: '工具顺序变化', hint: 'tools 数组顺序调整', tone: 'danger' },
  tools_definition_changed: { short: '工具定义变化', hint: 'tools 内容改写', tone: 'danger' },
  suffix_changed: { short: '尾部变化', hint: '变化位于 prompt 末尾', tone: 'warn' },
  mid_history_changed: { short: '中段变化', hint: '变化位于历史消息中段', tone: 'danger' },
  model_changed: { short: '模型变化', hint: 'model 字段变化', tone: 'danger' },
  cache_control_changed: { short: '缓存标记变化', hint: 'cache_control 位置或数量变化', tone: 'warn' },
  tool_choice_changed: { short: 'tool_choice 变化', hint: 'tool_choice 参与前缀', tone: 'warn' },
  dynamic_content: { short: '动态内容', hint: '前缀含每轮变化的内容', tone: 'danger' },
  first_turn: { short: '首轮', hint: '无上一轮可比', tone: 'neutral' },
  unknown: { short: '未分类', hint: '未归入已知分类', tone: 'neutral' },
};

export function promptKindTerm(kind: string | null | undefined): Term {
  if (!kind) return { short: '—', hint: '无 prompt 对比', tone: 'neutral' };
  return PROMPT_KIND[kind] ?? { short: kind.replace(/_/g, ' '), hint: '未收录的分类', tone: 'neutral' };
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

/** 语义风险：修复动作会不会改变模型看到的内容 */
export function riskTerm(risk: string): Term {
  if (risk === 'none') return { short: '不改语义', hint: 'prompt 不变', tone: 'ok' };
  if (risk === 'low') return { short: '仅顺序', hint: '内容不变，只改顺序', tone: 'warn' };
  return { short: '改变语义', hint: '模型读到的内容会变', tone: 'danger' };
}

/** client id 质量 */
export function clientQualityTerm(quality: string): Term {
  if (quality === 'valid') return { short: 'client 稳定', hint: 'ID 稳定，可 append-only 重挂载', tone: 'ok' };
  if (quality === 'unstable') return { short: 'client 抖动', hint: '同会话中途换 ID', tone: 'warn' };
  if (quality === 'conflict') return { short: 'client 冲突', hint: 'ID 被其他会话占用', tone: 'danger' };
  if (quality === 'fake') return { short: 'client 伪造', hint: 'ID 被大量会话复用', tone: 'danger' };
  return { short: `client ${quality}`, hint: '未知质量等级', tone: 'neutral' };
}

export function confidenceTerm(confidence: string | null | undefined): Term {
  if (confidence === 'high') return { short: '高', hint: '多轮观测支撑', tone: 'ok' };
  if (confidence === 'low') return { short: '低', hint: '样本不足', tone: 'warn' };
  if (confidence === 'none') return { short: '无', hint: '无命中样本', tone: 'neutral' };
  return { short: confidence ?? '未知', hint: '未知置信度', tone: 'neutral' };
}

export function byteSourceLabel(source: string | undefined): string {
  if (source === 'inferred') return '本部署实测';
  if (source === 'declared' || source === 'documented') return '官方文档';
  return '未知来源';
}

/** 修复动作类型：中文短标签；英文标识放在 title 里对日志。 */
const REPAIR_KIND: Record<string, { short: string; hint: string }> = {
  nothing: { short: '无需改动', hint: '本轮无可执行修复' },
  add_breakpoint: { short: '加缓存标记', hint: '稳定前缀末尾加 cache_control' },
  move_breakpoint: { short: '挪缓存标记', hint: 'cache_control 挪到稳定边界' },
  reorder_tools: { short: '恢复工具顺序', hint: 'tools 按上一轮顺序发送，内容不变' },
  keep_unit_prefix: { short: '保住前缀', hint: '共享前缀不动，变化追加到尾部' },
  evict_dynamic_content: { short: '移出动态内容', hint: '时间戳 / request-id 移出前缀' },
  below_minimum: { short: '低于门槛', hint: '前缀短于 provider 最小可缓存长度' },
  provider_side: { short: 'provider 侧', hint: '前缀未变，问题在上游', },
};

export function repairKindTerm(kind: string): { short: string; hint: string } {
  return REPAIR_KIND[kind] ?? { short: kind.replace(/_/g, ' '), hint: '未收录的动作类型' };
}
