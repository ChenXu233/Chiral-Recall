<script setup lang="ts">
import { ref, watch } from 'vue';
import type { OptimizerPreviewResult } from '../types';
import { fetchOptimizerPreview } from '../api/client';
import DiffViewer from './DiffViewer.vue';

const props = defineProps<{
  sessionId: string;
  turnNumber: number;
  appliedDiff: import('../types').DiffResult | null;
}>();

const result = ref<OptimizerPreviewResult | null>(null);
const loading = ref(false);
const error = ref('');
const mode = ref<'s1' | 's2' | null>(null);

watch(
  () => [props.sessionId, props.turnNumber],
  () => {
    result.value = null;
    error.value = '';
    mode.value = null;
  },
);

async function preview(next: 's1' | 's2'): Promise<void> {
  loading.value = true;
  error.value = '';
  mode.value = next;
  try {
    const response = await fetchOptimizerPreview(props.sessionId, props.turnNumber, next);
    if (!response) {
      error.value = '预览请求失败：这一轮可能没有存下请求体。';
      result.value = null;
    } else {
      result.value = response;
    }
  } catch (err) {
    error.value = err instanceof Error ? err.message : '预览请求失败。';
  } finally {
    loading.value = false;
  }
}
</script>

<template>
  <div class="optimizer">
    <section class="intro">
      <h3 class="intro__title">优化器预览</h3>
      <p class="intro__body">
        下面两个按钮只是<strong>算一遍</strong>，不会向上游发送任何请求。S1 只重排工具顺序；
        S2 会保留 baseline 前缀并追加变化的尾部，<strong>会改变模型读到的内容</strong>，
        自己确认过再开。
      </p>
    </section>

    <div class="controls">
      <button class="cr-btn" :disabled="loading" @click="preview('s1')">
        S1 · 重排工具
      </button>
      <button class="cr-btn" :disabled="loading" @click="preview('s2')">
        S2 · 保留 baseline 前缀
      </button>
      <span v-if="loading" class="controls__state">计算中…</span>
    </div>

    <div v-if="error" class="cr-placeholder cr-placeholder--error">{{ error }}</div>

    <template v-else-if="result">
      <div class="verdict">
        <span
          class="cr-chip"
          :class="result.preview.applied ? 'cr-chip--ok' : 'cr-chip--warn'"
        >{{ result.preview.applied ? '会生效' : '会跳过' }}</span>
        <span class="cr-chip cr-chip--mono">mode {{ result.mode }}</span>
        <span v-if="result.baseline_turn" class="verdict__meta">
          baseline 第 {{ result.baseline_turn }} 轮
          <template v-if="result.baseline_age_seconds !== undefined">
            （{{ result.baseline_age_seconds }} 秒前）
          </template>
        </span>
        <span v-if="result.baseline_skip" class="verdict__meta is-warn">{{ result.baseline_skip }}</span>
      </div>

      <p v-if="result.preview.reason" class="line">{{ result.preview.reason }}</p>
      <p v-if="result.preview.risk" class="line is-warn">{{ result.preview.risk }}</p>

      <div v-if="result.preview.applied" class="facts">
        <span v-if="result.preview.reordered_tools" class="cr-chip">
          重排工具 {{ result.preview.reordered_tools }}
        </span>
        <span v-if="result.preview.appended_messages" class="cr-chip">
          追加消息 {{ result.preview.appended_messages }}
        </span>
        <span v-if="result.prompt_diff" class="cr-chip cr-chip--mono">
          改写后 prompt：{{ result.prompt_diff.kind }}
        </span>
      </div>

      <p v-if="result.preview.applied && mode === 's2'" class="line is-danger">
        这一档会改变模型的输入。确认下面的字节 diff 之后，再决定要不要真的打开。
      </p>

      <div v-if="result.byte_diff" class="diff-wrap">
        <DiffViewer :diff="result.byte_diff" :loading="false" />
      </div>
    </template>

    <div v-else-if="appliedDiff" class="applied">
      <div class="applied__head">
        <span class="cr-chip cr-chip--violet">这一轮实际被优化过</span>
        <span class="cr-muted">模型发的 body 与优化前的 body 对比：</span>
      </div>
      <div class="diff-wrap">
        <DiffViewer :diff="appliedDiff" :loading="false" />
      </div>
    </div>

    <div v-else class="cr-placeholder">
      选 S1 或 S2 看优化器会把这一轮改成什么样。
    </div>
  </div>
</template>

<style scoped>
.optimizer {
  display: flex;
  flex-direction: column;
  gap: var(--cr-space-3);
  padding: var(--cr-space-4);
  height: 100%;
  overflow: auto;
}

.intro__title {
  margin-bottom: 6px;
  font-size: var(--cr-text-md);
  font-weight: 650;
}

.intro__body {
  max-width: 76ch;
  font-size: var(--cr-text-sm);
  line-height: 1.75;
  color: var(--cr-text-dim);
}

.intro__body strong {
  color: var(--cr-text);
}

.controls {
  display: flex;
  align-items: center;
  gap: var(--cr-space-2);
  flex-wrap: wrap;
}

.controls__state {
  font-size: var(--cr-text-xs);
  color: var(--cr-text-dim);
}

.verdict {
  display: flex;
  align-items: center;
  gap: var(--cr-space-2);
  flex-wrap: wrap;
}

.verdict__meta {
  font-size: var(--cr-text-xs);
  color: var(--cr-text-dim);
}

.line {
  font-size: var(--cr-text-sm);
  line-height: 1.7;
  color: var(--cr-text-dim);
}

.facts {
  display: flex;
  gap: var(--cr-space-1);
  flex-wrap: wrap;
}

.is-warn {
  color: var(--cr-warn);
}

.is-danger {
  color: var(--cr-danger);
  font-weight: 600;
}

.applied {
  display: flex;
  flex-direction: column;
  gap: var(--cr-space-2);
}

.applied__head {
  display: flex;
  align-items: center;
  gap: var(--cr-space-2);
  flex-wrap: wrap;
  font-size: var(--cr-text-xs);
}

.diff-wrap {
  min-height: 260px;
  overflow: hidden;
  border: 1px solid var(--cr-border);
  border-radius: var(--cr-radius-sm);
}
</style>
