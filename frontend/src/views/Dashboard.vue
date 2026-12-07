<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import type {
  Session,
  SessionDetail,
  DiffResult,
  PromptDiffResult,
  Calibration,
  CauseSummary,
  CostResponse,
  CacheRuleResponse,
  RepairPlanResponse,
} from '../types';
import {
  client,
  fetchCalibration,
  fetchCauses,
  fetchCost,
  fetchOptimizedDiff,
  fetchPromptDiff,
  fetchSessions,
  fetchCacheRule,
  fetchRepairPlan,
} from '../api/client';
import SessionList from '../components/SessionList.vue';
import TurnTimeline from '../components/TurnTimeline.vue';
import DiffViewer from '../components/DiffViewer.vue';
import PromptDiffViewer from '../components/PromptDiffViewer.vue';
import CauseRanking from '../components/CauseRanking.vue';
import OptimizerPreview from '../components/OptimizerPreview.vue';
import CalibrationPanel from '../components/CalibrationPanel.vue';
import CostPanel from '../components/CostPanel.vue';
import CacheRulePanel from '../components/CacheRulePanel.vue';
import RepairPlanPanel from '../components/RepairPlanPanel.vue';

type TabId = 'raw' | 'prompt' | 'optimizer' | 'causes' | 'calibration' | 'cost' | 'rule' | 'repair';

const sessions = ref<Session[]>([]);
const sessionsTotal = ref(0);
const sessionsError = ref('');
const loadingSessions = ref(false);
const live = ref(false);
const selectedSessionId = ref('');
const sessionDetail = ref<SessionDetail | null>(null);
const sessionError = ref('');
const loadingSession = ref(false);
const selectedTurnNumber = ref(0);
const diff = ref<DiffResult | null>(null);
const optimizedDiff = ref<DiffResult | null>(null);
const promptDiff = ref<PromptDiffResult | null>(null);
const calibration = ref<Calibration | null>(null);
const causeSummary = ref<CauseSummary | null>(null);
const cost = ref<CostResponse | null>(null);
const cacheRule = ref<CacheRuleResponse | null>(null);
const repairPlan = ref<RepairPlanResponse | null>(null);
const loadingDiff = ref(false);
const activeTab = ref<TabId>('calibration');

let sessionToken = 0;
let turnToken = 0;

const session = computed(() => sessionDetail.value?.session ?? null);
const turns = computed(() => sessionDetail.value?.turns ?? []);
const selectedTurn = computed(
  () => turns.value.find((turn) => turn.turn_number === selectedTurnNumber.value) ?? null,
);

const hitRate = computed(() => {
  const value = session.value;
  if (!value) return null;
  const total = value.cache_hits + value.cache_misses;
  return total > 0 ? value.cache_hits / total : null;
});

const cachedRatio = computed(() => {
  const value = session.value;
  if (!value || value.input_tokens <= 0) return null;
  return value.cached_input_tokens / value.input_tokens;
});

const wastedTokens = computed(() => {
  const value = session.value;
  if (!value) return 0;
  return Math.max(value.input_tokens - value.cached_input_tokens, 0);
});

const hasMore = computed(() => sessions.value.length < sessionsTotal.value);

let eventSource: EventSource | undefined;
let fallbackTimer: ReturnType<typeof setInterval> | undefined;
let listRefreshTimer: ReturnType<typeof setTimeout> | undefined;

watch(live, (enabled) => {
  if (enabled) {
    connectEvents();
  } else {
    disconnectEvents();
  }
});
onUnmounted(disconnectEvents);

function connectEvents() {
  disconnectEvents();
  eventSource = new EventSource('/api/events');
  eventSource.addEventListener('turn', (message) => {
    try {
      const payload = JSON.parse((message as MessageEvent).data) as { session_id?: string };
      scheduleTurnRefresh(payload.session_id ?? '');
    } catch {
      // Ignore malformed events; the next one will resync.
    }
  });
  eventSource.onopen = () => stopFallbackPolling();
  eventSource.onerror = () => startFallbackPolling();
  startFallbackPolling();
}

function disconnectEvents() {
  if (eventSource) {
    eventSource.close();
    eventSource = undefined;
  }
  stopFallbackPolling();
  if (listRefreshTimer) {
    clearTimeout(listRefreshTimer);
    listRefreshTimer = undefined;
  }
}

function startFallbackPolling() {
  if (fallbackTimer) return;
  fallbackTimer = setInterval(() => {
    void refreshSessions();
  }, 15000);
}

function stopFallbackPolling() {
  if (fallbackTimer) {
    clearInterval(fallbackTimer);
    fallbackTimer = undefined;
  }
}

function scheduleTurnRefresh(sessionID: string) {
  if (sessionID && sessionID === selectedSessionId.value) {
    void refreshSelectedSession();
  }
  if (listRefreshTimer) clearTimeout(listRefreshTimer);
  listRefreshTimer = setTimeout(() => {
    void refreshSessions();
  }, 500);
}

async function refreshSelectedSession() {
  const id = selectedSessionId.value;
  if (!id) return;
  const token = ++sessionToken;
  try {
    const { data, error } = await client.GET('/api/sessions/{id}', {
      params: { path: { id } },
    });
    if (token !== sessionToken || error) return;
    sessionDetail.value = data as SessionDetail;
    const [calib, causes, spend] = await Promise.all([
      fetchCalibration(id),
      fetchCauses(id),
      fetchCost(id),
    ]);
    if (token !== sessionToken) return;
    calibration.value = calib;
    causeSummary.value = causes;
    cost.value = spend;
    if (
      selectedTurnNumber.value > 0 &&
      !turns.value.some((turn) => turn.turn_number === selectedTurnNumber.value)
    ) {
      selectedTurnNumber.value = 0;
    }
  } catch {
    // Keep the current view; EventSource will reconnect and the next turn
    // event will retry.
  }
}

onMounted(() => {
  void loadSessions(true);
});

function mergeUnique(existing: Session[], incoming: Session[]): Session[] {
  const seen = new Set(existing.map((item) => item.id));
  return [...existing, ...incoming.filter((item) => !seen.has(item.id))];
}

async function loadSessions(reset = false) {
  if (loadingSessions.value) return;
  loadingSessions.value = true;
  try {
    const offset = reset ? 0 : sessions.value.length;
    const data = await fetchSessions(50, offset);
    sessions.value = reset ? data.sessions : mergeUnique(sessions.value, data.sessions);
    sessionsTotal.value = data.total;
    sessionsError.value = '';
  } catch {
    sessionsError.value = 'Failed to load sessions. Is the proxy running?';
    if (reset) {
      sessions.value = [];
      sessionsTotal.value = 0;
    }
  } finally {
    loadingSessions.value = false;
  }
}

function loadMore() {
  void loadSessions(false);
}

async function refreshSessions() {
  try {
    const data = await fetchSessions(Math.min(200, Math.max(50, sessions.value.length)), 0);
    sessions.value = data.sessions;
    sessionsTotal.value = data.total;
    sessionsError.value = '';
  } catch {
    // Keep the current list on a transient refresh failure.
  }
}

function resetTurnViews() {
  diff.value = null;
  optimizedDiff.value = null;
  promptDiff.value = null;
  repairPlan.value = null;
}

async function onSessionSelect(id: string) {
  const token = ++sessionToken;
  turnToken++;
  selectedSessionId.value = id;
  selectedTurnNumber.value = 0;
  resetTurnViews();
  calibration.value = null;
  cacheRule.value = null;
  repairPlan.value = null;
  causeSummary.value = null;
  cost.value = null;
  sessionError.value = '';
  loadingSession.value = true;
  try {
    const { data, error } = await client.GET('/api/sessions/{id}', {
      params: { path: { id } },
    });
    if (token !== sessionToken) return;
    if (error) {
      sessionDetail.value = null;
      sessionError.value = 'Session could not be loaded.';
      return;
    }
    sessionDetail.value = data as SessionDetail;

    const [calib, causes, spend, rule] = await Promise.all([
      fetchCalibration(id),
      fetchCauses(id),
      fetchCost(id),
      fetchCacheRule(id),
    ]);
    if (token !== sessionToken) return;
    calibration.value = calib;
    causeSummary.value = causes;
    cost.value = spend;
    cacheRule.value = rule;
    activeTab.value =
      causes && causes.wasted_tokens > 0
        ? 'causes'
        : calib && calib.observed_turns > 0
          ? 'calibration'
          : 'causes';
  } catch (err) {
    if (token !== sessionToken) return;
    sessionDetail.value = null;
    sessionError.value = err instanceof Error ? err.message : 'Session could not be loaded.';
  } finally {
    if (token === sessionToken) loadingSession.value = false;
  }
}

async function onTurnSelect(turnNumber: number) {
  const token = ++turnToken;
  selectedTurnNumber.value = turnNumber;
  resetTurnViews();
  loadingDiff.value = true;
  const turnId = `${selectedSessionId.value}_${turnNumber}`;
  try {
    const [rawResponse, prompt, optimized, repair] = await Promise.all([
      client.GET('/api/turns/{id}/diff', { params: { path: { id: turnId } } }),
      fetchPromptDiff(selectedSessionId.value, turnNumber),
      fetchOptimizedDiff(selectedSessionId.value, turnNumber),
      fetchRepairPlan(selectedSessionId.value, turnNumber),
    ]);
    if (token !== turnToken) return;
    diff.value = (rawResponse.data as DiffResult | undefined) ?? null;
    promptDiff.value = prompt;
    optimizedDiff.value = optimized;
    repairPlan.value = repair;
    // A turn with a repairable miss is the most actionable thing on screen, so
    // it wins over the diff views; those stay one click away.
    if (repair && repair.plan.recoverable_tokens > 0) {
      activeTab.value = 'repair';
    } else if (prompt && !prompt.prompt_equal) {
      activeTab.value = 'prompt';
    } else if (optimized) {
      activeTab.value = 'optimizer';
    } else {
      activeTab.value = 'raw';
    }
  } catch {
    if (token === turnToken) {
      diff.value = null;
      promptDiff.value = null;
      optimizedDiff.value = null;
    }
  } finally {
    if (token === turnToken) loadingDiff.value = false;
  }
}

function percent(value: number | null | undefined): string {
  if (value === null || value === undefined) return '—';
  return `${Math.round(value * 100)}%`;
}

function formatTokens(value: number | null | undefined): string {
  const n = value ?? 0;
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}k`;
  return `${Math.round(n)}`;
}

function formatMoney(value: number | undefined): string {
  const currency = cost.value?.pricing.currency || 'USD';
  const n = value ?? 0;
  const digits = n === 0 ? 2 : n < 0.01 ? 6 : 4;
  return new Intl.NumberFormat('en-US', {
    style: 'currency',
    currency,
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
  }).format(n);
}

function timeAgo(value: string): string {
  const then = new Date(value).getTime();
  if (Number.isNaN(then)) return '';
  const seconds = Math.max(0, Math.floor((Date.now() - then) / 1000));
  if (seconds < 60) return `${seconds}s ago`;
  if (seconds < 3600) return `${Math.floor(seconds / 60)}m ago`;
  if (seconds < 86400) return `${Math.floor(seconds / 3600)}h ago`;
  return `${Math.floor(seconds / 86400)}d ago`;
}
</script>

<template>
  <div class="dashboard">
    <aside class="sidebar">
      <div class="brand">
        <span class="logo">CR</span>
        <div>
          <div class="brand-name">Chiral-Recall</div>
          <div class="brand-sub">prefix cache diagnostics</div>
        </div>
      </div>

      <div class="sidebar-label">
        Sessions
        <span class="count">{{ sessions.length }}<template v-if="sessionsTotal > sessions.length"> / {{ sessionsTotal }}</template></span>
        <label class="live" title="Stream new turns over SSE and refresh sessions">
          <input v-model="live" type="checkbox" />
          Live
        </label>
      </div>

      <SessionList
        :sessions="sessions"
        :selected-id="selectedSessionId"
        :has-more="hasMore"
        :loading="loadingSessions"
        @select="onSessionSelect"
        @load-more="loadMore"
      />

      <div class="sidebar-foot">
        <span class="dot"></span>
        Predictions are local; provider usage is the truth.
      </div>
    </aside>

    <main class="main">
      <div v-if="sessionsError" class="banner error">{{ sessionsError }}</div>

      <header v-if="session" class="session-header">
        <div class="session-title">
          <div class="session-id" :title="session.id">{{ session.id }}</div>
          <div class="session-meta">
            <span class="chip provider">{{ session.provider }}</span>
            <span class="chip model">{{ session.model }}</span>
            <span
              v-if="session.client_quality && session.client_quality !== 'absent'"
              class="chip client"
              :class="'client-' + session.client_quality"
              :title="`client aliases: ${session.client_aliases ?? 0}, conflicts: ${session.client_conflicts ?? 0}`"
            >client id {{ session.client_quality }}</span>
            <span class="muted">updated {{ timeAgo(session.updated_at) }}</span>
          </div>
        </div>

        <div class="kpis">
          <div class="kpi">
            <span class="kpi-label">Hit rate</span>
            <span class="kpi-value accent">{{ percent(hitRate) }}</span>
            <span class="kpi-sub">
              {{ session.cache_hits }} hit · {{ session.cache_misses }} miss ·
              {{ session.cache_unknown }} unknown
            </span>
          </div>
          <div class="kpi">
            <span class="kpi-label">Cached tokens</span>
            <span class="kpi-value">{{ formatTokens(session.cached_input_tokens) }}</span>
            <span class="kpi-sub">
              of {{ formatTokens(session.input_tokens) }} prompt
              <template v-if="cachedRatio !== null"> · {{ percent(cachedRatio) }}</template>
            </span>
          </div>
          <div class="kpi">
            <span class="kpi-label">Wasted</span>
            <span class="kpi-value warn">{{ formatTokens(wastedTokens) }}</span>
            <span class="kpi-sub">prompt tokens not served from cache</span>
          </div>
          <div class="kpi">
            <span class="kpi-label">Turns</span>
            <span class="kpi-value">{{ session.turn_count }}</span>
            <span class="kpi-sub">
              {{ selectedTurn ? `viewing #${selectedTurn.turn_number}` : 'select a turn' }}
            </span>
          </div>
          <div v-if="cost?.enabled" class="kpi">
            <span class="kpi-label">Cost saved</span>
            <span class="kpi-value green">{{ formatMoney(cost.session.saved) }}</span>
            <span class="kpi-sub">actual {{ formatMoney(cost.session.actual) }} vs uncached</span>
          </div>
        </div>
      </header>

      <div v-if="sessionError" class="banner error">{{ sessionError }}</div>

      <section v-if="sessionDetail" class="workspace">
        <aside class="turns-column">
          <div class="column-head">
            Turns
            <span class="count">{{ turns.length }}</span>
            <span class="hint">newest first</span>
          </div>
          <TurnTimeline
            :turns="turns"
            :selected-turn="selectedTurnNumber"
            @select="onTurnSelect"
          />
        </aside>

        <section class="detail-column">
          <div class="detail-head">
            <div class="detail-title">
              <template
                v-if="activeTab === 'causes' || activeTab === 'calibration'
                  || activeTab === 'cost' || activeTab === 'rule'"
              >
                <span>Session</span>
                <span class="muted">
                  {{ activeTab === 'causes' ? 'cause ranking'
                    : activeTab === 'cost' ? 'approximate cost'
                    : activeTab === 'rule' ? 'cache rule and inference'
                    : 'prediction calibration' }}
                </span>
              </template>
              <template v-else-if="selectedTurn">
                Turn <span class="mono">#{{ selectedTurn.turn_number }}</span>
                <span class="muted">{{ selectedTurn.diff_type || '—' }}</span>
              </template>
              <template v-else>
                <span class="muted">Select a turn to inspect its prompt</span>
              </template>
            </div>
            <div v-if="calibration && calibration.observed_turns > 0" class="mini">
              predicted {{ percent(calibration.predicted_hit_rate) }} ·
              actual {{ percent(calibration.actual_hit_rate) }} ·
              MAE {{ formatTokens(calibration.mean_abs_error_tokens) }} tok
            </div>
          </div>

          <nav class="tabs">
            <button
              v-if="selectedTurnNumber > 0"
              class="tab"
              :class="{ active: activeTab === 'raw' }"
              @click="activeTab = 'raw'"
            >Raw vs Prev</button>
            <button
              v-if="promptDiff"
              class="tab"
              :class="{ active: activeTab === 'prompt' }"
              @click="activeTab = 'prompt'"
            >Prompt</button>
            <button
              v-if="selectedTurnNumber > 0"
              class="tab"
              :class="{ active: activeTab === 'optimizer' }"
              @click="activeTab = 'optimizer'"
            >Optimizer</button>
            <button
              v-if="causeSummary"
              class="tab"
              :class="{ active: activeTab === 'causes' }"
              @click="activeTab = 'causes'"
            >Causes</button>
            <button
              v-if="calibration"
              class="tab"
              :class="{ active: activeTab === 'calibration' }"
              @click="activeTab = 'calibration'"
            >Calibration</button>
            <button
              v-if="cacheRule"
              class="tab"
              :class="{ active: activeTab === 'rule' }"
              @click="activeTab = 'rule'"
            >Rule</button>
            <button
              v-if="selectedTurnNumber > 0"
              class="tab"
              :class="{ active: activeTab === 'repair' }"
              @click="activeTab = 'repair'"
            >Repair</button>
            <button
              v-if="cost?.enabled"
              class="tab"
              :class="{ active: activeTab === 'cost' }"
              @click="activeTab = 'cost'"
            >Cost</button>
          </nav>

          <div class="tab-body">
            <div v-if="activeTab === 'raw' && selectedTurnNumber > 0" class="panel fill">
              <DiffViewer :diff="diff" :loading="loadingDiff" />
            </div>

            <div v-else-if="activeTab === 'prompt' && promptDiff" class="panel fill">
              <PromptDiffViewer :diff="promptDiff" :loading="loadingDiff" />
            </div>

            <div v-else-if="activeTab === 'optimizer' && selectedTurnNumber > 0" class="panel scroll">
              <div v-if="optimizedDiff" class="applied-note">
                This request was actually optimized. Raw vs optimized body:
              </div>
              <DiffViewer v-if="optimizedDiff" :diff="optimizedDiff" :loading="false" />
              <OptimizerPreview
                :session-id="selectedSessionId"
                :turn-number="selectedTurnNumber"
              />
            </div>

            <div v-else-if="activeTab === 'causes' && causeSummary" class="panel scroll">
              <CauseRanking :summary="causeSummary" />
            </div>

            <div v-else-if="activeTab === 'calibration'" class="panel scroll">
              <CalibrationPanel :calibration="calibration" />
            </div>

            <div v-else-if="activeTab === 'rule'" class="panel scroll">
              <CacheRulePanel :rule="cacheRule" />
            </div>

            <div v-else-if="activeTab === 'repair' && selectedTurnNumber > 0" class="panel scroll">
              <RepairPlanPanel :plan="repairPlan" />
            </div>

            <div v-else-if="activeTab === 'cost' && cost" class="panel scroll">
              <CostPanel :cost="cost" />
            </div>

            <div v-else class="panel empty-state">
              <p>Select a turn to inspect its raw, prompt-visible, or optimizer diff.</p>
            </div>
          </div>
        </section>
      </section>

      <section v-else class="welcome">
        <div class="welcome-card">
          <div class="welcome-kicker">DeepSeek-style prefix caching</div>
          <h1>Know why a cache hit or miss happened.</h1>
          <p>
            Chiral-Recall sits in front of an OpenAI-compatible or Anthropic endpoint and records
            the prompt-visible facts behind every turn.
          </p>
          <ul>
            <li><strong>Hit / miss / unknown</strong> — provider usage, never guessed.</li>
            <li><strong>Why</strong> — earliest prompt divergence, provider-side misses, wasted tokens.</li>
            <li><strong>Prediction calibration</strong> — what the local unit model expected vs what was cached.</li>
            <li><strong>Optimizer preview</strong> — inspect S1/S2 rewrites before enabling them.</li>
          </ul>
          <p class="muted">
            Pick a session on the left. Start by pointing a client at this proxy; diagnostics are
            recorded as turns arrive.
          </p>
        </div>
      </section>
    </main>
  </div>
</template>

<style scoped>
.dashboard {
  display: flex;
  height: 100vh;
  overflow: hidden;
  background: var(--bg);
}

.sidebar {
  width: 300px;
  flex: 0 0 300px;
  display: flex;
  flex-direction: column;
  min-height: 0;
  background: var(--bg-panel);
  border-right: 1px solid var(--border);
}

.brand {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 16px;
  border-bottom: 1px solid var(--border);
}

.logo {
  width: 32px;
  height: 32px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 8px;
  background: linear-gradient(135deg, var(--accent), var(--purple));
  color: #06101c;
  font-family: var(--mono);
  font-size: 12px;
  font-weight: 700;
}

.brand-name {
  font-size: 14px;
  font-weight: 600;
  letter-spacing: 0.2px;
}

.brand-sub {
  font-size: 10px;
  color: var(--text-faint);
  letter-spacing: 0.3px;
}

.sidebar-label {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 14px 16px 4px;
  font-size: 10px;
  font-weight: 700;
  letter-spacing: 0.7px;
  text-transform: uppercase;
  color: var(--text-faint);
}

.live {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: 4px;
  font-size: 10px;
  font-weight: 600;
  letter-spacing: 0.3px;
  text-transform: none;
  color: var(--text-dim);
  cursor: pointer;
}

.live input {
  accent-color: var(--accent);
  margin: 0;
}

.count {
  font-family: var(--mono);
  font-size: 10px;
  padding: 1px 6px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.07);
  color: var(--text-dim);
}

.sidebar-foot {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 12px 16px;
  border-top: 1px solid var(--border);
  font-size: 10px;
  line-height: 1.5;
  color: var(--text-faint);
}

.dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--green);
  flex: 0 0 auto;
}

.main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.banner {
  padding: 10px 18px;
  font-size: 12px;
}

.banner.error {
  background: var(--red-soft);
  color: var(--red);
  border-bottom: 1px solid var(--border);
}

.session-header {
  padding: 16px 20px 14px;
  border-bottom: 1px solid var(--border);
  background: var(--bg-panel);
}

.session-title {
  display: flex;
  align-items: baseline;
  gap: 14px;
  flex-wrap: wrap;
  margin-bottom: 14px;
}

.session-id {
  font-family: var(--mono);
  font-size: 14px;
  font-weight: 600;
  word-break: break-all;
}

.session-meta {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.chip {
  font-size: 10px;
  font-weight: 700;
  letter-spacing: 0.3px;
  text-transform: uppercase;
  padding: 2px 7px;
  border-radius: 999px;
}

.chip.provider {
  background: var(--accent-soft);
  color: var(--accent);
}

.chip.model {
  background: var(--green-soft);
  color: var(--green);
  text-transform: none;
}

.chip.client {
  background: rgba(255, 255, 255, 0.06);
  color: var(--text-dim);
  text-transform: none;
}

.chip.client-valid {
  background: var(--green-soft);
  color: var(--green);
}

.chip.client-unstable {
  background: var(--amber-soft);
  color: var(--amber);
}

.chip.client-conflict,
.chip.client-fake {
  background: var(--red-soft);
  color: var(--red);
}

.muted {
  color: var(--text-dim);
  font-size: 11px;
}

.kpis {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(160px, 1fr));
  gap: 10px;
}

.kpi {
  padding: 10px 12px;
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background: var(--bg-elevated);
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.kpi-label {
  font-size: 10px;
  text-transform: uppercase;
  letter-spacing: 0.6px;
  color: var(--text-faint);
}

.kpi-value {
  font-family: var(--mono);
  font-size: 20px;
  font-weight: 600;
}

.kpi-value.accent {
  color: var(--accent);
}

.kpi-value.warn {
  color: var(--amber);
}

.kpi-value.green {
  color: var(--green);
}

.kpi-sub {
  font-size: 10px;
  color: var(--text-dim);
}

.workspace {
  flex: 1;
  display: flex;
  min-height: 0;
}

.turns-column {
  width: 300px;
  flex: 0 0 300px;
  display: flex;
  flex-direction: column;
  min-height: 0;
  border-right: 1px solid var(--border);
  background: var(--bg-panel);
}

.column-head {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 14px;
  font-size: 11px;
  font-weight: 600;
  letter-spacing: 0.3px;
  border-bottom: 1px solid var(--border);
  color: var(--text-dim);
}

.column-head .hint {
  margin-left: auto;
  font-size: 10px;
  font-weight: 400;
  color: var(--text-faint);
}

.detail-column {
  flex: 1;
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
}

.detail-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 18px;
  border-bottom: 1px solid var(--border);
  min-height: 44px;
}

.detail-title {
  font-size: 13px;
  display: flex;
  align-items: baseline;
  gap: 8px;
  flex-wrap: wrap;
}

.mono {
  font-family: var(--mono);
}

.mini {
  font-family: var(--mono);
  font-size: 10px;
  color: var(--text-dim);
  white-space: nowrap;
}

.tabs {
  display: flex;
  gap: 2px;
  padding: 6px 12px 0;
  border-bottom: 1px solid var(--border);
  background: var(--bg-panel);
  overflow-x: auto;
}

.tab {
  padding: 8px 10px;
  font-size: 11px;
  font-weight: 600;
  letter-spacing: 0.2px;
  color: var(--text-dim);
  background: none;
  border: none;
  border-bottom: 2px solid transparent;
  cursor: pointer;
  white-space: nowrap;
}

.tab:hover {
  color: var(--text);
}

.tab.active {
  color: var(--accent);
  border-bottom-color: var(--accent);
}

.tab-body {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}

.panel {
  flex: 1;
  min-height: 0;
}

.panel.fill {
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.panel.scroll {
  overflow: auto;
}

.applied-note {
  padding: 10px 16px;
  font-size: 11px;
  color: var(--text-dim);
  border-bottom: 1px solid var(--border);
}

.empty-state {
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--text-dim);
  font-size: 13px;
}

.welcome {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 32px;
}

.welcome-card {
  max-width: 620px;
  padding: 30px 32px;
  border: 1px solid var(--border);
  border-radius: 14px;
  background: var(--bg-panel);
}

.welcome-kicker {
  font-size: 10px;
  font-weight: 700;
  letter-spacing: 1px;
  text-transform: uppercase;
  color: var(--accent);
  margin-bottom: 10px;
}

.welcome-card h1 {
  margin: 0 0 12px;
  font-size: 24px;
  font-weight: 650;
  letter-spacing: -0.2px;
  line-height: 1.3;
}

.welcome-card p {
  margin: 0 0 14px;
  font-size: 13px;
  line-height: 1.7;
  color: var(--text-dim);
}

.welcome-card ul {
  margin: 0 0 16px;
  padding-left: 18px;
  font-size: 13px;
  line-height: 1.9;
  color: var(--text-dim);
}

.welcome-card strong {
  color: var(--text);
  font-weight: 600;
}
</style>
