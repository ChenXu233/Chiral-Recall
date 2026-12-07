<script setup lang="ts">
import { computed } from 'vue';
import type { Turn } from '../types';

const props = defineProps<{
  turns: Turn[];
  selectedTurn: number;
}>();

const emit = defineEmits<{
  select: [turnNumber: number];
}>();

const ordered = computed(() => [...props.turns].reverse());

function stateLabel(turn: Turn): string {
  if (turn.cache_hit === null) return 'UNKNOWN';
  return turn.cache_hit ? 'HIT' : 'MISS';
}

function stateClass(turn: Turn): string {
  if (turn.cache_hit === null) return 'unknown';
  return turn.cache_hit ? 'hit' : 'miss';
}

function tokens(value: number | undefined): string {
  if (value === undefined) return '—';
  if (value >= 1000) return `${(value / 1000).toFixed(1)}k`;
  return `${value}`;
}

function barWidth(turn: Turn): string | null {
  const input = turn.token_usage?.input_tokens ?? 0;
  const cached = turn.token_usage?.cached_input_tokens ?? 0;
  if (input <= 0) return null;
  return `${Math.min(100, Math.round((cached / input) * 100))}%`;
}

const reasonLabels: Record<string, string> = {
  hit: 'hit',
  partial_hit: 'partial',
  provider_side: 'provider',
  first_turn: 'first',
  no_usage: 'no usage',
  suffix_changed: 'suffix',
  mid_history_changed: 'mid hist',
  system_changed: 'system',
  tools_order_changed: 'tools',
  tools_definition_changed: 'tools',
  model_changed: 'model',
  cache_control_changed: 'cache ctl',
  tool_choice_changed: 'choice',
  dynamic_content: 'dynamic',
  unknown: 'unknown',
};

function reasonLabel(reason: string): string {
  return reasonLabels[reason] ?? reason.replace(/_/g, ' ');
}

function reasonClass(reason: string): string[] {
  const outcomes = ['hit', 'partial_hit', 'provider_side', 'first_turn', 'no_usage', 'unknown'];
  return ['reason-' + reason, outcomes.includes(reason) ? 'outcome' : 'changed'];
}

function reasonTitle(turn: Turn): string {
  const parts = [`cause: ${turn.cache_reason}`];
  if (turn.prompt_diff_kind) parts.push(`prompt diff: ${turn.prompt_diff_kind}`);
  if (turn.provider_cache_miss_reason) parts.push(`provider: ${turn.provider_cache_miss_reason}`);
  return parts.join('\n');
}

function predictionTitle(turn: Turn): string {
  const kind = turn.predicted_unit_kind || 'unknown unit';
  return `Predicted ${turn.predicted_hit_tokens} cached tokens from a ${kind} unit`;
}
</script>

<template>
  <div class="timeline">
    <button
      v-for="t in ordered"
      :key="t.turn_number"
      class="turn"
      :class="{ selected: t.turn_number === selectedTurn }"
      @click="emit('select', t.turn_number)"
    >
      <div class="line1">
        <span class="num">#{{ t.turn_number }}</span>
        <span class="state" :class="stateClass(t)">{{ stateLabel(t) }}</span>
        <span
          v-if="t.cache_reason"
          class="reason"
          :class="reasonClass(t.cache_reason)"
          :title="reasonTitle(t)"
        >
          {{ reasonLabel(t.cache_reason) }}
        </span>
      </div>
      <div class="line2">
        <span class="diff">{{ t.diff_type || '—' }}</span>
        <span v-if="t.optimizer_mode" class="opt">opt {{ t.optimizer_mode }}</span>
      </div>
      <div class="line3">
        <span class="tokens" title="provider-reported cached / prompt tokens">
          C {{ tokens(t.token_usage?.cached_input_tokens) }} / {{ tokens(t.token_usage?.input_tokens) }}
        </span>
        <span
          v-if="t.predicted_hit_tokens"
          class="pred"
          :title="predictionTitle(t)"
        >
          P {{ t.predicted_hit_tokens }}
        </span>
      </div>
      <div v-if="barWidth(t)" class="bar">
        <div class="fill" :style="{ width: barWidth(t) || '0%' }"></div>
      </div>
    </button>

    <div v-if="turns.length === 0" class="empty">
      No turns recorded for this session.
    </div>
  </div>
</template>

<style scoped>
.timeline {
  flex: 1;
  min-height: 0;
  overflow: auto;
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 10px;
}

.turn {
  width: 100%;
  text-align: left;
  padding: 9px 11px;
  background: var(--bg-elevated);
  border: 1px solid var(--border);
  border-radius: 8px;
  color: inherit;
  cursor: pointer;
  transition: border-color 0.12s, background 0.12s;
}

.turn:hover {
  border-color: var(--border-strong);
  background: var(--bg-hover);
}

.turn.selected {
  border-color: var(--accent);
  box-shadow: inset 3px 0 0 var(--accent);
  background: var(--accent-soft);
}

.line1 {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.num {
  font-family: var(--mono);
  font-size: 12px;
  font-weight: 600;
  color: var(--text);
}

.state {
  font-size: 9px;
  font-weight: 700;
  letter-spacing: 0.6px;
  padding: 2px 5px;
  border-radius: 3px;
}

.state.hit {
  background: var(--green-soft);
  color: var(--green);
}

.state.miss {
  background: var(--red-soft);
  color: var(--red);
}

.state.unknown {
  background: rgba(255, 255, 255, 0.06);
  color: var(--text-faint);
}

.reason {
  font-family: var(--mono);
  font-size: 9px;
  font-weight: 600;
  letter-spacing: 0.2px;
  padding: 2px 5px;
  border-radius: 3px;
}

.reason.outcome {
  background: rgba(255, 255, 255, 0.06);
  color: var(--text-dim);
}

.reason.changed {
  background: var(--red-soft);
  color: var(--red);
}

.reason.reason-hit {
  background: var(--green-soft);
  color: var(--green);
}

.reason.reason-partial_hit {
  background: var(--amber-soft);
  color: var(--amber);
}

.reason.reason-provider_side {
  background: var(--purple-soft);
  color: var(--purple);
}

.line2 {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-top: 4px;
}

.diff {
  font-family: var(--mono);
  font-size: 10px;
  color: var(--text-dim);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.opt {
  font-size: 9px;
  color: var(--purple);
  background: var(--purple-soft);
  padding: 1px 5px;
  border-radius: 3px;
  white-space: nowrap;
}

.line3 {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-top: 5px;
  font-family: var(--mono);
  font-size: 10px;
  color: var(--text-faint);
}

.pred {
  color: var(--amber);
}

.bar {
  height: 2px;
  margin-top: 6px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.06);
  overflow: hidden;
}

.fill {
  height: 100%;
  border-radius: 999px;
  background: linear-gradient(90deg, var(--accent), var(--green));
}

.empty {
  padding: 20px 8px;
  color: var(--text-dim);
  font-size: 12px;
  text-align: center;
}
</style>
