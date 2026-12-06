export interface Session {
  id: string;
  provider: string;
  model: string;
  turn_count: number;
  cache_hits: number;
  cache_misses: number;
  cache_unknown: number;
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

export interface PromptDiffResult {
  kind: string;
  first_divergence?: PromptDiffDivergence;
  changes?: string[];
  prompt_equal: boolean;
  raw_equal: boolean;
}
