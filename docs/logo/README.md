# 品牌标记

手性中心：中间一个原子，四个取代基互不相同——两根实线键、一根实心楔形键（朝向观察者）、一根虚楔形键（背向观察者）。化学里画手性分子的标准画法，也是 chiral 的字面意思：镜像过来对不上。

没有底色，没有渐变。中心原子跟主题文字色走（亮色下是深色、暗色下换成浅色），四个取代基取自 `frontend/src/styles/tokens.css` 的品牌色。

| 文件 | 用途 |
|---|---|
| `logo-mark.svg` | 主标记，透明底，中心原子 `currentColor` |
| `logo-mark-dark.svg` | 暗色底用，中心原子改为 `#e3e9f1` |
| `logo-mark-mono.svg` | 单色，全部 `currentColor` |
| `logo-lockup.svg` / `logo-lockup-dark.svg` | 标记 + 字标，亮 / 暗两版 |
| `logo-preview.png` | 尺寸阶梯与全部形态预览 |

配色：蓝 `#2f6bff`、紫 `#6d3fe0`、青 `#47bfff`、琥珀 `#f59e0b`。

`frontend/public/favicon.svg` 与 Dashboard 顶栏用的是同一套路径，没有第二份。
