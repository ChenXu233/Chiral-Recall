<script setup lang="ts">
import type { CostResponse } from '../types';
import { formatMoney, formatRate, formatTokens } from '../lib/format';

defineProps<{
  cost: CostResponse | null;
}>();
</script>

<template>
  <div class="cost">
    <template v-if="cost && cost.enabled">
      <div class="cr-kpis">
        <div class="cr-kpi">
          <span class="cr-kpi__label">缓存省下</span>
          <span class="cr-kpi__value cr-kpi__value--ok">
            {{ formatMoney(cost.session.saved, cost.pricing.currency) }}
          </span>
          <span class="cr-kpi__sub">相比同样 prompt 全量重算</span>
        </div>
        <div class="cr-kpi">
          <span class="cr-kpi__label">实际花费</span>
          <span class="cr-kpi__value">{{ formatMoney(cost.session.actual, cost.pricing.currency) }}</span>
          <span class="cr-kpi__sub">不用缓存要 {{ formatMoney(cost.session.full, cost.pricing.currency) }}</span>
        </div>
        <div class="cr-kpi">
          <span class="cr-kpi__label">浪费</span>
          <span class="cr-kpi__value cr-kpi__value--warn">
            {{ formatMoney(cost.session.wasted, cost.pricing.currency) }}
          </span>
          <span class="cr-kpi__sub">未命中 / 部分命中时没被复用的输入</span>
        </div>
        <div class="cr-kpi">
          <span class="cr-kpi__label">prompt token</span>
          <span class="cr-kpi__value">{{ formatTokens(cost.session.prompt_tokens) }}</span>
          <span class="cr-kpi__sub">
            {{ formatTokens(cost.session.cached_input_tokens) }} 命中 ·
            {{ formatTokens(cost.session.cache_write_tokens) }} 写入
          </span>
        </div>
      </div>

      <section class="cr-section">
        <h3 class="cr-section__title">配置的单价（每 1M token）</h3>
        <table class="cr-table rate-table">
          <tbody>
            <tr><td>输入</td><td class="num cr-num">{{ formatRate(cost.pricing.input_per_m, cost.pricing.currency) }}</td></tr>
            <tr><td>命中缓存输入</td><td class="num cr-num">{{ formatRate(cost.pricing.cached_input_per_m, cost.pricing.currency) }}</td></tr>
            <tr><td>缓存写入</td><td class="num cr-num">{{ formatRate(cost.pricing.cache_write_per_m || cost.pricing.input_per_m, cost.pricing.currency) }}</td></tr>
            <tr><td>输出</td><td class="num cr-num">{{ formatRate(cost.pricing.output_per_m, cost.pricing.currency) }}</td></tr>
          </tbody>
        </table>
      </section>

      <section v-if="cost.turns.length" class="cr-section">
        <h3 class="cr-section__title">逐轮</h3>
        <table class="cr-table">
          <thead>
            <tr>
              <th>轮次</th>
              <th class="num">prompt / 命中</th>
              <th class="num">实际</th>
              <th class="num">省下</th>
              <th class="num">浪费</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="row in cost.turns" :key="row.turn_number">
              <td class="cr-mono">#{{ row.turn_number }}</td>
              <td class="num cr-num">
                {{ formatTokens(row.cost.prompt_tokens) }} / {{ formatTokens(row.cost.cached_input_tokens) }}
              </td>
              <td class="num cr-num">{{ formatMoney(row.cost.actual, cost.pricing.currency) }}</td>
              <td class="num cr-num is-ok">{{ formatMoney(row.cost.saved, cost.pricing.currency) }}</td>
              <td class="num cr-num is-warn">{{ formatMoney(row.cost.wasted, cost.pricing.currency) }}</td>
            </tr>
          </tbody>
        </table>
      </section>

      <p class="cr-note">
        金额按部署方填写的单价估算，不是账单。没有配 <code>PRICE_CACHE_WRITE_PER_M</code> 时，
        缓存写入按输入价计。
      </p>
    </template>

    <div v-else class="cr-empty">
      <p class="cr-empty__title">没有开启成本统计</p>
      <p class="cr-empty__body">
        配 <code>PRICE_INPUT_PER_M</code>、<code>PRICE_CACHED_INPUT_PER_M</code>、
        <code>PRICE_OUTPUT_PER_M</code>（每 1M token；可选 <code>PRICE_CURRENCY</code> 与
        <code>PRICE_CACHE_WRITE_PER_M</code>）才能算钱。这里不会猜任何数字。
      </p>
    </div>
  </div>
</template>

<style scoped>
.cost {
  padding: var(--cr-space-5);
}

.num {
  text-align: right;
  white-space: nowrap;
}

.rate-table {
  max-width: 420px;
}

.is-ok {
  color: var(--cr-ok);
}

.is-warn {
  color: var(--cr-warn);
}
</style>
