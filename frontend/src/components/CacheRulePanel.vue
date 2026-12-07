<script setup lang="ts">
import { computed } from 'vue';
import type { CacheRuleResponse, CacheInference } from '../types';

const props = defineProps<{
  rule: CacheRuleResponse | null;
}>();

const inferred = computed<CacheInference | null>(() => props.rule?.inferred ?? null);

const confidence = computed(() => inferred.value?.confidence ?? 'none');

/**
 * The block is only pinned when exactly one candidate survives. Showing a
 * single number while several divisors are still possible is the kind of
 * false precision this project exists to avoid.
 */
const blockLabel = computed(() => {
  // A provider that reports exact lengths has no block: showing one would be
  // arithmetic on arbitrary numbers.
  if (inferred.value?.exact_hits) return 'n/a (exact hits)';
  const divisors = inferred.value?.block_divisors ?? [];
  if (divisors.length === 0) return 'unknown';
  if (divisors.length === 1) return `${divisors[0]} tokens`;
  return `${divisors.join(' / ')} (not pinned down)`;
});

const minLabel = computed(() => {
  const info = inferred.value;
  if (!info) return 'unknown';
  const lower = info.min_cache_tokens_lower ?? 0;
  const upper = info.min_cache_tokens_upper ?? 0;
  if (upper === 0) return 'unknown';
  if (lower > 0) return `${lower} – ${upper} tokens`;
  return `≤ ${upper} tokens`;
});

const ttlLabel = computed(() => {
  const info = inferred.value;
  if (!info) return 'unknown';
  const lower = info.ttl_lower_seconds ?? 0;
  const upper = info.ttl_upper_seconds ?? 0;
  if (lower === 0 && upper === 0) return 'unknown';
  if (lower > 0 && upper > 0) return `${duration(lower)} – ${duration(upper)}`;
  if (lower > 0) return `≥ ${duration(lower)}`;
  return `< ${duration(upper)}`;
});

function duration(seconds: number): string {
  if (seconds >= 3600) return `${(seconds / 3600).toFixed(1)}h`;
  if (seconds >= 60) return `${Math.round(seconds / 60)}m`;
  return `${seconds}s`;
}

function tokens(value: number | undefined): string {
  const n = value ?? 0;
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}k`;
  return `${n}`;
}

function sourceTag(source: string | undefined): string {
  if (source === 'inferred') return 'observed here';
  if (source === 'declared' || source === 'documented') return 'from docs';
  return 'unknown';
}
</script>

<template>
  <div class="cache-rule-panel">
    <template v-if="rule">
      <div class="kpis">
        <div class="kpi">
          <div class="kpi-label">Cache family</div>
          <div class="kpi-value mono">{{ rule.effective.family }}</div>
          <div class="kpi-sub">{{ rule.provider }} / {{ rule.model }}</div>
        </div>
        <div class="kpi">
          <div class="kpi-label">Block size</div>
          <div class="kpi-value" :class="{ accent: (inferred?.block_divisors?.length ?? 0) === 1 }">
            {{ blockLabel }}
          </div>
          <div class="kpi-sub">{{ sourceTag(rule.effective.block_source) }}</div>
        </div>
        <div class="kpi">
          <div class="kpi-label">Minimum cacheable</div>
          <div class="kpi-value">{{ minLabel }}</div>
          <div class="kpi-sub">{{ sourceTag(rule.effective.min_source) }}</div>
        </div>
        <div class="kpi">
          <div class="kpi-label">Retention</div>
          <div class="kpi-value">{{ ttlLabel }}</div>
          <div class="kpi-sub">measured, not documented</div>
        </div>
        <div class="kpi">
          <div class="kpi-label">Stable prefix</div>
          <div class="kpi-value">{{ tokens(inferred?.boundary_tokens) }}</div>
          <div class="kpi-sub">{{ inferred?.stable_prefix_bytes ?? 0 }} bytes shared</div>
        </div>
        <div class="kpi">
          <div class="kpi-label">Confidence</div>
          <div class="kpi-value" :class="`conf-${confidence}`">{{ confidence }}</div>
          <div class="kpi-sub">{{ inferred?.hit_samples ?? 0 }} hits / {{ inferred?.samples ?? 0 }} samples</div>
        </div>
      </div>

      <div v-if="inferred?.evidence?.length" class="section">
        <div class="section-title">Evidence</div>
        <ul class="lines">
          <li v-for="line in inferred.evidence" :key="line">{{ line }}</li>
        </ul>
      </div>

      <div v-if="inferred?.warnings?.length" class="section">
        <div class="section-title">Warnings</div>
        <ul class="lines warn">
          <li v-for="line in inferred.warnings" :key="line">{{ line }}</li>
        </ul>
      </div>

      <div class="section">
        <div class="section-title">Provider notes</div>
        <ul class="lines">
          <li v-for="note in rule.effective.notes ?? []" :key="note">{{ note }}</li>
          <li v-if="rule.effective.max_breakpoints > 0">
            at most {{ rule.effective.max_breakpoints }} breakpoints per request
          </li>
          <li v-if="rule.effective.explicit_markers">
            nothing is cached without a cache_control marker
          </li>
        </ul>
      </div>

      <p class="footnote">
        Numbers marked "observed here" come from this deployment's own usage; numbers marked
        "from docs" are the provider's published rules. When both exist, the observed value wins.
      </p>
    </template>

    <div v-else class="empty">
      <strong>No cache rule available.</strong>
      <p>The session needs at least one recorded turn before the partition can be described.</p>
    </div>
  </div>
</template>

<style scoped>
.cache-rule-panel {
  padding: 16px;
  overflow: auto;
}

.kpis {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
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
  font-size: 15px;
  font-weight: 600;
  color: var(--text);
}

.kpi-value.accent {
  color: var(--accent);
}

.kpi-value.conf-high {
  color: var(--accent);
}

.kpi-value.conf-none {
  color: var(--text-faint);
}

.kpi-sub {
  margin-top: 4px;
  font-size: 11px;
  color: var(--text-faint);
}

.section {
  margin-bottom: 16px;
}

.section-title {
  font-size: 11px;
  text-transform: uppercase;
  letter-spacing: 0.5px;
  color: var(--text-faint);
  margin-bottom: 8px;
}

.lines {
  margin: 0;
  padding-left: 16px;
  font-size: 12px;
  line-height: 1.7;
  color: var(--text-dim);
}

.lines.warn {
  color: var(--amber);
}

.footnote {
  margin-top: 12px;
  font-size: 11px;
  line-height: 1.6;
  color: var(--text-faint);
}

.empty {
  padding: 24px;
  color: var(--text-dim);
  font-size: 13px;
}

.mono {
  font-family: var(--mono);
}
</style>
