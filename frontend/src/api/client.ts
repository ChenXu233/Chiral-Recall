import type { Session, SessionDetail, DiffResult } from '../types';

const API_BASE = '';

export async function fetchSessions(): Promise<Session[]> {
  const resp = await fetch(`${API_BASE}/api/sessions`);
  if (!resp.ok) throw new Error(`Failed to fetch sessions: ${resp.status}`);
  const data = await resp.json();
  return data.sessions || [];
}

export async function fetchSessionDetail(id: string): Promise<SessionDetail> {
  const resp = await fetch(`${API_BASE}/api/sessions/${id}`);
  if (!resp.ok) throw new Error(`Failed to fetch session ${id}: ${resp.status}`);
  return resp.json();
}

export async function fetchTurnDiff(sessionId: string, turnNumber: number): Promise<DiffResult> {
  const resp = await fetch(`${API_BASE}/api/turns/${sessionId}_${turnNumber}/diff`);
  if (!resp.ok) throw new Error(`Failed to fetch diff: ${resp.status}`);
  return resp.json();
}
