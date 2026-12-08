<script setup lang="ts">
import { computed } from 'vue';
import type { Turn } from '../types';
import { causeTerm, hitVerdict, promptKindTerm, unitKindLabel } from '../lib/labels';
import { formatTokens } from '../lib/format';

const props = defineProps<{
  turns: Turn[];
  selectedTurn: number;
}>();

const emit = defineEmits<{
  select: [turnNumber: number];
}>();

/** 最新在上：排查时最近一轮才是要看的。 */
const ordered = computed(() => [...props.turns].sort((a, b) => b.turn_number - a.turn_number));

function cachedRatio(turn: Turn): number {
  const input = turn.token_usage?.input_tokens ?? 0;
  const cached = turn.token_usage?.cached_input_tokens ?? 0;
  return input > 0 ? Math.min(1, cached / input) : 0;
}

function hasUsage(turn: Turn): boolean {
  return (turn.token_usage?.input_tokens ?? 0) > 0;
}

function tooltip(turn: Turn): string {
  const lines = [
    `#${turn.turn_number} · ${hitVerdict(turn).short}`,
    `成因：${causeTerm(turn.cache_reason).hint}`,
  ];
  if (turn.prompt_diff_kind) lines.push(`prompt diff：${promptKindTerm(turn.prompt_diff_kind).hint}`);
  if (turn.provider_cache_miss_reason) lines.push(`provider 自述：${turn.provider_cache_miss_reason}`);
  if (turn.predicted_unit_kind) lines.push(`本地预测单元：${unitKindLabel(turn.predicted_unit_kind)}`);
  return lines.join('\n');
}

/** 成因中文与结果中文撞车时不重复一遍，英文标识已经够看了。 */
function showCauseHint(turn: Turn): boolean {
  const cause = causeTerm(turn.cache_reason).short;
  return cause !== '—' && cause !== hitVerdict(turn).short;
}

function toneClass(tone: string): string {
  return `is-${tone}`;
}
</script>

<template>
  <div class="turn-list cr-scroll">
    <button
      v-for="turn in ordered"
      :key="turn.turn_number"
      class="turn"
      :class="{ 'is-selected': turn.turn_number === selectedTurn }"
      :title="tooltip(turn)"
      @click="emit('select', turn.turn_number)"
    >
      <div class="turn__head">
        <span class="turn__num cr-num">#{{ turn.turn_number }}</span>
        <span
          class="turn__verdict"
          :class="toneClass(hitVerdict(turn).tone)"
        >{{ hitVerdict(turn).short }}</span>
        <span v-if="turn.optimizer_mode" class="cr-chip cr-chip--violet turn__opt">
          优化 {{ turn.optimizer_mode }}
        </span>
      </div>

      <div class="turn__cause">
        <span class="cr-chip cr-chip--mono" :class="toneClass(causeTerm(turn.cache_reason).tone)">
          {{ turn.cache_reason ?? 'no cause' }}
        </span>
        <span v-if="showCauseHint(turn)" class="turn__cause-hint">
          {{ causeTerm(turn.cache_reason).short }}
        </span>
      </div>

      <!-- 「实际」是事实，「预测」是本地估算：两者分开放，不混成一行让人误以为同源 -->
      <div class="turn__tokens">
        <span class="turn__actual">
          实际 <b class="cr-num">{{ formatTokens(turn.token_usage?.cached_input_tokens) }}</b>
          <span class="cr-faint">/</span>
          <span class="cr-num">{{ formatTokens(turn.token_usage?.input_tokens) }}</span>
        </span>
        <span
          v-if="turn.predicted_hit_tokens"
          class="turn__pred cr-num"
          title="本地缓存单元模型预测的命中 token；实际以 usage 为准"
        >预测 {{ formatTokens(turn.predicted_hit_tokens) }}</span>
      </div>

      <span v-if="hasUsage(turn)" class="cr-bar cr-bar--thin turn__bar" :class="toneClass(hitVerdict(turn).tone)">
        <span :style="{ width: `${Math.round(cachedRatio(turn) * 100)}%` }"></span>
      </span>
    </button>

    <div v-if="turns.length === 0" class="cr-empty">
      <p>这个会话还没有记录到轮次。</p>
    </div>
  </div>
</template>

<style scoped>
.turn-list {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: var(--cr-space-3);
}

.turn {
  position: relative;
  display: flex;
  flex-direction: column;
  width: 100%;
  padding: 9px 11px 10px;
  text-align: left;
  color: inherit;
  background: var(--cr-bg-raised);
  border: 1px solid var(--cr-border);
  border-radius: var(--cr-radius-md);
  cursor: pointer;
  transition: background var(--cr-dur-fast) var(--cr-ease),
    border-color var(--cr-dur-fast) var(--cr-ease);
}

.turn:hover {
  background: var(--cr-bg-hover);
  border-color: var(--cr-border-strong);
}

.turn.is-selected {
  background: var(--cr-accent-soft);
  border-color: var(--cr-accent-border);
}

.turn.is-selected::before {
  content: "";
  position: absolute;
  top: 9px;
  bottom: 9px;
  left: -1px;
  width: 3px;
  background: var(--cr-accent);
  border-radius: 0 var(--cr-radius-pill) var(--cr-radius-pill) 0;
}

.turn__head {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
}

.turn__num {
  font-size: var(--cr-text-md);
  font-weight: 700;
  letter-spacing: -0.02em;
}

.turn__verdict {
  padding: 1px 7px;
  font-size: var(--cr-text-2xs);
  font-weight: 700;
  border-radius: var(--cr-radius-pill);
  border: 1px solid transparent;
  white-space: nowrap;
}

.turn__verdict.is-ok {
  color: var(--cr-ok);
  background: var(--cr-ok-soft);
  border-color: var(--cr-ok-border);
}

.turn__verdict.is-warn {
  color: var(--cr-warn);
  background: var(--cr-warn-soft);
  border-color: var(--cr-warn-border);
}

.turn__verdict.is-danger {
  color: var(--cr-danger);
  background: var(--cr-danger-soft);
  border-color: var(--cr-danger-border);
}

.turn__verdict.is-violet {
  color: var(--cr-violet);
  background: var(--cr-violet-soft);
  border-color: var(--cr-violet-border);
}

.turn__verdict.is-neutral {
  color: var(--cr-text-faint);
  background: var(--cr-bg-sunken);
  border-color: var(--cr-border-subtle);
}

.turn__opt {
  margin-left: auto;
}

.turn__cause {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 7px;
  min-width: 0;
}

.turn__cause .cr-chip.is-ok {
  color: var(--cr-ok);
  background: var(--cr-ok-soft);
  border-color: var(--cr-ok-border);
}

.turn__cause .cr-chip.is-warn {
  color: var(--cr-warn);
  background: var(--cr-warn-soft);
  border-color: var(--cr-warn-border);
}

.turn__cause .cr-chip.is-danger {
  color: var(--cr-danger);
  background: var(--cr-danger-soft);
  border-color: var(--cr-danger-border);
}

.turn__cause .cr-chip.is-violet {
  color: var(--cr-violet);
  background: var(--cr-violet-soft);
  border-color: var(--cr-violet-border);
}

.turn__cause .cr-chip.is-neutral {
  color: var(--cr-text-dim);
}

.turn__cause-hint {
  font-size: var(--cr-text-2xs);
  color: var(--cr-text-dim);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.turn__tokens {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: var(--cr-space-2);
  margin-top: 8px;
  font-size: var(--cr-text-2xs);
  color: var(--cr-text-faint);
}

.turn__actual b {
  font-weight: 700;
  color: var(--cr-text);
}

.turn__pred {
  color: var(--cr-text-dim);
}

.turn__bar {
  margin-top: 7px;
}

.turn__bar.is-neutral > span {
  background: var(--cr-border-strong);
}

@media (max-width: 960px) {
  .turn-list {
    flex: 0 0 auto;
    flex-direction: row;
    align-items: stretch;
    max-height: 196px;
    padding: var(--cr-space-2) var(--cr-space-3) var(--cr-space-3);
    overflow-x: auto;
    overflow-y: hidden;
  }

  .turn {
    flex: 0 0 216px;
    width: 216px;
  }

  .turn-list .cr-empty {
    flex: 0 0 100%;
  }
}
</style>
