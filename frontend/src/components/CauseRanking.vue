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
          <p>个 prompt token 没被缓存复用。</p>
          <p class="lede__sub">
            来自 {{ summary.miss_turns }} 轮未命中、{{ summary.partial_hit_turns }} 轮部分命中；
            另有 {{ summary.hit_turns }} 轮完整命中、{{ summary.first_turn_turns }} 轮首轮、
            {{ summary.no_usage_turns }} 轮没有 usage。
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
                <span class="share__bar">
                  <span :style="{ width: formatPercent(share(bucket.wasted_tokens, summary.wasted_tokens)) }"></span>
                </span>
                <span class="share__num cr-num">{{ formatPercent(share(bucket.wasted_tokens, summary.wasted_tokens)) }}</span>
              </div>
            </td>
          </tr>
        </tbody>
      </table>

      <p class="cr-note">
        浪费 = provider 没从缓存里给的 prompt token。首轮与没有 usage 的轮次不计入合计；
        部分命中只算没命中的那一段尾巴。共 {{ formatTokens(summary.wasted_tokens) }} token。
      </p>
    </template>

    <div v-else class="cr-empty">
      <p class="cr-empty__title">还没有能排名的成因</p>
      <p class="cr-empty__body">
        成因排名依赖 provider 返回的 usage。流式请求记得带
        <code>stream_options: {"include_usage": true}</code>，否则这一轮只会是「无 usage」。
      </p>
    </div>
  </div>
</template>

<style scoped>
.causes {
  padding: var(--cr-space-4);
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
  height: 4px;
  overflow: hidden;
  background: var(--cr-bg-sunken);
  border-radius: var(--cr-radius-pill);
}

.share__bar span {
  display: block;
  height: 100%;
  background: var(--cr-danger);
  border-radius: var(--cr-radius-pill);
}

.share__num {
  font-size: var(--cr-text-xs);
  color: var(--cr-text-dim);
}

.is-warn {
  color: var(--cr-warn);
}
</style>
