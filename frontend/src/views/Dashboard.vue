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
  /** 数据还没到就置灰，而不是让标签突然消失导致位置乱跳 */
  available: boolean;
}

/**
 * 标签按「问题」分组，不按后端接口分组。
 * 第一个永远是这个会话现在什么状况，其余是往下追证据的路径。
 */
const tabs = computed<TabDef[]>(() => {
  const hasTurn = selectedTurnNumber.value > 0;
  const list: TabDef[] = [
    {
      id: 'overview',
      label: '概览',
      hint: '这个会话现在什么情况，损失在哪里',
      available: true,
    },
    {
      id: 'causes',
      label: '成因',
      hint: '按浪费 token 排名的未命中原因',
      available: !!causeSummary,
    },
    {
      id: 'repair',
      label: '怎么修',
      hint: '这一轮能做什么，以及哪些动作做不成',
      available: hasTurn && !!repairPlan,
    },
    {
      id: 'prompt',
      label: 'prompt 变化',
      hint: '模型看到的内容从哪里开始不一样',
      available: hasTurn && !!promptDiff,
    },
    {
      id: 'raw',
      label: '字节 diff',
      hint: '原始 JSON 的字节差异，证据层，不是原因',
      available: hasTurn,
    },
    {
      id: 'optimizer',
      label: '优化器',
      hint: '看看 S1 / S2 会怎么改这一轮，不会真的发出去',
      available: hasTurn,
    },
    {
      id: 'calibration',
      label: '准确性',
      hint: '本地预测 vs provider 实测，误差多大',
      available: !!calibration,
    },
    {
      id: 'rule',
      label: '缓存规则',
      hint: '这个 provider 的缓存到底怎么切分',
      available: !!cacheRule,
    },
    {
      id: 'cost',
      label: '花费',
      hint: '按配置单价估算的金额',
      available: !!cost.value?.enabled,
    },
  ];
  return list;
});

const visibleTabs = computed(() => tabs.value.filter((tab) => tab.available));

/** 当前 tab 被数据变化挤掉时回到概览，别停在一个空壳上。 */
const currentTab = computed(() => {
  const found = visibleTabs.value.find((tab) => tab.id === activeTab.value);
  return found ? found.id : 'overview';
});

const activeHint = computed(
  () => visibleTabs.value.find((tab) => tab.id === currentTab.value)?.hint ?? '',
);

const orderedTurns = computed(() => [...turns.value].sort((a, b) => a.turn_number - b.turn_number));

const turnPosition = computed(() => {
  if (selectedTurnNumber.value === 0) return '';
  const index = orderedTurns.value.findIndex((t) => t.turn_number === selectedTurnNumber.value);
  return index >= 0 ? `第 ${index + 1} / ${orderedTurns.value.length} 轮` : '';
});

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

function openTab(tab: 'causes' | 'calibration' | 'cost'): void {
  activeTab.value = tab;
}

function openTurn(turnNumber: number): void {
  void dash.selectTurn(turnNumber);
  activeTab.value = 'overview';
}
</script>

<template>
  <div class="app">
    <header class="topbar">
      <div class="topbar__brand">
        <span class="topbar__logo" aria-hidden="true">CR</span>
        <div class="topbar__titles">
          <h1 class="topbar__name">Chiral-Recall</h1>
          <p class="topbar__tag">查清楚每一次前缀缓存为什么没命中</p>
        </div>
      </div>

      <div class="topbar__actions">
        <label class="live" :title="live ? '正在通过 SSE 接收新轮次' : '打开后自动接收新轮次'">
          <input v-model="live" type="checkbox" />
          <span class="live__dot" :class="{ 'is-on': live }"></span>
          实时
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

            <div class="cr-kpis session-head__kpis">
              <div class="cr-kpi">
                <span class="cr-kpi__label">命中率</span>
                <span
                  class="cr-kpi__value"
                  :class="hitRate === null ? '' : hitRate >= 0.7 ? 'cr-kpi__value--ok' : hitRate >= 0.3 ? 'cr-kpi__value--warn' : 'cr-kpi__value--danger'"
                >{{ formatPercent(hitRate) }}</span>
                <span class="cr-kpi__sub">
                  {{ session.cache_hits }} 命中 · {{ session.cache_misses }} 未命中 ·
                  {{ session.cache_unknown }} 无数据
                </span>
              </div>
              <div class="cr-kpi">
                <span class="cr-kpi__label">命中 token</span>
                <span class="cr-kpi__value">{{ formatTokens(session.cached_input_tokens) }}</span>
                <span class="cr-kpi__sub">
                  共 {{ formatTokens(session.input_tokens) }} prompt
                  <template v-if="cachedRatio !== null"> · {{ formatPercent(cachedRatio) }}</template>
                </span>
              </div>
              <div class="cr-kpi">
                <span class="cr-kpi__label">浪费 token</span>
                <span class="cr-kpi__value cr-kpi__value--warn">{{ formatTokens(wastedTokens) }}</span>
                <span class="cr-kpi__sub">没被缓存复用的 prompt</span>
              </div>
              <div class="cr-kpi">
                <span class="cr-kpi__label">轮次</span>
                <span class="cr-kpi__value">{{ session.turn_count }}</span>
                <span class="cr-kpi__sub">{{ turnPosition || '还没选中某一轮' }}</span>
              </div>
              <div v-if="cost?.enabled" class="cr-kpi">
                <span class="cr-kpi__label">缓存省下</span>
                <span class="cr-kpi__value cr-kpi__value--ok">
                  {{ formatMoney(cost.session.saved, cost.pricing.currency) }}
                </span>
                <span class="cr-kpi__sub">实际 {{ formatMoney(cost.session.actual, cost.pricing.currency) }}</span>
              </div>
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
                <button
                  v-for="tab in visibleTabs"
                  :key="tab.id"
                  class="tab"
                  :class="{ 'is-active': currentTab === tab.id }"
                  :aria-current="currentTab === tab.id"
                  @click="activeTab = tab.id"
                >
                  {{ tab.label }}
                </button>

                <div class="tabs__nav">
                  <span v-if="selectedTurn" class="tabs__turn">
                    第 <b class="cr-num">{{ selectedTurn.turn_number }}</b> 轮
                    <span v-if="promptDiff" class="cr-chip cr-chip--mono">
                      {{ promptKindTerm(promptDiff.kind).short }}
                    </span>
                  </span>
                  <button
                    class="cr-btn cr-btn--ghost cr-btn--icon"
                    :disabled="!canStepBack"
                    title="上一轮"
                    @click="dash.stepTurn(-1)"
                  >‹</button>
                  <button
                    class="cr-btn cr-btn--ghost cr-btn--icon"
                    :disabled="!canStepForward"
                    title="下一轮"
                    @click="dash.stepTurn(1)"
                  >›</button>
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
  padding: 0 var(--cr-space-4) 0 var(--cr-space-3);
  background: var(--cr-bg-panel);
  border-bottom: 1px solid var(--cr-border);
}

.topbar__brand {
  display: flex;
  align-items: center;
  gap: var(--cr-space-2);
  min-width: 0;
}

.topbar__logo {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  font-family: var(--cr-font-mono);
  font-size: var(--cr-text-xs);
  font-weight: 700;
  color: var(--cr-on-accent);
  background: linear-gradient(135deg, var(--cr-accent), var(--cr-violet));
  border-radius: var(--cr-radius-sm);
}

.topbar__titles {
  min-width: 0;
}

.topbar__name {
  font-size: var(--cr-text-base);
  font-weight: 650;
  line-height: 1.2;
}

.topbar__tag {
  font-size: var(--cr-text-2xs);
  color: var(--cr-text-faint);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.topbar__actions {
  display: flex;
  align-items: center;
  gap: var(--cr-space-3);
}

.live {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: var(--cr-text-xs);
  font-weight: 600;
  color: var(--cr-text-dim);
  cursor: pointer;
  user-select: none;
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
  transition: background var(--cr-dur-fast), box-shadow var(--cr-dur-fast);
}

.live__dot.is-on {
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
  padding: 8px 16px;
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
  padding: var(--cr-space-3) var(--cr-space-4);
  background: var(--cr-bg-panel);
  border-bottom: 1px solid var(--cr-border);
}

.session-head__row {
  display: flex;
  align-items: center;
  gap: var(--cr-space-3);
  flex-wrap: wrap;
  margin-bottom: var(--cr-space-3);
}

.session-head__id {
  display: flex;
  align-items: baseline;
  gap: 6px;
  min-width: 0;
}

.session-head__label {
  font-size: var(--cr-text-2xs);
  font-weight: 700;
  letter-spacing: 0.06em;
  text-transform: uppercase;
  color: var(--cr-text-faint);
}

.session-head__hash {
  font-size: var(--cr-text-md);
  font-weight: 600;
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

.session-head__kpis {
  grid-template-columns: repeat(auto-fit, minmax(140px, 1fr));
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
  padding: var(--cr-space-2) var(--cr-space-3);
  border-bottom: 1px solid var(--cr-border);
}

.turns-col__title {
  font-size: var(--cr-text-xs);
  font-weight: 700;
  letter-spacing: 0.06em;
  text-transform: uppercase;
  color: var(--cr-text-faint);
}

.turns-col__count {
  font-size: var(--cr-text-2xs);
  padding: 0 6px;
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
}

/* ---------- 标签 ---------- */
.tabs {
  display: flex;
  align-items: center;
  gap: 2px;
  padding: 0 var(--cr-space-3);
  overflow-x: auto;
  background: var(--cr-bg-panel);
  border-bottom: 1px solid var(--cr-border);
}

.tab {
  padding: 10px 10px;
  font-size: var(--cr-text-sm);
  font-weight: 600;
  color: var(--cr-text-dim);
  white-space: nowrap;
  background: none;
  border: none;
  border-bottom: 2px solid transparent;
  cursor: pointer;
  transition: color var(--cr-dur-fast), border-color var(--cr-dur-fast);
}

.tab:hover {
  color: var(--cr-text);
}

.tab.is-active {
  color: var(--cr-accent);
  border-bottom-color: var(--cr-accent);
}

.tabs__nav {
  display: flex;
  align-items: center;
  gap: var(--cr-space-1);
  margin-left: auto;
  padding-left: var(--cr-space-3);
}

.tabs__turn {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: var(--cr-text-xs);
  color: var(--cr-text-dim);
  white-space: nowrap;
}

.tabs__hint {
  padding: 6px var(--cr-space-4);
  font-size: var(--cr-text-xs);
  color: var(--cr-text-faint);
  background: var(--cr-bg-panel);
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

/* ---------- 窄屏：单列堆叠 ---------- */
@media (max-width: 1080px) {
  .app__body {
    flex-direction: column;
  }

  .app__body > :first-child {
    flex: 0 0 auto;
    width: 100%;
    max-height: 34vh;
    border-right: none;
    border-bottom: 1px solid var(--cr-border);
  }

  .split {
    flex-direction: column;
  }

  .turns-col {
    flex: 0 0 auto;
    width: 100%;
    max-height: 30vh;
    border-right: none;
    border-bottom: 1px solid var(--cr-border);
  }
}
</style>
