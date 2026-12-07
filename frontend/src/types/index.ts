export interface Session {
  id: string;
  provider: string;
  model: string;
  turn_count: number;
  cache_hits: number;
  cache_misses: number;
  cache_unknown: number;
  client_quality?: string;
  client_aliases?: number;
  client_conflicts?: number;
  input_tokens: number;
  output_tokens: number;
  cached_input_tokens: number;
  cache_creation_input_tokens: number;
  created_at: string;
  updated_at: string;
}

export interface Turn {
  id: string;
  session_id: string;
  turn_number: number;
  timestamp: string;
  cache_hit: boolean | null;
  simulated_hit: boolean;
  predicted_hit_tokens: number;
  predicted_unit_id?: string;
  predicted_unit_kind?: string;
  prompt_diff_kind?: string;
  cache_reason?: string;
  provider_cache_miss_reason?: string;
  optimizer_mode?: string;
  optimizer_reason?: string;
  diff_type: string;
  token_usage?: {
    input_tokens: number;
    output_tokens: number;
    cached_input_tokens: number;
    cache_creation_input_tokens?: number;
  };
}

export interface DiffResult {
  diff_type: string;
  hunks: string[];
  raw: string;
  stats: {
    insertions: number;
    deletions: number;
    lines: number;
  };
  optimizable?: boolean | null;
}

export interface SessionDetail {
  session: Session;
  turns: Turn[];
}

export interface PromptDiffDivergence {
  path: string;
  message_index?: number;
  tool_index?: number;
  char_offset: number;
  old?: string;
  new?: string;
}

export interface KindCalibration {
  turns: number;
  over_turns: number;
  under_turns: number;
  exact_turns: number;
  predicted_hit_tokens: number;
  actual_hit_tokens: number;
  abs_error_tokens: number;
}

export interface Calibration {
  turns: number;
  observed_turns: number;
  predicted_turns: number;
  hit_turns_predicted: number;
  hit_turns_actual: number;
  hit_class_correct: number;
  exact_turns: number;
  over_turns: number;
  under_turns: number;
  predicted_hit_tokens: number;
  actual_hit_tokens: number;
  prompt_tokens: number;
  abs_error_tokens: number;
  max_abs_error_tokens: number;
  coverage: number;
  actual_hit_rate: number;
  predicted_hit_rate: number;
  mean_abs_error_tokens: number;
  abs_error_ratio: number;
  bias_tokens: number;
  bias_ratio: number;
  hit_accuracy: number;
  by_kind?: Record<string, KindCalibration>;
  block_alignment?: Record<string, number>;
  suggested_block?: number;
  suggested_block_share?: number;
  hints?: string[];
}

export interface CostBreakdown {
  currency: string;
  actual: number;
  full: number;
  saved: number;
  wasted: number;
  prompt_tokens: number;
  cached_input_tokens: number;
  cache_write_tokens: number;
  uncached_input_tokens: number;
  output_tokens: number;
}

export interface CostPricing {
  currency: string;
  input_per_m: number;
  cached_input_per_m: number;
  cache_write_per_m: number;
  output_per_m: number;
}

export interface TurnCost {
  turn_number: number;
  cost: CostBreakdown;
}

export interface CostResponse {
  session_id: string;
  enabled: boolean;
  pricing: CostPricing;
  session: CostBreakdown;
  turns: TurnCost[];
}

export interface OptimizerPreviewResult {
  turn_id: string;
  mode: string;
  baseline_turn?: number;
  baseline_age_seconds?: number;
  baseline_skip?: string;
  preview: {
    mode: string;
    applied: boolean;
    changed: boolean;
    reason?: string;
    risk?: string;
    reordered_tools?: number;
    appended_messages?: number;
  };
  prompt_diff?: PromptDiffResult;
  byte_diff?: DiffResult;
}

export interface CauseBucket {
  reason: string;
  prompt_kind?: string;
  turns: number;
  prompt_tokens: number;
  cached_tokens: number;
  wasted_tokens: number;
}

export interface CauseSummary {
  session_id: string;
  turns: number;
  observed_turns: number;
  hit_turns: number;
  partial_hit_turns: number;
  miss_turns: number;
  first_turn_turns: number;
  no_usage_turns: number;
  prompt_tokens: number;
  cached_tokens: number;
  wasted_tokens: number;
  buckets: CauseBucket[];
}

export interface CauseResponse {
  session_id: string;
  causes: CauseSummary;
}

export interface CalibrationResponse {
  session_id: string;
  calibration: Calibration;
}

export interface PromptDiffResult {
  kind: string;
  first_divergence?: PromptDiffDivergence;
  changes?: string[];
  prompt_equal: boolean;
  raw_equal: boolean;
}

/** What a session's observed usage proves about the provider's cache. */
export interface CacheRule {
  provider: string;
  family: string;
  model: string;
  min_cache_tokens: number;
  min_source: string;
  block_tokens: number;
  block_source: string;
  max_breakpoints: number;
  explicit_markers: boolean;
  /** True when the provider reports exact cached lengths, so no block applies. */
  exact_hits: boolean;
  ttl_seconds?: number;
  notes: string[];
}

export interface CacheInference {
  provider: string;
  model: string;
  family: string;
  samples: number;
  hit_samples: number;
  /** Provider reports exact lengths: the divisor scan is skipped on purpose. */
  exact_hits?: boolean;
  block_upper_tokens?: number;
  block_divisors?: number[];
  block_source?: string;
  min_cache_tokens_upper?: number;
  min_cache_tokens_lower?: number;
  ttl_lower_seconds?: number;
  ttl_upper_seconds?: number;
  ttl_reason?: string;
  stable_prefix_bytes?: number;
  boundary_tokens?: number;
  tokens_per_byte?: number;
  confidence: string;
  evidence?: string[];
  warnings?: string[];
}

export interface CacheRuleResponse {
  session_id: string;
  adapter?: string;
  provider: string;
  model: string;
  rule: CacheRule;
  effective: CacheRule;
  inferred: CacheInference;
  turns?: number;
}

export interface RepairAction {
  kind: string;
  summary: string;
  detail?: string;
  semantic_risk: string;
  expected_recovered_tokens: number;
  blocker?: string;
  path?: string;
  message_index?: number;
  tool_index?: number;
}

export interface RepairPlan {
  provider: string;
  model: string;
  family: string;
  prompt_tokens: number;
  cached_tokens: number;
  wasted_tokens: number;
  recoverable_tokens: number;
  stable_prefix_bytes?: number;
  stable_boundary_tokens?: number;
  stable_message_index: number;
  existing_breakpoints?: { path: string; message_index?: number; tool_index?: number }[];
  actions: RepairAction[];
  notes?: string[];
}

export interface RepairPlanResponse {
  turn_id: string;
  plan: RepairPlan;
  inferred: CacheInference;
}
