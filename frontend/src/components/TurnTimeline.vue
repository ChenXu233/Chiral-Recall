<script setup lang="ts">
import type { Turn } from '../types';

defineProps<{
  turns: Turn[];
  selectedTurn: number;
}>();

const emit = defineEmits<{
  select: [turnNumber: number];
}>();

function predictionTitle(turn: Turn): string {
  const kind = turn.predicted_unit_kind || 'unknown unit';
  return `Predicted ${turn.predicted_hit_tokens} cached tokens from a ${kind} unit`;
}
</script>

<template>
  <div class="timeline">
    <div
      v-for="t in [...turns].reverse()"
      :key="t.turn_number"
      class="turn-item"
      :class="{
        selected: t.turn_number === selectedTurn,
        'optimizable-miss': !t.cache_hit && isOptimizable(t.diff_type),
      }"
      @click="emit('select', t.turn_number)"
    >
      <div class="turn-header">
        <span class="turn-number">#{{ t.turn_number }}</span>
        <span
          class="cache-badge"
          :class="t.cache_hit === null ? 'unknown' : (t.cache_hit ? 'hit' : 'miss')"
        >
          {{ t.cache_hit === null ? 'UNKNOWN' : (t.cache_hit ? 'HIT' : 'MISS') }}
        </span>
        <span
          class="sim-badge"
          :class="t.simulated_hit ? 'sim-hit' : 'sim-miss'"
        >
          SIM:{{ t.simulated_hit ? 'HIT' : 'MISS' }}
        </span>
        <span
          v-if="t.predicted_hit_tokens"
          class="pred-badge"
          :title="predictionTitle(t)"
        >
          P:{{ t.predicted_hit_tokens }}
        </span>
        <span
          v-if="t.token_usage?.cached_input_tokens"
          class="actual-badge"
          title="provider-reported cached tokens"
        >
          C:{{ t.token_usage.cached_input_tokens }}
        </span>
      </div>
      <div class="turn-diff-type">{{ t.diff_type || '—' }}</div>
    </div>
    <div v-if="turns.length === 0" class="empty">
      No turns recorded
    </div>
  </div>
</template>

<script lang="ts">
function isOptimizable(diffType: string): boolean {
  return [
    'whitespace_only',
    'structure_order_changed',
    'tools_order_changed',
    'messages_order_changed',
    'message_content_changed',
    'dynamic_content',
  ].includes(diffType);
}
</script>

<style scoped>
.timeline {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.turn-item {
  background: #161b22;
  border: 1px solid #30363d;
  border-radius: 6px;
  padding: 10px 12px;
  cursor: pointer;
  transition: border-color 0.15s;
}

.turn-item:hover {
  border-color: #58a6ff;
}

.turn-item.selected {
  border-color: #58a6ff;
}

.turn-item.optimizable-miss {
  border-color: #d29922;
}

.turn-header {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 4px;
}

.turn-number {
  font-family: monospace;
  font-size: 13px;
  font-weight: 600;
  color: #c9d1d9;
}

.cache-badge {
  font-size: 10px;
  font-weight: 700;
  padding: 2px 6px;
  border-radius: 3px;
  letter-spacing: 0.5px;
}

.cache-badge.hit {
  background: #238636;
  color: #ffffff;
}

.cache-badge.miss {
  background: #da3633;
  color: #ffffff;
}

.cache-badge.unknown {
  background: #30363d;
  color: #8b949e;
}

.sim-badge {
  font-size: 9px;
  font-weight: 600;
  padding: 1px 4px;
  border-radius: 2px;
  letter-spacing: 0.3px;
}

.sim-hit {
  background: #23863633;
  color: #3fb950;
}

.sim-miss {
  background: #da363333;
  color: #f85149;
}

.pred-badge {
  font-size: 9px;
  font-weight: 600;
  padding: 1px 4px;
  border-radius: 2px;
  background: #d2992233;
  color: #d29922;
}

.actual-badge {
  font-size: 9px;
  font-weight: 600;
  padding: 1px 4px;
  border-radius: 2px;
  background: #1f6feb33;
  color: #58a6ff;
}

.turn-diff-type {
  font-size: 12px;
  color: #8b949e;
  font-family: monospace;
}

.empty {
  color: #8b949e;
  text-align: center;
  padding: 24px;
  font-size: 14px;
}
</style>
