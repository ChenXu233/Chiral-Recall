<script setup lang="ts">
import type { PromptDiffResult } from '../types';
import { promptKindTerm } from '../lib/labels';

defineProps<{
  diff: PromptDiffResult | null;
  loading: boolean;
}>();
</script>

<template>
  <div class="prompt-diff">
    <div v-if="loading" class="cr-placeholder">比对中…</div>

    <template v-else-if="diff">
      <div class="prompt-diff__body cr-scroll">
        <div class="head">
          <span class="cr-chip cr-chip--mono cr-chip--accent">{{ diff.kind }}</span>
          <span class="head__label">{{ promptKindTerm(diff.kind).short }}</span>
          <span class="cr-chip" :class="diff.prompt_equal ? 'cr-chip--ok' : 'cr-chip--warn'">
            {{ diff.prompt_equal ? 'prompt 相同' : 'prompt 有变' }}
          </span>
          <span class="cr-chip" :class="diff.raw_equal ? '' : 'cr-chip--warn'">
            {{ diff.raw_equal ? '字节相同' : '字节不同' }}
          </span>
        </div>

        <div v-if="diff.first_divergence" class="divergence">
          <div class="divergence__bar">
            <span class="divergence__label">最早分歧</span>
            <code class="divergence__path">{{ diff.first_divergence.path }}</code>
            <span class="cr-num cr-muted">字符 {{ diff.first_divergence.char_offset }}</span>
          </div>
          <div v-if="diff.first_divergence.old || diff.first_divergence.new" class="compare">
            <div class="compare__col">
              <div class="compare__title">上一轮</div>
              <pre class="compare__code compare__code--old">{{ diff.first_divergence.old || '—' }}</pre>
            </div>
            <div class="compare__col">
              <div class="compare__title">这一轮</div>
              <pre class="compare__code compare__code--new">{{ diff.first_divergence.new || '—' }}</pre>
            </div>
          </div>
        </div>

        <div v-if="diff.changes?.length" class="changes">
          <span class="changes__label">变化项</span>
          <span v-for="change in diff.changes" :key="change" class="cr-chip cr-chip--mono">
            {{ change }}
          </span>
        </div>
      </div>
    </template>

    <div v-else class="cr-placeholder">本轮无 prompt 对比。</div>
  </div>
</template>

<style scoped>
.prompt-diff {
  display: flex;
  flex-direction: column;
  min-height: 0;
  height: 100%;
}

.prompt-diff__body {
  display: flex;
  flex-direction: column;
  gap: var(--cr-space-3);
  padding: var(--cr-space-4);
}

.head {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.head__label {
  font-size: var(--cr-text-md);
  font-weight: 600;
}

.divergence {
  overflow: hidden;
  border: 1px solid var(--cr-border);
  border-radius: var(--cr-radius-sm);
}

.divergence__bar {
  display: flex;
  align-items: baseline;
  gap: var(--cr-space-2);
  flex-wrap: wrap;
  padding: 7px 10px;
  background: var(--cr-bg-sunken);
  border-bottom: 1px solid var(--cr-border);
}

.divergence__label {
  font-size: var(--cr-text-2xs);
  font-weight: 700;
  letter-spacing: 0.06em;
  text-transform: uppercase;
  color: var(--cr-text-faint);
}

.divergence__path {
  font-size: var(--cr-text-sm);
}

.compare {
  display: grid;
  grid-template-columns: 1fr 1fr;
}

.compare__col {
  min-width: 0;
  border-right: 1px solid var(--cr-border);
}

.compare__col:last-child {
  border-right: none;
}

.compare__title {
  padding: 4px 10px;
  font-size: var(--cr-text-2xs);
  letter-spacing: 0.06em;
  text-transform: uppercase;
  color: var(--cr-text-faint);
}

.compare__code {
  margin: 0;
  padding: 8px 10px;
  font-size: var(--cr-text-sm);
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-word;
}

.compare__code--old {
  background: var(--cr-diff-del-bg);
  color: var(--cr-diff-del-text);
}

.compare__code--new {
  background: var(--cr-diff-add-bg);
  color: var(--cr-diff-add-text);
}

.changes {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.changes__label {
  font-size: var(--cr-text-2xs);
  font-weight: 700;
  letter-spacing: 0.06em;
  text-transform: uppercase;
  color: var(--cr-text-faint);
}
</style>
