import { computed, ref } from 'vue';

export type ThemeChoice = 'system' | 'light' | 'dark';

const STORAGE_KEY = 'cr-theme';

/**
 * 主题是全局单例：多个组件（顶栏按钮、帮助面板）读的是同一份状态，
 * 所以状态放在模块作用域，而不是每次调用 useTheme() 都新建一个 ref。
 */
const choice = ref<ThemeChoice>(readStored());
const systemDark = ref(prefersDark());

/** 只在浏览器里跑；SSR / 构建期拿到的是默认值。 */
function readStored(): ThemeChoice {
  if (typeof localStorage === 'undefined') return 'system';
  const raw = localStorage.getItem(STORAGE_KEY);
  return raw === 'light' || raw === 'dark' || raw === 'system' ? raw : 'system';
}

function prefersDark(): boolean {
  if (typeof window === 'undefined' || !window.matchMedia) return true;
  return window.matchMedia('(prefers-color-scheme: dark)').matches;
}

let mediaBound = false;

/** 让 <html> 与系统偏好保持同步；system 模式下系统切主题要立刻反映出来。 */
function applyTheme(): void {
  if (typeof document === 'undefined') return;
  const root = document.documentElement;
  if (choice.value === 'system') {
    root.removeAttribute('data-theme');
  } else {
    root.setAttribute('data-theme', choice.value);
  }
  root.style.colorScheme = resolvedDark.value ? 'dark' : 'light';
}

const resolvedDark = computed(() =>
  choice.value === 'system' ? systemDark.value : choice.value === 'dark',
);

export function useTheme() {
  if (!mediaBound && typeof window !== 'undefined' && window.matchMedia) {
    mediaBound = true;
    const media = window.matchMedia('(prefers-color-scheme: dark)');
    systemDark.value = media.matches;
    media.addEventListener('change', (event) => {
      systemDark.value = event.matches;
      if (choice.value === 'system') applyTheme();
    });
    applyTheme();
  }

  function setTheme(next: ThemeChoice): void {
    choice.value = next;
    if (typeof localStorage !== 'undefined') localStorage.setItem(STORAGE_KEY, next);
    applyTheme();
  }

  /** 顶栏按钮：亮 → 暗 → 跟随系统 三态循环，一个按钮说清三种状态。 */
  function cycleTheme(): void {
    const order: ThemeChoice[] = ['system', 'light', 'dark'];
    const index = order.indexOf(choice.value);
    setTheme(order[(index + 1) % order.length]!);
  }

  return {
    choice,
    resolvedDark,
    setTheme,
    cycleTheme,
  };
}
