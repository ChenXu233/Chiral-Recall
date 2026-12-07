<script setup lang="ts">
import type { PromptDiffResult } from '../types';

defineProps<{
  diff: PromptDiffResult | null;
  loading: boolean;
}>();
</script>

<template>
  <div class="prompt-diff">
    <div v-if="loading" class="loading">Loading prompt diff...</div>

    <div v-else-if="diff" class="content">
      <div class="header">
        <span class="kind">{{ diff.kind }}</span>
        <span class="badge" :class="diff.prompt_equal ? 'equal' : 'changed'">
          {{ diff.prompt_equal ? 'prompt equal' : 'prompt changed' }}
        </span>
        <span class="badge" :class="diff.raw_equal ? 'equal' : 'changed'">
          {{ diff.raw_equal ? 'raw equal' : 'raw differs' }}
        </span>
      </div>

      <div v-if="diff.first_divergence" class="divergence">
        <div class="path">
          <span class="label">first divergence</span>
          <code>{{ diff.first_divergence.path }}</code>
          <span class="offset">@ char {{ diff.first_divergence.char_offset }}</span>
        </div>
        <div
          v-if="diff.first_divergence.old || diff.first_divergence.new"
          class="compare"
        >
          <div class="column">
            <div class="column-title">previous</div>
            <pre class="old">{{ diff.first_divergence.old || '—' }}</pre>
          </div>
          <div class="column">
            <div class="column-title">current</div>
            <pre class="new">{{ diff.first_divergence.new || '—' }}</pre>
          </div>
        </div>
      </div>

      <div v-if="!diff.first_divergence" class="explain">
        <template v-if="diff.kind === 'append_only'">
          Only appended messages. The previous prompt is a byte prefix of this one, so the
          provider should serve the previous request's cached unit (see Causes for the actual
          outcome).
        </template>
        <template v-else-if="diff.kind === 'identical'">
          The prompt is byte-identical to the previous request in this branch. A miss here is
          provider-side (TTL, persistence, or routing).
        </template>
        <template v-else-if="diff.kind === 'http_only'">
          The prompt-visible content is equal; only top-level JSON bytes differ. This is not a
          cache-miss cause.
        </template>
        <template v-else>
          No prompt-visible divergence was found for this comparison.
        </template>
      </div>

      <div v-if="diff.changes && diff.changes.length" class="changes">
        <span class="label">changes</span>
        <span v-for="change in diff.changes" :key="change" class="change">{{ change }}</span>
      </div>
    </div>

    <div v-else class="empty">
      No prompt diff for this turn
    </div>
  </div>
</template>

<style scoped>
.prompt-diff {
  height: 100%;
  display: flex;
  flex-direction: column;
}

.loading,
.empty {
  color: #8b949e;
  text-align: center;
  padding: 48px 24px;
  font-size: 14px;
}

.content {
  padding: 12px;
  overflow: auto;
}

.header {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 14px;
}

.kind {
  font-family: monospace;
  font-size: 12px;
  font-weight: 600;
  padding: 3px 8px;
  border-radius: 4px;
  background: #1f6feb33;
  color: #58a6ff;
}

.badge {
  font-size: 11px;
  padding: 2px 6px;
  border-radius: 3px;
}

.badge.equal {
  background: #23863633;
  color: #3fb950;
}

.badge.changed {
  background: #d2992233;
  color: #d29922;
}

.explain {
  margin-bottom: 14px;
  padding: 10px 12px;
  font-size: 12px;
  line-height: 1.6;
  color: var(--text-dim);
  background: var(--bg-elevated);
  border: 1px solid var(--border);
  border-radius: 8px;
}

.divergence {
  border: 1px solid #30363d;
  border-radius: 6px;
  overflow: hidden;
  margin-bottom: 14px;
}

.path {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 10px;
  background: #161b22;
  border-bottom: 1px solid #30363d;
  font-size: 12px;
}

.label {
  color: #8b949e;
  text-transform: uppercase;
  letter-spacing: 0.5px;
  font-size: 10px;
}

.offset {
  color: #8b949e;
}

.compare {
  display: grid;
  grid-template-columns: 1fr 1fr;
}

.column {
  min-width: 0;
  border-right: 1px solid #30363d;
}

.column:last-child {
  border-right: none;
}

.column-title {
  padding: 4px 10px;
  font-size: 10px;
  color: #8b949e;
  text-transform: uppercase;
}

pre {
  margin: 0;
  padding: 8px 10px;
  white-space: pre-wrap;
  word-break: break-word;
  font-size: 12px;
  line-height: 1.5;
}

pre.old {
  background: #3a0d0d33;
  color: #f0b6b3;
}

pre.new {
  background: #0d3a1e33;
  color: #b6e2c2;
}

.changes {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  font-size: 12px;
}

.change {
  font-family: monospace;
  padding: 2px 6px;
  border-radius: 3px;
  background: #21262d;
  color: #c9d1d9;
}
</style>
