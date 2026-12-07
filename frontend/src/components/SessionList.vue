<script setup lang="ts">
import { computed, ref } from 'vue';
import type { Session } from '../types';

const props = defineProps<{
  sessions: Session[];
  selectedId: string;
  hasMore?: boolean;
  loading?: boolean;
}>();

const emit = defineEmits<{
  select: [sessionId: string];
  loadMore: [];
}>();

const query = ref('');

const filtered = computed(() => {
  const needle = query.value.trim().toLowerCase();
  if (!needle) return props.sessions;
  return props.sessions.filter((session) =>
    [session.id, session.provider, session.model].some((value) =>
      value.toLowerCase().includes(needle),
    ),
  );
});

function hitRate(session: Session): number | null {
  const total = session.cache_hits + session.cache_misses;
  return total > 0 ? session.cache_hits / total : null;
}

function hitRateLabel(session: Session): string {
  const rate = hitRate(session);
  return rate === null ? '—' : `${Math.round(rate * 100)}%`;
}

function formatTokens(value: number): string {
  if (value >= 1_000_000) return `${(value / 1_000_000).toFixed(1)}M`;
  if (value >= 1_000) return `${(value / 1_000).toFixed(1)}k`;
  return `${value}`;
}

function shortId(id: string): string {
  return id.length > 18 ? `${id.slice(0, 18)}…` : id;
}

function timeAgo(value: string): string {
  const then = new Date(value).getTime();
  if (Number.isNaN(then)) return '';
  const seconds = Math.max(0, Math.floor((Date.now() - then) / 1000));
  if (seconds < 60) return `${seconds}s ago`;
  if (seconds < 3600) return `${Math.floor(seconds / 60)}m ago`;
  if (seconds < 86400) return `${Math.floor(seconds / 3600)}h ago`;
  return `${Math.floor(seconds / 86400)}d ago`;
}
</script>

<template>
  <div class="session-list">
    <div class="search">
      <input
        v-model="query"
        class="search-input"
        type="search"
        placeholder="Search session, provider, model"
        aria-label="Search sessions"
      />
    </div>

    <div class="rows">
      <button
        v-for="s in filtered"
        :key="s.id"
        class="session-card"
        :class="{ selected: s.id === selectedId }"
        :title="s.id"
        @click="emit('select', s.id)"
      >
        <div class="row-top">
          <span class="session-id">{{ shortId(s.id) }}</span>
          <span class="when">{{ timeAgo(s.updated_at) }}</span>
        </div>
        <div class="row-meta">
          <span class="chip provider">{{ s.provider }}</span>
          <span class="chip model">{{ s.model }}</span>
        </div>
        <div class="row-stats">
          <span class="turns">{{ s.turn_count }} turns</span>
          <span class="cached">{{ formatTokens(s.cached_input_tokens) }} / {{ formatTokens(s.input_tokens) }} tok</span>
          <span class="rate" :class="{ empty: hitRate(s) === null }">{{ hitRateLabel(s) }}</span>
        </div>
        <div class="bar" :class="{ muted: hitRate(s) === null }">
          <div
            class="bar-fill"
            :style="{ width: `${Math.round((hitRate(s) ?? 0) * 100)}%` }"
          ></div>
        </div>
      </button>

      <div v-if="filtered.length === 0" class="empty">
        <p v-if="loading">Loading sessions…</p>
        <p v-else-if="query">No session matches “{{ query }}”.</p>
        <p v-else>No sessions recorded yet. Point a client at this proxy to start.</p>
      </div>

      <button
        v-if="hasMore && !query"
        class="load-more"
        :disabled="loading"
        @click="emit('loadMore')"
      >{{ loading ? 'Loading…' : 'Load more' }}</button>
    </div>
  </div>
</template>

<style scoped>
.session-list {
  display: flex;
  flex-direction: column;
  min-height: 0;
  height: 100%;
}

.search {
  padding: 12px;
  border-bottom: 1px solid var(--border);
}

.search-input {
  width: 100%;
  padding: 8px 10px;
  font-size: 12px;
  color: var(--text);
  background: var(--bg);
  border: 1px solid var(--border);
  border-radius: 8px;
  outline: none;
}

.search-input:focus {
  border-color: var(--accent);
  box-shadow: 0 0 0 2px var(--accent-soft);
}

.rows {
  flex: 1;
  overflow: auto;
  padding: 10px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.session-card {
  text-align: left;
  width: 100%;
  padding: 10px 12px;
  background: var(--bg-elevated);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  color: inherit;
  cursor: pointer;
  transition: border-color 0.12s, background 0.12s;
}

.session-card:hover {
  border-color: var(--border-strong);
  background: var(--bg-hover);
}

.session-card.selected {
  border-color: var(--accent);
  background: var(--accent-soft);
}

.row-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.session-id {
  font-family: var(--mono);
  font-size: 12px;
  color: var(--text);
}

.when {
  font-size: 10px;
  color: var(--text-faint);
  white-space: nowrap;
}

.row-meta {
  display: flex;
  gap: 6px;
  margin: 6px 0 8px;
}

.chip {
  font-size: 10px;
  font-weight: 600;
  letter-spacing: 0.3px;
  padding: 2px 6px;
  border-radius: 999px;
  text-transform: uppercase;
}

.chip.provider {
  background: var(--accent-soft);
  color: var(--accent);
}

.chip.model {
  background: var(--green-soft);
  color: var(--green);
  text-transform: none;
}

.row-stats {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 11px;
  color: var(--text-dim);
}

.cached {
  font-family: var(--mono);
  font-size: 10px;
}

.rate {
  margin-left: auto;
  font-family: var(--mono);
  color: var(--accent);
}

.rate.empty {
  color: var(--text-faint);
}

.bar {
  height: 3px;
  margin-top: 7px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.06);
  overflow: hidden;
}

.bar.muted .bar-fill {
  opacity: 0.25;
}

.bar-fill {
  height: 100%;
  border-radius: 999px;
  background: linear-gradient(90deg, var(--accent), var(--green));
  transition: width 0.2s ease;
}

.empty {
  padding: 24px 12px;
  color: var(--text-dim);
  font-size: 12px;
  line-height: 1.6;
  text-align: center;
}

.empty p {
  margin: 0;
}

.load-more {
  width: 100%;
  margin-top: 4px;
  padding: 8px;
  font-size: 11px;
  font-weight: 600;
  color: var(--text-dim);
  background: var(--bg-elevated);
  border: 1px dashed var(--border-strong);
  border-radius: 8px;
  cursor: pointer;
}

.load-more:hover:not(:disabled) {
  color: var(--accent);
  border-color: var(--accent);
}

.load-more:disabled {
  opacity: 0.5;
  cursor: default;
}
</style>
