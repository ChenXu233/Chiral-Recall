<script setup lang="ts">
import { computed } from 'vue';
import type { Calibration, KindCalibration } from '../types';
import { unitKindLabel } from '../lib/labels';
import { formatPercent, formatTokens } from '../lib/format';

const props = defineProps<{
  calibration: Calibration | null;
}>();

const kindRows = computed(() => {
  const byKind = props.calibration?.by_kind;
  if (!byKind) return [];
  return Object.entries(byKind)
    .map(([kind, stats]) => ({ kind, stats }))
    .sort((a, b) => b.stats.turns - a.stats.turns);
});

const alignment = computed(() => {
  const map = props.calibration?.block_alignment;
  if (!map) return [];
  return Object.entries(map)
    .map(([block, share]) => ({ block: Number(block), share }))
    .sort((a, b) => b.share - a.share || a.block - b.block)
    .slice(0, 3);
});

function meanAbs(stats: KindCalibration): number {
  return stats.turns > 0 ? stats.abs_error_tokens / stats.turns : 0;
}

function biasTone(value: number): string {
  if (value > 50) return 'danger';
  if (value < -50) return 'warn';
  return 'ok';
}

const biasWords = computed(() => {
  const value = props.calibration?.bias_tokens ?? 0;
  if (value > 50) return '预测偏高：本地模型以为能命中，实际没有。';
  if (value < -50) return '预测偏低：实际命中比本地模型算的更多。';
  return '预测基本无偏。';
});
</script>

<template>
  <div class="calibration">
    <template v-if="calibration && calibration.observed_turns > 0">
      <div class="cr-kpis">
        <div class="cr-kpi">
          <span class="cr-kpi__label">实际命中率</span>
          <span class="cr-kpi__value cr-kpi__value--accent">{{ formatPercent(calibration.actual_hit_rate) }}</span>
          <span class="cr-kpi__sub">预测 {{ formatPercent(calibration.predicted_hit_rate) }}</span>
        </div>
        <div class="cr-kpi">
          <span class="cr-kpi__label">平均绝对误差</span>
          <span class="cr-kpi__value cr-kpi__value--warn">{{ formatTokens(calibration.mean_abs_error_tokens) }}</span>
          <span class="cr-kpi__sub">最大 {{ formatTokens(calibration.max_abs_error_tokens) }} tok</span>
        </div>
        <div class="cr-kpi">
          <span class="cr-kpi__label">覆盖率</span>
          <span class="cr-kpi__value">{{ formatPercent(calibration.coverage) }}</span>
          <span class="cr-kpi__sub">{{ calibration.observed_turns }} / {{ calibration.turns }} 轮有 usage</span>
        </div>
        <div class="cr-kpi">
          <span class="cr-kpi__label">偏差</span>
          <span class="cr-kpi__value" :class="`cr-kpi__value--${biasTone(calibration.bias_tokens)}`">
            {{ calibration.bias_tokens > 0 ? '+' : '' }}{{ Math.round(calibration.bias_tokens) }}
          </span>
          <span class="cr-kpi__sub">tok / 有 usage 的轮次</span>
        </div>
        <div class="cr-kpi">
          <span class="cr-kpi__label">命中判定准确率</span>
          <span class="cr-kpi__value">{{ formatPercent(calibration.hit_accuracy) }}</span>
          <span class="cr-kpi__sub">{{ calibration.hit_class_correct }} / {{ calibration.observed_turns }} 轮判对</span>
        </div>
      </div>

      <p class="bias-word">{{ biasWords }}</p>

      <section class="cr-section">
        <h3 class="cr-section__title">按缓存单元类型</h3>
        <table class="cr-table">
          <thead>
            <tr>
              <th>类型</th>
              <th class="num">轮次</th>
              <th class="num">预测</th>
              <th class="num">实际</th>
              <th class="num">MAE</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="row in kindRows" :key="row.kind">
              <td>
                <span class="cr-mono">{{ row.kind }}</span>
                <span class="kind-label">{{ unitKindLabel(row.kind) }}</span>
              </td>
              <td class="num cr-num">{{ row.stats.turns }}</td>
              <td class="num cr-num">{{ formatTokens(row.stats.predicted_hit_tokens) }}</td>
              <td class="num cr-num">{{ formatTokens(row.stats.actual_hit_tokens) }}</td>
              <td class="num cr-num">{{ formatTokens(meanAbs(row.stats)) }}</td>
            </tr>
          </tbody>
        </table>
      </section>

      <section class="cr-section">
        <h3 class="cr-section__title">block 对齐</h3>
        <p v-if="calibration.suggested_block" class="good">
          观测到的命中 token 数都对得上 {{ calibration.suggested_block }} token 的整数倍
          （占 {{ formatPercent(calibration.suggested_block_share) }}）。可以据此设置
          <code>UNIT_INTERVAL_TOKENS={{ calibration.suggested_block }}</code>。
        </p>
        <div v-else class="alignment">
          <div v-for="candidate in alignment" :key="candidate.block" class="candidate">
            <span class="cr-mono candidate__block">{{ candidate.block }}</span>
            <span class="candidate__bar">
              <span :style="{ width: formatPercent(candidate.share) }"></span>
            </span>
            <span class="cr-num candidate__share">{{ formatPercent(candidate.share) }}</span>
          </div>
          <p v-if="alignment.length === 0" class="cr-muted">
            可用命中样本还不够，推不出 block 大小。
          </p>
        </div>
      </section>

      <section v-if="calibration.hints?.length" class="cr-section">
        <h3 class="cr-section__title">提示</h3>
        <ul class="hints">
          <li v-for="hint in calibration.hints" :key="hint">{{ hint }}</li>
        </ul>
      </section>

      <p class="cr-note">
        预测来自本地缓存单元模型，只有 provider usage 是权威。
        误差大时应当把预测当作「不可信」，而不是当作缓存行为本身变了。
      </p>
    </template>

    <div v-else class="cr-empty">
      <p class="cr-empty__title">还没有带 usage 的轮次</p>
      <p class="cr-empty__body">
        校准需要 provider 返回的用量。流式 DeepSeek 请求必须带
        <code>stream_options: {"include_usage": true}</code>，否则这一轮永远是「无 usage」。
      </p>
    </div>
  </div>
</template>

<style scoped>
.calibration {
  padding: var(--cr-space-4);
}

.bias-word {
  margin-top: var(--cr-space-3);
  font-size: var(--cr-text-sm);
  color: var(--cr-text-dim);
}

.num {
  text-align: right;
  white-space: nowrap;
}

.kind-label {
  margin-left: 6px;
  font-size: var(--cr-text-xs);
  color: var(--cr-text-faint);
}

.good {
  padding: 10px 12px;
  font-size: var(--cr-text-sm);
  line-height: 1.7;
  color: var(--cr-ok);
  background: var(--cr-ok-soft);
  border: 1px solid var(--cr-ok-border);
  border-radius: var(--cr-radius-sm);
}

.good code {
  padding: 1px 5px;
  background: var(--cr-bg-raised);
  border-radius: var(--cr-radius-xs);
}

.alignment {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.candidate {
  display: flex;
  align-items: center;
  gap: var(--cr-space-2);
  font-size: var(--cr-text-sm);
}

.candidate__block {
  width: 52px;
}

.candidate__bar {
  flex: 1;
  height: 6px;
  overflow: hidden;
  background: var(--cr-bg-sunken);
  border-radius: var(--cr-radius-pill);
}

.candidate__bar span {
  display: block;
  height: 100%;
  background: var(--cr-accent);
  border-radius: var(--cr-radius-pill);
}

.candidate__share {
  width: 42px;
  text-align: right;
  color: var(--cr-text-dim);
}

.hints {
  font-size: var(--cr-text-sm);
  line-height: 1.9;
  color: var(--cr-text-dim);
}
</style>
