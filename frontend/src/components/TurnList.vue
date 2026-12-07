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

      <div class="turn__tokens">
        <span class="cr-num">
          实际 {{ formatTokens(turn.token_usage?.cached_input_tokens) }}/{{ formatTokens(turn.token_usage?.input_tokens) }}
        </span>
        <span v-if="turn.predicted_hit_tokens" class="turn__pred cr-num" title="本地缓存单元模型预测的命中 token；实际以 usage 为准">
          预测 {{ formatTokens(turn.predicted_hit_tokens) }}
        </span>
      </div>

      <div class="turn__bar">
        <span :style="{ width: `${Math.round(cachedRatio(turn) * 100)}%` }"></span>
      </div>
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
  padding: var(--cr-space-2) var(--cr-space-3) var(--cr-space-3);
}

.turn {
  width: 100%;
  padding: 8px 10px;
  text-align: left;
  color: inherit;
  background: var(--cr-bg-raised);
  border: 1px solid var(--cr-border);
  border-left: 3px solid transparent;
  border-radius: var(--cr-radius-sm);
  cursor: pointer;
  transition: background var(--cr-dur-fast), border-color var(--cr-dur-fast);
}

.turn:hover {
  background: var(--cr-bg-hover);
  border-color: var(--cr-border-strong);
}

.turn.is-selected {
  background: var(--cr-accent-soft);
  border-color: var(--cr-accent-border);
  border-left-color: var(--cr-accent);
}

.turn__head {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.turn__num {
  font-size: var(--cr-text-sm);
  font-weight: 700;
}

.turn__verdict {
  padding: 1px 6px;
  font-size: var(--cr-text-2xs);
  font-weight: 700;
  border-radius: var(--cr-radius-xs);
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
  margin-top: 5px;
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
  margin-top: 5px;
  font-size: var(--cr-text-2xs);
  color: var(--cr-text-faint);
}

.turn__pred {
  color: var(--cr-warn);
}

.turn__bar {
  height: 2px;
  margin-top: 6px;
  overflow: hidden;
  background: var(--cr-bg-sunken);
  border-radius: var(--cr-radius-pill);
}

.turn__bar span {
  display: block;
  height: 100%;
  background: linear-gradient(90deg, var(--cr-accent), var(--cr-ok));
  border-radius: var(--cr-radius-pill);
}

@media (max-width: 960px) {
  .turn-list {
    flex: 0 0 auto;
    flex-direction: row;
    align-items: flex-start;
    max-height: 190px;
    padding: var(--cr-space-2) var(--cr-space-3) var(--cr-space-3);
    overflow-x: auto;
    overflow-y: hidden;
  }

  .turn {
    flex: 0 0 210px;
    width: 210px;
  }

  .turn-list .cr-empty {
    flex: 0 0 100%;
  }
}
</style>
