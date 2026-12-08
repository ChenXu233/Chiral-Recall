<script setup lang="ts">
import { computed } from 'vue';
import type { CacheInference, CacheRuleResponse } from '../types';
import { byteSourceLabel, confidenceTerm } from '../lib/labels';
import { formatDuration, formatInt, formatTokens } from '../lib/format';

const props = defineProps<{
  rule: CacheRuleResponse | null;
}>();

const inferred = computed<CacheInference | null>(() => props.rule?.inferred ?? null);

const confidence = computed(() => confidenceTerm(inferred.value?.confidence));

/**
 * 只剩一个候选时才给出确定值。候选还没收敛却报一个精确数字，
 * 正是这个项目存在的意义所在的反面。
 */
const blockLabel = computed(() => {
  if (inferred.value?.exact_hits) return '不适用 · 直报精确值';
  const divisors = inferred.value?.block_divisors ?? [];
  if (divisors.length === 0) return '未知';
  if (divisors.length === 1) return `${divisors[0]} token`;
  return `${divisors.join(' / ')}（尚未收敛）`;
});

const minLabel = computed(() => {
  const info = inferred.value;
  if (!info) return '未知';
  const lower = info.min_cache_tokens_lower ?? 0;
  const upper = info.min_cache_tokens_upper ?? 0;
  if (upper === 0) return '未知';
  if (lower > 0) return `${lower} – ${upper} token`;
  return `≤ ${upper} token`;
});

/** 没有命中样本时 boundary_tokens 是缺失的，显示 0 会读成「前缀是空的」。 */
const boundaryLabel = computed(() => {
  const tokens = inferred.value?.boundary_tokens;
  if (tokens === undefined || tokens === null) return '未测出';
  return formatTokens(tokens);
});

const ttlLabel = computed(() => {
  const info = inferred.value;
  if (!info) return '未知';
  const lower = info.ttl_lower_seconds ?? 0;
  const upper = info.ttl_upper_seconds ?? 0;
  if (lower === 0 && upper === 0) return '未知';
  if (lower > 0 && upper > 0) return `${formatDuration(lower)} – ${formatDuration(upper)}`;
  if (lower > 0) return `≥ ${formatDuration(lower)}`;
  return `< ${formatDuration(upper)}`;
});
</script>

<template>
  <div class="rule">
    <template v-if="rule">
      <div class="cr-kpis">
        <div class="cr-kpi">
          <span class="cr-kpi__label">缓存家族</span>
          <span class="cr-kpi__value cr-kpi__value--accent rule__family">{{ rule.effective.family }}</span>
          <span class="cr-kpi__sub">{{ rule.provider }} / {{ rule.model }}</span>
        </div>
        <div class="cr-kpi">
          <span class="cr-kpi__label">block 大小</span>
          <span class="cr-kpi__value rule__small">{{ blockLabel }}</span>
          <span class="cr-kpi__sub">{{ byteSourceLabel(rule.effective.block_source) }}</span>
        </div>
        <div class="cr-kpi">
          <span class="cr-kpi__label">最小可缓存</span>
          <span class="cr-kpi__value rule__small">{{ minLabel }}</span>
          <span class="cr-kpi__sub">{{ byteSourceLabel(rule.effective.min_source) }}</span>
        </div>
        <div class="cr-kpi">
          <span class="cr-kpi__label">保留期</span>
          <span class="cr-kpi__value rule__small">{{ ttlLabel }}</span>
          <span class="cr-kpi__sub">实测反推，不是文档值</span>
        </div>
        <div class="cr-kpi">
          <span class="cr-kpi__label">稳定前缀</span>
          <span class="cr-kpi__value" :class="{ 'rule__unknown': boundaryLabel === '未测出' }">
            {{ boundaryLabel }}
          </span>
          <span class="cr-kpi__sub">
            <template v-if="inferred?.stable_prefix_bytes">
              {{ formatInt(inferred.stable_prefix_bytes) }} 字节共用
            </template>
            <template v-else>还没有可比较的多轮</template>
          </span>
        </div>
        <div class="cr-kpi">
          <span class="cr-kpi__label">置信度</span>
          <span class="cr-kpi__value rule__small" :class="`is-${confidence.tone}`">
            {{ confidence.short }}
          </span>
          <span class="cr-kpi__sub">
            {{ inferred?.hit_samples ?? 0 }} 次命中 / {{ inferred?.samples ?? 0 }} 个样本
          </span>
        </div>
      </div>

      <section v-if="inferred?.evidence?.length" class="cr-section">
        <h3 class="cr-section__title">证据</h3>
        <ul class="lines">
          <li v-for="line in inferred.evidence" :key="line">{{ line }}</li>
        </ul>
      </section>

      <section v-if="inferred?.warnings?.length" class="cr-section">
        <h3 class="cr-section__title">矛盾之处</h3>
        <ul class="lines is-warn">
          <li v-for="line in inferred.warnings" :key="line">{{ line }}</li>
        </ul>
      </section>

      <section class="cr-section">
        <h3 class="cr-section__title">provider 侧的规矩</h3>
        <ul class="lines">
          <li v-for="note in rule.effective.notes ?? []" :key="note">{{ note }}</li>
          <li v-if="rule.effective.max_breakpoints > 0">
            每个请求最多 {{ rule.effective.max_breakpoints }} 个 cache 断点
          </li>
          <li v-if="rule.effective.explicit_markers">
            没有 cache_control 标记就什么都不缓存
          </li>
        </ul>
      </section>

      <p class="cr-note">
        标「本部署实测」的数字来自这台机器记录到的 usage；标「官方文档」的是 provider 公布的规则。
        两者都有时以实测为准。
      </p>
    </template>

    <div v-else class="cr-empty">
      <p class="cr-empty__title">还没有缓存规则</p>
      <p class="cr-empty__body">这个会话至少要先有一轮记录，才谈得上反推缓存分区。</p>
    </div>
  </div>
</template>

<style scoped>
.rule {
  padding: var(--cr-space-5);
}

.rule .cr-kpis {
  grid-template-columns: repeat(auto-fit, minmax(118px, 1fr));
}

.rule__family {
  font-size: var(--cr-text-lg);
}

.rule__unknown {
  font-size: var(--cr-text-md);
  color: var(--cr-text-faint);
}

.rule__small {
  font-size: var(--cr-text-md);
  line-height: 1.4;
  word-break: break-word;
}

.is-ok {
  color: var(--cr-ok);
}

.is-warn {
  color: var(--cr-warn);
}

.is-neutral {
  color: var(--cr-text-dim);
}

.lines {
  font-size: var(--cr-text-sm);
  line-height: 1.9;
  color: var(--cr-text-dim);
}

.lines.is-warn {
  color: var(--cr-warn);
}
</style>
