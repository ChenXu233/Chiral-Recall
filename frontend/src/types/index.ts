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
