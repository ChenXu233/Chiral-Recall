<script setup lang="ts">
import type { Session } from '../types';

defineProps<{
  sessions: Session[];
  selectedId: string;
}>();

const emit = defineEmits<{
  select: [sessionId: string];
}>();

function hitRate(session: Session): string {
  const total = session.cache_hits + session.cache_misses;
  if (total === 0) return '0.0%';
  return ((session.cache_hits / total) * 100).toFixed(1) + '%';
}
</script>

<template>
  <div class="session-list">
    <div
      v-for="s in sessions"
      :key="s.id"
      class="session-card"
      :class="{ selected: s.id === selectedId }"
      @click="emit('select', s.id)"
    >
      <div class="session-id">{{ s.id }}</div>
      <div class="session-meta">
        <span class="badge provider">{{ s.provider }}</span>
        <span class="badge model">{{ s.model }}</span>
      </div>
      <div class="session-stats">
        <span class="stat">{{ s.turn_count }} turns</span>
        <span class="stat hit-rate">Hit {{ hitRate(s) }}</span>
      </div>
    </div>
    <div v-if="sessions.length === 0" class="empty">
      No sessions found
    </div>
  </div>
</template>

<style scoped>
.session-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 8px;
}

.session-card {
  background: #161b22;
  border: 1px solid #30363d;
  border-radius: 6px;
  padding: 12px;
  cursor: pointer;
  transition: border-color 0.15s;
}

.session-card:hover {
  border-color: #58a6ff;
}

.session-card.selected {
  border-color: #58a6ff;
}

.session-id {
  font-family: monospace;
  font-size: 13px;
  color: #c9d1d9;
  margin-bottom: 6px;
  word-break: break-all;
}

.session-meta {
  display: flex;
  gap: 6px;
  margin-bottom: 8px;
}

.badge {
  font-size: 11px;
  padding: 2px 6px;
  border-radius: 3px;
}

.provider {
  background: #1f6feb33;
  color: #58a6ff;
}

.model {
  background: #23863633;
  color: #3fb950;
}

.session-stats {
  display: flex;
  justify-content: space-between;
  font-size: 12px;
  color: #8b949e;
}

.stat.hit-rate {
  color: #58a6ff;
}

.empty {
  color: #8b949e;
  text-align: center;
  padding: 24px;
  font-size: 14px;
}
</style>
