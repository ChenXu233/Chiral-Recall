<script setup lang="ts">
import { ref, onMounted } from 'vue';
import type { Session, SessionDetail, DiffResult, PromptDiffResult } from '../types';
import { client, fetchOptimizedDiff, fetchPromptDiff } from '../api/client';
import SessionList from '../components/SessionList.vue';
import TurnTimeline from '../components/TurnTimeline.vue';
import DiffViewer from '../components/DiffViewer.vue';
import PromptDiffViewer from '../components/PromptDiffViewer.vue';

const sessions = ref<Session[]>([]);
const selectedSessionId = ref('');
const sessionDetail = ref<SessionDetail | null>(null);
const selectedTurnNumber = ref(0);
const diff = ref<DiffResult | null>(null);
const optimizedDiff = ref<DiffResult | null>(null);
const promptDiff = ref<PromptDiffResult | null>(null);
const loadingDiff = ref(false);
const activeTab = ref<'raw' | 'optimized' | 'prompt'>('raw');

async function onSessionSelect(id: string) {
  selectedSessionId.value = id;
  selectedTurnNumber.value = 0;
  diff.value = null;
  optimizedDiff.value = null;
  promptDiff.value = null;
  const { data, error } = await client.GET('/api/sessions/{id}', {
    params: { path: { id } },
  });
  if (error) {
    sessionDetail.value = null;
  } else {
    sessionDetail.value = data as SessionDetail;
  }
}

async function onTurnSelect(turnNumber: number) {
  selectedTurnNumber.value = turnNumber;
  diff.value = null;
  optimizedDiff.value = null;
  promptDiff.value = null;
  loadingDiff.value = true;
  const turnId = `${selectedSessionId.value}_${turnNumber}`;
  const { data, error } = await client.GET('/api/turns/{id}/diff', {
    params: { path: { id: turnId } },
  });
  if (error) {
    diff.value = null;
  } else {
    diff.value = (data as DiffResult | undefined) ?? null;
  }
  // Fetch prompt-visible and optimized diffs in parallel.
  const [prompt, optimized] = await Promise.all([
    fetchPromptDiff(selectedSessionId.value, turnNumber),
    fetchOptimizedDiff(selectedSessionId.value, turnNumber),
  ]);
  promptDiff.value = prompt;
  optimizedDiff.value = optimized;
  if (promptDiff.value && !promptDiff.value.prompt_equal) {
    activeTab.value = 'prompt';
  } else if (optimizedDiff.value) {
    activeTab.value = 'optimized';
  } else {
    activeTab.value = 'raw';
  }
  loadingDiff.value = false;
}

onMounted(async () => {
  const { data, error } = await client.GET('/api/sessions');
  if (error) {
    sessions.value = [];
  } else {
    const sessionsMap = data as Record<string, Session[]> | undefined;
    sessions.value = sessionsMap?.sessions || [];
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
            <div class="diff-tabs">
              <button
                class="tab-btn"
                :class="{ active: activeTab === 'raw' }"
                @click="activeTab = 'raw'"
              >Raw vs Prev</button>
              <button
                v-if="promptDiff"
                class="tab-btn"
                :class="{ active: activeTab === 'prompt' }"
                @click="activeTab = 'prompt'"
              >Prompt</button>
              <button
                v-if="optimizedDiff"
                class="tab-btn"
                :class="{ active: activeTab === 'optimized' }"
                @click="activeTab = 'optimized'"
              >Optimized</button>
            </div>
            <DiffViewer
              v-if="activeTab === 'raw'"
              :diff="diff"
              :loading="loadingDiff"
            />
            <PromptDiffViewer
              v-else-if="activeTab === 'prompt'"
              :diff="promptDiff"
              :loading="loadingDiff"
            />
            <DiffViewer
              v-else
              :diff="optimizedDiff"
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
}

.left-panel {
  width: 280px;
  border-right: 1px solid #30363d;
  display: flex;
  flex-direction: column;
}

.right-panel {
  flex: 1;
  display: flex;
  flex-direction: column;
}

.panel-header {
  padding: 12px 16px;
  font-size: 14px;
  font-weight: 600;
  color: #c9d1d9;
  border-bottom: 1px solid #30363d;
  background: #161b22;
}

.right-content {
  flex: 1;
  display: flex;
  overflow: hidden;
}

.turns-panel {
  width: 300px;
  border-right: 1px solid #30363d;
  display: flex;
  flex-direction: column;
}

.sub-header {
  padding: 8px 12px;
  font-size: 12px;
  font-weight: 600;
  color: #8b949e;
  text-transform: uppercase;
  letter-spacing: 0.5px;
  border-bottom: 1px solid #21262d;
}

.diff-panel {
  flex: 1;
  display: flex;
  flex-direction: column;
}

.diff-tabs {
  display: flex;
  border-bottom: 1px solid #30363d;
  background: #161b22;
}

.tab-btn {
  padding: 8px 16px;
  font-size: 12px;
  font-weight: 600;
  color: #8b949e;
  background: none;
  border: none;
  border-bottom: 2px solid transparent;
  cursor: pointer;
  transition: color 0.15s, border-color 0.15s;
}

.tab-btn:hover {
  color: #c9d1d9;
}

.tab-btn.active {
  color: #58a6ff;
  border-bottom-color: #58a6ff;
}

.no-session {
  display: flex;
  align-items: center;
  justify-content: center;
  flex: 1;
  color: #8b949e;
  font-size: 14px;
}
</style>
