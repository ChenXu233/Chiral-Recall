<script setup lang="ts">
import type { DiffResult } from '../types';

defineProps<{
  diff: DiffResult | null;
  loading: boolean;
}>();
</script>

<template>
  <div class="diff-viewer">
    <div v-if="loading" class="loading">
      Loading diff...
    </div>

    <div v-else-if="diff" class="diff-content">
      <div class="diff-header">
        <span class="diff-type-badge">{{ diff.diff_type }}</span>
        <span class="diff-stats">
          <span class="stat insertion">+{{ diff.stats.insertions }}</span>
          <span class="stat deletion">-{{ diff.stats.deletions }}</span>
          <span class="stat total">{{ diff.stats.lines }} lines</span>
        </span>
      </div>
      <pre class="diff-body"><code
        v-for="(line, i) in diff.raw.split('\n')"
        :key="i"
        class="diff-line"
        :class="{
          'line-add': line.startsWith('+'),
          'line-del': line.startsWith('-'),
          'line-hunk': line.startsWith('@@'),
        }"
      >{{ line }}</code></pre>
    </div>

    <div v-else class="empty">
      Select a turn to view diff
    </div>
  </div>
</template>

<style scoped>
.diff-viewer {
  height: 100%;
  display: flex;
  flex-direction: column;
}

.loading {
  color: #8b949e;
  text-align: center;
  padding: 48px 24px;
  font-size: 14px;
}

.empty {
  color: #8b949e;
  text-align: center;
  padding: 48px 24px;
  font-size: 14px;
}

.diff-content {
  display: flex;
  flex-direction: column;
  height: 100%;
}

.diff-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 8px 12px;
  background: #161b22;
  border-bottom: 1px solid #30363d;
}

.diff-type-badge {
  font-size: 12px;
  font-weight: 600;
  padding: 3px 8px;
  border-radius: 4px;
  background: #1f6feb33;
  color: #58a6ff;
  font-family: monospace;
}

.diff-stats {
  display: flex;
  gap: 12px;
  font-size: 12px;
  font-family: monospace;
}

.stat.insertion {
  color: #3fb950;
}

.stat.deletion {
  color: #f85149;
}

.stat.total {
  color: #8b949e;
}

.diff-body {
  flex: 1;
  margin: 0;
  padding: 12px;
  overflow: auto;
  background: #0d1117;
  font-family: monospace;
  font-size: 12px;
  line-height: 1.5;
  white-space: pre;
}

.diff-line {
  display: block;
  color: #c9d1d9;
}

.diff-line.line-add {
  background: #0d3a1e;
  color: #c9d1d9;
}

.diff-line.line-del {
  background: #3a0d0d;
  color: #c9d1d9;
}

.diff-line.line-hunk {
  color: #58a6ff;
}
</style>
