<script setup lang="ts">
import { ref, watch } from 'vue';
import type { OptimizerPreviewResult } from '../types';
import { fetchOptimizerPreview } from '../api/client';
import DiffViewer from './DiffViewer.vue';

const props = defineProps<{
  sessionId: string;
  turnNumber: number;
}>();

const result = ref<OptimizerPreviewResult | null>(null);
const loading = ref(false);
const error = ref('');

watch(
  () => [props.sessionId, props.turnNumber],
  () => {
    result.value = null;
    error.value = '';
  },
);

async function preview(mode: 's1' | 's2') {
  loading.value = true;
  error.value = '';
  try {
    const response = await fetchOptimizerPreview(props.sessionId, props.turnNumber, mode);
    if (!response) {
      error.value = 'Preview request failed';
      result.value = null;
    } else {
      result.value = response;
    }
  } catch (err) {
    error.value = err instanceof Error ? err.message : 'Preview request failed';
  } finally {
    loading.value = false;
  }
}
</script>

<template>
  <div class="optimizer-preview">
    <div class="controls">
      <span class="caption">Preview without sending upstream:</span>
      <button class="preview-btn" :disabled="loading" @click="preview('s1')">S1 · reorder tools</button>
      <button class="preview-btn primary" :disabled="loading" @click="preview('s2')">S2 · keep baseline prefix</button>
    </div>

    <div v-if="loading" class="placeholder">Computing preview…</div>
    <div v-else-if="error" class="placeholder error">{{ error }}</div>

    <template v-else-if="result">
      <div class="verdict">
        <span class="verdict-badge" :class="result.preview.applied ? 'applied' : 'skipped'">
          {{ result.preview.applied ? 'WOULD APPLY' : 'SKIPPED' }}
        </span>
        <span class="mode">mode {{ result.mode }}</span>
        <span v-if="result.baseline_turn" class="meta">
          baseline turn #{{ result.baseline_turn }}
          <template v-if="result.baseline_age_seconds !== undefined">
            ({{ result.baseline_age_seconds }}s old)
          </template>
        </span>
        <span v-if="result.baseline_skip" class="meta warn">{{ result.baseline_skip }}</span>
      </div>

      <p v-if="result.preview.reason" class="reason">{{ result.preview.reason }}</p>
      <p v-if="result.preview.risk" class="risk">{{ result.preview.risk }}</p>

      <div v-if="result.preview.applied" class="applied-details">
        <span v-if="result.preview.reordered_tools">
          tools reordered: {{ result.preview.reordered_tools }}
        </span>
        <span v-if="result.preview.appended_messages">
          messages appended: {{ result.preview.appended_messages }}
        </span>
        <span v-if="result.prompt_diff">
          prompt diff after rewrite: {{ result.prompt_diff.kind }}
          <template v-if="result.prompt_diff.first_divergence?.path">
            at {{ result.prompt_diff.first_divergence.path }}
          </template>
        </span>
      </div>

      <p v-if="result.preview.applied" class="warning">
        S2 changes what the model sees: the baseline prefix is kept and the changed tail is
        appended. Only enable it explicitly, and review the body diff below.
      </p>

      <DiffViewer
        v-if="result.byte_diff"
        :diff="result.byte_diff"
        :loading="false"
      />
    </template>

    <div v-else class="placeholder">
      Choose S1 or S2 to see what the optimizer would change for this turn.
    </div>
  </div>
</template>

<style scoped>
.optimizer-preview {
  padding: 14px 16px;
  border-top: 1px solid #21262d;
}

.controls {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.caption {
  font-size: 12px;
  color: #8b949e;
}

.preview-btn {
  font-size: 11px;
  font-weight: 600;
  padding: 5px 10px;
  border-radius: 4px;
  border: 1px solid #30363d;
  background: #161b22;
  color: #c9d1d9;
  cursor: pointer;
}

.preview-btn:hover:not(:disabled) {
  border-color: #58a6ff;
}

.preview-btn.primary {
  border-color: #1f6feb;
  color: #58a6ff;
}

.preview-btn:disabled {
  opacity: 0.5;
  cursor: default;
}

.verdict {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  margin: 14px 0 8px;
  font-size: 12px;
}

.verdict-badge {
  font-size: 10px;
  font-weight: 700;
  letter-spacing: 0.5px;
  padding: 2px 6px;
  border-radius: 3px;
}

.verdict-badge.applied {
  background: #23863633;
  color: #3fb950;
}

.verdict-badge.skipped {
  background: #30363d55;
  color: #8b949e;
}

.mode,
.meta {
  font-family: monospace;
  font-size: 11px;
  color: #8b949e;
}

.meta.warn {
  color: #d29922;
}

.reason {
  margin: 4px 0;
  font-size: 12px;
  color: #c9d1d9;
}

.risk {
  margin: 4px 0;
  font-size: 12px;
  color: #d29922;
}

.applied-details {
  display: flex;
  gap: 14px;
  flex-wrap: wrap;
  margin: 8px 0;
  font-size: 12px;
  color: #c9d1d9;
  font-family: monospace;
}

.warning {
  margin: 8px 0 12px;
  font-size: 12px;
  color: #f85149;
  line-height: 1.5;
}

.placeholder {
  padding: 18px 0;
  color: #8b949e;
  font-size: 13px;
}

.placeholder.error {
  color: #f85149;
}
</style>
