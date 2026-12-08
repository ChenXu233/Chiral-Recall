<script setup lang="ts">
import type { CauseSummary } from '../types';
import { causeTerm, promptKindTerm } from '../lib/labels';
import { formatInt, formatPercent, formatTokens } from '../lib/format';

defineProps<{
  summary: CauseSummary | null;
}>();

function share(wasted: number, total: number): number | null {
  return total > 0 ? wasted / total : null;
}
</script>

<template>
  <div class="causes">
    <template v-if="summary && summary.observed_turns > 0">
      <div class="lede">
        <span class="lede__num cr-num">{{ formatInt(summary.wasted_tokens) }}</span>
        <div class="lede__text">
          <p>prompt token 未被复用。</p>
          <p class="lede__sub">
            {{ summary.miss_turns }} 轮未命中 · {{ summary.partial_hit_turns }} 轮部分命中 ·
            {{ summary.hit_turns }} 轮命中 · {{ summary.first_turn_turns }} 轮首轮 ·
            {{ summary.no_usage_turns }} 轮无 usage
          </p>
        </div>
      </div>

      <table class="cr-table">
        <thead>
          <tr>
            <th>成因</th>
            <th>prompt 变化</th>
            <th class="num">轮次</th>
            <th class="num">浪费 token</th>
            <th>占比</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="bucket in summary.buckets" :key="bucket.reason + '|' + (bucket.prompt_kind || '')">
            <td>
              <div class="cell-cause">
                <span class="cr-chip cr-chip--mono">{{ bucket.reason }}</span>
                <span class="cell-cause__label">{{ causeTerm(bucket.reason).short }}</span>
              </div>
            </td>
            <td>
              <span v-if="bucket.prompt_kind" class="cr-chip cr-chip--mono">
                {{ promptKindTerm(bucket.prompt_kind).short }}
              </span>
              <span v-else class="cr-faint">—</span>
            </td>
            <td class="num cr-num">{{ bucket.turns }}</td>
            <td class="num cr-num is-warn">{{ formatInt(bucket.wasted_tokens) }}</td>
            <td>
              <div class="share">
                <span class="cr-bar cr-bar--thin is-danger share__bar">
                  <span :style="{ width: formatPercent(share(bucket.wasted_tokens, summary.wasted_tokens)) }"></span>
                </span>
                <span class="share__num cr-num">{{ formatPercent(share(bucket.wasted_tokens, summary.wasted_tokens)) }}</span>
              </div>
            </td>
          </tr>
        </tbody>
      </table>

      <p class="cr-note">
        浪费 = provider 未从缓存提供的 prompt token，合计 {{ formatTokens(summary.wasted_tokens) }} tok；
        首轮与无 usage 轮次不计入，部分命中只计未命中的尾段。
      </p>
    </template>

    <div v-else class="cr-empty">
      <p class="cr-empty__title">无可排名的成因</p>
      <p class="cr-empty__body">
        成因排名依赖 provider usage。流式请求需带
        <code>stream_options: {"include_usage": true}</code>。
      </p>
    </div>
  </div>
</template>

<style scoped>
.causes {
  padding: var(--cr-space-5);
}

.lede {
  display: flex;
  align-items: baseline;
  gap: var(--cr-space-3);
  margin-bottom: var(--cr-space-4);
}

.lede__num {
  font-size: var(--cr-text-2xl);
  font-weight: 700;
  line-height: 1;
  color: var(--cr-danger);
}

.lede__text p {
  font-size: var(--cr-text-md);
}

.lede__sub {
  margin-top: 4px;
  font-size: var(--cr-text-xs);
  color: var(--cr-text-dim);
}

.num {
  text-align: right;
  white-space: nowrap;
}

.cell-cause {
  display: flex;
  align-items: center;
  gap: 6px;
}

.cell-cause__label {
  font-size: var(--cr-text-xs);
  color: var(--cr-text-dim);
}

.share {
  display: flex;
  align-items: center;
  gap: var(--cr-space-2);
  min-width: 120px;
}

.share__bar {
  flex: 1;
}

.share__num {
  font-size: var(--cr-text-xs);
  color: var(--cr-text-dim);
}

.is-warn {
  color: var(--cr-warn);
}
</style>
