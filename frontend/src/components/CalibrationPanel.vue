<script setup lang="ts">
import { computed } from 'vue';
import type { Calibration, KindCalibration } from '../types';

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

function percent(value: number | undefined): string {
  return `${Math.round((value ?? 0) * 100)}%`;
}

function tokens(value: number | undefined): string {
  const n = value ?? 0;
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}k`;
  return `${Math.round(n)}`;
}

function meanAbs(stats: KindCalibration): number {
  return stats.turns > 0 ? stats.abs_error_tokens / stats.turns : 0;
}

function biasClass(value: number): string {
  if (value > 50) return 'over';
  if (value < -50) return 'under';
  return 'ok';
}

function kindLabel(kind: string): string {
  return kind.replace(/_/g, ' ');
}
</script>

<template>
  <div class="calibration-panel">
    <template v-if="calibration && calibration.observed_turns > 0">
      <div class="kpis">
        <div class="kpi">
          <div class="kpi-label">Actual hit rate</div>
          <div class="kpi-value accent">{{ percent(calibration.actual_hit_rate) }}</div>
          <div class="kpi-sub">predicted {{ percent(calibration.predicted_hit_rate) }}</div>
        </div>
        <div class="kpi">
          <div class="kpi-label">Mean abs error</div>
          <div class="kpi-value amber">{{ tokens(calibration.mean_abs_error_tokens) }}</div>
          <div class="kpi-sub">max {{ tokens(calibration.max_abs_error_tokens) }} tok</div>
        </div>
        <div class="kpi">
          <div class="kpi-label">Coverage</div>
          <div class="kpi-value">{{ percent(calibration.coverage) }}</div>
          <div class="kpi-sub">{{ calibration.observed_turns }} / {{ calibration.turns }} turns</div>
        </div>
        <div class="kpi">
          <div class="kpi-label">Bias</div>
          <div class="kpi-value" :class="biasClass(calibration.bias_tokens)">
            {{ calibration.bias_tokens > 0 ? '+' : '' }}{{ Math.round(calibration.bias_tokens) }}
          </div>
          <div class="kpi-sub">tok / observed turn</div>
        </div>
        <div class="kpi">
          <div class="kpi-label">Hit verdict accuracy</div>
          <div class="kpi-value">{{ percent(calibration.hit_accuracy) }}</div>
          <div class="kpi-sub">{{ calibration.hit_class_correct }} / {{ calibration.observed_turns }} turns</div>
        </div>
      </div>

      <div class="section">
        <div class="section-title">Per unit kind</div>
        <table class="kind-table">
          <thead>
            <tr>
              <th>Kind</th>
              <th>Turns</th>
              <th>Predicted</th>
              <th>Actual</th>
              <th>MAE</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="row in kindRows" :key="row.kind">
              <td class="mono">{{ kindLabel(row.kind) }}</td>
              <td>{{ row.stats.turns }}</td>
              <td>{{ tokens(row.stats.predicted_hit_tokens) }}</td>
              <td>{{ tokens(row.stats.actual_hit_tokens) }}</td>
              <td>{{ tokens(meanAbs(row.stats)) }}</td>
            </tr>
          </tbody>
        </table>
      </div>

      <div class="section">
        <div class="section-title">Block alignment</div>
        <p v-if="calibration.suggested_block" class="hint good">
          Cached token counts align to {{ calibration.suggested_block }}-token blocks
          ({{ percent(calibration.suggested_block_share) }} of observed hits). Consider
          <code>UNIT_INTERVAL_TOKENS={{ calibration.suggested_block }}</code>.
        </p>
        <div v-else class="alignment">
          <span v-for="candidate in alignment" :key="candidate.block" class="candidate">
            <span class="mono">{{ candidate.block }}</span>
            <span class="candidate-bar">
              <span :style="{ width: percent(candidate.share) }"></span>
            </span>
            <span class="share">{{ percent(candidate.share) }}</span>
          </span>
          <p v-if="alignment.length === 0" class="hint">
            Not enough observed hits to infer a block size.
          </p>
        </div>
      </div>

      <div v-if="calibration.hints && calibration.hints.length" class="section">
        <div class="section-title">Notes</div>
        <ul class="hints">
          <li v-for="hint in calibration.hints" :key="hint">{{ hint }}</li>
        </ul>
      </div>

      <p class="footnote">
        Predictions come from the local cache-unit model. Only provider usage is authoritative;
        treat large errors as “prediction untrusted”, not as cache behavior.
      </p>
    </template>

    <div v-else class="empty">
      <strong>No usage-backed turns yet.</strong>
      <p>
        Prediction quality needs provider usage. Streaming DeepSeek requests must include
        <code>stream_options: {"include_usage": true}</code>; otherwise the turn stays UNKNOWN.
      </p>
    </div>
  </div>
</template>

<style scoped>
.calibration-panel {
  padding: 16px;
  overflow: auto;
}

.kpis {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(140px, 1fr));
  gap: 10px;
  margin-bottom: 18px;
}

.kpi {
  background: var(--bg-elevated);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  padding: 12px;
}

.kpi-label {
  font-size: 10px;
  text-transform: uppercase;
  letter-spacing: 0.5px;
  color: var(--text-faint);
  margin-bottom: 6px;
}

.kpi-value {
  font-family: var(--mono);
  font-size: 20px;
  font-weight: 600;
  color: var(--text);
}

.kpi-value.accent {
  color: var(--accent);
}

.kpi-value.amber {
  color: var(--amber);
}

.kpi-value.over {
  color: var(--amber);
}

.kpi-value.under {
  color: var(--purple);
}

.kpi-value.ok {
  color: var(--green);
}

.kpi-sub {
  margin-top: 4px;
  font-size: 11px;
  color: var(--text-dim);
}

.section {
  margin-bottom: 18px;
}

.section-title {
  font-size: 10px;
  text-transform: uppercase;
  letter-spacing: 0.6px;
  color: var(--text-faint);
  margin-bottom: 8px;
}

.kind-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 12px;
}

.kind-table th {
  text-align: left;
  font-size: 10px;
  text-transform: uppercase;
  letter-spacing: 0.5px;
  color: var(--text-faint);
  padding: 6px 8px;
  border-bottom: 1px solid var(--border);
}

.kind-table td {
  padding: 6px 8px;
  border-bottom: 1px solid var(--border);
  color: var(--text);
}

.mono {
  font-family: var(--mono);
  color: var(--text-dim);
}

.alignment {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.candidate {
  display: grid;
  grid-template-columns: 48px 1fr 48px;
  align-items: center;
  gap: 8px;
  font-size: 11px;
  color: var(--text-dim);
}

.candidate-bar {
  height: 4px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.06);
  overflow: hidden;
}

.candidate-bar span {
  display: block;
  height: 100%;
  border-radius: 999px;
  background: var(--accent);
}

.share {
  text-align: right;
  font-family: var(--mono);
}

.hint {
  margin: 0 0 8px;
  font-size: 12px;
  line-height: 1.6;
  color: var(--text-dim);
}

.hint.good {
  color: var(--green);
}

.hints {
  margin: 0;
  padding-left: 18px;
  font-size: 12px;
  line-height: 1.7;
  color: var(--text-dim);
}

.footnote {
  margin: 20px 0 0;
  padding-top: 12px;
  border-top: 1px solid var(--border);
  font-size: 11px;
  line-height: 1.6;
  color: var(--text-faint);
}

code {
  font-family: var(--mono);
  font-size: 11px;
  background: rgba(255, 255, 255, 0.07);
  padding: 1px 4px;
  border-radius: 3px;
}

.empty {
  padding: 40px 24px;
  text-align: center;
  color: var(--text-dim);
  font-size: 13px;
  line-height: 1.6;
}

.empty strong {
  color: var(--text);
}

.empty p {
  margin: 10px auto 0;
  max-width: 440px;
}
</style>
