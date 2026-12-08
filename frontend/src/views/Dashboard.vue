<script setup lang="ts">
import { computed } from 'vue';
import { useDashboard, type TabId } from '../composables/useDashboard';
import { useTheme } from '../composables/useTheme';
import { clientQualityTerm, promptKindTerm } from '../lib/labels';
import { formatAgo, formatMoney, formatPercent, formatTokens } from '../lib/format';
import ThemeToggle from '../components/ThemeToggle.vue';
import SessionSidebar from '../components/SessionSidebar.vue';
import TurnList from '../components/TurnList.vue';
import OverviewPanel from '../components/OverviewPanel.vue';
import DiffViewer from '../components/DiffViewer.vue';
import PromptDiffViewer from '../components/PromptDiffViewer.vue';
import OptimizerPreview from '../components/OptimizerPreview.vue';
import CauseRanking from '../components/CauseRanking.vue';
import CalibrationPanel from '../components/CalibrationPanel.vue';
import CostPanel from '../components/CostPanel.vue';
import CacheRulePanel from '../components/CacheRulePanel.vue';
import RepairPlanPanel from '../components/RepairPlanPanel.vue';
import EmptyState from '../components/EmptyState.vue';

const dash = useDashboard();
useTheme();

const {
  sessions,
  sessionsTotal,
  sessionsError,
  loadingSessions,
  loadingMore,
  hasMore,
  selectedSessionId,
  sessionDetail,
  sessionError,
  loadingSession,
  session,
  turns,
  selectedTurnNumber,
  selectedTurn,
  calibration,
  causeSummary,
  cost,
  cacheRule,
  diff,
  optimizedDiff,
  promptDiff,
  repairPlan,
  loadingTurn,
  turnError,
  activeTab,
  live,
  hitRate,
  cachedRatio,
  wastedTokens,
} = dash;

interface TabDef {
  id: TabId;
  label: string;
  hint: string;
  /** 数据没到时置灰而不是消失：标签位置固定，用户才会形成肌肉记忆。 */
  ready: boolean;
  /** 置灰时告诉用户差什么 */
  blocker?: string;
}

/**
 * 标签按「要回答的问题」排列，不按后端接口排列。
 * 第一个永远是这个会话现在什么状况，后面是往下追证据的路径。
 */
const tabs = computed<TabDef[]>(() => {
  const hasTurn = selectedTurnNumber.value > 0;
  const needTurn = hasTurn ? undefined : '先在上面选一轮';
  return [
    {
      id: 'overview',
      label: '概览',
      hint: '这个会话现在什么情况、损失在哪里、下一步看哪一轮',
      ready: true,
    },
    {
      id: 'causes',
      label: '成因',
      hint: '按浪费 token 排名的未命中原因，以及每类各占多少',
      ready: !!causeSummary.value,
      blocker: '这个会话还没有可用于排名的轮次',
    },
    {
      id: 'repair',
      label: '怎么修',
      hint: '这一轮能做什么、能回收多少，以及哪些动作做不成',
      ready: !!repairPlan.value,
      blocker: needTurn ?? '这一轮没有修复计划（缺少请求体或 usage）',
    },
    {
      id: 'prompt',
      label: 'prompt 变化',
      hint: '模型实际看到的内容从哪里开始不一样',
      ready: !!promptDiff.value,
      blocker: needTurn ?? '这一轮没有 prompt 对比',
    },
    {
      id: 'raw',
      label: '字节 diff',
      hint: '原始 JSON 的字节差异。这是证据层，通常不是原因',
      ready: hasTurn,
      blocker: needTurn,
    },
    {
      id: 'optimizer',
      label: '优化器',
      hint: '试算 S1 / S2 会怎么改这一轮；预览不会向上游发请求',
      ready: hasTurn,
      blocker: needTurn,
    },
    {
      id: 'calibration',
      label: '准确性',
      hint: '本地预测 vs provider 实测，误差有多大、还能不能信',
      ready: !!calibration.value && calibration.value.observed_turns > 0,
      blocker: '还没有带 usage 的轮次可以校准',
    },
    {
      id: 'rule',
      label: '缓存规则',
      hint: '这个 provider 的缓存到底怎么切分、保留多久',
      ready: !!cacheRule.value,
      blocker: '这个会话还没有足够轮次反推规则',
    },
    {
      id: 'cost',
      label: '花费',
      hint: '按部署方配置的单价估算的金额，不是账单',
      ready: !!cost.value?.enabled,
      blocker: '没有配置 PRICE_* 单价',
    },
  ];
});

/** 当前 tab 若被数据变化挤掉，退回概览，不停在空壳上。 */
const currentTab = computed(() => {
  const found = tabs.value.find((tab) => tab.id === activeTab.value && tab.ready);
  return found ? found.id : 'overview';
});

const activeTabDef = computed(() => tabs.value.find((tab) => tab.id === currentTab.value) ?? null);

const activeHint = computed(() => activeTabDef.value?.hint ?? '');

const orderedTurns = computed(() => [...turns.value].sort((a, b) => a.turn_number - b.turn_number));

const canStepBack = computed(() => {
  if (selectedTurnNumber.value === 0) return orderedTurns.value.length > 0;
  const index = orderedTurns.value.findIndex((t) => t.turn_number === selectedTurnNumber.value);
  return index > 0;
});

const canStepForward = computed(() => {
  if (selectedTurnNumber.value === 0) return false;
  const index = orderedTurns.value.findIndex((t) => t.turn_number === selectedTurnNumber.value);
  return index >= 0 && index < orderedTurns.value.length - 1;
});

const clientChip = computed(() => {
  const quality = session.value?.client_quality;
  if (!quality || quality === 'absent') return null;
  return clientQualityTerm(quality);
});

/* ---- 会话头：命中率环、轮次分布、一句话结论 ---- */

/** 部分命中轮数：cache_hits 里 token 没吃满 prompt 的那些。 */
const partialTurns = computed(
  () => turns.value.filter((turn) => turn.cache_hit === true && (turn.token_usage?.cached_input_tokens ?? 0) < (turn.token_usage?.input_tokens ?? 0)).length,
);

/**
 * 完整命中轮数。后端的 cache_hits 把「部分命中」也算在命中里，
 * 分布条如果直接用 cache_hits 再加一次 partial，加起来会超过总轮数。
 */
const fullHits = computed(() => Math.max((session.value?.cache_hits ?? 0) - partialTurns.value, 0));

const hitTone = computed(() => {
  const rate = hitRate.value;
  if (rate === null) return 'faint';
  if (rate >= 0.7) return 'ok';
  if (rate >= 0.3) return 'warn';
  return 'danger';
});

/** 环的 stroke-dasharray：周长 2πr ≈ 113.1，按命中率截取。 */
const dialDash = computed(() => {
  const circumference = 2 * Math.PI * 18;
  const filled = Math.max(0, Math.min(1, hitRate.value ?? 0)) * circumference;
  return `${filled.toFixed(1)} ${circumference.toFixed(1)}`;
});

function turnShare(count: number): string {
  const total = turns.value.length;
  return total > 0 ? `${((count / total) * 100).toFixed(2)}%` : '0%';
}

const sessionVerdict = computed(() => {
  const value = session.value;
  if (!value) return '';
  const observed = value.cache_hits + value.cache_misses;
  if (observed === 0) return '还没有带 usage 的轮次，先在下面挑一轮看看 prompt。';
  const rate = value.cache_hits / observed;
  if (rate >= 0.85) return '缓存基本接上了，剩下的问题集中在少数几轮。';
  if (rate >= 0.5) return '缓存一半在起作用，浪费集中在少数几轮。';
  return '缓存大面积没接上，先看浪费最多的那一轮。';
});

function openTab(tab: 'causes' | 'calibration' | 'cost'): void {
  activeTab.value = tab;
}

/**
 * 从概览里点某一轮，落到真正能解释它的地方：先看怎么修，其次看 prompt 哪里变了，
 * 都没有才退回字节 diff。停在概览等于让用户自己再找一遍。
 */
async function openTurn(turnNumber: number): Promise<void> {
  await dash.selectTurn(turnNumber);
  if (repairPlan.value && repairPlan.value.plan.recoverable_tokens > 0) {
    activeTab.value = 'repair';
  } else if (promptDiff.value) {
    activeTab.value = 'prompt';
  } else if (diff.value) {
    activeTab.value = 'raw';
  } else {
    activeTab.value = 'overview';
  }
}
</script>

<template>
  <div class="app">
    <header class="topbar">
      <div class="topbar__brand">
        <span class="topbar__logo" aria-hidden="true">
          <!-- 与 docs/logo/logo-mark.svg 同一套路径：手性中心 + 四个互不相同的取代基（楔形键朝向观察者，虚楔形键背向观察者） -->
          <svg viewBox="0 0 48 48" fill="none" stroke-linecap="round">
            <line x1="20.8" y1="22.65" x2="13" y2="18.15" stroke="#2f6bff" stroke-width="2.6" stroke-linecap="round"/>
            <line x1="27.07" y1="22.43" x2="34.86" y2="17.17" stroke="#47bfff" stroke-width="2.6" stroke-linecap="round"/>
            <path d="M26.55 27.22L27.12 26.53L36.46 30.65L32.22 35.71Z" fill="#6d3fe0"/>
            <line x1="20.36" y1="27.82" x2="21.66" y2="28.83" stroke="#f59e0b" stroke-width="1.61" stroke-linecap="round"/>
            <line x1="18.75" y1="29" x2="20.9" y2="30.68" stroke="#f59e0b" stroke-width="1.61" stroke-linecap="round"/>
            <line x1="17.15" y1="30.19" x2="20.14" y2="32.53" stroke="#f59e0b" stroke-width="1.61" stroke-linecap="round"/>
            <line x1="15.54" y1="31.37" x2="19.38" y2="34.37" stroke="#f59e0b" stroke-width="1.61" stroke-linecap="round"/>
            <line x1="13.93" y1="32.55" x2="18.62" y2="36.22" stroke="#f59e0b" stroke-width="1.61" stroke-linecap="round"/>
            <circle cx="24" cy="24.5" r="3.3" fill="currentColor"/>
            <circle cx="8.24" cy="15.4" r="5" fill="#2f6bff"/>
            <circle cx="39.09" cy="14.32" r="4.6" fill="#47bfff"/>
            <circle cx="37.94" cy="36.2" r="4.2" fill="#6d3fe0"/>
            <circle cx="12.79" cy="38.84" r="4" fill="#f59e0b"/>
          </svg>
        </span>
        <div class="topbar__titles">
          <h1 class="topbar__name">Chiral-Recall</h1>
          <p class="topbar__tag">查清楚每一次前缀缓存为什么没命中</p>
        </div>
      </div>

      <div class="topbar__actions">
        <label class="live" :class="{ 'is-on': live }" :title="live ? '正在通过 SSE 接收新轮次' : '打开后自动接收新轮次'">
          <input v-model="live" type="checkbox" />
          <span class="live__dot" aria-hidden="true"></span>
          <span>实时</span>
        </label>
        <ThemeToggle />
      </div>
    </header>

    <div class="app__body">
      <SessionSidebar
        :sessions="sessions"
        :total="sessionsTotal"
        :selected-id="selectedSessionId"
        :has-more="hasMore"
        :loading="loadingSessions"
        :loading-more="loadingMore"
        @select="dash.selectSession"
        @load-more="dash.loadMoreSessions"
      />

      <main class="workspace">
        <div v-if="sessionsError" class="banner banner--error">{{ sessionsError }}</div>

        <EmptyState
          v-if="!sessionDetail"
          step="第 1 步 · 选一个会话"
          title="左边还没有选中任何会话"
        >
          <p class="prose">
            Chiral-Recall 拦在 OpenAI 兼容 / Anthropic 端点前面，把每一轮请求里
            <strong>模型到底看到了什么</strong>记下来，然后告诉你缓存为什么没接上。
          </p>
          <ol class="steps">
            <li>
              把客户端的 <code>base_url</code> 指向本代理（默认
              <code>http://localhost:9881/v1</code>），发一次请求。
            </li>
            <li>左侧列表出现会话后，点进去。</li>
            <li>点某一行轮次，右侧就会给出成因、prompt 变化和可执行的修复建议。</li>
          </ol>
          <p class="prose prose--dim">
            一条重要约定：<strong>本地预测只是预测</strong>，实际命中一律看 provider 返回的
            usage；两者矛盾时，界面会显示误差，而不是藏起来。
          </p>
        </EmptyState>

        <template v-else-if="session">
          <section class="session-head">
            <div class="session-head__row">
              <div class="session-head__id">
                <span class="session-head__label">会话</span>
                <code class="session-head__hash" :title="session.id">{{ session.id }}</code>
              </div>
              <div class="session-head__meta">
                <span class="cr-chip cr-chip--accent">{{ session.provider }}</span>
                <span class="cr-chip cr-chip--mono">{{ session.model }}</span>
                <span v-if="clientChip" class="cr-chip" :class="`cr-chip--${clientChip.tone}`" :title="clientChip.hint">
                  {{ clientChip.short }}
                </span>
                <span class="session-head__when">更新于 {{ formatAgo(session.updated_at) }}</span>
              </div>
            </div>

            <!--
              会话头只回答一件事：这个会话的缓存有没有起作用。
              命中率做成环 + 分布条（一眼看出命中 / 部分 / 未命中 / 无数据的比例），
              其余四个数字退成等宽的小格，不再各占一张大卡片抢注意力。
            -->
            <div class="headline">
              <div class="dial" :class="`is-${hitTone}`">
                <svg viewBox="0 0 44 44" aria-hidden="true">
                  <circle class="dial__track" cx="22" cy="22" r="18" />
                  <circle
                    class="dial__value"
                    cx="22"
                    cy="22"
                    r="18"
                    :stroke-dasharray="dialDash"
                    :transform="`rotate(-90 22 22)`"
                  />
                </svg>
                <span class="dial__num cr-num">{{ formatPercent(hitRate) }}</span>
              </div>

              <div class="headline__main">
                <p class="headline__text">{{ sessionVerdict }}</p>
                <div class="cr-stack" role="img" :aria-label="`完整命中 ${fullHits} 轮，部分命中 ${partialTurns} 轮，未命中 ${session.cache_misses} 轮，无数据 ${session.cache_unknown} 轮`">
                  <span v-if="fullHits" class="is-ok" :style="{ width: turnShare(fullHits) }"></span>
                  <span v-if="partialTurns" class="is-warn" :style="{ width: turnShare(partialTurns) }"></span>
                  <span v-if="session.cache_misses" class="is-danger" :style="{ width: turnShare(session.cache_misses) }"></span>
                  <span v-if="session.cache_unknown" class="is-faint" :style="{ width: turnShare(session.cache_unknown) }"></span>
                </div>
                <div class="legend">
                  <span v-if="fullHits"><i class="cr-dot is-ok"></i>{{ fullHits }} 完整命中</span>
                  <span v-if="partialTurns"><i class="cr-dot is-warn"></i>{{ partialTurns }} 部分命中</span>
                  <span><i class="cr-dot is-danger"></i>{{ session.cache_misses }} 未命中</span>
                  <span v-if="session.cache_unknown"><i class="cr-dot"></i>{{ session.cache_unknown }} 无 usage</span>
                </div>
              </div>

              <dl class="facts">
                <div>
                  <dt>命中 token</dt>
                  <dd class="cr-num">
                    {{ formatTokens(session.cached_input_tokens) }}
                    <small v-if="cachedRatio !== null" class="cr-faint">/ {{ formatPercent(cachedRatio) }}</small>
                  </dd>
                </div>
                <div>
                  <dt>浪费 token</dt>
                  <dd class="cr-num is-warn">{{ formatTokens(wastedTokens) }}</dd>
                </div>
                <div>
                  <dt>轮次</dt>
                  <dd class="cr-num">{{ session.turn_count }}</dd>
                </div>
                <div v-if="cost?.enabled">
                  <dt>缓存省下</dt>
                  <dd class="cr-num is-ok">{{ formatMoney(cost.session.saved, cost.pricing.currency) }}</dd>
                </div>
              </dl>
            </div>
          </section>

          <div v-if="sessionError" class="banner banner--error">{{ sessionError }}</div>
          <div v-if="turnError" class="banner banner--warn">{{ turnError }}</div>

          <section class="split">
            <div class="turns-col">
              <div class="turns-col__head">
                <span class="turns-col__title">轮次</span>
                <span class="turns-col__count cr-num">{{ turns.length }}</span>
                <span class="turns-col__hint">最新的在最上面</span>
              </div>
              <TurnList
                :turns="turns"
                :selected-turn="selectedTurnNumber"
                @select="dash.selectTurn"
              />
            </div>

            <div class="detail">
              <nav class="tabs" aria-label="视图">
                <div class="tabs__list">
                  <button
                    v-for="tab in tabs"
                    :key="tab.id"
                    class="tab"
                    :class="{ 'is-active': currentTab === tab.id, 'is-disabled': !tab.ready }"
                    :disabled="!tab.ready"
                    :title="tab.ready ? tab.hint : tab.blocker"
                    :aria-current="currentTab === tab.id"
                    @click="activeTab = tab.id"
                  >
                    {{ tab.label }}
                  </button>
                </div>

                <div class="tabs__nav">
                  <span v-if="selectedTurn" class="tabs__turn">
                    <span class="tabs__turn-label">第 <b class="cr-num">{{ selectedTurn.turn_number }}</b> 轮</span>
                    <span v-if="promptDiff" class="cr-chip cr-chip--mono" :title="promptKindTerm(promptDiff.kind).hint">
                      {{ promptKindTerm(promptDiff.kind).short }}
                    </span>
                  </span>
                  <span v-else class="tabs__turn cr-faint">未选中轮次</span>
                  <div class="tabs__steps">
                    <button
                      class="cr-btn cr-btn--ghost cr-btn--icon"
                      :disabled="!canStepBack"
                      title="上一轮"
                      aria-label="上一轮"
                      @click="dash.stepTurn(-1)"
                    >‹</button>
                    <button
                      class="cr-btn cr-btn--ghost cr-btn--icon"
                      :disabled="!canStepForward"
                      title="下一轮"
                      aria-label="下一轮"
                      @click="dash.stepTurn(1)"
                    >›</button>
                  </div>
                </div>
              </nav>

              <p class="tabs__hint">{{ activeHint }}</p>

              <div class="panel">
                <div v-if="loadingSession || loadingTurn" class="panel__loading">
                  <span class="spinner"></span>
                  正在读取…
                </div>

                <template v-else>
                  <OverviewPanel
                    v-if="currentTab === 'overview'"
                    :session="session"
                    :turns="turns"
                    :causes="causeSummary"
                    :calibration="calibration"
                    :cost="cost"
                    @open-turn="openTurn"
                    @open-tab="openTab"
                  />

                  <div v-else-if="currentTab === 'causes'" class="panel__scroll">
                    <CauseRanking :summary="causeSummary" />
                  </div>

                  <div v-else-if="currentTab === 'repair'" class="panel__scroll">
                    <RepairPlanPanel :plan="repairPlan" />
                  </div>

                  <div v-else-if="currentTab === 'prompt'" class="panel__fill">
                    <PromptDiffViewer :diff="promptDiff" :loading="false" />
                  </div>

                  <div v-else-if="currentTab === 'raw'" class="panel__fill">
                    <DiffViewer
                      :diff="diff"
                      :loading="false"
                      empty-hint="这一轮没有可用的字节 diff。"
                    />
                  </div>

                  <div v-else-if="currentTab === 'optimizer'" class="panel__fill">
                    <OptimizerPreview
                      :session-id="selectedSessionId"
                      :turn-number="selectedTurnNumber"
                      :applied-diff="optimizedDiff"
                    />
                  </div>

                  <div v-else-if="currentTab === 'calibration'" class="panel__scroll">
                    <CalibrationPanel :calibration="calibration" />
                  </div>

                  <div v-else-if="currentTab === 'rule'" class="panel__scroll">
                    <CacheRulePanel :rule="cacheRule" />
                  </div>

                  <div v-else-if="currentTab === 'cost'" class="panel__scroll">
                    <CostPanel :cost="cost" />
                  </div>

                  <div v-else class="cr-placeholder">
                    先在上面选一轮，再看它的证据。
                  </div>
                </template>
              </div>
            </div>
          </section>
        </template>

        <div v-else-if="loadingSession" class="cr-placeholder">正在打开会话…</div>
      </main>
    </div>
  </div>
</template>

<style scoped>
.app {
  display: flex;
  flex-direction: column;
  height: 100vh;
  overflow: hidden;
  background: var(--cr-bg);
}

/* ---------- 顶栏 ---------- */
.topbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--cr-space-4);
  flex: 0 0 var(--cr-topbar-h);
  padding: 0 var(--cr-space-4) 0 var(--cr-space-4);
  background: var(--cr-bg-panel);
  border-bottom: 1px solid var(--cr-border);
}

.topbar__brand {
  display: flex;
  align-items: center;
  gap: var(--cr-space-3);
  min-width: 0;
}

.topbar__logo {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex: 0 0 auto;
  /* 标记自带颜色，不垫底：中心原子跟随主题文字色 */
  color: var(--cr-text);
}

.topbar__logo svg {
  width: 24px;
  height: 24px;
}

.topbar__titles {
  display: flex;
  align-items: baseline;
  gap: var(--cr-space-3);
  min-width: 0;
}

.topbar__name {
  font-size: var(--cr-text-base);
  font-weight: 700;
  letter-spacing: -0.01em;
  white-space: nowrap;
}

.topbar__tag {
  font-size: var(--cr-text-xs);
  color: var(--cr-text-faint);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.topbar__actions {
  display: flex;
  align-items: center;
  gap: var(--cr-space-3);
  flex: 0 0 auto;
}

.live {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 28px;
  padding: 0 11px 0 9px;
  font-size: var(--cr-text-xs);
  font-weight: 600;
  color: var(--cr-text-dim);
  background: var(--cr-bg-sunken);
  border: 1px solid var(--cr-border-subtle);
  border-radius: var(--cr-radius-pill);
  cursor: pointer;
  user-select: none;
  transition: color var(--cr-dur-fast) var(--cr-ease),
    border-color var(--cr-dur-fast) var(--cr-ease);
}

.live:hover {
  color: var(--cr-text);
}

.live.is-on {
  color: var(--cr-ok);
  border-color: var(--cr-ok-border);
}

.live input {
  position: absolute;
  opacity: 0;
  width: 0;
  height: 0;
}

.live__dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--cr-border-strong);
  transition: background var(--cr-dur-fast) var(--cr-ease),
    box-shadow var(--cr-dur-fast) var(--cr-ease);
}

.live.is-on .live__dot {
  background: var(--cr-ok);
  box-shadow: 0 0 0 3px var(--cr-ok-soft);
}

.live input:focus-visible + .live__dot {
  box-shadow: var(--cr-focus-ring);
}

/* ---------- 主体 ---------- */
.app__body {
  display: flex;
  flex: 1;
  min-height: 0;
}

.app__body > :first-child {
  flex: 0 0 var(--cr-sidebar-w);
  width: var(--cr-sidebar-w);
}

.workspace {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
}

.banner {
  display: flex;
  align-items: center;
  gap: var(--cr-space-2);
  padding: 9px var(--cr-space-4);
  font-size: var(--cr-text-sm);
  border-bottom: 1px solid var(--cr-border);
}

.banner--error {
  color: var(--cr-danger);
  background: var(--cr-danger-soft);
}

.banner--warn {
  color: var(--cr-warn);
  background: var(--cr-warn-soft);
}

/* ---------- 会话头 ---------- */
.session-head {
  flex: 0 0 auto;
  padding: var(--cr-space-4) var(--cr-space-5);
  background: var(--cr-bg-panel);
  border-bottom: 1px solid var(--cr-border);
}

.session-head__row {
  display: flex;
  align-items: center;
  gap: var(--cr-space-3);
  flex-wrap: wrap;
  margin-bottom: var(--cr-space-4);
}

.session-head__id {
  display: flex;
  align-items: baseline;
  gap: 8px;
  min-width: 0;
}

.session-head__label {
  font-size: var(--cr-text-2xs);
  font-weight: 700;
  letter-spacing: 0.08em;
  color: var(--cr-text-faint);
}

.session-head__hash {
  font-size: var(--cr-text-md);
  font-weight: 600;
  color: var(--cr-text);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.session-head__meta {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  margin-left: auto;
}

.session-head__when {
  font-size: var(--cr-text-xs);
  color: var(--cr-text-faint);
}

/* 命中率环 + 结论 + 分布 + 四个数：一行说完这个会话的状态 */
.headline {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr) auto;
  align-items: center;
  gap: var(--cr-space-5);
}

.dial {
  position: relative;
  display: grid;
  place-items: center;
  width: 62px;
  height: 62px;
}

.dial svg {
  width: 100%;
  height: 100%;
}

.dial__track {
  fill: none;
  stroke: var(--cr-track);
  stroke-width: 5;
}

.dial__value {
  fill: none;
  stroke: var(--cr-border-strong);
  stroke-width: 5;
  stroke-linecap: round;
  transition: stroke-dasharray var(--cr-dur-base) var(--cr-ease);
}

.dial.is-ok .dial__value {
  stroke: var(--cr-ok);
}

.dial.is-warn .dial__value {
  stroke: var(--cr-warn);
}

.dial.is-danger .dial__value {
  stroke: var(--cr-danger);
}

.dial__num {
  position: absolute;
  font-size: var(--cr-text-lg);
  font-weight: 700;
  letter-spacing: -0.03em;
  color: var(--cr-text);
}

.headline__main {
  display: flex;
  flex-direction: column;
  gap: var(--cr-space-2);
  min-width: 0;
}

.headline__text {
  font-size: var(--cr-text-base);
  font-weight: 600;
  line-height: 1.4;
  color: var(--cr-text);
}

.legend {
  display: flex;
  flex-wrap: wrap;
  gap: 4px var(--cr-space-4);
  font-size: var(--cr-text-xs);
  color: var(--cr-text-dim);
}

.legend span {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.facts {
  display: grid;
  grid-auto-flow: column;
  grid-auto-columns: minmax(84px, auto);
  gap: 0 var(--cr-space-6);
  margin: 0;
  padding-left: var(--cr-space-5);
  border-left: 1px solid var(--cr-border-subtle);
}

.facts dt {
  font-size: var(--cr-text-2xs);
  font-weight: 600;
  color: var(--cr-text-faint);
  white-space: nowrap;
}

.facts dd {
  margin: 2px 0 0;
  font-size: var(--cr-text-lg);
  font-weight: 650;
  letter-spacing: -0.02em;
  color: var(--cr-text);
  white-space: nowrap;
}

.facts dd small {
  margin-left: 4px;
  font-size: var(--cr-text-xs);
  font-weight: 500;
  letter-spacing: 0;
}

.facts dd.is-ok {
  color: var(--cr-ok);
}

.facts dd.is-warn {
  color: var(--cr-warn);
}

/* ---------- 分栏 ---------- */
.split {
  display: flex;
  flex: 1;
  min-height: 0;
}

.turns-col {
  display: flex;
  flex: 0 0 var(--cr-turns-w);
  width: var(--cr-turns-w);
  flex-direction: column;
  min-height: 0;
  background: var(--cr-bg-panel);
  border-right: 1px solid var(--cr-border);
}

.turns-col__head {
  display: flex;
  align-items: center;
  gap: var(--cr-space-2);
  height: 41px;
  padding: 0 var(--cr-space-3);
  border-bottom: 1px solid var(--cr-border);
}

.turns-col__title {
  font-size: var(--cr-text-2xs);
  font-weight: 700;
  letter-spacing: 0.08em;
  color: var(--cr-text-faint);
}

.turns-col__count {
  padding: 1px 7px;
  font-size: var(--cr-text-2xs);
  color: var(--cr-text-dim);
  background: var(--cr-bg-sunken);
  border-radius: var(--cr-radius-pill);
}

.turns-col__hint {
  margin-left: auto;
  font-size: var(--cr-text-2xs);
  color: var(--cr-text-faint);
}

.detail {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
  background: var(--cr-bg);
}

/* ---------- 标签 ---------- */
.tabs {
  display: flex;
  align-items: center;
  gap: var(--cr-space-3);
  height: 41px;
  padding: 0 var(--cr-space-3);
  background: var(--cr-bg-panel);
  border-bottom: 1px solid var(--cr-border);
}

.tabs__list {
  display: flex;
  align-items: center;
  gap: 2px;
  min-width: 0;
  overflow-x: auto;
  scrollbar-width: none;
}

.tabs__list::-webkit-scrollbar {
  display: none;
}

.tab {
  position: relative;
  flex: 0 0 auto;
  height: 40px;
  padding: 0 11px;
  font-size: var(--cr-text-sm);
  font-weight: 600;
  color: var(--cr-text-dim);
  white-space: nowrap;
  background: none;
  border: none;
  cursor: pointer;
  transition: color var(--cr-dur-fast) var(--cr-ease);
}

.tab::after {
  content: "";
  position: absolute;
  right: 8px;
  bottom: 0;
  left: 8px;
  height: 2px;
  background: transparent;
  border-radius: var(--cr-radius-pill) var(--cr-radius-pill) 0 0;
  transition: background var(--cr-dur-fast) var(--cr-ease);
}

.tab:hover {
  color: var(--cr-text);
}

.tab.is-active {
  color: var(--cr-accent);
}

.tab.is-active::after {
  background: var(--cr-accent);
}

.tab.is-disabled {
  color: var(--cr-text-faint);
  cursor: not-allowed;
  opacity: 0.6;
}

.tab.is-disabled:hover {
  color: var(--cr-text-faint);
}

.tabs__nav {
  display: flex;
  align-items: center;
  gap: var(--cr-space-2);
  flex: 0 0 auto;
  margin-left: auto;
}

.tabs__turn {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: var(--cr-text-xs);
  color: var(--cr-text-dim);
  white-space: nowrap;
}

.tabs__turn-label b {
  color: var(--cr-text);
}

.tabs__steps {
  display: inline-flex;
  gap: 2px;
}

.tabs__hint {
  padding: 8px var(--cr-space-5);
  font-size: var(--cr-text-xs);
  color: var(--cr-text-faint);
  background: var(--cr-bg);
  border-bottom: 1px solid var(--cr-border-subtle);
}

.panel {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-height: 0;
  position: relative;
}

.panel__scroll {
  flex: 1;
  min-height: 0;
  overflow: auto;
}

.panel__fill {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-height: 0;
}

.panel__loading {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: var(--cr-space-2);
  flex: 1;
  font-size: var(--cr-text-sm);
  color: var(--cr-text-dim);
}

.spinner {
  width: 13px;
  height: 13px;
  border: 2px solid var(--cr-border-strong);
  border-top-color: var(--cr-accent);
  border-radius: 50%;
  animation: spin 600ms linear infinite;
}

@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}

/* ---------- 首次引导 ---------- */
.prose {
  max-width: 62ch;
  margin-bottom: var(--cr-space-3);
  font-size: var(--cr-text-base);
  line-height: 1.8;
  color: var(--cr-text-dim);
}

.prose strong {
  color: var(--cr-text);
}

.prose--dim {
  margin-top: var(--cr-space-4);
  font-size: var(--cr-text-sm);
}

.prose code,
.steps code {
  padding: 1px 5px;
  font-size: 0.92em;
  color: var(--cr-text);
  background: var(--cr-bg-sunken);
  border: 1px solid var(--cr-border-subtle);
  border-radius: var(--cr-radius-xs);
}

.steps {
  display: flex;
  flex-direction: column;
  gap: var(--cr-space-2);
  margin: 0 0 var(--cr-space-4);
  padding-left: 20px;
  font-size: var(--cr-text-sm);
  line-height: 1.8;
  color: var(--cr-text-dim);
}

/* ---------- 中等宽度：会话头三段挤不下就换行 ---------- */
@media (max-width: 1320px) {
  .headline {
    grid-template-columns: auto minmax(0, 1fr);
    gap: var(--cr-space-4);
  }

  .facts {
    grid-column: 1 / -1;
    grid-auto-flow: row;
    grid-template-columns: repeat(auto-fit, minmax(110px, 1fr));
    gap: var(--cr-space-3) var(--cr-space-5);
    padding-top: var(--cr-space-3);
    padding-left: 0;
    border-top: 1px solid var(--cr-border-subtle);
    border-left: none;
  }
}

/* ---------- 窄窗口：纵向堆叠，两列表都变成横向滑条 ---------- */
@media (max-width: 960px) {
  .app__body {
    flex-direction: column;
  }

  .app__body > :first-child {
    flex: 0 0 auto;
    width: 100%;
  }

  .split {
    flex-direction: column;
  }

  .turns-col {
    flex: 0 0 auto;
    width: 100%;
    border-right: none;
    border-bottom: 1px solid var(--cr-border);
  }

  .topbar__tag {
    display: none;
  }

  .session-head {
    padding: var(--cr-space-3) var(--cr-space-4);
  }

  .tabs {
    padding: 0 var(--cr-space-2);
  }

  .tabs__hint {
    padding: 7px var(--cr-space-4);
  }
}

@media (max-width: 560px) {
  .headline {
    grid-template-columns: minmax(0, 1fr);
  }

  .dial {
    display: none;
  }

  .facts {
    gap: var(--cr-space-3) var(--cr-space-4);
  }

  /*
   * 窄屏下标签和轮次导航抢同一条 420px：标签被挤到只剩「概览 / 成因」。
   * 改成上下两行——标签独占一行可横向滚，轮次导航单独一行。
   */
  .tabs {
    flex-wrap: wrap;
    height: auto;
    padding: 0;
  }

  .tabs__list {
    flex: 1 1 100%;
    order: 2;
    padding: 0 var(--cr-space-2);
    border-top: 1px solid var(--cr-border-subtle);
  }

  .tabs__nav {
    flex: 1 1 100%;
    justify-content: space-between;
    margin-left: 0;
    padding: 4px var(--cr-space-3);
  }
}
</style>
