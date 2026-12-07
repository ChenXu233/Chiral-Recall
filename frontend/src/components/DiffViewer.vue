<script setup lang="ts">
import { computed } from 'vue';
import type { DiffResult } from '../types';

const props = defineProps<{
  diff: DiffResult | null;
  loading: boolean;
  emptyHint?: string;
}>();

const lines = computed(() => (props.diff?.raw ?? '').split('\n'));

function kindOf(line: string): string {
  // 只认 unified diff 的行首标记，别把代码里的加号当成新增。
  if (line.startsWith('+++') || line.startsWith('---')) return '';
  if (line.startsWith('+')) return 'cr-diff-line--add';
  if (line.startsWith('-')) return 'cr-diff-line--del';
  if (line.startsWith('@@')) return 'cr-diff-line--hunk';
  return '';
}
</script>

<template>
  <div class="diff">
    <div v-if="loading" class="cr-placeholder">正在比对字节…</div>

    <template v-else-if="diff">
      <div class="diff__head">
        <span class="cr-chip cr-chip--accent cr-chip--mono">{{ diff.diff_type }}</span>
        <span
          v-if="diff.optimizable === true"
          class="cr-chip cr-chip--ok"
          title="这类未命中可以由优化器修复"
        >可优化</span>
        <span
          v-else-if="diff.optimizable === false"
          class="cr-chip"
          title="这类未命中无法自动优化"
        >不可优化</span>
        <span v-if="diff.diff_type === 'unknown'" class="cr-chip cr-chip--warn">未分类</span>

        <span v-if="diff.stats" class="diff__stats cr-num">
          <span class="is-add">+{{ diff.stats.insertions }}</span>
          <span class="is-del">-{{ diff.stats.deletions }}</span>
          <span class="is-muted">{{ diff.stats.lines }} 行</span>
        </span>
      </div>

      <pre class="cr-code diff__body"><code
        v-for="(line, i) in lines"
        :key="i"
        class="cr-diff-line"
        :class="kindOf(line)"
      >{{ line }}</code></pre>
    </template>

    <div v-else class="cr-placeholder">
      {{ emptyHint ?? '选一轮看它的字节 diff。' }}
    </div>
  </div>
</template>

<style scoped>
.diff {
  display: flex;
  flex-direction: column;
  min-height: 0;
  height: 100%;
}

.diff__head {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  padding: 8px 12px;
  background: var(--cr-bg-raised);
  border-bottom: 1px solid var(--cr-border);
}

.diff__stats {
  display: flex;
  gap: var(--cr-space-3);
  margin-left: auto;
  font-size: var(--cr-text-xs);
}

.is-add {
  color: var(--cr-ok);
}

.is-del {
  color: var(--cr-danger);
}

.is-muted {
  color: var(--cr-text-faint);
}

.diff__body {
  flex: 1;
  min-height: 0;
  font-size: var(--cr-text-sm);
}
</style>
