/**
 * 术语 → 短语。
 *
 * 界面保留英文标识（provider 字段、prompt_diff kind），便于对照日志与 API。
 * 只给短语，不做注解。
 */

export interface Term {
  /** 紧凑显示，贴在徽片上 */
  short: string;
  /** 视觉语气，决定用哪个语义色 */
  tone: 'neutral' | 'accent' | 'ok' | 'warn' | 'danger' | 'violet';
}

/** 单轮结果：命中 / 部分命中 / 未命中 / 没有 usage */
export function hitVerdict(turn: {
  cache_hit: boolean | null;
  token_usage?: { cached_input_tokens: number; input_tokens: number };
}): Term {
  if (turn.cache_hit === null) return { short: '无数据', tone: 'neutral' };
  if (turn.cache_hit) {
    const cached = turn.token_usage?.cached_input_tokens ?? 0;
    const input = turn.token_usage?.input_tokens ?? 0;
    if (input > 0 && cached < input) return { short: '部分命中', tone: 'warn' };
    return { short: '命中', tone: 'ok' };
  }
  return { short: '未命中', tone: 'danger' };
}

const CAUSE: Record<string, Term> = {
  hit: { short: '前缀命中', tone: 'ok' },
  partial_hit: { short: '部分命中', tone: 'warn' },
  provider_side: { short: 'provider 侧', tone: 'violet' },
  first_turn: { short: '首轮', tone: 'neutral' },
  no_usage: { short: '无 usage', tone: 'neutral' },
  suffix_changed: { short: '尾部改写', tone: 'danger' },
  mid_history_changed: { short: '中段改写', tone: 'danger' },
  system_changed: { short: 'system 变化', tone: 'danger' },
  tools_order_changed: { short: '工具顺序', tone: 'danger' },
  tools_definition_changed: { short: '工具定义', tone: 'danger' },
  model_changed: { short: '换模型', tone: 'danger' },
  cache_control_changed: { short: '缓存标记', tone: 'danger' },
  tool_choice_changed: { short: 'tool_choice', tone: 'danger' },
  dynamic_content: { short: '动态内容', tone: 'danger' },
  unknown: { short: '未知', tone: 'neutral' },
};

export function causeTerm(reason: string | null | undefined): Term {
  if (!reason) return { short: '—', tone: 'neutral' };
  return CAUSE[reason] ?? { short: reason.replace(/_/g, ' '), tone: 'neutral' };
}

const PROMPT_KIND: Record<string, Term> = {
  identical: { short: '完全一致', tone: 'ok' },
  append_only: { short: '只追加', tone: 'ok' },
  http_only: { short: '仅 HTTP 层', tone: 'neutral' },
  system_changed: { short: 'system 变化', tone: 'danger' },
  tools_order_changed: { short: '工具顺序变化', tone: 'danger' },
  tools_definition_changed: { short: '工具定义变化', tone: 'danger' },
  suffix_changed: { short: '尾部变化', tone: 'warn' },
  mid_history_changed: { short: '中段变化', tone: 'danger' },
  model_changed: { short: '模型变化', tone: 'danger' },
  cache_control_changed: { short: '缓存标记变化', tone: 'warn' },
  tool_choice_changed: { short: 'tool_choice 变化', tone: 'warn' },
  dynamic_content: { short: '动态内容', tone: 'danger' },
  first_turn: { short: '首轮', tone: 'neutral' },
  unknown: { short: '未分类', tone: 'neutral' },
};

export function promptKindTerm(kind: string | null | undefined): Term {
  if (!kind) return { short: '—', tone: 'neutral' };
  return PROMPT_KIND[kind] ?? { short: kind.replace(/_/g, ' '), tone: 'neutral' };
}

/** 缓存单元类型（本地预测模型的内部概念） */
export function unitKindLabel(kind: string | null | undefined): string {
  if (!kind) return '未知单元';
  const map: Record<string, string> = {
    request_end: '请求结尾单元',
    output_end: '输出结尾单元',
    common_prefix: '公共前缀单元',
    fixed_interval: '固定间隔单元',
    unknown: '未归类',
  };
  return map[kind] ?? kind.replace(/_/g, ' ');
}

/** 语义风险：修复动作会不会改变模型看到的内容 */
export function riskTerm(risk: string): Term {
  if (risk === 'none') return { short: '不改语义', tone: 'ok' };
  if (risk === 'low') return { short: '仅顺序', tone: 'warn' };
  return { short: '改变语义', tone: 'danger' };
}

/** client id 质量 */
export function clientQualityTerm(quality: string): Term {
  if (quality === 'valid') return { short: 'client 稳定', tone: 'ok' };
  if (quality === 'unstable') return { short: 'client 抖动', tone: 'warn' };
  if (quality === 'conflict') return { short: 'client 冲突', tone: 'danger' };
  if (quality === 'fake') return { short: 'client 伪造', tone: 'danger' };
  return { short: `client ${quality}`, tone: 'neutral' };
}

export function confidenceTerm(confidence: string | null | undefined): Term {
  if (confidence === 'high') return { short: '高', tone: 'ok' };
  if (confidence === 'low') return { short: '低', tone: 'warn' };
  if (confidence === 'none') return { short: '无', tone: 'neutral' };
  return { short: confidence ?? '未知', tone: 'neutral' };
}

export function byteSourceLabel(source: string | undefined): string {
  if (source === 'inferred') return '本部署实测';
  if (source === 'declared' || source === 'documented') return '官方文档';
  return '未知来源';
}

/** 修复动作类型：中文短标签；英文标识放在 title 里对日志。 */
const REPAIR_KIND: Record<string, string> = {
  nothing: '无需改动',
  add_breakpoint: '加缓存标记',
  move_breakpoint: '挪缓存标记',
  reorder_tools: '恢复工具顺序',
  keep_unit_prefix: '保住前缀',
  evict_dynamic_content: '移出动态内容',
  below_minimum: '低于门槛',
  provider_side: 'provider 侧',
};

export function repairKindTerm(kind: string): string {
  return REPAIR_KIND[kind] ?? kind.replace(/_/g, ' ');
}
