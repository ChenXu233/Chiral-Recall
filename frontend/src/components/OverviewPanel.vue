<script setup lang="ts">
import { computed } from 'vue';
import type { CauseSummary, Calibration, CostResponse, Session, Turn } from '../types';
import { causeTerm, promptKindTerm } from '../lib/labels';
import { formatAgo, formatMoney, formatPercent, formatTokens } from '../lib/format';

/**
 * Overview：打开会话后第一眼看到的东西。
 *
 * 回答三件事：这个会话现在什么状况、哪里在浪费、下一步该点哪一轮。
 * 卡片统一成「标题 + 一句说明 + 内容 + 一个动作」，不再各画各的。
 */
const props = defineProps<{
  session: Session;
  turns: Turn[];
  causes: CauseSummary | null;
  calibration: Calibration | null;
  cost: CostResponse | null;
}>();

const emit = defineEmits<{
  openTurn: [turnNumber: number];
  openTab: [tab: 'causes' | 'calibration' | 'cost'];
}>();

const missTurns = computed(() => props.turns.filter((turn) => turn.cache_hit === false));

const topWaste = computed(() => {
  const rows = missTurns.value
    .map((turn) => ({
      turn,
      wasted: Math.max((turn.token_usage?.input_tokens ?? 0) - (turn.token_usage?.cached_input_tokens ?? 0), 0),
    }))
    .filter((row) => row.wasted > 0)
    .sort((a, b) => b.wasted - a.wasted);
  const total = rows.reduce((sum, row) => sum + row.wasted, 0);
  return rows.slice(0, 5).map((row) => ({ ...row, share: total > 0 ? row.wasted / total : 0 }));
});

const worstCause = computed(() => {
  const buckets = props.causes?.buckets ?? [];
  return [...buckets].sort((a, b) => b.wasted_tokens - a.wasted_tokens)[0] ?? null;
});

/** 会话头已经给过结论，这里只说「下一步看哪」。 */
const headline = computed(() => {
  const observed = props.session.cache_hits + props.session.cache_misses;
  if (observed === 0) return '还没有带 usage 的轮次，先在左边挑一轮看看 prompt。';
  if (!topWaste.value.length) return '没有记录到浪费：命中的部分已经吃满了。';
  const first = topWaste.value[0]!;
  return `浪费最集中在第 ${first.turn.turn_number} 轮（${causeTerm(first.turn.cache_reason).short}），点它看能怎么修。`;
});

const calibrationLine = computed(() => {
  const calib = props.calibration;
  if (!calib || calib.observed_turns === 0) return null;
  const gap = Math.abs((calib.actual_hit_rate ?? 0) - (calib.predicted_hit_rate ?? 0));
  return {
    predicted: calib.predicted_hit_rate ?? 0,
    actual: calib.actual_hit_rate ?? 0,
    predictedText: formatPercent(calib.predicted_hit_rate),
    actualText: formatPercent(calib.actual_hit_rate),
    mae: formatTokens(calib.mean_abs_error_tokens),
    trust: gap <= 0.1 ? '预测可信' : '预测偏了，以 usage 为准',
    tone: gap <= 0.1 ? 'ok' : 'warn',
  };
});
</script>

<template>
  <div class="overview">
    <!--
      会话头已经说过「这个会话什么状况」，这里不再重复同一句话，
      直接给下一步：浪费集中在哪几轮、值不值得修。
    -->
    <section class="overview__lede">
      <p class="overview__headline">{{ headline }}</p>
      <div class="overview__facts">
        <span class="cr-chip cr-chip--warn" v-if="topWaste.length">
          浪费最多：第 {{ topWaste[0]!.turn.turn_number }} 轮 · {{ formatTokens(topWaste[0]!.wasted) }} tok
        </span>
        <span class="cr-chip">{{ session.turn_count }} 轮</span>
        <span class="cr-chip cr-chip--ok">{{ session.cache_hits }} 命中</span>
        <span class="cr-chip cr-chip--danger">{{ session.cache_misses }} 未命中</span>
        <span v-if="session.cache_unknown" class="cr-chip">{{ session.cache_unknown }} 无数据</span>
        <span class="cr-chip">最近更新 {{ formatAgo(session.updated_at) }}</span>
      </div>
    </section>

    <div class="overview__grid">
      <section class="block">
        <header class="block__head">
          <h3 class="block__title">最大浪费</h3>
          <p class="block__hint">按本轮未命中 token 排序。点一行直接跳过去。</p>
        </header>

        <ol v-if="topWaste.length" class="waste-list">
          <li v-for="row in topWaste" :key="row.turn.turn_number">
            <button class="waste" @click="emit('openTurn', row.turn.turn_number)">
              <span class="waste__num cr-num">#{{ row.turn.turn_number }}</span>
              <span class="waste__body">
                <span class="waste__cause">{{ causeTerm(row.turn.cache_reason).short }}</span>
                <span class="cr-bar cr-bar--thin is-danger waste__bar">
                  <span :style="{ width: `${Math.max(2, Math.round(row.share * 100))}%` }"></span>
                </span>
              </span>
              <span class="waste__tok cr-num">{{ formatTokens(row.wasted) }} tok</span>
            </button>
          </li>
        </ol>
        <div v-else class="cr-empty">
          <p class="cr-empty__body">没有记录到浪费：要么全部命中，要么还没数据。</p>
        </div>
      </section>

      <section class="block">
        <header class="block__head">
          <h3 class="block__title">成因画像</h3>
          <p class="block__hint">按浪费 token 排序的聚合结果。</p>
        </header>

        <div v-if="worstCause" class="top-cause">
          <div class="top-cause__head">
            <span class="cr-chip cr-chip--mono cr-chip--danger">{{ worstCause.reason }}</span>
            <span class="top-cause__label">{{ causeTerm(worstCause.reason).short }}</span>
          </div>
          <p class="top-cause__hint">{{ causeTerm(worstCause.reason).hint }}</p>
          <div class="top-cause__stats">
            <span class="cr-num">{{ formatTokens(worstCause.wasted_tokens) }} tok</span>
            <span class="cr-num">{{ worstCause.turns }} 轮</span>
            <span v-if="worstCause.prompt_kind" class="cr-chip cr-chip--mono">
              {{ promptKindTerm(worstCause.prompt_kind).short }}
            </span>
          </div>
          <button class="cr-btn cr-btn--sm" @click="emit('openTab', 'causes')">看全部成因</button>
        </div>
        <div v-else class="cr-empty">
          <p class="cr-empty__body">还没有可用于排名成因的轮次。</p>
        </div>
      </section>

      <section v-if="calibrationLine" class="block">
        <header class="block__head">
          <h3 class="block__title">预测 vs 实际</h3>
          <p class="block__hint">本地模型只是预测，provider usage 才是事实。</p>
        </header>

        <!-- 两条同刻度的条：预测高估还是低估，一眼看出来 -->
        <div class="compare">
          <div class="compare__row">
            <span class="compare__label">预测</span>
            <span class="cr-bar is-accent compare__bar">
              <span :style="{ width: `${Math.round(calibrationLine.predicted * 100)}%` }"></span>
            </span>
            <span class="compare__num cr-num">{{ calibrationLine.predictedText }}</span>
          </div>
          <div class="compare__row">
            <span class="compare__label">实际</span>
            <span class="cr-bar is-ok compare__bar">
              <span :style="{ width: `${Math.round(calibrationLine.actual * 100)}%` }"></span>
            </span>
            <span class="compare__num cr-num">{{ calibrationLine.actualText }}</span>
          </div>
        </div>

        <dl class="cr-kv">
          <div>
            <dt>平均误差</dt>
            <dd>{{ calibrationLine.mae }} tok</dd>
          </div>
        </dl>
        <p class="verdict" :class="`is-${calibrationLine.tone}`">{{ calibrationLine.trust }}</p>
        <button class="cr-btn cr-btn--sm" @click="emit('openTab', 'calibration')">看校准细节</button>
      </section>

      <section v-if="cost?.enabled" class="block">
        <header class="block__head">
          <h3 class="block__title">钱</h3>
          <p class="block__hint">按部署方配置的单价估算，不是发票。</p>
        </header>

        <dl class="cr-kv">
          <div>
            <dt>缓存省下</dt>
            <dd class="is-ok">{{ formatMoney(cost.session.saved, cost.pricing.currency) }}</dd>
          </div>
          <div>
            <dt>实际花费</dt>
            <dd>{{ formatMoney(cost.session.actual, cost.pricing.currency) }}</dd>
          </div>
          <div>
            <dt>浪费</dt>
            <dd class="is-warn">{{ formatMoney(cost.session.wasted, cost.pricing.currency) }}</dd>
          </div>
        </dl>
        <button class="cr-btn cr-btn--sm" @click="emit('openTab', 'cost')">看逐轮成本</button>
      </section>
    </div>
  </div>
</template>

<style scoped>
.overview {
  display: flex;
  flex-direction: column;
  gap: var(--cr-space-5);
  padding: var(--cr-space-5);
  overflow: auto;
}

.overview__lede {
  display: flex;
  flex-direction: column;
  gap: var(--cr-space-3);
}

.overview__headline {
  max-width: 64ch;
  font-size: var(--cr-text-xl);
  font-weight: 650;
  line-height: 1.45;
  letter-spacing: -0.01em;
}

.overview__facts {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.overview__grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(300px, 1fr));
  gap: var(--cr-space-3);
  align-items: stretch;
}

.block {
  display: flex;
  flex-direction: column;
  gap: var(--cr-space-3);
  padding: var(--cr-space-4);
  background: var(--cr-bg-raised);
  border: 1px solid var(--cr-border);
  border-radius: var(--cr-radius-lg);
  box-shadow: var(--cr-shadow-sm);
}

.block__head {
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.block__title {
  font-size: var(--cr-text-md);
  font-weight: 650;
}

.block__hint {
  font-size: var(--cr-text-xs);
  line-height: 1.6;
  color: var(--cr-text-dim);
}

.block .cr-btn {
  align-self: flex-start;
  margin-top: auto;
}

.waste-list {
  display: flex;
  flex-direction: column;
  gap: 2px;
  margin: 0;
  padding: 0;
  list-style: none;
}

.waste {
  display: flex;
  align-items: center;
  gap: var(--cr-space-3);
  width: 100%;
  padding: 7px 8px;
  color: inherit;
  text-align: left;
  background: transparent;
  border: 1px solid transparent;
  border-radius: var(--cr-radius-sm);
  cursor: pointer;
  transition: background var(--cr-dur-fast) var(--cr-ease),
    border-color var(--cr-dur-fast) var(--cr-ease);
}

.waste:hover {
  background: var(--cr-bg-hover);
  border-color: var(--cr-border-subtle);
}

.waste__num {
  flex: 0 0 34px;
  font-size: var(--cr-text-sm);
  font-weight: 700;
}

.waste__body {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 5px;
  min-width: 0;
}

.waste__cause {
  font-size: var(--cr-text-xs);
  color: var(--cr-text-dim);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.waste__tok {
  flex: 0 0 auto;
  font-size: var(--cr-text-xs);
  font-weight: 600;
  color: var(--cr-warn);
}

.top-cause {
  display: flex;
  flex-direction: column;
  gap: var(--cr-space-2);
}

.top-cause__head {
  display: flex;
  align-items: center;
  gap: var(--cr-space-2);
  flex-wrap: wrap;
}

.top-cause__label {
  font-size: var(--cr-text-md);
  font-weight: 650;
}

.top-cause__hint {
  font-size: var(--cr-text-xs);
  line-height: 1.7;
  color: var(--cr-text-dim);
}

.top-cause__stats {
  display: flex;
  align-items: center;
  gap: var(--cr-space-2);
  font-size: var(--cr-text-xs);
  color: var(--cr-text-dim);
}

.compare {
  display: flex;
  flex-direction: column;
  gap: 9px;
}

.compare__row {
  display: grid;
  grid-template-columns: 34px minmax(0, 1fr) 44px;
  align-items: center;
  gap: var(--cr-space-2);
}

.compare__label {
  font-size: var(--cr-text-xs);
  color: var(--cr-text-dim);
}

.compare__num {
  font-size: var(--cr-text-sm);
  font-weight: 600;
  text-align: right;
}

.cr-bar.is-accent > span {
  background: var(--cr-accent);
}

.verdict {
  font-size: var(--cr-text-xs);
  font-weight: 600;
}

.verdict.is-ok {
  color: var(--cr-ok);
}

.verdict.is-warn {
  color: var(--cr-warn);
}

@media (max-width: 960px) {
  .overview {
    padding: var(--cr-space-4);
  }
}
</style>
