<script setup lang="ts">
defineProps<{
  step?: string;
  title: string;
}>();
</script>

<template>
  <div class="welcome">
    <div class="welcome__card">
      <span v-if="step" class="welcome__step">{{ step }}</span>
      <h1 class="welcome__title">{{ title }}</h1>
      <slot />
    </div>
  </div>
</template>

<style scoped>
.welcome {
  display: flex;
  align-items: center;
  justify-content: center;
  flex: 1;
  min-height: 0;
  padding: var(--cr-space-7);
  overflow: auto;
}

.welcome__card {
  width: min(720px, 100%);
  padding: var(--cr-space-7);
  background: var(--cr-bg-panel);
  border: 1px solid var(--cr-border);
  border-radius: var(--cr-radius-lg);
  box-shadow: var(--cr-shadow-sm);
}

.welcome__step {
  display: inline-block;
  margin-bottom: var(--cr-space-3);
  font-size: var(--cr-text-2xs);
  font-weight: 700;
  letter-spacing: 0.1em;
  text-transform: uppercase;
  color: var(--cr-accent);
}

.welcome__title {
  margin-bottom: var(--cr-space-3);
  font-size: var(--cr-text-2xl);
  font-weight: 650;
  line-height: 1.3;
  letter-spacing: -0.01em;
}
</style>
