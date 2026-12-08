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
  return id.length > 20 ? `${id.slice(0, 20)}…` : id;
}

function tone(rate: number | null): string {
  if (rate === null) return 'faint';
  if (rate >= 0.7) return 'ok';
  if (rate >= 0.3) return 'warn';
  return 'danger';
}
</script>

<template>
  <aside class="sidebar">
    <div class="sidebar__head">
      <div class="search">
        <svg class="search__icon" viewBox="0 0 16 16" aria-hidden="true">
          <circle cx="7" cy="7" r="4.6" fill="none" stroke="currentColor" stroke-width="1.5" />
          <path d="M10.6 10.6 14 14" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
        </svg>
        <label class="cr-sr-only" for="session-search">搜索会话</label>
        <input
          id="session-search"
          v-model="query"
          class="cr-input search__input"
          type="search"
          placeholder="搜索会话 / provider / 模型"
          autocomplete="off"
        />
      </div>
      <div class="sidebar__controls">
        <div class="cr-segmented" role="group" aria-label="排序方式">
          <button
            v-for="option in sortOptions"
            :key="option.key"
            class="cr-segmented__btn"
            :class="{ 'is-active': sort === option.key }"
            @click="sort = option.key"
          >
            {{ option.label }}
          </button>
        </div>
        <span class="sidebar__count cr-num">
          {{ visible.length }}<template v-if="total > sessions.length">/{{ total }}</template>
        </span>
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
          <span class="cr-chip cr-chip--mono session__model">{{ session.model }}</span>
        </div>

        <!-- 命中率是这张卡片唯一要一眼读到的东西，所以给它最大的字和一根条 -->
        <div class="session__stats">
          <span class="session__rate cr-num" :class="`is-${tone(hitRate(session))}`">
            {{ formatPercent(hitRate(session)) }}
          </span>
          <span class="session__detail">
            <span class="cr-num">{{ session.turn_count }}</span> 轮
            <span class="session__sep">·</span>
            <span class="cr-num">{{ formatTokens(session.cached_input_tokens) }}</span>/<span class="cr-num">{{ formatTokens(session.input_tokens) }}</span> tok
          </span>
        </div>

        <span class="cr-bar cr-bar--thin session__bar" :class="`is-${tone(hitRate(session))}`">
          <span :style="{ width: `${Math.round((hitRate(session) ?? 0) * 100)}%` }"></span>
        </span>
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

.search {
  position: relative;
}

.search__icon {
  position: absolute;
  top: 50%;
  left: 10px;
  width: 14px;
  height: 14px;
  color: var(--cr-text-faint);
  transform: translateY(-50%);
  pointer-events: none;
}

.search__input {
  padding-left: 30px;
}

.sidebar__controls {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--cr-space-2);
}

.sidebar__count {
  font-size: var(--cr-text-xs);
  color: var(--cr-text-faint);
}

.sidebar__list {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: var(--cr-space-2);
  padding: var(--cr-space-3);
}

.session {
  position: relative;
  display: flex;
  flex-direction: column;
  width: 100%;
  padding: 11px 12px 12px;
  text-align: left;
  color: inherit;
  background: var(--cr-bg-raised);
  border: 1px solid var(--cr-border);
  border-radius: var(--cr-radius-md);
  cursor: pointer;
  transition: border-color var(--cr-dur-fast) var(--cr-ease),
    background var(--cr-dur-fast) var(--cr-ease),
    box-shadow var(--cr-dur-fast) var(--cr-ease);
}

.session:hover {
  background: var(--cr-bg-hover);
  border-color: var(--cr-border-strong);
}

/* 选中态用左侧一条强调线 + 极淡的底，不用整块蓝底把内容压掉 */
.session.is-selected {
  background: var(--cr-accent-soft);
  border-color: var(--cr-accent-border);
}

.session.is-selected::before {
  content: "";
  position: absolute;
  top: 10px;
  bottom: 10px;
  left: -1px;
  width: 3px;
  background: var(--cr-accent);
  border-radius: 0 var(--cr-radius-pill) var(--cr-radius-pill) 0;
}

.session__top {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: var(--cr-space-2);
}

.session__id {
  font-size: var(--cr-text-xs);
  font-weight: 600;
  color: var(--cr-text-dim);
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
  gap: 5px;
  margin: 7px 0 9px;
  min-width: 0;
}

.session__model {
  min-width: 0;
}

.session__stats {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: var(--cr-space-2);
}

.session__rate {
  font-size: var(--cr-text-lg);
  font-weight: 700;
  letter-spacing: -0.03em;
}

.session__rate.is-ok {
  color: var(--cr-ok);
}

.session__rate.is-warn {
  color: var(--cr-warn);
}

.session__rate.is-danger {
  color: var(--cr-danger);
}

.session__rate.is-faint {
  color: var(--cr-text-faint);
}

.session__detail {
  font-size: var(--cr-text-2xs);
  color: var(--cr-text-dim);
  white-space: nowrap;
}

.session__sep {
  margin: 0 3px;
  color: var(--cr-text-faint);
}

.session__bar {
  margin-top: 8px;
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
  /*
   * 窄窗口下侧栏变成一条横向会话带。max-height 必须够放下「搜索 + 排序 + 一张卡」，
   * 否则列表会溢出压到下面的会话头上（原来 178px 就会压住会话 id 那一行）。
   */
  .sidebar {
    height: auto;
    max-height: none;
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
    align-items: stretch;
    gap: var(--cr-space-2);
    padding: var(--cr-space-2) var(--cr-space-3) var(--cr-space-3);
    overflow-x: auto;
    overflow-y: hidden;
  }

  .session {
    flex: 0 0 224px;
    width: 224px;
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
