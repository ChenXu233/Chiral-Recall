#!/bin/sh
# 根据 dist/ 里实际产出的文件生成发行说明。
# 矩阵加减目标不用改这里——表是扫出来的。
#
# 环境变量：
#   TAG    发行版本号（tag 名），必填
#   DIST   产物目录，默认 dist
#   OUT    输出文件，默认 RELEASE_NOTES.md
#   IMAGE  Docker 镜像名，可选，给了才写 pull 命令
set -eu

TAG=${TAG:?缺少 TAG}
DIST=${DIST:-dist}
OUT=${OUT:-RELEASE_NOTES.md}
IMAGE=${IMAGE:-}

{
	echo "## Chiral-Recall ${TAG}"
	echo
	echo "- 提交：${CNB_COMMIT:-unknown}"
	if [ -n "${CNB_EVENT_URL:-}" ]; then
		echo "- 流水线：[${CNB_BUILD_ID:-build}](${CNB_EVENT_URL})"
	fi
	if [ -n "$IMAGE" ]; then
		echo "- 镜像：\`docker pull ${IMAGE}:${TAG}\`"
	fi
	echo
	echo "### 安装包"
	echo
	echo "| 平台 | 架构 | 文件 |"
	echo "|------|------|------|"

	for f in "$DIST"/*.tar.gz "$DIST"/*.zip; do
		[ -e "$f" ] || continue
		base=$(basename "$f")
		stem=${base#chiral-recall-}
		stem=${stem%.tar.gz}
		stem=${stem%.zip}
		os=${stem%-*}
		arch=${stem##*-}
		case $os in
		linux) os=Linux ;;
		darwin) os=macOS ;;
		windows) os=Windows ;;
		esac
		printf '| %s | %s | `%s` |\n' "$os" "$arch" "$base"
	done

	echo
	if [ -e "$DIST/checksums.txt" ]; then
		echo "校验和见 \`checksums.txt\`（\`sha256sum -c checksums.txt\`）。"
		echo
	fi
	echo '```bash'
	echo 'tar xzf chiral-recall-linux-amd64.tar.gz   # Windows 解压 .zip'
	echo 'UPSTREAM_URL=https://api.deepseek.com ./chiral-recall-linux-amd64/chiral-recall'
	echo '```'
} >"$OUT"

cat "$OUT"
