<script setup lang="ts">
import { computed } from 'vue';
import type { RepairAction, RepairPlanResponse } from '../types';

const props = defineProps<{
  plan: RepairPlanResponse | null;
}>();

const actions = computed(() => props.plan?.plan.actions ?? []);
const notes = computed(() => props.plan?.plan.notes ?? []);

/**
 * Actions that are blocked are not suggestions: they are the reason the request
 * cannot be repaired. Ranking them next to real options would be dishonest.
 */
const actionable = computed(() => actions.value.filter((a) => !a.blocker));
const blocked = computed(() => actions.value.filter((a) => a.blocker));

function riskLabel(risk: string): string {
  if (risk === 'none') return 'no semantic change';
  if (risk === 'low') return 'order only';
  return 'changes what the model reads';
}

function riskClass(risk: string): string {
  return `risk-${risk}`;
}

function kindLabel(kind: string): string {
  return kind.replace(/_/g, ' ');
}

function tokens(value: number | undefined): string {
  const n = value ?? 0;
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}k`;
  return `${n}`;
}

function actionKey(action: RepairAction, index: number): string {
  return `${action.kind}-${index}`;
}
</script>

<template>
  <div class="repair-panel">
    <template v-if="plan">
      <div class="kpis">
        <div class="kpi">
          <div class="kpi-label">Wasted this turn</div>
          <div class="kpi-value amber">{{ tokens(plan.plan.wasted_tokens) }}</div>
          <div class="kpi-sub">of {{ tokens(plan.plan.prompt_tokens) }} prompt tokens</div>
        </div>
        <div class="kpi">
          <div class="kpi-label">Recoverable</div>
          <div class="kpi-value accent">{{ tokens(plan.plan.recoverable_tokens) }}</div>
          <div class="kpi-sub">best single action, capped at waste</div>
        </div>
        <div class="kpi">
          <div class="kpi-label">Stable prefix</div>
          <div class="kpi-value">{{ tokens(plan.plan.stable_boundary_tokens) }}</div>
          <div class="kpi-sub">
            <template v-if="plan.plan.stable_message_index >= 0">
              through messages[{{ plan.plan.stable_message_index }}]
            </template>
            <template v-else>nothing stable yet</template>
          </div>
        </div>
        <div class="kpi">
          <div class="kpi-label">Family</div>
          <div class="kpi-value mono">{{ plan.plan.family }}</div>
          <div class="kpi-sub">{{ plan.inferred.confidence }} confidence</div>
        </div>
      </div>

      <div v-if="actionable.length" class="section">
        <div class="section-title">Options, best first</div>
        <div
          v-for="(action, index) in actionable"
          :key="actionKey(action, index)"
          class="action"
        >
          <div class="action-head">
            <span class="kind mono">{{ kindLabel(action.kind) }}</span>
            <span class="risk" :class="riskClass(action.semantic_risk)">
              {{ riskLabel(action.semantic_risk) }}
            </span>
            <span v-if="action.expected_recovered_tokens > 0" class="recover mono">
              +{{ tokens(action.expected_recovered_tokens) }} tok
            </span>
          </div>
          <div class="summary">{{ action.summary }}</div>
          <div v-if="action.detail" class="detail">{{ action.detail }}</div>
          <div v-if="action.path" class="path mono">{{ action.path }}</div>
        </div>
      </div>

      <div v-if="blocked.length" class="section">
        <div class="section-title">Blocked</div>
        <div v-for="(action, index) in blocked" :key="actionKey(action, index)" class="action blocked">
          <div class="action-head">
            <span class="kind mono">{{ kindLabel(action.kind) }}</span>
            <span class="risk risk-blocked">cannot do this yet</span>
          </div>
          <div class="summary">{{ action.summary }}</div>
          <div class="blocker">{{ action.blocker }}</div>
        </div>
      </div>

      <div v-if="notes.length" class="section">
        <div class="section-title">Notes</div>
        <ul class="lines">
          <li v-for="note in notes" :key="note">{{ note }}</li>
        </ul>
      </div>

      <p class="footnote">
        This is a plan, not a rewrite. Nothing here changes the request that was sent; enabling
        the optimizer is what would. Recovered tokens are estimates capped at this turn's waste,
        and every action that changes the prompt says so.
      </p>
    </template>

    <div v-else class="empty">
      <strong>No repair plan for this turn.</strong>
      <p>The turn needs a stored request blob and a recorded usage before a plan can be built.</p>
    </div>
  </div>
</template>

<style scoped>
.repair-panel {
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
  font-size: 19px;
  font-weight: 600;
  color: var(--text);
}

.kpi-value.accent {
  color: var(--accent);
}

.kpi-value.amber {
  color: var(--amber);
}

.kpi-sub {
  margin-top: 4px;
  font-size: 11px;
  color: var(--text-faint);
}

.section {
  margin-bottom: 18px;
}

.section-title {
  font-size: 11px;
  text-transform: uppercase;
  letter-spacing: 0.5px;
  color: var(--text-faint);
  margin-bottom: 8px;
}

.action {
  background: var(--bg-elevated);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  padding: 12px;
  margin-bottom: 8px;
}

.action.blocked {
  opacity: 0.7;
}

.action-head {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 6px;
}

.kind {
  font-size: 12px;
  font-weight: 600;
  color: var(--text);
}

.risk {
  font-size: 10px;
  padding: 2px 6px;
  border-radius: 999px;
  border: 1px solid var(--border);
  color: var(--text-dim);
}

.risk-none {
  color: var(--accent);
  border-color: color-mix(in srgb, var(--accent) 40%, transparent);
}

.risk-medium {
  color: var(--amber);
  border-color: color-mix(in srgb, var(--amber) 40%, transparent);
}

.risk-blocked {
  color: var(--text-faint);
}

.recover {
  margin-left: auto;
  font-size: 12px;
  color: var(--accent);
}

.summary {
  font-size: 13px;
  color: var(--text);
  margin-bottom: 4px;
}

.detail,
.blocker {
  font-size: 12px;
  line-height: 1.6;
  color: var(--text-dim);
}

.blocker {
  color: var(--amber);
}

.path {
  margin-top: 6px;
  font-size: 11px;
  color: var(--text-faint);
}

.lines {
  margin: 0;
  padding-left: 16px;
  font-size: 12px;
  line-height: 1.7;
  color: var(--text-dim);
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
