<script setup lang="ts">
import { computed } from 'vue';
import type { CauseSummary, Calibration, CostResponse, Session, Turn } from '../types';
import { causeTerm, promptKindTerm } from '../lib/labels';
import { formatAgo, formatMoney, formatPercent, formatTokens } from '../lib/format';

/**
 * Overview：打开会话后第一眼看到的东西。
 *
 * 原来的界面一进来就把八个 Tab 摊在面前，用户不知道点哪个。这里先回答三件事：
 * 这个会话现在什么状况、哪里在浪费、下一步该点哪一轮。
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
  return rows.slice(0, 5);
});

const worstCause = computed(() => {
  const buckets = props.causes?.buckets ?? [];
  return [...buckets].sort((a, b) => b.wasted_tokens - a.wasted_tokens)[0] ?? null;
});

const headline = computed(() => {
  const rate = props.session.cache_hits + props.session.cache_misses > 0
    ? props.session.cache_hits / (props.session.cache_hits + props.session.cache_misses)
    : null;
  if (rate === null) return '还没有带 usage 的轮次，先看看下面的轮次列表里有没有数据。';
  if (rate >= 0.85) return '缓存基本起作用了。剩下的浪费集中在少数几轮，点开看看值不值得修。';
  if (rate >= 0.5) return '缓存一半在起作用。往下看「最大浪费」，那几轮通常是同一个原因。';
  return '缓存大面积没起作用。先看「最大浪费」的第一轮，八成能找到重复出现的前缀变动。';
});

const calibrationLine = computed(() => {
  const calib = props.calibration;
  if (!calib || calib.observed_turns === 0) return null;
  const gap = Math.abs((calib.actual_hit_rate ?? 0) - (calib.predicted_hit_rate ?? 0));
  return {
    predicted: formatPercent(calib.predicted_hit_rate),
    actual: formatPercent(calib.actual_hit_rate),
    mae: formatTokens(calib.mean_abs_error_tokens),
    trust: gap <= 0.1 ? '预测可信' : '预测偏了，以 usage 为准',
    tone: gap <= 0.1 ? 'ok' : 'warn',
  };
});
</script>

<template>
  <div class="overview">
    <section class="overview__lede">
      <p class="overview__headline">{{ headline }}</p>
      <div class="overview__facts">
        <span class="cr-chip">{{ session.turn_count }} 轮</span>
        <span class="cr-chip cr-chip--ok">{{ session.cache_hits }} 命中</span>
        <span class="cr-chip cr-chip--danger">{{ session.cache_misses }} 未命中</span>
        <span v-if="session.cache_unknown" class="cr-chip">{{ session.cache_unknown }} 无数据</span>
        <span class="cr-chip">最近更新 {{ formatAgo(session.updated_at) }}</span>
      </div>
    </section>

    <div class="overview__grid">
      <section class="block">
        <h3 class="block__title">最大浪费</h3>
        <p class="block__hint">按本轮未命中 token 排序。点一行直接跳过去。</p>
        <ol v-if="topWaste.length" class="waste-list">
          <li v-for="row in topWaste" :key="row.turn.turn_number">
            <button class="waste" @click="emit('openTurn', row.turn.turn_number)">
              <span class="waste__num cr-num">#{{ row.turn.turn_number }}</span>
              <span class="waste__cause">{{ causeTerm(row.turn.cache_reason).short }}</span>
              <span class="waste__tok cr-num">{{ formatTokens(row.wasted) }} tok</span>
            </button>
          </li>
        </ol>
        <div v-else class="cr-empty">
          <p class="cr-empty__body">没有记录到浪费：要么全部命中，要么还没数据。</p>
        </div>
      </section>

      <section class="block">
        <h3 class="block__title">成因画像</h3>
        <p class="block__hint">按浪费 token 排序的聚合结果。</p>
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
        <h3 class="block__title">预测 vs 实际</h3>
        <p class="block__hint">本地模型只是预测，provider usage 才是事实。</p>
        <dl class="pairs">
          <div>
            <dt>预测命中率</dt>
            <dd class="cr-num">{{ calibrationLine.predicted }}</dd>
          </div>
          <div>
            <dt>实际命中率</dt>
            <dd class="cr-num">{{ calibrationLine.actual }}</dd>
          </div>
          <div>
            <dt>平均误差</dt>
            <dd class="cr-num">{{ calibrationLine.mae }} tok</dd>
          </div>
        </dl>
        <p class="verdict" :class="`is-${calibrationLine.tone}`">{{ calibrationLine.trust }}</p>
        <button class="cr-btn cr-btn--sm" @click="emit('openTab', 'calibration')">看校准细节</button>
      </section>

      <section v-if="cost?.enabled" class="block">
        <h3 class="block__title">钱</h3>
        <p class="block__hint">按部署方配置的单价估算，不是发票。</p>
        <dl class="pairs">
          <div>
            <dt>缓存省下</dt>
            <dd class="cr-num is-ok">{{ formatMoney(cost.session.saved, cost.pricing.currency) }}</dd>
          </div>
          <div>
            <dt>实际花费</dt>
            <dd class="cr-num">{{ formatMoney(cost.session.actual, cost.pricing.currency) }}</dd>
          </div>
          <div>
            <dt>浪费</dt>
            <dd class="cr-num is-warn">{{ formatMoney(cost.session.wasted, cost.pricing.currency) }}</dd>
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
  gap: var(--cr-space-2);
}

.overview__headline {
  max-width: 68ch;
  font-size: var(--cr-text-lg);
  font-weight: 600;
  line-height: 1.5;
}

.overview__facts {
  display: flex;
  flex-wrap: wrap;
  gap: var(--cr-space-1);
}

.overview__grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(280px, 1fr));
  gap: var(--cr-space-3);
  align-items: start;
}

.block {
  display: flex;
  flex-direction: column;
  gap: var(--cr-space-2);
  padding: var(--cr-space-4);
  background: var(--cr-bg-raised);
  border: 1px solid var(--cr-border);
  border-radius: var(--cr-radius-lg);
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
  align-items: baseline;
  gap: var(--cr-space-2);
  width: 100%;
  padding: 6px 8px;
  color: inherit;
  text-align: left;
  background: transparent;
  border: 1px solid transparent;
  border-radius: var(--cr-radius-sm);
  cursor: pointer;
}

.waste:hover {
  background: var(--cr-bg-hover);
  border-color: var(--cr-border);
}

.waste__num {
  font-size: var(--cr-text-sm);
  font-weight: 700;
}

.waste__cause {
  flex: 1;
  font-size: var(--cr-text-xs);
  color: var(--cr-text-dim);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.waste__tok {
  font-size: var(--cr-text-xs);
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
}

.top-cause__label {
  font-size: var(--cr-text-md);
  font-weight: 600;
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

.pairs {
  display: flex;
  flex-direction: column;
  gap: 6px;
  margin: 0;
}

.pairs div {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: var(--cr-space-2);
}

.pairs dt {
  font-size: var(--cr-text-xs);
  color: var(--cr-text-dim);
}

.pairs dd {
  margin: 0;
  font-size: var(--cr-text-md);
  font-weight: 600;
}

.is-ok {
  color: var(--cr-ok);
}

.is-warn {
  color: var(--cr-warn);
}

.verdict {
  font-size: var(--cr-text-xs);
  font-weight: 600;
}
</style>
