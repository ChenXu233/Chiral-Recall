<script setup lang="ts">
import { ref, onMounted } from 'vue';
import type { Session, SessionDetail, DiffResult } from '../types';
import SessionList from '../components/SessionList.vue';
import TurnTimeline from '../components/TurnTimeline.vue';
import DiffViewer from '../components/DiffViewer.vue';

const API_BASE = '';

const sessions = ref<Session[]>([]);
const selectedSessionId = ref('');
const sessionDetail = ref<SessionDetail | null>(null);
const selectedTurnNumber = ref(0);
const diff = ref<DiffResult | null>(null);
const loadingDiff = ref(false);

async function fetchSessions(): Promise<Session[]> {
  const resp = await fetch(`${API_BASE}/api/sessions`);
  const data = await resp.json();
  return data.sessions || [];
}

async function fetchSessionDetail(id: string): Promise<SessionDetail> {
  const resp = await fetch(`${API_BASE}/api/sessions/${id}`);
  return resp.json();
}

async function fetchTurnDiff(sessionId: string, turnNumber: number): Promise<DiffResult> {
  const resp = await fetch(`${API_BASE}/api/turns/${sessionId}_${turnNumber}/diff`);
  return resp.json();
}

async function onSessionSelect(id: string) {
  selectedSessionId.value = id;
  selectedTurnNumber.value = 0;
  diff.value = null;
  try {
    sessionDetail.value = await fetchSessionDetail(id);
  } catch {
    sessionDetail.value = null;
  }
}

async function onTurnSelect(turnNumber: number) {
  selectedTurnNumber.value = turnNumber;
  diff.value = null;
  loadingDiff.value = true;
  try {
    diff.value = await fetchTurnDiff(selectedSessionId.value, turnNumber);
  } catch {
    diff.value = null;
  } finally {
    loadingDiff.value = false;
  }
}

onMounted(async () => {
  try {
    sessions.value = await fetchSessions();
  } catch {
    sessions.value = [];
  }
});
</script>

<template>
  <div class="dashboard">
    <div class="left-panel">
      <div class="panel-header">Sessions</div>
      <SessionList
        :sessions="sessions"
        :selected-id="selectedSessionId"
        @select="onSessionSelect"
      />
    </div>
    <div class="right-panel">
      <template v-if="sessionDetail">
        <div class="panel-header">
          {{ sessionDetail.session.id }}
        </div>
        <div class="right-content">
          <div class="turns-panel">
            <div class="sub-header">Turns</div>
            <TurnTimeline
              :turns="sessionDetail.turns"
              :selected-turn="selectedTurnNumber"
              @select="onTurnSelect"
            />
          </div>
          <div class="diff-panel">
            <div class="sub-header">Diff</div>
            <DiffViewer
              :diff="diff"
              :loading="loadingDiff"
            />
          </div>
        </div>
      </template>
      <div v-else class="no-session">
        Select a session to view details
      </div>
    </div>
  </div>
</template>

<style scoped>
.dashboard {
  display: flex;
  height: 100vh;
  background: #0d1117;
  color: #c9d1d9;
  overflow: hidden;
}

.left-panel {
  width: 320px;
  min-width: 320px;
  border-right: 1px solid #30363d;
  display: flex;
  flex-direction: column;
  overflow-y: auto;
}

.panel-header {
  font-size: 14px;
  font-weight: 600;
  padding: 12px 16px;
  border-bottom: 1px solid #30363d;
  background: #161b22;
  color: #c9d1d9;
}

.right-panel {
  flex: 1;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.right-content {
  flex: 1;
  display: flex;
  overflow: hidden;
}

.turns-panel {
  width: 280px;
  min-width: 280px;
  border-right: 1px solid #30363d;
  display: flex;
  flex-direction: column;
  overflow-y: auto;
}

.sub-header {
  font-size: 12px;
  font-weight: 600;
  text-transform: uppercase;
  letter-spacing: 0.8px;
  padding: 8px 12px;
  color: #8b949e;
  border-bottom: 1px solid #30363d;
}

.diff-panel {
  flex: 1;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.diff-panel .sub-header {
  border-bottom: 1px solid #30363d;
}

.no-session {
  color: #8b949e;
  text-align: center;
  padding: 48px 24px;
  font-size: 14px;
}
</style>
