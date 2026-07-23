<script setup lang="ts">
import type { Turn } from '../types';

defineProps<{
  turns: Turn[];
  selectedTurn: number;
}>();

const emit = defineEmits<{
  select: [turnNumber: number];
}>();
</script>

<template>
  <div class="timeline">
    <div
      v-for="t in [...turns].reverse()"
      :key="t.turn_number"
      class="turn-item"
      :class="{ selected: t.turn_number === selectedTurn }"
      @click="emit('select', t.turn_number)"
    >
      <div class="turn-header">
        <span class="turn-number">#{{ t.turn_number }}</span>
        <span
          class="cache-badge"
          :class="t.cache_hit ? 'hit' : 'miss'"
        >
          {{ t.cache_hit ? 'HIT' : 'MISS' }}
        </span>
      </div>
      <div class="turn-diff-type">{{ t.diff_type }}</div>
    </div>
    <div v-if="turns.length === 0" class="empty">
      No turns recorded
    </div>
  </div>
</template>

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
