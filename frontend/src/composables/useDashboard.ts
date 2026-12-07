import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import type {
  CacheRuleResponse,
  Calibration,
  CauseSummary,
  CostResponse,
  DiffResult,
  PromptDiffResult,
  RepairPlanResponse,
  Session,
  SessionDetail,
} from '../types';
import {
  client,
  fetchCalibration,
  fetchCacheRule,
  fetchCauses,
  fetchCost,
  fetchOptimizedDiff,
  fetchPromptDiff,
  fetchRepairPlan,
  fetchSessions,
} from '../api/client';

export type TabId =
  | 'overview'
  | 'prompt'
  | 'raw'
  | 'optimizer'
  | 'repair'
  | 'causes'
  | 'calibration'
  | 'rule'
  | 'cost';

const PAGE_SIZE = 50;
/** SSE 断开时的兜底轮询间隔：够快能看见新轮次，又不至于把代理刷爆。 */
const FALLBACK_POLL_MS = 15_000;

/**
 * Dashboard 的全部状态与取数逻辑。
 *
 * 视图只负责画，这里负责「选谁、取什么、什么时候取」。原来的实现把这两件事
 * 搅在一个 1000 行的 SFC 里，改一个 tab 要读完整个文件才敢动。
 */
export function useDashboard() {
  const sessions = ref<Session[]>([]);
  const sessionsTotal = ref(0);
  const sessionsError = ref('');
  const loadingSessions = ref(false);
  const loadingMore = ref(false);

  const selectedSessionId = ref('');
  const sessionDetail = ref<SessionDetail | null>(null);
  const sessionError = ref('');
  const loadingSession = ref(false);

  const selectedTurnNumber = ref(0);
  const diff = ref<DiffResult | null>(null);
  const optimizedDiff = ref<DiffResult | null>(null);
  const promptDiff = ref<PromptDiffResult | null>(null);
  const repairPlan = ref<RepairPlanResponse | null>(null);
  const loadingTurn = ref(false);
  const turnError = ref('');

  const calibration = ref<Calibration | null>(null);
  const causeSummary = ref<CauseSummary | null>(null);
  const cost = ref<CostResponse | null>(null);
  const cacheRule = ref<CacheRuleResponse | null>(null);

  const activeTab = ref<TabId>('overview');
  const live = ref(false);

  /** 递增令牌，用来丢弃过期的异步响应（快速点会话时必然发生）。 */
  let sessionToken = 0;
  let turnToken = 0;

  const session = computed(() => sessionDetail.value?.session ?? null);
  const turns = computed(() => sessionDetail.value?.turns ?? []);
  const selectedTurn = computed(
    () => turns.value.find((item) => item.turn_number === selectedTurnNumber.value) ?? null,
  );
  const hasMore = computed(() => sessions.value.length < sessionsTotal.value);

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

  // ---------------------------------------------------------------- sessions

  function mergeUnique(existing: Session[], incoming: Session[]): Session[] {
    const seen = new Set(existing.map((item) => item.id));
    return [...existing, ...incoming.filter((item) => !seen.has(item.id))];
  }

  async function loadSessions(): Promise<void> {
    loadingSessions.value = true;
    try {
      const data = await fetchSessions(PAGE_SIZE, 0);
      sessions.value = data.sessions;
      sessionsTotal.value = data.total;
      sessionsError.value = '';
    } catch {
      sessionsError.value = '取不到会话列表：代理没起来，或者 /api 被挡了。';
      sessions.value = [];
      sessionsTotal.value = 0;
    } finally {
      loadingSessions.value = false;
    }
  }

  async function loadMoreSessions(): Promise<void> {
    if (loadingMore.value || !hasMore.value) return;
    loadingMore.value = true;
    try {
      const data = await fetchSessions(PAGE_SIZE, sessions.value.length);
      sessions.value = mergeUnique(sessions.value, data.sessions);
      sessionsTotal.value = data.total;
    } catch {
      sessionsError.value = '加载更多会话失败。';
    } finally {
      loadingMore.value = false;
    }
  }

  async function refreshSessions(): Promise<void> {
    try {
      const data = await fetchSessions(Math.min(200, Math.max(PAGE_SIZE, sessions.value.length)), 0);
      sessions.value = data.sessions;
      sessionsTotal.value = data.total;
      sessionsError.value = '';
    } catch {
      // 瞬时失败不动现有列表：刷新失败不该把界面清空。
    }
  }

  // ---------------------------------------------------------------- session

  function resetTurnViews(): void {
    diff.value = null;
    optimizedDiff.value = null;
    promptDiff.value = null;
    repairPlan.value = null;
    turnError.value = '';
  }

  async function selectSession(id: string): Promise<void> {
    if (!id) return;
    const token = ++sessionToken;
    turnToken++;
    selectedSessionId.value = id;
    selectedTurnNumber.value = 0;
    activeTab.value = 'overview';
    resetTurnViews();
    calibration.value = null;
    cacheRule.value = null;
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
        sessionError.value = '这个会话打不开：可能已被清理，或者 id 不属于本机。';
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
    } catch (err) {
      if (token !== sessionToken) return;
      sessionDetail.value = null;
      sessionError.value = err instanceof Error ? err.message : '这个会话打不开。';
    } finally {
      if (token === sessionToken) loadingSession.value = false;
    }
  }

  async function refreshSelectedSession(): Promise<void> {
    const id = selectedSessionId.value;
    if (!id) return;
    const token = ++sessionToken;
    try {
      const { data, error } = await client.GET('/api/sessions/{id}', {
        params: { path: { id } },
      });
      if (token !== sessionToken || error) return;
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
      if (
        selectedTurnNumber.value > 0 &&
        !turns.value.some((turn) => turn.turn_number === selectedTurnNumber.value)
      ) {
        selectedTurnNumber.value = 0;
      }
    } catch {
      // 保持现状；SSE 会重连，下一轮事件再重试。
    }
  }

  // ---------------------------------------------------------------- turn

  async function selectTurn(turnNumber: number): Promise<void> {
    const sessionId = selectedSessionId.value;
    if (!sessionId) return;
    const token = ++turnToken;
    selectedTurnNumber.value = turnNumber;
    resetTurnViews();
    loadingTurn.value = true;
    const turnId = `${sessionId}_${turnNumber}`;
    try {
      const [rawResponse, prompt, optimized, repair] = await Promise.all([
        client.GET('/api/turns/{id}/diff', { params: { path: { id: turnId } } }),
        fetchPromptDiff(sessionId, turnNumber),
        fetchOptimizedDiff(sessionId, turnNumber),
        fetchRepairPlan(sessionId, turnNumber),
      ]);
      if (token !== turnToken) return;
      diff.value = (rawResponse.data as DiffResult | undefined) ?? null;
      promptDiff.value = prompt;
      optimizedDiff.value = optimized;
      repairPlan.value = repair;
    } catch {
      if (token !== turnToken) return;
      turnError.value = '这一轮的证据没取全，部分视图会是空的。';
    } finally {
      if (token === turnToken) loadingTurn.value = false;
    }
  }

  /** 顶部「上一轮 / 下一轮」导航用。turns 可能乱序，先排序再找位置。 */
  function stepTurn(direction: 1 | -1): void {
    const ordered = [...turns.value].sort((a, b) => a.turn_number - b.turn_number);
    if (ordered.length === 0) return;
    if (selectedTurnNumber.value === 0) {
      void selectTurn(ordered[ordered.length - 1]!.turn_number);
      return;
    }
    const index = ordered.findIndex((turn) => turn.turn_number === selectedTurnNumber.value);
    const next = ordered[index + direction];
    if (next) void selectTurn(next.turn_number);
  }

  // ---------------------------------------------------------------- live

  let eventSource: EventSource | undefined;
  let fallbackTimer: ReturnType<typeof setInterval> | undefined;
  let listRefreshTimer: ReturnType<typeof setTimeout> | undefined;

  function startFallbackPolling(): void {
    if (fallbackTimer) return;
    fallbackTimer = setInterval(() => void refreshSessions(), FALLBACK_POLL_MS);
  }

  function stopFallbackPolling(): void {
    if (!fallbackTimer) return;
    clearInterval(fallbackTimer);
    fallbackTimer = undefined;
  }

  function scheduleTurnRefresh(sessionID: string): void {
    if (sessionID && sessionID === selectedSessionId.value) {
      void refreshSelectedSession();
    }
    if (listRefreshTimer) clearTimeout(listRefreshTimer);
    listRefreshTimer = setTimeout(() => void refreshSessions(), 500);
  }

  function disconnectEvents(): void {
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

  function connectEvents(): void {
    disconnectEvents();
    eventSource = new EventSource('/api/events');
    eventSource.addEventListener('turn', (message) => {
      try {
        const payload = JSON.parse((message as MessageEvent).data) as { session_id?: string };
        scheduleTurnRefresh(payload.session_id ?? '');
      } catch {
        // 事件格式不对就忽略，下一条会自然对齐。
      }
    });
    eventSource.onopen = () => stopFallbackPolling();
    eventSource.onerror = () => startFallbackPolling();
    startFallbackPolling();
  }

  watch(live, (enabled) => (enabled ? connectEvents() : disconnectEvents()));

  // ---------------------------------------------------------------- hash 同步

  /** 把「看到哪」写进 URL，刷新/分享都能回到同一屏。 */
  function readHash(): { session?: string; turn?: number; tab?: string } {
    if (typeof location === 'undefined') return {};
    const raw = location.hash.replace(/^#/, '');
    if (!raw) return {};
    const params = new URLSearchParams(raw);
    const turn = Number(params.get('turn') ?? '');
    return {
      session: params.get('session') ?? undefined,
      turn: Number.isFinite(turn) && turn > 0 ? turn : undefined,
      tab: params.get('tab') ?? undefined,
    };
  }

  function writeHash(): void {
    if (typeof history === 'undefined') return;
    const params = new URLSearchParams();
    if (selectedSessionId.value) params.set('session', selectedSessionId.value);
    if (selectedTurnNumber.value > 0) params.set('turn', String(selectedTurnNumber.value));
    if (activeTab.value !== 'overview') params.set('tab', activeTab.value);
    const next = params.toString();
    const url = `${location.pathname}${location.search}${next ? `#${next}` : ''}`;
    history.replaceState(null, '', url);
  }

  watch([selectedSessionId, selectedTurnNumber, activeTab], writeHash);

  onMounted(async () => {
    await loadSessions();
    const initial = readHash();
    if (initial.session) {
      await selectSession(initial.session);
      if (initial.turn) await selectTurn(initial.turn);
      if (initial.tab) activeTab.value = initial.tab as TabId;
    }
  });

  onUnmounted(disconnectEvents);

  return {
    // sessions
    sessions,
    sessionsTotal,
    sessionsError,
    loadingSessions,
    loadingMore,
    hasMore,
    loadSessions,
    loadMoreSessions,
    // session
    selectedSessionId,
    sessionDetail,
    sessionError,
    loadingSession,
    session,
    turns,
    selectSession,
    // turns
    selectedTurnNumber,
    selectedTurn,
    selectTurn,
    stepTurn,
    diff,
    optimizedDiff,
    promptDiff,
    repairPlan,
    loadingTurn,
    turnError,
    // 会话级面板
    calibration,
    causeSummary,
    cost,
    cacheRule,
    // ui
    activeTab,
    live,
    hitRate,
    cachedRatio,
    wastedTokens,
  };
}
