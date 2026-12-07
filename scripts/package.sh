#!/bin/sh
# 编译并打包单个平台的发行包，供 .cnb.yml 的矩阵 job 调用。
# 也可以在本地跑：GOOS=linux GOARCH=arm64 sh scripts/package.sh
#
# 环境变量：
#   GOOS GOARCH [GOARM]  目标平台，例：linux amd64 / windows arm64 / linux arm 7
#   VERSION              版本号，默认取 CNB_BRANCH（tag 名），再不然 dev
#   COMMIT               提交号，默认取 CNB_COMMIT
#   BUILD_DATE           构建时间，默认读仓库根的 .build-date，再不然取当前时间
#   OUT_DIR              产物目录，默认 dist
set -eu

OS=${GOOS:?缺少 GOOS}
ARCH=${GOARCH:?缺少 GOARCH}
VERSION=${VERSION:-${CNB_BRANCH:-dev}}
COMMIT=${COMMIT:-${CNB_COMMIT:-none}}
OUT=${OUT_DIR:-dist}

if [ -z "${BUILD_DATE:-}" ]; then
	if [ -f .build-date ]; then
		BUILD_DATE=$(cat .build-date)
	else
		BUILD_DATE=$(date -u +%Y-%m-%dT%H:%M:%SZ)
	fi
fi

# 产物名与 .goreleaser.yaml 的 name_template 对齐：
# chiral-recall-<os>-<arch>，带 GOARM 时补 vN（chiral-recall-linux-armv7）
NAME="chiral-recall-${OS}-${ARCH}"
if [ -n "${GOARM:-}" ]; then
	NAME="${NAME}v${GOARM}"
fi

echo "==> ${NAME}（version=${VERSION} commit=${COMMIT}）"

# 前端产物 frontend/dist 由上游 stage 构建好，这里经 go:embed 打进二进制
mkdir -p "$OUT" "build/${NAME}"
BIN="build/${NAME}/chiral-recall"
[ "$OS" = windows ] && BIN="${BIN}.exe"

# GOARM 只在 arm 目标上有意义，留空会让 go 报错，所以按需导出
if [ -n "${GOARM:-}" ]; then
	export GOARM
fi

CGO_ENABLED=0 GOOS="$OS" GOARCH="$ARCH" \
	go build -trimpath \
	-ldflags "-s -w -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.date=${BUILD_DATE}" \
	-o "$BIN" ./cmd/proxy

# 发行包内容与 goreleaser archives 保持一致
cp README.md "build/${NAME}/"
cp -r docs "build/${NAME}/"
mkdir -p "build/${NAME}/scripts"
cp scripts/.env.example "build/${NAME}/scripts/"

if [ "$OS" = windows ]; then
	(cd build && zip -qr "../${OUT}/${NAME}.zip" "$NAME")
else
	tar -czf "${OUT}/${NAME}.tar.gz" -C build "$NAME"
fi

rm -rf "build/${NAME}"
ls -l "${OUT}/${NAME}".*
