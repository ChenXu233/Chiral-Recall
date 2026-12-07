<script setup lang="ts">
import { computed, ref } from 'vue';
import type { Session } from '../types';
import { formatAgo, formatPercent, formatTokens } from '../lib/format';

const props = defineProps<{
  sessions: Session[];
  total: number;
  selectedId: string;
  hasMore: boolean;
  loading: boolean;
  loadingMore: boolean;
}>();

const emit = defineEmits<{
  select: [sessionId: string];
  loadMore: [];
}>();

type SortKey = 'recent' | 'hit' | 'waste';
const sort = ref<SortKey>('recent');
const query = ref('');

const sortOptions: { key: SortKey; label: string }[] = [
  { key: 'recent', label: '最近' },
  { key: 'hit', label: '命中率' },
  { key: 'waste', label: '浪费' },
];

function hitRate(session: Session): number | null {
  const total = session.cache_hits + session.cache_misses;
  return total > 0 ? session.cache_hits / total : null;
}

function wasted(session: Session): number {
  return Math.max(session.input_tokens - session.cached_input_tokens, 0);
}

const visible = computed(() => {
  const needle = query.value.trim().toLowerCase();
  const rows = needle
    ? props.sessions.filter((session) =>
        [session.id, session.provider, session.model].some((value) =>
          value.toLowerCase().includes(needle),
        ),
      )
    : [...props.sessions];
  if (sort.value === 'hit') {
    rows.sort((a, b) => (hitRate(b) ?? -1) - (hitRate(a) ?? -1));
  } else if (sort.value === 'waste') {
    rows.sort((a, b) => wasted(b) - wasted(a));
  }
  return rows;
});

function shortId(id: string): string {
  return id.length > 22 ? `${id.slice(0, 22)}…` : id;
}

function tone(rate: number | null): string {
  if (rate === null) return 'unknown';
  if (rate >= 0.7) return 'ok';
  if (rate >= 0.3) return 'warn';
  return 'bad';
}
</script>

<template>
  <aside class="sidebar">
    <div class="sidebar__head">
      <label class="cr-sr-only" for="session-search">搜索会话</label>
      <input
        id="session-search"
        v-model="query"
        class="cr-input"
        type="search"
        placeholder="搜索会话 / provider / 模型"
        autocomplete="off"
      />
      <div class="sort" role="group" aria-label="排序方式">
        <button
          v-for="option in sortOptions"
          :key="option.key"
          class="sort__btn"
          :class="{ 'is-active': sort === option.key }"
          @click="sort = option.key"
        >
          {{ option.label }}
        </button>
        <span class="sort__count cr-num">{{ visible.length }}<template v-if="total > sessions.length">/{{ total }}</template></span>
      </div>
    </div>

    <div class="sidebar__list cr-scroll">
      <button
        v-for="session in visible"
        :key="session.id"
        class="session"
        :class="{ 'is-selected': session.id === selectedId }"
        :title="session.id"
        @click="emit('select', session.id)"
      >
        <div class="session__top">
          <span class="session__id cr-mono">{{ shortId(session.id) }}</span>
          <span class="session__when">{{ formatAgo(session.updated_at) }}</span>
        </div>

        <div class="session__meta">
          <span class="cr-chip cr-chip--accent">{{ session.provider }}</span>
          <span class="cr-chip cr-chip--mono">{{ session.model }}</span>
        </div>

        <div class="session__stats">
          <span class="session__rate cr-num" :class="`is-${tone(hitRate(session))}`">
            {{ formatPercent(hitRate(session)) }}
          </span>
          <span class="session__detail cr-num">
            {{ session.turn_count }} 轮 · {{ formatTokens(session.cached_input_tokens) }}/{{ formatTokens(session.input_tokens) }} tok
          </span>
        </div>

        <div class="session__bar" :class="`is-${tone(hitRate(session))}`">
          <span :style="{ width: `${Math.round((hitRate(session) ?? 0) * 100)}%` }"></span>
        </div>
      </button>

      <div v-if="visible.length === 0" class="cr-empty">
        <template v-if="loading">
          <p>正在读取会话…</p>
        </template>
        <template v-else-if="query">
          <p class="cr-empty__title">没有匹配</p>
          <p class="cr-empty__body">“{{ query }}” 没有命中任何会话。</p>
        </template>
        <template v-else>
          <p class="cr-empty__title">还没有会话</p>
          <p class="cr-empty__body">
            把客户端的 base_url 指向本代理，发一次请求，这里就会出现第一轮记录。
          </p>
        </template>
      </div>

      <button
        v-if="hasMore && !query"
        class="load-more"
        :disabled="loadingMore"
        @click="emit('loadMore')"
      >
        {{ loadingMore ? '加载中…' : `加载更多（还有 ${total - sessions.length} 个）` }}
      </button>
    </div>
  </aside>
</template>

<style scoped>
.sidebar {
  display: flex;
  flex-direction: column;
  min-height: 0;
  height: 100%;
  background: var(--cr-bg-panel);
  border-right: 1px solid var(--cr-border);
}

.sidebar__head {
  display: flex;
  flex-direction: column;
  gap: var(--cr-space-2);
  padding: var(--cr-space-3);
  border-bottom: 1px solid var(--cr-border);
}

.sort {
  display: flex;
  align-items: center;
  gap: 2px;
}

.sort__btn {
  padding: 3px 8px;
  font-size: var(--cr-text-xs);
  font-weight: 600;
  color: var(--cr-text-faint);
  background: transparent;
  border: none;
  border-radius: var(--cr-radius-pill);
  cursor: pointer;
}

.sort__btn:hover {
  color: var(--cr-text);
  background: var(--cr-bg-hover);
}

.sort__btn.is-active {
  color: var(--cr-accent);
  background: var(--cr-accent-soft);
}

.sort__count {
  margin-left: auto;
  font-size: var(--cr-text-xs);
  color: var(--cr-text-faint);
}

.sidebar__list {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: var(--cr-space-2);
  padding: var(--cr-space-2) var(--cr-space-3) var(--cr-space-3);
}

.session {
  width: 100%;
  padding: 10px 11px;
  text-align: left;
  color: inherit;
  background: var(--cr-bg-raised);
  border: 1px solid var(--cr-border);
  border-radius: var(--cr-radius-md);
  cursor: pointer;
  transition: border-color var(--cr-dur-fast), background var(--cr-dur-fast),
    box-shadow var(--cr-dur-fast);
}

.session:hover {
  background: var(--cr-bg-hover);
  border-color: var(--cr-border-strong);
}

.session.is-selected {
  background: var(--cr-accent-soft);
  border-color: var(--cr-accent-border);
  box-shadow: var(--cr-shadow-sm);
}

.session__top {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: var(--cr-space-2);
}

.session__id {
  font-size: var(--cr-text-sm);
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.session__when {
  flex: 0 0 auto;
  font-size: var(--cr-text-2xs);
  color: var(--cr-text-faint);
}

.session__meta {
  display: flex;
  gap: var(--cr-space-1);
  margin: 6px 0 7px;
  min-width: 0;
}

.session__stats {
  display: flex;
  align-items: baseline;
  gap: var(--cr-space-2);
}

.session__rate {
  font-size: var(--cr-text-md);
  font-weight: 700;
}

.session__rate.is-ok {
  color: var(--cr-ok);
}

.session__rate.is-warn {
  color: var(--cr-warn);
}

.session__rate.is-bad {
  color: var(--cr-danger);
}

.session__rate.is-unknown {
  color: var(--cr-text-faint);
}

.session__detail {
  font-size: var(--cr-text-2xs);
  color: var(--cr-text-dim);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.session__bar {
  height: 3px;
  margin-top: 7px;
  overflow: hidden;
  background: var(--cr-bg-sunken);
  border-radius: var(--cr-radius-pill);
}

.session__bar span {
  display: block;
  height: 100%;
  border-radius: var(--cr-radius-pill);
  transition: width var(--cr-dur-base) ease;
}

.session__bar.is-ok span {
  background: var(--cr-ok);
}

.session__bar.is-warn span {
  background: var(--cr-warn);
}

.session__bar.is-bad span {
  background: var(--cr-danger);
}

.session__bar.is-unknown span {
  background: var(--cr-border-strong);
}

.load-more {
  width: 100%;
  padding: 8px;
  font-size: var(--cr-text-xs);
  font-weight: 600;
  color: var(--cr-text-dim);
  background: transparent;
  border: 1px dashed var(--cr-border-strong);
  border-radius: var(--cr-radius-md);
  cursor: pointer;
}

.load-more:hover:not(:disabled) {
  color: var(--cr-accent);
  border-color: var(--cr-accent);
}

.load-more:disabled {
  opacity: 0.5;
  cursor: default;
}

/*
 * 窄窗口：三栏塞不下，但把侧栏整个折叠起来又会让人找不到入口。
 * 折中成一条横向滑动的会话带——信息还在，只占一条。
 */
@media (max-width: 960px) {
  .sidebar {
    height: auto;
    max-height: 172px;
    border-right: none;
    border-bottom: 1px solid var(--cr-border);
  }

  .sidebar__head {
    padding: var(--cr-space-2) var(--cr-space-3) 0;
    border-bottom: none;
  }

  .sidebar__list {
    flex: 0 0 auto;
    flex-direction: row;
    align-items: flex-start;
    gap: var(--cr-space-2);
    padding: var(--cr-space-2) var(--cr-space-3) var(--cr-space-3);
    overflow-x: auto;
    overflow-y: hidden;
  }

  .session {
    flex: 0 0 220px;
    width: 220px;
  }

  .sidebar__list .cr-empty,
  .load-more {
    flex: 0 0 auto;
    align-self: center;
    width: auto;
    white-space: nowrap;
  }
}
</style>
