#!/bin/sh
# 生成 dist/checksums.txt（sha256），矩阵各 job 只负责生成自己的分片，
# 由汇总 job 合并分片，避免并发写同一个文件。
set -eu

DIST=${DIST:-dist}
cd "$DIST"
: >checksums.txt
for f in *.tar.gz *.zip; do
	[ -e "$f" ] || continue
	sha256sum "$f" >>checksums.txt
done
cat checksums.txt
