<script setup lang="ts">
import { computed } from 'vue';
import type { RepairAction, RepairPlanResponse } from '../types';
import { confidenceTerm, repairKindTerm, riskTerm } from '../lib/labels';
import { formatTokens } from '../lib/format';

const props = defineProps<{
  plan: RepairPlanResponse | null;
}>();

const actions = computed(() => props.plan?.plan.actions ?? []);
const notes = computed(() => props.plan?.plan.notes ?? []);

/** blocked 的动作不是建议，单独列。 */
const actionable = computed(() => actions.value.filter((action) => !action.blocker));
const blocked = computed(() => actions.value.filter((action) => action.blocker));

function kindLabel(kind: string): string {
  return repairKindTerm(kind).short;
}

/**
 * plan 级 recoverable 封顶在本轮浪费上，单个动作的估算却是原始值。
 * 展示时同样封顶，原值放进 tooltip。
 */
function actionGain(action: RepairAction): number {
  const wasted = props.plan?.plan.wasted_tokens ?? 0;
  return wasted > 0 ? Math.min(action.expected_recovered_tokens, wasted) : action.expected_recovered_tokens;
}

function actionGainTitle(action: RepairAction): string {
  const capped = actionGain(action);
  if (capped === action.expected_recovered_tokens) return '估算可回收 token';
  return `估算 ${action.expected_recovered_tokens} tok，按本轮浪费封顶为 ${capped} tok`;
}

/** 无稳定边界时显示未测出，0 会被读成「前缀为空」。 */
const stableLabel = computed(() => {
  const tokens = props.plan?.plan.stable_boundary_tokens;
  if (tokens === undefined || tokens === null) return '未测出';
  return formatTokens(tokens);
});

function actionKey(action: RepairAction, index: number): string {
  return `${action.kind}-${index}`;
}
</script>

<template>
  <div class="repair">
    <template v-if="plan">
      <div class="cr-kpis">
        <div class="cr-kpi">
          <span class="cr-kpi__label">本轮浪费</span>
          <span class="cr-kpi__value cr-kpi__value--warn">{{ formatTokens(plan.plan.wasted_tokens) }}</span>
          <span class="cr-kpi__sub">/ {{ formatTokens(plan.plan.prompt_tokens) }} prompt token</span>
        </div>
        <div class="cr-kpi">
          <span class="cr-kpi__label">可回收</span>
          <span class="cr-kpi__value cr-kpi__value--accent">{{ formatTokens(plan.plan.recoverable_tokens) }}</span>
          <span class="cr-kpi__sub">最佳单动作，封顶于浪费</span>
        </div>
        <div class="cr-kpi">
          <span class="cr-kpi__label">稳定前缀</span>
          <span class="cr-kpi__value" :class="{ 'repair__unknown': stableLabel === '未测出' }">
            {{ stableLabel }}
          </span>
          <span class="cr-kpi__sub">
            <template v-if="plan.plan.stable_message_index >= 0">
              到 messages[{{ plan.plan.stable_message_index }}] 为止
            </template>
            <template v-else>无稳定部分</template>
          </span>
        </div>
        <div class="cr-kpi">
          <span class="cr-kpi__label">缓存家族</span>
          <span class="cr-kpi__value repair__family">{{ plan.plan.family }}</span>
          <span class="cr-kpi__sub">置信度：{{ confidenceTerm(plan.inferred.confidence).short }}</span>
        </div>
      </div>

      <section v-if="actionable.length" class="cr-section">
        <h3 class="cr-section__title">可执行（收益降序）</h3>
        <div class="actions">
          <article
            v-for="(action, index) in actionable"
            :key="actionKey(action, index)"
            class="action"
          >
            <header class="action__head">
              <span
                class="cr-chip cr-chip--mono"
                :title="`${action.kind} · ${repairKindTerm(action.kind).hint}`"
              >{{ kindLabel(action.kind) }}</span>
              <span class="cr-chip" :class="`cr-chip--${riskTerm(action.semantic_risk).tone}`">
                {{ riskTerm(action.semantic_risk).short }}
              </span>
              <span
                v-if="action.expected_recovered_tokens > 0"
                class="action__gain cr-num"
                :title="actionGainTitle(action)"
              >+{{ formatTokens(actionGain(action)) }} tok</span>
            </header>
            <p class="action__summary">{{ action.summary }}</p>
            <p v-if="action.detail" class="action__detail">{{ action.detail }}</p>
            <code v-if="action.path" class="action__path">{{ action.path }}</code>
            <p class="action__risk">{{ riskTerm(action.semantic_risk).hint }}</p>
          </article>
        </div>
      </section>

      <section v-if="blocked.length" class="cr-section">
        <h3 class="cr-section__title">受阻</h3>
        <div class="actions">
          <article
            v-for="(action, index) in blocked"
            :key="actionKey(action, index)"
            class="action action--blocked"
          >
            <header class="action__head">
              <span
                class="cr-chip cr-chip--mono"
                :title="`${action.kind} · ${repairKindTerm(action.kind).hint}`"
              >{{ kindLabel(action.kind) }}</span>
              <span class="cr-chip cr-chip--danger">受阻</span>
            </header>
            <p class="action__summary">{{ action.summary }}</p>
            <p class="action__blocker">{{ action.blocker }}</p>
          </article>
        </div>
      </section>

      <section v-if="notes.length" class="cr-section">
        <h3 class="cr-section__title">备注</h3>
        <ul class="lines">
          <li v-for="note in notes" :key="note">{{ note }}</li>
        </ul>
      </section>

      <p class="cr-note">
        只出计划，不改请求；改写请求走优化器。可回收 token 为估算值，封顶于本轮浪费。
      </p>
    </template>

    <div v-else class="cr-empty">
      <p class="cr-empty__title">本轮无修复计划</p>
      <p class="cr-empty__body">生成计划需要请求体与 provider usage。</p>
    </div>
  </div>
</template>

<style scoped>
.repair {
  padding: var(--cr-space-5);
}

.repair__unknown {
  font-size: var(--cr-text-md);
  color: var(--cr-text-faint);
}

.repair__family {
  font-size: var(--cr-text-lg);
}

.actions {
  display: flex;
  flex-direction: column;
  gap: var(--cr-space-2);
}

.action {
  display: flex;
  flex-direction: column;
  gap: 5px;
  padding: 11px 13px;
  background: var(--cr-bg-raised);
  border: 1px solid var(--cr-border);
  border-radius: var(--cr-radius-md);
}

.action--blocked {
  background: var(--cr-bg-sunken);
  border-style: dashed;
}

.action__head {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.action__gain {
  margin-left: auto;
  font-size: var(--cr-text-sm);
  font-weight: 600;
  color: var(--cr-accent);
}

.action__summary {
  font-size: var(--cr-text-base);
  font-weight: 600;
  line-height: 1.55;
}

.action__detail {
  font-size: var(--cr-text-xs);
  line-height: 1.7;
  color: var(--cr-text-dim);
}

.action__path {
  align-self: flex-start;
  padding: 1px 6px;
  font-size: var(--cr-text-xs);
  background: var(--cr-bg-sunken);
  border: 1px solid var(--cr-border-subtle);
  border-radius: var(--cr-radius-xs);
}

.action__risk {
  font-size: var(--cr-text-2xs);
  color: var(--cr-text-faint);
}

.action__blocker {
  padding: 6px 8px;
  font-size: var(--cr-text-xs);
  line-height: 1.6;
  color: var(--cr-danger);
  background: var(--cr-danger-soft);
  border: 1px solid var(--cr-danger-border);
  border-radius: var(--cr-radius-xs);
}

.lines {
  font-size: var(--cr-text-sm);
  line-height: 1.9;
  color: var(--cr-text-dim);
}
</style>
