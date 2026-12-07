import createClient from 'openapi-fetch';
import type { paths } from './schema';
import type {
  Session,
  SessionDetail,
  DiffResult,
  PromptDiffResult,
  Calibration,
  CauseSummary,
  OptimizerPreviewResult,
  CostResponse,
  CacheRuleResponse,
  RepairPlanResponse,
} from '../types';

export const client = createClient<paths>({
  baseUrl: '',
});

export async function fetchSessions(
  limit = 50,
  offset = 0,
): Promise<{ sessions: Session[]; total: number }> {
  const resp = await fetch(`/api/sessions?limit=${limit}&offset=${offset}`);
  if (!resp.ok) throw new Error('Failed to fetch sessions');
  const payload = (await resp.json()) as { sessions?: Session[]; total?: number } | null;
  return { sessions: payload?.sessions ?? [], total: payload?.total ?? 0 };
}

export async function fetchSessionDetail(id: string): Promise<SessionDetail> {
  const { data, error } = await client.GET('/api/sessions/{id}', {
    params: { path: { id } },
  });
  if (error) throw new Error(`Failed to fetch session ${id}`);
  return data as SessionDetail;
}

export async function fetchTurnDiff(sessionId: string, turnNumber: number): Promise<DiffResult | null> {
  const turnId = `${sessionId}_${turnNumber}`;
  const { data, error } = await client.GET('/api/turns/{id}/diff', {
    params: { path: { id: turnId } },
  });
  if (error) throw new Error(`Failed to fetch diff`);
  return (data as DiffResult | undefined) ?? null;
}

export async function fetchOptimizedDiff(sessionId: string, turnNumber: number): Promise<DiffResult | null> {
  const turnId = `${sessionId}_${turnNumber}`;
  const { data, error } = await client.GET('/api/turns/{id}/optimized-diff', {
    params: { path: { id: turnId } },
  });
  if (error) return null;
  return (data as DiffResult | undefined) ?? null;
}

export async function fetchCost(sessionId: string): Promise<CostResponse | null> {
  const resp = await fetch(`/api/sessions/${encodeURIComponent(sessionId)}/cost`);
  if (!resp.ok) return null;
  return (await resp.json()) as CostResponse;
}

export async function fetchOptimizerPreview(
  sessionId: string,
  turnNumber: number,
  mode: 's1' | 's2',
): Promise<OptimizerPreviewResult | null> {
  const turnId = `${sessionId}_${turnNumber}`;
  const resp = await fetch(
    `/api/turns/${encodeURIComponent(turnId)}/optimizer-preview?mode=${mode}`,
  );
  if (!resp.ok) return null;
  return (await resp.json()) as OptimizerPreviewResult;
}

export async function fetchCauses(sessionId: string): Promise<CauseSummary | null> {
  const resp = await fetch(`/api/sessions/${encodeURIComponent(sessionId)}/causes`);
  if (!resp.ok) return null;
  const payload = (await resp.json()) as { causes?: CauseSummary } | null;
  return payload?.causes ?? null;
}

export async function fetchCalibration(sessionId: string): Promise<Calibration | null> {
  const resp = await fetch(`/api/sessions/${encodeURIComponent(sessionId)}/calibration`);
  if (!resp.ok) return null;
  const payload = (await resp.json()) as { calibration?: Calibration } | null;
  return payload?.calibration ?? null;
}

export async function fetchPromptDiff(sessionId: string, turnNumber: number): Promise<PromptDiffResult | null> {
  const turnId = `${sessionId}_${turnNumber}`;
  const resp = await fetch(`/api/turns/${encodeURIComponent(turnId)}/prompt-diff`);
  if (!resp.ok) return null;
  return (await resp.json()) as PromptDiffResult | null;
}

export async function fetchCacheRule(sessionId: string): Promise<CacheRuleResponse | null> {
  const resp = await fetch(`/api/sessions/${encodeURIComponent(sessionId)}/cache-rule`);
  if (!resp.ok) return null;
  return (await resp.json()) as CacheRuleResponse;
}

export async function fetchRepairPlan(
  sessionId: string,
  turnNumber: number,
): Promise<RepairPlanResponse | null> {
  const turnId = `${sessionId}_${turnNumber}`;
  const resp = await fetch(`/api/turns/${encodeURIComponent(turnId)}/repair-plan`);
  if (!resp.ok) return null;
  return (await resp.json()) as RepairPlanResponse;
}
