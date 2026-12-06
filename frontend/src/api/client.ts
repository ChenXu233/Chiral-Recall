import createClient from 'openapi-fetch';
import type { paths } from './schema';
import type { Session, SessionDetail, DiffResult, PromptDiffResult } from '../types';

export const client = createClient<paths>({
  baseUrl: '',
});

export async function fetchSessions(): Promise<Session[]> {
  const { data, error } = await client.GET('/api/sessions');
  if (error) throw new Error(`Failed to fetch sessions`);
  const sessionsMap = data as Record<string, Session[]> | undefined;
  return sessionsMap?.sessions || [];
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

export async function fetchPromptDiff(sessionId: string, turnNumber: number): Promise<PromptDiffResult | null> {
  const turnId = `${sessionId}_${turnNumber}`;
  const resp = await fetch(`/api/turns/${encodeURIComponent(turnId)}/prompt-diff`);
  if (!resp.ok) return null;
  return (await resp.json()) as PromptDiffResult | null;
}
