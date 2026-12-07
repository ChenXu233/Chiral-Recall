<script setup lang="ts">
import type { CostResponse } from '../types';

const props = defineProps<{
  cost: CostResponse | null;
}>();

function money(value: number, currency: string): string {
  const n = value ?? 0;
  const digits = n === 0 ? 2 : n < 0.01 ? 6 : 4;
  return new Intl.NumberFormat('en-US', {
    style: 'currency',
    currency: currency || 'USD',
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
  }).format(n);
}

function tokens(value: number): string {
  if (value >= 1_000_000) return `${(value / 1_000_000).toFixed(1)}M`;
  if (value >= 1_000) return `${(value / 1_000).toFixed(1)}k`;
  return `${value}`;
}

// Rates are per 1M tokens; format them without the per-token scaling used for spend.
function mind(ratePerM: number, currency: string): string {
  return new Intl.NumberFormat('en-US', {
    style: 'currency',
    currency: currency || 'USD',
    minimumFractionDigits: 2,
    maximumFractionDigits: 4,
  }).format(ratePerM ?? 0);
}
</script>

<template>
  <div class="cost-panel">
    <template v-if="cost && cost.enabled">
      <div class="kpis">
        <div class="kpi">
          <div class="kpi-label">Saved by cache</div>
          <div class="kpi-value green">{{ money(cost.session.saved, cost.pricing.currency) }}</div>
          <div class="kpi-sub">vs sending the same prompt uncached</div>
        </div>
        <div class="kpi">
          <div class="kpi-label">Actual spend</div>
          <div class="kpi-value">{{ money(cost.session.actual, cost.pricing.currency) }}</div>
          <div class="kpi-sub">of {{ money(cost.session.full, cost.pricing.currency) }} without cache</div>
        </div>
        <div class="kpi">
          <div class="kpi-label">Wasted vs full hit</div>
          <div class="kpi-value amber">{{ money(cost.session.wasted, cost.pricing.currency) }}</div>
          <div class="kpi-sub">uncached input on misses / partial hits</div>
        </div>
        <div class="kpi">
          <div class="kpi-label">Prompt tokens</div>
          <div class="kpi-value">{{ tokens(cost.session.prompt_tokens) }}</div>
          <div class="kpi-sub">{{ tokens(cost.session.cached_input_tokens) }} cached · {{ tokens(cost.session.cache_write_tokens) }} written</div>
        </div>
      </div>

      <div class="section">
        <div class="section-title">Configured rates (per 1M tokens)</div>
        <table class="rates">
          <tbody>
            <tr><td>Input</td><td>{{ mind(cost.pricing.input_per_m, cost.pricing.currency) }}</td></tr>
            <tr><td>Cached input</td><td>{{ mind(cost.pricing.cached_input_per_m, cost.pricing.currency) }}</td></tr>
            <tr><td>Cache write</td><td>{{ mind(cost.pricing.cache_write_per_m || cost.pricing.input_per_m, cost.pricing.currency) }}</td></tr>
            <tr><td>Output</td><td>{{ mind(cost.pricing.output_per_m, cost.pricing.currency) }}</td></tr>
          </tbody>
        </table>
      </div>

      <div v-if="cost.turns.length" class="section">
        <div class="section-title">Per turn</div>
        <table class="turns">
          <thead>
            <tr>
              <th>Turn</th>
              <th>Prompt / cached</th>
              <th>Actual</th>
              <th>Saved</th>
              <th>Wasted</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="row in cost.turns" :key="row.turn_number">
              <td class="mono">#{{ row.turn_number }}</td>
              <td class="mono">{{ tokens(row.cost.prompt_tokens) }} / {{ tokens(row.cost.cached_input_tokens) }}</td>
              <td>{{ money(row.cost.actual, cost.pricing.currency) }}</td>
              <td class="green">{{ money(row.cost.saved, cost.pricing.currency) }}</td>
              <td class="amber">{{ money(row.cost.wasted, cost.pricing.currency) }}</td>
            </tr>
          </tbody>
        </table>
      </div>

      <p class="footnote">
        Costs are computed from configured rates and provider-reported topology; they are an
        estimate, not an invoice. Cache write tokens fall back to the input rate when
        <code>PRICE_CACHE_WRITE_PER_M</code> is unset.
      </p>
    </template>

    <div v-else class="empty">
      <strong>Cost reporting is disabled.</strong>
      <p>
        Set <code>PRICE_INPUT_PER_M</code>, <code>PRICE_CACHED_INPUT_PER_M</code> and
        <code>PRICE_OUTPUT_PER_M</code> (per 1M tokens, optional <code>PRICE_CURRENCY</code> and
        <code>PRICE_CACHE_WRITE_PER_M</code>) to price this session. Numbers are never guessed.
      </p>
    </div>
  </div>
</template>

<style scoped>
.cost-panel {
  padding: 16px;
  overflow: auto;
}

.kpis {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(160px, 1fr));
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
  font-size: 19px;
  font-weight: 600;
  color: var(--text);
}

.kpi-value.green {
  color: var(--green);
}

.kpi-value.amber {
  color: var(--amber);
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

.rates {
  border-collapse: collapse;
  font-size: 12px;
  min-width: 260px;
}

.rates td {
  padding: 5px 10px 5px 0;
  color: var(--text-dim);
  border-bottom: 1px solid var(--border);
}

.rates td:last-child {
  font-family: var(--mono);
  color: var(--text);
  text-align: right;
}

.turns {
  width: 100%;
  border-collapse: collapse;
  font-size: 12px;
}

.turns th {
  text-align: left;
  font-size: 10px;
  text-transform: uppercase;
  letter-spacing: 0.5px;
  color: var(--text-faint);
  padding: 6px 8px;
  border-bottom: 1px solid var(--border);
}

.turns td {
  padding: 6px 8px;
  border-bottom: 1px solid var(--border);
  color: var(--text);
}

.mono {
  font-family: var(--mono);
  color: var(--text-dim);
}

.green {
  color: var(--green);
}

.amber {
  color: var(--amber);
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
  max-width: 480px;
}
</style>
