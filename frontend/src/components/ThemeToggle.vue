<script setup lang="ts">
import { useTheme, type ThemeChoice } from '../composables/useTheme';

const { choice, setTheme } = useTheme();

const options: { value: ThemeChoice; label: string; title: string }[] = [
  { value: 'system', label: '跟随系统', title: '跟随系统外观设置' },
  { value: 'light', label: '亮色', title: '始终使用亮色' },
  { value: 'dark', label: '暗色', title: '始终使用暗色' },
];
</script>

<template>
  <div class="theme-toggle" role="group" aria-label="外观">
    <button
      v-for="option in options"
      :key="option.value"
      class="theme-option"
      :class="{ 'is-active': choice === option.value }"
      :title="option.title"
      :aria-pressed="choice === option.value"
      @click="setTheme(option.value)"
    >
      <svg v-if="option.value === 'light'" viewBox="0 0 16 16" aria-hidden="true">
        <circle cx="8" cy="8" r="3.2" fill="currentColor" />
        <g stroke="currentColor" stroke-width="1.4" stroke-linecap="round">
          <path d="M8 1.4v1.8M8 12.8v1.8M1.4 8h1.8M12.8 8h1.8M3.3 3.3l1.3 1.3M11.4 11.4l1.3 1.3M12.7 3.3l-1.3 1.3M4.6 11.4l-1.3 1.3" />
        </g>
      </svg>
      <svg v-else-if="option.value === 'dark'" viewBox="0 0 16 16" aria-hidden="true">
        <path
          d="M13 9.9A5.6 5.6 0 0 1 6.1 3a5.7 5.7 0 1 0 6.9 6.9Z"
          fill="currentColor"
        />
      </svg>
      <svg v-else viewBox="0 0 16 16" aria-hidden="true">
        <rect x="1.6" y="2.6" width="12.8" height="8.6" rx="1.4" fill="none" stroke="currentColor" stroke-width="1.3" />
        <path d="M5.4 13.6h5.2" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" />
        <path d="M8 2.8v8.2" stroke="currentColor" stroke-width="1.1" opacity="0.45" />
      </svg>
      <span class="cr-sr-only">{{ option.label }}</span>
    </button>
  </div>
</template>

<style scoped>
.theme-toggle {
  display: inline-flex;
  gap: 2px;
  padding: 2px;
  background: var(--cr-bg-sunken);
  border: 1px solid var(--cr-border);
  border-radius: var(--cr-radius-pill);
}

.theme-option {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 22px;
  padding: 0;
  color: var(--cr-text-faint);
  background: transparent;
  border: none;
  border-radius: var(--cr-radius-pill);
  cursor: pointer;
  transition: color var(--cr-dur-fast), background var(--cr-dur-fast);
}

.theme-option:hover {
  color: var(--cr-text);
}

.theme-option.is-active {
  color: var(--cr-accent);
  background: var(--cr-bg-panel);
  box-shadow: var(--cr-shadow-sm);
}

.theme-option svg {
  width: 13px;
  height: 13px;
}
</style>
