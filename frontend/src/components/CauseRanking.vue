<script setup lang="ts">
import type { CauseSummary } from '../types';

defineProps<{
  summary: CauseSummary | null;
}>();

function label(reason: string): string {
  return reason.replace(/_/g, ' ');
}

function kindLabel(kind?: string): string {
  return kind ? kind.replace(/_/g, ' ') : '—';
}

function share(wasted: number, total: number): string {
  return total > 0 ? `${Math.round((wasted / total) * 100)}%` : '—';
}
</script>

<template>
  <div class="cause-ranking">
    <template v-if="summary && summary.observed_turns > 0">
      <div class="cause-headline">
        <span class="wasted">{{ summary.wasted_tokens.toLocaleString() }}</span>
        wasted prompt tokens across
        <b>{{ summary.miss_turns }}</b> miss and
        <b>{{ summary.partial_hit_turns }}</b> partial-hit turns
        <span class="muted">
          ({{ summary.hit_turns }} full hit, {{ summary.first_turn_turns }} first turn,
          {{ summary.no_usage_turns }} without usage)
        </span>
      </div>
      <table class="cause-table">
        <thead>
          <tr>
            <th>Cause</th>
            <th>Prompt diff</th>
            <th>Turns</th>
            <th>Wasted tokens</th>
            <th>Share</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="bucket in summary.buckets" :key="bucket.reason + '|' + (bucket.prompt_kind || '')">
            <td>
              <span class="reason" :class="'reason-' + bucket.reason">{{ label(bucket.reason) }}</span>
            </td>
            <td class="kind">{{ kindLabel(bucket.prompt_kind) }}</td>
            <td>{{ bucket.turns }}</td>
            <td>{{ bucket.wasted_tokens.toLocaleString() }}</td>
            <td>{{ share(bucket.wasted_tokens, summary.wasted_tokens) }}</td>
          </tr>
        </tbody>
      </table>
      <p class="note">
        Wasted = prompt tokens the provider did not serve from cache. First turns and turns
        without usage are excluded from the waste total; a partial hit wastes only its uncached tail.
      </p>
    </template>
    <div v-else class="empty">
      No usage-backed turns yet; causes cannot be ranked.
    </div>
  </div>
</template>

<style scoped>
.cause-ranking {
  padding: 16px;
  overflow: auto;
}

.cause-headline {
  font-size: 13px;
  color: #c9d1d9;
  margin-bottom: 14px;
  line-height: 1.5;
}

.cause-headline .wasted {
  font-family: monospace;
  font-size: 18px;
  font-weight: 700;
  color: #f85149;
  margin-right: 4px;
}

.cause-headline .muted {
  color: #8b949e;
}

.cause-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 12px;
}

.cause-table th {
  text-align: left;
  font-size: 10px;
  text-transform: uppercase;
  letter-spacing: 0.5px;
  color: #8b949e;
  padding: 6px 8px;
  border-bottom: 1px solid #30363d;
}

.cause-table td {
  padding: 6px 8px;
  border-bottom: 1px solid #21262d;
  color: #c9d1d9;
}

.cause-table td.kind {
  font-family: monospace;
  color: #8b949e;
}

.reason {
  font-family: monospace;
  font-size: 11px;
  padding: 2px 6px;
  border-radius: 3px;
  background: #30363d55;
  color: #8b949e;
}

.reason.reason-hit {
  background: #23863633;
  color: #3fb950;
}

.reason.reason-partial_hit {
  background: #d2992233;
  color: #d29922;
}

.reason.reason-provider_side {
  background: #a371f733;
  color: #bc8cff;
}

.reason.reason-first_turn,
.reason.reason-no_usage,
.reason.reason-unknown {
  background: #30363d55;
  color: #8b949e;
}

.reason.reason-suffix_changed,
.reason.reason-mid_history_changed,
.reason.reason-system_changed,
.reason.reason-tools_order_changed,
.reason.reason-tools_definition_changed,
.reason.reason-model_changed,
.reason.reason-cache_control_changed,
.reason.reason-tool_choice_changed,
.reason.reason-dynamic_content {
  background: #da363333;
  color: #f85149;
}

.note {
  margin-top: 12px;
  font-size: 11px;
  color: #8b949e;
  line-height: 1.5;
}

.empty {
  color: #8b949e;
  text-align: center;
  padding: 32px;
  font-size: 14px;
}
</style>
