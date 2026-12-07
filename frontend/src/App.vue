<script setup lang="ts">
import Dashboard from './views/Dashboard.vue'
</script>

<template>
  <Dashboard />
</template>

<style>
:root {
  --bg: #0b0f14;
  --bg-panel: #10151c;
  --bg-elevated: #151b24;
  --bg-hover: #1a2230;
  --border: #232b36;
  --border-strong: #2f3947;
  --text: #d7dee8;
  --text-dim: #8b98a8;
  --text-faint: #5d6a7a;
  --accent: #4d9fff;
  --accent-soft: rgba(77, 159, 255, 0.14);
  --green: #3fb950;
  --green-soft: rgba(63, 185, 80, 0.14);
  --red: #f85149;
  --red-soft: rgba(248, 81, 73, 0.14);
  --amber: #d29922;
  --amber-soft: rgba(210, 153, 34, 0.14);
  --purple: #bc8cff;
  --purple-soft: rgba(188, 140, 255, 0.14);
  --mono: ui-monospace, SFMono-Regular, "SF Mono", Menlo, Consolas, monospace;
  --sans: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Helvetica Neue",
    Arial, "Noto Sans SC", sans-serif;
  --radius: 10px;
}

* {
  box-sizing: border-box;
}

html,
body,
#app {
  height: 100%;
}

body {
  margin: 0;
  background: var(--bg);
  color: var(--text);
  font-family: var(--sans);
  font-size: 14px;
  -webkit-font-smoothing: antialiased;
}

button {
  font-family: inherit;
}

::-webkit-scrollbar {
  width: 10px;
  height: 10px;
}

::-webkit-scrollbar-track {
  background: transparent;
}

::-webkit-scrollbar-thumb {
  background: #2a3442;
  border-radius: 6px;
  border: 2px solid var(--bg);
}

::-webkit-scrollbar-thumb:hover {
  background: #3a4657;
}
</style>
